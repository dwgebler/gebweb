# WebSockets and SSE

<!-- doctest:strict -->

Two ways to push data to clients:

- **Server-Sent Events (SSE)** stream events from server to browser over an
  ordinary HTTP response. The browser's `EventSource` reconnects on its own.
  Use it for one-way feeds: notifications, progress, live dashboards.
- **WebSockets** keep a two-way connection open. Use them when the client
  also sends messages: chat, collaborative editing, games.

| You want to | See |
|---|---|
| Send events from the server | [Server-Sent Events](#server-sent-events) |
| Hold a two-way conversation | [WebSockets](#websockets) |
| Change message size or timeouts | [Limits and timeouts](#limits-and-timeouts) |
| Connect from a page on another origin | [Allowed origins](#allowed-origins) |
| Send one message to many clients | [Broadcasting with a hub](#broadcasting-with-a-hub) |
| Require a login | [Authentication](#authentication) |
| Do other work while a socket is open | [Concurrent work in a handler](#concurrent-work-in-a-handler) |
| Broadcast from several app instances | [Broadcasting across instances](#broadcasting-across-instances) |
| Test either kind | [Testing](#testing) |

## Server-Sent Events

A route marked `@Sse` returns a list of event frames, built with `web.sse`,
and Gebweb sends them as a `text/event-stream` response:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import web.sse as sse;

@Controller("/jobs")
class JobEvents {
    @Get("/{id}/events")
    @Sse
    func events(string id): list<string> {
        return [
            sse.named("progress", "50"),
            sse.event("done", "job ${id} finished", {"id": "2"}),
        ];
    }
}

let r = gebweb.TestClient(gebweb.app()).get("/jobs/42/events");
io.println(r.headers["Content-Type"]);
io.print(r.text());
```

Output:

```text
text/event-stream; charset=utf-8
event: progress
data: 50

id: 2
event: done
data: job 42 finished

```

| Helper | Frame |
|--------|-------|
| `sse.data(body)` | `data: body` |
| `sse.named(name, body)` | `event: name` and `data: body` |
| `sse.event(name, body, {"id": ..., "retry": ...})` | an event with an id and a reconnect delay |
| `sse.comment(text)` | `: text`, ignored by clients; useful as a keep-alive |
| `sse.retry(ms)` | `retry: ms`, the client's reconnect delay |

`@Sse` sends the frames it is given and ends the response, which suits a
snapshot of recent events. For a feed that stays open and pushes events as
they happen, stream them yourself:

<!-- doctest:fragment context=controller -->
```gb
@Get("/ticks")
func ticks(): dict<string, any> {
    return this.stream(func(http.StreamHandle handle): void {
        for (i in 1..4) {
            http.streamWrite(handle, "data: tick ${i}\n\n");
            http.streamFlush(handle);
        }
        http.streamClose(handle);
    }, {"contentType": "text/event-stream; charset=utf-8"});
}
```

A streaming handler holds its connection, and a server slot, until it
returns, so end it when the client disconnects or the feed is done.

## WebSockets

A route marked `@WebSocket` upgrades the connection and calls the handler
with it. The handler owns the conversation: it reads and sends until the
client goes away.

<!-- doctest:fragment context=script -->
```gb
import web.websocket as ws;

@Controller("/ws")
class EchoController {
    @Get("/echo")
    @WebSocket
    func echo(ws.Connection conn): void {
        try {
            while (true) {
                conn.sendText("echo: ${conn.readText()}");
            }
        } catch (IOError e) {
            /* The client disconnected. */
        }
    }
}
```

- The handler takes a single `web.websocket.Connection`; path, query and body
  binding do not apply.
- `readText()` blocks until a message arrives and raises an `IOError` when
  the client disconnects, so end the loop by catching it. An empty string is
  an ordinary message.
- The connection closes when the handler returns.
- Import the module under an alias such as `ws`: the name `websocket` is the
  native module.

| Method | Purpose |
|--------|---------|
| `readText(): string` / `readBytes(): bytes` | Wait for the next text or binary message. |
| `readJson(): any` | Read a text message as JSON. |
| `sendText(string)` / `sendBytes(bytes)` / `sendJson(any)` | Send a message. |
| `close()` | Close the connection; call it once. |

### Limits and timeouts

| Server option | Default | Effect |
|---------------|---------|--------|
| `maxWebSocketMessageBytes` | 1 MiB | A larger incoming message closes the connection; `0` means no limit. |
| `webSocketPingIntervalMs` | 25000 | How often the server pings each client. |
| `webSocketIdleTimeoutMs` | 60000 | A read with no message or pong for this long fails. |
| `webSocketWriteTimeoutMs` | 10000 | A send that cannot complete in this time fails. |

Set them in the `server` options of `gebweb.cli` (or the options of `serve` and
`listen`), or in the `server` section of `config/services.yaml`; `0` disables a
timeout. A timeout raises `TimeoutError`, which is an `IOError`, so the read
loops in this chapter end cleanly. Each open WebSocket holds a server slot for
its whole life; see
[Database connections](06b-database-connections.md#server-limit).

### Allowed origins

A browser sends an `Origin` header when a page opens a WebSocket. The server
accepts the upgrade when that origin's host is the host the request was sent
to and refuses it with `403` otherwise, so a page on another site cannot open
a socket that carries your users' cookies. Clients that send no `Origin`, such
as other servers, are accepted.

When the page is served from another origin, such as a separate frontend or a
development server, list it in `webSocketAllowedOrigins`:

<!-- doctest:file config/services.yaml -->
```yaml
server:
  webSocketAllowedOrigins:
    - https://app.example.com
    - http://localhost:5173
```

Each entry is a scheme, host and optional port; a path, query or other scheme
fails when the configuration loads. Matching ignores letter case and the
scheme's default port (`:443`, `:80`) but is otherwise exact: the entry above
does not allow `http://app.example.com` or `https://app.example.com:8443`.
The `cors` section does not apply to WebSocket upgrades.

## Broadcasting with a hub

A WebSocket handler runs once per connection. To send a message to many
connections, such as everyone in a chat room, keep them in a `gebweb.Hub`.
A hub accepts any subscriber with a `sendText(string)` method:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Inbox {
    string name;
    list<string> received = [];

    func Inbox(string name) {
        this.name = name;
    }

    func sendText(string message): void {
        this.received.push(message);
    }
}

let hub = gebweb.Hub();
let ada = Inbox("ada");
let lin = Inbox("lin");
let adaSub = hub.join(ada);
hub.join(lin);

hub.broadcast("welcome");
hub.broadcastExcept("ada: hi", adaSub);
hub.leave(adaSub);
hub.broadcast("ada left");

io.println("${hub.size()} connected");
hub.close();
io.println("ada: ${ada.received}");
io.println("lin: ${lin.received}");
```

Output:

```text
1 connected
ada: ["welcome"]
lin: ["welcome", "ada: hi", "ada left"]
```

A chat handler joins its connection to the hub, broadcasts what it reads and
leaves in `finally`. The hub is a shared service, so the container builds one
and gives the same instance to every controller that asks for it:

<!-- doctest:fragment context=script -->
```gb
import web.websocket as ws;

@Controller("/ws")
class ChatController {
    gebweb.Hub hub;

    func ChatController(gebweb.Hub hub) {
        this.hub = hub;
    }

    @Get("/chat")
    @WebSocket
    func chat(ws.Connection conn): void {
        let sub = this.hub.join(conn);
        try {
            while (true) {
                this.hub.broadcastExcept(conn.readText(), sub);
            }
        } catch (IOError e) {
            /* The client disconnected. */
        } finally {
            this.hub.leave(sub);
        }
    }
}
```

`leave` is safe to call twice, and a subscriber whose send fails is dropped
automatically. For several rooms, keep a hub per room in a shared service,
using a `store.Store` so concurrent handlers can create rooms safely.

### Live SSE from a hub

`gebweb.sseHub(hub, opts)` returns a streaming `text/event-stream` response that
joins `hub` and sends each broadcast as an SSE frame until the client
disconnects or the hub closes. `gebweb.shutdown` closes the app's shared hub
before it drains the listeners, so open feeds end at once instead of holding
shutdown until its timeout. Browsers that cannot hold a WebSocket open, or only
need to listen, read the same hub with `EventSource`:

<!-- doctest:fragment context=script -->
```gb
@Controller("/feed")
class FeedController {
    gebweb.Hub hub;

    func FeedController(gebweb.Hub hub) {
        this.hub = hub;
    }

    @Get("/events")
    func events(): dict<string, any> {
        return gebweb.sseHub(this.hub, {"event": "widget"});
    }
}
```

| Option | Default | Meaning |
|--------|---------|---------|
| `event` | none | The `event:` name of every frame; without it clients get `message` events. |
| `keepAliveMs` | `15000` | How often a `: keep-alive` comment is sent, so proxies keep the connection open and a closed client is noticed. |
| `retryMs` | none | Sent first as `retry:`, the client's reconnect delay. |

The response sets `Cache-Control: no-cache` and `X-Accel-Buffering: no` so
proxies pass frames on as they are written. Each open feed holds a server
slot, as any streaming response does. The client leaves the hub when a write
to it fails, which the next broadcast or keep-alive finds out.

### Authentication

`@Auth`, `@RequiresRole` and the other gates apply to `@WebSocket` and
streaming routes as to any other: they run before the upgrade or the first
byte, so an unauthenticated client gets 401 (403 for a failed role check) and
no connection. A browser sends its session cookie with the upgrade request,
which suits session sign-in; a non-browser client sends its token in the
`Authorization` header of the upgrade request. Browsers cannot set headers on
a WebSocket or `EventSource`, so pages rely on the cookie, and the
[allowed origins](#allowed-origins) check stops other sites' pages from using
it.

<!-- doctest:fragment context=script -->
```gb
import web.websocket as ws;

@Controller("/ws")
class PrivateChat {
    @Get("/chat")
    @WebSocket
    @Auth
    func chat(ws.Connection conn): void {
        conn.sendText("signed in");
    }
}
```

## Concurrent work in a handler

A WebSocket handler often has other work to do alongside reading: forward
messages from a broker, send heartbeats, push notifications. Run that work in
tasks started with `async.run`, under these rules:

- **Send from any task.** Sends on one connection are serialised, so tasks,
  other handlers and hubs can all send at once.
- **Read from one task.** Keep a single read loop per connection, normally the
  handler itself.
- **Stop the reader by closing.** `conn.close()` from any task makes a waiting
  `readText()` raise, ending the read loop.
- **Clean up in `finally`.** Close the channels you created and await the
  tasks you started, so none outlive the connection.

A send blocks once the client's network buffer is full, until the write timeout
fails it. So that one slow client cannot stall everyone, the hub gives each
subscriber a bounded send queue drained by its own writer task:

- **`broadcast`** only queues, and returns the number of subscribers it queued
  for.
- **A full queue** (64 messages by default) drops the subscriber: it leaves the
  hub, its pending messages are discarded and the hub calls its `close()`, so
  the read loop of a dropped WebSocket raises and its `finally` runs. A
  subscriber whose send fails is dropped the same way.
- **`leave` and `hub.close()`** (which leaves every subscriber) wait for
  messages already queued to be delivered. `hub.close()` then calls each
  subscriber's `close()`, and closes any connection that joins afterwards
  straight away.

Set the queue length with `queueSize` in the `broadcast` section (see
[Configuring the shared hub](#configuring-the-shared-hub)).
`queueSize: 0` sends directly on the broadcasting task, one subscriber at a
time, with no queue.

## Broadcasting across instances

A hub reaches the connections of its own process only. When the app runs as
several instances behind a load balancer, give the hub a backplane: each
`broadcast` is delivered locally as before and also published on the
backplane, and every other instance's hub delivers it to its own
subscribers. Local-only stays the default.

Each hub has an instance id (random unless you set `instanceId`) and ignores
backplane messages carrying its own id, so the sender's subscribers get a
message once. `broadcastExcept` excludes the subscriber on the sending
instance only. Messages arriving from the backplane go through the same
bounded per-subscriber queues, so a slow connection is still dropped rather
than stalling the hub.

Two hubs on a shared in-process backplane behave like two instances:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Inbox {
    list<string> received = [];

    func sendText(string message): void {
        this.received.push(message);
    }
}

let backplane = gebweb.memoryBackplane();
let web1 = gebweb.newHub({"backplane": backplane, "instanceId": "web-1"});
let web2 = gebweb.newHub({"backplane": backplane, "instanceId": "web-2"});
let ada = Inbox();
let lin = Inbox();
web1.join(ada);
web2.join(lin);

io.println(web1.broadcast("deploy finished"));
web1.close();
web2.close();
io.println("ada: ${ada.received}");
io.println("lin: ${lin.received}");
```

Output:

```text
1
ada: ["deploy finished"]
lin: ["deploy finished"]
```

`broadcast` still returns the number of local subscribers it queued for.
A failed publish is logged as a warning; local delivery is unaffected.

### Configuring the shared hub

A `broadcast:` section in `config/services.yaml` registers, when the app
starts, the hub that controllers receive when they ask for a `gebweb.Hub`; no
setup code is needed. To fan out through a broker topic from the `messaging`
module:

<!-- doctest:file config/services.yaml -->
```yaml
broadcast:
  backplane: messaging
  topic:
    driver: rabbitmq
    url: "%env(AMQP_URL)%"
    topic: chat.broadcast
  channel: chat
  instanceId: "%env(HOSTNAME)%"
```

`gebweb.broadcastHub(app)` applies the section on first use. A backplane
object built in code has no section form: pass it to
`gebweb.useBroadcast(app, {"backplane": gebweb.messagingBackplane(topic)})`,
which replaces the section; `gebweb doctor` reports the section such a call
overrides.

| Option | Default | Meaning |
|--------|---------|---------|
| `backplane` | `local` | `local` (no backplane), `memory` (hubs in this process), `messaging` (with `topic`), `redis` (with `redis`), a `gebweb.Backplane`, or `"@service-id"`. |
| `topic` | none | For `messaging`: options for `messaging.topic`, a topic handle, or `"@service-id"`. |
| `redis` | none | For `redis`: a `host:port` address, `gebweb.redisBackplane` options, or `"@service-id"` of a `gebweb.redisPool`. With neither `redis` nor `client`, the default client of the [`redis` section](29c-backend-sections.md#redis-clients). |
| `client` | none | For `redis`: a client of the `redis` section, instead of `redis`. |
| `channel` | `gebweb.broadcast` | The backplane channel the hub publishes and listens on. |
| `instanceId` | random | This instance's id; echoes carrying it are dropped. Keep it unique per instance. |
| `queueSize` | `64` | Per-subscriber queue length, as for `newHub`. |
| `restartDelayMs` | `1000` | For `messaging` and `redis`: the wait before resubscribing after the subscription fails. |

The messaging backplane carries every channel over the one topic. Built from
topic options, it opens separate publishing and subscribing handles and
resubscribes after a broker failure; given a topic handle, it uses that
handle for both and stops listening if the subscription ends. A backplane
that `useBroadcast` builds is closed by `gebweb.shutdown`.

### Redis backplane

`backplane: redis` carries hub messages over Redis pub/sub, so instances
that already share a Redis server need no broker:

<!-- doctest:skip replaces the messaging example's config/services.yaml -->
```yaml
redis:
  url: "redis://localhost:6379/0"
broadcast:
  backplane: redis
  instanceId: "%env(HOSTNAME)%"
```

How it behaves:

- **Channels.** Like the messaging backplane, it carries every hub channel over
  one Redis channel (`channel`, default `gebweb.broadcast`), and each hub keeps
  the messages for its own channel.
- **Connections.** Publishing goes through a connection pool. Listening uses a
  dedicated connection, because a subscribed Redis connection cannot run other
  commands.
- **Startup.** The first hub to attach subscribes before `useBroadcast` returns,
  so a message published straight away is not missed. When Redis is unreachable
  at startup, local delivery still works, a warning is logged and the backplane
  keeps retrying.
- **Lost connections.** If Redis drops the listening connection, the backplane
  reconnects after `restartDelayMs` and resubscribes. Messages published while
  it was disconnected are not replayed.

With a `redis` section the backplane publishes through its default client, or
the client named by `client`. The `redis` setting instead takes `address` with
`password`, `db`, `poolSize` and `tls`, or `pool`: a `gebweb.redisPool` (also
accepted as `"@service-id"`) shared with the Redis cache store and rate limiter.
In code, build one with `gebweb.redisBackplane({"address": "localhost:6379"})`;
`isListening()` reports whether its subscription is live, and `close()` stops
listening without closing a shared pool.

### Rooms

`hub.withChannel(name)` returns a hub on another channel that shares the
backplane, instance id and queue size, so each room is fanned out
separately:

<!-- doctest:fragment context=script -->
```gb
let lobby = gebweb.newHub({"backplane": gebweb.memoryBackplane()});
let room = lobby.withChannel("room:42");
room.broadcast("only room 42 sees this");
room.close();
lobby.close();
```

Keep one hub per room per instance, for example in a `store.Store` keyed by
room name, and close a hub when its room is no longer needed.

### Custom transports

A backplane implements `gebweb.Backplane`: `publish(channel, payload)`,
`subscribe(channel, handler)` returning an id, `unsubscribe(id)` and
`close()`. `publish` must reach every subscriber of the channel on every
instance, including the publisher's own; the hub drops its own echoes.

## Testing

`TestClient` runs `@Sse` routes, as above, but it cannot perform a WebSocket
handshake or read a stream as it is written. Test hubs directly
with in-memory subscribers, as in the hub example, and test the wire
behaviour against a real server started with `gebweb.listen`, using
`websocket.connect(url)` or `http.fetchStream(url)` as the client.
A client's connect call can return before the server's handler has joined the
hub, so call `hub.waitForSize(count)` before broadcasting. It returns as soon
as the hub has exactly `count` subscribers and throws `TimeoutError` after
`timeoutMs` (default 10000).

## Reference

- `@Sse`: the handler returns `list<string>` frames built with `web.sse`.
- `@WebSocket`: the handler takes one `web.websocket.Connection`.
- `this.stream(handler, opts)` / `gebweb.stream(handler, opts)`: write a
  response as it is produced; see [Responses](04-responses.md#streaming).
- `gebweb.sseHub(hub, {event, keepAliveMs, retryMs})`: a live SSE response
  fed by a hub; see [Live SSE from a hub](#live-sse-from-a-hub).
- `gebweb.Hub`: `join(subscriber)`, `leave(sub)`, `broadcast(message)`,
  `broadcastExcept(message, sub)`, `size()`, `waitForSize(count, timeoutMs)`,
  `withChannel(name)`, `close()` (which also stops receiving from the
  backplane); also `gebweb.newHub({queueSize, backplane, channel, instanceId})`.
- `gebweb.useBroadcast(app, opts)` / `gebweb.broadcastHub(app)`: the shared
  hub, configured from the `broadcast:` section.
- `gebweb.memoryBackplane()`, `gebweb.messagingBackplane(topic, opts)`,
  `gebweb.redisBackplane(opts)` and the `gebweb.Backplane` interface.
