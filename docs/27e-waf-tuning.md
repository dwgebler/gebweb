# Tuning the WAF

<!-- doctest:strict -->
<!-- docsite:split-from 27a-waf.md -->

The [WAF](27a-waf.md) sometimes matches a request you want to accept: a support
form that contains code, an import larger than it scans, a path that looks like
an attack. This page shows how to let such a request through while the WAF keeps
checking everything else.

| You want to | See |
|---|---|
| Accept a field that legitimately holds code or SQL | [Narrow exclusions](#narrow-exclusions-for-legitimate-content) |
| Relax the WAF for one route, from its handler | [Route policies with @Waf](#route-policies-with-waf) |
| Change the rules for some paths, methods or clients | [Scopes](#scopes) |
| Scan headers, or stop scanning cookies | [Choose what each set inspects](#choose-what-each-set-inspects) |
| Accept large JSON, forms or uploads | [Large bodies](#large-bodies) |
| Switch a whole rule to logging | [Actions](27a-waf.md#actions-block-log-and-count) |
| Turn a protocol check off | [Protocol checks](27a-waf.md#protocol-checks) |

<a id="tuning-what-is-inspected"></a>

## Which option to use

Pick the narrowest option that lets the request through:

| Option | Changes | Applies to |
|---|---|---|
| [`exclusions`](#narrow-exclusions-for-legitimate-content) | Which signatures read a field, a header or a path | Individual fields, headers or paths |
| [`@Waf`](#route-policies-with-waf) | Scopes and exclusions, written on the handler | One route |
| [`scopes`](#scopes) | Rules, targets and actions | Some paths, methods or clients |
| [`targets`](#choose-what-each-set-inspects) | What each signature set reads | The whole app |

The examples pass the options in code, through a small module that builds an app
with a `/search` route. The same keys work in the `waf` section of
`config/services.yaml`:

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

## Route policies with @Waf

`@Waf(opts)` on a handler, or on a controller for all of its routes, narrows
the WAF for exactly the requests that route serves:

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

**Options.** `opts` takes the scope keys `skip`, `rules`, `targets` and
`actions`, and `exclusions` entries with `fields` or `headers` and no `paths`.
When both the controller and the handler carry `@Waf`, the handler's replaces
the controller's for that route. Allowlists, bans and request constraints are
unaffected.

**Which requests it covers.** The route's method (a GET route covers HEAD too)
and its path pattern, with each `{name}` matching one segment. A request gets
the policy of the route the router serves it to, chosen among every route gebweb
mounts (controllers, API resources, the docs, health and metrics endpoints):
when an undecorated `/docs/new` and a `@Waf` route `/docs/{slug}` both match,
`/docs/new` keeps the full WAF. Routes added straight to `gebweb.router(app)`
are not part of that choice.

The `waf` section and `gebweb.useWaf` read `@Waf` automatically;
`gebweb.waf(opts)` reads it when given `"routes": app`. An unknown key or rule
name raises `ValueError` naming the route, `@Waf on Class.method: ...`, when
the WAF is built or the route is registered, whichever comes later. When no
WAF reads the app's `@Waf` routes, `gebweb doctor` prints a note.

## Scopes

A scope adjusts the policy for the requests it selects. Here the TestClient's
loopback address is an internal client whose SQL matches are only logged, while
`/search` never runs the `traversal` set:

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

A scope needs at least one selector (`paths`, `methods` or `ips`), and a request
must match every selector it gives:

| Scope key | Meaning |
|-----------|---------|
| `paths` | Path prefixes on slash boundaries, as for exclusions. |
| `methods` | HTTP methods, case-insensitively. |
| `ips` | Addresses or CIDRs, matched against the identity from `keyFn`. |
| `skip` | Rules (any [rule name](27a-waf.md#what-is-inspected)) that do not run. |
| `rules` | Signature sets and custom checks that may run; others do not. |
| `targets` | Like the top-level option, for the sets it names. |
| `actions` | Like the top-level option, for the rules it names. |

When several scopes match, `skip` lists combine, `rules` lists narrow to the
names in all of them, and for `targets` and `actions` a later scope wins per
name.

Scopes replace per-path switches on individual checks: to stop a protocol
check on one path, `skip` it in a scope with those `paths`. A scope's `skip`
does not touch allowlists or bans, which apply before any rule runs.

## Choose what each set inspects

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

## Large bodies

A body larger than `maxScanBytes` (256 KiB by default) cannot be scanned, so
what happens depends on whether the app would parse it:

| Body over the limit | Result |
|---|---|
| JSON, a urlencoded form, or any body that the route binds | 403, in every `mode`, `log` and `count` included |
| An upload | Logged; only its form fields are scanned, with [one exception](#exactly-which-bodies-are-blocked) |
| Anything else | Logged and passed on unscanned |

Bodies within the limit are scanned as usual. Only an explicit `scanLimit`
action, set as below, changes either outcome.

### Accept larger bodies

When an endpoint legitimately takes larger JSON or form bodies, such as a bulk
import, let them through in one of three ways. This route takes large JSON while
another does not:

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

### Refuse large uploads

To refuse a large upload instead of passing its files on unscanned, put
`@Waf({"actions": {"scanLimit": "block"}})` on the handler (or its
controller). Every upload larger than `maxScanBytes` to that route then gets
403; raise `maxScanBytes` if the route must take larger files, so they are
scanned instead.

### Exactly which bodies are blocked

These bodies are blocked when they are over the limit:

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
