# Built-in middleware

<!-- doctest:strict -->
<!-- docsite:split-from 09-middleware.md -->

Gebweb includes middleware for the jobs most web apps share, such as CORS, rate
limiting and compression. Turn one on with a section in `config/services.yaml`,
or register its factory, the function that builds it, in code. To write your
own, see [Middleware](09-middleware.md).

| You want to | See | Section | Factory | Phase |
|---|---|---|---|---|
| Let a front end on another origin call the API | [CORS](#cors) | `cors` | `gebweb.cors(opts)` | `use` |
| Send security headers | [Security headers](#security-headers) | `security` | `gebweb.securityHeaders(opts)` | `use` |
| Echo or generate `X-Request-ID` | [Request ids](#request-ids-and-correlation) | | `gebweb.requestId()` | `use` |
| Have that id on the request, response and logs | [Request ids](#request-ids-and-correlation) | `requestContext` | | both |
| Log one entry per request | [Request log](#request-log) | | `gebweb.requestLog(opts)` | `use` |
| Gzip response bodies | [Compression](#compression) | | `gebweb.compress(opts)` | `use` |
| Answer 304 when nothing changed | [ETags](#etags) | `etag` | `gebweb.etag(opts)` | `use` |
| Show timings in the browser's developer tools | [Server timing](#server-timing) | `serverTiming` | | both |
| Limit each client's request rate | [Rate limiting](#rate-limiting) | `rateLimit` | `gebweb.rateLimit(opts)` | `before` |
| Share that limit between instances | [Several instances](#several-instances) | `rateLimit` | `gebweb.redisRateLimit(opts)` | `before` |
| Shed load above a concurrency limit | [Admission control](#admission-control) | `admissionControl` | | around dispatch |
| Ban clients that probe for credentials and admin panels | [Abuse guard](#abuse-guard) | `abuseGuard` | `gebweb.abuseGuard(opts)` | `before` |
| Block injection and traversal payloads | [Web application firewall](#web-application-firewall) | `waf` | `gebweb.waf(opts)` | `before` |
| Drop banned clients as they connect | [Connection blocklist](#connection-blocklist) | | | |

The factories are also available from `gebweb.middleware`. **Phase** is how to
register one: `gebweb.before` for the request phase, `gebweb.use` for the
response phase; see [Writing middleware](09-middleware.md#writing-middleware).
To apply a policy to some routes only, see
[Per-route overrides](09-middleware.md#per-route-overrides).

## Configuration

A section in `config/services.yaml` installs the middleware at startup. Its keys
are the options of the matching `use*` call. An empty section (`etag: {}`) uses
the defaults, except that `cors` needs `origin` and `admissionControl` needs
`maxConcurrent`:

```yaml
requestContext: {}
serverTiming: {}
etag: { weak: true, minBytes: 256 }
admissionControl: { maxConcurrent: 200 }
```

- **Keys.** `requestContext` and `serverTiming` take no keys. `admissionControl`
  takes `maxConcurrent` (`onOverload` is a callable, so it stays in code). The
  [`cors`](#cors) and [`rateLimit`](#rate-limiting) sections are described with
  their middleware, and the `waf` and `abuseGuard` sections in
  [WAF configuration](27a-waf.md#configuration).
- **Order.** Framework middleware runs at its
  [framework priority](29b-configuration-sections.md#middleware-order) whether a
  section or a `use*` call installs it; a `priority` key in the section moves it.
- **In code.** A `use*` call with options replaces its section, and
  `gebweb doctor` reports the section it overrides. See
  [Feature sections](29b-configuration-sections.md#feature-sections).

## CORS

Browsers block a page from calling an API on another origin unless the API
allows it with CORS headers. By default an app sends no CORS headers, so only
pages on the API's own origin can call it from a browser. Configure CORS when
a front end on another origin, such as `https://app.example.com` calling
`https://api.example.com`, must call the API.

For an app-wide policy, use the `cors` section. This one is switched on and given
its origin from the environment; with `CORS_ENABLED` unset it stays off and
sends no CORS headers:

```yaml
cors:
  enabled: "%env(bool:CORS_ENABLED:-false)%"
  origin: "%env(CORS_ORIGIN)%"
  credentials: false
  maxAge: 600
```

In code, `gebweb.useCors(app, opts)` takes the same options. Both install the
policy ahead of the request guards, at priority 850: a preflight is answered
before the abuse guard, rate limit and WAF see it, and their 403 and 429 refusals
carry the CORS headers, so a browser client can read them. Prefer them over the
`gebweb.cors` factory.

### Preflight requests

For requests with a JSON body or custom headers, the browser first sends an
`OPTIONS` preflight; `gebweb.cors` answers it:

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

A preflight is an `OPTIONS` request carrying both an `Origin` and an
`Access-Control-Request-Method` header. Any other `OPTIONS` request goes on to
the routes as if CORS were not configured: an `@Options` route answers it, or
the automatic `OPTIONS` answer with `Allow`, or 405 when that is off.

### CORS options

| Option | Default | Meaning |
|--------|---------|---------|
| `origin` | required | The allowed origin, sent as `Access-Control-Allow-Origin`, or a list of allowed origins; `"*"` allows any origin. |
| `methods` | `GET,POST,PUT,PATCH,DELETE,OPTIONS` | Allowed methods. |
| `headers` | `Content-Type,Authorization` | Allowed request headers. |
| `credentials` | `false` | Send `Access-Control-Allow-Credentials: true`, allowing cookies. |
| `maxAge` | none | Seconds, 0 to 86400, the browser may cache a preflight answer. |

- **Several origins.** With a list, a request whose `Origin` is in the list
  gets it back as `Access-Control-Allow-Origin`; any other origin gets no
  CORS headers, so the browser blocks the call. The response carries
  `Vary: Origin`, so caches keep one copy per origin.
- **Origin format.** A single origin other than `"*"`, and each listed
  origin, is `scheme://host[:port]` with an `http` or `https` scheme and no
  path or wildcard, as browsers send it. `"null"`, a trailing slash and
  `https://*.example.com` raise `ValueError`.
- **Cookies.** `credentials: true` needs explicit origins, since browsers
  refuse credentials with `*`.
- **Mistakes fail at startup.** A missing `origin`, an unknown option, a
  wrong type or an invalid origin raises `ValueError` when `gebweb.cors` is
  called. The `cors` section, `useCors` and `@Cors` raise the same way, so a
  `@Cors` without an origin stops `gebweb.app`.

For CORS on some routes only, see [Per-route overrides](09-middleware.md#per-route-overrides).

## Security headers

Every app already sends security headers without any configuration:
`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, a baseline
Content-Security-Policy with a per-request nonce and, on HTTPS requests
outside `dev`, HSTS. Tune or switch them off with the `security` section; see
[Security](27-security.md#defaults). The `csp` policy is read when the app is
set up; changing the dict afterwards has no effect.

`gebweb.securityHeaders({})` is a lower-level middleware for code that
registers headers itself. It adds `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY` and `Referrer-Policy: strict-origin-when-cross-origin`;
its `extra` option, a dict of header names to values, adds or replaces
headers.

## Request ids and correlation

`gebweb.requestId()` echoes an incoming `X-Request-ID`, or generates one, on
every response. An incoming id is used only if it is 1 to 128 letters, digits, `.`,
`_` or `-`; any other value is replaced with a generated one. To accept ids only
from your proxy, list `X-Request-Id` in the
[trusted headers](37-deployment.md#trusted-headers), as new projects do.

A `requestContext` section goes further: the id is also available to handlers
and attached to their log entries:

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

## Request log

`gebweb.requestLog({})` logs one structured entry per request through the
`log` module; `{"logger": gebweb.logger(app)}` sends it through the framework
logger. Installing it replaces the one-line-per-request log written in the
dev environment; see [Logging](37a-logging.md#request-lines).

## Compression

`gebweb.compress({"minBytes": 1024})` gzips response bodies when the client
accepts gzip and the body is at least `minBytes` (default 1024), adding
`Content-Encoding: gzip` and `Vary: Accept-Encoding`. Images, audio, video,
archives and `application/octet-stream` are skipped; `skipContentTypes` adds
more content-type prefixes to skip. Files sent with `gebweb.file` are streamed
and not compressed; precompress static assets instead
([Assets](26-assets.md)).

## ETags

ETags let a browser or client revalidate a response it already holds and get
an empty 304 when nothing changed, saving the body transfer. They are off by
default. An `etag` section tags every 2xx response with a SHA-256 ETag and
answers a GET or HEAD whose `If-None-Match` matches with an empty 304:

```yaml
etag:
  minBytes: 256
```

| Key | Default | Meaning |
|-----|---------|---------|
| `minBytes` | `0` | Bodies smaller than this, in bytes, are not tagged. |
| `maxBytes` | `1048576` | Bodies larger than this are not tagged, so large bodies are not hashed. |
| `weak` | `true` | `true` sends weak tags (`W/"..."`), `false` strong ones. |

`If-None-Match` can list several tags or be `*`, and a weak tag matches the
strong tag with the same value. Responses that already carry an ETag are left
alone, and an empty body is not tagged.

`gebweb.etag(opts)` is the same middleware for code: it takes the same keys
and behaves the same way. Register it with `gebweb.use(app, gebweb.etag({"minBytes": 256}))`.

## Server timing

A `serverTiming` section adds a `Server-Timing` header that browser developer
tools show as a request waterfall. Handlers add entries through the raw request:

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

## Rate limiting

A rate limit gives each client a token bucket: up to `burst` requests at once,
refilled at `perSecond`. An empty bucket answers 429 with `Retry-After`. Turn it
on with a `rateLimit` section:

```yaml
rateLimit:
  perSecond: 20
  burst: 40
```

The section, or `gebweb.useRateLimit(app, opts)`, runs at priority 700, between
the abuse guard and the WAF. To place it yourself, register the factory:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(app, gebweb.rateLimit({"perSecond": 20, "burst": 40}));
```

| Option | Default | Meaning |
|--------|---------|---------|
| `perSecond` | `10` | Refill rate. |
| `burst` | `perSecond * 2` | Bucket size. |
| `keyFn` | client IP | `func(gebweb.Request): string` choosing the bucket. In the section, `hooks.keyFn` names a class implementing `gebweb.ClientKey`. |
| `message` | `"rate limit exceeded"` | The 429 `detail`. |

An unknown option or a value out of range raises `ValueError` when
`gebweb.rateLimit` is called.

- **Who shares a bucket.** The default key is the client IP as resolved
  through `trustedProxies`, so a direct client cannot spoof it with
  `X-Forwarded-For`. IPv6 clients share a bucket per /64 network, since one
  host usually controls a whole /64. `gebweb.middleware.rateLimitClientKey(ip)`
  returns that default key for a custom `keyFn` to build on, for example to
  limit per API key instead.
- **Memory.** Idle buckets are swept, so memory stays bounded.
- **Clock.** Refills are timed on the process's monotonic clock, so a system
  clock adjustment cannot refill or starve a bucket early.

### Several instances

Each process keeps its own buckets. With several instances, keep them in Redis so
the limit applies across the fleet, at the cost of a Redis round trip per
request. Set `driver` to `redis` (the default is `memory`):

```yaml
redis:
  url: "redis://localhost:6379/0"
rateLimit:
  driver: redis
  perSecond: 20
  burst: 40
```

The section uses a client of the `redis` section (`client`, `default` unless
named), takes `prefix` and `failOpen` from the table below, and logs Redis errors
through the app logger. In code, use `gebweb.redisRateLimit`:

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

Refills are timed by the Redis server's clock, so the instances' own clocks need
not agree.

## Admission control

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

## Abuse guard

`gebweb.abuseGuard(opts)`, or the `abuseGuard` section, bans clients that
probe for credential files, VCS directories and admin panels, after 3 probes
within 10 minutes by default:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(app, gebweb.abuseGuard({"threshold": 1, "banSeconds": 3600}));
```

Probes match on path segment boundaries, against the path and the raw path
decoded once; `no-cors` subresource requests never count. See
[The abuse guard](27d-bans-abuse-guard.md#the-abuse-guard) for the matching rules, the
options and the built-in probe list.

## Web application firewall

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
[WAF chapter](27a-waf.md) covers what is inspected, rolling out and every option;
[Tuning the WAF](27e-waf-tuning.md) covers targets, scopes and exclusions;
[Custom WAF rules](27c-waf-custom-rules.md) covers your own rules and checks; and
[Bans and the abuse guard](27d-bans-abuse-guard.md) covers bans.

## Connection blocklist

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
leave the set after `banSeconds`. The `gebweb_connections_dropped_total`
[metric](32-health-checks.md#metrics) counts what was dropped.

## Reference

| API | Purpose |
|-----|---------|
| `cors`, `rateLimit`, `abuseGuard`, `waf`, `security` sections | Protection, described above. |
| `requestContext`, `etag`, `serverTiming`, `admissionControl` sections | Framework middleware; the `use*` calls of the same names replace them in code. |
| `gebweb.useCors(app, opts)` / `gebweb.useRateLimit(app, opts)` | The `cors` and `rateLimit` sections in code. |
| `gebweb.useAdmissionControl(app, opts)` | Concurrency limit in code: `maxConcurrent`, `onOverload`. |
| `gebweb.requestLogger(req)` | Logger carrying the request id. |
| `gebweb.measureTiming(request, label, fn)` / `gebweb.recordTiming(request, label, ms)` | Server timing entries; pass `req.toDict()`. |
| `gebweb.middleware.rateLimitClientKey(ip)` | The default rate limit key for a client address. |
| Factories | `cors`, `securityHeaders`, `requestId`, `requestLog`, `compress`, `etag`, `rateLimit`, `redisRateLimit`, `abuseGuard`, `waf`, on `gebweb` and `gebweb.middleware`. |
