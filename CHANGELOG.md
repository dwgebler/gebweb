# Gebweb changelog

## 1.19.0

Requires Geblang 1.54.0 or later. Upgrade both together: on Geblang 1.54.0,
earlier Gebweb versions run `@Policy` methods on a copy of the policy object.

### Added

- The WAF can ban a client that sends a burst of near-certain attacks, in
  `log` mode too: `"ban": {"burst": {}}` bans after 20 traversal, null byte or
  control character matches in a minute, for 15 minutes, then an hour, then a
  day. It is off by default
  ([Burst bans](docs/27a-waf.md#burst-bans)).
- Per-route security policies: `routes` in the `security` section maps path
  prefixes, and `@Security({...})` on a controller or handler takes the
  section's keys. Each merges over the app-wide settings, `false` (`null` in
  code) turns a header off, a decorated route wins over every prefix, a
  handler over its controller, and the longest prefix wins
  ([Per-route policies](docs/27-security.md#per-route-policies)).
- In the dev environment an unhandled error answers a request that prefers
  HTML with an HTML page showing the exception class, message, request and
  stack trace, with no inline script or style; other requests keep the
  Problem Details body
  ([Unexpected errors](docs/04-responses.md#unexpected-errors)).

- A request profiler replaces the profiler bar. Each request's profile
  records the request, response, route, session, timeline, exceptions,
  performance figures, database statements (with repeated and identical
  query groups), outgoing HTTP calls, rendered templates, log entries,
  events, jobs and messages, `@Cache` lookups, mail, security decisions and
  the configuration, with secrets masked and every list capped. Static
  asset and public file responses are not profiled
  ([Profiler](docs/36-profiler-bar.md), [Panels](docs/36-profiler-bar.md#panels)).
- The last `keep` profiles (default 50) are kept in memory and served at
  `/_profiler` (history with filters), `/_profiler/TOKEN` (one profile) and
  `/_profiler/TOKEN.json`, to loopback clients by default and to `allowIps`
  addresses or `token` holders. In development a profile's own link opens
  that profile from any address, so the bar works from a browser outside
  WSL, a Docker container or another device; outside development the bar
  is shown only to clients that can open the pages
  ([Who can open the pages](docs/36-profiler-bar.md#who-can-open-the-pages)).
- Every profiled response carries `X-Debug-Token`, and `X-Debug-Token-Link`
  wherever the bar is shown; the bar's AJAX segment lists the profiles of the page's later
  `fetch`, `XMLHttpRequest` and HTMX requests
  ([Debug headers](docs/36-profiler-bar.md#debug-headers)).
- The bar's DB, HTTP, Views, Logs, Cache, Mail and Events popups list their
  first 10 entries and link to the full panel
  ([The bar](docs/36-profiler-bar.md#the-bar)).
- `gebweb.useLogger` also takes an object implementing `log.LogInterface`. Its
  `flush()`, if it has one, runs after the last shutdown message and from
  `gebweb.flushLogger`, so a logger that queues entries loses none at exit
  ([Logging](docs/37-deployment.md#logging)).
- `request.rejection()` says why a request was refused: a `gebweb.Rejection`
  with a stable `source` and `code`, recorded by CSRF protection, the WAF,
  the abuse guard, rate limits, body limits, authentication gates, signed
  URLs, admission control and thrown 401 and 403 errors.
  `gebweb.reject(request, source, code, status, detail)` records one for an
  app's own guard. Responses are unchanged. Refusals are counted in the
  `gebweb_rejections_total` metric and shown in the profiler
  ([Finding out why a request was refused](docs/09-middleware.md#finding-out-why-a-request-was-refused)).
- `TestResponse.profile()` returns a test response's stored profile
  ([Using it in tests](docs/36-profiler-bar.md#using-it-in-tests)).

### Fixed

- The abuse guard counts every `..` path segment the WAF reports. A path that
  ended in `/..`, or was encoded more than once, was missed, and so was any
  traversal sent with the `Sec-Fetch-*` headers of an embedded image
  ([The abuse guard](docs/27a-waf.md#the-abuse-guard)).
- `@Transactional` requests that arrive together on a small connection pool wait
  for each other. Some failed with `would wait forever` and a 500.
- An `async` function works wherever Gebweb calls application code: controller
  actions, middleware, guards and authenticators, `@OnMessage`, `@Job`,
  `@Scheduled` and `@On` methods, policies, role, permission and scope
  extractors, seeders, retry delays, `cacheControl`, service factories, lock
  bodies and view helpers. Gebweb waits for it and uses its result. An `async` action used to
  answer with an error, and a message or job was marked done before its handler
  finished. An `async` action uses the request's transaction, per-request
  services and profile like a plain one
  ([Async actions](docs/02-routing.md#async-actions)).
- The objects an app gives Gebweb may have `async` methods: user providers,
  authenticators, resolvers, secrets providers, plugins, mailers and
  mailables, repositories, broker handles, and the session, cache,
  idempotency, ban, lock, flag, storage and broadcast stores. Gebweb used to
  take the unfinished result as the answer: an async ban store refused every
  client, and an async `UserProvider.findById` kept a deleted account signed
  in. An `AuthResult` whose user is a task, and a secret that is not a string,
  are now errors. Such a method runs in the request's own task, so what it
  writes through `gebweb.Database` joins the request's transaction.
- Shutting down on SIGTERM or Ctrl-C uses the objects the app registered. A
  logger that queues entries used to lose all of them, because shutdown
  flushed a copy of it.
- `gebweb.shutdown`, also on SIGTERM, waits within its budget for the job a
  `runWorker` or `workerCli` worker is running, and for message handlers. The
  database connection and the logger used to close while the job was still
  using them ([Graceful shutdown](docs/18-background-jobs.md#graceful-shutdown-and-crash-recovery)).
- A job, scheduled task or message handler that calls `gebweb.shutdown` itself
  is recorded as finished, or its message acknowledged, before connections and
  the logger close. The job used to stay `running` and run again after its
  lease, shutting the app down again. Make the call on the handler's own task:
  `async.call(helper, app)` rather than `await helper(app)`.
- `runWorker` returns once a shutdown is over, even if a job never returns. The
  process used to stay alive for as long as that job ran.
- `gebweb openapi` works on an app whose sign-in uses the `auth_flows` or
  `session` section, as in a new project with `--auth accounts` or
  `--auth session`; it stopped with an error about the `auth` section. It no
  longer opens the database for an API key or JWT resolver.
- `gebweb routes` keeps two spaces between a long path or method and the next
  column.
- The `hello_ctrl.gb` and `chat` examples start again; their actions declared
  the wrong return type.
- Concurrent offences start one ban with the in-memory store. Two could each
  start it, which logged it twice and used the next length of a burst ban.
- Several job workers can start at the same time in one process. The second
  used to fail with "register job handlers before starting workers".
- `@Body` on a `gebweb.Request`, `gebweb.Locale`, `gebweb.Translator`,
  `gebweb.Tenant` or `dict<string, gebweb.UploadedFile>` parameter stops the
  app at startup with an error naming the parameter, instead of failing or
  binding the body on each request; drop `@Body` to receive the framework
  value
  ([Types a body cannot bind](docs/03-parameter-binding.md#types-a-body-cannot-bind)).
- `gebweb.serveHandler` emits `app.start` and starts the in-process job
  worker, as `gebweb.listen` does; a failing startup or `app.start` listener
  now stops `geblang serve` with status 1 instead of serving requests
  ([Serving with `geblang serve`](docs/37-deployment.md#serving-with-geblang-serve)).
- `gebweb build` keeps character references to `{`, `}`, `%` and `#` (such
  as `&#123;`) as written when it minifies templates, so escaped view syntax
  is shown as text instead of failing to render with a 500
  ([gebweb build](docs/15-cli.md#gebweb-build)).
- `gebweb build` keeps `<html>`, `<head>`, `<body>` and every end tag when it
  minifies templates, so built pages keep `</body>` and the profiler bar
  appears in a built binary run with `--dev`
  ([Asset pipeline](docs/26-assets.md)).
- The development 500 response keeps the request's CSP nonce instead of
  sending the policy with its nonce source removed.
- Template errors name the template that failed, and the line for syntax
  errors, such as `views: page.html line 12: unexpected token ...`
  ([Views and templates](docs/04a-views.md)).

- The profiler bar works on a route with its own `@Security` policy and no
  nonce, and under a custom `csp` without a nonce source: it loads its
  stylesheet and script from `/_profiler/_assets/` instead of inline tags
  ([Content Security Policy](docs/36-profiler-bar.md#content-security-policy)).

- `@ApiResource` writes and `serialization.applyInput` accept enum,
  `datetime.Instant`, set and `money.Money` fields, alone or in lists, sets and
  dicts, and convert every field as a `@Body` class does. They answered 400 for
  any such value. A refused value names its field
  ([Field types](docs/06-repositories.md#field-types)).
- A `money.Money` field works with write groups and output groups: its value is
  read and written whole, as `{"amount": "1.50", "currency": "GBP"}`. Under write
  groups it was always refused, and under output groups it showed the object's
  internal fields.
- A nested object whose class has a static `__deserialize` gets the keys the
  client sent on `@ApiResource` create, replace and patch. It got an empty dict,
  and a patch answered 200 without saving
  ([Field types](docs/06-repositories.md#field-types)).
- The WAF scans the form fields, file names and content types of an upload over
  `maxScanBytes`; only the files' contents pass unscanned. When that text alone
  is over the limit and the route binds the fields, the upload gets 403
  ([Large bodies](docs/27a-waf.md#large-bodies)).
- `SqlRepository` stores a set field as a JSON array and reads it back; it
  wrote text that could not be read. `gebweb migrate diff` gives such a column
  `'[]'` as its default when it adds one.
- The OpenAPI document describes `datetime.Instant` fields as `date-time`
  strings instead of a reference to a schema that is not there, and
  `money.Money` fields with the keys their JSON has.
- The built-in account pages show flash messages, once and escaped. The
  "Account created." message of an app made with `--auth accounts` never
  appeared ([Account flows](docs/40a-account-flows.md#routes)).

### Changed

- Breaking: the `profilerBar` section is now `profiler`, and
  `gebweb.useProfilerBar` is now `gebweb.useProfiler`; the section takes
  `enabled`, `bar`, `keep`, `allowIps`, `token` and `mask`. A profiler turned
  on with `enabled: true` stops the app at startup when `GEBWEB_ENV` is
  prod, production, unset or blank, and the bar now needs a CSP that allows
  `'self'` or the nonce for scripts and styles
  ([Upgrading from the profiler bar](docs/36-profiler-bar.md#upgrading-from-the-profiler-bar)).

- Security headers are added by the engine after all middleware, so
  responses are faster with default and custom settings alike; the header
  values sent are unchanged. A response now keeps its own shape: its keys
  and header names are no longer sorted, headers differing only in letter
  case are no longer merged into the last one, a one-element `Set-Cookie`
  list stays a list, and a response without a body no longer gains an empty
  one. The `security` section's `priority` now only sets where the CSP nonce
  becomes visible to before-middleware.

## 1.18.1

Requires Geblang 1.53.3 or later.

### Security

- `@Cache` stores only GET and HEAD responses, never streams, SSE or
  WebSockets, nor pages with flash messages, form state, the CSRF token or
  the CSP nonce; the key now includes the host, so existing cache entries are
  not reused after upgrading ([What is cached](docs/10-caching.md#what-is-cached)).

- The plain-HTTP redirect beside a self-signed listener answers 400 to a
  malformed Host and is never cached
  ([HTTPS modes](docs/37-deployment.md#https-modes)).

- Account-flow lockout covers IPv6 /64 networks, wrong current passwords and
  every second-factor code ([Lockout](docs/40a-account-flows.md#lockout)).

- Health checks hide probe messages outside `dev` and `test`
  ([Response shape](docs/32-health-checks.md#response-shape)); `gebweb
  config` masks more secrets ([gebweb config](docs/15-cli.md#gebweb-config)).

- `gebweb generate client` escapes spec text, percent-encodes path and query
  values and refuses paths not starting with `/`; regenerate clients
  ([generate client](docs/15-cli.md#gebweb-generate-client-spec-name)).

- A handler returning a dict it received answers with it as JSON, even when
  it looks like a response dict
  ([Response dicts](docs/04-responses.md#hand-built-response-dicts)).

### Added

- `gebweb.serveHandler`, `gebweb.serveOptions` and `gebweb.stopServing` run
  an app under `geblang serve`, and `gebweb new --type serve` generates one;
  both need Geblang 1.54.0 or later
  ([Serving with `geblang serve`](docs/37-deployment.md#serving-with-geblang-serve)).

### Changed

- Breaking: every `@ApiResource` needs a gate or the new `@Public`;
  controller subclasses inherit gates, `@RateLimit`, `@AuthRateLimit`,
  `@MaxBody`, `@Waf`, `@Cors` and `@ValidSignature`; the nearest class with `@Public` or a gate
  decides; `@ApiResource` class decorators apply to its generated routes
  ([Gating routes](docs/08-auth.md#gating-routes),
  [Per-route overrides](docs/09-middleware.md#per-route-overrides)).

- Breaking: WAF `maxScanBytes` defaults to 256 KiB, and a JSON or urlencoded
  body over it, or any body over it sent to a route whose `@Body` binds it
  (a multipart form too, unless the route also takes uploaded files), now
  gets 403 in every `mode` instead of passing unscanned; other bodies, such
  as file uploads, still only log. To accept large JSON on one
  route, put `@Waf({"actions": {"scanLimit": "log"}})` on its handler or
  controller; a scope with the same `actions` covers a path, and a larger
  `maxScanBytes` scans more of every body at a CPU cost in proportion
  ([Large bodies](docs/27a-waf.md#large-bodies)). A handler's `@Waf`
  replaces its controller's, and JSON bodies are scanned within
  `maxBodyValues` and the new `maxScanValues`, with escapes decoded; encoded
  `/`, `\`, `.` and `..` path segments get 400 before the WAF, and the abuse
  guard counts `cross-site` probes
  ([Signatures and decoding](docs/27a-waf.md#signatures-and-decoding)). A
  multipart part with a `Content-Transfer-Encoding` other than `7bit`, `8bit`
  or `binary` gets 400; `gebweb.useQuotedPrintableParts(app)` accepts
  `quoted-printable` parts and scans their decoded values
  ([Handling files safely](docs/12-file-uploads.md#handling-files-safely)).

- Breaking: every app sends the security headers, a baseline
  Content-Security-Policy and, over HTTPS outside `dev`, HSTS
  ([Defaults](docs/27-security.md#defaults)); inline scripts need
  `nonce="{{ cspNonce }}"`, scripts or styles from other hosts need a `csp`
  policy in the `security` section, read when the app is set up, and
  `csp: false` turns the policy off;
  CORS requires and validates
  `origin` ([CORS](docs/09-middleware.md#cors)), and a new `api` or `agent`
  project's `cors` section is off until `CORS_ENABLED=true` and then takes
  its origin from `CORS_ORIGIN`, so it sends no CORS headers until you set
  both ([Project types](docs/15-cli.md#project-types)).

- Breaking: CSRF, OIDC, account-flow, signed-URL, JWT HS and webhook secrets
  need 32 characters with 8 different ones (for example
  `openssl rand -hex 32`) ([Secret strength](docs/27-security-overview.md#secret-strength)), JWT
  verification rejects unknown options
  ([JWT](docs/08-auth.md#verifying-tokens)), and OIDC requires
  `publicBaseUrl` outside `dev` and `test`
  ([OIDC](docs/33-oidc.md#starting-the-flow)).

- Breaking: account-flow `POST` routes use `@AuthRateLimit`, and password
  reset runs in the background, so tests call `flows.drain()`
  ([Routes](docs/40a-account-flows.md#routes)); outside `dev` and `test`, the
  metrics endpoint of a `metrics` or `ops` section is not mounted without
  `token` or `allowIps`, and startup logs a warning
  ([Who may read metrics](docs/32-health-checks.md#who-may-read-metrics)).

- Breaking: in a class that uses `@Groups`, untagged fields are in no view;
  tag a field with `@Groups` to keep it in a response
  ([Tagging fields](docs/07-serialization-groups.md#tagging-fields)).

- Breaking: request bodies hold at most `maxBodyValues` JSON values (default
  1000000); the `server` section takes `maxConnections` and `maxStreams`
  ([Request body limits](docs/27-security.md#request-body-limits)). An
  `@Body` type no request body can bind, such as `dict<int, string>`, `bytes`
  or an enum, stops the app at startup instead of answering 400
  ([Explicit binding decorators](docs/03-parameter-binding.md#explicit-binding-decorators)),
  and so does a `dict` parameter that is not named `request`, not `@Body`
  and not the only parameter, instead of failing every request
  ([How a parameter's source is chosen](docs/03-parameter-binding.md#how-a-parameters-source-is-chosen));
  an empty query, header or form value gives a parameter or form field with
  a default that default, where a `string` got `""` and other types a 400
  (`?page=` with `int page = 1` gives `1`), as does a `list` query value
  whose occurrences are all empty; a declared default comes before `null`
  (`?int page = 1` gives `1`), for an `@PathParam` too; and `int`, `float` and
  `decimal` values must be plain decimal text, so `0x1f`, `1_000`, `inf` and
  `NaN` get 400 ([Conversion rules](docs/03-parameter-binding.md#conversion-rules)).

- Breaking: local storage refuses names a Windows host misreads, memory
  storage validates every name
  ([Names and path safety](docs/21-storage.md#names-and-path-safety)), and
  webhooks refuse private receivers outside `dev` and `test`
  ([Webhooks](docs/34-webhooks.md#configuration)).

- Breaking: `gebweb build` refuses `resources:` entries that would embed a
  secrets key ([gebweb build](docs/15-cli.md#gebweb-build)), and a dev
  server listens on `127.0.0.1`; pass `--host 0.0.0.0` to reach it from
  another machine or a container
  ([Development mode](docs/37-deployment.md#development-mode)).

- Scaffolds: generated resources carry `@Public`, `gebweb new` metrics get
  `allowIps`, and the `standard` profile's WAF blocks outside `dev` and
  `test` ([Project types](docs/15-cli.md#project-types)).

### Fixed

- Listener and JWT options work with Geblang 1.53.3's option checks
  ([Options](docs/37-deployment.md#options-and-precedence)), and a config
  section with `enabled: false` is no longer resolved at startup, so its
  other keys can name environment variables that are not set
  ([Feature sections](docs/29-services-yaml.md#feature-sections)).

- `@Body` binds nested lists, sets, dicts and classes and names the failing
  element, an explicit `@Body` binds the body even when named like a path
  segment or typed as the signed-in user class, a class with `__deserialize` receives the keys the request sent
  (without fields outside the active write groups), and malformed JSON
  bodies get 400, not 500
  ([Request bodies](docs/03-parameter-binding.md#request-bodies));
  `request.text()` reads a TestClient bytes body that is not UTF-8 as a
  served one does, and the new `request.bytes()` returns the raw body
  ([Reading the body](docs/03-parameter-binding.md#reading-the-body)).

- CORS answers only real preflights
  ([CORS](docs/09-middleware.md#cors)); the `etag` section leaves a
  response that already has an ETag alone, and `gebweb.etag(opts)` takes
  the section's options and behaves the same way
  ([ETags](docs/09-middleware.md#etags)); the `dev` 500 page has the security
  headers; `gebweb secrets edit` keeps its temporary file private and
  `secrets init` creates a missing `.gitignore`
  ([gebweb secrets](docs/15-cli.md#gebweb-secrets-initsetgetlistrmedit)).

- Templates and assets in subdirectories load on Windows, `@ApiResource`
  routes report to `/metrics`, a controller, `@ApiVersion` or
  `@ApiResource` path ending in `/` joins its routes with one slash
  (`@Controller("/api/")` with `@Get("/x")` serves `/api/x`)
  ([Controller prefix](docs/02-routing.md#controller-prefix)), and the
  generated realtime room test no longer fails under load.

### Documentation

- New [Security overview](docs/27-security-overview.md) chapter: default
  protections, the options that change them, what is left to the
  application, and a production checklist.

## 1.18.0

Requires Geblang 1.53.2 or later.

### Added

- `gebweb.migrateFiles(conn, dir = "migrations")` and
  `gebweb.migrateFiles(app, dir, connection)` apply the `gebweb migrate` SQL
  files in process, in version order, recording them in the CLI's
  `gebweb_schema_migrations` ledger. Tests can prepare a database, including a
  private in-memory one, from the project's migrations.

- `hub.waitForSize(count, timeoutMs = 10000)` blocks until the hub has exactly
  `count` subscribers, waking on each join and leave, and throws
  `TimeoutError` at the timeout. Generated realtime projects use it in their
  tests instead of polling `hub.size()`.

### Changed

- `@ApiResource` writes only the fields tagged with one of its write groups
  (`["write"]` unless `writeGroups` is set); untagged fields are read-only. A
  resource that creates or updates entities but tags no field for writing now
  fails at startup. Upgrade by tagging writable fields with
  `@Groups("read", "write")`, or set `"writeGroups": "all"` to keep accepting
  untagged fields. `writeGroups` must be a list or `"all"`.

- An OIDC provider without `jwksUri` must use an `https://` `tokenEndpoint`
  (loopback `http://` hosts are allowed for local development); any other
  endpoint raises `ValueError` when the provider is created. Without a key set
  the ID token is trusted on the token endpoint's TLS alone.

- A failing `@OnMessage` queue handler no longer stops `runMessageWorker`.
  The message is requeued until it has been delivered `maxDeliveries` times
  (default 5), then moved to the handle named in `deadLetters` or rejected,
  and the failure is logged. A failed topic message is logged and dropped.
  `onFailure: "stop"` keeps the old stopping behaviour.

### Fixed

- The `cache` section's memory driver defaults to a capacity of 10000
  entries instead of unlimited, so unique query strings can no longer grow
  `@Cache` memory without bound.
- `@Idempotent` answers 400 to an `Idempotency-Key` longer than 255
  characters, and `memoryIdempotencyStore(maxRecords = 10000)` keeps at most
  `maxRecords` records (oldest dropped first), stores a digest of each key
  and removes expired records every minute.
- `gebweb.requestId()` and the `requestContext` section replace an inbound
  `X-Request-Id` that is longer than 128 characters or contains anything but
  letters, digits, `.`, `_` and `-` with a generated id.
- A JSON or urlencoded form body larger than `maxJsonBytes` (default 1 MB,
  set in the `maxBodyBytes` section or `useMaxBodyBytes(app, maxBytes,
  maxJsonBytes)`) gets 413; uploads and raw bodies keep the 10 MB
  `maxBytes` limit. A urlencoded form with more than 10000 fields gets 400.

### Documentation

- The Concurrency and shared state chapter has a Shared lists and objects
  section: a lock-guarded list in a service, copies for callers, and the rule
  for WebSocket, SSE, event, message and scheduled callbacks.

## 1.17.0

Requires Geblang 1.53.1 or later.

### Added

- `gebweb.useMcp(app, provider, opts)` and the `mcp` section serve an MCP
  server over Streamable HTTP through the app's middleware, guards and
  authentication. A provider class implementing `gebweb.McpProvider` is built
  by the container, so its tools can use services. Callers need a bearer
  token unless `auth` is false; `roles` and OAuth resource metadata are
  supported. See the new MCP servers chapter.
- `server.webSocketAllowedOrigins` lists the origins whose browser pages may
  open WebSocket connections, such as a separate frontend or a development
  server. Without it, only pages on the server's own host can, as before.
  Entries are checked when the configuration loads.
- `gebweb.sseHub(hub, opts)` streams a hub's broadcasts to a client as
  server-sent events, with keep-alive comments, until the client disconnects;
  `event`, `keepAliveMs` and `retryMs` shape the frames.
- The WebSocket and SSE chapter documents that `@Auth` and role gates on a
  `@WebSocket` route answer 401 or 403 before the upgrade.
- `gebweb new --type realtime` scaffolds an app with a room: a WebSocket chat,
  an SSE feed and widget announcements on the shared hub, a browser page, and
  tests over a real listener. `--auth session` requires sign-in; `--auth token`
  verifies a JWT. `--with redis` adds the Redis broadcast backplane.
- `gebweb new --type mcp` scaffolds an MCP server over HTTP: widget tools, a
  resource and a prompt served through `gebweb.useMcp`, with `--auth apikey`
  (the default), `jwt`, `oauth` (RFC 9728 resource metadata) or `none`
  (loopback only), and tests over a real listener.
- `gebweb new --type agent` scaffolds an LLM assistant API: `/chat` and a
  streaming `/chat/stream` that run the model with widget tools (plus an MCP
  server's tools when `AGENT_MCP_URL` is set), a per-caller rate limit, and
  tests with `llm.fake`. `--auth none`, `accounts` or `apikey`.
- `gebweb new --type api --auth apikey` gates the widget API behind one key,
  sent as `X-API-Key: <API_KEY>`.
- `gebweb new --type mcp-stdio` scaffolds a plain Geblang MCP server over
  stdio, with in-process tests, a README showing the client configuration,
  and an optional Dockerfile.
- `gebweb new --type worker` scaffolds a background worker with no public
  HTTP: jobs, scheduled tasks and message handlers, plus `/healthz`,
  `/readyz` and `/metrics` on a private ops address (`OPS_ADDRESS`, default
  `127.0.0.1:9090`). `--auth token` puts `/metrics` behind a bearer token.
- `gebweb new --auth SCHEME` chooses how callers authenticate, per project
  type. `--auth accounts` is the `auth` service, and `--with auth` still
  works on `app` and `api`. Options that do not apply to a project type are
  refused with a message naming the type.
- `gebweb.shutdown` keeps the last part of its budget for the shutdown hooks
  (`hooksMs`, a quarter of `timeoutMs` by default), so a request that outlives
  the drain no longer leaves the hooks without time. The whole shutdown still
  finishes within `timeoutMs`.

### Fixed

- A route-level `@Middleware(SomeClass)` no longer deep-freezes its instance.
  The freeze reached every service the middleware held, so a middleware that
  held a repository, store or client froze it, and one that held the app
  crashed the process.
- A hub subscriber whose send fails is now closed as well as removed, as the
  WebSocket chapter describes, so a WebSocket handler's read loop ends and its
  `finally` runs instead of waiting for the next read to fail.
- `gebweb.shutdown` closes the app's broadcast hub before draining the
  listeners, and `hub.close()` now closes each subscriber, so an open
  `gebweb.sseHub` feed no longer holds shutdown for the whole timeout.
- A request still running at the shutdown deadline is reported as a shutdown
  problem (`gebweb.shutdown` returns `false`) instead of raising `TimeoutError`
  out of `gebweb.shutdown`.

## 1.16.0

Requires Geblang 1.53.0 or later.

### Added

- `gebweb.publishMessage(app, name, payload)` publishes to a queue or topic
  handle declared in the `messaging` section or registered in code.
- `gebweb new` asks about trusted proxies (`--trusted-proxies none|private|LIST`,
  written to `server.trustedProxies`) and generates a GitHub Actions workflow
  that checks the project and runs its tests on both runtimes (`--no-ci` to
  skip).
- `gebweb generate test` and `generate resource` build the app through
  `tests/support/test_app.gb` when the project has it, so generated tests get
  the same tables and configuration as the project's own; the resource test
  posts through `test_app.Visitor`. Projects without the helper keep the
  inline setup.
- The `auth` section (and `useAuth`) take `loginPath`: a failed
  authentication on a request that prefers HTML redirects there with 303,
  while API clients keep the 401. `onFailure` still wins when set; a path
  that is not local fails at startup. Generated app projects with accounts
  set it to `/auth/login`.
- `gebweb new --with LIST` (or the interactive "Configure more services?"
  question) adds services: named connections, Redis, jobs, a scheduler, a
  RabbitMQ, Kafka, SQS or STOMP broker, logging sinks, a mailer, file or S3
  storage, an LLM client, encrypted production secrets, metrics,
  translations and user accounts. Each writes its configuration, a working
  sample and a test that needs no running services; jobs and brokers add
  `src/worker.gb`, and `--docker` adds the backing services to
  `compose.yaml`.
- `gebweb config [--env NAME] [--section NAME] [--json]` prints the loaded
  configuration with each marker beside its value and secrets masked.
- `gebweb openapi [--out FILE] [--format json|yaml]` exports the OpenAPI
  document without starting the app.
- `gebweb bans list|ban|unban` manages WAF and abuse-guard bans in a shared
  (Redis) ban store.
- `@Waf(opts)` on a handler or controller narrows the WAF for that route with
  the scope keys (`skip`, `rules`, `targets`, `actions`) and field or header
  exclusions. The `waf` section and `useWaf` read it; `gebweb.waf` takes
  `"routes": app`. `gebweb doctor` notes `@Waf` routes no WAF reads.
- A `server` section for the listener options: `trustedProxies`,
  `maxConcurrent`, `queueSize`, `onOverload` and the read, write and WebSocket
  timeouts. `gebweb.cli`, `serve` and `listen` apply it; options given in
  code override it key by key, and `GEBWEB_TRUSTED_PROXIES` or
  `--trusted-proxies` still replace `trustedProxies`.
- `cors` and `rateLimit` sections, with `gebweb.useCors` and
  `gebweb.useRateLimit`. CORS installed this way runs ahead of the request
  guards, so preflights are answered first and refusals carry CORS headers.
  The rate limit section uses the in-memory or the Redis limiter and takes a
  `hooks.keyFn` class.
- CORS `origin` accepts a list: a matching request origin is echoed with
  `Vary: Origin`, and other origins get no CORS headers. Applies to
  `gebweb.cors`, `@Cors` and the section.
- Ban logging: the WAF and the abuse guard log one line when a ban starts
  (`[waf] ban ...`, `[abuseGuard] ban ...`). `gebweb.abuseGuard` takes a
  `logger` option; the `abuseGuard` section and `useAbuseGuard` default to the
  app logger at `warn`, like the WAF.
- Middleware priorities: `gebweb.before`, `use` and `after` take
  `{"priority": n, "name": s}`. Higher runs earlier in the request phase and
  later in the response phase; equal priorities keep registration order.
- `req.skipMiddleware(names...)` skips named later middleware for the rest of
  the request, framework or application.
- `@Middleware({"priority": n, "name": s})` registers a class implementing the
  new `gebweb.RequestMiddleware` or `gebweb.ResponseMiddleware` interfaces,
  found by `gebweb.discover` and built through the container.
- `@Middleware(SomeClass, ...)` on a controller or method runs middleware
  classes for those routes only.
- Framework middleware sections accept a `priority` key.
- WAF `targets` chooses what each signature set scans: `path`, `query`,
  `queryNames`, `body`, `headers`, `cookies`, or one `query:NAME`,
  `body:NAME` (a JSON key, or a dotted path), `header:NAME` or `cookie:NAME`.
- WAF `mode: "count"` and per-rule `actions` (`block`, `log`, `count`). A
  `log` or `count` match no longer stops checking, so later rules can still
  block; each rule is reported once per request. Hits and log lines carry the
  action.
- WAF `scopes` adjust rules, targets and actions for requests matching
  `paths`, `methods` or `ips`, with `skip` and `rules` lists.
- WAF `metrics: app` counts every match as
  `gebweb_waf_matches_total{rule,target,action}` in the app's metrics output.
- WAF protocol checks `encodedSlash` and `encodedTraversal` (on by default)
  and `pathNormalized` (off by default) inspect the raw path as sent.
- `gebweb.bans(app)`: a ban registry with `list`, `get`, `ban` and `unban`.
  Guards given `"bans": app` keep their bans there and refuse keys banned by
  either guard; each still counts offences against its own threshold. Bans
  publish `gebweb.ban` and `gebweb.unban` on the event bus. `unban` also
  clears offence counts and the connection blocklist entry.
- `waf` and `abuseGuard` sections, with `gebweb.useWaf(app, opts)` and
  `gebweb.useAbuseGuard(app, opts)`: the guards install at their framework
  priority and share the app's bans; the WAF counts matches in the app's
  metrics and logs through the app logger. `checks` and `hooks` name classes
  implementing `WafCheck`, `WafMatchHook`, `ClientKey` and `BanHook`, built by
  DI. `gebweb.wafRuleSet` and `gebweb.wafCheck` add to the section from code.
  Patterns in `waf.ruleSets` and `abuseGuard.badPaths` are taken literally.
- `gebweb new` asks for a security profile (`--security minimal | standard |
  strict`, default `standard`) and then about each item: the abuse guard and
  WAF sections, a per-client rate limit and, for an API, CORS. Every project
  also gets an example `@Middleware` class, `src/audit_middleware.gb`.
- `blocklist: true` bans into the app's connection blocklist,
  `gebweb.blocklist(app)`, which `gebweb.cli`, `serve` and `listen` pass as
  `ipBlocklist`; `gebweb doctor` prints it as a note.
- `bans` section and `gebweb.useBans(app, store, opts)`: keep bans in memory
  (default) or Redis (`driver: redis`), shared between instances, which
  resync their connection blocklists every `syncSeconds` (default 30).
- WAF `maxScanBytes` (default 1 MiB) bounds signature scanning: a larger body
  is not scanned and reports a `scanLimit` match, which logs unless `actions`
  sets `block` or `count`. Zero scans every body.
- `Request.rawPath()` returns the path as the client sent it; the TestClient
  passes the raw request path through.

### Changed

- `OPTIONS` to a routed path answers `204` with `Allow` instead of `405`,
  through a route gebweb adds for each path, so middleware headers, logs and
  metrics apply as for any response, and every `405` lists `OPTIONS`.
  `@Options` routes and CORS preflights answer as before.
  `server.autoOptions: false` or `gebweb.useAutoOptions(app, false)`, read at
  startup, restores the old answer.
- Breaking: `gebweb.cors`, `@Cors`, `gebweb.rateLimit` and
  `gebweb.redisRateLimit` validate their options: an unknown option, a wrong
  type, an out-of-range value, an origin with a path, or `credentials: true`
  with origin `*` raises `ValueError` when the middleware is built.
- A WAF `logger` that throws is ignored instead of failing the request.
- The WAF chapter covers both request guards: client identity, a YAML quick
  start, rolling out, tuning, bans, the abuse guard, limits and the built-in
  lists. The middleware chapter keeps short summaries. The database
  connections chapter gains a multiple-databases section.
- Breaking: `gebweb new` names every module under the package namespace and
  groups them by concern: `src/domain/`, `src/storage/`, `src/web/` and
  `src/background/`, with `module <namespace>.<directory>.<file>;`, and moves
  the tests to `tests/`. The namespace defaults to the project name (`my-app`
  becomes `my_app`); `--namespace` sets it, and a name Geblang already
  provides, such as `log`, is refused. `src/main.gb` stays `module main;`.
- Breaking: `gebweb generate` follows the project layout. When the manifest
  name is a namespace, each kind goes to its concern directory with a
  namespaced module and tests go to `tests/`; otherwise files stay flat in
  `src/`. Generated tests use `setUp` and `tearDown`.
- Breaking: `gebweb generate client` writes `src/clients/<name>_client.gb`
  with `module <namespace>.clients.<name>_client;` (flat
  `src/<name>_client.gb` with `module <name>_client;` without a namespace).
  The file name is snake_case: `OrderService` gives `order_service_client.gb`,
  where it used to give `orderService_client.gb` and no module declaration.
- New Project layout chapter: one file, flat modules, namespaced modules by
  concern or by business area, discovery and tests. The tutorials and the
  bookmarks example use the namespaced layout, with test helpers under
  `<namespace>.tests`.
- Breaking: `gebweb generate middleware <Name>` writes a `@Middleware` class
  implementing both phases, found by discovery once imported, in place of the
  request and response functions with an `install(app)` helper.
- Breaking: framework middleware (`requestContext`, `serverTiming`,
  `security`, `etag`, `session`, `i18n`, `tenant`, `profilerBar`) runs at its
  framework priority whether a section or a `use*` call installs it. Before, a
  `use*` call in code installed its middleware where the call was, so
  application middleware registered earlier ran outside it.

- Breaking: `gebweb.waf` and `gebweb.abuseGuard` validate their options when
  called. An unknown option, a value of the wrong type or out of range, an
  unknown `mode`, an incomplete `ban`, or a malformed
  `allowIps`/`denyIps` entry raises `ValueError` at startup. Before, typos were
  ignored, `mode: "monitor"` blocked, an incomplete `ban` failed on the first
  matching request, and malformed IP entries were logged and dropped.
- The abuse guard's `allowIps` accepts CIDR ranges. With a custom `keyFn`,
  entries that are not addresses still match keys exactly.
- `gebweb.waf.ipInCidr` and `ipMatchesAny` use `net.IpSet`, so an IPv4-mapped
  IPv6 address matches its IPv4 range.
- WAF scanners for exclusion combinations are built on first use. Many custom
  rule sets with exclusions no longer take seconds to construct.
- Breaking: WAF signatures no longer scan header values by default; add
  `headers` or `header:NAME` to a set's `targets` to scan them. Cookies are now
  parsed, each name and value scanned. `sqli` and `xss` also scan the decoded
  path.
- Breaking: custom `ruleSets` scan `query`, `body` and `cookies` by default,
  not headers.
- WAF `ban.windowSeconds` (default 600): offences older than the window stop
  counting. Before, WAF offences never expired, so a client was banned once
  it reached `threshold` blocked requests over any length of time.
- WAF `mode` also accepts `count`; the `ValueError` for an unknown mode names
  all three.
- Breaking: abuse guard probe paths match on segment boundaries: a probe
  starts at a segment and ends at `/`, `.` or the end of the path, so
  `/.envelope` no longer counts while `/.env.local` still does. The guard also
  checks the raw path decoded once. `match: "substring"` restores the old
  matching.

### Fixed

- `@Waf` applies only to requests its own route serves. Before, a request to
  an undecorated route that a `@Waf` parameter route also matched (such as
  `/docs/new` beside `/docs/{slug}` in another controller, an API resource,
  or a health endpoint) took that route's skips, actions and exclusions.
- HEAD works wherever GET does. API resource list and read routes,
  `/openapi.json`, `/docs` and the health and metrics endpoints answered HEAD
  with 405; they now mirror GET as `@Get` routes always have.
- `@Body` on a `dict<string, any>`, `dict` or `any` parameter binds the
  parsed request body, as documented. Before, a sole such parameter received
  the raw request dictionary, and one beside other parameters answered 400.
  A dict parameter answers 400 when the body is not a JSON object, and
  OpenAPI documents the body as an object.
- The `redis` and `messaging` sections accept `enabled`, as the other backend
  sections do: `enabled: false` (or a marker resolving to it) leaves Redis
  clients unbuilt and broker handles unopened. Before, `redis` rejected the
  key and `messaging` read it as a handle name. `enabled` can no longer name a
  messaging handle. With messaging switched off, discovered `@OnMessage`
  handlers are left unregistered (logged at info) instead of failing startup,
  and publishing or the message worker fail naming the switch.
- `gebweb.workerCli`, `runWorker`, `runMessageWorker` and `tickScheduler` run
  discovery before they start, as serving does. Before, a worker entry point
  that did not also serve or build a test client registered no
  `@Tag("job.handler")`, `@Tag("message.handler")` or `@Tag("scheduled")`
  classes, so its jobs failed with "no handler registered".
- Job workers log queue events through the app logger: a retried, failed or
  lost job, a store error and a failed schedule at warn with the job's id,
  name, attempt and error; successful work logs nothing. Before, a failing
  job was retried and dead-lettered without a log line.
- `gebweb docker` (and `--docker`) compose files can be migrated: the
  PostgreSQL and MySQL services publish their port, and SQLite keeps its file
  in `./var/data`, mounted at `/data`, instead of a named volume. Before,
  nothing could run `gebweb migrate up` against the database the container
  used.
- Generated `compose.yaml` publishes `${GEBWEB_PORT}` onto the container's
  fixed port. Before, a `GEBWEB_PORT` set in the shell moved the published
  port while the app kept listening on the `.env` value, so nothing answered.
- `gebweb new --type app` writes `migrations/002_create_sessions.sql`: the
  scaffold's `session` section uses the database driver, but no migration
  created its table, so the first session write failed.
- `gebweb worker --help` no longer says the runtime honours
  `GEBWEB_WORKER_KIND`: a module entry receives the flags as arguments, and a
  file entry must read the variable itself to choose a loop.

### Security

- WAF log lines quote and escape fields holding spaces, quotes, control or
  non-ASCII characters, so a request path cannot forge a log line.
- A JSON body whose text contains a string escape (`\u003c`, `\/`) also has
  its parsed values scanned, so an escaped payload no longer passes the WAF and
  reaches the handler decoded.
- New `controlChars` protocol check, on by default: a path containing a control
  character other than NUL, or DEL, is a match.

## 1.15.1

Requires Geblang 1.51.1 or later.

### Changed

- Breaking: `gebweb.listen` returns an `http.ServerHandle`, not an `int`, and
  a `gebweb.stream` / `this.stream` handler receives an `http.StreamHandle`.
  Geblang 1.51.1 makes resource handles opaque values. Replace
  `int handle = gebweb.listen(...)` with `http.ServerHandle handle = ...` or
  `let handle = ...`, and type a stream handler's parameter as
  `http.StreamHandle` (or `any`).

### Security

- The OIDC state cookie is signed for the provider that issued it, and a
  callback for any other provider rejects it with `invalid_state`.
  `gebweb.oidc.verifyState` now takes the provider as its first argument.
- View template names, including `include` and `extends` targets, must stay
  inside the views directory. A name with `..`, an absolute path or a symlink
  out of the directory fails, so a name built from request data cannot read
  other files.
- `gebweb.file` escapes quotes in the `filename` option and sends non-ASCII
  names as `filename*`. A download name from data could add parameters to the
  `Content-Disposition` header and change the saved name and extension.
- The Responses chapter documents that a returned dict whose keys are all
  response keys (`status`, `headers`, `body`, ...) with an `int` status is
  sent as a response, not JSON. Returning a stored or client-supplied dict as
  it is can let that data set the status, headers and body, for example a
  redirect to another site. Return a class instance or wrap the dict.

### Fixed

- `gebweb.loggerStats` no longer fails with "cannot cast null to list" when a
  queued log sink finishes retrying a batch while the stats are being read.

## 1.15.0

### Added

- An `@ApiResource` consults a `create(user, entity)` policy method before it
  creates an entity, on POST and on a PUT to an id with no row. The policy
  sees the entity with the request body applied. A one-argument
  `create(user)`, the shape `@Can("create", ...)` calls, is not called here.
- `SqlRepository.findPage(criteria, page)` returns one page of the matches,
  with the limit and offset in the query.
- `gebweb.signedUrl` takes `opts.methods`, the HTTP methods a link may be used
  with. The list is signed as the `signedMethods` query parameter.

### Security

- The `@ApiResource` list route applies the `view` policy to each item and
  leaves out the items it denies, as the single-item route already did. With
  a `view` policy the list omits `total`, which would count hidden rows.
- `@ApiResource` `filter` and `sort` accept only fields the read groups
  expose; any other field is a 400. A client could previously filter or order
  on a hidden field to learn its values.
- A filtered `@ApiResource` list runs `findPage` and `count(criteria)` when the
  repository has them (a repository may define `findPage` without `findBy`), so the database returns only the requested page. It
  previously loaded every match and paged in memory.
- CSRF protection covers every method except GET, HEAD, OPTIONS and TRACE.
  Custom verbs such as `PURGE` or WebDAV methods registered with `@Route`
  previously needed no token.
- Outside the dev environment, startup logs a warning for each writable
  `@ApiResource` that sets no `writeGroups` and has no field in a write group,
  since every field of the entity can then be set from a request body.
- `gebweb.verifyWebhookSignature` returns `false` for an empty secret or an
  empty header value. With no secret configured, an unsigned request
  previously verified.
- Signed URLs are valid only for GET and HEAD unless signed with
  `opts.methods`. Links signed before this release keep working for GET and
  HEAD. A link could previously be replayed with any method on the same path.
- Outside the dev environment, 5xx Problem Details responses carry a generic
  detail and the original is logged at error level. Details such as
  connection strings in `gebweb.internalServerError(detail)` previously
  reached clients.
- `LocalStorage` resolves symbolic links and rejects a read, existence check,
  delete or write that resolves outside its root, and every storage backend
  rejects names containing a backslash. A symbolic link beneath the root could
  previously reach other files.

## Older releases

Changes in 1.0.0 to 1.14.1 are in [CHANGELOG-ARCHIVE.md](CHANGELOG-ARCHIVE.md).
