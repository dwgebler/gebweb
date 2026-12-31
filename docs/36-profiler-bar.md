# Profiler

<!-- doctest:strict -->

The profiler records what happened during each request: the matched route,
middleware and controller time, database statements, outgoing HTTP calls,
rendered templates, log entries, dispatched events, cache lookups, mail,
security decisions, exceptions and the request and response themselves. It
keeps the most recent profiles in memory, shows a summary bar at the bottom
of HTML pages, and serves every stored profile at `/_profiler`. Use it during
development and in tests; it never runs in production.

| You want to | See |
|---|---|
| Turn the profiler on | [Turning it on](#turning-it-on) |
| Know why it is off, or why the app refuses to start | [When it runs](#when-it-runs) |
| Change how much it keeps | [Configuration](#configuration) |
| Inspect a JSON or HTMX response | [Debug headers](#debug-headers) |
| Open it from another machine | [Who can open the pages](#who-can-open-the-pages) |
| Find repeated queries | [Database](#database) |
| Time your own code | [The timeline](#the-timeline) |
| Hide more values | [Masking](#masking) |
| Check queries in a test | [Using it in tests](#using-it-in-tests) |
| Upgrade from the older profiler bar | [Upgrading from the profiler bar](#upgrading-from-the-profiler-bar) |

## Turning it on

Add a `profiler` section to `config/services.yaml`. `enabled` takes a marker,
so this configuration lets an environment variable turn the profiler on:

<!-- doctest:file config/services.yaml -->
```yaml
profiler:
  enabled: "%env(bool:PROFILER:-false)%"
  keep: 20
database:
  url: "sqlite::memory:"
  maxOpenConns: 1
```

Put this application in `src/profiler_app.gb`. The report page records two
timings of its own, and the books endpoint runs one query per book:

<!-- doctest:file profiler_app.gb -->
```gb
import db;
import gebweb;
import time;

class StatusReply {
    bool ok = true;
}

@Controller("/reports")
class ReportController {
    db.Connection conn;

    func ReportController(db.Connection conn) {
        this.conn = conn;
    }

    @Get("")
    func report(gebweb.Request request): dict<string, any> {
        string title = gebweb.measureTiming(request.toDict(), "report.load", func(): string { return "Development report"; }) as string;
        int start = time.monotonic();
        string body = "<html><body><h1>" + title + "</h1></body></html>";
        gebweb.recordTiming(request.toDict(), "report.render", time.monotonic() - start);
        return gebweb.html(body);
    }

    @Get("/data")
    func data(): StatusReply {
        return StatusReply();
    }

    @Get("/books")
    func books(): dict<string, any> {
        list<string> titles = [];
        for (id in [1, 2, 3]) {
            let rows = this.conn.query("select title from books where id = ?", id).all();
            titles.push(rows[0]["title"] as string);
        }
        return {"titles": titles};
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}

export func seed(gebweb.GebwebApp app): void {
    let conn = gebweb.connection(app);
    conn.exec("create table books (id integer, title text)");
    conn.exec("insert into books values (1, 'Dune'), (2, 'Emma'), (3, 'Ulysses')");
}
```

This check turns the profiler on, then reads the bar, the debug headers and
the stored profile. It prints stable facts rather than timings:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import sys;

sys.setenv("GEBWEB_ENV", "test");
sys.setenv("PROFILER", "true");
let client = gebweb.TestClient(profiler_app.build());
let page = client.get("/reports");
string body = page.text();
io.println(page.status);
io.println(body.indexOf("id=\"gebweb-profiler-bar\"") < body.lastIndexOf("</body>"));
string token = page.header("X-Debug-Token") ?? "";
io.println(page.header("X-Debug-Token-Link") == "/_profiler/" + token);
let profile = page.profile() as dict<string, any>;
io.println((profile["route"] as dict<string, any>)["handler"]);
io.println((profile["timings"] as list<any>).map((any t) => (t as dict<string, any>)["label"]));

let data = client.get("/reports/data");
io.println(data.text());
io.println(data.header("X-Debug-Token") != null);

io.println(client.get("/_profiler").status);
io.println((client.get("/_profiler/" + token + ".json").json() as dict<string, any>)["path"]);

sys.setenv("PROFILER", "false");
io.println(gebweb.TestClient(profiler_app.build()).get("/reports").header("X-Debug-Token"));
```

```text
200
true
true
ReportController.report
["report.load", "report.render"]
{"ok":true}
true
200
/reports
null
```

Open an HTML route in a browser to see the bar. Click a segment to open its
panel; clicking it again closes it. The `Profile` link at the end of the bar
opens the full profile. In development this works from any browser that can
reach the app, including a Windows browser reaching a WSL server, a browser
outside a Docker container or another device; see
[Who can open the pages](#who-can-open-the-pages).

## When it runs

| Setting | Result |
|---------|--------|
| No `enabled` key, or `gebweb.useProfiler(app)` | On only when `GEBWEB_ENV` is `dev` or `development` (any case). |
| `enabled: true` | On in every environment except production. |
| `enabled: false` | Off. |

Production is `GEBWEB_ENV=prod` or `production` (any case), or `GEBWEB_ENV`
unset or blank. When the profiler is turned on with `enabled: true` there,
the app refuses to start with this error:

```text
gebweb: the profiler is enabled but GEBWEB_ENV is unset or prod; it exposes request data, so it never runs in production. Set GEBWEB_ENV=dev or test, or turn the profiler off
```

<!-- doctest:code-config the code call raises the error without starting the app -->
<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import sys;

sys.setenv("GEBWEB_ENV", "prod");
try {
    gebweb.useProfiler(profiler_app.build(), {"enabled": true});
} catch (RuntimeError e) {
    io.println(e.message.contains("GEBWEB_ENV is unset or prod"));
}
```

```text
true
```

A section without `enabled`, or a `useProfiler` call without it, stays off in
production without an error. `gebweb dev` (when `GEBWEB_ENV` is not already set)
and the `--dev` flag set `GEBWEB_ENV=dev`, so a `profiler: {}` section is on
locally; see [Development mode](37-deployment.md#development-mode).

The environment is read when the profiler is mounted at startup. Every request
the app dispatches is profiled, including requests that end in an error or a
`404`, except:

- requests to `/_profiler` itself;
- files served by [`useStaticAssets`](26-assets.md), including a
  `404` for a missing one;
- a file response from a before-middleware, such as one serving a `public/`
  directory, when no route ran. A route handler that returns a file is
  profiled.

These requests get no profile, no debug headers and no place in the stored
profiles. Job workers, scheduled tasks, message workers and CLI commands are
not profiled.

## Configuration

| Key | Default | Meaning |
|-----|---------|---------|
| `enabled` | the environment | Bool; see [When it runs](#when-it-runs). |
| `bar` | `true` | Add the bar to HTML pages. `false` still stores profiles and sends the debug headers. |
| `keep` | `50` | How many profiles to keep, at least 1. The oldest is replaced first. |
| `allowIps` | `[]` | Addresses and CIDR ranges that can open the profiler pages, in addition to loopback. |
| `token` | none | A non-empty string that opens the profiler pages from any address; see [Who can open the pages](#who-can-open-the-pages). |
| `mask` | `[]` | Extra names to hide in profiles; see [Masking](#masking). |

An unknown key or a value of the wrong type stops the app at startup with an
error naming the key.

In code, `gebweb.useProfiler(app, opts)` takes the same keys. A call with
options replaces the section, and `gebweb doctor` reports the section it
overrides. See [Feature sections](29b-configuration-sections.md#feature-sections).

Profiles live in the app's memory only. They are lost when the process
restarts, including a `gebweb dev` reload, and each process keeps its own.

## The bar

The bar is added to a response when all of these hold:

- the client can open the response's profile: in development every client
  can, and in other environments only a client that can open the profiler
  pages (see [Who can open the pages](#who-can-open-the-pages));
- the `Content-Type` starts with `text/html`, the body is held in memory and
  it contains `</body>`;
- the request is not `HEAD`, and the response is not a file, a stream, a
  WebSocket or already compressed;
- the request is not an HTMX request (`HX-Request: true`), unless it is a
  boosted request (`HX-Boosted: true`) or a history restore
  (`HX-History-Restore-Request: true`).

The bar is inserted before the last `</body>`, and the response's `ETag` and
`Content-Length` headers are dropped. The status does not matter: an HTML error
page also gets a bar.

The bar shows Time, Memory and Request segments on every page, Route when a
route matched, Exceptions when any were recorded, and DB, HTTP, Views, Logs,
User, Cache, Mail and Events when the request produced entries for them.

The DB, HTTP, Views, Logs, Cache, Mail and Events popups list the first 10
entries: each statement with its masked parameters, time and any error; each
HTTP call's method, masked URL, status and time; each template and its time;
each log entry's level, message and time; each cache operation and key; each
mail's subject and recipients; and each event, job or message. When there are
more, a `N more` link opens the full panel, and every such popup links to its
panel on the profile page. The AJAX segment lists the `fetch`, `XMLHttpRequest`
and HTMX requests the page makes afterwards whose responses carry
`X-Debug-Token`, each linking to its profile.

## Debug headers

Every profiled response carries these headers, whatever its content type:

| Header | Value |
|--------|-------|
| `X-Debug-Token` | The profile's token: 32 hex characters, a `-` and a sequence number. |
| `X-Debug-Token-Link` | `/_profiler/` followed by the token. Outside development, sent only to a client that can open the profiler pages. |

Use them to find the profile of a JSON API call, an HTMX fragment or any
other response without a bar.

## The profiler pages

| Path | Shows |
|------|-------|
| `/_profiler` | The stored profiles, newest first, with method, path, status, time and client address. Filter with `method`, `status` (a code such as `404`, or a class such as `4xx`) and `path` (a substring) in the query. |
| `/_profiler/TOKEN` | One profile, with a tab for each panel. `?panel=NAME` opens a tab. |
| `/_profiler/TOKEN.json` | The whole profile as JSON. |

A token whose profile has been replaced answers `404`. The pages themselves
are not profiled. In development mode, the HTML error page for an unhandled
error links to the request's profile; see
[Responses](04-responses.md#unexpected-errors).

### Who can open the pages

By default only loopback clients (`127.0.0.1` and `::1`) can open the pages. Two
options let others in:

- **`allowIps`** adds addresses and ranges.
- **`token`** lets in a request from any address that sends the token in an
  `X-Profiler-Token` header or a `token` query parameter. Links on a page opened
  with the query parameter, and the bar on such a page, carry it on. A query
  token can end up in server logs and browser history.

In development (`GEBWEB_ENV=dev`), a profile's link also works on its own:
any client that requests `/_profiler/TOKEN`, `/_profiler/TOKEN.json` or a
`?panel=` tab of it with the profile's full token gets that profile, from
any address. That is how the bar and `X-Debug-Token-Link` work for a browser
that is not loopback. A page opened this way has no link to the list. The
list at `/_profiler`, and every profile whose token the client does not
have, still need loopback, `allowIps` or the `token` option. Outside
development a profile's token opens nothing on its own.

The bar's stylesheet and script under `/_profiler/_assets/` load for every
client.

A development app checked from a non-loopback address, with its request log
kept out of the output:

<!-- doctest:code-config the code call mounts the profiler with its development defaults -->
<!-- doctest:run -->
```gb
import gebweb;
import io;
import log;
import profiler_app;
import streams;
import sys;

sys.setenv("GEBWEB_ENV", "dev");
let app = profiler_app.build();
gebweb.useLogger(app, log.toStream(streams.memory()));
gebweb.useProfiler(app);
let remote = gebweb.TestClient(app, {"clientIp": "172.24.208.1"});
let page = remote.get("/reports");
string link = page.header("X-Debug-Token-Link") ?? "";
io.println(page.text().contains("gebweb-profiler-bar"));
io.println(remote.get(link).status);
io.println(remote.get(link + ".json").status);
io.println(remote.get(link + "?panel=timeline").status);
io.println(remote.get("/_profiler").status);
```

```text
true
200
200
200
404
```

The client address is the request's `clientIp()`, which follows the trusted
proxies (see [Trusted proxies](37-deployment.md#trusted-proxies)). A browser on another
machine, or reaching the app through an untrusted proxy, is not loopback.
Every other request to the pages gets `404`. For example:

```yaml
profiler:
  allowIps: ["10.0.0.0/8"]
  token: "%env(PROFILER_TOKEN)%"
```

The same options in code, checked from three addresses:

<!-- doctest:code-config shows the code form of the access options -->
<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import sys;

sys.setenv("GEBWEB_ENV", "test");
let app = profiler_app.build();
gebweb.useProfiler(app, {"enabled": true, "allowIps": ["10.0.0.0/8"], "token": "let-me-in"});
io.println(gebweb.TestClient(app).get("/_profiler").status);
io.println(gebweb.TestClient(app, {"clientIp": "10.1.2.3"}).get("/_profiler").status);
let remote = gebweb.TestClient(app, {"clientIp": "203.0.113.5"});
io.println(remote.get("/_profiler").status);
io.println(remote.request("GET", "/_profiler", null, {"X-Profiler-Token": "let-me-in"}).status);
io.println(remote.get("/_profiler?token=let-me-in").status);
```

```text
200
200
404
200
200
```

## Panels

Each panel is a tab on the profile page and a key in the JSON profile.

| Panel | Shows |
|-------|-------|
| `request` | Method, path, query parameters, headers, cookies and the body. |
| `response` | Status, headers and content type. The response body is not kept. |
| `route` | The route pattern, controller, handler, path parameters and controller time. |
| `session` | When the app has a session store: the session cookie name, whether a session is active, its data and its flash messages. |
| `timeline` | Middleware, controller, template, database and HTTP events, and the recorded timings; see [The timeline](#the-timeline). |
| `exceptions` | Each exception with its class, message, stack frames and whether it was handled: an error that left the handler unanswered is not handled, in every environment, while one the framework turned into a response, such as a raised 404, is. |
| `performance` | Elapsed time, heap change, peak heap, CPU time and GC cycles. |
| `db` | Database statements; see [Database](#database). |
| `http` | Outgoing HTTP calls: method, URL, status, time and error, with totals. |
| `views` | Each template rendered or included, with its parents, the template that included it, its time and its variables. |
| `logs` | Entries written through `gebweb.logger(app)`: level, message, context and when, with counts per level. |
| `events` | Events published with `gebweb.publish` (with the listener count), jobs queued with `gebweb.enqueue` or `gebweb.enqueueIn` (with the job id) and messages sent with `gebweb.publishMessage`, each with its payload. |
| `cache` | `@Cache` lookups (hit or miss) and writes (stored or skipped, with the TTL and status), and `gebweb.cacheInvalidate` calls with the number of entries removed. |
| `mail` | Mail sent with `gebweb.send`: recipients, sender, subject, size, the start of the body and whether it was queued. |
| `security` | The authentication result (status, authenticator, user and roles); the checks made by `@RequiresRole`, `@RequiresPermission`, `@Can`, `gebweb.authorize`, `gebweb.can` and `@ApiResource` list filtering, with their outcome; and requests that were refused or answered early, with the source, status and [rejection code](09-middleware.md#finding-out-why-a-request-was-refused). |
| `config` | The environment and the loaded configuration, as `gebweb config` shows it. |

The `request` body is shown up to 64 KiB. JSON and form bodies are shown
with their keys masked; a JSON or form body over 64 KiB is not shown, and
other text over 64 KiB is cut at that size. Multipart, binary and invalid
JSON bodies are not shown.

Panels record only what Gebweb itself does or calls during the request:

- Database statements and HTTP calls are recorded for every call the request's
  own task makes through the `db` and `http` modules, including Gebweb
  repositories, connections and HTTP clients. This includes the body of an
  `async` action or middleware. Calls made by tasks the handler starts, by the
  asynchronous `http.Client` methods (`getAsync`, `postAsync`, `requestAsync`),
  by `http.fetchAll` and `http.fetchStream`, or by `http.listen` handlers are
  not recorded. The Geblang manual's observability reference lists, under "Call
  capture", which `db` and `http` calls are recorded.
- Templates are recorded when they render through the app's view engine.
- Cache entries cover only the `@Cache` response cache and
  `gebweb.cacheInvalidate`; code that reads or writes a cache store directly
  is not shown.
- Mail is recorded where `gebweb.send` hands it to the mailer; code that uses
  a mailer or transport directly is not shown.
- Log entries below the logger's level are not recorded. The logger still
  receives every entry unchanged.

### Database

The `db` panel lists each statement with its operation, SQL text,
parameters, time, rows and error, and the totals. Two groups help find
wasteful queries:

- Repeated statements (possible N+1): the same statement run 3 or more times
  with at least 2 different statement texts or parameter sets.
- Identical queries: the same statement text with the same parameters run
  more than once.

Statements are grouped after literal strings and numbers become `?`,
whitespace is collapsed and a list of placeholders becomes one `?`, so
`where id in (?, ?)` and `where id in (?)` count as the same statement.

<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import sys;

sys.setenv("GEBWEB_ENV", "test");
sys.setenv("PROFILER", "true");
let app = profiler_app.build();
let client = gebweb.TestClient(app);
profiler_app.seed(app);
let response = client.get("/reports/books");
let profile = response.profile() as dict<string, any>;
let database = profile["db"] as dict<string, any>;
io.println(database["count"]);
let repeated = (database["nPlusOne"] as list<any>)[0] as dict<string, any>;
io.println(repeated["sql"]);
io.println("${repeated["count"]} runs, ${repeated["variants"]} variants");
list<string> kinds = [];
for (event in profile["timeline"] as list<any>) {
    kinds.push((event as dict<string, any>)["kind"] as string);
}
io.println(kinds.filter((string k) => k == "db").length());
```

```text
3
select title from books where id = ?
3 runs, 3 variants
3
```

When application code begins its own call capture with
`profiler.beginCapture()` and does not end it, the profiler ends it and the
`db` panel notes that database and HTTP calls made after that point are
missing. When application code ends the profiler's own capture, the panel
notes that the calls are missing. If application code ends the profiler's
capture and then begins one of its own, the profiler keeps that capture's
events instead.

## The timeline

The timeline lists events in the order they started; an event that contains
others comes before them:

| Kind | Label |
|------|-------|
| `middleware` | `before NAME` or `after NAME`; an unnamed middleware is `middleware #N`, as in `before middleware #2`. |
| `controller` | The handler, such as `ReportController.report`. |
| `view` | The template name. |
| `db` | The SQL text. |
| `http` | The method and URL, masked. |

`gebweb.recordTiming(requestDict, label, durationMs)` adds an entry with an
integer millisecond duration. `gebweb.measureTiming(requestDict, label,
callback)` runs the callback, records its duration and returns its result; a
callback that throws records nothing. With a typed `gebweb.Request`, pass
`request.toDict()`, as the report page above does. These recorded timings
appear in the bar's Time panel and under the timeline tab. They are the same
entries the `serverTiming` section sends in the `Server-Timing` header; the
profiler alone does not send that header. Labels are escaped when shown.

## Masking

Profiles hide secrets as `******`:

- The `Authorization`, `Proxy-Authorization`, `Cookie`, `X-Api-Key` and
  `X-Csrf-Token` headers. A `Set-Cookie` header keeps its cookie name and
  attributes and hides the value.
- Every key whose name contains, in any case, one of `pass`, `secret`,
  `token`, `key`, `auth`, `credential`, `cookie`, `session`, `csrf`, `card`,
  `cvv`, `ssn` or `otp`: query and form parameters, cookies, JSON body keys,
  session data, template variables, log context, event and message payloads,
  object fields of the user, and query parameters of outgoing HTTP URLs.
  The session cookie is hidden whatever its name.
- The password in an outgoing HTTP URL such as `https://user:pass@host/`.
- In the `config` panel, values whose key matches those fragments, on top of
  the masking `gebweb config` already applies. A section whose own name
  matches, such as `session`, is still shown.

Names on the `mask` list, compared in any case, are also hidden: headers,
every key listed above and named database parameters (`:email`, `@email` and
`$email` all match `email`). Database statements and positional parameters
are otherwise shown as written, so a secret written into SQL text or passed
as a positional parameter is visible.

## Limits

| Item | Kept per profile |
|------|------------------|
| Timeline events | 500 |
| Recorded timings | 500 |
| Exceptions | 20, with up to 100 stack frames each |
| Database statements | 500 |
| HTTP calls | 500 |
| Log entries | 500 |
| Templates, events, cache entries, mail, security entries | 200 each |
| Repeated and identical query groups | 50 each |
| Text values | 4096 characters |
| Entries in a dict or list | 200 |
| Request body | 64 KiB |

Entries past a limit are counted, and the page says how many were not
recorded. Template variables and log context are shown up to 3 levels deep.
Database statements and HTTP calls also share a limit of 1000 calls per
request; calls past it are counted and the count is shown on both the `db`
and `http` panels.

Memory, CPU and GC figures are for the whole process, so concurrent requests
and background tasks add to them, and the heap change can be negative after
a collection. Peak heap is the highest value seen by the profiler's samples,
not a per-request peak. Elapsed time covers the request's dispatch; it does
not include sending the response or rendering the bar. Profiling adds its own
time and memory to every request.

## Content Security Policy

The bar is a stylesheet link and a deferred script, both loaded from
`/_profiler/_assets/`, with no inline style or script. It works under any
policy that allows `'self'` for scripts and styles, including a route with
its own `@Security` policy and no nonce, and a custom `csp`. When the
response's policy has a nonce, both tags carry it. A policy that allows
neither `'self'` nor the nonce blocks the bar even though its HTML is
present. The profiler pages load the same stylesheet.

<!-- doctest:file config/services.yaml -->
```yaml
profiler:
  enabled: true
database:
  url: "sqlite::memory:"
security:
  csp:
    defaultSrc: ["'self'"]
    scriptSrc: ["'self'", "'nonce'"]
    styleSrc: ["'self'", "'nonce'"]
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import re;
import sys;

sys.setenv("GEBWEB_ENV", "test");
let response = gebweb.TestClient(profiler_app.build()).get("/reports");
string policy = response.headers["Content-Security-Policy"] as string;
let found = re.match("'nonce-([^']+)'", policy) as dict<string, any>;
string nonce = found["groups"][1] as string;
io.println(!nonce.isEmpty());
io.println(
    response.text().contains(
        "<script src=\"/_profiler/_assets/profiler.js\" defer nonce=\"" + nonce + "\">"
    )
);
io.println(
    response.text().contains(
        "<link rel=\"stylesheet\" href=\"/_profiler/_assets/profiler.css\" nonce=\"" + nonce + "\">"
    )
);
```

```text
true
true
true
```

## Using it in tests

`TestResponse.profile()` returns the stored profile of a response, as a dict
in the same shape as `/_profiler/TOKEN.json`, or `null` when the request was
not profiled or its profile has been replaced. Enable the profiler for the
test environment in `config/services_test.yaml` (`GEBWEB_ENV=test` allows
`enabled: true`) and assert on the panels, for example that a page runs no
repeated statements:

<!-- doctest:file config/services_test.yaml -->
```yaml
profiler:
  enabled: true
  bar: false
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import profiler_app;
import sys;

sys.setenv("GEBWEB_ENV", "test");
let app = profiler_app.build();
let client = gebweb.TestClient(app);
profiler_app.seed(app);
let page = client.get("/reports");
io.println(page.text().contains("gebweb-profiler-bar"));
let report = page.profile() as dict<string, any>;
io.println(((report["db"] as dict<string, any>)["nPlusOne"] as list<any>).isEmpty());
let books = client.get("/reports/books").profile() as dict<string, any>;
io.println(((books["db"] as dict<string, any>)["nPlusOne"] as list<any>).length());
```

```text
false
true
1
```

Assert on counts and names rather than on times, which vary between runs.

## Upgrading from the profiler bar

Gebweb 1.19.0 replaced the profiler bar with this profiler:

- Rename the `profilerBar` section to `profiler`. A `profilerBar` section is
  now an unknown section and stops the app at startup.
- Replace `gebweb.useProfilerBar(app, opts)` with
  `gebweb.useProfiler(app, opts)`.
- An `enabled: true` that used to force the bar on in production now stops
  the app at startup. Turn it off there, or set `GEBWEB_ENV`.
- The bar now loads its stylesheet and script from `/_profiler/_assets/`, so
  a policy must allow `'self'` (or the nonce) for both.

## Requirements

Use Geblang 1.58.0 or later. Keep the profiler off on public servers: it
shows request data, masked or not, to anyone who can open its pages. For
monitoring in production, see [Health checks](32-health-checks.md).

## Reference

| Section or helper | Purpose |
|-------------------|---------|
| `profiler` section | Turn the profiler on and set its options. |
| `gebweb.useProfiler(app, opts = {})` | The same in code; returns the app. |
| `TestResponse.profile()` | The stored profile of a test response, or `null`. |
| `gebweb.recordTiming(requestDict, label, durationMs)` | Add a recorded timing to the request. |
| `gebweb.measureTiming(requestDict, label, callback)` | Time a callback, record it and return its result. |
| `serverTiming` section | Send the recorded timings in a `Server-Timing` header. |

See [security](27-security.md) for CSP configuration and
[middleware](09-middleware.md) for middleware order.
