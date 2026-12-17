# Middleware

<!-- doctest:strict -->

Middleware handles concerns that apply across routes: CORS, security
headers, request ids, logging, compression, rate limiting, blocking attacks.
It runs in two phases around routing and the handler:

- **Request phase** (`gebweb.before`): runs before routing, highest
  [priority](#order-and-priority) first and in registration order within a
  priority. Each function receives the request and returns `null` to continue
  or a response to answer the request right there.
- **Response phase** (`gebweb.use`, alias `gebweb.after`): runs after the
  handler, in the reverse order. Each function receives the request
  and the response and returns the response to send. For a WebSocket upgrade
  or a `gebweb.stream` response, headers it adds are kept along with the
  upgrade or stream, as long as it returns the same status; returning a
  different status replaces the upgrade or stream with that response.

## Writing middleware

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

@Controller("/status")
class StatusController {
    @Get("")
    func status(): dict<string, any> {
        return {"ok": true};
    }
}

func maintenance(gebweb.Request req): ?http.Response {
    if (req.header("X-Maintenance") == "1") {
        return http.response("Down for maintenance", 503);
    }
    return null;
}

func tagFirst(gebweb.Request req, http.Response res): http.Response {
    return res.withHeader("X-Order", "${res.header("X-Order") ?? ""}first");
}

func tagSecond(gebweb.Request req, http.Response res): http.Response {
    return res.withHeader("X-Order", "${res.header("X-Order") ?? ""}second,");
}

let app = gebweb.app();
gebweb.before(app, maintenance);
gebweb.use(app, tagFirst);
gebweb.use(app, tagSecond);

let client = gebweb.TestClient(app);
let ok = client.get("/status");
io.println("${ok.status} ${ok.headers["X-Order"]}");
let down = client.request("GET", "/status", null, {"X-Maintenance": "1"});
io.println("${down.status} ${down.text()} ${down.headers["X-Order"]}");
```

Output:

```text
200 second,first
503 Down for maintenance second,first
```

- The request-phase `maintenance` answered the second request itself, so the
  route never ran, but response-phase middleware still applied to its answer.
- The response phase runs in reverse: `tagSecond`, registered last, ran
  first.
- Responses are immutable: `withStatus`, `withHeader` and `withBody` return a
  changed copy. Read them with `status()`, `header(name)` and `body()`.

Middleware also runs for requests served by
[`useStaticAssets`](26-assets.md#middleware), so a gate that rejects
anonymous requests rejects anonymous asset requests too.

### Cleanup that always runs

Response middleware does not run when a handler throws an unexpected error or
when no route matches. Release request-owned resources in a request
finalizer instead:

<!-- doctest:fragment context=app -->
```gb
gebweb.onRequestEnd(app, func(dict<string, any> request): void {
    let handle = request["uploadTempFile"];
    if (handle != null) {
        io.remove(handle as string);
    }
});
```

Finalizers receive the raw request dictionary and run in reverse
registration order after every request: static files, middleware
short-circuits, 404s, admission rejections and exceptions included. They
cannot change the response. An exception in one is logged and the others still
run. Register them during startup.

## Order and priority

`gebweb.before`, `gebweb.use` and `gebweb.after` take an optional options dict:

| Option | Default | Meaning |
|--------|---------|---------|
| `priority` | `0` | Higher runs earlier in the request phase and later in the response phase. Equal priorities keep registration order. |
| `name` | none | Lets earlier middleware skip this one. |

Framework middleware has fixed priorities, from `requestContext` at 1100 down
to `profilerBar` at 100, listed under
[middleware order](29-services-yaml.md#middleware-order). Application
middleware without a priority runs inside all of it. A priority between two
framework entries places middleware between them: 950 runs after
`serverTiming` and before `security`.

Request-phase middleware can skip named middleware that has not run yet with
`req.skipMiddleware(...)`, for the rest of that request. It skips both phases
of the named middleware, framework or application; the framework names are
the section names, such as `security` or `etag`. Unnamed middleware always
runs. Each skip is logged at debug level, as in the first output line
below; set `logger.level` to `info` to silence it.

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

@Controller("/status")
class StatusController {
    @Get("")
    func status(): dict<string, any> {
        return {"ok": true};
    }
}

func trusted(gebweb.Request req): ?http.Response {
    if (req.header("X-Internal") == "1") {
        req.skipMiddleware("audit");
    }
    return null;
}

func audit(gebweb.Request req, http.Response res): http.Response {
    return res.withHeader("X-Audited", "yes");
}

let app = gebweb.app();
gebweb.use(app, audit, {"name": "audit"});
gebweb.before(app, trusted, {"priority": 950});

let client = gebweb.TestClient(app);
let outside = client.get("/status");
let internal = client.request("GET", "/status", null, {"X-Internal": "1"});
io.println(outside.headers["X-Audited"] ?? "-");
io.println(internal.headers["X-Audited"] ?? "-");
```

Output:

```text
gebweb: middleware skipped: audit
yes
-
```

An unknown option, a non-int `priority` or a non-string `name` raises
`ValueError` when the middleware is registered.

## Middleware classes

`@Middleware` registers a class as application middleware. The class
implements `gebweb.RequestMiddleware`, `gebweb.ResponseMiddleware` or both;
each `handle` method is one phase:

| Interface | Method |
|-----------|--------|
| `gebweb.RequestMiddleware` | `func handle(gebweb.Request request): ?gebweb.Response` |
| `gebweb.ResponseMiddleware` | `func handle(gebweb.Request request, gebweb.Response response): gebweb.Response` |

`gebweb.discover(app)` finds the classes, builds each once through the
container, so its constructor can take services, and registers each phase it
implements. The decorator takes the same `priority` and `name` options as
`gebweb.before`:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/status")
class StatusController {
    @Get("")
    func status(): dict<string, any> {
        return {"ok": true};
    }
}

@Middleware({"priority": 50, "name": "poweredBy"})
class PoweredBy implements gebweb.ResponseMiddleware {
    func handle(gebweb.Request request, gebweb.Response response): gebweb.Response {
        return response.withHeader("X-Powered-By", "gebweb");
    }
}

let app = gebweb.app();
gebweb.discover(app);

let response = gebweb.TestClient(app).get("/status");
io.println(response.headers["X-Powered-By"]);
```

Output:

```text
gebweb
```

A `@Middleware` class that implements neither interface fails discovery with
`ValueError`. The same classes attach to individual routes; see
[per-route overrides](#per-route-overrides).

## Built-in middleware

| Middleware | Phase | Purpose |
|------------|-------|---------|
| `gebweb.cors(opts)` | `use` | Cross-origin headers and preflight answers |
| `gebweb.securityHeaders(opts)` | `use` | Basic security headers; see [Security headers](27-security.md) for the `security` section |
| `gebweb.requestId()` | `use` | Echo or generate `X-Request-ID` |
| `requestContext` section | both | Correlation id on the request, response and logs |
| `gebweb.requestLog(opts)` | `use` | One log entry per request |
| `gebweb.compress(opts)` | `use` | Gzip response bodies |
| `etag` section | `use` | ETags and 304 revalidation |
| `serverTiming` section | both | `Server-Timing` header |
| `gebweb.rateLimit(opts)` | `before` | Per-client token bucket, per process |
| `gebweb.redisRateLimit(opts)` | `before` | Per-client token bucket shared through Redis |
| `gebweb.abuseGuard(opts)` | `before` | Ban clients that probe for credentials and admin panels |
| `gebweb.waf(opts)` | `before` | Block injection and traversal payloads |
| `admissionControl` section | around dispatch | Shed load above a concurrency limit |

The factories are also available from `gebweb.middleware` and are registered
in code. The sections go in `config/services.yaml`, and `cors`, `rateLimit`,
`abuseGuard` and `waf` have sections too; see [Configuration](#configuration).

### CORS

Browsers block a page from calling an API on another origin unless the API
allows it with CORS headers. For requests with a JSON body or custom headers,
the browser first sends an `OPTIONS` preflight; `gebweb.cors` answers it:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/api")
class OrdersApi {
    @Post("/orders")
    func create(): dict<string, any> {
        return {"created": true};
    }
}

let app = gebweb.app();
gebweb.use(
    app,
    gebweb.cors({
        "origin": "https://app.example.com",
        "methods": ["GET", "POST"],
        "headers": ["Content-Type", "Authorization"],
        "credentials": true,
        "maxAge": 600,
    })
);

let client = gebweb.TestClient(app);
let pre = client.request("OPTIONS", "/api/orders", null, {
    "Origin": "https://app.example.com",
    "Access-Control-Request-Method": "POST",
});
io.println(
    "${pre.status} ${pre.headers["Access-Control-Allow-Origin"]} max-age=${pre.headers["Access-Control-Max-Age"]}"
);
let post = client.request("POST", "/api/orders", {}, {"Origin": "https://app.example.com"});
io.println("${post.status} ${post.headers["Access-Control-Allow-Methods"]}");
```

Output:

```text
204 https://app.example.com max-age=600
200 GET,POST
```

| Option | Default | Meaning |
|--------|---------|---------|
| `origin` | `"*"` | The allowed origin, sent as `Access-Control-Allow-Origin`, or a list of allowed origins. |
| `methods` | `GET,POST,PUT,PATCH,DELETE,OPTIONS` | Allowed methods. |
| `headers` | `Content-Type,Authorization` | Allowed request headers. |
| `credentials` | `false` | Send `Access-Control-Allow-Credentials: true`, allowing cookies. |
| `maxAge` | none | Seconds the browser may cache a preflight answer. |

With a list, a request whose `Origin` is in the list gets it back as
`Access-Control-Allow-Origin`; any other origin gets no CORS headers, so the
browser blocks the call. Each listed origin is `scheme://host[:port]` without a
path, as browsers send it. The response carries `Vary: Origin`, so caches keep
one copy per origin. `credentials: true` needs explicit origins, since browsers
refuse credentials with `*`. An unknown option, a wrong type or an invalid
origin raises `ValueError` when `gebweb.cors` is called. For CORS on some
routes only, see [Per-route overrides](#per-route-overrides).

The `cors` section, or `gebweb.useCors(app, opts)`, installs the same policy
ahead of the request guards, at priority 850: a preflight is answered before
the abuse guard, rate limit and WAF see it, and their 403 and 429 refusals
carry the CORS headers, so a browser client can read them. The origin can come
from the environment:

```yaml
cors:
  origin: "%env(CORS_ORIGIN:-*)%"
  credentials: false
  maxAge: 600
```

### Security headers

`gebweb.securityHeaders({})` adds `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY` and `Referrer-Policy: strict-origin-when-cross-origin`;
`extra` adds or replaces headers. For a full policy including CSP with
per-request nonces and HSTS, use the `security` section from
[Security headers](27-security.md) instead.

### Request ids and correlation

`gebweb.requestId()` echoes an incoming `X-Request-ID`, or generates one, on
every response. An incoming id is used only if it is 1 to 128 letters, digits,
`.`, `_` or `-`; any other value is replaced with a generated one. A `requestContext` section goes further: the id is also
available to handlers and attached to their log entries:

<!-- doctest:file config/services.yaml -->
```yaml
requestContext: {}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/orders")
class OrderController {
    @Get("/{id}")
    func show(gebweb.Request req, int id): dict<string, any> {
        return {"order": id, "requestId": req.requestId()};
    }
}

let app = gebweb.app();
let r = gebweb.TestClient(app).request("GET", "/orders/7", null, {"X-Request-Id": "trace-abc"});
io.println("${r.text()} ${r.headers["X-Request-Id"]}");
```

Output:

```text
{"order":7,"requestId":"trace-abc"} trace-abc
```

`gebweb.requestLogger(req)` returns a logger whose entries carry the id. Pass
the id on to outbound calls and job payloads yourself, for example with
`http.request(url).withHeader("X-Request-Id", req.requestId())`.

### Request log

`gebweb.requestLog({})` logs one structured entry per request through the
`log` module; `{"logger": gebweb.logger(app)}` sends it through the framework
logger. Installing it replaces the one-line-per-request log written in the
dev environment; see [Deployment](37-deployment.md#logging).

### Compression

`gebweb.compress({"minBytes": 1024})` gzips response bodies when the client
accepts gzip and the body is at least `minBytes` (default 1024), adding
`Content-Encoding: gzip` and `Vary: Accept-Encoding`. Images, audio, video,
archives and `application/octet-stream` are skipped; `skipContentTypes` adds
more content-type prefixes to skip. Files sent with `gebweb.file` are streamed
and not compressed; precompress static assets instead
([Assets](26-assets.md)).

### ETags

An `etag` section tags 2xx responses
with a SHA-256 ETag and answers a GET or HEAD whose `If-None-Match` matches
with an empty 304. Keys and options:
`minBytes` (default 0) and `maxBytes` (default 1048576) bound which bodies are
hashed, and `weak` (default `true`) chooses weak or strong tags. Responses
that already carry an ETag are left alone. `gebweb.etag(opts)` is the same as
a middleware to register with `gebweb.use`.

### Server timing

A `serverTiming` section adds a
`Server-Timing` header that browser developer tools show as a request
waterfall. Handlers add entries through the
raw request:

<!-- doctest:fragment context=controller -->
```gb
@Get("/report")
func report(gebweb.Request req): dict<string, any> {
    let rows = gebweb.measureTiming(req.toDict(), "db.query", func(): any { return [1, 2, 3]; });
    gebweb.recordTiming(req.toDict(), "render", 4);
    return {"rows": rows};
}
```

`measureTiming(request, label, fn)` times a function and records the result;
`recordTiming(request, label, ms)` records a value you measured. Characters a
header label cannot contain become underscores.

### Rate limiting

`gebweb.rateLimit(opts)` gives each client a token bucket: up to `burst`
requests at once, refilled at `perSecond`. An empty bucket answers 429 with
`Retry-After`:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(app, gebweb.rateLimit({"perSecond": 20, "burst": 40}));
```

| Option | Default | Meaning |
|--------|---------|---------|
| `perSecond` | `10` | Refill rate. |
| `burst` | `perSecond * 2` | Bucket size. |
| `keyFn` | client IP | `func(gebweb.Request): string` choosing the bucket. |
| `message` | `"rate limit exceeded"` | The 429 `detail`. |

An unknown option or a value out of range raises `ValueError` when
`gebweb.rateLimit` is called. The default key is the client IP as resolved through `trustedProxies`, so a
direct client cannot spoof it with `X-Forwarded-For`; IPv6 clients share a
bucket per /64 network, since one host usually controls a whole /64.
`gebweb.middleware.rateLimitClientKey(ip)` returns that default key for a
custom `keyFn` to build on. Idle buckets are swept, so memory stays bounded.
Refills are timed on the process's monotonic clock, so a system clock
adjustment cannot refill or starve a bucket early.

Each process keeps its own buckets. With several instances, use
`gebweb.redisRateLimit`, which keeps the buckets in Redis so the limit applies
across the fleet, at the cost of a Redis round trip per request. Refills are
timed by the Redis server's clock, so the instances' own clocks need not agree:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(
    app,
    gebweb.redisRateLimit({"address": "localhost:6379", "perSecond": 50, "burst": 100})
);
```

| Option | Default | Meaning |
|--------|---------|---------|
| `address` | required | Redis `host:port`. |
| `perSecond`, `burst`, `keyFn`, `message` | as `rateLimit` | |
| `failOpen` | `true` | On a Redis error, allow the request (`true`) or answer 503 (`false`). |
| `prefix` | `"rl:"` | Redis key prefix. |
| `pool` | none | A shared `gebweb.redisPool(...)`. |
| `poolSize`, `password`, `db` | `8`, none, `0` | Connection settings when no `pool` is given. |
| `logger` | none | `func(string): void` for warnings. |

The `rateLimit` section, or `gebweb.useRateLimit(app, opts)`, installs either
limiter at priority 700, between the abuse guard and the WAF. It takes
`perSecond`, `burst` and `message`, a `hooks.keyFn` class implementing
`gebweb.ClientKey`, and `driver`: `memory` (the default) or `redis`, which uses
a client of the `redis` section (`client`, `default` unless named) with
`prefix` and `failOpen`, and logs Redis errors through the app logger:

```yaml
redis:
  url: "redis://localhost:6379/0"
rateLimit:
  driver: redis
  perSecond: 20
  burst: 40
```

### Abuse guard

`gebweb.abuseGuard(opts)`, or the `abuseGuard` section, bans clients that
probe for credential files, VCS directories and admin panels, after 3 probes
within 10 minutes by default:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(app, gebweb.abuseGuard({"threshold": 1, "banSeconds": 3600}));
```

Probes match on path segment boundaries, against the path and the raw path
decoded once; cross-site and subresource requests never count. See
[The abuse guard](27a-waf.md#the-abuse-guard) for the matching rules, the
options and the built-in probe list.

### Connection blocklist

A banned client still costs a connection, a TLS handshake and a parsed
request before the 403. Share a `net.IpSet` between the abuse guard or WAF and
the server, and the server drops banned clients as soon as they connect:

<!-- doctest:fragment context=app -->
```gb
let blocklist = net.ipSet(["203.0.113.0/24"]);
gebweb.before(app, gebweb.abuseGuard({"blocklist": blocklist}));
gebweb.before(app, gebweb.waf({"ban": {"threshold": 3, "banSeconds": 900}, "blocklist": blocklist}));
gebweb.cli(app, {"name": "orders", "server": {"ipBlocklist": blocklist}});
```

A guard installed by its section or by `useWaf` / `useAbuseGuard` with
`blocklist: true` bans into the app's own set, `gebweb.blocklist(app)`, and
`gebweb.cli`, `serve` and `listen` pass that set as `ipBlocklist` unless the
server options name one.

The server also checks each request on a kept-alive connection, so a client
banned mid-connection is cut off at its next request. Behind a load balancer,
list it in `trustedProxies` so the forwarded client address is checked. Bans
leave the set after `banSeconds`.

### Admission control

An `admissionControl` section answers 503 with `Retry-After: 1`, before any
middleware or handler, while `maxConcurrent` requests are already in
progress:

```yaml
admissionControl:
  maxConcurrent: 200
```

Unlike `rateLimit` it is one shared limit, protecting the process rather than
limiting a client. `onOverload`, a function returning a response, replaces
the 503; it is a callable, so it needs the code form,
`gebweb.useAdmissionControl(app, opts)`, which replaces the section:

<!-- doctest:fragment context=app -->
```gb
gebweb.useAdmissionControl(app, {
    "maxConcurrent": 200,
    "onOverload": func(): any { return http.jsonResponse({"error": "server busy"}, 503); },
});
```

The slot is released even when the request fails. Choose `maxConcurrent` from
measured memory per request under load. How it relates to the server's own
limit and the database pool is covered in
[Database connections](06b-database-connections.md#requests-connections-and-queues).

### Web application firewall

`gebweb.waf(opts)`, or the `waf` section, inspects each request for attack
payloads and protocol anomalies and answers 403 Problem Details on a match:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/search")
class SearchController {
    @Get("")
    func search(string q): dict<string, any> {
        return {"q": q};
    }
}

let app = gebweb.app();
gebweb.before(app, gebweb.waf({"rules": ["sqli", "xss", "traversal"]}));
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=garden+chairs").status);
io.println(client.get("/search?q=1%27+UNION+SELECT+password+FROM+users--").status);
```

Output:

```text
200
[waf] rule=sqli target=query action=block ip=127.0.0.1 method=GET path=/search
403
```

Start it in `log` mode and tune it before blocking. The
[WAF chapter](27a-waf.md) covers what is inspected, rolling out, targets,
scopes and exclusions, custom rules and checks, bans and every option.

## Per-route overrides

`@RateLimit(perSecond, burst)`, `@Cors({...})` and `@MaxBody(bytes)` apply a
policy to one route, or to every route of a controller when placed on the
class; [`@Waf({...})`](27a-waf.md#route-policies-with-waf) narrows the WAF the
same way:

<!-- doctest:fragment context=script -->
```gb
class LoginInput {
    string email;
    string password;
}

@Controller("/auth")
class AuthController {
    @Post("/login")
    @RateLimit(5, 10)
    func login(@Body LoginInput input): dict<string, any> {
        return {"ok": true};
    }
}

@Controller("/admin")
@Cors({"origin": "https://admin.example.com"})
class AdminController {
    @Get("/users")
    func users(): list<string> {
        return [];
    }
}
```

- A method decorator replaces the class one for that route.
- A class `@RateLimit` gives each route its own bucket at that rate.
- `@Cors` takes the same options as `gebweb.cors`; each `@Cors` route also
  answers its preflight unless the app declares an `@Options` route for it.
- Class decorators are not inherited; a subclass repeats them.
- They add to app-wide middleware: a global `rateLimit` of 100 per second and
  `@RateLimit(5, 10)` on `/login` both apply.

`@Middleware(SomeClass, ...)` on a controller or method runs
[middleware classes](#middleware-classes) for those routes only, after
routing. Class-level middleware wraps method-level middleware, and both add to
app-wide middleware. Each class is built once through the container on the
first matching request, and that instance serves every request, like a
singleton service: it may hold services, and shared writes need the same care
as in a controller. Request phases run in order until one answers; every
response phase then runs in reverse, including for that answer:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class RequireKey implements gebweb.RequestMiddleware {
    func handle(gebweb.Request request): ?gebweb.Response {
        return request.header("X-Key") == "secret" ? null : gebweb.Response("missing key", 401);
    }
}

@Controller("/reports")
class ReportController {
    @Get("/public")
    func summary(): dict<string, any> {
        return {"ok": true};
    }

    @Get("/private")
    @Middleware(RequireKey)
    func detail(): dict<string, any> {
        return {"ok": true};
    }
}

let client = gebweb.TestClient(gebweb.app([ReportController()]));
io.println(client.get("/reports/public").status);
io.println(client.get("/reports/private").status);
io.println(client.request("GET", "/reports/private", null, {"X-Key": "secret"}).status);
```

Output:

```text
200
401
200
```

## Middleware, events and authentication

Middleware shapes requests and responses; events observe the request
lifecycle (`request.start`, `request.response`, `request.error`,
`request.finish`) without changing them. Plugins can register both during
`install`; see [Events](19-events.md#framework-lifecycle-events) and
[Plugins](16-plugins.md).

Middleware that needs the user can call `gebweb.authenticate(app, request)`.
The decision is shared with the route's gates and policies, so authentication
runs once per request. The result alone enforces nothing: answer with a
response, or rely on route gates, to require a user.

## Configuration

Several built-in middleware have a section in `config/services.yaml` that
installs them at startup, with the options of the `use*` call as keys:

```yaml
requestContext: {}
serverTiming: {}
etag: { weak: true, minBytes: 256 }
admissionControl: { maxConcurrent: 200 }
```

`requestContext` and `serverTiming` take no keys; `admissionControl` takes
`maxConcurrent` (`onOverload` is a callable, so it stays in code). The
[`cors`](#cors) and [`rateLimit`](#rate-limiting) sections are described with
their middleware, and the `waf` and `abuseGuard` sections in
[WAF configuration](27a-waf.md#configuration). Framework
middleware runs at its [framework priority](29-services-yaml.md#middleware-order)
whether a section or a `use*` call installs it; a `priority` key in the section
moves it. A `use*` call with options replaces
its section, and `gebweb doctor` reports the section it overrides. See
[Feature sections](29-services-yaml.md#feature-sections).

## Reference

| API | Purpose |
|-----|---------|
| `gebweb.before(app, fn, opts = {})` | Request phase: `fn(gebweb.Request): ?http.Response`. `opts`: `priority`, `name`. |
| `gebweb.use(app, fn, opts = {})` / `gebweb.after(app, fn, opts = {})` | Response phase: `fn(gebweb.Request, http.Response): http.Response`. `opts`: `priority`, `name`. |
| `req.skipMiddleware(name, ...)` | Skips named middleware for the rest of the request. |
| `gebweb.RequestMiddleware`, `gebweb.ResponseMiddleware` | Interfaces for `@Middleware` classes. |
| `gebweb.onRequestEnd(app, fn)` | Finalizer after every request: `fn(dict<string, any> request)`. |
| `requestContext`, `etag`, `serverTiming`, `admissionControl` sections | Framework middleware; the `use*` calls of the same names replace them in code. |
| `gebweb.useAdmissionControl(app, opts)` | Concurrency limit in code: `maxConcurrent`, `onOverload`. |
| `gebweb.requestLogger(req)` | Logger carrying the request id. |
| `gebweb.measureTiming(request, label, fn)` / `gebweb.recordTiming(request, label, ms)` | Server timing entries; pass `req.toDict()`. |
| Factories | `cors`, `securityHeaders`, `requestId`, `requestLog`, `compress`, `etag`, `rateLimit`, `redisRateLimit`, `abuseGuard`, `waf`, on `gebweb` and `gebweb.middleware`. |
| Decorators | `@RateLimit(perSecond, burst)`, `@Cors(opts)`, `@MaxBody(bytes)`, `@Middleware(opts)` on a middleware class, `@Middleware(Class, ...)` on a controller or method. |
