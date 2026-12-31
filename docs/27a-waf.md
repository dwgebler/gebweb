# Web application firewall and abuse guard

<!-- doctest:strict -->

Gebweb has two request guards that turn away hostile traffic before your
controllers run:

- The **WAF** (web application firewall) inspects each request for attack
  payloads, protocol anomalies and anything your own checks reject, and answers
  403 Problem Details on a match.
- The **abuse guard** watches for clients probing for files and admin panels no
  real client asks for, and bans them.

Both share one ban registry, so a client either of them bans is refused by both.
This page covers turning them on, what the WAF checks and every WAF option.
Three more pages belong to it: [Tuning the WAF](27e-waf-tuning.md),
[Custom WAF rules](27c-waf-custom-rules.md) and
[Bans and the abuse guard](27d-bans-abuse-guard.md).

| You want to | See |
|---|---|
| Turn the guards on | [Quick start in log mode](#quick-start-in-log-mode) |
| Know what they protect you from | [What the guards do and do not do](#what-the-guards-do-and-do-not-do) |
| Run behind a proxy or load balancer | [Client identity](#client-identity) |
| Go from logging to blocking | [Rolling out](#rolling-out) |
| Log, count or block one rule | [Actions](#actions-block-log-and-count) |
| Find out why a request was blocked | [What is inspected](#what-is-inspected) |
| Stop a false match, or accept large bodies | [Tuning the WAF](27e-waf-tuning.md) |
| Add your own patterns and checks | [Custom WAF rules](27c-waf-custom-rules.md) |
| Refuse repeat offenders, lift a ban, stop scanners | [Bans and the abuse guard](27d-bans-abuse-guard.md) |
| Look up an option | [WAF options](#waf-options), [abuse guard options](27d-bans-abuse-guard.md#abuse-guard-options) |
| Judge the cost per request | [Limits and performance](#limits-and-performance) |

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

### The WAF in code

`gebweb.waf(opts)` returns the WAF as middleware, with the section's keys as
options. The other examples in these pages use it, so that each can pass its own
options, including functions. This module builds the app they use:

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

## What the guards do and do not do

The guards turn away automated scanning and known attack strings before a
controller runs, and they make repeat offenders cheap to refuse. They do not
make input safe:

- **Known patterns only.** A payload written to avoid the signatures gets
  through, and legitimate text sometimes matches. Keep using parameterized SQL,
  output escaping, authentication, authorization and the
  [browser security headers](27-security.md); treat the guards as one layer,
  not the access boundary.
- **No deep inspection.** They do not inspect uploaded files beyond their raw
  bytes, sanitize HTML, parse SQL or decode every possible encoding.
  [What is inspected](#what-is-inspected) lists exactly what they read.
- **Large bodies.** A body larger than `maxScanBytes` is not signature-scanned,
  apart from the form fields of an upload; see
  [Large bodies](27e-waf-tuning.md#large-bodies) for which such bodies are
  blocked and which pass.

## Client identity

Bans, IP lists and scopes, in both guards, work on the client address the server
resolved.

**Behind a proxy.** Behind a reverse proxy or load balancer, list only the
proxy's addresses in the `server` section's `trustedProxies`, or in
`GEBWEB_TRUSTED_PROXIES` (see
[Deployment](37-deployment.md#options-and-precedence)). The server then takes
the client address from `X-Forwarded-For` for requests from those proxies, and
a direct client cannot spoof it. If the proxy is missing from `trustedProxies`,
every request appears to come from the proxy, and the first ban refuses every
client.

**Shared addresses.** Clients behind one corporate gateway or carrier-grade NAT
share an address, so a ban there reaches all of them. Keep `banSeconds` short
and add known shared addresses to `allowIps` when that matters.

**IPv6.** An IPv6 client is banned by its /64 network, since one host usually
controls a whole /64.

**Your own key.** A custom key replaces the address, for both guards: `keyFn` in
code, or a `ClientKey` class in the `hooks` section key. The key is used as
given, so a non-IP key cannot match the CIDRs in `allowIps`, `denyIps` or a
scope's `ips`, and cannot enter a connection blocklist.

## How a request is evaluated

The guards run as before-middleware at their
[framework priority](29b-configuration-sections.md#middleware-order): the abuse
guard at 800, then the WAF at 600, both after the security headers and before
sessions, so refused clients cost no session work. The
[`rateLimit` section](09a-built-in-middleware.md#rate-limiting) runs at 700, between
them, and the [`cors` section](09a-built-in-middleware.md#cors) at 850, before both, so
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
| `scanLimit` | `maxScanBytes` | The body is larger than the limit, in bytes. The body is not signature-scanned, apart from the form fields of an upload; the path, query string and cookies still are. Whether it is blocked or logged is described in [Large bodies](27e-waf-tuning.md#large-bodies). |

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

A signature is a pattern that a known kind of attack contains. The built-in sets
are `sqli` (SQL injection), `xss` (script injection), `rce` (shell and command
execution) and `traversal` (path traversal in content); their patterns are
listed in the [appendix](27c-waf-custom-rules.md#appendix-built-in-lists). Every
pattern is an RE2 regular expression; `(?i)` makes it case-insensitive.

All active sets, built-in and custom, are compiled once into a single scanner,
so each value is scanned in one pass. An attacker may encode a payload, so the
scanner reads decoded forms too:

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
  [Narrow exclusions](27e-waf-tuning.md#narrow-exclusions-for-legitimate-content)).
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
   [Large bodies](27e-waf-tuning.md#large-bodies).
2. For each false match, narrow what is inspected with
   [targets, scopes or exclusions](27e-waf-tuning.md#tuning-what-is-inspected).
3. Give noisy rules `count`, so they are counted but not logged.
4. Switch `mode` to `block`, or block rule by rule through `actions`.
5. Add `ban` once blocking is quiet, so repeat offenders are refused outright.

### Actions: block, log and count

Every match has an action. `mode` sets it for every rule, and `actions`
overrides it per rule, by any rule name from the tables above:

| Action | Request | Log line | `onBlock` | Metrics counter |
|---|---|---|---|---|
| `block` | Refused with 403 | Yes | Called | Counts |
| `log` | Continues | Yes | Called | Counts |
| `count` | Continues | No | Called | Counts |

Use `count` for rules too noisy to log:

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

**The log line** includes `rule`, `target`, `action`, client identity, method
and path; it does not print the matched value. A guard installed by its section
or by `gebweb.useWaf` writes it through the app logger at `warn` level;
`gebweb.waf(opts)` prints it to stdout unless `logger` is given. A logger that
throws is ignored, so logging never turns a match into an error.

When a match starts a ban, one more line records it, such as
`[waf] ban ip=203.0.113.9 rule=sqli offences=5 seconds=900`; requests refused
during the ban are not logged.

**The hit** is a dict:

| Key | Holds |
|-----|-------|
| `rule`, `action` | The rule's name, and `block`, `log` or `count`. |
| `target` | The part of the request, such as `query` or `body`. |
| `field` | The query parameter, form field, header or cookie, or the path to a JSON value such as `customer.note`. `null` when the match is in no single one, as in a plain text body. |
| `match` | The matched text with up to 40 characters on each side, at most 200 in all, and `...` where it was cut. Empty for a rule that matches no text, such as `bodySize`. |
| `value` | The first 200 characters of what was scanned, which can be the whole query string or body. |

This hook records which field matched, and why:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "mode": "log",
    "mask": ["iban"],
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} in ${hit["field"]}: ${hit["match"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
client.get("/search?page=2&q=chairs+%3Cscript%3E");
client.get("/search?q=chairs&token=%3Cscript%3E");
client.get("/search?q=chairs&iban=%3Cscript%3E");
```

```text
xss in q: chairs <script>
xss in token: ******
xss in iban: ******
```

`match` is `******` for every cookie, and for a field or header whose name
suggests a secret, such as `password`, `token`, `api_key` or `Authorization`.
`mask` adds names of your own, in any letter case. It is also hidden when the
field's text gives such a name a value, as in `next=/callback?token=...`, and, for a
match in no single field, when the text mentions such a name. `value` is never masked, and
`match` can still hold personal data, so record only what your diagnostic policy
allows.

**Hooks:**

- Hooks run synchronously and their errors propagate, so keep them bounded
  and reliable.
- `onBlock` runs for `log` and `count` matches too; its name does not mean a
  rejection happened.
- A request from an already banned client gets 403 before any hook or log
  line runs.

## Configuration

The `waf` and `abuseGuard` sections of `config/services.yaml` install the
guards at startup, at their
[framework priority](29b-configuration-sections.md#middleware-order), with the
factory options as keys. Here the WAF runs a check of your own, and one probe
bans a client:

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

**Code from YAML.** Options that are code have YAML equivalents: `checks` maps a
check name to a class implementing `gebweb.WafCheck`, and `hooks` names a class
for `onBlock` (`gebweb.WafMatchHook`), `keyFn` (`gebweb.ClientKey`) or, for either
guard, `onBan` (`gebweb.BanDetailHook` or `gebweb.BanHook`). DI builds each class at startup, so its
constructor can take services.

**Refusing at connection level.** `blocklist: true` bans into the app's
connection blocklist, `gebweb.blocklist(app)`, which `gebweb.cli`, `serve` and
`listen` pass to the server as `ipBlocklist` unless given one; `gebweb doctor`
notes it.

**What a section adds.** Guards installed this way, or with
`gebweb.useWaf(app, opts)` and `gebweb.useAbuseGuard(app, opts)`, keep their bans
in the app's [registry](27d-bans-abuse-guard.md#manage-bans), so a client either
guard bans is refused by both. WAF matches count in the app's
[metrics](32-health-checks.md#metrics) when metrics are on, and the WAF logs
through the app logger at `warn` level unless the options pass `logger`.

**Sections and code together.** A `useWaf` or `useAbuseGuard` call with options
replaces its section, and `gebweb doctor` reports the section it overrides;
the call accepts hook instances as well as class names. Code can also add
[rule sets and checks](27c-waf-custom-rules.md#rule-sets-and-checks-in-configuration)
to the section's WAF before startup.

**What is checked, and when.** Rule names are checked when the WAF is installed,
so a name nothing adds fails startup; everything else in the sections, including
the hook class names, is checked when the file loads, and the error names the
section and the file.

**Percent signs in patterns.** Patterns in `waf.ruleSets` and
`abuseGuard.badPaths` are taken literally, so `100%off` or `%27` need no
escaping. A pattern that is entirely one marker, such as `"%env(WAF_PATTERN)%"`
or `"%waf.coupons%"`, is resolved.

### WAF options

Each option is a `gebweb.waf(opts)` key and, except the callables, a key of
the `waf` section.

| Option | Default | Meaning |
|--------|---------|---------|
| `routes` | none; the app in a section or `useWaf` | The app, whose [`@Waf`](27e-waf-tuning.md#route-policies-with-waf) routes the WAF applies. |
| `rules` | Every built-in and custom set and check | Active signature sets and custom checks, by name. An empty list disables signatures and custom checks. Unknown names raise `ValueError`. |
| `ruleSets` | `{}` | Custom signature sets: `dict<string, list<string>>` of name to regex patterns; see [Custom signature sets](27c-waf-custom-rules.md#custom-signature-sets). |
| `customChecks` | `{}` | Custom checks: `dict<string, callable>` of name to `func(any request): any`; see [Custom checks](27c-waf-custom-rules.md#custom-checks). |
| `protocol` | See the table | Per-check settings for the protocol checks; see [Protocol checks](#protocol-checks). |
| `targets` | Per set | Set name to the inputs it scans; see [Choose what each set inspects](27e-waf-tuning.md#choose-what-each-set-inspects). |
| `mode` | `"block"` | The action for every rule without its own: `"block"`, `"log"` or `"count"`; see [Actions](#actions-block-log-and-count). Any other value raises `ValueError`. |
| `actions` | `{}` | Rule name to `"block"`, `"log"` or `"count"`, overriding `mode` for that rule. |
| `scopes` | `[]` | Adjustments to rules, targets and actions for matching paths, methods or client addresses; see [Scopes](27e-waf-tuning.md#scopes). |
| `metrics` | None | The app. Each match increments `gebweb_waf_matches_total` in its [metrics](32-health-checks.md#metrics) output. |
| `allowIps` | `[]` | IPv4/IPv6 addresses or CIDRs that bypass all WAF checks, including bans. |
| `denyIps` | `[]` | Addresses or CIDRs that produce a match unless allowlisted. |
| `allowedMethods` | `[]` | Empty allows all methods; otherwise only listed methods pass. Names are uppercased. |
| `blockedHeaders` | `[]` | Match header presence, case-insensitively. |
| `blockUserAgents` | `[]` | Case-insensitive substrings of `User-Agent` to match. |
| `maxBodyBytes` | `0` | Optional body byte limit; zero disables it. Exceeding it is a WAF match, normally 403. |
| `maxScanBytes` | `262144` | Bodies larger than this, in bytes, are not signature-scanned, apart from the form fields of an upload, and report a `scanLimit` match; zero scans every body. |
| `maxScanValues` | `5000` | JSON bodies with more values than this are scanned as text, raw and with string escapes decoded, instead of walked value by value; zero leaves only the request's `maxBodyValues` limit. |
| `exclusions` | `[]` | Scoped signature and custom-check exemptions; see [Narrow exclusions](27e-waf-tuning.md#narrow-exclusions-for-legitimate-content). |
| `message` | `"forbidden"` | The 403 Problem Details `detail`. |
| `logger` | Stdout; the app logger in a section or `useWaf` | `func(string line): void` receiving a formatted line for each `block` or `log` match, each check failure and each ban it starts; its errors are ignored. A field holding spaces, quotes, control or non-ASCII characters is quoted with those bytes written as `\xNN`, so a request cannot forge a log line. |
| `onBlock` | None | `func(any request, dict<string, any> hit): void`, called on every match whatever its action. |
| `mask` | `[]` | More field, header and cookie names whose text is hidden in a hit's `match`; see [the hit](#trial-rules-and-collect-diagnostics). |
| `onBan` | None | `func(string key, dict<string, any> ban): void`, or with only the key, called when a match starts a ban; see [Reacting to a ban](27d-bans-abuse-guard.md#reacting-to-a-ban). |
| `ban` | None | `{"threshold": n, "banSeconds": s, "windowSeconds": w}`: ban after `n` blocked requests within `w` seconds (default 600). `threshold` and `banSeconds` are required unless `burst` is the only key; all three must be positive ints. |
| `ban.burst` | None | `{"threshold": 20, "windowSeconds": 60, "banSeconds": [900, 3600, 86400], "rules": [...]}`, every key optional: see [Burst bans](27d-bans-abuse-guard.md#burst-bans). |
| `bans` | Private | The app, to keep bans in its [ban registry](27d-bans-abuse-guard.md#manage-bans) and refuse keys banned by other guards. |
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

### Section-only keys and hooks

| Section | Key | Meaning |
|---------|-----|---------|
| both | `enabled` | `false` leaves the guard out. |
| both | `priority` | Moves the guard from its framework priority. |
| both | `blocklist: true` | Bans into `gebweb.blocklist(app)`. |
| both | `hooks.keyFn` | A `gebweb.ClientKey` class: `key(Request request): string`. |
| `waf` | `hooks.onBlock` | A `gebweb.WafMatchHook` class: `onMatch(Request request, dict<string, any> hit): void`. |
| `waf` | `checks` | Check name to a `gebweb.WafCheck` class: `check(Request request): any`. |
| both | `hooks.onBan` | A `gebweb.BanDetailHook` class: `onBan(string key, dict<string, any> ban): void`, or a `gebweb.BanHook` class: `onBan(string key): void`. |

`gebweb.waf(opts)` and `gebweb.abuseGuard(opts)` return the middleware for
`gebweb.before`; the `gebweb.waf` module also exposes `ipInCidr`,
`ipMatchesAny` and `networkKey`. For the wider security setup, start with
[Security](27-security.md).

## Limits and performance

- **Scanning cost.** The scanner is built once per set of active rules and
  scans each value in one pass. Its cost grows with the body, so
  `maxScanBytes` (256 KiB by default) bounds it: a larger body is reported as
  `scanLimit` and not scanned. See
  [Large bodies](27e-waf-tuning.md#large-bodies) for what happens to it. A body
  just under the default limit can take more than a hundred milliseconds of CPU
  to scan, on any path, before routing; raising the limit raises that cost in
  proportion.
- **Decoded JSON.** Walking the parsed values of a JSON body costs per value,
  so the WAF decodes a body only when it holds at most `maxScanValues` values
  (5000 by default), counting every object, array, key value and element. A
  body with more is scanned as text, as a malformed one is: the `body`
  rules and every `body:NAME` rule run against the whole text, as received
  and with its string escapes decoded. Zero leaves only the request's
  `maxBodyValues` limit.
- **Body size.** `maxBodyBytes` is a WAF match, checked once the body has
  arrived. To stop large bodies before they are read, use the server's and the
  app's body limits; see
  [Request body limits](27-security.md#request-body-limits). A dict or list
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
