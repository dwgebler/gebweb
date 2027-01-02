# Message brokers

<!-- doctest:strict -->

A message broker, such as RabbitMQ or Kafka, passes messages between programs,
so one service can hand work to another without calling it directly. Gebweb
connects your app to a broker's queue or topic: a method marked `@OnMessage`
runs for each message that arrives, and `gebweb.publishMessage` sends one. Use
this when work arrives from other services through RabbitMQ, STOMP, SQS, Kafka
or another broker. For work your own app queues for itself,
[background jobs](18-background-jobs.md) need only a database.

| You want to | See |
|---|---|
| Receive messages from a broker | [Connect a broker and declare a handler](#connect-a-broker-and-declare-a-handler) |
| Try or test a handler without a broker | [A runnable consumer without a broker](#a-runnable-consumer-without-a-broker) |
| Configure RabbitMQ, STOMP, Kafka, SQS or SNS | [Handles, queues and topics](#handles-queues-and-topics) |
| Send a message | [Publishing](#publishing) |
| Know what happens when a handler fails | [Handler dispatch and acknowledgement](#handler-dispatch-and-acknowledgement) |
| Run the consumer as its own process | [Running a module worker](#running-a-module-worker) |
| Set retries, reconnects or the shutdown deadline | [Supervision and worker options](#supervision-and-worker-options) |
| Choose between messages, jobs and events | [Inspection and choosing an abstraction](#inspection-and-choosing-an-abstraction) |

## Connect a broker and declare a handler

Start with the application's message handler, then declare the broker handle
under the name used by `@OnMessage`. Import the handler module from the app's
factory so discovery can see it.

This handler normalizes a string or binary body, validates its JSON input and
passes a concrete string into application work. Put it in
`src/order_handlers.gb`:

<!-- doctest:file order_handlers.gb -->
```gb
import bytes;
import io;
import json;

@Tag("message.handler")
export class OrderProcessor {
    @OnMessage("orders")
    func handle(dict<string, any> message): void {
        any raw = message["body"];
        string body = raw instanceof bytes ? bytes.toString(raw as bytes) : raw as string;
        let data = json.parse(body) as dict<string, any>;
        any id = data["orderId"];
        if (!(id instanceof string) || (id as string).isEmpty()) {
            throw ValueError("orderId must be a non-empty string");
        }
        this.process(id as string);
    }

    func process(string orderId): void {
        io.println("processed " + orderId);
    }
}
```

Declare the handle in the `messaging` section of `config/services.yaml`. Each
entry is a handle named as `@OnMessage` refers to it; this one is a RabbitMQ
queue:

```yaml
messaging:
  orders:
    url: "%env(AMQP_URL:-amqp://localhost:5672/)%"
    queue: orders
```

A handle is your app's named connection to one queue or topic. It opens when the
app starts and closes at shutdown, and `MESSAGING_ORDERS_URL` overrides its URL;
[Handles, queues and topics](#handles-queues-and-topics) lists the keys.

Then start a dedicated worker with `gebweb.runMessageWorker(app)`, or the
[CLI worker command](15-cli.md). The worker prepares discovery, consumes
messages, acknowledges successful handling and closes its selected handles when
it stops. Keep business effects idempotent (safe to repeat), because deliveries
may repeat.

Keep broker credentials in the environment or the secrets vault. Configure a managed
consumer and a shutdown deadline for a long-running deployment; the later
sections explain these contracts. HTTP body binding does not run for messages:
the handler above explicitly validates the external payload.

## A runnable consumer without a broker

The finite queue below is a test fixture, not a production broker. It holds a
fixed batch, retains unacknowledged messages in a `store.Store`, and implements
both the queue and cooperative-consumption contracts. It returns when its batch
is empty, so examples need no sleeps or background service. A custom queue is
code-only: the `messaging` section has no key that names a class, so the
examples register the instance with `gebweb.useMessageQueue`, the code form
of a section entry.

Put it in `src/batch_queue.gb`:

<!-- doctest:file batch_queue.gb -->
```gb
import messaging;
import store;

export class BatchQueue implements messaging.MessageQueue, messaging.ManagedMessageQueue {
    list<dict<string, any>> ready;
    store.Store pending;
    store.Store state;

    func BatchQueue(list<dict<string, any>> messages) {
        this.ready = messages.copy();
        this.pending = store.Store();
        this.state = store.Store();
        for (message in messages) {
            this.pending.set(message["handle"] as string, true);
        }
    }

    func publish(any payload): void {
        throw RuntimeError("BatchQueue accepts a fixed test batch");
    }

    func receive(int timeoutMs): ?dict<string, any> {
        if (this.ready.isEmpty()) {
            return null;
        }
        let message = this.ready[0];
        this.ready = this.ready.slice(1);
        return message;
    }

    func ack(any receipt): void {
        this.pending.delete(receipt as string);
    }

    func consume(callable handler): void {
        this.consumeUntil(handler, func(): bool { return false; });
    }

    func consumeUntil(callable handler, callable shouldStop): void {
        while (!(shouldStop() as bool)) {
            let message = this.receive(0);
            if (message == null) {
                return;
            }
            handler(message);
            this.ack(message["handle"]);
        }
    }

    func close(): void {
        this.state.set("closed", true);
    }
}
```

Register the handle before discovery. The tag lets discovery construct the
handler through DI; constructor dependencies can be registered in the usual way:

<!-- doctest:code-config a test fixture queue stands in for a broker and has no section form -->
<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import batch_queue;
import gebweb;
import gebweb.messaging as messages;
import io;
import order_handlers;

let queue = batch_queue.BatchQueue([
    {"id": "1", "handle": "receipt-1", "body": '{"orderId":"o-1"}'},
    {"id": "2", "handle": "receipt-2", "body": '{"orderId":"o-2"}'},
]);
let app = gebweb.app();
gebweb.useMessageQueue(app, "orders", queue);
gebweb.discover(app);
let config = app.messagingConfig as messages.MessagingConfig;
io.println(messages.workerCapabilities(config)["orders"]);
gebweb.runMessageWorker(app, {"requireManaged": true});
io.println(queue.pending.len());
io.println(queue.state.get("closed"));
```

```text
true
processed o-1
processed o-2
0
true
```

The worker acknowledges only after the handler returns successfully, then
closes the selected handle when its consumer finishes. The fixture's pending
set is empty at that point. A real consumer normally waits for new messages
until it is stopped, rather than returning on an empty poll.

## Handles, queues and topics

The `messaging` section declares the handles: each entry takes a URL
(`amqp://`, `amqps://`, `stomp://`, `stomp+ssl://`, `kafka://`) or a `driver`
with its keys, and `kind: topic` makes it a topic. `MESSAGING_<NAME>_URL`
overrides a handle's URL. See
[Configuration](29c-backend-sections.md#message-broker-handles).

In code, for handles a section cannot describe such as the fixture above:

| Registration | Handle | Dispatch |
|--------------|--------|----------|
| `gebweb.useMessageQueue(app, name, handle)` | Queue from `messaging.connect(opts)` or a compatible custom queue | Drive its consume loop. |
| `gebweb.useMessageTopic(app, name, handle)` | Topic from `messaging.topic(opts)` or a compatible custom topic | Drive its subscribe loop. |
| `gebweb.registerMessageHandlers(app, instances)` | Already-constructed handler instances | Register decorated methods without DI construction. |

Registering any handle in code replaces the whole section, and
`gebweb doctor` reports the section it overrides.

The registration name is an application label matched exactly by `@OnMessage`;
it need not equal a broker queue, topic or consumer-group name. Registering a
handle configures messaging automatically. Before worker startup, registering
another handle under the same label replaces that record.

A queue distributes work among its consumers, but delivery can repeat after
failure. A topic supports separate subscriber streams through its backend's
fan-out mechanism. Those streams still have backend-specific retention,
subscription and acknowledgement rules; neither API promises exactly-once
business effects.

| Factory driver | Queue support | Topic support / requirements |
|----------------|---------------|------------------------------|
| `rabbitmq` | Named queue | Fanout exchange; topic option names the exchange. |
| `stomp`, `activemq` | Destination | Topic destination. |
| `kafka` | Shared consumer group | Separate subscriber groups. |
| `sqs` | SQS queue | Not supported by `messaging.topic`; use SNS fan-out with SQS subscriptions. |
| `sns` | Not a queue driver | SNS publishing; subscription consumption requires a paired `queueUrl`. |

Broker connection options belong to the language's `messaging` module; a
section entry takes the same keys. For example, RabbitMQ queue construction
requires `url` and `queue`:

```yaml
messaging:
  orders:
    url: "amqp://localhost:5672/"
    queue: orders
    durable: true
```

The handle requires a running RabbitMQ service when the app starts. Provision
credentials, broker permissions and the intended queue/exchange topology for
your environment. Do not put real connection secrets in source examples.

An SNS `topic` name alone is not sufficient: the factory requires `topicArn`,
`region`, `accessKey` and `secretKey` (plus `sessionToken` for temporary
credentials). A topic handle without a `queueUrl` can publish but cannot
subscribe. Provision the SNS-to-SQS subscription separately; creating a handle
does not create that subscription.

## Publishing

`gebweb.publishMessage(app, name, payload)` publishes a payload to the queue
or topic registered under `name`. It starts the app first, so a section's
handles are open, and a name with no handle throws, listing the declared ones.
The payload goes to the handle's `publish` unchanged; brokers carry strings or
bytes, so encode structured data yourself. This controller publishes a JSON
event; a recording queue stands in for the broker:

<!-- doctest:code-config a recording queue stands in for a broker and has no section form -->
<!-- doctest:run -->
```gb
import gebweb;
import io;
import json;

class RecordingQueue {
    list<string> sent = [];

    func publish(any payload): void {
        this.sent.push(payload as string);
    }

    func close(): void {}
}

class Signup {
    @Assert.email
    string email;
}

@Controller("/signups")
class SignupController {
    gebweb.GebwebApp app;

    func SignupController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Post("")
    func create(Signup body): dict<string, any> {
        gebweb.publishMessage(
            this.app,
            "events",
            json.stringify({"type": "signup", "email": body.email})
        );
        return {"published": true};
    }
}

let queue = RecordingQueue();
let app = gebweb.app([SignupController], {"docs": false});
gebweb.useMessageQueue(app, "events", queue);
io.println(gebweb.TestClient(app).post("/signups", {"email": "ada@example.test"}).status);
io.println(queue.sent[0]);
try {
    gebweb.publishMessage(app, "audit", "x");
} catch (RuntimeError error) {
    io.println(error.message);
}
```

```text
200
{"type":"signup","email":"ada@example.test"}
gebweb: unknown messaging handle 'audit' (declared: events)
```

A publish inside a request is not part of that request's database
transaction; see [Inspection and choosing an
abstraction](#inspection-and-choosing-an-abstraction).

## Handler dispatch and acknowledgement

A handler receives the backend's message dictionary. Common fields are:

| Field | Meaning |
|-------|---------|
| `body` | Payload, which may be a string or bytes depending on the backend. |
| `id` | Broker-specific message identifier; not a universal business idempotency key. |
| `handle` | Receipt/acknowledgement token interpreted by the backend. |

Normalize and validate data before passing it into typed application logic.
`@OnMessage` does not apply HTTP DTO binding or `@Assert` validation to an
arbitrary broker payload. Keep receipt tokens separate from business identifiers.

A method may stack `@OnMessage` decorators for several application handle names.
Inherited decorated methods participate in registration. For one delivered
message, all registered handlers run serially in registration order. If one
throws an `Error`, peers still run; afterward the framework throws one aggregate
`RuntimeError`. Unlike the in-process event bus, an `HttpException` is not a
special early-rejection mechanism here.

A queue class of your own that does not implement
`messaging.managed.SettlementTracking`, such as this fixture, leaves a failed
delivery unacknowledged and stops the worker, even though a peer handler ran:

<!-- doctest:code-config a test fixture queue stands in for a broker and has no section form -->
<!-- doctest:run -->
```gb
import batch_queue;
import gebweb;
import io;

class FailingProcessor {
    @OnMessage("orders")
    func handle(any message): void {
        throw IOError("processing unavailable");
    }
}

class AuditProcessor {
    @OnMessage("orders")
    func record(any message): void {
        io.println("peer ran");
    }
}

let queue = batch_queue.BatchQueue([{"id": "1", "handle": "receipt-1", "body": "order"}]);
let app = gebweb.app();
gebweb.useMessageQueue(app, "orders", queue);
gebweb.registerMessageHandlers(app, [FailingProcessor(), AuditProcessor()]);
try {
    gebweb.runMessageWorker(app, {"requireManaged": true});
} catch (RuntimeError error) {
    io.println(error.message.contains("1 handler(s) failed"));
}
io.println(queue.pending.len());
io.println(queue.state.get("closed"));
```

```text
peer ran
true
1
true
```

A successful dispatch is followed by backend acknowledgement. With the built-in
queue drivers, a failed dispatch is logged and the worker keeps running:

- While the message has been delivered fewer than `maxDeliveries` times (default
  5), it is nacked with requeue. The broker's `deliveryCount` is used when it
  reports one; otherwise the worker counts failures by message `id`.
- After that, it moves to the handle named in `deadLetters` (published there,
  then acknowledged), or is rejected with `nack(message, false)`.
- A broker that cannot requeue one message (Kafka) rejects it on the first
  failure, as does a message with no `id` and no delivery count.
- A failed topic message is logged and dropped; the subscription continues.

`onFailure: "stop"` restores the stopping behaviour: the message is requeued and
the worker fails. Make each handler's effects idempotent because a retried
delivery or a peer failure can repeat work that already succeeded.

`@Transactional` on a handler, or on its class, runs each delivery in a database
transaction that rolls back when that handler throws. Each handler of a message has
its own. The transaction does not cover the broker: messages published by the handler
stay published. See
[Transactions outside a request](06c-transactions.md#transactions-outside-a-request).

## Running a module worker

Use a module exporting `main(list<string> args): int` that builds the app and
returns `gebweb.workerCli(app, args)`. With the `messaging` section above,
`workerCli` opens the handle at startup and `gebweb.shutdown` closes it. This
entry point is strict-checked without contacting the broker; save it as
`src/broker_worker.gb`:

<!-- doctest:file broker_worker.gb -->
```gb
/** @allowUnusedImports */
module broker_worker;
import gebweb;
import order_handlers;

export func main(list<string> args): int {
    let app = gebweb.app();
    try {
        return gebweb.workerCli(app, args);
    } finally {
        gebweb.shutdown(app);
    }
}
```

A handle registered in code is the caller's to close, in a
`gebweb.onShutdown` hook; the framework closes only the handles it opened.

Run it with the messaging mode explicitly selected:

```sh
gebweb worker --entry broker_worker --messaging-only
gebweb worker --entry broker_worker --messaging-only --handle orders
```

The module CLI accepts `--messaging-only` and repeated `--handle NAME`
selections. It requires managed handles, installs signal handling and returns
`0` on normal completion, `2` on invalid selection arguments or `1` when the
consumer supervisor fails. SQL-job flags such as `--once`, `--max-jobs` and
`--concurrency` are not messaging-mode options.

A module worker does not need a SQL job queue just to consume broker messages.
Keep HTTP argument parsing separate: an HTTP entry point uses `cli.checkArgs`,
builds the app and calls `gebweb.cli`. It does not switch to a messaging worker
merely because `GEBWEB_RUN` is present. The legacy file bootstrap's
`--messaging-only` flag sets `GEBWEB_RUN=worker` and
`GEBWEB_WORKER_KIND=messaging`; its entry point must explicitly select the
message loop. See [The CLI](15-cli.md#legacy-file-bootstrap).

## Supervision and worker options

`gebweb.runMessageWorker(app, opts = {})` starts one owned consumer task per
selected handle that has registered handlers. Different handles progress
concurrently; each individual handle dispatches and acknowledges serially.
Call it once with the intended selection rather than starting unobserved loops.

| Option | Default | Effect |
|--------|---------|--------|
| `handle` | None | Select one application handle name. |
| `handles` | `[]` | Select a list; empty means all. If both selectors are supplied, both filters apply. |
| `signals` | `false` | Own SIGINT/SIGTERM while running; clear those handlers afterward. |
| `requireManaged` | `false` | Reject selected consumer handles without cooperative stop support. The module CLI enables it. |
| `shutdownTimeoutMs` | `30000` | Positive drain deadline; exceeding it records a failure while the supervisor still joins owned consumers. |
| `drainCheck` | App's drain state | Callable returning `true` to stop admission. |
| `factories` | `{}` | Handle-name map of zero-argument factories returning replacement connections after failure. |
| `maxRestarts` | `5` | Reconnection limit per consumer; no factory means the failure propagates. |
| `restartDelayMs` | `1000` | Positive pause before reconnecting. |
| `restartResetMs` | `60000` | Positive healthy-runtime threshold after which the reconnect count resets on failure. |
| `onFailure` | `"retry"` | `"retry"` applies the failed-message policy above; `"stop"` requeues the message and fails the worker. |
| `maxDeliveries` | `5` | Deliveries before a failed queue message is dead-lettered or rejected. |
| `deadLetters` | `{}` | Map from a queue handle name to the registered handle that receives its rejected messages. |

An unknown option raises `ValueError`.

With neither selector supplied, `GEBWEB_WORKER_HANDLES` provides a comma-separated
list when set. Explicit selectors override it. Unregistered selections and
handles with no registered handlers do not start tasks; an empty selection of
consumer tasks can return immediately. Validate your wiring using the inspection
helpers below rather than treating a clean empty run as proof of consumption.

Handle and handler registration closes at worker startup, including for handles
not selected by that run. Register all handlers first, either through discovery
with `@Tag("message.handler")` or explicit instances, without duplicating both.
Selected handles are worker-owned and closed on exit. Do not share a selected
connection with unrelated consumers or publishers that need to outlive it.

A reconnect factory must return a fresh compatible handle, not the already
closed instance. The supervisor closes the old connection before reconnecting,
logs the attempt and observes replacement failures. When a consumer fails
without recovery, it requests sibling shutdown, joins owned tasks, then reports
the combined failure.

### Cooperative drain

Managed queues implement `messaging.ManagedMessageQueue.consumeUntil(handler,
shouldStop)`; managed topics implement
`messaging.ManagedMessageTopic.subscribeUntil(handler, shouldStop)`. These are
additional interfaces alongside the normal queue/topic contract. Built-in
handles provide them, although a particular configuration may still lack a
usable subscriber, as with an SNS topic without a paired queue.

A stop request ends admission and waits for the current handler and its
acknowledgement. Idle reads are bounded or interrupted by the backend. The drain
deadline is not a thread kill: if a handler or custom consumer does not return,
the supervisor records a failure, warns at the deadline and continues waiting
for its owned tasks. After they return it throws, so the module worker exits
`1` even if those consumers eventually finished cleanly. Use a process
supervisor when a hard termination boundary is required.

Legacy `consume`/`subscribe` custom handles remain usable in library mode, but
cannot promise bounded cooperative shutdown. SQS visibility renewal and
parallel delivery within one handle are not provided here; choose visibility
and external timeouts for the work your handlers perform.

## Inspection and choosing an abstraction

Import `gebweb.messaging as messages` for configuration inspection:

| Helper | Result |
|--------|--------|
| `messages.handlerCount(config, name)` | Count registered methods for an application handle. |
| `messages.handle(config, name)` | Configured handle, or `null` when absent. |
| `messages.workerCapabilities(config)` | Map of handle names to managed-interface support. |

Use `app.messagingConfig as messages.MessagingConfig` for `config` after
registering a handle. Capability reporting checks interfaces, not live broker
health, permissions or the correctness of a subscription.

| Requirement | Surface |
|-------------|---------|
| Durable asynchronous work owned by this app's database | `@Job`, `gebweb.enqueue` and job workers. |
| Synchronous notification in the current process | `@On`, `gebweb.publish` and event listeners. |
| Work or event streams shared with other services through a broker | `@OnMessage` and named queue/topic handles. |

Neither an external publish nor a handler's side effect is automatically atomic
with a separate application database write. Use an outbox or an appropriate
transactional design where that guarantee matters. Broker retention, retry and
dead-letter settings remain operational responsibilities of the chosen backend.

## Reference

| API | Purpose |
|-----|---------|
| `gebweb.useMessageQueue(app, name, handle)` | Register a named queue. |
| `gebweb.useMessageTopic(app, name, handle)` | Register a named topic. |
| `gebweb.registerMessageHandlers(app, instances)` | Register decorated methods on supplied instances. |
| `gebweb.publishMessage(app, name, payload)` | Publish to a registered queue or topic. |
| `gebweb.runMessageWorker(app, opts = {})` | Supervise selected consumers and join them on exit. |
| `gebweb.workerCli(app, args)` | Module entry surface; pass `--messaging-only` for brokers. |
| `@OnMessage("name")` | Bind a method to an exact application handle label. |
| `messages.workerCapabilities`, `handlerCount`, `handle` | Inspect configured handles and registrations. |

Related chapters: [Dependency injection](06a-dependency-injection.md),
[The CLI](15-cli.md), [Background jobs](18-background-jobs.md),
[Events](19-events.md), [Concurrency](35-concurrency.md), and
[Deployment](37-deployment.md).
