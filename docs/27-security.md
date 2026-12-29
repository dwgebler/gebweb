# Security

<!-- doctest:strict -->

This chapter covers the settings that protect every response and request: the
security headers Gebweb sends to browsers, the Content Security Policy that
limits which scripts a page may run, HTTPS enforcement, and the limits on
request body size. The defaults apply without any configuration; read on to
tighten or relax them.

They are one layer among several. Authentication identifies a caller,
authorization controls access, and a [WAF](27a-waf.md) adds signature and
request filtering. None of them replaces the others, or input validation.

| You want to | See |
|---|---|
| Know which headers are sent, or change them | [Defaults](#defaults) |
| Limit upload or JSON size | [Request body limits](#request-body-limits) |
| Allow a script, style or other origin | [Content Security Policy](#content-security-policy) |
| Try a policy without enforcing it | [Report-only mode](#report-only-mode) |
| Make browsers use HTTPS | [HSTS](#hsts) |
| Use different headers for some routes | [Per-route policies](#per-route-policies) |

The [Security overview](27-security-overview.md) lists what Gebweb protects
against by default, attack by attack, with what is left to your application
and a production checklist. Other controls have their own chapters:

| Concern | Guide |
|---------|-------|
| Authentication and route authorization | [Authentication](40-authentication.md) |
| Cross-site form submissions | [CSRF](23-csrf.md) |
| Session cookies and form data | [Flash and sessions](24-flash.md), [Session stores](24a-session-stores.md), [Forms](25-forms.md) |
| Expiring links in emails and downloads | [Signed URLs](27b-signed-urls.md) |
| Verification, password reset, remember-me, two-factor sign-in and lockout | [Account flows](40a-account-flows.md) |
| Payload filtering, IP rules and bans | [Web application firewall](27a-waf.md) |
| Rate limits, probe blocking and admission | [Built-in middleware](09a-built-in-middleware.md) |
| Static files and untrusted uploads | [Assets](26-assets.md), [Storage](21-storage.md) |
| TLS, trusted proxies and server limits | [Deployment](37-deployment.md) |

## Defaults

Every app sends the default security headers below, with or without a
`security` section, including a baseline Content-Security-Policy with a fresh
script nonce per request and, on HTTPS requests outside `dev`, HSTS. The
section in `config/services.yaml`, or `gebweb.useSecurity(app, opts)`, tunes
them; the request nonce is published to templates as `cspNonce`. An empty
section takes the defaults:

<!-- doctest:file config/services.yaml -->
```yaml
security: {}
```

Gebweb adds the headers after all middleware, to every response: handler
results, middleware answers, errors, 404s, files and streams. The nonce is
created before the request-phase middleware runs, so it is there even when a
gate answers early:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let response = gebweb.TestClient(app).get("/missing");
io.println(response.status);
io.println(response.headers["X-Content-Type-Options"]);
io.println(response.headers["X-Frame-Options"]);
io.println(response.headers["Referrer-Policy"]);
string policy = response.headers["Content-Security-Policy"] as string;
io.println(policy.startsWith("default-src 'self'; script-src 'self' 'nonce-"));
io.println(response.headers.contains("Strict-Transport-Security"));
```

```text
404
nosniff
DENY
strict-origin-when-cross-origin
true
false
```

The baseline policy, with `<nonce>` the request's nonce and `<swagger>` the
pinned Swagger UI distribution on
`https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.17.14/` that the `/docs` page
loads outside a built binary, is:

```text
default-src 'self';
script-src 'self' 'nonce-<nonce>' <swagger>swagger-ui-bundle.js;
style-src 'self' 'unsafe-inline' <swagger>swagger-ui.css;
img-src 'self' data:;
font-src 'self' data:;
object-src 'none';
base-uri 'self';
frame-ancestors 'none'
```

It is sent as one line. `frame-ancestors` follows `frameOptions`: `'none'` for
`DENY`, `'self'` for `SAMEORIGIN`, and left out when `frameOptions` is empty or
another value. Inline scripts run only with `nonce="{{ cspNonce }}"`; inline
styles and `style` attributes are allowed. Gebweb's own pages (the `/docs` page,
the profiler bar and pages, error responses and the account-flow pages) work
with it. The baseline HSTS header is `max-age=31536000`. It is sent only on
HTTPS requests, that is TLS or, from a trusted proxy,
`X-Forwarded-Proto: https`, and not when `GEBWEB_ENV` is `dev`.

| Option | Default | Meaning |
|--------|---------|---------|
| `contentTypeOptions` | `true` | Emit `X-Content-Type-Options: nosniff`; false stops Gebweb adding it, but the Geblang HTTP server still sends `nosniff` on every response that does not set the header. |
| `frameOptions` | `"DENY"` | `X-Frame-Options` value; an empty string suppresses it. |
| `referrerPolicy` | `"strict-origin-when-cross-origin"` | `Referrer-Policy` value; an empty string suppresses it. |
| `csp` | Omitted | Directive dictionary replacing the baseline policy; omitted or `true` sends the baseline, `false` sends no CSP header. |
| `cspReportOnly` | `false` | Use the report-only CSP header instead of enforcement, for the baseline or a configured policy. |
| `hsts` | Omitted | HSTS settings. A dictionary is sent on every response, in every environment and over plain HTTP too. Omitted or `true` sends the baseline only on HTTPS requests outside `dev`; `false` sends none. |
| `enabled` | `true` | `false` sends none of these headers. |

The options are the section's keys. Suppressing a header stops Gebweb adding it;
it does not remove a header already supplied elsewhere.

**Headers a response already carries** are kept, in any letter case. The one
exception is a returned plain response dict, because the dict may hold client
data. It cannot set `X-Content-Type-Options`, `X-Frame-Options`,
`Strict-Transport-Security`, `Referrer-Policy` or the Content-Security-Policy
header Gebweb sends for that route:

- Gebweb replaces those with its own values.
- It removes a `Strict-Transport-Security` from such a dict on a request it
  sends no HSTS header on: with the baseline, a plain-HTTP request or any
  request in `dev`; with `hsts: false`, every request.

**To send a different value for one route,** return a `Response`, for example
`this.html(body, 200, {"X-Frame-Options": "SAMEORIGIN"})` or
`http.response(...).withHeader(...)`, or set the header in your own `gebweb.use`
middleware.

The 500 response that `dev` returns for an unhandled exception carries the same
headers. To send none of the headers:

```yaml
security:
  enabled: false
```

or `gebweb.useSecurity(app, {"enabled": false})` in code. For example, a
same-origin framing policy:

```yaml
security:
  frameOptions: SAMEORIGIN
  referrerPolicy: no-referrer
```

A test or a policy computed at runtime can pass the same options to
`gebweb.useSecurity(app, opts)` instead:

- **Precedence.** A call given options wins over the section, a bare
  `gebweb.useSecurity(app)` reads it, and `gebweb doctor` reports a section that
  code overrides.
- **Order.** The headers go on last wherever the call is. The section's
  `priority` (900 by default) only sets where in the request phase the
  `cspNonce` value becomes visible to before-middleware, as listed under
  [middleware order](29b-configuration-sections.md#middleware-order).
- **Skipping.** `req.skipMiddleware("security")` in before-middleware sends no
  security headers for that request.

<!-- doctest:fragment context=app -->
```gb
gebweb.useSecurity(app, {"frameOptions": "SAMEORIGIN", "referrerPolicy": "no-referrer"});
```

## Request body limits

The default application limit is 10 * 1024 * 1024 bytes. The `maxBodyBytes`
section changes it:

<!-- doctest:file config/services.yaml -->
```yaml
maxBodyBytes:
  maxBytes: 1024
```

In code, `gebweb.useMaxBodyBytes(app, 1024)` does the same and wins over the
section. `0` removes the limit. The limit is also passed to the HTTP server
unless server options override it. The server limit protects buffering at the
transport boundary; route-level checks run after the request is available to the
framework.

A body that is parsed as JSON (`@Body`, `Request.json()`, `@ApiResource`) or as
a urlencoded form has a lower limit, `maxJsonBytes`, of 1024 * 1024 bytes by
default; a larger one gets 413. Multipart uploads and raw bodies keep the
`maxBytes` limit. A urlencoded form with more than 10000 fields gets 400. Set
`maxJsonBytes` in the section, or pass it as the third argument of
`gebweb.useMaxBodyBytes(app, maxBytes, maxJsonBytes)`; `0` disables it.

A JSON body may also hold at most 1000000 values, counting every object, array
and scalar. `maxBodyValues` in the `server` section, or in the options given to
`gebweb.cli`, `serve` or `listen`, changes the limit; `0` removes it. A body
over the limit, or malformed JSON, is answered 400 with the detail
`invalid JSON body: ` and the parser's message, whether it is read by `@Body`,
`Request.json()`, `@ApiResource` or the form helpers.

This example accepts a small upload and rejects one above a tighter route cap:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/upload")
class SmallUpload {
    @Post("")
    @MaxBody(4)
    func upload(): dict<string, any> {
        return {"accepted": true};
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.request("POST", "/upload", "four", {}).status);
io.println(client.request("POST", "/upload", "larger", {}).status);
```

```text
200
413
```

How the caps combine:

- `maxBytes: 0` disables the app cap. A route cap can tighten a positive
  app/server cap; it cannot make an already rejected request acceptable.
- The WAF's optional body limit is separate and produces a WAF match/403. Use
  server limits to bound the bytes accepted from a connection.
- **In tests,** app and route cap checks inspect string bodies. A raw `bytes`
  body passed directly to `TestClient` does not exercise those checks; live HTTP
  supplies a string. Use string test bodies and real HTTP tests to verify those
  caps.

## Content Security Policy

CSP keys use camelCase, rendered as kebab-case: `defaultSrc` becomes
`default-src`. Values are lists of strings. The exact string `"'nonce'"`
expands to a fresh `"'nonce-<value>'"` source expression on each request.
The policy is read when the app is set up; changing it afterwards has no
effect.

Create `templates/secure.html`:

<!-- doctest:file templates/secure.html -->
```html
<h1>Secure page</h1>
<script nonce="{{ cspNonce }}">document.title = 'Ready';</script>
```

Configure views and a policy with a script nonce:

<!-- doctest:file config/services.yaml -->
```yaml
views: {}
security:
  csp:
    defaultSrc: ["'self'"]
    scriptSrc: ["'self'", "'nonce'"]
    objectSrc: ["'none'"]
    baseUri: ["'self'"]
```

This program checks that the template nonce matches its response header and
that another request gets a different nonce, without printing random values:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/secure")
class SecurePage extends gebweb.Controller {
    @Get("")
    func page(gebweb.Request request): gebweb.Response {
        return this.view(request, "secure.html", {});
    }
}

let client = gebweb.TestClient(gebweb.app());
let first = client.get("/secure");
let second = client.get("/secure");
string policy = first.headers["Content-Security-Policy"] as string;
string nonce = first.text().split('nonce="')[1].split('"')[0];
io.println(!nonce.isEmpty());
io.println(policy.contains("'nonce-" + nonce + "'"));
io.println(policy != second.headers["Content-Security-Policy"]);
```

```text
true
true
true
```

Keep template escaping enabled. A nonce authorizes the tagged script; it does
not sanitize data interpolated into JavaScript. Prefer external scripts and
safe data serialization. Do not mix independently cached nonce-bearing HTML
with a freshly generated CSP header: the nonce in the body and header must
travel together. A browser reusing a complete cached response reuses that
response's policy too; it does not compare the nonce with another request.

Use `"'none'"` for a directive that must deny all sources. This formatter omits
empty directive lists; they do not emit a bare directive such as `sandbox`.

### Using the nonce in templates

The `cspNonce` context value is available to templates rendered through the
application view engine. It is empty when the policy in force (the baseline or a
configured `csp`) does not request a nonce, or with `csp: false`. Put
`nonce="{{ cspNonce }}"` on inline scripts or styles authorized by the
corresponding directive.

### Report-only mode

Trial a policy before enforcing it with `cspReportOnly: true`:

<!-- doctest:file config/services.yaml -->
```yaml
security:
  csp:
    defaultSrc: ["'self'"]
    reportUri: ["/csp-report"]
  cspReportOnly: true
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let response = gebweb.TestClient(app).get("/missing");
io.println(response.headers.contains("Content-Security-Policy-Report-Only"));
io.println(response.headers.contains("Content-Security-Policy"));
```

```text
true
false
```

Report-only does not enforce the policy. `reportUri` only names a destination;
it does not install a reporting endpoint or persist browser reports. Implement
that endpoint or use a reporting service.

## HSTS

Without an `hsts` key, the baseline header described under
[Defaults](#defaults) is sent on HTTPS requests. A configured `hsts`
dictionary replaces it; Gebweb emits the configured header on every response
without checking the request scheme, so configure it only for a deployed
HTTPS host. TLS may terminate at a trusted proxy. `hsts: false` sends none.

```yaml
security:
  hsts:
    maxAge: 31536000
    includeSubdomains: true
    preload: false
```

| HSTS key | Default when `hsts` is present | Meaning |
|----------|--------------------------------|---------|
| `maxAge` | `31536000` | Browser policy lifetime in seconds. |
| `includeSubdomains` | `false` | Include `includeSubDomains`. Enable only when every subdomain supports HTTPS. |
| `preload` | `false` | Include `preload`; this does not submit the domain to a browser preload list. |

Browsers remember HSTS. Plan HTTPS coverage and recovery before enabling it,
especially for subdomains and preload deployments.

## Asset responses

Assets run application middleware by default, including security headers and
WAF checks. `middleware: false` in the `staticAssets` section bypasses those chains;
lifecycle notifications still run. Serve untrusted uploads from a separate
origin with suitable content types and disposition. CSP on an HTML page does
not make arbitrary same-origin uploaded content safe.

## Per-route policies

`routes` in the section maps path prefixes to the section's keys, and
`@Security({...})` on a controller class or a handler takes the same keys.
Each is merged over the app-wide settings: a key it sets replaces the
app-wide value, and `false` (or `null` in code) turns that header off. Every
other header keeps the app-wide value. Which entry applies:

- A handler or controller with `@Security` uses it, whatever the prefixes; a
  handler's `@Security` merges over its controller's, and a controller
  without one takes it from the nearest class it extends.
- Otherwise the longest prefix that matches whole path segments applies:
  `/admin` covers `/admin` and `/admin/users`, not `/administrators`.
- Otherwise the app-wide settings apply.

<!-- doctest:file config/services.yaml -->
```yaml
security:
  routes:
    /embed:
      frameOptions: false
      csp: false
    /admin:
      referrerPolicy: no-referrer
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/admin")
class AdminPages extends gebweb.Controller {
    @Get("/stats")
    func stats(): string {
        return "stats";
    }

    @Get("/preview")
    @Security({"frameOptions": "SAMEORIGIN"})
    func preview(): string {
        return "preview";
    }
}

let client = gebweb.TestClient(gebweb.app([AdminPages], {"docs": false}));
for (path in ["/embed/card", "/admin/stats", "/admin/preview"]) {
    let headers = client.get(path).headers;
    io.println(
        "${path} ${headers.get("X-Frame-Options")} ${headers.get("Referrer-Policy")} ${headers.contains("Content-Security-Policy")}"
    );
}
```

```text
/embed/card null strict-origin-when-cross-origin false
/admin/stats DENY no-referrer true
/admin/preview SAMEORIGIN strict-origin-when-cross-origin true
```

`/admin/preview` is decorated, so the `/admin` prefix does not apply to it.
A route entry with a nonce CSP gives that route's views their own
`cspNonce`. Requests under the `staticAssets` prefix use the prefix entries;
the 500 page `dev` returns for an unhandled exception uses the app-wide
settings. Invalid keys or values in either form fail at startup.

## Overriding the defaults

Configure security once, in the section. Set its options rather than stacking
multiple installations. The headers are added after all middleware and only
when the response does not already carry them, so a header your own
middleware sets is kept.

## Lower-level middleware factory

`gebweb.securityHeaders(opts)` is a separate lightweight middleware factory for
the basic headers. It does not mint CSP nonces or publish view context. Prefer
the `security` section when configuring CSP or HSTS.

## Configuration

The `security:` section of `config/services.yaml` sets the options of the
security headers that startup mounts (`enabled: false` mounts none), and
`maxBodyBytes:` sets the body cap with `maxBytes`:

```yaml
security:
  frameOptions: SAMEORIGIN
  hsts: { maxAge: 31536000, includeSubdomains: true }
maxBodyBytes:
  maxBytes: 1048576
```

A `useSecurity` call with options, or any `useMaxBodyBytes` call, replaces the
section, and `gebweb doctor` reports the section it overrides. See
[Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

The `security` and `maxBodyBytes` sections configure browser headers and the
app body cap; `gebweb.useSecurity(app, opts = {})` and
`gebweb.useMaxBodyBytes(app, maxBytes)` are their code forms. Use the dedicated
[WAF chapter](27a-waf.md) for payload rules and IP controls; authentication,
CSRF and cookie policies remain separate setup steps.
