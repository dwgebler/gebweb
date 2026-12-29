# Middleware

<!-- doctest:strict -->

Middleware is code that runs around your routes, for concerns many of them
share: CORS, security headers, request ids, logging, compression, rate
limiting, blocking attacks. Write a function or a class for your own, and turn
on the [built-in ones](09a-built-in-middleware.md) in configuration or code.

| You want to | See |
|---|---|
| Use CORS, rate limiting, compression and the other built-in middleware | [Built-in middleware](09a-built-in-middleware.md) |
| Write your own | [Writing middleware](#writing-middleware) |
| Write it as a class with injected services | [Middleware classes](#middleware-classes) |
| Apply a limit, CORS or middleware to some routes only | [Per-route overrides](#per-route-overrides) |
| Free a resource when the request ends | [Cleanup that always runs](#cleanup-that-always-runs) |
| Choose what runs first, or skip some middleware | [Order and priority](#order-and-priority) |
| Learn which guard answered 403 or 429 | [Finding out why a request was refused](#finding-out-why-a-request-was-refused) |
| Know the signed-in user in middleware | [Middleware, events and authentication](#middleware-events-and-authentication) |

## Writing middleware

Middleware runs in two phases around routing and the handler:

- **Request phase** (`gebweb.before`): runs before routing, highest
  [priority](#order-and-priority) first and in registration order within a
  priority. Each function receives the request and returns `null` to continue
  or a response to answer the request right there.
- **Response phase** (`gebweb.use`, alias `gebweb.after`): runs after the
  handler, in the reverse order. Each function receives the request
  and the response and returns the response to send.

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
- For a WebSocket upgrade or a `gebweb.stream` response, headers that
  response-phase middleware adds are kept along with the upgrade or stream, as
  long as it returns the same status. Returning a different status replaces the
  upgrade or stream with that response.

Middleware also runs for requests served by
[`useStaticAssets`](26-assets.md#middleware), so a gate that rejects
anonymous requests rejects anonymous asset requests too.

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

## Per-route overrides

A decorator applies a policy to one route, or to every route of a controller
when placed on the class:

| Decorator | Effect |
|-----------|--------|
| `@RateLimit(perSecond, burst)` | A [rate limit](09a-built-in-middleware.md#rate-limiting) for the route |
| `@Cors({...})` | A [CORS](09a-built-in-middleware.md#cors) policy; the options of `gebweb.cors`, `origin` included |
| `@MaxBody(bytes)` | A [body size limit](27-security.md#request-body-limits) |
| [`@Waf({...})`](27e-waf-tuning.md#route-policies-with-waf) | Narrows the WAF |
| `@Middleware(SomeClass, ...)` | Runs [middleware classes](#middleware-classes-on-a-route) |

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
- Each `@Cors` route also answers its preflight unless the app declares an
  `@Options` route for it. Other `OPTIONS` requests to the path are handled as
  if `@Cors` were absent.
- They add to app-wide middleware: a global `rateLimit` of 100 per second and
  `@RateLimit(5, 10)` on `/login` both apply.

### Middleware classes on a route

`@Middleware(SomeClass, ...)` on a controller or method runs
[middleware classes](#middleware-classes) for those routes only, after routing:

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

- Class-level middleware wraps method-level middleware, and both add to
  app-wide middleware.
- Request phases run in order until one answers; every response phase then runs
  in reverse, including for that answer.
- Each class is built once through the container on the first matching request,
  and that instance serves every request, like a singleton service. It may hold
  services, and shared writes need the same care as in a controller.

### Inherited policies

In a controller hierarchy:

- A subclass inherits `@RateLimit`, `@AuthRateLimit`, `@MaxBody`, `@Waf`,
  `@Cors` and `@ValidSignature` from the nearest class it extends that
  carries them, in any module and at any depth. The subclass's own instance
  replaces the parent's, and a method decorator still replaces the class one.
- Other class policy decorators, such as `@Transactional`, `@NoTransaction`,
  `@CsrfExempt`, `@Middleware`, `@Deprecated` and `@Feature`, are not inherited;
  a subclass repeats them.
- Auth gates (`@Auth`, `@RequiresRole` and the others) are inherited; see
  [Gating routes](08-auth.md#gating-routes).
- An `@ApiResource` class inherits none of these policy decorators: only the
  ones on the resource class itself apply to its generated routes.

## Cleanup that always runs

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

An unknown option, a non-int `priority` or a non-string `name` raises
`ValueError` when the middleware is registered.

Framework middleware has fixed priorities, from `requestContext` at 1100 down
to `tenant` at 200, listed under
[middleware order](29b-configuration-sections.md#middleware-order). Application
middleware without a priority runs inside all of it. A priority between two
framework entries places middleware between them: 950 runs after
`serverTiming` and before `security`.

### Skipping middleware

Request-phase middleware can skip named middleware that has not run yet with
`req.skipMiddleware(...)`, for the rest of that request:

- It skips both phases of the named middleware, framework or application.
- Framework middleware is named after its section, such as `security` or `etag`.
- Unnamed middleware always runs.
- Each skip is logged at debug level, as in the first output line below; set
  `logger.level` to `info` to silence it.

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

## Finding out why a request was refused

A 403 or 429 in a log does not say which guard answered.
`request.rejection()` does: it returns a `gebweb.Rejection` with a `source`,
a `code`, the `status` and an optional `detail`, or `null` when nothing
refused the request. Read it in after-middleware:

<!-- doctest:code-config a self-contained program with no project files -->
<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

@Controller("/orders")
class OrderController {
    @Post("")
    func place(): dict<string, any> {
        return {"placed": true};
    }

    @Get("/{id}")
    func show(int id): dict<string, any> {
        throw gebweb.forbidden("not your order");
    }
}

let app = gebweb.app();
gebweb.useCsrf(app, {"secret": "0123456789abcdefghijklmnopqrstuvwxyz"});
gebweb.before(app, func(gebweb.Request request): any {
    if (request.header("X-Region") != "blocked") {
        return null;
    }
    gebweb.reject(request, "region", "not_served", 451, "region blocked");
    return http.response("Not available here", 451);
});
gebweb.use(app, func(gebweb.Request request, http.Response response): http.Response {
    let rejection = request.rejection();
    if (rejection != null) {
        let r = rejection as gebweb.Rejection;
        io.println(
            "${request.method()} ${request.path()} ${r.status} ${r.source}/${r.code} ${r.detail}".trim()
        );
    }
    return response;
});

let client = gebweb.TestClient(app);
client.post("/orders", {});
client.get("/orders/7");
client.request("GET", "/orders/7", null, {"X-Region": "blocked"});
```

Output:

```text
POST /orders 403 csrf/cookie_missing
GET /orders/7 403 handler/forbidden not your order
GET /orders/7 451 region/not_served region blocked
```

`gebweb.reject(request, source, code, status, detail = "")` records a reason
for a guard of your own. It only records: the guard still returns its
response. When a request is recorded more than once, the last call wins.
Neither the code nor `detail` is added to the response, and the built-in
guards never put tokens, cookies or credentials in `detail`.

| Source | Codes |
|--------|-------|
| `csrf` | `cookie_missing`, `cookie_invalid`, `cookie_expired`, `session_mismatch`, `token_missing`, `token_invalid`, `token_expired`, `token_mismatch` |
| `auth` | `unauthenticated` (`detail` is `absent` when no credentials were sent and `rejected` when they were refused), `role`, `permission` and `policy` (`detail` names what was required), `email_unverified` |
| `rateLimit` | `exceeded`; `backend_unavailable` when `redisRateLimit` refuses because Redis is down |
| `waf` | `blocked`, `ban_started` for a request that started a [burst ban](27d-bans-abuse-guard.md#burst-bans) without being blocked itself (`detail` is the rule name for both), `banned` for later ones |
| `abuseGuard` | `ban_started` for the request that triggered the ban, `banned` for later ones |
| `maxBody` | `too_large` |
| `signedUrl` | `missing`, `invalid`, `expired` |
| `admission` | `overloaded` |
| `handler` | `unauthenticated` or `forbidden`, for a thrown HTTP 401 or 403 that nothing else explained; `detail` is its message |

`status` is the status of the refusal. An authentication failure handler or
login redirect may send the client a different one.

The app-wide body limit (`useMaxBodyBytes`) and
[admission control](09a-built-in-middleware.md#admission-control) answer before any middleware runs. Read
those from a [`request.finish`](19-events.md#framework-lifecycle-events)
listener, which also sees every other rejection:

<!-- doctest:fragment context=app -->
```gb
gebweb.on(app, "request.finish", func(gebweb.Event event): void {
    let rejection = (event.payload["request"] as gebweb.Request).rejection();
    if (rejection != null) {
        let r = rejection as gebweb.Rejection;
        io.println("${r.source}/${r.code}");
    }
});
```

Not recorded: other 4xx errors such as 404 and 422, failed sign-ins and
lockouts on the [authentication pages](40-authentication.md), and the access
checks on the docs, metrics and MCP endpoints. A request refused by the
server itself, such as a connection on the blocklist, never reaches the app.

With metrics enabled, refusals are also counted in
[`gebweb_rejections_total`](32-health-checks.md), and the
[profiler](36-profiler-bar.md#panels) lists them in its security panel.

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

## Reference

| API | Purpose |
|-----|---------|
| `gebweb.before(app, fn, opts = {})` | Request phase: `fn(gebweb.Request): ?http.Response`. `opts`: `priority`, `name`. |
| `gebweb.use(app, fn, opts = {})` / `gebweb.after(app, fn, opts = {})` | Response phase: `fn(gebweb.Request, http.Response): http.Response`. `opts`: `priority`, `name`. |
| `req.skipMiddleware(name, ...)` | Skips named middleware for the rest of the request. |
| `gebweb.RequestMiddleware`, `gebweb.ResponseMiddleware` | Interfaces for `@Middleware` classes. |
| `gebweb.onRequestEnd(app, fn)` | Finalizer after every request: `fn(dict<string, any> request)`. |
| `req.rejection()` | Why the request was refused, as a `gebweb.Rejection` (`source`, `code`, `status`, `detail`), or `null`. |
| `gebweb.reject(request, source, code, status, detail = "")` | Records why a guard is refusing the request; the caller returns the response. |
| Decorators | `@RateLimit(perSecond, burst)`, `@AuthRateLimit` (see [Authentication](40-authentication.md#configuration)), `@Cors(opts)`, `@MaxBody(bytes)`, `@Middleware(opts)` on a middleware class, `@Middleware(Class, ...)` on a controller or method. |

The built-in middleware's functions are listed under
[Built-in middleware](09a-built-in-middleware.md#reference).
