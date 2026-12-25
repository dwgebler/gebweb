# Web application firewall and abuse guard

<!-- doctest:strict -->

Gebweb has two request guards. The **WAF** inspects each request for attack
payloads, protocol anomalies and anything your own checks reject, and answers
403 Problem Details on a match. The **abuse guard** watches for clients
probing for files and admin panels no real client asks for, and bans them.
Both share one ban registry, so a client either of them bans is refused by
both.

## What the guards do and do not do

The guards turn away automated scanning and known attack strings before a
controller runs, and they make repeat offenders cheap to refuse. They do not
make input safe. Signatures catch known patterns; a payload written to avoid
them gets through, and legitimate text sometimes matches. Keep using
parameterized SQL, output escaping, authentication, authorization and the
[browser security headers](27-security.md); treat the guards as one layer,
not the access boundary.

They also do not inspect uploaded files beyond their raw bytes, sanitize HTML,
parse SQL or decode every possible encoding; [What is inspected](#what-is-inspected) lists exactly
what they read. A body larger than `maxScanBytes` is not signature-scanned, apart from the form fields of an upload;
see [Large bodies](#large-bodies) for which such bodies are blocked and which
pass.

## Client identity

Bans, IP lists and scopes work on the client address the server resolved.
Behind a reverse proxy or load balancer, list only the proxy's addresses in
the `server` section's `trustedProxies`, or in `GEBWEB_TRUSTED_PROXIES` (see
[Deployment](37-deployment.md#options-and-precedence)); the server then takes
the client address from `X-Forwarded-For` for requests from those proxies, and
a direct client cannot spoof it.

If the proxy is missing from `trustedProxies`, every request appears to come
from the proxy, and the first ban refuses every client. Clients behind one
corporate gateway or carrier-grade NAT also share an address, so a ban there
reaches all of them; keep `banSeconds` short and add known shared addresses to
`allowIps` when that matters. An IPv6 client is banned by its /64 network,
since one host usually controls a whole /64.

A custom key replaces the address, for both guards: `keyFn` in code, or a
`ClientKey` class in the `hooks` section key. The key is used as given, so a
non-IP key cannot match the CIDRs in `allowIps`, `denyIps` or a scope's `ips`,
and cannot enter a connection blocklist.

## Quick start in log mode

Turn the guards on in `config/services.yaml`, with the WAF in `log` mode so
it reports matches without refusing anything yet:

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
abuseGuard: {}
waf:
  mode: log
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/search")
class Search {
    @Get("")
    func search(string q): dict<string, any> {
        return {"query": q};
    }
}

let client = gebweb.TestClient(gebweb.app([Search]));
io.println(client.get("/search?q=garden+chairs").status);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/.env").status);
```

Output:

```text
200
200
404
```

The SQL injection match is logged through the app logger at `warn` and the
request continues; one probe for `/.env` is below the abuse guard's threshold
of 3. Watch the log, tune away the false matches, then switch the WAF to
`block`; see [Rolling out](#rolling-out). The `security` section runs first,
so a refused request still carries the security headers.

The rest of this chapter installs the WAF in code with `gebweb.waf(opts)`, so
each example can pass its own options, including callables. This module builds
the app the examples use:

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
```

<!-- doctest:file waf_app.gb -->
```gb
import gebweb;

@Controller("/search")
class WafSearch {
    @Get("")
    func search(string q): dict<string, any> {
        return {"query": q};
    }
}

export func build(dict<string, any> opts): gebweb.GebwebApp {
    let app = gebweb.app();
    gebweb.before(app, gebweb.waf(opts));
    return app;
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println(hit["rule"]);
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=garden+chairs").status);
let blocked = client.get("/search?q=1+OR+1%3D1");
io.println(blocked.status);
io.println(blocked.headers["Content-Type"]);
io.println((blocked.json() as dict<string, any>)["detail"]);
io.println(blocked.headers["X-Content-Type-Options"]);
```

```text
200
sqli
403
application/problem+json
forbidden
nosniff
```

For deployment, install the WAF in your normal `build(opts)` and serve through
[the standard entry point](01-getting-started.md). Construct middleware once
at setup, not inside a handler: scanners and ban state belong to that instance.

## How a request is evaluated

The guards run as before-middleware at their
[framework priority](29-services-yaml.md#middleware-order): the abuse guard
at 800, then the WAF at 600, both after the security headers and before
sessions, so refused clients cost no session work. The
[`rateLimit` section](09-middleware.md#rate-limiting) runs at 700, between
them, and the [`cors` section](09-middleware.md#cors) at 850, before both, so
refusals carry CORS headers.

Every check is listed below, in the order they run. Each match has an
action (see [Actions](#actions-block-log-and-count)). A match whose action is
`block` ends the request with 403. A `log` or `count` match is reported and
checking continues, so one request can report several rules; each rule is
reported at most once per request.

1. An allowlisted identity (`allowIps`) bypasses the middleware.
2. An identity with an active ban is rejected with 403 immediately, before
   any hook or log line.
3. Request constraints: `denyIp`, `method`, `blockedHeader`.
4. Protocol checks, cheapest first: `headerCount`, then path checks (`nullByte`,
   `controlChars`, `pathTraversal`, `invalidEncoding`), raw path checks
   (`encodedSlash`, `encodedTraversal`, `pathNormalized`), query checks
   (`nullByte`, `invalidEncoding`), then one pass over the headers
   (`methodOverride`, `headerSize`, `nullByte`).
5. Request constraints: `bodySize`, then `userAgent`, then the `scanLimit`
   check on the body.
6. Signatures (built-in and custom sets) against each set's targets, in the
   order path, query string, body, cookies, headers.
7. Custom checks, in the order they were declared.

The `rule` in a hit, in `onBlock` and in the log line is the name in the
first column of each table below. The hit also carries `target`, `value` and
`action`.

## What is inspected

### Request constraints

| Rule | Option | Matches when |
|------|--------|--------------|
| `denyIp` | `denyIps` | The identity from `keyFn` is in a listed address or CIDR. |
| `method` | `allowedMethods` | The list is non-empty and the uppercased method is not in it. |
| `blockedHeader` | `blockedHeaders` | Any listed header is present, whatever its value. |
| `bodySize` | `maxBodyBytes` | The limit is positive and the body is larger, in bytes. A dict or list body counts its JSON serialization. |
| `userAgent` | `blockUserAgents` | `User-Agent`, lowercased, contains any listed substring. |
| `scanLimit` | `maxScanBytes` | The body is larger than the limit, in bytes. The body is not signature-scanned, apart from the form fields of an upload; the path, query string and cookies still are. Whether it is blocked or logged is described in [Large bodies](#large-bodies). |

### Protocol checks

These run by default. Each is reported under its own rule name and can be
retuned or switched off through `protocol`, a dict keyed by rule name:

| Rule | Default | Matches when |
|------|---------|--------------|
| `headerCount` | `100` | The request has more distinct header names than the limit. Repeated headers arrive joined into one value and count once. |
| `nullByte` | `true` | The path, query string or a header value contains a NUL character or the text `%00`. |
| `pathTraversal` | `true` | The path, after turning `\` into `/` and decoding up to three more layers, contains a `..` segment. |
| `encodedSlash` | `true` | The raw path, as sent, contains `%2f` or `%5c` (an encoded `/` or `\`). |
| `encodedTraversal` | `true` | The raw path, decoded once with `\` turned into `/`, contains a `.` or `..` segment, encoded or plain (such as `/a/../b`). |
| `pathNormalized` | `false` | The raw path, decoded once, differs from the cleaned path the application routes on: a doubled slash, a dot segment or a trailing `/.`. |
| `controlChars` | `true` | The path contains a control character other than NUL (`%01`-`%1f`) or DEL (`%7f`). |
| `invalidEncoding` | `true` | The path is not valid UTF-8, or the query string has a malformed escape (`%zz`, a truncated `%4`, a lone `%`) or does not decode to valid UTF-8. |
| `methodOverride` | `true` | An `X-HTTP-Method-Override`, `X-HTTP-Method` or `X-Method-Override` header is present. |
| `headerSize` | `16384` | A header value is longer than the limit, in bytes. |

`headerCount` and `headerSize` take a non-negative int limit, `true` for the
default or `false` (or `0`) to disable. The other entries take a bool. Unknown
names and other value types raise `ValueError`:

<!-- doctest:fragment context=app -->
```gb
gebweb.before(
    app,
    gebweb.waf({"protocol": {"methodOverride": false, "headerSize": 32768}})
);
```

The defaults suit ordinary browser traffic. The server's own limit on the
whole header block is 1 MiB.

Gebweb does not honour method-override headers. Turn `methodOverride` off only
if something in front of the application relies on them.

How the path checks interact with the server:

- **On a served app** the HTTP server checks the path before any middleware
  or the WAF runs. It answers 400 `invalid request path` to a path whose raw
  form contains `%2f` or `%5c` (an encoded `/` or `\`, in either case) or a
  segment that decodes to `.` or `..`, such as `%2e%2e`, and 400 to a
  malformed path escape. It decodes the rest and resolves plain `.` and `..`
  segments. `pathTraversal` therefore catches what survives that step:
  double-encoded forms such as `%252e%252e` or `..%252f`.
- **Requests built directly**, as `TestClient` does, are decoded but neither
  checked nor canonicalized, so a plain `..` segment and a backslash form
  such as `..%5c` match too.
- **The raw path checks** (`encodedSlash`, `encodedTraversal`,
  `pathNormalized`) read the path as the client sent it (the request's
  `rawPath()`), which still holds the dot segments the server resolved. Their
  `target` is `rawPath`. `encodedSlash` matches only requests built directly,
  since the server refuses an encoded slash first. `pathNormalized` is
  stricter and off by default, since some clients send doubled slashes
  innocently.
- **`invalidEncoding`** rejects legacy non-UTF-8 query encodings such as a
  Latin-1 `%E9`; switch it off if old clients still send them.

There is no framing check. The server rejects a request with differing
`Content-Length` values (400) or an unsupported `Transfer-Encoding` (501), and
for a chunked request it removes `Content-Length` and consumes
`Transfer-Encoding` before the application runs, so the WAF never sees
conflicting framing headers.

### Signatures and decoding

Every pattern is an RE2 regular expression; `(?i)` makes it case-insensitive.
All active sets, built-in and custom, are compiled once into a single scanner,
so each value is scanned in one pass. The built-in sets are `sqli` (SQL
injection), `xss` (script injection), `rce` (shell and command execution) and
`traversal` (path traversal in content); their patterns are listed in the
[appendix](#appendix-built-in-lists).

| Input | Target | Decoding before scanning |
|-------|--------|--------------------------|
| Path | `path` | Decoded by the server. |
| Query string | `query`, `queryNames`, `query:NAME` | Raw and after up to three URL-decoding steps. |
| Form body | `body`, `body:NAME` | Raw and after up to three URL-decoding steps. |
| JSON body | `body`, `body:NAME` | The text; the parsed values too when it holds a backslash, exclusions name fields or a set targets `body:NAME`. |
| Multipart form body | `body`, `body:NAME` | `body` scans the whole body as received, file parts included; `body:NAME` scans each field's value as the app parses it, and both scan decoded `quoted-printable` fields. |
| Other text body | `body` | As received. |
| Cookies | `cookies`, `cookie:NAME` | Each name, and each value raw and URL-decoded once. |
| Headers | `headers`, `header:NAME` | As received; only scanned when a set's targets ask for them. |

A body counts as JSON when its `Content-Type` contains `json` or, whatever the
`Content-Type`, when it starts with `{` or `[`. A JSON body is scanned as
follows:

- **With field exclusions or a `body:NAME` target**, it is parsed and walked
  value by value.
- **Otherwise its text is scanned.** When that text contains a backslash the
  parsed values are scanned too, so a string escape such as `\u003c` or `\/`
  cannot hide a payload the handler would receive decoded.
- **Parsing has limits.** JSON is parsed within the WAF's `maxScanValues`
  budget and the request's `maxBodyValues` limit (see
  [Request body limits](27-security.md#request-body-limits)). A body that is
  malformed or holds more values is scanned as text, and the app answers a
  malformed one, or one over `maxBodyValues`, 400 when it parses it.
- **Text that cannot be parsed is scanned twice:** as received, then with
  every JSON string escape (`\u003c`, surrogate pairs, `\/`, `\n` and the
  rest) decoded and a malformed escape kept as text. Both scans run the
  `body` rules and every `body:NAME` rule against the whole body, since no
  field can be told apart; a field exclusion still removes its rules from the
  `body:NAME` targets that name that field.

A `multipart/form-data` body is scanned as received with the `body` rules.
Beyond that:

- **With a `body:NAME` target** its fields are also parsed, as the app parses
  them for `@Body` and uploads, and each `body:NAME` rule scans the value of
  the field it names. A field exclusion removes its rules from that field and
  from its part in the whole-body scan (see
  [Narrow exclusions](#narrow-exclusions-for-legitimate-content)).
- **A body the app cannot parse** gets every `body:NAME` rule against its
  whole text, and the app answers it 400. So does a part with a
  `Content-Transfer-Encoding` other than `7bit`, `8bit` or `binary`.
- **Quoted-printable parts.** After `gebweb.useQuotedPrintableParts(app)` a
  `quoted-printable` part is accepted, and its decoded value is scanned by the
  `body` rules and its `body:NAME` rules (see
  [Handling files safely](12-file-uploads.md#handling-files-safely)).

A `bytes` body, as `TestClient` or an in-process dispatch can send it, is
scanned like the same body received by a served app.

## Rolling out

A new rule set matches some legitimate traffic. Roll it out in steps:

1. Install the WAF with `mode: log` and, if the app has metrics, watch
   `gebweb_waf_matches_total` and the `[waf]` log lines. Large JSON, form and
   `@Body` bodies are still blocked in `log` mode; see
   [Large bodies](#large-bodies).
2. For each false match, narrow what is inspected with
   [targets, scopes or exclusions](#tuning-what-is-inspected).
3. Give noisy rules `count`, so they are counted but not logged.
4. Switch `mode` to `block`, or block rule by rule through `actions`.
5. Add `ban` once blocking is quiet, so repeat offenders are refused outright.

### Actions: block, log and count

Every match has an action. `block` answers 403. `log` writes the log line and
calls `onBlock`, then lets the request continue. `count` calls `onBlock` and
increments the metrics counter without a log line, for rules too noisy to log.
`mode` sets the action for every rule; `actions` overrides it per rule, by any
rule name from the tables above:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "actions": {"xss": "log", "traversal": "count"},
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} ${hit["action"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=%3Cscript%3E&path=..%2F..%2Fetc%2Fpasswd").status);
io.println(client.get("/search?q=%3Cscript%3E+1+OR+1%3D1").status);
```

```text
xss log
traversal count
200
xss log
sqli block
403
```

With `metrics` set to the app, every match, whatever its action, increments
`gebweb_waf_matches_total` with `rule`, `target` and `action` labels in the
app's metrics endpoint. Turn the endpoint on with the `metrics` section:

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
metrics:
  allowIps: [127.0.0.1]
```

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import io;
import waf_app;

let app = gebweb.app();
gebweb.before(app, gebweb.waf({"mode": "count", "metrics": app}));
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=1+OR+1%3D1").status);
for (line in client.get("/metrics").text().split("\n")) {
    if (line.startsWith("gebweb_waf_matches_total{")) {
        io.println(line);
    }
}
```

```text
200
gebweb_waf_matches_total{rule="sqli",target="query",action="count"} 1
```

### Trial rules and collect diagnostics

Start a new policy in log mode, observe legitimate traffic, then enforce it:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import store;
import waf_app;

let hits = store.Store();
let app = waf_app.build({
    "mode": "log",
    "logger": func(string line): void {
        io.println(line.startsWith("[waf] rule="));
    },
    "onBlock": func(any request, dict<string, any> hit): void {
        hits.set("lastRule", hit["rule"]);
    },
});
let response = gebweb.TestClient(app).get("/search?q=1+OR+1%3D1");
io.println(response.status);
io.println(hits.get("lastRule"));
```

```text
true
200
sqli
```

The log line includes `rule`, `target`, `action`, client identity,
method and path; it does not print the matched value. A guard installed by its
section or by `gebweb.useWaf` writes it through the app logger at `warn` level;
`gebweb.waf(opts)` prints it to stdout unless `logger` is given. When a match
starts a ban, one more line records it, such as
`[waf] ban ip=203.0.113.9 rule=sqli offences=5 seconds=900`; requests refused
during the ban are not logged. A logger that throws is ignored, so logging
never turns a match into an error.

`hit` contains `rule`, `target`, `value` and `action`. Signature values are
truncated to 200 characters, but can still contain credentials or personal
data, so record only what your diagnostic policy allows.

- Hooks run synchronously and their errors propagate, so keep them bounded
  and reliable.
- `onBlock` runs for `log` and `count` matches too; its name does not mean a
  rejection happened.
- A request from an already banned client gets 403 before any hook or log
  line runs.

## Tuning what is inspected

Three options narrow the policy, from broadest to narrowest: `targets` sets
what each signature set reads, `scopes` adjusts rules, targets and actions for
some paths, methods or clients, and `exclusions` exempts individual fields,
headers or paths from the signatures. [`@Waf`](#route-policies-with-waf)
applies scopes and exclusions to one route from its handler.

### Choose what each set inspects

Each signature set scans a list of targets. By default `sqli` and `xss` scan
`path`, `query`, `body` and `cookies`; `rce`, `traversal` and custom sets scan
`query`, `body` and `cookies`. Header values are not scanned unless a set's
targets ask for them: browsers and proxies fill headers with text that
resembles payloads far more often than real attacks arrive there.

`targets` replaces the list for the sets it names:

| Target | Scans |
|--------|-------|
| `path` | The decoded path. |
| `query` | Query parameter values (and the whole query string). |
| `queryNames` | Query parameter names. |
| `body` | The body: form values, JSON values, multipart bodies and other text. |
| `headers` | Every header value except `Cookie`. |
| `cookies` | Every cookie name and value. |
| `query:NAME` | One query parameter's value. |
| `body:NAME` | One form or multipart field, or a JSON key at any depth; `body:a.b` is the key `b` inside `a`. |
| `header:NAME` | One header's value, case-insensitively. |
| `cookie:NAME` | One cookie's value. |

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "targets": {"xss": ["query:q", "header:X-Preview"]},
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} in ${hit["target"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=%3Cscript%3E").status);
io.println(client.get("/search?q=chairs&note=%3Cscript%3E").status);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Preview": "<script>"}).status);
```

```text
xss in query
403
200
xss in header
403
```

Only signature sets take targets; naming an unknown set or target raises
`ValueError`. `rawPath` is not a signature target: the raw path is the
protocol checks' input, and the decoded `path` is what signatures scan.

`maxScanBytes` (256 KiB by default) bounds the scanning cost; a larger body is
reported as `scanLimit` and handled as [Large bodies](#large-bodies)
describes. To limit memory, use the server and app body limits. A dict or list
body is measured by its JSON serialization.

### Large bodies

A body larger than `maxScanBytes` (256 KiB by default) that the app would
parse gets 403, since it cannot be scanned. This happens in every `mode`,
`log` and `count` included. These bodies are blocked:

- a body whose `Content-Type` is `application/json`, any `+json` type such as
  `application/problem+json`, or `application/x-www-form-urlencoded`;
- any other body, such as `text/plain` or one without a `Content-Type`, sent
  to a route that binds the body: a handler with an `@Body` parameter (or a
  parameter bound as the body by its type), or an `@ApiResource` create,
  replace or patch route. These routes parse such a body as JSON;
- a `multipart/form-data` body sent to a handler that binds its fields with
  an `@Body` parameter and takes no uploaded files.

The WAF knows the routes only when it is given the app: `"routes": app` with
`gebweb.waf(opts)`, or the `waf` section.

Any other multipart body over the limit, such as one sent to an upload route
(one with a `dict<string, gebweb.UploadedFile>` parameter), is logged, and only
what files do not account for is scanned: the names and values of its form
fields, and each file's field name, file name and content type. File contents
are not. When that text alone, counted with 64 bytes for each part, is over the
limit, the body is blocked if the handler also binds the form's fields to a
class; otherwise it passes on unscanned.

Any other body over the limit is logged and passed on unscanned:

- a `text/plain` body (even one holding JSON) or a body without a
  `Content-Type` sent to a route that reads the body itself, such as one
  taking the request.

Bodies within the limit are scanned as usual. Only an explicit `scanLimit`
action, set as below, changes either outcome.

To refuse a large upload instead of passing its files on unscanned, put
`@Waf({"actions": {"scanLimit": "block"}})` on the handler (or its
controller). Every upload larger than `maxScanBytes` to that route then gets
403; raise `maxScanBytes` if the route must take larger files, so they are
scanned instead.

When an endpoint legitimately takes larger JSON or form bodies, such as a bulk
import, let them through in one of three ways:

- **On the route (preferred).** Put `@Waf({"actions": {"scanLimit": "log"}})`
  on the handler, or on its controller for all of its routes. Only that route
  accepts large bodies, and they pass unscanned; its smaller bodies are still
  scanned. `gebweb.waf(opts)` needs `"routes": app` to read `@Waf`.
- **On a path.** A scope does the same for every route under a path:
  `"scopes": [{"paths": ["/imports"], "actions": {"scanLimit": "log"}}]`.
- **App-wide.** Raise `maxScanBytes` so larger bodies are scanned, not passed
  on. Scanning takes CPU in proportion to the body: a body near the default
  limit can take more than a hundred milliseconds to scan, before routing.
  `"actions": {"scanLimit": "log"}` instead passes every large body on
  unscanned.

None of these lifts the app's own limit on a body it parses as JSON or as a
urlencoded form: `maxJsonBytes`, 1 MiB by default. A larger body still gets
413 when the route binds or parses it. To accept larger ones, raise
`maxJsonBytes` in the `maxBodyBytes` section, or pass it as the third argument
of `gebweb.useMaxBodyBytes(app, maxBytes, maxJsonBytes)`. The limit applies to
the whole app, and `maxBytes` (10 MiB by default) still caps every body; see
[Request body limits](27-security.md#request-body-limits).

A route that takes large JSON while another does not:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/data")
class ImportController {
    @Post("/notes")
    func notes(): string {
        return "saved";
    }

    @Post("/import")
    @Waf({"actions": {"scanLimit": "log"}})
    func importAll(): string {
        return "imported";
    }
}

let app = gebweb.app([ImportController], {"docs": false});
gebweb.before(app, gebweb.waf({"routes": app, "logger": func(string line): void {}}));
let client = gebweb.TestClient(app);
string large = "{\"rows\": \"" + "x".repeat(300000) + "\"}";
dict<string, string> headers = {"Content-Type": "application/json"};
io.println(client.request("POST", "/data/notes", large, headers).status);
io.println(client.request("POST", "/data/import", large, headers).status);
```

```text
403
200
```

### Scopes

A scope adjusts the policy for the requests it selects. It needs at least one
selector, and a request must match every selector it gives:

| Scope key | Meaning |
|-----------|---------|
| `paths` | Path prefixes on slash boundaries, as for exclusions. |
| `methods` | HTTP methods, case-insensitively. |
| `ips` | Addresses or CIDRs, matched against the identity from `keyFn`. |
| `skip` | Rules (any name from the tables above) that do not run. |
| `rules` | Signature sets and custom checks that may run; others do not. |
| `targets` | Like the top-level option, for the sets it names. |
| `actions` | Like the top-level option, for the rules it names. |

When several scopes match, `skip` lists combine, `rules` lists narrow to the
names in all of them, and for `targets` and `actions` a later scope wins per
name. Here the TestClient's loopback address is an internal client whose SQL
matches are only logged, while `/search` never runs the `traversal` set:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "scopes": [
        {"ips": ["127.0.0.0/8"], "actions": {"sqli": "log"}},
        {"paths": ["/search"], "skip": ["traversal"]},
    ],
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=..%2F..%2Fetc%2Fpasswd").status);
io.println(client.get("/search?q=%3Cscript%3E").status);
```

```text
200
200
403
```

Scopes replace per-path switches on individual checks: to stop a protocol
check on one path, `skip` it in a scope with those `paths`. A scope's `skip`
does not touch allowlists or bans, which apply before any rule runs.

### Narrow exclusions for legitimate content

A support form may legitimately contain code examples. Exempt only its text
field from XSS signatures while retaining SQL/command/traversal checks and all
request constraints:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/support")
class SupportMessage {
    @Post("")
    func submit(): dict<string, any> {
        return {"accepted": true};
    }
}

let app = gebweb.app();
gebweb.before(
    app,
    gebweb.waf({
        "logger": func(string line): void {},
        "exclusions": [{"paths": ["/support"], "fields": ["message"], "rules": ["xss"]}],
    })
);
let client = gebweb.TestClient(app);
io.println(client.request("POST", "/support", {"message": "<script>example</script>"}, {}).status);
io.println(client.request("POST", "/support", {"subject": "<script>example</script>"}, {}).status);
io.println(client.request("POST", "/support", {"message": "1 OR 1=1"}, {}).status);
```

```text
200
403
403
```

| Exclusion key | Meaning |
|---------------|---------|
| `paths` | Path prefixes on slash boundaries: `/support` covers itself and `/support/...`, not `/supporting`. Omitted applies everywhere. |
| `fields` | Exact query/form/JSON field names. JSON keys match at any depth and exempt the value subtree. Field names themselves remain scanned. |
| `headers` | Case-insensitive header names whose values are exempt. |
| `rules` | Signature sets (built-in or custom) and custom checks to omit; omitted or empty means all active sets. |

Every value is a list of strings, and an entry needs `paths`, `fields` or
`headers`. Unknown exclusion keys, unknown excluded rule names and invalid
entry shapes raise `ValueError` during construction. Multiple matching
entries combine their exemptions.

What an entry exempts:

- **A paths-only entry** exempts all signatures on those paths. It does not
  exempt IP rules, bans, request constraints, protocol checks or custom
  checks.
- **Custom checks** are exempted only when named in a paths-only entry's
  `rules`, since a check sees the whole request rather than a field. Naming a
  check in an entry with `fields` or `headers` raises `ValueError`.
- **Protocol checks** are switched off through `protocol`, not `exclusions`.
- **A `headers` exemption for `cookie`** exempts every cookie.

Field exemptions apply to query and form pairs, parsed JSON and multipart
fields, not arbitrary raw text or multipart file contents. For a multipart
field, the excluded rules skip that field's part in the scan of the whole
body as well as its `body:NAME` rules. Every `body` rule still scans:

- a part that is not a plain `form-data; name="..."` field with one
  `Content-Disposition` header, such as a file part, a part whose header is
  folded over two lines or a `quoted-printable` part;
- the earlier of two parts with the same name, since the app keeps only the
  last.

Exempting a field does not make it safe to render as HTML or execute.
Continue validating and escaping it at its use site.

### Route policies with @Waf

`@Waf(opts)` on a handler, or on a controller for all of its routes, narrows
the WAF for exactly the requests that route serves: its method (a GET route
covers HEAD too) and its path pattern, with each `{name}` matching one
segment. A request gets the policy of the route the router serves it to,
chosen among every route gebweb mounts (controllers, API resources, the docs,
health and metrics endpoints): when an undecorated `/docs/new` and a
`@Waf` route `/docs/{slug}` both match, `/docs/new` keeps the full WAF.
Routes added straight to `gebweb.router(app)` are not part of that choice.
`opts` takes the scope keys `skip`, `rules`, `targets` and `actions`, and
`exclusions` entries with `fields` or `headers` and no `paths`. When both the
controller and the handler carry `@Waf`, the handler's replaces the
controller's for that route. Allowlists, bans and request constraints are
unaffected:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/articles")
@Waf({"actions": {"sqli": "log"}})
class ArticlesController {
    @Get("/{slug}/preview")
    @Waf({"exclusions": [{"fields": ["html"], "rules": ["xss"]}]})
    func preview(string slug): string {
        return slug;
    }

    @Get("/{slug}")
    func show(string slug): string {
        return slug;
    }
}

let app = gebweb.app([ArticlesController], {"docs": false});
gebweb.before(app, gebweb.waf({"routes": app, "logger": func(string line): void {}}));
let client = gebweb.TestClient(app);
io.println(client.get("/articles/intro/preview?html=%3Cb%3E%3Cscript%3Ex%3C%2Fscript%3E").status);
io.println(client.get("/articles/intro?html=%3Cscript%3Ex%3C%2Fscript%3E").status);
io.println(client.get("/articles/intro?q=1+OR+1%3D1").status);
io.println(client.get("/articles/intro/preview?q=1+OR+1%3D1").status);
```

```text
200
403
200
403
```

The `waf` section and `gebweb.useWaf` read `@Waf` automatically;
`gebweb.waf(opts)` reads it when given `"routes": app`. An unknown key or rule
name raises `ValueError` naming the route, `@Waf on Class.method: ...`, when
the WAF is built or the route is registered, whichever comes later. When no
WAF reads the app's `@Waf` routes, `gebweb doctor` prints a note.

## Custom rule sets and checks

### Custom signature sets

`ruleSets` adds named sets of regex patterns for content your application
should never receive. They are compiled into the same scanner as the built-in
sets, so they decode input the same way, scan `query`, `body` and `cookies`
unless `targets` says otherwise, are selected by `rules`, are scoped by
`exclusions` and are reported under their own name:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "ruleSets": {"secrets": ["(?i)aws_secret_access_key", "(?i)-----BEGIN [A-Z ]*PRIVATE KEY"]},
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} in ${hit["target"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=aws_secret_access_key%3Dabc").status);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=garden+chairs").status);
```

```text
secrets in query
403
sqli in query
403
200
```

Each name must differ from the built-in set names and every check name, and
each value must be a non-empty list of patterns. A name that collides, a
pattern that does not compile (the message names the set and the pattern) or
a value of the wrong shape raises `ValueError` during construction.

### Custom checks

`customChecks` adds named callables for decisions a pattern cannot express,
such as a suspended tenant or a header combination. Each receives the request
and returns `null` to pass, a string (the hit's `value`) or a dict with
optional `target` and `value` keys to report a match under the check's name.
Checks run after the built-in checks and signatures, in declaration order, and
only when no earlier check matched:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let suspended = ["globex"];
let app = waf_app.build({
    "customChecks": {
        "suspendedTenant": func(any request): any {
            let tenant = request.header("X-Tenant");
            if (tenant != null && suspended.contains(tenant as string)) {
                return {"target": "header", "value": tenant};
            }
            return null;
        },
        "quota": func(any request): any {
            if (request.header("X-Plan") == "metered") {
                throw RuntimeError("quota service unavailable");
            }
            return null;
        },
    },
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} ${hit["target"]}");
    },
    "logger": func(string line): void {
        if (line.contains(" failed: ")) {
            io.println(line);
        }
    },
});
let client = gebweb.TestClient(app);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Tenant": "acme"}).status);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Tenant": "globex"}).status);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Plan": "metered"}).status);
```

```text
200
suspendedTenant header
403
[waf] check quota failed: RuntimeError: quota service unavailable
quota checkError
403
```

A string result is reported with target `custom`, as is a dict without a
`target`. Values are truncated to 200 characters.

Checks fail closed. A check that throws, or returns anything other than
`null`, a string or a dict, is a match with target `checkError`: the logger
receives `[waf] check NAME failed: ...` with the error class and message, then
the usual match line, and in block mode the request gets 403. A broken check
therefore cannot silently open the WAF. A `checkError` match does not count
toward a ban, so a failing dependency does not ban every client. In log mode
the request continues, as for any other match.

Names follow the same rules as custom sets: they must not collide with a
built-in or custom set name or a built-in check name, and each value must be
callable, or construction raises `ValueError`. Checks run synchronously on
every request that reaches them, so keep them cheap and bounded.

### Rule sets and checks in configuration

With the WAF installed by its section, code adds to it before startup:
`gebweb.wafRuleSet(app, name, patterns)` adds a signature set and
`gebweb.wafCheck(app, name, fn)` a check, and the section's `rules`,
`actions` and `scopes` may name them. A check can also be a class: the
section's `checks` maps a name to a class implementing `gebweb.WafCheck`,
built through DI; see [Configuration](#configuration).

## Bans

`ban` turns repeated blocking into a ban: each blocked request adds one
offence, and `threshold` offences within `windowSeconds` refuse the client for
`banSeconds`. This in-process test uses the TestClient's loopback address and
no sleeps:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "ban": {"threshold": 2, "banSeconds": 60},
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=ordinary").status);
```

```text
403
403
403
```

Offences older than `windowSeconds` stop counting, and `log` and `count`
matches do not add offences; a [burst ban](#burst-bans) counts those too. Without `bans`, ban state belongs to this
middleware instance and disappears on restart. IPv6 identities use a /64 ban
key by default; a custom `keyFn` uses its returned key directly.

For connection-level rejection, share a blocklist with the server:

<!-- doctest:fragment context=app -->
```gb
let blocklist = net.ipSet();
gebweb.before(
    app,
    gebweb.waf({
        "ban": {"threshold": 3, "banSeconds": 900},
        "blocklist": blocklist,
    })
);
gebweb.cli(app, {"name": "support", "server": {"ipBlocklist": blocklist}});
```

Keys that are not valid IPs/CIDRs cannot enter that blocklist. The server's
blocklist operates before WAF middleware: a WAF allowlist cannot override an
address already rejected by the server.

### Burst bans

A scanner can send hundreds of attacks while the WAF is in `log` mode, where
nothing is refused. `burst` inside `ban` bans a client that matches near-certain
rules many times in a short window, whatever action those rules have. It is off
unless given:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "mode": "log",
    "ban": {"burst": {"threshold": 3, "banSeconds": [900, 3600, 86400]}},
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
for (i in 1..3) {
    io.println(client.get("/a/..%2f..%2fetc").status);
}
io.println(client.get("/search?q=ordinary").status);
```

```text
404
404
403
403
```

- On a served app the HTTP server refuses single-encoded traversal such as
  `/a/..%2fetc` with 400 before the WAF, so such requests never count; see
  [how the path checks interact with the server](#protocol-checks).
- A request counts once however many rules it matches. The defaults are 20
  requests in 60 seconds.
- By default only `pathTraversal`, `encodedTraversal`, `nullByte` and
  `controlChars` count. `rules` replaces that list with any built-in or custom
  rule names. Content rules such as `sqli` can match ordinary text, so watch
  them in `log` mode before listing them.
- `banSeconds` is one length or a list. With a list, each further burst uses
  the next length and stays at the last; the default is 15 minutes, an hour,
  then a day. A client counts as a repeat offender for the longest length plus
  seven days, and `unban` clears its history.
- The request that starts the ban gets 403 and the log line
  `[waf] ban ip=203.0.113.9 rule=encodedTraversal burst=20 seconds=900`. The
  registry entry has the reason `burst`.
- Clients that share an address, such as an office network, are counted and
  banned together. Keep the threshold above what a few people could cause.

`burst` can be the only key in `ban`, or sit beside `threshold` and
`banSeconds`; when one request would start both bans, the longer one applies.

### Manage bans

Give the WAF and the [abuse guard](#the-abuse-guard) `"bans": app`
and they keep their bans in the app's registry. A key banned by either guard is
then refused by both, while each guard still counts offences against its own
`threshold`. `gebweb.bans(app)` returns the registry:

| Method | Does |
|--------|------|
| `list()` | Active bans, sorted by key. |
| `get(key)` | One ban, or `null`. |
| `ban(key, seconds, reason = "")` | Bans a key by hand and returns the entry. |
| `unban(key)` | Lifts a ban, clears the key's offence counts and removes it from the attached blocklists; `false` when the key was not banned. |

An entry is a dict with `key`, `guard` (`waf`, `abuseGuard` or `manual`),
`rule`, `reason`, `hits` (the offences that started it) and `expiresIn`
(seconds left). `ban`, `get` and `unban` turn an IPv6 address into the /64 key
the guards use, so `unban("2001:db8:1:2::a")` lifts the ban on its network;
other keys are used as given.

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import io;
import waf_app;

let app = gebweb.app();
gebweb.before(
    app,
    gebweb.waf({
        "ban": {"threshold": 1, "banSeconds": 60},
        "bans": app,
        "logger": func(string line): void {},
    })
);
let client = gebweb.TestClient(app);
client.get("/search?q=1+OR+1%3D1");
for (entry in gebweb.bans(app).list()) {
    io.println("${entry["key"]} ${entry["guard"]} ${entry["rule"]} ${entry["expiresIn"]}");
}
io.println(client.get("/search?q=chairs").status);
gebweb.bans(app).unban("127.0.0.1");
io.println(client.get("/search?q=chairs").status);
```

```text
127.0.0.1 waf sqli 60
403
200
```

With an [event bus](19-events.md), every ban publishes `gebweb.ban` with
`key`, `guard`, `rule`, `reason` and `until` (Unix seconds), and every lifted
ban publishes `gebweb.unban` with `key`, `guard`, `rule` and `reason`.

### Sharing bans between instances

By default the registry keeps bans in memory, per process. To share them
between instances, keep them in Redis with the `bans` section:

```yaml
bans:
  driver: redis          # memory (default) or redis
  syncSeconds: 30        # how often each instance resyncs its blocklists
  prefix: "gebweb:bans:"
```

The Redis driver uses the default client of the
[`redis` section](29-services-yaml.md#redis-clients) unless the section names
another with `client`, or gives its own `address`. Windows and expiry follow
the Redis server's clock, so instances agree on them. The guards read the store
on every request, so a ban or unban takes effect everywhere at once; each
instance resyncs the connection blocklists attached to its registry every
`syncSeconds`, so those follow within that time. If Redis cannot be reached,
the guards let requests through and log the error rather than failing them;
`ban`, `unban` and `list` raise it. `gebweb.useBans(app, store, opts)` sets the
store in code, including your own `BanStore` implementation.

With a shared store, [`gebweb bans`](15-cli.md#gebweb-bans-listbanunban)
lists, adds and lifts bans from a shell:

    $ gebweb bans ban 203.0.113.9 --seconds 3600 --reason "abuse report"
    banned 203.0.113.9 for 3600s
    $ gebweb bans list
    KEY          GUARD   RULE  HITS  SECONDS LEFT  REASON
    203.0.113.9  manual        0     3600          abuse report
    $ gebweb bans unban 203.0.113.9
    unbanned 203.0.113.9

## The abuse guard

Credential scanners and exploit bots request paths no real client asks for.
The abuse guard bans a client after repeated probes, before routing. This
example bans on the first probe:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/")
class HomeController {
    @Get("")
    func home(): string {
        return "welcome";
    }
}

let app = gebweb.app();
gebweb.before(app, gebweb.abuseGuard({"threshold": 1, "banSeconds": 3600}));
let client = gebweb.TestClient(app);
io.println(client.get("/").status);
io.println(client.get("/.env").status);
io.println(client.get("/").status);
```

Output:

```text
200
403
403
```

The probe for `/.env` banned the client, so its next ordinary request was
refused too. The built-in list, in the [appendix](#appendix-built-in-lists),
covers credential files, VCS directories, `/.env`, admin panels such as
`/wp-admin` and `/phpmyadmin`, path traversal and similar; `badPaths` adds to
it.

Probe paths are matched case-insensitively on segment boundaries: a probe must
start where a path segment starts and end at a `/`, a `.` or the end of the
path. `/.env`, `/app/.env`, `/.env.local` and `/wp-config.php.bak` are probes;
`/.envelope` and `/docs/.env-guide` are not. The guard checks both the path and
the path as the client sent it, decoded once, so `/static/..%2f.env` counts
even though the server resolved it away. Any `..` segment is a probe, also at the
end of the path or behind several layers of encoding, as it is for the WAF. `match: "substring"` matches a probe
anywhere in the path instead, as earlier releases did.

By default a client is banned after 3 probes within 10 minutes, for an hour;
`threshold`, `windowSeconds` and `banSeconds` change that (see
[Abuse guard options](#abuse-guard-options)). Probe windows and bans are timed
on the process's monotonic clock, or the Redis server's clock with the Redis
ban store, so a system clock adjustment cannot shorten or extend them.

A request the browser marks as a subresource load never counts as a probe, so
a third-party page that embeds a probe URL, such as
`<img src="https://your.app/.env">`, cannot get its visitors banned:

- It counts as a subresource load when it has `Sec-Fetch-Mode: no-cors` and
  a `Sec-Fetch-Dest` of `image`, `script`, `style`, `font`, `audio`, `video`,
  `track` or `embed`. The client sets those headers, so a scanner that sends
  both is not counted either.
- A path sent with a plain `..` segment, or one written `%2e%2e`, always
  counts, because browsers resolve those before sending a request.
- A request with one of those destinations in any other mode, such as
  `cors`, or without `Sec-Fetch-Mode` counts, and so does a probe marked
  `Sec-Fetch-Site: cross-site` with any other destination.
- Subresource requests from an already banned client are still refused.

When a ban starts the guard writes one line to its `logger`, such as
`[abuseGuard] ban ip=203.0.113.9 path=/.env probes=3 seconds=3600`; the section
and `gebweb.useAbuseGuard` use the app logger at `warn`, and
`gebweb.abuseGuard(opts)` logs nothing without a `logger`. Probes below the
threshold are not logged; an `onBan` hook or the `gebweb.ban` event can react
to bans in code. The abuse guard is independent of the WAF's signatures, so install both
to catch probes and payloads.

## Limits and performance

- **Scanning cost.** The scanner is built once per set of active rules and
  scans each value in one pass. Its cost grows with the body, so
  `maxScanBytes` (256 KiB by default) bounds it: a larger body is reported as
  `scanLimit` and not scanned. See [Large bodies](#large-bodies) for what
  happens to it. A body just under the default limit can take more
  than a hundred milliseconds of CPU to scan, on any path, before routing;
  raising the limit raises that cost in proportion.
- **Decoded JSON.** Walking the parsed values of a JSON body costs per value,
  so the WAF decodes a body only when it holds at most `maxScanValues` values
  (5000 by default), counting every object, array, key value and element. A
  body with more is scanned as text, as a malformed one is: the `body`
  rules and every `body:NAME` rule run against the whole text, as received
  and with its string escapes decoded. Zero leaves only the request's
  `maxBodyValues` limit.
- **Body size.** `maxBodyBytes` is a WAF match, checked once the body has
  arrived. To stop large bodies before they are read, use the server's and the
  app's body limits; see [Configuration](29-services-yaml.md). A dict or list
  body is measured by its JSON serialization.
- **Custom checks** run synchronously on every request that reaches them;
  keep them cheap and bounded.
- **Ban lookups.** With bans enabled each request reads the ban store: a map
  lookup in memory, one Redis round trip with the Redis store.
- **Connection blocklist.** A banned client still costs a connection and a
  parsed request before the 403. With a blocklist the server drops it as soon
  as it connects; the server's blocklist applies before any middleware, so a
  WAF allowlist cannot override it.
- **Order.** An earlier before-middleware that answers the request stops the
  guards from seeing it. [Assets](26-assets.md#middleware) run the app
  middleware by default; `middleware: false` bypasses it for asset URLs.

## Configuration

The `waf` and `abuseGuard` sections of `config/services.yaml` install the
guards at startup, at their [framework priority](29-services-yaml.md#middleware-order),
with the factory options as keys. Options that are code have YAML
equivalents: `checks` maps a check name to a class implementing
`gebweb.WafCheck`, and `hooks` names a class for `onBlock` (`gebweb.WafMatchHook`),
`keyFn` (`gebweb.ClientKey`) or, for the abuse guard, `onBan`
(`gebweb.BanHook`). DI builds each class at startup, so its constructor can
take services. `blocklist: true` bans into the app's connection blocklist,
`gebweb.blocklist(app)`, which `gebweb.cli`, `serve` and `listen` pass to the
server as `ipBlocklist` unless given one; `gebweb doctor` notes it.

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
abuseGuard:
  threshold: 1
  blocklist: true
waf:
  mode: block
  checks:
    suspended: SuspendedAccounts
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class SuspendedAccounts implements gebweb.WafCheck {
    func check(gebweb.Request request): any {
        return request.header("X-Account") == "acme" ? "suspended" : null;
    }
}

@Controller("/")
class Home {
    @Get("")
    func home(): string {
        return "welcome";
    }
}

let app = gebweb.app([Home]);
let client = gebweb.TestClient(app, {"clientIp": "203.0.113.7"});
io.println(client.get("/").status);
io.println(client.request("GET", "/", null, {"X-Account": "acme"}).status);
io.println(client.get("/.env").status);
io.println(gebweb.blocklist(app).contains("203.0.113.7"));
```

Output:

```text
200
403
403
true
```

Guards installed this way, or with `gebweb.useWaf(app, opts)` and
`gebweb.useAbuseGuard(app, opts)`, keep their bans in the app's
[registry](#manage-bans), so a client either guard bans is refused by both.
WAF matches count in the app's [metrics](32-health-checks.md#metrics) when
metrics are on, and the WAF logs through the app logger at `warn` level unless
the options pass `logger`. A `useWaf` or `useAbuseGuard` call with options
replaces its section, and `gebweb doctor` reports the section it overrides;
the call accepts hook instances as well as class names.

Code can add to the section's WAF before startup:
`gebweb.wafRuleSet(app, name, patterns)` adds a signature set and
`gebweb.wafCheck(app, name, fn)` a check, and the section's `rules`,
`actions` and `scopes` may name them. Names are checked when the WAF is
installed, so a name nothing adds fails startup; everything else in the
sections, including the hook class names, is checked when the file loads,
and the error names the section and the file.

Patterns in `waf.ruleSets` and `abuseGuard.badPaths` are taken literally, so
`100%off` or `%27` need no escaping. A pattern that is entirely one marker,
such as `"%env(WAF_PATTERN)%"` or `"%waf.coupons%"`, is resolved.

### WAF options

Each option is a `gebweb.waf(opts)` key and, except the callables, a key of
the `waf` section.

| Option | Default | Meaning |
|--------|---------|---------|
| `routes` | none; the app in a section or `useWaf` | The app, whose [`@Waf`](#route-policies-with-waf) routes the WAF applies. |
| `rules` | Every built-in and custom set and check | Active signature sets and custom checks, by name. An empty list disables signatures and custom checks. Unknown names raise `ValueError`. |
| `ruleSets` | `{}` | Custom signature sets: `dict<string, list<string>>` of name to regex patterns; see [Custom signature sets](#custom-signature-sets). |
| `customChecks` | `{}` | Custom checks: `dict<string, callable>` of name to `func(any request): any`; see [Custom checks](#custom-checks). |
| `protocol` | See the table | Per-check settings for the protocol checks; see [Protocol checks](#protocol-checks). |
| `targets` | Per set | Set name to the inputs it scans; see [Choose what each set inspects](#choose-what-each-set-inspects). |
| `mode` | `"block"` | The action for every rule without its own: `"block"`, `"log"` or `"count"`; see [Actions](#actions-block-log-and-count). Any other value raises `ValueError`. |
| `actions` | `{}` | Rule name to `"block"`, `"log"` or `"count"`, overriding `mode` for that rule. |
| `scopes` | `[]` | Adjustments to rules, targets and actions for matching paths, methods or client addresses; see [Scopes](#scopes). |
| `metrics` | None | The app. Each match increments `gebweb_waf_matches_total` in its [metrics](32-health-checks.md#metrics) output. |
| `allowIps` | `[]` | IPv4/IPv6 addresses or CIDRs that bypass all WAF checks, including bans. |
| `denyIps` | `[]` | Addresses or CIDRs that produce a match unless allowlisted. |
| `allowedMethods` | `[]` | Empty allows all methods; otherwise only listed methods pass. Names are uppercased. |
| `blockedHeaders` | `[]` | Match header presence, case-insensitively. |
| `blockUserAgents` | `[]` | Case-insensitive substrings of `User-Agent` to match. |
| `maxBodyBytes` | `0` | Optional body byte limit; zero disables it. Exceeding it is a WAF match, normally 403. |
| `maxScanBytes` | `262144` | Bodies larger than this, in bytes, are not signature-scanned, apart from the form fields of an upload, and report a `scanLimit` match; zero scans every body. |
| `maxScanValues` | `5000` | JSON bodies with more values than this are scanned as text, raw and with string escapes decoded, instead of walked value by value; zero leaves only the request's `maxBodyValues` limit. |
| `exclusions` | `[]` | Scoped signature and custom-check exemptions; see below. |
| `message` | `"forbidden"` | The 403 Problem Details `detail`. |
| `logger` | Stdout; the app logger in a section or `useWaf` | `func(string line): void` receiving a formatted line for each `block` or `log` match, each check failure and each ban it starts; its errors are ignored. A field holding spaces, quotes, control or non-ASCII characters is quoted with those bytes written as `\xNN`, so a request cannot forge a log line. |
| `onBlock` | None | `func(any request, dict<string, any> hit): void`, called on every match whatever its action. |
| `ban` | None | `{"threshold": n, "banSeconds": s, "windowSeconds": w}`: ban after `n` blocked requests within `w` seconds (default 600). `threshold` and `banSeconds` are required unless `burst` is the only key; all three must be positive ints. |
| `ban.burst` | None | `{"threshold": 20, "windowSeconds": 60, "banSeconds": [900, 3600, 86400], "rules": [...]}`, every key optional: see [Burst bans](#burst-bans). |
| `bans` | Private | The app, to keep bans in its [ban registry](#manage-bans) and refuse keys banned by other guards. |
| `blocklist` | None | Optional shared `net.IpSet` to receive escalated bans. |
| `keyFn` | `request.clientIp()` | Custom identity used by IP checks and bans; defaults group IPv6 bans by /64. |

Allowlisting is a bypass, not a requirement that every client appear in the
list. An unknown option, a value of the wrong type or out of range, or a
malformed IP/CIDR entry raises `ValueError` when `gebweb.waf` is called, so a
typo fails at startup instead of silently allowing or denying nothing.

Without `rules`, every built-in set, every set in `ruleSets` and every check in
`customChecks` is active. With `rules`, only the listed names are active, built-in
or custom, so declaring a custom set or check does not switch it on when an
explicit list leaves it out. `rules` does not govern request constraints or
protocol checks; configure those with their own options, or switch any rule off
for part of the application with a scope's `skip`.

### Abuse guard options

| Option | Default | Meaning |
|--------|---------|---------|
| `threshold` | `3` | Probes within the window that trigger a ban. |
| `windowSeconds` | `600` | Probes older than this stop counting. |
| `banSeconds` | `3600` | Ban length. |
| `badPaths` | `[]` | More probe paths to treat the same way. |
| `match` | `"segment"` | `"segment"` matches on segment boundaries; `"substring"` matches anywhere. |
| `allowIps` | `[]` | Addresses and CIDR ranges never banned. With a custom `keyFn`, other entries match keys exactly. |
| `keyFn` | client IP | Identity to ban on; IPv6 is banned per /64. An empty key is never banned. |
| `logger` | none; the app logger in a section or `useAbuseGuard` | `func(string line): void` receiving one line when a ban starts; its errors are ignored. |
| `onBan` | none | `func(string key): void`, called when a client is banned. |
| `blocklist` | none | A `net.IpSet` that bans are also added to. |
| `bans` | private | The app: keep bans in its registry, shared with the WAF. |
| `message` | `"forbidden"` | The 403 `detail`. |

An unknown option, a value of the wrong type or range, or a malformed
`allowIps` entry raises `ValueError` when `gebweb.abuseGuard` is called.

### Section-only keys and hooks

| Section | Key | Meaning |
|---------|-----|---------|
| both | `enabled` | `false` leaves the guard out. |
| both | `priority` | Moves the guard from its framework priority. |
| both | `blocklist: true` | Bans into `gebweb.blocklist(app)`. |
| both | `hooks.keyFn` | A `gebweb.ClientKey` class: `key(Request request): string`. |
| `waf` | `hooks.onBlock` | A `gebweb.WafMatchHook` class: `onMatch(Request request, dict<string, any> hit): void`. |
| `waf` | `checks` | Check name to a `gebweb.WafCheck` class: `check(Request request): any`. |
| `abuseGuard` | `hooks.onBan` | A `gebweb.BanHook` class: `onBan(string key): void`. |

`gebweb.waf(opts)` and `gebweb.abuseGuard(opts)` return the middleware for
`gebweb.before`; the `gebweb.waf` module also exposes `ipInCidr`,
`ipMatchesAny` and `networkKey`. For the wider security setup, start with
[Security](27-security.md).

## Appendix: built-in lists

`sqli` (SQL injection):

- `(?i)\bunion\b\s+\bselect\b` - `UNION` followed by `SELECT`.
- `(?i)\bor\b\s+1\s*=\s*1` - the `OR 1=1` tautology.
- `(?i)';\s*--` - a quote and semicolon followed by a SQL comment.
- `(?i)\bsleep\s*\(` - a `sleep(` call, used for time-based probing.
- `(?i)\bxp_cmdshell\b` - the SQL Server command-shell procedure.
- `(?i)\bdrop\b\s+\btable\b` - `DROP TABLE`.
- `(?i);\s*(drop|union|select|insert|update|delete)\b` - a stacked statement
  after a semicolon.

`xss` (script injection):

- `(?i)<script\b` - a `<script` tag.
- `(?i)javascript:` - a `javascript:` URL.
- `(?i)\bon(error|load|click|mouseover|focus)\s*=` - the `onerror`, `onload`,
  `onclick`, `onmouseover` and `onfocus` event-handler attributes.
- `(?i)<iframe\b` - an `<iframe` tag.
- `(?i)<svg[^>]*\bon\w+\s*=` - an `<svg` tag with any `on...` attribute.
- `(?i)document\.cookie` - a read of `document.cookie`.

`rce` (shell and command execution):

- `(?i);\s*(cat|ls|wget|curl|bash|sh|nc|ncat|chmod)\b` - a semicolon followed
  by a common shell command.
- `\$\([^)]*\)` - `$(...)` command substitution.
- `(?i)\|\s*(sh|bash)\b` - a pipe into `sh` or `bash`.
- `(?i)/bin/(sh|bash)\b` - a path to `/bin/sh` or `/bin/bash`.
- `(?i)\b(system|exec|passthru|popen)\s*\(` - a `system(`, `exec(`,
  `passthru(` or `popen(` call.

`traversal` (path traversal in content):

- `\.\./` - `../`.
- `\.\.\\` - `..\`.
- `(?i)%2e%2e` - an encoded dot pair.
- `(?i)/etc/passwd` - the Unix password file.
- `(?i)/proc/self` - the Linux process self-inspection tree.
- `(?i)file://` - a `file://` URL.

Abuse guard probe paths, matched case-insensitively:

`.aws/credentials`, `.git-credentials`, `.s3cfg`, `.netrc`, `.boto`, `.npmrc`,
`.dockercfg`, `.pgpass`, `id_rsa`, `/.ssh/`, `/.git/`, `/.svn/`, `/.env`,
`wp-config.php`, `/wp-admin`, `/wp-login`, `/phpmyadmin`, `/pma/`,
`/server-status`, `/actuator/`, `/cgi-bin/`, `/etc/passwd`, `/proc/self`,
`/manager/html`, `../`, `..%2f`, `%2e%2e`.
