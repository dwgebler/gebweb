# Security overview

<!-- doctest:strict -->

Gebweb runs on the Geblang HTTP server and standard library, so the
protections in the Geblang manual's
[Security chapter](https://geblang.com/docs/security.html) (request size and
timeout limits, parser limits, TLS, trusted proxies, outbound request rules)
apply underneath everything described here.

This chapter is a map of what the framework adds, organised by attack. Each
entry says what happens by default, which option changes it, with a link to
the chapter that documents the option, and what is left to your application.
It describes Gebweb 1.20.0.

Several defaults depend on the environment. `GEBWEB_ENV` unset, empty or
`production` means `prod`; `development` means `dev`; any other value is used
as written, lower-cased. A `.env` file cannot set `GEBWEB_ENV`. The `--dev` flag and
`gebweb dev` switch a process to `dev`, so never pass `--dev` to a production
process. Where this chapter says "outside `dev` and `test`", `staging` and
every other value count as outside. See
[Environment files](29-services-yaml.md#environment-files) and
[Development mode](37-deployment.md#development-mode).

## Cross-site request forgery

A page on another site can make a signed-in visitor's browser send a form or
request that the app accepts as the visitor's own.

**Default.** Off until enabled. With the `csrf` section or
`gebweb.useCsrf(app, opts)`, every controller route and every generated
`@ApiResource` route checks a token on every method except GET, HEAD, OPTIONS
and TRACE, and answers `403` before the handler runs when the token is
missing or wrong. The token is signed, expires after `ttlSeconds` (7200), is
bound to the session id, and is read from the `X-CSRF-Token` header or the
`_csrf` form field. Over HTTPS, and without a `Domain` cookie option, the
cookie is named `__Host-geb_csrf` and is always `Secure`. The `secret` must
have at least 32 characters with at least 8 different characters, or startup
raises `ValueError`.

**Configure.** `csrf: {secret, cookieName, cookieOptions, ttlSeconds}`;
`@CsrfExempt` on a handler, controller or resource. See
[Configuration](23-csrf.md#configuration) and
[Exempt routes](23-csrf.md#exempt-routes).

**Not covered.** An app that never enables CSRF has no CSRF protection,
including on the account-flow sign-in form. Routes registered directly on the
native router and exempt routes are not checked. A `_csrf` key in a JSON body
is not read.

## Sessions and cookies

A session id that an attacker planted before sign-in (session fixation), or a
cookie readable by script or sent over plain HTTP, can hand over a visitor's
session.

**Default.** Server-side stores issue 256-bit random ids and never adopt an
id the client chose. When a request changes the signed-in identity (the
`user`, `id`, `userId`, `user_id` or `sub` keys), Gebweb saves the session
under a new id, deletes the old record and rotates the CSRF nonce. Session
cookies the framework writes are `HttpOnly` and `SameSite=Lax`, and `Secure`
when the request is HTTPS. The encrypted cookie store uses AES-256-GCM with
rotating keys.

**Configure.** `session.identityKeys` chooses the identity keys (`[]` turns
rotation off); `session.cookie` overrides cookie attributes. When your own
code calls a store's `save`, pass `gebweb.sessionCookieOptions(app, request)`
so the cookie gets the same flags. See
[Rotation when the signed-in user changes](24a-session-stores.md#rotation-when-the-signed-in-user-changes),
[The facade API and cookie options](24-flash.md#the-facade-api-and-cookie-options)
and [Encrypted cookie store](24a-session-stores.md#encrypted-cookie-store).

**Not covered.** A store `save` called with your own options gets no
automatic `Secure`. Expiry is sliding: each save extends the session by
`ttl`, and there is no absolute lifetime. An encrypted cookie session cannot
be revoked before it expires; clearing it only expires the visitor's copy.
Session cookies have no `__Host-` prefix.

## Authentication and account flows

### Password guessing and lockout

**Default.** With account flows (`auth_flows` section or `gebweb.authFlows`),
sign-in failures count under two durable keys: the email address (5 failures
within 900 seconds lock it for 900 seconds), whether or not an account uses
it, and the client address (20 failures in the same window). An IPv6 client
address counts with every address in its /64 network. Wrong current
passwords on a password change, and wrong codes on every two-factor route,
count too. While a key is locked even the right password is refused with
`429` and `Retry-After`. An unknown address costs the same password-hash
check as a wrong password, so neither the response nor its timing reveals
which addresses have accounts.

**Configure.** `lockoutMaxFailures`, `lockoutWindow`, `lockoutSeconds` and
`ipMaxFailures`; see [Lockout](40a-account-flows.md#lockout) and
[Configuration](40a-account-flows.md#configuration).

**Not covered.** Anyone who knows an address can lock its account for the
lock period by failing on purpose. The client address is only as reliable as
your `server.trustedProxies` setting (see
[Deployment](37-deployment.md#options-and-precedence)).

### Request rate on sign-in routes

**Default.** The account-flow POST routes (sign-in, two-factor, reset request
and reset, resend, change, TOTP confirm, recovery codes and disable) carry
`@AuthRateLimit`: outside `dev` and `test` each client address may make 10
requests a minute to each route, and the next gets `429` with `Retry-After`.
In `dev` and `test` there is no limit. `gebweb new` puts `@AuthRateLimit` on
its `/auth/register` and `/auth/token` routes.

**Configure.** Put `@AuthRateLimit` on your own sign-in, token and
registration routes. `rateLimit: {limit, window}`, `true` (also on in `dev`
and `test`) or `false` (off) in `auth_flows`, `gebweb.authFlows` or the `auth`
section. See [Configuration](40-authentication.md#configuration).

**Not covered.** The limit is kept in each process, so several instances each
allow the full rate; the database lockout is the durable limit.

### Password reset

**Default.** `POST /auth/password/forgot` answers at once with the same
response for every address; the token and email work runs in the
background. At most `maxPendingResets` (8) resets run at once; beyond that the
request gets the same answer, no email is sent and a warning
`password reset dropped: too many pending` is logged. Reset tokens are random,
stored only as a hash, expire after `resetTtl` (3600 seconds) and work once.
A reset ends every session and remember-me token of the account.

**Configure.** `resetTtl`, `maxPendingResets` and `passwordMinLength` (8); see
[Password reset](40a-account-flows.md#password-reset).

**Not covered.** The pending-reset limit is per process and shared by every
requester, so a flood of reset requests can cause genuine ones to be dropped.
Password strength beyond the minimum length is your application's job.

### Two-factor sign-in, remember-me and verification

**Default.** TOTP codes (6 digits, 30-second steps, one step of clock skew)
work once each; recovery codes are stored hashed and work once.
Remember-me tokens rotate on every use, and reusing an old one revokes every
token of that user and ends their sessions. Verification links are signed,
expire after `verifyTtl` (86400 seconds) and stop working when the address
changes. `@RequiresVerified` answers `403` to a signed-in user whose address
is not verified.

**Configure.** See [Two-factor authentication](40a-account-flows.md#two-factor-authentication),
[Sessions and remember-me](40a-account-flows.md#sessions-and-remember-me)
and [Email verification](40a-account-flows.md#email-verification).

### OpenID Connect sign-in

**Default.** The flow uses PKCE and a random `state` signed into a cookie
bound to the provider. ID tokens are verified against the provider's keys
(`jwksUri`) and checked for issuer, audience, `azp` and expiry. Outside `dev`
and `test`, `publicBaseUrl` is required, so the callback URL is never built
from the request's `Host` header. Success and failure redirects come from
configuration only. The `stateSecret` follows the CSRF secret rule.

**Configure.** See [Options](33-oidc.md#options),
[ID token validation](33-oidc.md#id-token-validation) and
[Configuration](33-oidc.md#configuration).

**Not covered.** No `nonce` is sent or checked, and the state cookie has no
age limit or one-use record; see [Limitations](33-oidc.md#limitations).

### Signed tokens and API keys

**Default.** `jwtAuthenticator` and the `auth.jwt` section require an
explicit list of algorithms; the `none` algorithm is never accepted; `exp` is
required by default and checked with no leeway. A string key that is not in
PEM form, used with an HS algorithm or with `jwtVerify` without
`allowedAlgs`, follows the CSRF secret rule: `jwtIssue`, `jwtVerify`,
`jwtAuthenticator` and the `auth.jwt` section raise `ValueError` for a
shorter or repetitive one, and for a `bytes` HS key under 32 bytes or with
fewer than 8 different byte values. An unknown verification option, such as a
misspelt `audience`, raises `ValueError` too. The engine pins accepted algorithms to the key
type, so a public key can never verify an HMAC-signed token. API keys are
read from `X-API-Key` (or a Bearer header) and passed to your
`ApiKeyResolver`.

**Configure.** See [Verifying tokens](08-auth.md#verifying-tokens) and
[Authenticators](08-auth.md#authenticators).

**Not covered.** Tokens stay valid until they expire. Storing API keys
hashed, comparing them in constant time and throttling failed keys are the
resolver's job.

### Signed URLs

**Default.** A signed link carries an HMAC over its path, query and expiry;
any change to a parameter, an expired link or a method other than GET and HEAD
(unless the link lists it) is refused with `403` before the handler runs.
Every key follows the CSRF secret rule; with no keys, a key derived from the
CSRF secret is used.

**Configure.** `signedUrls: {keys, publicBaseUrl}` and `@ValidSignature`, on a
route or a controller, whose subclasses inherit it; see
[Configuration](27b-signed-urls.md#configuration) and
[What is signed](27b-signed-urls.md#what-is-signed).

**Not covered.** A signed link works any number of times until it expires,
for anyone who has it.

### Secret strength

**Default.** The CSRF `secret`, the OIDC `stateSecret`, the account-flows
`secret`, every signed-URL key, a JWT HMAC key and a nonempty webhook
secret (given to `subscribeWebhook`, `WebhookSubscription`,
`webhooks.defaultSign` or `verifyWebhookSignature`) must each have at least
32 characters with at least 8 different characters (a `bytes` JWT HMAC key, at
least 32 bytes with at least 8 different byte values); otherwise startup, or the call that receives it, raises
`ValueError`. An empty webhook secret means
unsigned delivery.

**Not covered.** The rule rejects short and repetitive values, not guessable
ones. Generate secrets randomly and load them with `%env()%` or `%secret()%`.

## Authorization and generated resources

### Route gates

**Default.** A controller route without a gate decorator is public.
`@Auth`, `@RequiresRole`, `@RequiresPermission`, `@Can` and
`@RequiresVerified` on a handler or controller class gate its routes, and a
controller class's gates also gate every subclass, for its own and its
inherited routes. A gated route with no authenticator configured fails closed
with `500`.
`gebweb.authorize` denies an action no policy covers.

**Configure.** See [Gating routes](08-auth.md#gating-routes),
[Public routes](08-auth.md#public-routes) and
[Authorization policies](08a-authorization-policies.md#authorization-policies).

**Not covered.** There is no app-wide default-deny switch for controller
routes. Checking that a user owns the object they ask for is your policy's
job.

### `@ApiResource`

A generated CRUD resource can expose create, update and delete routes, or
sensitive fields, that nobody meant to publish.

**Default.** Every `@ApiResource` must carry a gate or `@Public`, its own or
one from a class it extends (the nearest class with either decides); outside
`dev` and `test`, a resource with neither stops `gebweb.app` with an error
naming the class, and `dev` and `test` log a warning. Every class decorator
that works on a controller (`@RateLimit`, `@MaxBody`, `@Cors`, `@Waf`,
`@Middleware`, `@RequiresVerified` and the others) applies to every generated
route. A request body may set only fields tagged with a write group
(`writeGroups` defaults to `["write"]`). In a class that tags any field with
`@Groups`, an untagged field is in no view, so it is neither returned,
filtered or sorted on, nor shown in the OpenAPI schemas, including the
class's own component schema. Instance policies (`view`, `create`, `update`,
`delete`) apply when you define them.

**Configure.** `operations` limits the generated routes; see
[Who may call the routes](06-repositories.md#who-may-call-the-routes),
[Decorators on the resource class](06-repositories.md#decorators-on-the-resource-class),
[Write groups and resources](07-serialization-groups.md#write-groups-and-resources)
and [Policies on `@ApiResource` routes](08a-authorization-policies.md#policies-on-apiresource-routes).

**Not covered.** A generated action with no instance policy is allowed for
every caller the gate admits. In a class with no `@Groups` at all, every
field is returned. A controller handler without `@Groups` returns untagged
fields too. `writeGroups: "all"` makes every field writable.

## Abuse, scanning and floods

### Request guards

**Default.** Only the `@AuthRateLimit` routes above are limited by default.
The app-wide rate limit, the web application firewall (WAF) and the abuse
guard are off until configured. `gebweb new` with the `standard` (default) or
`strict` profile writes the WAF in `block` mode, with `config/services_dev.yaml`
and `config/services_test.yaml` overlays that switch it to `log`, together
with an abuse guard and a rate limit; the `minimal` profile writes none of
them.

**Configure.** The `rateLimit`, `waf`, `abuseGuard`, `bans` and
`admissionControl` sections, and per-route `@RateLimit`, `@Waf` and
`@MaxBody`. See [Rate limiting](09a-built-in-middleware.md#rate-limiting),
[Admission control](09a-built-in-middleware.md#admission-control) and
[Web application firewall and abuse guard](27a-waf.md).

**Not covered.** Rate limits kept in memory are per process. A Redis-backed
limiter lets requests through when Redis fails unless `failOpen` is `false`.
The WAF matches known attack patterns; it does not sanitize HTML or parse
SQL. It parses multipart fields only for `body:NAME` targets, field exclusions and
`quoted-printable` parts. A body over `maxScanBytes` (256 KiB) is not
scanned, apart from the form fields and file names of an upload; a JSON or urlencoded one, or one an `@Body` or `@ApiResource` route
binds, gets 403 in every `mode` (see [Large bodies](27e-waf-tuning.md#large-bodies) and
[What the guards do and do not do](27a-waf.md#what-the-guards-do-and-do-not-do)).

### Vulnerability scanners

**Default.** With the abuse guard on, a client that requests 3 known probe
paths (such as `/.env`, `/.git/` or `/wp-admin`) within 600 seconds is banned
for 3600 seconds; an IPv6 client is banned with its /64 network. A request
marked `Sec-Fetch-Site: cross-site` counts like any other. Only a subresource
load (`Sec-Fetch-Dest` of `image`, `script`, `style`, `font`, `audio`,
`video`, `track` or `embed`, sent with `Sec-Fetch-Mode: no-cors`) never
counts, so a page on another site that embeds a probe URL cannot get its
visitors banned. One of those destinations with another mode, or with no
`Sec-Fetch-Mode`, counts.

**Configure.** `threshold`, `windowSeconds`, `banSeconds`, `badPaths` and
`allowIps`; see [The abuse guard](27d-bans-abuse-guard.md#the-abuse-guard) and
[Abuse guard options](27d-bans-abuse-guard.md#abuse-guard-options).

**Not covered.** Probes below the threshold reach routing; the guard bans
repeat offenders, it does not hide a file you serve. The client sets the
`Sec-Fetch-*` headers, so a scanner that sends a subresource pair is not
counted. Without a Redis `bans` driver, bans are kept in each process.

### Large and numerous bodies

**Default.** A body over 10 MiB (`maxBodyBytes`) is answered `413`; a JSON or
URL-encoded body over 1 MiB (`maxJsonBytes`) is answered `413`; a URL-encoded
form with more than 10000 fields is answered `400`. A JSON body holding more
than 1000000 values (`maxBodyValues`) is answered `400` when it is parsed, by
`@Body`, `Request.json()`, `@ApiResource` and the form helpers alike, as is
malformed JSON.

**Configure.** The `maxBodyBytes` section (`maxBytes`, `maxJsonBytes`) or
`gebweb.useMaxBodyBytes`, and `@MaxBody(bytes)` per route; see
[Request body limits](27-security.md#request-body-limits). `maxBodyValues` in
the `server` section or the listener options; see
[Deployment](37-deployment.md#options-and-precedence).

**Not covered.** A multipart upload may hold any number of files within the
body limit, and there is no per-file size limit.

## Security headers

Without browser security headers, a page can be framed for clickjacking,
sniffed as another type, or leak its URL to other sites.

**Default.** Every app sends `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY` and `Referrer-Policy:
strict-origin-when-cross-origin`, with or without a `security` section, on
every response the framework builds, including guard refusals and the
development error page. Some answers come from the server before the app
sees the request, and carry only `Content-Type` and
`X-Content-Type-Options: nosniff`: the `413` for a body over `maxBodyBytes`,
the `500` for an uncaught handler error outside `dev`, and the
`400 invalid request path` for a path holding an encoded `/` or `\`, a
segment that decodes to `.` or `..`, or a `\`.
A request the server cannot read at all, such as one whose path holds a
malformed escape like `%u002e` or whose headers are too large (`431`), gets a
plain-text answer with only `Content-Type` and `Connection: close`, and no
`nosniff`. Every app
also sends a baseline `Content-Security-Policy`: `default-src 'self'`,
scripts only from `'self'` or with the request's nonce (plus the pinned
Swagger UI script), styles from `'self'` and inline, images and fonts from
`'self'` and `data:`, `object-src 'none'`, `base-uri 'self'`, and
`frame-ancestors` following `frameOptions` (`'none'` by default). An inline
script runs only with `nonce="{{ cspNonce }}"`. On HTTPS requests outside `dev` it sends
`Strict-Transport-Security: max-age=31536000`; a request counts as HTTPS when
it arrived over TLS or, from a trusted proxy, with
`X-Forwarded-Proto: https`. A header the response already carries is kept,
except that the nosniff, framing, HSTS, referrer and CSP headers in a returned plain
response dict, which may hold client data, are replaced by the configured
values; a `Response` or the app's own middleware sets a per-route value.

**Configure.** The `security` section or `gebweb.useSecurity(app, opts)`:
`contentTypeOptions`, `frameOptions`, `referrerPolicy`, `csp` (a policy
dictionary that replaces the baseline, or `false`), `cspReportOnly`, `hsts`
(a dictionary, or `false`), and `enabled: false` to send none. See
[Defaults](27-security.md#defaults),
[Content Security Policy](27-security.md#content-security-policy) and
[HSTS](27-security.md#hsts).

**Not covered.** The baseline policy allows inline styles and every script
and style served from your own origin, so it does not make uploaded or other
user-controlled files on that origin safe. A configured `hsts` dictionary is
sent on every response without checking the scheme. `Permissions-Policy` and
the cross-origin isolation headers are not sent; add them with the
`securityHeaders` middleware's extra headers (see
[Security headers](09a-built-in-middleware.md#security-headers)).

## Cross-origin requests (CORS)

**Default.** No CORS headers are sent. `gebweb.cors`, the `cors` section,
`useCors` and `@Cors` require `origin`; without one they raise `ValueError`
(a `@Cors` without one stops `gebweb.app`). `credentials: true` with origin
`*` is refused, and so is an origin that is not `scheme://host[:port]`, such
as `"null"` or `https://*.example.com`. A list of origins echoes only a
matching `Origin` and adds `Vary: Origin`. Only an `OPTIONS` request carrying both `Origin` and
`Access-Control-Request-Method` gets the preflight `204`; any other `OPTIONS`
request is routed as it would be without CORS.

**Configure.** See [CORS](09a-built-in-middleware.md#cors) and
[Per-route overrides](09-middleware.md#per-route-overrides).

**Not covered.** CORS limits which sites may read responses in a browser; it
does not stop requests from being sent. Use CSRF protection for that.
`gebweb new` for `api` and `agent` projects writes a `cors` section (with the
`standard` or `strict` profile) that is off until `CORS_ENABLED=true`, with `origin: "%env(CORS_ORIGIN)%"`, so a new
project sends no CORS headers until you set both
([Project types](15a-new-projects.md#project-types)).

## Open redirects

A redirect whose target comes from the request can send visitors from your
domain to a phishing site.

**Default.** Framework redirects go to configured paths: account flows to
fixed routes, failed sign-in to `loginPath`, OIDC to `successRedirect` and
`failureRedirect`. Signing in, with a password or through OIDC, goes to the
request's `return_to` instead when that is a URL-encoded path on the same site
of at most 2000 characters
([Returning to the page that was wanted](40a-account-flows.md#returning-to-the-page-that-was-wanted)).
`this.back` follows only a same-origin `Referer`. The
plain-HTTP redirect next to a TLS listener uses `--domain` when given;
otherwise it answers `400` to a `Host` that is not a host name or address with
an optional port, and sends `Cache-Control: no-store`.

**Configure.** See [Building a response](04-responses.md#building-a-response)
and [HTTPS modes](37-deployment.md#https-modes).

For a `next` or `returnTo` value from the request, use
`this.redirectLocal(target, fallback)`. It goes to `fallback` when `target` is
missing or is not a path on this site.

**Not covered.** `this.redirect`, `redirectWithFlash` and `htmxRedirect` send
the location you give them unchanged. Check a value from the request with
`gebweb.isLocalPath(target)` before you give it to them.

## Responses built from client data

A handler that returns a dict it received can let the client choose the
status, headers and body, for example a `302` to another site or a
`Set-Cookie`.

**Default.** A dict that the handler received as a parameter, or that is
reachable from one (nested in a `@Body` dict or list, or held in a field of a
typed `@Body` object), is returned as JSON data even when it looks like a
response dict. A plain returned string is sent as a JSON string, never as
HTML.

**Configure.** Nothing to configure. See
[Dicts shaped like a response](04-responses.md#dicts-shaped-like-a-response)
and [Hand-built response dicts](04-responses.md#hand-built-response-dicts).

**Not covered.** The check is by identity: a copy, a dict from
`request.json()` or a dict you build from client values can still act as a
response. Build responses with the response helpers.

## Cross-site scripting in templates

**Default.** Every `{{ }}` value is HTML-escaped (`<`, `>`, `&`, `'` and `"`).
The `json` filter writes script-safe JSON. Template names cannot leave the
views directory. The baseline Content-Security-Policy (see
[Security headers](#security-headers)) stops inline scripts that do not
carry the request's nonce.

**Configure.** See [Escaping](04a-views.md#escaping).

**Not covered.** Escaping is for HTML text and quoted attributes only. A
`javascript:` URL in `href` or `src` is printed as given, and unquoted
attributes, inline event handlers and `<style>` contents are not made safe:
check URL schemes yourself and keep values in quoted attributes. In an
attribute, write `json` output as `{{ value | json | e }}`. `raw` and `safe`
print a value unescaped.

## Response caching

A shared response cache can hand one visitor's page, token or messages to
another, or skip a write.

**Default.** `@Cache` stores only GET and HEAD responses with a 2xx status,
never a Server-Sent Events, streamed or WebSocket response, never a response
that sets a cookie, renders flash messages or form state, or contains the
request's CSRF token or CSP nonce. The key includes the host. On a gated
route the key includes the user's scope, and a user without one is not
cached.

**Configure.** `@Cache(ttl:, vary:, tags:)` and the `userScope` section; see
[What is cached](10-caching.md#what-is-cached) and
[Authenticated routes](10-caching.md#authenticated-routes).

**Not covered.** On a route without a gate, a response that depends on
`Authorization`, a cookie or the session is shared between visitors unless
`vary` lists the header; see
[Cache a response only within its actual scope](39-best-practices.md#cache-a-response-only-within-its-actual-scope).

## Uploads, storage and static files

**Default.** An upload's `filename` is the client's name reduced to its base
name, with RFC 2047 encoded names decoded first. Storage names may not be
empty, start with `/`, contain a backslash or have a `.` or `..` segment.
Local storage `put` also refuses, on every OS, control characters, `:`,
`< > | ? * "`, a segment ending in `.` or a space, and Windows device names
such as `CON` or `con.txt`; it resolves real paths so a link cannot lead
outside the root. Every backend, memory storage included, applies the basic
name rules on `put`, `get`, `exists` and `delete_`. Static assets refuse any
path segment starting with `.` and any file whose real path is outside the
asset directory, and answer only GET and HEAD.

**Configure.** See [Handling files safely](12-file-uploads.md#handling-files-safely),
[Names and path safety](21-storage.md#names-and-path-safety) and
[File delivery and containment](26-assets.md#file-delivery-and-containment).

**Not covered.** `contentType` is whatever the client sent; check the bytes.
`UploadedFile.saveTo(path)` writes wherever you tell it. A multipart body
may carry any number of files within the body limit. Assets with the
`.html` or `.svg` extension are served as active content from your origin.
Anyone who can write inside a local storage root is trusted.

## Server-side request forgery

A URL supplied by a user, such as a webhook subscription, can point the app at
loopback services, cloud metadata or the internal network.

**Default.** Webhook deliveries refuse loopback, private, link-local and other
non-public receivers unless `GEBWEB_ENV` is `dev` or `test`, checked after
name resolution, on every redirect and through a proxy. Named HTTP clients
connect to any address.

**Configure.** `allowPrivateNetworks` in the `webhooks` section; see
[Configuration](34-webhooks.md#configuration). Set
`blockPrivateNetworks: true` on a named client that fetches user-supplied URLs;
see [Client options](34a-http-client.md#client-options).

**Not covered.** A webhook signature covers the body only; the timestamp is
not signed, so replay protection is the receiver's job (see
[Signatures](34-webhooks.md#signatures)). Through a proxy, the private-network
check uses the app's own resolution of the receiver name; the proxy resolves
the name again and connects to what it finds, so a name that resolves to a
public address for the app and a private one for the proxy is delivered.
Restrict the proxy's own egress to public addresses.

## Generated API clients

**Default.** `gebweb generate client` writes spec text as escaped string
literals and comments, so a hostile spec cannot inject code; it percent-encodes
path and query values, keeps `.` and `..` values inside their segment, and
refuses a spec path that does not start with `/`.

**Configure.** See [`gebweb generate client`](15b-generators.md#gebweb-generate-client-spec-name).

**Not covered.** Header parameter values are passed as given, and responses
are decoded as data; validate them like any other input.

## Secrets and configuration

### Secrets in built binaries

**Default.** `gebweb build` never embeds a secrets key or the legacy vault
(`config/secrets/*.key`, `config/secrets.key`, `config/secrets.enc`, or the
`secrets` section's `file` and `keyFile`). When a `resources:` entry in
`geblang.yaml` would include one (such as `.`, `config`, `config/secrets` or
`config/*.key`), the build refuses before compiling, naming each entry and
file. Entries are compared by real path, so a symbolic link or a `../`
spelling of a secrets file counts, and an entry outside the project is
refused. Per-environment `.enc` files are embedded; they are encrypted and the
binary still needs the key at run time. The build warns, without printing values, about literal
values under secret-like keys and about key, PEM or `.env` files it embeds.

**Configure.** Supply keys with `GEBWEB_SECRETS_KEY` or a key file on the
host; see [`gebweb build`](15-cli.md#gebweb-build) and
[Embedded configuration in a built binary](29-services-yaml.md#embedded-configuration-in-a-built-binary).

**Not covered.** Anything else in `config/` can be read from the binary. Keep
credentials in the environment or the secrets store, not as literals.

### The secrets store

**Default.** `gebweb secrets init` writes a random 32-byte key with mode 0600,
refuses to replace an existing key without `--force`, and adds the key path
to `.gitignore`, creating one when the project has none. Each secret is
encrypted with AES-256-GCM and bound to its name, so a renamed or swapped
file fails to decrypt. `gebweb secrets edit` writes the decrypted vault with
mode 0600 into a new private directory and removes both when it ends,
including on `SIGINT` or `SIGTERM`.

**Configure.** `GEBWEB_SECRETS_KEY` supplies the key at run time; see
[`gebweb secrets`](15-cli.md#gebweb-secrets-initsetgetlistrmedit).

**Not covered.** `secrets get` prints plaintext, and a value given on the
command line can stay in shell history; use `--stdin`. The editor's own swap
and backup files are not removed.

### Printing configuration

**Default.** `gebweb config` prints `xxxxx` for URL passwords, every
`%secret()%` value and every value under a key whose name contains `key`,
`secret`, `token`, `password`, `passwd`, `passcode`, `passphrase`,
`credential` or `authorization` (ignoring case, `_` and `-`), or has `pass` or
`pwd` as a whole word, at any depth, and every PEM private key under any
name. A connection string without `://` loses its `user:password@` part, and
one containing `password=` or `pwd=` is masked whole. A webhook URL (under a key whose name contains
`webhook`, on a `hooks.` host, or with `webhook` in its path) prints as its
scheme and host followed by `/xxxxx`. Database, Redis and broker errors mask
the URL password.

**Configure.** See [`gebweb config`](15-cli.md#gebweb-config) and
[Rules for secrets](29a-secrets.md#rules-for-secrets).

**Not covered.** Values under other key names print in clear. The 5xx detail
that is hidden from clients is logged in full, and the logging layer does not
redact.

## Error pages and developer surfaces

**Default.** Outside `dev`, an uncaught handler error gets the server's
generic `500`, and a 5xx Problem Details `detail` is replaced with `The server
could not complete the request.` while the original is logged. In `dev`, a
500 response carries the exception class, message and stack frames: an HTML
page with no inline code for a request that prefers HTML, Problem Details
otherwise. The
OpenAPI spec and SwaggerUI (`/openapi.json`, `/docs`) are mounted only in
`dev` and `test` unless enabled. The profiler runs only in `dev` unless
`enabled: true` is set, and the app refuses to start with it enabled when
`GEBWEB_ENV` is unset or prod. Its `/_profiler` pages answer loopback clients
only, unless `allowIps` or `token` is set. In development mode, a server
started with `gebweb.cli` or
`gebweb dev` listens on `127.0.0.1` unless a host is given; `gebweb.serve`
and `gebweb.listen` use the address they are given.

**Configure.** `docs`, `openapi`, `swaggerUi` or `GEBWEB_DOCS`, and
`docsAuth` to guard them; `--host`, `GEBWEB_HOST` or `host`. See
[Server error details](04-responses.md#server-error-details),
[Hiding the docs in production](13-openapi.md#hiding-the-docs-in-production),
[When it runs](36-profiler-bar.md#when-it-runs) and
[Development mode](37-deployment.md#development-mode).

**Not covered.** A 5xx response that is not Problem Details is sent as
written. A profiler enabled outside `dev`, such as on a staging server, adds
its bar with request details and process figures to every visitor's HTML
pages, and its `/_profiler` pages show masked request data to every allowed
address or token holder. Docs enabled without `docsAuth` are
public.

## Health checks and metrics

**Default.** `/healthz` and `/readyz` answer every client with each check's
name, status and duration; outside `dev` and `test` they leave out probe
messages, exception text and details, which are logged at `warn` instead.
Outside `dev` and `test`, the metrics endpoint is mounted only when `token`
or `allowIps` is set; otherwise startup logs a warning. A request is admitted
when its client address is listed or it carries the Bearer token, and gets
`401` or `403` otherwise. `gebweb new --with metrics`, and a worker project
without `--auth token`, write `allowIps: ["127.0.0.1"]`; a worker project with
`--auth token` sets the metrics `token`.

**Configure.** `metrics: {token, allowIps}` (also in the `ops` section); see
[Response shape](32-health-checks.md#response-shape) and
[Who may read metrics](32-health-checks.md#who-may-read-metrics).

**Not covered.** Health endpoints have no access control; they reveal which
checks exist and whether they pass. Behind a reverse proxy on the same host, every forwarded
client arrives from 127.0.0.1, so `allowIps: ["127.0.0.1"]` admits them all
unless the proxy is listed in `server.trustedProxies`; the scaffolded comment
says so.

## Database queries

**Default.** The query builder sends every value as a bound parameter and
quotes table and column names. Entity repositories accept only known fields
for sorting and answer `400` to others. Full-text search in plain mode reduces
user text to words before it reaches the search syntax.

**Configure.** See [Query builder](06-repositories.md#query-builder) and
[Full-text search](06f-full-text-search.md).

**Not covered.** SQL you write yourself, including `raw(sql, params)` and the
search `raw` mode, is your responsibility: pass values as parameters and take
column names only from your code or an allow-list.

## Mail, messages and WebSockets

**Default.** The SMTP mailer refuses addresses containing line breaks and
replaces line breaks in the subject. A WebSocket upgrade from another site's
page is refused unless its origin is listed in
`server.webSocketAllowedOrigins`, and route gates run before the upgrade.
Jobs run only through a registered `@Job` name.

**Configure.** See [Allowed origins](11-websockets-and-sse.md#allowed-origins)
and [Authentication](11-websockets-and-sse.md#authentication).

**Not covered.** The SES and log mailers do not check headers. Job payloads,
broker messages and broadcast backplane messages are trusted as received;
validate them in the handler.

## Production checklist

Before exposing an app:

- Set `GEBWEB_ENV=prod` (or leave it unset) and never pass `--dev`.
- List your reverse proxies in `server.trustedProxies` (or
  `GEBWEB_TRUSTED_PROXIES`), so rate limits, bans and lockout see real
  client addresses.
- Turn on CSRF (`csrf.secret`) for any app with browser sessions or forms.
- Give every `@ApiResource` a gate or `@Public`, tag fields with `@Groups`,
  and put `@Groups` on every handler that returns a class with sensitive
  fields: untagged fields are left out of `@ApiResource` responses and
  group-filtered output, but a handler without `@Groups` returns them.
- Put `@AuthRateLimit` on your own sign-in, token and registration routes.
- Configure the `rateLimit`, `waf` (in `block` mode once tuned) and
  `abuseGuard` sections, and a Redis `bans` driver when you run several
  instances.
- Keep the default security headers. Add `nonce="{{ cspNonce }}"` to inline
  scripts, and narrow the `csp` policy to what your pages load. Make sure
  HTTPS requests reach the app as HTTPS (TLS, or a trusted proxy sending
  `X-Forwarded-Proto`) so the default HSTS header is sent.
- Set `metrics.token` or `metrics.allowIps`; keep `docs` off or behind
  `docsAuth`; leave the profiler off.
- Set `server.maxConcurrent` and `server.queueSize`, set
  `server.maxConnections` below the process file-descriptor limit, and keep
  `maxBodyBytes` and `server.maxBodyValues` as small as your requests allow.
- If browsers on other origins call the API, turn on the `cors` section and
  set its `origin` to those sites (`CORS_ENABLED=true` and `CORS_ORIGIN` in a
  `gebweb new` project).
- Check every redirect target that comes from a request.
- Keep secrets out of `config/` literals; use `%env()%` or `%secret()%` and
  run `gebweb doctor --strict`.
- Set `blockPrivateNetworks: true` on clients that fetch user-supplied URLs.
- Serve over HTTPS, and set `publicBaseUrl` for OIDC and signed URLs.
