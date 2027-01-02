# Events

<!-- doctest:strict -->

Events let one part of your app announce that something happened, such as "a
user was created", without knowing who reacts to it. Other classes listen for
the event by name. Listeners run in the same process, one after another, before
`gebweb.publish` returns, so use events for notifications and extension points
that belong in the current operation. Use a
[background job](18-background-jobs.md) when work needs retries or must survive
process failure.

| You want to | See |
|---|---|
| Publish an event and react to it | [Publishing from a controller](#publishing-from-a-controller) |
| Listen with a class | [Subscriber registration and event data](#subscriber-registration-and-event-data) |
| Listen with a function, or control the order | [Callable listeners and ordering](#callable-listeners-and-ordering) |
| Know what a failing listener does | [When a listener fails](#when-a-listener-fails) |
| React to startup, requests, sign-ins or failed jobs | [Framework lifecycle events](#framework-lifecycle-events) |
| Choose between events, middleware and jobs | [Events, middleware and durable jobs](#events-middleware-and-durable-jobs) |

An `events` section in `config/services.yaml` turns events on. It attaches the
event bus, the object that delivers events to listeners, and has no keys:

<!-- doctest:file config/services.yaml -->
```yaml
events: {}
```

See [Configuration](#configuration).

## Publishing from a controller

This endpoint returns a typed greeting and publishes `greeting.created`. A
subscriber records a count using `store.Store`, which is safe when requests run
concurrently. Discovery constructs the controller and tagged subscriber through
the same DI container.

<!-- doctest:run -->
```gb
import gebweb;
import io;
import store;

class AuditTotals {
    store.Store totals;

    func AuditTotals() {
        this.totals = store.Store();
    }

    func record(string name): void {
        this.totals.incr(name);
    }

    func count(string name): int {
        return (this.totals.get(name) ?? 0) as int;
    }
}

@Tag("event.subscriber")
class AuditSubscriber {
    AuditTotals audit;

    func AuditSubscriber(AuditTotals audit) {
        this.audit = audit;
    }

    @On("greeting.created")
    func record(gebweb.Event event): void {
        this.audit.record(event.name);
    }
}

class GreetingInput {
    @Assert.notBlank
    string name;
}

class Greeting {
    string message;

    func Greeting(string name) {
        this.message = "Hello, " + name;
    }
}

@Controller("/greetings")
class GreetingController {
    gebweb.GebwebApp app;

    func GreetingController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Post("")
    func create(GreetingInput body): Greeting {
        let greeting = Greeting(body.name);
        gebweb.publish(this.app, "greeting.created", {"name": body.name});
        return greeting;
    }
}

let app = gebweb.app();
let response = gebweb.TestClient(app).post("/greetings", {"name": "Ada"});
io.println(response.status);
io.println(response.text());
io.println((gebweb.resolve(app, AuditTotals) as AuditTotals).count("greeting.created"));
```

```text
200
{"message":"Hello, Ada"}
1
```

`@Tag("event.subscriber")` marks the service for discovery; `@On` marks its
listener methods. The container builds the subscriber and the `AuditTotals`
singleton it asks for, the same instance the script resolves afterwards. The
short example uses `TestClient` to avoid opening a listener; an application
serves with `gebweb.cli`, as in [Getting started](01-getting-started.md).

## Subscriber registration and event data

With the `events` section, the first `gebweb.publish` or
`gebweb.registerEventSubscribers` attaches the bus. A publish with no matching
listeners is a no-op once the bus exists; publishing without a configured bus
raises an error.

Alternatively, pass already-constructed subscriber instances to
`gebweb.registerEventSubscribers(app, instances)`. This is useful for explicit
composition and tests. Do not also discover the same instance's class through
a subscriber tag, or its methods can be registered twice.

A method may stack `@On` decorators to subscribe to several exact event names:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class UserAudit {
    @On("user.created")
    @On("user.deleted")
    func record(gebweb.Event event): void {
        io.println("${event.name}: ${event.payload["id"]}");
    }
}

let app = gebweb.app();
gebweb.registerEventSubscribers(app, [UserAudit()]);
gebweb.publish(app, "user.created", {"id": "u-1"});
gebweb.publish(app, "user.deleted", {"id": "u-1"});
```

```text
user.created: u-1
user.deleted: u-1
```

| Event member | Meaning |
|--------------|---------|
| `name: string` | Exact published name. |
| `payload: dict<string, any>` | Published data; the same event payload is visible to later listeners. |
| `app: any` | Owning application; cast to `gebweb.GebwebApp` when using typed helpers. |
| `stopPropagation(): void` | Stop later listeners in this dispatch. |

Domain payloads need not be JSON, but keep them JSON-serializable when handing
work to jobs or webhooks. Lifecycle payloads contain framework objects. Avoid
storing request-owned objects on a shared subscriber; use local variables,
request-scoped services or a concurrency-safe store for shared writes.

## Callable listeners and ordering

`gebweb.on(app, name, listener, priority = 0)` creates the bus if necessary and
returns an integer listener ID. `gebweb.off(app, id)` removes that registration
and returns whether it existed.

Higher priorities run first; equal priorities retain registration order.
Decorated subscribers use priority zero. This example removes one listener and
shows stable order among the rest:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app();
gebweb.on(app, "sample", func(gebweb.Event event): void {
    io.println("first");
}, 10);
int removed = gebweb.on(app, "sample", func(gebweb.Event event): void {
    io.println("removed");
});
gebweb.on(app, "sample", func(gebweb.Event event): void {
    io.println("second");
}, 10);
gebweb.on(app, "sample", func(gebweb.Event event): void {
    io.println("last");
}, -1);
io.println(gebweb.off(app, removed));
io.println(gebweb.off(app, removed));
gebweb.publish(app, "sample", {});
```

```text
true
false
first
second
last
```

Each publish snapshots its listener list. Setup-time registration changes do
not change the list already being dispatched. No wildcard matching, background
transport or delivery retry is implied by an event name.

### Stopping propagation

Stopping propagation affects this dispatch only. It does not undo completed
listeners or erase errors already collected:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app();
gebweb.on(app, "handled", func(gebweb.Event event): void {
    io.println("handled");
    event.stopPropagation();
}, 1);
gebweb.on(app, "handled", func(gebweb.Event event): void {
    io.println("not reached");
});
gebweb.publish(app, "handled", {});
gebweb.publish(app, "handled", {});
```

```text
handled
handled
```

## When a listener fails

For ordinary domain events, dispatch catches each listener's `Error`, continues
with later listeners and throws one aggregated `RuntimeError` afterward.
The message includes listener labels and their error messages. This includes
errors such as `IOError`, not only `RuntimeError` subclasses:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app();
gebweb.on(app, "user.created", func(gebweb.Event event): void {
    throw IOError("audit unavailable");
});
gebweb.on(app, "user.created", func(gebweb.Event event): void {
    io.println("peer ran");
});
gebweb.on(app, "user.created", func(gebweb.Event event): void {
    throw ValueError("invalid notification");
});
try {
    gebweb.publish(app, "user.created", {"id": "u-1"});
} catch (RuntimeError error) {
    io.println(error.message);
}
```

```text
peer ran
events: 2 subscriber(s) failed publishing 'user.created': listener: audit unavailable; listener: invalid notification
```

An `HttpException` is different: it stops dispatch immediately and propagates
unchanged. Later listeners do not run, even if an earlier ordinary error was
collected. `stopPropagation` also prevents later listeners from running. Do not
promise that every listener runs regardless of rejection or propagation control.

`@Transactional` has no effect on an `@On` method, and the app warns about it; see
[Transactions](06c-transactions.md#jobs-scheduled-tasks-and-message-handlers).
Publishing is not transactional. A successful listener's database write or
external call remains performed when a later listener fails. Retrying the whole
publish can repeat those effects. Catch failures at the application's intended
boundary and make repeated effects safe rather than blindly republishing.

## Framework lifecycle events

The framework publishes application, request and authentication hooks on the
same bus. Register them during application or plugin setup.

| Event | Payload | Timing |
|-------|---------|--------|
| `app.ready` | Empty | Once in every process (web server, job worker, message worker, scheduler, `TestClient`), after configuration, connections and discovery and before the first request or job. See [Startup in every process](#startup-in-every-process). |
| `app.start` | `address` | Before binding the first listener; normally once per app. A listener failure prevents binding and allows a later startup attempt to emit it again. Under `geblang serve`, `address` is empty, since the server binds after the entry loads. `TestClient` emits it too, with an empty `address`. |
| `app.stopping` | Empty | After marking the app as draining, before stopping listeners; once per app. |
| `app.stopped` | Empty | After the shutdown drain attempt and shutdown hooks; once per app. |
| `request.start` | `request` | After admission, before routing and middleware. |
| `request.response` | `request`, `response` | After normal dispatch and response middleware, before returning the response. |
| `request.error` | `request`, `error` | When an unexpected exception escapes dispatch or a start/response listener. |
| `request.finish` | `request` | At dispatcher completion, before request finalizers. |
| `auth.authenticated` | `request`, `result` | Authentication resolved a user. |
| `auth.rejected` | `request`, `result` | Supplied credentials were rejected. |
| `auth.absent` | `request`, `result` | Authentication found no credentials. |
| `auth.login`, `auth.logout`, `auth.login_failed`, `auth.locked` and other account events | See [account events](40a-account-flows.md#account-events) | Someone signs in or out, fails to, or changes their account through account flows or an [external provider](33-oidc.md). |
| `job.failed` | `id`, `name`, `attempts`, `error` | A [background job](18-background-jobs.md) failed its last attempt. |
| `schedule.failed` | `task`, `error` | A scheduled task failed; a queued one, on its last attempt. `task` is `ClassName.method`. |
| `message.dead_lettered` | `queue`, `deadLetter`, `id`, `error` | A queue message moved to the handle named in [`deadLetters`](22-messaging.md). |

`request` is a `gebweb.Request`, `response` is an `http.Response`, and `result`
is a `gebweb.authentication.AuthResult`. `auth.authenticated`, `auth.rejected`
and `auth.absent` fire only when something asks for authentication, once per
request/configuration; a public route does not implicitly authenticate. Composed
authenticators populate `result.authenticator` with their name; legacy
registration APIs need not.

In `job.failed`, `schedule.failed` and `message.dead_lettered`, `error` is the
error message. `attempts` counts every run of the job, including those before a
manual retry. They fire in the process that runs the worker or scheduler, so
register their listeners in the app that process builds. A job whose worker
crashed on its last attempt is marked failed without an event.

There is no event for a request refused by CSRF checks, the firewall, a rate
limit, a ban or a missing role. Read the reason in a `request.finish` listener
with `request.rejection()`, which is null when nothing refused the request.

### Startup in every process

`app.start` is only for a process that serves requests. Use `app.ready` for work
that a worker needs as well, such as checking settings or loading data that both
requests and jobs read. With a job queue in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
jobs: {}
events: {}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app();
gebweb.on(app, "app.ready", func(gebweb.Event event): void {
    io.println("ready");
});
gebweb.on(app, "app.start", func(gebweb.Event event): void {
    io.println("start");
});
gebweb.runWorker(app, {"drainOnce": true});
io.println("worker finished");
gebweb.TestClient(app);
```

```text
ready
worker finished
start
```

- It is sent once per app. A server with an in-process worker, or a test that runs a
  worker and then a client as above, sends it once.
- It comes before `app.start`, and after the functions of
  [`gebweb.handlerTag`](16-plugins.md#handler-classes-for-a-plugin) have run.
- A listener may use the app: its database, services and job queue are ready.
- Commands that only look at the app, its database or its job queue, such as
  `gebweb routes`, `gebweb doctor`, `gebweb db seed`, and a worker program's `stats`,
  `dlq` and `--help`, do not send it.

### Request order and response changes

This example shows the relative order of event hooks, middleware and cleanup
on a missing route. A response hook adds a header without changing its status:

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

let app = gebweb.app();
gebweb.on(app, "request.start", func(gebweb.Event event): void {
    let request = event.payload["request"] as gebweb.Request;
    io.println("start " + request.path());
});
gebweb.before(app, func(gebweb.Request request): ?http.Response {
    io.println("before");
    return null;
});
gebweb.after(app, func(gebweb.Request request, http.Response response): http.Response {
    io.println("after");
    return response;
});
gebweb.on(app, "request.response", func(gebweb.Event event): void {
    let response = event.payload["response"] as http.Response;
    io.println("response " + (response.status() as string));
    event.payload["response"] = response.withHeader("X-Observed", "yes");
});
gebweb.on(app, "request.finish", func(gebweb.Event event): void {
    io.println("finish");
});
gebweb.onRequestEnd(app, func(dict<string, any> request): void {
    io.println("cleanup");
});
let response = gebweb.TestClient(app).get("/absent");
io.println(response.status);
io.println(response.headers["X-Observed"]);
```

```text
start /absent
before
after
response 404
finish
cleanup
404
yes
```

A response listener replaces the outgoing response by assigning
`event.payload["response"]`. Use `withHeader`, `withBody` or another Response
operation deliberately. Keeping the original status preserves WebSocket/stream
markers; changing it replaces the upgrade or stream. See
[WebSockets and SSE](11-websockets-and-sse.md).

Dispatcher hooks also apply to missing routes, body-limit responses and static
assets. Admission rejection bypasses start/response hooks but still produces a
finish notification. A rendered 401/404/500 response is a response, not itself
an escaping exception: it does not automatically emit `request.error`.

### Rejection and observer failures

A `request.start` or `request.response` listener may reject by throwing an
`HttpException`. The dispatcher renders that status, still runs finish and
cleanup, and does not emit an error notification for the rejection:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app();
gebweb.on(app, "request.start", func(gebweb.Event event): void {
    throw gebweb.forbidden("maintenance");
});
gebweb.on(app, "request.error", func(gebweb.Event event): void {
    io.println("not an unexpected error");
});
gebweb.on(app, "request.finish", func(gebweb.Event event): void {
    io.println("finish");
});
gebweb.onRequestEnd(app, func(dict<string, any> request): void {
    io.println("cleanup");
});
io.println(gebweb.TestClient(app).get("/private").status);
```

```text
finish
cleanup
403
```

| Listener group | Failure policy |
|----------------|----------------|
| Domain events | Aggregate ordinary errors; `HttpException` aborts immediately. |
| `app.ready` | Propagate failure and stop the start. A later attempt sends the event again. |
| `app.start` | Propagate failure and prevent listener binding. |
| `request.start`, `request.response` | Ordinary errors aggregate and enter normal dispatcher error handling; `HttpException` rejects immediately. |
| `auth.*`, `job.failed`, `schedule.failed`, `message.dead_lettered` | Observer failures, including `HttpException`, are logged and do not change the outcome. |
| `request.error`, `request.finish` | Failures are logged and cannot suppress the original error or skip request finalizers. |
| `app.stopping`, `app.stopped` | Failures are logged; shutdown continues. |

Logged observer groups still use the normal bus dispatch rules internally: an
`HttpException` can stop later observers in that group, but its outer observer
boundary logs it instead of changing the operation's outcome. Ordinary failures
allow peers to run before the aggregate is logged.

### Registration lifetime and cleanup

After the first successful `listen`/`serve`, the listener registry is frozen:
`on`, `off` and `registerEventSubscribers` reject changes with `RuntimeError`.
A later `useEvents` call does not reopen it. `TestClient` does not bind a server;
register listeners before creating it anyway so tests follow production setup.

Subscribers and callable captures are shared across requests. Keep mutable
request state in the payload or the request's DI scope. Lifecycle hooks and
request finalizers share that scope; it closes after completion.

Use `gebweb.onRequestEnd` for unconditional request cleanup; finalizers run in
reverse registration order. Use `gebweb.onShutdown` for application resources,
rather than relying on a stopping/stopped event to close them. Shutdown hooks
have explicit budgets; `app.stopped` does not promise that drain succeeded.
See [Deployment](37-deployment.md#shutdown-hooks).

## Events, middleware and durable jobs

| Requirement | Surface |
|-------------|---------|
| Synchronous notification to application extensions | `publish`, `on`, `@On` subscribers. |
| Early HTTP response or permission gate | Request middleware via `before`, or a rejecting start hook. |
| HTTP response transformation | `after` / `use`, or `request.response`. |
| Request-owned resource cleanup | `onRequestEnd`. |
| Long-lived resource shutdown | `onShutdown`. |
| Durable execution, retry and process-independent work | Background jobs. |

An event listener can enqueue durable work once the `jobs` section is
configured:

<!-- doctest:fragment context=app -->
```gb
gebweb.on(app, "order.placed", func(gebweb.Event event): void {
    let application = event.app as gebweb.GebwebApp;
    gebweb.enqueue(application, "send-receipt", {"orderId": event.payload["orderId"]});
});
```

Register the `send-receipt` handler before running its worker. Enqueueing durably
records the job when that call succeeds, but does not make a separate order
write and event publish atomic. Use an outbox or a deliberately shared
transaction when those operations must commit together. Do not launch
unobserved background work from a listener and assume it has durable delivery.
See [Background jobs](18-background-jobs.md).

## Configuration

An `events:` section (`events: {}`) in `config/services.yaml` attaches the
event bus at startup, as `gebweb.useEvents(app)` does; it has no other keys,
and `enabled: false` leaves the bus off. Subscribers registered before startup
or discovered with `@Tag("event.subscriber")` attach to it. See
[Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

| API | Contract |
|-----|----------|
| `events` section | Attach the bus at startup. |
| `gebweb.useEvents(app)` | The section in code: configure the bus if absent; preserve existing listeners. |
| `gebweb.registerEventSubscribers(app, instances)` | Register decorated methods on supplied instances; return the app. |
| `gebweb.publish(app, name, payload)` | Synchronously dispatch an exact event name; return `void`. |
| `gebweb.on(app, name, listener, priority = 0)` | Register a callable; return its integer ID. |
| `gebweb.off(app, id)` | Remove one listener registration; return whether it existed. |
| `gebweb.Event` | Context with name, payload, app and propagation control. |
| `gebweb.events.subscriberCount(config, name)` | Count registrations on an `EventConfig`, such as `app.eventConfig` after casting. |

The bus has no options dictionary; priority is the optional fourth argument to
`on`. Decorated subscribers have priority zero, and event names are exact
strings rather than wildcard patterns.

Related chapters: [Dependency injection](06a-dependency-injection.md),
[Middleware](09-middleware.md), [Plugins](16-plugins.md),
[Background jobs](18-background-jobs.md), [Authentication](40-authentication.md),
and [Deployment](37-deployment.md).
