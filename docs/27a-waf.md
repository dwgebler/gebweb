# Web application firewall

<!-- doctest:strict -->

`gebweb.waf(opts)` creates before-middleware that checks request constraints,
protocol anomalies, content signatures and any custom checks you add. A match
normally returns 403 Problem Details before the controller runs. Use it alongside authentication, authorization,
parameterized SQL, output escaping and [browser security headers](27-security.md).
Signatures catch known patterns; they cannot establish that input is safe.

The WAF has no configuration section: its options include callables (block
hooks, loggers, custom checks), so it is installed in code with
`gebweb.before`. The security headers come from the `security` section.

## Start with observable rules

Turn on the security headers in `config/services.yaml`. Section middleware
runs ahead of every gate the application registers, so blocked responses get
the headers too:

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
```

This application installs the WAF, logs matched rule names and verifies that
ordinary requests still reach the controller:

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

For deployment, call the setup from your normal `build(conn)` and serve through
[the standard entry point](01-getting-started.md). Construct middleware once
at setup, not inside a handler: scanners and ban state belong to that instance.

## Options

| Option | Default | Meaning |
|--------|---------|---------|
| `rules` | Every built-in and custom set and check | Active signature sets and custom checks, by name. An empty list disables signatures and custom checks. Unknown names raise `ValueError`. |
| `ruleSets` | `{}` | Custom signature sets: `dict<string, list<string>>` of name to regex patterns; see [Custom signature sets](#custom-signature-sets). |
| `customChecks` | `{}` | Custom checks: `dict<string, callable>` of name to `func(any request): any`; see [Custom checks](#custom-checks). |
| `protocol` | All on | Per-check settings for the protocol checks; see [Protocol checks](#protocol-checks). |
| `mode` | `"block"` | `"log"` reports matches and lets the request continue; use `"block"` to enforce. |
| `allowIps` | `[]` | IPv4/IPv6 addresses or CIDRs that bypass all WAF checks, including bans. |
| `denyIps` | `[]` | Addresses or CIDRs that produce a match unless allowlisted. |
| `allowedMethods` | `[]` | Empty allows all methods; otherwise only listed methods pass. Names are uppercased. |
| `blockedHeaders` | `[]` | Match header presence, case-insensitively. |
| `blockUserAgents` | `[]` | Case-insensitive substrings of `User-Agent` to match. |
| `maxBodyBytes` | `0` | Optional body byte limit; zero disables it. Exceeding it is a WAF match, normally 403. |
| `exclusions` | `[]` | Scoped signature and custom-check exemptions; see below. |
| `message` | `"forbidden"` | The 403 Problem Details `detail`. |
| `logger` | Print to stdout | `func(string line): void` receiving a formatted match, check-failure or malformed-IP message. |
| `onBlock` | None | `func(any request, dict<string, any> hit): void`, called on a match in both modes. |
| `ban` | None | `{"threshold": n, "banSeconds": s}`; both keys are required. |
| `blocklist` | None | Optional shared `net.IpSet` to receive escalated bans. |
| `keyFn` | `request.clientIp()` | Custom identity used by IP checks and bans; defaults group IPv6 bans by /64. |

Allowlisting is a bypass, not a requirement that every client appear in the
list. Invalid IP/CIDR entries are logged during construction and ignored.
Provide valid, positive ban settings and use the documented option/rule names.

Without `rules`, every built-in set, every set in `ruleSets` and every check in
`customChecks` is active. With `rules`, only the listed names are active, built-in
or custom, so declaring a custom set or check does not switch it on when an
explicit list leaves it out. `rules` does not govern request constraints or
protocol checks; configure those with their own options.

## What gets inspected

Every check is listed below. Checks stop at the first match, in this order:

1. An allowlisted identity (`allowIps`) bypasses the middleware.
2. An identity with an active local ban is rejected with 403 immediately, before
   any hook or log line.
3. Request constraints: `denyIp`, `method`, `blockedHeader`.
4. Protocol checks, cheapest first: `headerCount`, then path checks (`nullByte`,
   `pathTraversal`, `invalidEncoding`), query checks (`nullByte`,
   `invalidEncoding`), then one pass over the headers (`methodOverride`,
   `headerSize`, `nullByte`).
5. Request constraints: `bodySize`, then `userAgent`.
6. Signatures (built-in and custom sets) against the query string, the body,
   then string-valued headers.
7. Custom checks, in the order they were declared.

The `rule` in a hit, in `onBlock` and in the log line is the name in the
first column of each table below.

### Request constraints

| Rule | Option | Matches when |
|------|--------|--------------|
| `denyIp` | `denyIps` | The identity from `keyFn` is in a listed address or CIDR. |
| `method` | `allowedMethods` | The list is non-empty and the uppercased method is not in it. |
| `blockedHeader` | `blockedHeaders` | Any listed header is present, whatever its value. |
| `bodySize` | `maxBodyBytes` | The limit is positive and the body is larger, in bytes. A dict or list body counts its JSON serialization. |
| `userAgent` | `blockUserAgents` | `User-Agent`, lowercased, contains any listed substring. |

### Protocol checks

These run by default. Each is reported under its own rule name and can be
retuned or switched off through `protocol`, a dict keyed by rule name:

| Rule | Default | Matches when |
|------|---------|--------------|
| `headerCount` | `100` | The request has more distinct header names than the limit. Repeated headers arrive joined into one value and count once. |
| `nullByte` | `true` | The path, query string or a header value contains a NUL character or the text `%00`. |
| `pathTraversal` | `true` | The path, after turning `\` into `/` and decoding up to three more layers, contains a `..` segment. |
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

The defaults are chosen not to break ordinary applications. Browsers send far
fewer than 100 headers. A browser caps each cookie at about 4 KiB, so a 16 KiB
`headerSize` leaves room for a `Cookie` header carrying several large cookies;
it is twice the 8 KiB per-line default of common reverse proxies, so a request
that passed such a proxy also passes here. The server's own limit on the whole
header block is 1 MiB.

Gebweb does not honour method-override headers, so an application never needs
them; a client sending one is usually probing for a proxy or framework that
does. Turn `methodOverride` off only if something in front of the application
relies on them.

The HTTP server already decodes and canonicalizes the path before the WAF sees
it: a single-encoded `%2e%2e` or `..%2f` has been resolved, and a malformed
path escape is rejected with 400. `pathTraversal` therefore catches what
survives that step: double-encoded forms such as `%252e%252e` or `..%252f`, and
backslash forms such as `..%5c`. Requests built directly, as `TestClient`
does, are decoded but not canonicalized, so a plain `..` segment matches too.
`invalidEncoding` rejects legacy non-UTF-8 query encodings such as a Latin-1
`%E9`; switch it off if old clients still send them.

There is no framing check. The server rejects a request with differing
`Content-Length` values (400) or an unsupported `Transfer-Encoding` (501), and
for a chunked request it removes `Content-Length` and consumes
`Transfer-Encoding` before the application runs, so the WAF never sees
conflicting framing headers.

### Signatures

Every pattern is an RE2 regular expression; `(?i)` makes it case-insensitive.
All active sets, built-in and custom, are compiled once into a single scanner,
so each value is scanned in one pass.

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

The query string and URL-encoded form body are checked raw and after up to
three URL-decoding steps. Other text bodies and header values are scanned
without that URL decoding. With field exclusions, JSON is parsed and walked;
without them its text representation is scanned. Raw `bytes` bodies count
toward the size limit but are not content-signature scanned. This is not a
multipart/file-upload parser, HTML sanitizer, SQL parser or recursive decoder
for every possible encoding. Signatures do not scan the path; the
`pathTraversal` protocol check covers encoded traversal there, and the
[abuse guard](09-middleware.md#abuse-guard) covers known probe paths.

Use application/server body caps to protect resource consumption. WAF checking
happens after a request is available. For dictionary/list bodies, its size
check uses the JSON serialization supplied to the scanner, not an original
wire representation with whitespace preserved.

## Custom signature sets

`ruleSets` adds named sets of regex patterns for content your application
should never receive. They are compiled into the same scanner as the built-in
sets, so they inspect the same targets (query, body, headers) with the same
decoding, are selected by `rules`, are scoped by `exclusions` and are reported
under their own name:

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

## Custom checks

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

## Trial rules and collect diagnostics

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

The default log line includes `rule`, `target`, client identity, method and path;
it does not print the matched value. To send it through an application logger,
pass a callback that calls your configured logger's method. WAF logging is not
automatically routed through `gebweb.logger(app)`.

`hit` contains `rule`, `target` and `value`. Signature values are truncated to
200 characters, but can still contain credentials or personal data. Record
only what your diagnostic policy allows. Hooks run synchronously and errors
propagate, so keep them bounded and reliable. `onBlock` also runs in log mode;
its name does not mean a rejection happened. Already-banned requests return
403 before new-match hooks/logging.

## Narrow exclusions for legitimate content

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

Every value is a list of strings. An entry needs paths, fields or headers.
Unknown exclusion keys, unknown excluded rule names and invalid entry shapes
raise `ValueError` during construction. Multiple matching entries combine
their exemptions. A paths-only entry exempts all signatures on those paths;
it does not exempt IP rules, bans, request constraints, protocol checks or
custom checks. A custom check is exempted only when its name is listed in a
paths-only entry's `rules`, since a check sees the whole request rather than a
field; naming a check in an entry with `fields` or `headers` raises
`ValueError`. Protocol checks are switched off through `protocol`, not
`exclusions`.

Field exemptions apply to query/form pairs and parsed JSON, not arbitrary raw
text or multipart file contents. Exempting a field does not make it safe to
render as HTML or execute. Continue validating and escaping it at its use site.

## Client identity and bans

Use the engine-resolved client IP. Behind a reverse proxy, configure only the
actual proxy addresses in `server.trustedProxies`; see
[Deployment](37-deployment.md#options-and-precedence). Do not trust an arbitrary
caller-supplied header as the identity. A custom `keyFn` changes the value used
by IP lists as well as ban keys; non-IP account identifiers cannot match CIDRs.

This in-process test uses the TestClient's loopback address and no sleeps:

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

Each matching request in block mode adds one offence; reaching the threshold
starts the ban. There is no configurable offence time window. State belongs
to this middleware instance, is not shared across processes and disappears on
restart. IPv6 identities use a /64 ban key by default; a custom `keyFn` uses its
returned key directly. Log mode does not accumulate offences.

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
address already rejected by the server. Use a new deployment/configuration to
trial changes; there is no public WAF reset or distributed-ban API.

## Assets and middleware order

Register browser security setup before WAF before-middleware so a rejected
response can still carry its nonce policy. Register gates deliberately: an
earlier before-middleware response prevents later WAF checks.

[Assets](26-assets.md#middleware) run these app middleware chains by default.
`middleware: false` bypasses them for asset URLs. The abuse guard independently
checks probe paths; install it too when needed. Review allowlists, exclusions
and proxy trust as part of deployment rather than treating the WAF as the only
access boundary.

## Reference

`gebweb.waf(opts)` wraps `gebweb.waf.waf(opts)` and returns a callable for
`gebweb.before`. The `gebweb.waf` module also exposes `ipInCidr`,
`ipMatchesAny` and `networkKey`. For the wider security setup, start with
[Security](27-security.md).
