# Gebweb changelog archive

Releases 1.0.0 to 1.18.1. Newer releases are in [CHANGELOG.md](CHANGELOG.md).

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

## 1.14.1

### Changed

- The Claude Code skill is rewritten for 1.14.1: configuration sections,
  entities and transactions, a catalogue of every feature, recipes, and links
  to each manual chapter. Its examples run on both Geblang backends in the
  test suite. It corrects the JWT algorithm support, when listed controllers
  are built, `throw gebweb.notFound(...)` outside controllers, and the
  `@Tag` needed by job, event, scheduled and message handlers.

## 1.14.0

### Added

- A per-environment secrets store: each secret is one committed file,
  `config/secrets/<env>/NAME.enc`, encrypted with AES-256-GCM and bound to its
  name, so a renamed or swapped file fails to decrypt. Each environment has
  its own key, read from `GEBWEB_SECRETS_KEY` or the untracked
  `config/secrets/<env>.key`. Secrets are decrypted on first use and cached.
- `%secret(NAME)%` resolves the `NAME` environment variable (or `NAME_FILE`),
  then the current environment's store, then the legacy
  `config/secrets.enc` vault, and otherwise fails naming the places it
  looked. There is no fallback across environments. Without a `useSecrets`
  call the app uses this order; a `secrets` section points its last step at
  another vault.
- `gebweb build` embeds the per-environment `.enc` files, so a binary resolves
  secrets from any directory once given the key; key files are never
  embedded.
- `gebweb.environmentSecrets(root)` and `gebweb.encryptSecretValue(name,
  value, key)`.
- `%env(NAME)%` reads the file named by `NAME_FILE` when `NAME` is unset or
  empty, removing one trailing newline, for secrets mounted as files. The
  `DATABASE_URL`, `REDIS_URL`, `MAILER_URL` and other `*_URL` overrides accept
  a `_FILE` variable too, in the app and in `gebweb migrate`.
- `gebweb secrets` manages the per-environment store with `--env ENV`, or
  whenever `config/secrets/` exists: `init`, `set`, `get`, `list` and the new
  `rm`. `set --stdin` reads the value from standard input, keeping it out of
  shell history. `init` adds the key file to `.gitignore`.
- `gebweb migrate` and the other database commands resolve `%secret()%` in
  database URLs through the same order as the app's default store.
- `gebweb build` warns, without printing values, about literal values under
  secret-like keys in `config/` and about key, PEM or `.env` files it would
  embed.
- `gebweb doctor` warns about key files tracked by git, literal secret-like
  values, `:-` defaults on secret-like keys, and `%env()`/`%secret()`
  references in `parameters` that the environment does not supply.
  `doctor --strict` counts these warnings.
- `gebweb new` commits a `.env.example`, and `.env.test` carries a test-only
  `CSRF_SECRET`, so a fresh clone's tests pass without a `.env`.
- `gebweb docker` writes a `.dockerignore` that keeps `.env` files, keys and
  SQLite databases out of the build context.
- The manual has a Configuration and secrets in production section in
  Deployment, covering systemd, Docker, Kubernetes, mounted secret files and
  committed encrypted secrets.

### Changed

- A `GEBWEB_ENV` line in a `.env` file is ignored, with one notice on
  stderr: only the real environment or `--dev` selects the environment, in
  the app and in the CLI. A project that set `GEBWEB_ENV` in `.env` must set
  it in the environment instead.
- In the `prod` environment, loading any `.env` file logs one stderr line
  naming the files.
- The `gebweb docker` Dockerfile no longer copies `config/` into the image;
  the binary embeds it.
- The scaffold `.gitignore` also ignores `.env.*.local`, `config/secrets.key`
  and `config/secrets/*.key`.
- Generated tests (`gebweb new`, `gebweb generate controller` and
  `resource`) set `GEBWEB_ENV=test` before building the app, so they read
  `.env.test`.
- Without a `useSecrets` call or a `secrets` section, `%secret()%` resolves
  through the default store instead of failing for a missing provider.
- The manual's examples no longer give secrets `:-` defaults or literal
  credentials.

### Fixed

- `gebweb secrets edit` help described one `name=value` per line; the editor
  receives the vault as JSON, and the help now says so.

## 1.13.1

### Added

- The `logger` section takes `sinks`, a list of destinations that each
  receive every entry their own `level` admits: `stdout`, `stderr`, `file`,
  `syslog`, `database`, `s3` and `cloudwatch`. A section `driver` with that
  driver's keys is shorthand for one sink; without either the logger writes
  to stdout and stderr as before. `level` and `format` set each sink's
  defaults, markers work in every key, and an unknown driver, missing
  required key, key of another driver or wrongly typed value fails when the
  file loads, naming the sink.
- The `file` sink opens its path for each write, so it follows a file that
  logrotate moved or truncated.
- The `database` sink writes `logged_at`, `level`, `message`, `context` and
  `app` rows to `gebweb_logs` (or `table`) on the default or a named
  `connection`, creating the table unless `install: false`.
- The `s3` sink writes each batch as a newline-delimited JSON object under
  `prefix/YYYY/MM/DD/`; the `cloudwatch` sink sends `PutLogEvents` batches
  sorted by time and within the API's count, size and 24-hour limits, and
  can create its log group and stream. Both take AWS credentials as the
  `storage` section does, or from the `AWS_*` environment variables.
- The `database`, `s3` and `cloudwatch` sinks never block a request: a
  bounded queue (`bufferSize`) is delivered in batches (`batchSize`,
  `flushMs`) by a background task. A full queue drops its oldest entry and
  reports the drop count on stderr; a batch that keeps failing is reported
  once and written to stderr. `gebweb.shutdown` delivers the database sink's
  queue before closing connections and the others after its final message.
- `gebweb.flushLogger(app)` delivers what the queued sinks hold;
  `gebweb.loggerStats(app)` returns each sink's queued, delivered, dropped,
  fallback and failure counts.

### Changed

- Errors about a missing database, view engine, session, job queue,
  scheduler, event bus, broker, mailer, storage, authenticator and the other
  configurable features now name the `config/services.yaml` section to add
  first and the `use*` call second.
- The `src/main.gb` that `gebweb new` generates calls `cli.checkArgs` before
  building the app, so a mistyped option fails before any resource opens.
- The authentication, bookmarks, server-rendered blog, services and feature
  tour examples configure their features in `config/services.yaml`.

### Fixed

- The services example printed its service count by adding an int to a
  string, which threw.
- The bookmarks example's tests and README expected an anonymous visitor's
  invalid form input to be kept; it is kept only when the session already
  holds data, and the example now shows both cases.
- The server-rendered blog example kept its posts in a list shared by
  concurrent requests, which could lose posts. It now stores them in SQLite
  through a migration, runs with `geblang -m main`, and ships tests,
  including concurrent publishing.
- A built binary read `config/services.yaml`, its imports and overlays only
  from the working directory, so run from anywhere else it started with no
  configuration. Each file now falls back to the copy embedded in the
  binary; a working-directory file still wins, file by file. `gebweb build`
  embeds `config/` like `templates/` and `public/`, leaving out the secrets
  vault and key (`config/secrets.enc`, `config/secrets.key` and the
  `secrets` section's `file` and `keyFile`), which are only ever read from
  the working directory. It prints each file it leaves out and warns when a
  `resources:` entry embeds one. A `geblang build` embeds `config/` when
  `resources:` lists it.
- `GEBWEB_ENV=DEV` turned development mode on but looked for a
  `services_DEV.yaml` overlay, so `services_dev.yaml` was skipped. Overlay
  names, in the app and in `gebweb migrate`, now use the lower-cased value:
  `DEV` loads `services_dev.yaml` and `DEVELOPMENT` loads
  `services_development.yaml`. An upper-case overlay file name no longer loads.

## 1.13.0

### Added

- `gebweb.app()` loads `.env.local`, then `.env`, from the working directory
  before reading `config/services.yaml`; when `GEBWEB_ENV` is `test` it loads
  `.env.test` instead of `.env.local`. A file never replaces a variable the
  process already has. `gebweb.app(controllers, {"env": false})` opts out.
  A malformed line fails startup, naming the file and the line.
- `gebweb.app()` honours a `--dev` process argument before loading
  configuration, so the dev overlay applies without calling `cli.checkArgs`
  first.
- `%env()%` markers accept a type and a default: `%env(int:NAME)%`,
  `%env(bool:NAME)%`, `%env(decimal:NAME)%`, `%env(NAME:-default)%` and
  combinations such as `%env(int:WORKERS:-4)%`. A value that does not convert
  fails naming the variable and the type.
- A startup phase runs once per app in `gebweb.cli`, `gebweb.serve`,
  `gebweb.listen`, `cli.serve`, `TestClient` and the worker entry points
  (`workerCli`, `runWorker`, `runMessageWorker`, `tickScheduler`), before
  discovery. It opens the resources the configuration declares, so a bad
  setting fails before the app serves; a failure shuts the app down and
  rethrows. Route printing and entity-schema export skip it.
- Resources built from configuration are closed by `gebweb.shutdown` after
  the shutdown hooks, in reverse opening order. Resources registered by code
  are never closed by the framework.
- A `database` section in `config/services.yaml` builds the default
  connection (`url`, pool and SQLite options) and named ones under
  `connections`. `DATABASE_URL` and `DATABASE_<NAME>_URL` override their
  URLs, so an empty `database: {}` takes the default from `DATABASE_URL`;
  without the section the app creates no connection. Keys are validated when
  the file loads. A connection that fails to open names the connection and
  its URL with the password masked.
- The default connection injects as `db.Connection`; `@Connection("name")`
  injects a named one into a constructor parameter, and
  `gebweb.connection(app, name)` returns it.
- `gebweb.app(controllers, {"connections": {NAME: URL}})` replaces connection
  URLs for tests without touching the environment.
- `gebweb migrate` and `gebweb worker dlq` read the `database` section of
  `config/services.yaml` (with imports and the environment overlay, and
  `%env()%` markers) with the app's precedence, and take
  `--connection NAME` for a named connection.
- `useJobs`, `useScheduler`, `authFlows` and `useTransactions` take their
  connection from a `connection` option, as a `db.Connection` or the name of
  a declared connection, and otherwise use the default connection:
  `gebweb.useJobs(app)` needs no connection argument, and `authFlows` no
  longer requires `opts.connection`. The connection resolves at startup, so
  these calls may come before or after the `database` section or
  `registerInstance`; an unknown name or a missing default fails startup
  with a message naming it. `useScheduler` without a `connection` uses the
  job queue's connection when `useJobs` is configured.
- The auth flows create their missing tables on their connection at
  startup, leaving existing tables untouched; `gebweb.migrateAuthFlows(app,
  connection = "default")` does the same on demand.
- The `connection` option of the `database` session, feature-flag and lock
  store drivers accepts a declared connection name.
- Feature sections turn their feature on: a `session`, `features`, `locks`,
  `broadcast`, `jobs`, `scheduler`, `events`, `transactions`, `security`,
  `requestContext`, `admissionControl`, `maxBodyBytes`, `etag`,
  `serverTiming`, `i18n`, `health`, `metrics`, `ops`, `views`,
  `staticAssets`, `csrf`, `profilerBar`, `jwks`, `signedUrls` or `webhooks`
  section present in `config/services.yaml` (after imports and the
  environment overlay) enables the feature at startup as the bare `use*`
  call does. Its keys are the call's options. `enabled: false` in a section
  leaves the feature off unless code calls its `use*` function. Section keys
  are validated when the file loads; an unknown key or a value of the wrong
  type fails naming the file, section and key. A feature first used before
  startup (`registerJobHandlers`, `registerEventSubscribers`, `enqueue`,
  `publish`, `flags`, `locks`) applies its section then.
- The `health`, `ops`, `metrics` and `jwks` sections mount their routes when
  the configuration loads, so `gebweb routes` and the OpenAPI document list
  them without starting the app. A later `use*` call replaces those routes;
  none is listed twice.
- Middleware installed by a section runs ahead of all application
  middleware, in a fixed documented order: request context, server timing,
  security headers, ETag, session, i18n, tenant and the profiler bar.
- A `secrets` section (`file`, `keyFile`) attaches the encrypted-file secrets
  provider, so `%secret()%` markers resolve in every other section and in
  `parameters` with no `useSecrets` call; `useSecrets(app)` with no provider
  reads the section.
- A `logger` section sets the framework logger's lowest `level` and its
  `format` (`text` or `json`); `useLogger(app)` with no handle reads it.
- A `redis` section builds a shared Redis connection pool from `url`
  (`redis://[:password@]host[:port][/db]`, or `rediss://` for TLS), `poolSize`
  and `tls` (`true`, or `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`,
  `serverName` and `verify`), plus named clients under `clients`. `REDIS_URL` and `REDIS_<NAME>_URL` override their URLs.
  Redis-backed session, feature-flag and lock stores and the Redis broadcast
  backplane use the default client unless their section names another with
  `client`; their `address` and `pool` keys still work. Clients connect at
  startup and close at shutdown. `gebweb.redisClient(app, name)` returns a
  client's pool.
- `mailer`, `storage`, `cache`, `idempotency` and `llm` sections build the
  backends that `useMailer`, `useStorage`, `useCacheStore`,
  `useIdempotencyStore` and `useLlm` register; those calls without a
  backend read their section. The mailer takes `url` (`smtp://`, `smtps://`,
  `ses://REGION`, `log:`, `memory:`) or `driver` with its keys, plus `from`;
  storage takes `url` (`file:DIR`, `s3://BUCKET?region=&endpoint=`,
  `memory:`) or `driver` with its keys. `MAILER_URL` and `STORAGE_URL`
  override them. SMTP credentials in the URL are percent-decoded. SES and S3
  read `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`
  unless the section sets `accessKey` and `secretKey`; credentials in their
  URL are rejected. The cache section takes `driver` (`memory` or `redis`),
  `ttl`, `capacity` and `client`; the idempotency section `driver`
  (`memory`, `redis` or `database`), `client`, `connection`, `table` and
  `install`. Unknown schemes, keys and drivers fail when the file loads, and
  errors mask credentials.
- A `messaging` section declares named broker handles, each a queue or
  (`kind: topic`) a topic, from `url` (`amqp://`, `amqps://`, `stomp://`,
  `stomp+ssl://`, `kafka://B1,B2`) or `driver` with its keys (`rabbitmq`,
  `stomp`, `kafka`, `sqs`, `sns`). `MESSAGING_<NAME>_URL` overrides a handle's
  URL. A STOMP handle takes `tls` like a Redis client. SQS and SNS read
  `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` unless
  the handle sets `accessKey` and `secretKey` (and optionally `sessionToken`);
  SNS also takes `endpoint`. Handles open at
  startup and close at shutdown; `useMessageQueue` and `useMessageTopic`
  replace the section.
- `gebweb.databaseIdempotencyStore(conn, table, install)`: idempotency
  records in a database table, claimed atomically.
- `gebweb.mailer(app)` returns the mailer transport in use.
- `gebweb.memoryMailer(from)` and `gebweb.logMailer(from)` take a default
  sender.
- `gebweb.s3Storage` and `gebweb.sesMailer` accept `sessionToken` for
  temporary AWS credentials.
- The `llm` section takes `sessionToken`, and a `bedrock` provider without
  `accessKey` and `secretKey` reads them and `AWS_SESSION_TOKEN` from the
  environment.
- `gebweb.redisPool` takes `tls`, passed to each connection it opens. The
  `address` options of the Redis feature-flag and lock stores, the broadcast
  `redis` setting and `gebweb.redisBackplane` take `tls`, checked like the
  `redis` section's; the session section's Redis `address` takes `tls` and
  `timeoutMs`. `tls` beside a `client` or `pool` is an error.
- Hook sections name an imported class that DI builds at startup, so it can
  take repositories and connections in its constructor: `auth` (`user`,
  `authenticators`, and the `apiKey`, `jwt` and `session` schemes with a
  `resolver` or `loader` class and their options), `permissions`,
  `roleExtractor` and `userScope` (`extractor`), `tenant` (`resolver`,
  `required`), `docsAuth` (`guard`), `oidc` (`userResolver`, `stateSecret`,
  the redirect options and named `providers`: `google`, `github` or a
  generic provider), `auth_flows` (`provider`, `routes`) and `securitySchemes`
  (named definitions, at most one `default: true`). The `health` section
  takes `checks`, a list of probe classes. An unknown class, or one that
  does not implement the hook's interface, fails when the file loads, naming
  the section and key; a code `use*` call replaces its section.
- Hook interfaces `ApiKeyResolver`, `SessionUserLoader`, `JwtUserResolver`,
  `PermissionExtractor`, `RoleExtractor`, `UserScopeExtractor`,
  `TenantResolver`, `DocsGuard` and `OidcUserResolver`. `useApiKeyAuth`,
  `useSessionAuth`, `usePermissions`, `useRoleExtractor`, `useUserScope`,
  `useTenant`, `useDocsAuth`, `apiKeyAuthenticator`, `jwtAuthenticator` and
  `sessionAuthenticator` accept an instance in place of the callable, and
  `useOidc` an `OidcUserResolver` as `userResolver`.
- The `oidc` callback routes and the `auth_flows` account-flow routes mount
  when the configuration loads, so the route table lists them without
  starting the app.
- `gebweb doctor` warns about each configuration section that code
  overrides, naming the section, its file and the `use*` call (or the
  `db.Connection` registration for a `database` default). `--strict` makes
  the warnings fail the check.
- Discovery mounts loaded `@ApiResource` classes, as it mounts `@Controller`
  classes, when `gebweb.app()` is given no controller list: importing a
  resource's module is enough. Routes are listed by `gebweb routes`, the
  route table and the OpenAPI document without building the repository; a
  resource that is also listed or passed to `addControllers` mounts once,
  and an explicit list remains the complete set. Discovery caches written
  by earlier versions are rescanned.
- `gebweb.sessionStore(app)` returns the app's session store, the one
  `useSession` set or the `session` section builds (applying the section on
  first use), and constructors receive it through a `web.session.SessionStore`
  parameter. An app without a session store fails with an error saying so.
- Configured account flows join the app's authentication. An `auth_flows`
  section or a `gebweb.authFlows(app, provider)` call puts the flows'
  authenticator in the `auth` section's chain, after its listed
  `authenticators` and before `apiKey`, `jwt` and `session`; with no `auth`
  section and no code `useAuth` the flows alone authenticate, so `@Auth`,
  role and permission gates work from configuration alone. A `useAuth` chain
  that does not list `flows.authenticator()` gets it appended.

### Changed

- The routes of `useHealth`, `useOps`, `useMetrics` and `useJwks` appear in
  the route table and the OpenAPI document. Calling one of them again
  replaces its earlier routes; a path no longer served answers 404.
- `useJobs` and `useScheduler` create their tables at startup (or at the
  first enqueue or worker run, if that comes earlier) instead of in the call.
- `useScheduler` rejects the `conn` option; pass `connection` instead.
- `useTransactions(app)` with no connection available fails at startup
  instead of in the call.
- The `session`, `features`, `locks` and `broadcast` sections enable their
  feature at startup without a `use*` call; before, they only supplied
  defaults for the call.
- A `use*` call given options or a store uses only those and ignores its
  configuration section: `useBroadcast(app, opts)` no longer merges `opts`
  over the `broadcast` section key by key, `useFeatures` and `useLocks` with
  a store or options no longer take `cacheTtl` or `pollMs` from the section,
  and `useSession(app, null, opts)` builds its store from `opts` (which then
  need `driver`) instead of from the section.
- `useViews(app)` with no directory uses the `views` section's `dir`, else
  `templates` as before.
- `usePermissions`, `useRoleExtractor` and `useUserScope` attach to the
  authenticator at startup, so they may come before it; startup fails,
  naming them, when the app has no authenticator. Before, `usePermissions`
  without an authenticator was silently ignored and the other two threw in
  the call.

- An `auth_flows` section that names a `provider` configures the flows and
  mounts the account-flow routes (unless `routes: false`); before, the
  section only supplied defaults for `gebweb.authFlows`. A section without a
  provider fails startup when no `gebweb.authFlows(app, provider)` call
  configures the flows. Its keys are validated when the file loads.
- An `auth` section with a `user` and no scheme is valid when account flows
  are configured; without them it fails at startup instead of when the file
  loads. The `auth_flows` section now applies before the `auth` section.
- `gebweb.authFlows(app, provider, opts)` uses only `opts` and ignores the
  whole `auth_flows` section, including its provider and routes; before, the
  section's keys were defaults for `opts`. A bare `gebweb.authFlows(app)`
  reads the section.
- The OIDC callback routes of `useOidc` appear in the route table and the
  OpenAPI document; a later `useOidc` call replaces them.

- Registering `db.Connection` from code replaces the configured default
  connection; combining a `services` entry for `db.Connection` with a
  `database` section is a configuration error.
- The CLI's `.env` loading follows the app: `.env.test` replaces
  `.env.local` when `GEBWEB_ENV` is `test`, and a malformed line is an error
  naming the file and line instead of being skipped.
- Controller classes listed in `gebweb.app([...])` or `addControllers` are
  registered there and built at startup, like discovered controllers, and
  `gebweb.dispatcher` now starts the app. Route printing and entity-schema
  export construct none, and a constructor that throws fails startup instead
  of `gebweb.app`. `gebweb doctor` runs the startup phase, so it still reports
  controller and connection errors.
- `gebweb new` generates a configuration-driven project. `src/main.gb` only
  calls `gebweb.cli(application.build(), ...)`; the framework loads `.env`,
  opens and closes the database. `src/app.gb`'s `build(opts)` takes
  `gebweb.app` options instead of a connection. A new `config/services.yaml`
  enables `database`, `requestContext`, `security` and `health` (plus
  `session`, `csrf`, `views` and `staticAssets` for `--type app`) and carries
  commented examples. `.env` sets `DATABASE_URL` as a URL (`sqlite:./app.db`,
  `postgres://...`, `mysql://...`) with no `DB_DRIVER`, and a random
  `CSRF_SECRET` for `--type app`; a new `.env.test` names an `app_test`
  database; `.gitignore` adds `.env.local`. The generated tests build the app
  on an in-memory SQLite database through the `connections` option and shut
  it down in `tearDown`, with the framework logger at `warn`. The `/healthz` and `/readyz` endpoints replace the
  `useOps` call, so `/metrics` is no longer mounted by default.
- The tests that `gebweb generate test` and `gebweb generate resource` write
  build the app from the project's `src/app.gb` on an in-memory SQLite
  database through the `connections` option, add their controller or
  resource with `addControllers`, and shut the app down in `teardown`. They
  keep the project configuration without opening the development database;
  the resource test echoes the CSRF cookie in `X-CSRF-Token` for its writes.
  They need a `build(opts)` factory in `src/app.gb`, as `gebweb new` writes.
- `gebweb docker` in a project with `config/services.yaml` copies `config/`
  into the image and sets `DATABASE_URL` in `compose.yaml` to the database
  service (for SQLite, a file in the `/data` volume).

### Fixed

- Account flows join a request transaction on their connection. An `@Auth`
  route marked `@Transactional` no longer hangs on an in-memory SQLite
  database or fails with `database is locked` on a file one. Failed sign-in
  counts, issued and rotated tokens and spent two-factor codes are kept when
  the request rolls back; `invalidateSessions` and `unlock` roll back with it.
- A database session store set with `useSession` or a `session` section joins
  a request transaction on its connection. A `@Transactional` route that
  writes the session, for example with `redirectWithFlash`, no longer fails
  with `database is locked` on SQLite or hangs on in-memory SQLite. Session
  writes are kept when the request rolls back.
- A database idempotency store joins a request transaction on its connection.
  An `@Idempotent` `@Transactional` route no longer hangs on in-memory SQLite
  or fails with `database is locked`; a rolled-back request leaves no record,
  so a retry runs again.
- A database feature flag store joins a request transaction on its
  connection. Flag reads in a transactional route no longer hang on in-memory
  SQLite, and flag changes roll back with the request.
- A database lock store on SQLite joins a request transaction on its
  connection instead of hanging or failing with `database is locked`; leases
  are kept as the route left them when the request rolls back.
- A `web.cache` database store given to `useCacheStore` joins a request
  transaction on its connection, so a cached `@Transactional` route no longer
  hangs or fails with `database is locked` on SQLite.
- An unterminated `%` marker error masks the password of the URL it shows.
- `gebweb.redisPool` rejects a `poolSize` below 1 instead of blocking on
  first use.
- The mail and webhook delivery job handlers are registered when `useJobs`
  comes after `useMailer` or `useWebhooks`; before, mail queued in that
  order was never delivered.
- An OIDC callback saves the sign-in through the session store the app has
  when the callback runs, so `useSession` after `useOidc` works.
- `useViews` after `useStaticAssets` keeps the `asset()` template helper.
- `gebweb worker dlq` without `--entry` accepts a raw connection string in
  `DATABASE_URL` with `DB_DRIVER`, like `gebweb migrate`.
- The CLI accepts `DB_DRIVER=postgresql`.
- `useHealth`, `useOps` and the `health` section run `@HealthCheck` methods a
  probe class inherits; before, only the class's own methods were probes.
- `registerEventSubscribers` and event discovery register `@On` methods a
  subscriber class inherits.
- `registerPolicies` and policy discovery register `@Policy` methods a policy
  class inherits.
- `useSession` accepts a load/save store whose `load` or `save` is inherited
  from a parent class.
- A cache store whose `supportsTags` is inherited from a parent class gets
  distributed tag invalidation; before, tags stayed process-local.
- The OpenAPI document leaves out handler parameters the framework supplies
  (the request, the raw request dict, uploads, locale, translator, tenant and
  the user); a handler taking `gebweb.Request` with other parameters listed it
  as a required `request` query parameter with a missing schema.
- The OpenAPI document gives each use of a generic class its own schema with
  the type arguments filled in, such as `CursorPage_Task` for
  `CursorPage<Task>`, including nested and optional arguments and generic
  fields a subclass inherits; before, one schema referred to a missing `T`.
- Enum fields and parameters work end to end: responses (including
  `list<Enum>` fields) encode them as the JSON module does, a backed enum as
  its value and a plain enum as its case name; path, query, header and form
  values bind to enum parameters and fields, with a 400 naming the allowed
  values; the OpenAPI document describes them as
  `{"type": "integer"|"string", "enum": [...]}` instead of a missing `$ref`. An
  enum with a case that carries data fails the OpenAPI build with an error.
- Configured features work before the app starts, as jobs, mail and storage
  already did: `gebweb.view` (and so a template `Mailable` sent with
  `gebweb.send`), `gebweb.t`, `subscribeWebhook`, `unsubscribeWebhook`,
  `dispatchWebhook`, `signedUrl`, `broadcastHub`, `database`,
  `authenticate`, `oidcLoginUrl` and `sessionCookieOptions` apply their
  `views`, `i18n`, `webhooks`, `signedUrls`, `broadcast`, `transactions`,
  `auth`, `oidc` or `session` section on first use. Before, they acted as if
  the section were absent; `database` could bind transactions to the default
  connection instead of the configured one. A section applies once, also when
  first used from concurrent tasks, and a `use*` call still wins.
- `gebweb.authFlows(app, provider)` takes its secret from a configured `csrf`
  section before startup, as it does from `useCsrf`.
- A bare `gebweb.useEvents(app)` no longer makes `gebweb doctor` report the
  `events` section as overridden.
- An empty, comment-only or whitespace-only `config/services.yaml`, overlay
  or imported file loads as an empty mapping in the app and in `gebweb
  migrate`; before, the app failed with `cannot cast null to dict`. A list or
  scalar at the top level fails with a message naming the file.
- `gebweb migrate` masks the database password when opening or pinging the
  database fails, including in errors the driver echoes back.

### Documentation

- Two tutorials replace the bookmarks chapter: an event-booking site
  (server-rendered pages, account flows, a transactional capacity rule, mail)
  and a team task board (a JSON API with JWT sign-in, per-team authorization
  policies, cursor pagination, OpenAPI, a reminder job and a TypeScript page).
  The old bookmarks URL redirects to the first. Every example in both runs on
  the VM and the evaluator as part of the test suite.
- Manual examples marked as `.ts`, `.tsx`, `.js` or `.jsx` files are bundled
  with esbuild when the manual is tested.
- The feature chapters lead with the `config/services.yaml` section and show
  the `use*` call as the code alternative, noting that a call wins over the
  section and that `gebweb doctor` reports the overridden section; runnable
  examples now build their database, jobs, locks, events, storage, mail,
  sessions, CSRF, assets, security headers, signed URLs, i18n, webhooks,
  tenancy and account flows from configuration.
- Corrected: the scheduler takes a `connection` option (not `conn`), the S3
  storage factory and section and the SES mailer take `sessionToken`, and OIDC
  callbacks use the session store registered when the callback runs.

## 1.12.1

Requires Geblang 1.49.0 or later.

### Added

- `gebweb.useSignedUrls` accepts a `clock` option, a callable returning Unix
  milliseconds, so tests can check link expiry at exact times.
- `@SerializedName` and inherited `@NamingStrategy("snake_case")` apply public
  field names to JSON input, output, validation errors and OpenAPI schemas.
- `@WriteGroups` on controllers and handlers restricts typed input before
  conversion and validation. Explicit write policies block untagged fields;
  resource write groups and partial updates share the same contract. Nested
  objects and `dict<string, T>` values are filtered too, and updates merge
  nested objects so fields outside the write context keep their values.
- TestClient supports opt-in native cookie jars, form submission and bounded
  same-origin redirect following.
- `gebweb doctor` checks project configuration and startup routes, with
  `--static` for checks that do not execute application setup.

### Changed

- `gebweb migrate` reads `DATABASE_URL` with the same URL rules as Geblang's
  `db.connect(url)`: `mysql://` URLs get `parseTime=true` unless they set it,
  SQLite options in a `sqlite:` URL (`foreignKeys`, `wal`, `busyTimeoutMs`,
  `synchronous`, ...) are validated and applied, a SQLite file gets the app's
  WAL and busy-timeout defaults, a `sqlite:` path names the file literally
  (`sqlite:////abs/app.db` is absolute), pool options are validated, unknown
  `sqlite:` parameters are rejected, and errors mask the password.
- A request body that leaves out a field that is neither nullable nor
  defaulted is a 422 validation failure with code `required` and the field's
  wire path, reported together with the body's `@Assert` failures, for JSON
  and form bodies. Body fields filled from the path or the signed-in user must
  be declared `?T` or given a default.
- New apps use a shared app factory, discovered controllers, typed SQL
  repositories, validated create input and a reversible initial migration.
  Generated components explain how to import them into the app.
- Migration commands load `.env.local` and `.env` consistently with generated
  apps, preserving process environment values and supporting driver DSNs.
- Development mode watches new directories, configuration, templates and
  assets, rebuilding assets before restarting the application. The configured
  `assets.outDir` is not watched.
- A class-level `@Groups` on a request body class now selects its write
  context: untagged fields of that class are no longer bound from input. Use
  `@WriteGroups` to make the intent explicit, or tag the fields.
- Unknown YAML configuration sections fail with an actionable error.

- With a `db.Connection` registered (`gebweb.registerInstance` or
  `config/services.yaml`), transactions are set up on first use:
  `@Transactional` routes and resources, injected `gebweb.Database`,
  `TestClient(app, {"transaction": true})`, seeders and search reindexing
  work without `gebweb.useTransactions`. Call `useTransactions` to choose
  another connection or for `all`, `methods`, `timeoutMs` and `isolation`.
- A constructor parameter typed `gebweb.SqlRepository<Entity>` resolves to the
  app's shared repository for that `@Entity` class without
  `gebweb.useRepository`. A name matching no entity, or entities in two
  modules, fails with an error naming the problem.
- Injected `gebweb.Database` and `SqlRepository<Entity>` always join the
  request transaction; without `useTransactions` they used to run on the bare
  connection and commit each statement.
- Seeders and search reindexing run in one transaction whenever a connection
  is registered, not only after `useTransactions`.

### Fixed

- `gebweb migrate` decodes percent-encoded user names and passwords in
  `mysql://` URLs.
- A request cancelled while it holds a pooled Redis connection returns the
  connection to the pool instead of losing it; a cancelled request waiting
  for a connection still takes none.

- Generated in-memory resources use shared Store storage and reserved
  monotonic identities, preserving existing records after deletion and creation.

- Failed CLI startup drains listeners already opened and runs registered
  shutdown hooks before rethrowing the startup error, including discovery
  failures and TLS bind failures after an HTTP sidecar starts.

### Documentation

- Deployment now explains application arguments, startup registration and
  resource ownership with complete entry points.
- The manual follows an application learning path: first route, typed input,
  shared construction, persistence, browser/API workflows, tests and deployment.
  Serialization documents read/write contexts, aliases and partial updates;
  forms use browser helpers and messaging introduces the production flow first.

## 1.12.0

Requires Geblang 1.48.0 or later.

### Added

- New WAF option `ruleSets` adds named custom signature sets (regex lists).
  They are scanned in the same single pass as the built-in sets, over the same
  targets with the same decoding, are selected by `rules`, are scoped by
  `exclusions` and are reported under their own name. A name collision or an
  invalid pattern raises `ValueError` at construction.
- New WAF option `customChecks` adds named check callables that run after the
  signatures and report hits under their own name. A check that throws or
  returns an unsupported value fails closed: it is logged and treated as a
  match with target `checkError`, which does not count toward a ban. A check
  can be exempted per path by naming it in a paths-only `exclusions` entry.
- WAF `rules` can now list custom sets and checks; when `rules` is omitted,
  every built-in and declared custom set and check is active. An unknown name
  in `rules` now raises `ValueError` instead of being silently ignored.
- New `useOidc` option `publicBaseUrl` builds the provider `redirect_uri` from
  a fixed origin instead of the request Host. A successful OIDC sign-in now
  uses the session cookie defaults and rotates the CSRF nonce.
- For your own login handlers, the docs now recommend
  `session.regenerate(store, response, data, gebweb.sessionCookieOptions(app,
  request), request)`, and `store.clear(response, request)` for logout. A
  plain `store.save` keeps the existing id.
- Request-scoped transactions: `gebweb.useTransactions(app, conn, opts)` and
  `@Transactional` on a controller method or class (also `@ApiResource`
  classes) run each request in one database transaction, committing below
  status 400 and rolling back on a 4xx or 5xx response or an exception;
  `{"all": true}` (optionally with `methods`) covers every routed request
  including middleware.
- `gebweb.Database` (injectable, or `gebweb.database(app)`) runs statements in
  the current request transaction, and `gebweb.currentTransaction(app)`
  returns it; class and method decorators share one transaction.
- `gebweb.enqueue` (and so queued mail and outbound webhooks) writes the job
  in the request transaction when the job queue uses the same connection, so a
  rolled-back request leaves no job; `gebweb.enqueueIn(app, tx, name, payload,
  opts)` enqueues in an explicit transaction.
- `TestClient(app, {"transaction": true})` runs a test's requests in one
  transaction, each request in a savepoint, and `client.rollback()` discards
  everything the test wrote.
- Signed URLs: `gebweb.signedUrl(app, routeOrPath, params, ttlSeconds, opts)`
  builds expiring HMAC-SHA256 links over the path, sorted query and expiry;
  `@ValidSignature`, `gebweb.verifySignedUrl` and
  `gebweb.requireValidSignature` reject missing, tampered, expired or
  unknown-key links with 403. A link stays valid for at least `ttlSeconds`.
- `gebweb.useSignedUrls(app, {keys, publicBaseUrl})` configures signing keys
  (the first signs, all verify, for rotation) and absolute links; without keys
  a key derived from the CSRF secret is used, and the OIDC `publicBaseUrl` is
  reused by default.
- `gebweb.useSession(app)` with no store builds one from the `session:`
  section of `services.yaml` (`driver: file|memory|redis|database|cookie` plus
  driver options and `cookie` attributes); `gebweb.sessionStoreFromConfig(app,
  config)` builds a store from a dictionary, resolving `@service-id`
  connections and clients.
- New manual chapters: Request transactions (06c), Session stores (24a) and
  Signed URLs (27b).
- Entities: `@Entity("table")`, `@Id`, `@Column("name", insertable:,
  updatable:)` and `@Transient` describe a table-backed class;
  `gebweb.entityInfo(Entity)` returns its metadata.
- `gebweb.SqlRepository<T>`: `find`, `findAll`, `findBy`/`findOneBy` (dict
  criteria or query builder), `count`, `exists`, `save` (insert or update,
  fills generated ids), `insert`, `update`, `delete`, `deleteBy`, offset
  `list(Page)` and keyset `listByCursor(Cursor)`, plus `query`/`queryOne` to
  map custom SQL. Rows are read with the `db` row mapper.
- Relations load explicitly with `loadMany(parents, field, Child, foreignKey)`
  and `loadOne(items, field, Related, foreignKey)`, one query per relation
  instead of one per row.
- SqlRepository statements run through `gebweb.Database`, so they join
  `@Transactional` requests and `TestClient` test transactions. SQLite,
  PostgreSQL (RETURNING) and MySQL (backtick quoting, last insert id) are
  supported.
- `gebweb.useRepository(app, Entity)` and `gebweb.repositoryFor(app, Entity)`;
  constructors can ask for `gebweb.SqlRepository<Entity>`.
- `@ApiResource` classes can return `gebweb.SqlRepository` from
  `repositoryClass()` and get generated CRUD, sorting, filtering and paging
  with no repository class. Unknown sort or filter fields are a 400.
- `gebweb generate repository Name` now writes `src/name_repository.gb`
  (snake_case) with an `@Entity` class and a `SqlRepository` subclass.
- New manual chapter: Entities and repositories (06d). The getting-started,
  repositories and agent-guide examples now map rows with `mapTo`.
- `gebweb migrate diff`: compares `@Entity` classes with the live SQLite,
  PostgreSQL or MySQL schema and writes a new migration with `CREATE TABLE`
  and `ADD COLUMN` statements. Drops, type changes and nullability changes are
  written commented out for review. It never applies the migration, and prints
  `no changes` when the schema already matches.
- `@Column(length:, precision:, scale:, sqlType:)` to choose the column type
  that `migrate diff` generates.
- `gebweb.Factory<T>` for building and persisting entities, with definitions,
  named states, sequences, per-call overrides, related factories that fill
  foreign keys, and a seeded random generator per factory.
  `gebweb.factory(app, Entity)` builds a factory on the app's repository.
- `gebweb.Seeder`, `gebweb.seed(app, classes, only)` and the `gebweb db seed
  [--class Name]` command. Seeders run in `order()` and then class name,
  inside one transaction that is rolled back if any seeder fails.
- Factories and seeders join `TestClient(app, {"transaction": true})` test
  transactions, so `client.rollback()` discards their rows.
- `gebweb.entityClasses()` and `gebweb.entitySchema()`.
- Full-text search: `@Searchable("field", ..., weights:, language:,
  tokenizer:)` on an entity, and `SqlRepository.search(text, opts)` and
  `searchCount` rank matches by relevance, with `limit`, `offset` or `page`,
  `where` criteria and prefix matching. User text is reduced to plain words,
  so it cannot cause FTS syntax errors; `{"mode": "raw"}` is explicit.
  SQLite uses an external-content FTS5 table kept in sync by triggers, and
  PostgreSQL a generated `tsvector` column with a GIN index. MySQL raises a
  clear error. `gebweb migrate diff` writes and reverses the index, and
  `gebweb search reindex [Entity]` rebuilds it. New manual chapter: Full-text
  search (06f).
- Added HTMX request predicates on `gebweb.Request`: `isHtmx()`,
  `isBoosted()`, `isHistoryRestore()`, `htmxTarget()`, `htmxTrigger()`,
  `htmxTriggerName()` and `htmxCurrentUrl()`.
- A route whose handler reads an htmx request header through these predicates
  now adds that header to the response's `Vary` header, including cached and
  idempotent-replayed responses.
- Added htmx response helpers on `gebweb.Controller` and the facade:
  `htmxTrigger` (with JSON detail merged across calls),
  `htmxTriggerAfterSettle`, `htmxTriggerAfterSwap`, `htmxRedirect`,
  `htmxLocation`, `htmxRefresh`, `htmxRetarget`, `htmxReswap`, `htmxReselect`,
  `htmxPushUrl` and `htmxReplaceUrl`. They accept an `http.Response`, a
  response dict, or null for an empty 200 response.
- `this.partial(request, name, ctx, oob: [...])` appends out-of-band
  fragments; each entry is a template name or a `{"template", "context"}`
  dict.
- Added `TestResponse.assertMatchesSchema()`, which checks the declared
  status, content type and JSON body (including Problem Details errors)
  against the app's generated OpenAPI document. Failures name the route, the
  status and the JSON path.
- Added `TestClient(app, {"validateSchemas": true})` to check every documented
  response automatically.
- Added `TestResponse.header(name)` for case-insensitive response header
  lookup.
- Feature flags: `@Feature("name")` on a route, controller or `@ApiResource`
  class answers 404 while the flag is off, exactly like an unknown path and
  before authentication.
- `gebweb.useFeatures(app)` and `gebweb.flags(app)`: `enabled(name, user,
  context)` and `enabledFor(request, name)` check flags with sticky percentage
  rollout hashed on the flag name and user id, plus user, tenant and role
  allow-lists.
- Flags are defined in the `features:` section of services.yaml by default, or
  in the new `DatabaseFlagStore` and `RedisFlagStore`, behind the
  `gebweb.FlagStore` interface. Definitions are cached in-process for
  `cacheTtl` seconds and checked when set.
- `GEBWEB_FEATURE_<NAME>=on|off` overrides a flag on one instance.
- Templates get a `feature("name")` helper once `useFeatures` is called.
- Distributed locks: `gebweb.useLocks(app)` and
  `gebweb.locks(app).acquire(key, ttlSeconds)` return an owner-token `Lock`
  with `release()` and `extend(ttl)`. `withLock(key, ttl, fn, waitSeconds)`
  runs a callback under the lock and throws `gebweb.LockUnavailableError` if
  it stays held.
- Lock stores: `DatabaseLockStore` (table `gebweb_locks` on SQLite, PostgreSQL
  and MySQL), `RedisLockStore` (SET NX PX with token-checked release and
  extend) and `MemoryLockStore`, selected from the `locks:` configuration
  section.
- `@Scheduled(..., withoutOverlapping: true, lockTtl: N)` skips a run while an
  earlier run of the same task still holds its lock on any instance, in both
  direct and queued scheduling.
- New manual chapters: Feature flags (31a) and Distributed locks (18a).
- Cross-instance broadcasting: a `Hub` can publish through a backplane so the
  hubs of every app instance deliver its messages. `gebweb.memoryBackplane()`
  covers hubs in one process; `gebweb.messagingBackplane(topic)` runs over a
  `messaging` topic (RabbitMQ, STOMP, Kafka, SNS). Local-only is still the
  default.
- `gebweb.newHub` accepts `backplane`, `channel` and `instanceId`. A hub drops
  backplane messages carrying its own instance id, and remote messages use the
  same bounded per-subscriber queues. `hub.withChannel(name)` creates room
  hubs that share the backplane. `hub.close()` also stops receiving from the
  backplane.
- `gebweb.useBroadcast(app, opts)` registers the shared `Hub`, configured by a
  new `broadcast:` section in services.yaml. `gebweb.broadcastHub(app)`
  returns it. Implement `gebweb.Backplane` for a custom transport.
- Resilient outbound HTTP clients: `gebweb.registerHttpClient(app, name,
  opts)`, `gebweb.httpClient(app, name)` and `gebweb.newHttpClient(name,
  opts)`, plus an `httpClients:` section in services.yaml. Each client is
  registered as the service `httpClient.<name>` and supports a base URL, a
  timeout, default headers and bearer/basic/header auth.
- HTTP client retries use exponential backoff with jitter for idempotent
  methods only, unless a request sets `idempotent: true`, and honour `Retry-
  After`. Each client has a circuit breaker (`gebweb.CircuitOpenError`) and an
  optional bulkhead (`gebweb.BulkheadFullError`) that rejects or waits.
- HTTP clients report each attempt to an `onEvent` hook and log through the
  app logger. With `useMetrics`, `/metrics` adds
  `gebweb_http_client_requests_total`, `gebweb_http_client_retries_total` and
  a request duration summary.
- OIDC provider calls (token exchange, key-set fetch, GitHub profile) now go
  through a per-provider HTTP client. Pass `httpClient` to `oidcGoogle`,
  `oidcGithub` or `oidcGeneric` to supply your own. The token exchange is
  never retried.
- Webhook delivery now goes through an HTTP client that never retries, so the
  job queue's retry remains the only retry. `useWebhooks` accepts
  `httpClient`: a client or the name of a registered one.
- `gebweb generate` has new kinds: `entity`, `migration`, `test`, `job`,
  `listener`, `scheduled`, `message`, `middleware`, `plugin`, `mail`, `seeder`
  and `factory`. Each one writes a module that passes `geblang check
  --strict`; tagged handlers are picked up by `gebweb.discover`.
- `gebweb generate migration <Name>` writes the same timestamped up/down file
  as `gebweb migrate create`.
- `gebweb generate test <Name>` writes a `TestClient` test for the controller
  from `gebweb generate controller <Name>`.
- `gebweb generate mail <Name>` writes a `Mailable` subclass and its
  `templates/emails/<name>.html` template.
- New Redis broadcast backplane: `gebweb.redisBackplane(opts)` carries hub
  messages between instances over Redis pub/sub. It publishes through a Redis
  pool, listens on a dedicated connection that resubscribes after a failure,
  and reports its state with `isListening()`.
- `useBroadcast` accepts `backplane: redis` with a `redis` setting: a
  host:port address, backplane options (address, password, db, poolSize, pool,
  channel, restartDelayMs), or `@service-id` of a `gebweb.redisPool`. A Redis
  backplane built by `useBroadcast` is closed on shutdown.
- Named HTTP clients accept connectTimeoutMs and readTimeoutMs, per client
  (options or services.yaml httpClients entries) and per request; a timeout
  raises TimeoutError naming the limit and counts as a failed attempt for
  retries and the circuit breaker.

- Account flows over an application `gebweb.UserProvider`:
  `gebweb.authFlows(app, provider, opts)` provides email verification by
  signed link, single-use expiring password reset that ends every session,
  rotating remember-me tokens with theft detection, TOTP two-factor sign-in
  (RFC 6238) with hashed single-use recovery codes, and lockout after repeated
  failures per account and per client address. `flows.authenticator()` plugs
  into `useAuth`.
- `gebweb.useAuthFlows(app, opts)` mounts `/auth/...` routes that answer JSON
  or HTML forms with CSRF, with replaceable page templates and mail views.
- `@RequiresVerified` admits only users with a verified email address.
- `gebweb.migrateAuthFlows(conn)` and `gebweb migrate create NAME
  --auth-flows` create the `gebweb_auth_*` tables; an `auth_flows:`
  configuration section supplies option defaults.
- `gebweb.totpCode` and `gebweb.totpUri`.
- `Mailable.html()` supplies the body when `template()` is empty.

### Changed

- The WAF now runs protocol checks by default, each reported under its own
  rule name: `nullByte` (NUL or `%00` in the path, query or a header value),
  `pathTraversal` (double-encoded or backslash `..` segments in the path,
  which was not inspected before), `invalidEncoding` (malformed percent
  escapes or invalid UTF-8 in the path or query), `methodOverride`
  (`X-HTTP-Method-Override`, `X-HTTP-Method` or `X-Method-Override` present),
  `headerCount` (more than 100 headers) and `headerSize` (a header value over
  16384 bytes). They run after the deny-IP, method and blocked-header checks
  and before the body-size check and signatures. Requests that used to pass
  can now get 403; tune or disable each check with the new `protocol` option,
  e.g. `{"protocol": {"methodOverride": false, "headerSize": 32768}}`.
- The WAF chapter now documents every check: the full order, each request
  constraint, each protocol check and its default, and every built-in
  signature pattern, written exactly.
- when validation fails for an HTML form, submitted values are kept for
  redisplay only if the visitor already has a session. An anonymous submission
  still gets the redirect and error messages but not its typed values. Stored
  old input never includes password-like fields (password, passwd, secret,
  token, csrf, cvv, cvc, pin), drops fields over 1 KiB and is capped at 8 KiB.
  New `forms.oldInputFields`.
- framework-issued session cookies are HttpOnly and SameSite=Lax, and Secure
  when the request is HTTPS (honouring `trustedProxies`). Override them with
  `gebweb.useSession(app, store, {"cookie": {...}})`; `useSessionAuth` takes
  the same options. New `gebweb.sessionCookieOptions(app, request)` gives
  login handlers the same attributes.
- CSRF tokens are bound to the session (a hash of the session id), expire
  after `ttlSeconds` (default 7200) and get a new nonce on sign-in and
  sign-out. Tokens already rendered into a page stay valid when only the
  session id rotates. Over HTTPS the cookie is named `__Host-geb_csrf` and is
  Secure; plain HTTP uses `geb_csrf`. Tokens issued by earlier versions are
  refused; loading any page issues a new one.
- `abuseGuard` bans after 3 probes within a new `windowSeconds` window
  (default 600) instead of after one probe. Requests marked cross-site
  (`Sec-Fetch-Site: cross-site`) or as subresource loads (`Sec-Fetch-Dest`
  image, script, style, font, audio, video, track or embed) never count.
- `/openapi.json` and `/docs` mount only when `GEBWEB_ENV` is `dev` or `test`,
  `GEBWEB_DOCS` is on, or the app passes `{"docs": true}`. An unset
  `GEBWEB_ENV` no longer exposes them. The SwaggerUI CDN tags now carry
  Subresource Integrity hashes.
- `gebweb.jwtVerify` and `gebweb.jwt.verify` reject tokens without `exp`
  unless called with `{"requireExp": false}`. A token issued with a TTL of 0
  has no `exp`.
- The `json` view filter writes double quotes inside strings as `"`. Inside an
  HTML attribute, use `{{ value | json | e }}`. The `e`/`escape` filter no
  longer escapes its output twice.
- The broadcast `Hub` gives each subscriber a bounded send queue (64 messages;
  `gebweb.newHub({"queueSize": n})`, where 0 sends directly). A subscriber
  that falls behind is dropped and its connection closed. `broadcast` now only
  queues; `leave` and the new `hub.close()` wait for delivery. The subscriber
  list snapshot is a copy.
- Static assets never index or serve dotfiles or dot-directories (`.env`,
  `.git/`, nested `.hidden`, or a symlink to one) in any mode.
- Request bodies now have 15 seconds by default to arrive (inherited from the
  engine's lower `readBodyTimeoutMs` default); raise `readBodyTimeoutMs` in
  `opts.server` for large uploads over slow links.
- Flash messages and form state no longer change the session id. The store
  overwrites the session in place, so a second tab or a slow background
  request with the same cookie keeps its session, and CSRF tokens rendered
  into pages stay valid.
- OIDC sign-in now saves the session under a new id and deletes the pre-login
  session record. CSRF tokens are re-bound to the new id with a fresh nonce.
- `gebweb dev` runs the app with `GEBWEB_ENV=dev` unless `GEBWEB_ENV` is
  already set, so `/openapi.json`, `/docs`, development error pages and the
  request log work locally. Apps not started through `gebweb dev` still
  default to production. The start line shows the environment in use.
- `gebweb.useSession` now validates its store: a `web.session.SessionStore`,
  or a legacy store with `load` and `save`, is accepted and anything else is
  rejected with an error naming what is missing.
- Security: Gebweb now rotates the session id automatically when a response
  saves the session under the request's id but the signed-in identity changed
  (sign-in, sign-out by removing the user, or switching user). It moves the
  data to a new id, deletes the old record, keeps the cookie attributes the
  handler set and rotates the CSRF nonce, as `session.regenerate` does.
  Existing login handlers that call a plain `store.save(...)` are protected
  without changes. Saves that do not change identity (cart, flash messages,
  form state) keep the id, so parallel requests are not affected.
- Identity keys default to `user`, `id`, `userId`, `user_id` and `sub`. Set
  your own with `gebweb.useSession(app, store, {"identityKeys": [...]})`, the
  same option on `useSessionAuth`, or `identityKeys` in the `session:`
  configuration section; `[]` turns the check off.
- Custom session stores need `regenerate`, or `clear` plus a `save` that
  issues a new id, to be rotated automatically; a store with only
  `load`/`save` keeps its id and Gebweb logs a warning.
- `gebweb.Database(conn)` no longer needs a transaction context; one built
  this way joins no transaction.

- `TestResponse.assertStatus` throws `AssertionError` instead of
  `RuntimeError`, matching the test assertions, so a `catch (RuntimeError e)`
  around it no longer hides a failing status check.
- `gebweb.compress` now adds `Accept-Encoding` to an existing `Vary` header
  instead of replacing it.
- `gebweb generate` rejects names that are not PascalCase, and writes nothing
  when any target file already exists.
- `gebweb generate controller` writes `src/<snake_name>_controller.gb` with a
  module declaration and an exported class.
- `TestResponse.headers` names each header the way a real HTTP client receives
  it (`Etag`, `Www-Authenticate`, `X-Request-Id`), whatever casing the app set
  it with, and holds one entry per header. Look headers up with `header(name)`
  to ignore casing.

### Fixed

- Docs: the configuration, best-practices, bookmarks tutorial and agent guide
  pages say that `dotenv.loadAndApply` keeps environment variables that are
  already set, so load the most specific `.env` file first.
- The form-rehydration redirect and `Controller.back` follow `Referer` only
  when it is a local path or has the request's own origin; anything else falls
  back to a local path. Open redirects are closed.
- Registering `useSession` (or any after-middleware) no longer breaks
  `@WebSocket` routes or `gebweb.stream` responses; their headers are kept
  with the upgrade or stream.
- `basicAuthGuard` and `bearerTokenGuard` compare credentials in constant
  time, and malformed Basic credentials get a 401 instead of a 500.
- The `gebweb.uploads` module documentation now saves uploads under a
  server-generated name instead of the client-supplied filename.
- Route and other metadata decorators such as `@Post` no longer fail on the VM
  when the app defines a module-level function with the same name in lowercase
  (for example `post`).
- `abuseGuard` windows and bans, the `waf` `ban` option, `rateLimit` and
  `@RateLimit` refills, the in-memory idempotency store's TTL and the metrics
  request durations are timed on the monotonic clock, so a system clock
  adjustment (NTP, VM time sync) no longer lengthens or shortens a ban, a
  probe window, a refill or a TTL.
- `redisRateLimit` times refills with the Redis server's clock instead of each
  instance's wall clock, so instances whose clocks disagree or step no longer
  corrupt a shared bucket.
- `gebweb generate resource` with a multi-word name produced files that failed
  `geblang check`; it now uses snake_case file and module names.
- With the engine's per-command Redis deadlines, the Redis connection pool,
  Redis cache store and Redis rate limiter keep working after connections sit
  idle for more than 5 seconds.
- `i18n.formatDate` with the `"long"` style no longer throws `TypeError` for a
  month outside 1 to 12; it prints the month number instead of a name.

## 1.11.2

Requires Geblang 1.47.0 or later.

### Fixed

- A template call whose name is a filter, built in or added with
  `addFilter`, always runs the filter. A context callable with the same
  name, such as `upper` or `date`, previously replaced the filter's call
  form. Context helpers with other names are unchanged.
- A worker's scheduler tick runs the scheduled tasks; it previously failed with
  `unknown method CallbackScheduler.callback` whenever `workerCli` started a
  scheduler.
- The streaming example in `examples/responses.gb` pauses with
  `time.sleep(1000)`; it passed `1.0`, which `time.sleep` rejects.
- With Geblang 1.47.1, a request whose path exists only for other methods
  answers `405 Method Not Allowed` with an `Allow` header instead of `404`
  (including `HEAD` on a POST-only route, a plain `OPTIONS`, and methods a
  resource's `operations` list excludes), and a fixed route segment beats a
  `:parameter` regardless of registration order.
- With Geblang 1.47.1, JSON responses write a dict's keys in the order the
  handler built it instead of alphabetically.
- With Geblang 1.47.1, reflection reports built-in classes such as
  `http.Response` instead of `null`. OpenAPI generation, user-parameter
  detection, validation and dependency injection skip them as before, so
  specs are unchanged; a handler returning any built-in class now documents
  a `200` with no schema rather than guessing one from the type name.
- `gebweb.smtpMailer` forwards a `requireTLS` option. With Geblang 1.47.1,
  SMTP delivery to a non-loopback host fails rather than falling back to
  plain text when the server offers no STARTTLS; pass `"requireTLS": false`
  for a plain-text relay.
- `jwt.verifyAt` passes its clock to the engine's token check, so a token
  verified against an explicit time is judged at that time rather than the
  system clock (needed with Geblang 1.47.1, which checks `exp` and `nbf` in
  `crypt.jwtVerify`).

## 1.11.1

Requires Geblang 1.47.0 or later.

### Added

- `@Route` accepts a list of methods, `@Route(["GET", "POST"], "/search")`,
  registering one route and one OpenAPI operation per method. Stacking route
  decorators on one handler is supported the same way.

### Changed

- `gebweb.Controller`, `Plugin`, `Event`, `Job`, `Locale`, `Translator`,
  `Tenant`, `ProbeResult`, `Mailable`, `Query`, `Where`, `OrderBy`, `Hub`,
  `View` and `ViewEngine` are now aliases of the framework's own classes
  instead of empty subclasses. A handler parameter typed `gebweb.Event`,
  `gebweb.Locale` or `gebweb.ProbeResult` receives the object the framework
  creates under Geblang 1.47.0's module-exact type checks; constructing and
  extending them works as before.

### Security

- Fingerprinted assets enforce the configured root during indexing and
  delivery, including symlinks retargeted after setup. They could previously
  expose files outside the public directory. Production URL lookups no longer
  extend the setup-time manifest with new files or traversal names.

- `gebweb.useDocsAuth` now protects `/docs`, `/openapi.json` and the bundled
  SwaggerUI assets. The guard was captured when `gebweb.app()` mounted the
  routes, before `useDocsAuth` could be called, so the docs stayed public.
- The `json` view filter escapes `<`, `>`, `&`, `'` and the U+2028/U+2029
  line separators. Its output was marked safe without escaping, so a value
  containing `</script>` could end a `<script>` block and inject markup. The
  data parses back unchanged.

### Fixed

- `gebweb.cli` discovers decorated controllers and services before serving,
  just like `listen` and `TestClient`. Discovery-only applications previously
  returned 404 under normal CLI serving despite showing routes correctly.
  Help and argument errors still exit before discovered services are built.

- Outbound webhook delivery converts its timestamp to a string before sending
  and declares its successful return as `http.Response`. Deliveries previously
  failed before reaching the receiver.

- OIDC login and token exchange use the engine-resolved request origin,
  preserving HTTPS and trusted proxy host metadata. Raw forwarding headers
  can no longer override the callback scheme outside the proxy trust policy.

- GitHub sign-in converts numeric profile IDs to string subjects explicitly.
  Valid profiles previously failed before the user resolver/session save;
  missing or malformed IDs are rejected instead of becoming identities.

- Templates call named helpers supplied in view context, fixing the
  request-bound i18n `t(key, args)` helper. Returned text remains escaped,
  including translation placeholders, across cached templates and includes.

- Response cache keys include the negotiated locale. Locale-prefixed paths
  are rewritten before routing, so requests for different languages could
  previously share a response; cookie/header negotiation was affected too.
  Tag invalidation and manual key deletion retain locale separation.

- Locale negotiation honors `urlPrefix: false`, preserving the original path
  and allowing cookie/header/default selection. The option previously had no
  effect, so a matching URL prefix was still selected and stripped.

- Embedded configuration markers stringify non-string values explicitly.
  A URL containing an integer port marker previously threw a TypeError.
  Whole-marker references continue preserving the original value type.

- WAF `maxBodyBytes` measures UTF-8 bytes instead of characters. Multibyte
  text could previously exceed the configured limit without a match; body-size
  diagnostics now report the byte count. Raw byte bodies also obey the limit.

- Multipart form validation redirects preserve submitted text fields as old
  input, including through the manual preservation helper. Uploaded file data
  is excluded from the session snapshot.

- Flash appending and consumption preserve session data already saved into
  the outgoing response. Multiple flash calls retain earlier messages instead
  of reloading only the incoming cookie; consuming them no longer restores
  stale session values over changes made by the handler.

- `useSessionAuth` installs the session view injectors and one-shot response
  handling, so flash messages, old input and validation errors render and clear
  without a separate `useSession` call. Combining both setup calls does not
  install duplicate response middleware.

- MySQL CLI migrations use an indexable version column in the migration
  ledger. Creating the ledger previously failed before any migration ran.

- PostgreSQL CLI migrations use numbered SQL parameters when recording and
  removing applied versions. Both `migrate up` and `migrate down` failed while
  updating the migration ledger.

- CLI help describes the actual development watch scope and generated-client
  constructor, authentication keys and error behavior.

- OpenAPI set schemas retain the complete element type, including nullable
  elements and nested sets. `set<int>` incorrectly referenced a schema named
  `nt` instead of documenting integer items.

- With CSRF protection on, the SwaggerUI page at `/docs` issues the CSRF
  cookie and sends its token with "Try it out" requests, so unsafe requests
  made from the docs page are no longer rejected with 403.
- The text fields of a `multipart/form-data` request now bind to a body
  DTO beside the uploaded files, converted and validated like an urlencoded
  form. Declaring a DTO on an upload route answered 400.
- A CSRF-protected upload form is accepted with its hidden `_csrf` field; it
  was rejected with 403.
- A `bool` path, query, header or form value also accepts `on` and `off`, so
  an HTML checkbox binds; it answered 400.
- `TestClient.multipart` sends binary file content intact. A file that was
  not valid UTF-8, such as an image, threw before the request was sent.
- `@Groups(["a", "b"])` now declares the same membership as
  `@Groups("a", "b")`. The list form was ignored, so list-tagged fields
  dropped out of grouped responses and inbound write filtering.
- A handler-level `@Groups` now filters returned class instances on every
  route. It previously applied only together with `@Produces`, so a plain
  route returned every field, including write-only ones.
- A path, query, header or form value that cannot be converted now gets a 400
  naming its source and parameter (`path parameter 'id' expects int, got
  'abc'`); every failure was reported as an unnamed query parameter.
- Boolean parameters accept `true`/`false`/`1`/`0`/`yes`/`no` in any case and
  reject anything else with a 400. Any unrecognised value, including `TRUE`,
  was silently `false`. `Request.queryBool` follows the same rules, and
  `Request.queryInt` answers a non-number with a 400 instead of a 500.
- `@Assert.range`, `@Assert.length` and `@Assert.count` honour named bounds
  (`min:`, `max:`) and a single bound as a one-sided check. Named or single
  bounds were ignored, so such fields were never validated. `range` accepts
  float and decimal values, and a bounded rule with no bound stops the app at
  its first request with an `UnknownAssertionError`.
- `decimal` path, query, header and form parameters are converted exactly;
  they failed with a 500. A `list<T>` query parameter of scalars binds every
  occurrence of its key (`?tag=a&tag=b`) instead of failing with a 500, and
  an absent key binds an empty list.
- OpenAPI marks query and header parameters that may be omitted (nullable,
  defaulted or lists) as not required.
- A returned dict is sent as a pre-built response only when its `status` is
  an int and it holds nothing but response keys (`status`, `headers`, `body`,
  `stream`). Any other dict is JSON data, so a handler returning
  `{"status": "running"}` no longer fails with a 500 and `{"status": 200,
  "count": 3}` no longer loses its data.
- An unknown name in `@ApiResource`'s `operations` list stops the app at
  construction with the valid names, instead of silently leaving that
  operation out.
- Percent-encoded UTF-8 in query strings, form bodies and `Request.query` /
  `queryAll` decodes correctly; any non-ASCII escape such as `%C3%A9` failed
  the request with a 500. A malformed escape is kept as written and an
  invalid byte sequence becomes U+FFFD.
- `TestClient` percent-decodes the request path as the server does, so path
  parameters match production in tests.
- `@ApiResource` `?filter=` values are URL-decoded, and filtered listings are
  paged by `offset`/`limit` with `total` counting the matches; they returned
  every match with the unfiltered total.
- `@ApiResource` PUT and PATCH convert the path id to the entity's `id`
  field type, so resources with integer ids work; they failed with a 500. A
  PATCH body cannot change the id, and a non-numeric id for an integer key
  is a 400.
- A `gebweb.GebwebApp` constructor parameter receives the app being built.
  It was autowired as a new, empty app, so services resolved through it came
  from the wrong container and `registerPerRequest` services were shared by
  every request.
- CORS preflight requests are answered: `gebweb.cors` turns a browser's
  `OPTIONS` preflight into a 204 with the CORS headers, and each `@Cors` route
  gets an `OPTIONS` route unless one is declared. Preflights got a 404, so
  cross-origin JSON requests failed. The `maxAge` option now sets
  `Access-Control-Max-Age` on preflight responses.
- `TestClient` requests come from `127.0.0.1`, and
  `gebweb.TestClient(app, {"clientIp": "..."})` sets another address. They had
  no client address, so the abuse guard, WAF IP lists and bans, and rate
  limits keyed by client IP did nothing in tests.
- `gebweb.routes(app)` runs discovery first, so it lists discovered
  controllers before the app has handled a request instead of returning an
  empty table.
- The serialization docs described a nonexistent `@SerializeWith`
  decorator; per-route groups use `@Groups` on the handler.
- The serving docs listed `maxConns`, `reactor` and `overload` server
  options that do not exist; use `maxConcurrent`, `queueSize` and
  `onOverload`.

### Documentation

- The manual has strict, runnable examples checked on both runtimes, refreshed
  application tutorials and an agent guide. Security includes a dedicated WAF
  chapter with configuration, examples and operational limits.

## 1.11.0

Requires Geblang 1.46.0 or later, including the catch-body finalization repair.

### Added

- Composable JWT, session, API-key and custom authenticators with explicit
  absent/rejected/authenticated outcomes, shared request decisions and
  configurable authentication failure responses.
- JWT algorithm selection, asymmetric keys, JWK/JWKS verification and issuer,
  audience, required-claim, clock-tolerance and token-age policies.
- Callable event listeners with priorities, removal and propagation control;
  request, authentication and application lifecycle events for apps and plugins.
- A complete password-login example and authentication tutorial with tests,
  key rotation, account lookup and deployment guidance.
- `gebweb.cli.checkArgs(args, opts)` answers `--help` and `--version` and
  reports invalid options (exit 2) before the rest of `main` runs, so a
  mistyped flag no longer reaches setup that needs secrets.
- `gebweb.cli` accepts `--dev` (or `GEBWEB_ENV=dev` / `development`): the
  resolved configuration carries `dev: true` for the app to read and the
  serving banner says `(development mode)`.
- In the dev environment an unhandled error becomes a 500 Problem Details
  response with the exception class, message and stack frames, and is logged
  to stderr. Other environments keep the generic 500.
- `--dev` given to `cli.checkArgs` switches the process environment to `dev`,
  so the profiler bar, `services_dev.yaml` overlays and development error
  details all follow it.
- `gebweb.onShutdown(app, name, hook, opts)` registers shutdown hooks that run
  once, latest first, after listeners and the job worker stop, each within
  the shutdown budget or its own `timeoutMs`; failures and timeouts are
  logged and the other hooks still run.
- Shutdown logs each phase with timings and a final summary. The CLI exits 1
  when a phase timed out or a hook failed, and a second SIGINT/SIGTERM exits
  immediately with code 130. `gebweb.shutdown` returns whether it was clean.
- A framework logger built on the stdlib `log` module carries the banner,
  shutdown, discovery, listener and finalizer failures, development errors,
  scheduler, job-worker and broker warnings, and OIDC sign-in failures:
  readable text by default, `GEBWEB_LOG_FORMAT=json` for JSON lines,
  replaceable with `gebweb.useLogger(app, handle)` and available to apps as
  `gebweb.logger(app)`.
- In the dev environment each request is logged as one line, unless the app
  installs the `requestLog` middleware.
- `gebweb.cli` answers `--version` with the app, Geblang and bundled package
  versions. Built binaries pass `--help` and `--version` straight to the app,
  so `-- --help` is no longer needed.
- A `request.start` or `request.response` listener can reject a request by
  throwing an `HttpException`; any listener's `HttpException` propagates from
  `publish` unchanged instead of being folded into the aggregated error.

### Changed

- In a `useAuth` chain a rejected credential no longer stops the chain: the
  first authenticator to accept wins, and the request is rejected only when
  none accepts and at least one rejected. A stale session cookie or expired
  token no longer blocks a valid API key, and JWT and Bearer API-key
  authenticators can share the `Authorization` header.
- `jwtAuthenticator` and `apiKeyAuthenticator` with `bearer: true` treat an
  `Authorization` header with another scheme (such as `Basic`) as absent rather
  than rejected; a malformed Bearer value is still rejected.
- `sessionAuthenticator(store, fromSession)` takes the session cookie name from
  the store's `cookieName` instead of its own parameter.
- `gebweb.on`, `gebweb.off` and `registerEventSubscribers` throw once the app
  is serving; listeners are registered during setup.
- `app.start`, `app.stopping` and `app.stopped` fire once per app, not once per
  listener or per shutdown call.
- `gebweb.cli` reports option errors on stderr.
- `gebweb new` generates a `main` that checks its arguments first, closes the
  database in a shutdown hook and serves through `gebweb.cli` (flags, `--dev`,
  graceful shutdown) instead of `gebweb.serve` on a fixed address.
- The discovery summary is logged through the framework logger as
  `<app>: discovery wired: ...` instead of `[gebweb] discovery wired: ...` on
  stderr.
- Scheduler, job-worker, broker and OIDC messages are logged through the
  framework logger with the app name as prefix. A failed scheduled task now
  reads `scheduled task <name> failed: <error>` (was `scheduler: task ...`).
- `gebweb.currentEnv()` lowercases `GEBWEB_ENV` and reads `production` as
  `prod` and `development` as `dev`. Config overlay files still use the name
  exactly as set.
- API docs are disabled by `GEBWEB_ENV=prod` as well as `production` (any
  case); an unset `GEBWEB_ENV` still leaves them on.

### Fixed

- Authentication injection recognizes imported user classes through aliases
  and distinguishes unrelated classes with the same name.
- Repeated event-bus setup preserves existing listeners.
- The profiler bar's inline style and script carry the request's CSP nonce,
  so the bar works under a nonce-based Content-Security-Policy instead of
  being blocked by the browser.
- A signal that arrives before the server has bound no longer leaves it
  serving after shutdown, and the serving banner is printed only once the
  listener is bound. `gebweb.serve` returns only after shutdown hooks finish.
- The profiler bar is enabled by default only when `GEBWEB_ENV` is `dev` or
  `development`. It was enabled for any value other than exactly `prod`, so
  `GEBWEB_ENV=production` or `staging` exposed it in deployed apps.
- WebSocket upgrades and streamed responses keep working when a
  `request.response` listener is registered.
- A failing `auth.*` listener no longer turns a 401 into a 500.
- A custom session cookie name is honoured by `sessionAuthenticator` and
  `useSessionAuth`, including the OpenAPI `cookieAuth` scheme.
- An interface used as the authenticated user type is injected into handler
  parameters instead of failing.
- `Request.user()` returns a user set explicitly by middleware ahead of the
  cached authentication result.
- The security manual reflects the default middleware coverage of static assets.
- The queue concurrency regression uses explicit due times and a channel
  barrier, preserving its assertions without depending on wall-clock stability.

### Documentation

- Expand the main authentication chapter with runnable RSA key generation,
  token issuance/verification, protected APIs and ownership-policy examples.
- Explain gate ordering, role/permission composition, policy registration,
  type-level versus per-object checks, and generated resource behavior.


## 1.10.0

Requires Geblang 1.44.0 or later.

### Added

- `@ApiResource` uses optional `listCursor` repository methods for cursor
  pagination, returning read-group-filtered items and the next cursor.
- `@ApiResponse(schema: Class)` documents explicit class response bodies,
  including imported, inherited and nested types. Description-only annotations
  preserve inferred success content.
- `gebweb.errors.Problem` documents required Problem Details fields with
  `application/problem+json`, also supported for its subclasses.

### Changed

- `@ApiResource` list endpoints reject a `limit` outside 1..100 and a negative
  `offset` with 400 Problem Details; before, any page size was accepted. The
  bound is `gebweb.repository.MAX_PAGE_SIZE`.

### Documentation

- Corrected manual examples that did not compile or run: environment reads use
  `sys.getenv` / `secrets.requireEnv` (there is no `env` module), database
  examples use `db.Connection` and `queryOne`, and several call signatures were
  fixed (`sys.run`, `gebweb.serve`, `@Job` retry callbacks, WAF `onBlock`).
- Documented loading a `.env` file with the `dotenv` module.
- Added a SQLite bookmarks example with HTML forms, a JSON API, CSRF, file
  sessions, tests and a standalone-build verification script.
- Added a build-from-scratch bookmarks tutorial covering typed input,
  repositories, HTML/JSON controllers, configuration, tests and bundling.
- Added application best practices for typed boundaries, DI lifetimes, shared
  state, database ownership, browser/API flows, testing and deployment.
- Added a database connections and concurrency chapter: sharing one pool,
  wrapper registration with autowired repositories, sizing `maxOpenConns`
  against server limits, queues and admission control, worker pools and
  shutdown.

### Fixed

- Optional repository methods are detected on base classes too, including
  `listCursor`, `count` and `findBy`.
- Invalid integer pagination parameters return 400 Problem Details responses.
- Controller registration includes inherited decorated handlers and respects
  subclass overrides.
- `@Cors`, `@RateLimit` and `@MaxBody` on a controller class apply to every
  route in it, as documented; the same decorator on a handler replaces the
  class one. A class `@RateLimit` gives each route its own bucket.
- `gebweb routes` prints the route table for apps started with `gebweb.cli`;
  it had started serving them instead. Only `gebweb.serve` checked
  `GEBWEB_PRINT_ROUTES`.
- `gebweb new` declares the framework as a dependency in the generated
  `geblang.yaml`, pinned to the CLI's version, so `geblang install` alone fetches
  it; the generated README and next steps say so. The sample repository stores
  widgets in the configured database instead of a dict shared across concurrent
  requests. Generated sources are already `geblang fmt` formatted.
- The bookmarks example rejects empty or whitespace-only CSRF secrets.
- HTML validation redirects preserve decoded form or JSON input alongside
  errors. Composing form-state helpers preserves earlier session updates.

## 1.9.5

Requires Geblang 1.42.2 or later.

### Changed

- `gebweb.cli` accepts option values as `--port=8082` as well as
  `--port 8082`; an `=` value on a flag that takes none is reported as an
  error.

- With Geblang 1.43.0 or later, response middleware registered with
  `gebweb.use` also runs on the `404` for an unmatched path, so security,
  CORS and logging hooks cover missing pages and an app can serve its own
  not-found page from a hook.

### Fixed

- The `etag`, `health`, `i18n` and `oidc` modules declare their full
  `gebweb.*` names, so a built application that bundles gebweb and also
  imports the standard `i18n` module no longer fails at start-up with
  "module i18n shadows a reserved built-in module name".

## 1.9.4

Requires Geblang 1.42.2 or later.

### Added

- `waf` accepts an `exclusions` option: entries that exempt paths, query /
  form / JSON fields, or headers from the content signatures, optionally for
  some rule sets only (`{"paths": ["/contact"], "fields": ["message"]}`).
  Other checks still apply, and field names are still scanned. Free-text
  inputs such as passwords or messages no longer force disabling a whole rule
  set or skipping the WAF for a route.

### Security

- `@RateLimit` routes, `redisRateLimit`, and the bans recorded by `waf` and
  `abuseGuard` now key IPv6 clients by their /64 network, as `rateLimit` has
  since 1.9.3. Previously a client could get a fresh limit, or escape a ban,
  by rotating addresses within its prefix. A banned IPv6 client's whole /64
  is added to the `blocklist`, and `abuseGuard`'s `onBan` receives the
  network. `allowIps` / `denyIps` still match exact addresses, and a custom
  `keyFn` is used unchanged.

### Fixed

- A link-local IPv6 client address with a zone (`fe80::1%eth0`) no longer
  makes `rateLimit` throw on every request; the zone is ignored when computing
  the key.

## 1.9.3

Requires Geblang 1.42.2 or later.

### Security

- `waf` now URL-decodes the query string and form-urlencoded bodies (up to
  three layers) before matching signatures. Previously it scanned only the
  raw, percent-encoded text, so ordinary encoded payloads such as
  `?q=1%27%20OR%201=1%20--` or `%3Cscript%3E` were not detected.

### Added

- `waf` and `abuseGuard` accept a `blocklist` option (a `net.IpSet`). Bans
  are added to it for their duration; pass the same set to `gebweb.serve` /
  `gebweb.listen` as `ipBlocklist` and banned clients are dropped at connect
  time, before TLS, HTTP parsing or middleware.

### Changed

- `s3Storage` accepts a `timeoutMs` option (default ten minutes) and reads
  objects of any size. Geblang 1.42.2 gives HTTP client calls a 30 second
  default timeout and a 64 MiB response cap, which would otherwise cut off
  large or slow object transfers.
- `waf` matches all enabled signatures in one native scan per value and
  checks `allowIps` / `denyIps` against a prefix set, cutting its own
  per-request cost by about a sixth. When one value triggers several rule
  sets, the reported `rule` is the one whose match comes first in the value.
- Route argument binding is planned once per route instead of on every
  request (parameter sources, decorators, body slot and type classification),
  making request dispatch about a quarter faster. The per-route cache is
  published safely for concurrent requests; previously the cached body index
  was written into shared route metadata without synchronisation.
- `rateLimit` keys IPv6 clients by their /64 network by default, so a client
  cannot dodge the limit by rotating addresses within its prefix. The new
  `gebweb.middleware.rateLimitClientKey(ip)` returns the default key.

### Documentation

- WebSocket chapter documents the engine's new keepalive and timeout
  server options, which `gebweb.serve` / `gebweb.listen` pass through.
- Deployment chapter lists the new `writeTimeoutMs` and WebSocket timeout
  options among the `opts.server` settings.
- The middleware chapter and AGENTS guide passed `{"rate": 100}` to
  `rateLimit`, an option that does not exist (the limiter silently used its
  defaults). The examples now use `perSecond`.
- The WebSocket chapter's examples now end the read loop by catching
  `IOError`. The previous echo example stopped on an empty message, which is a
  valid message, and the chat example used a route decorator form that
  registered no route.
- New "Concurrent handlers" section: sending from other tasks, the single
  reader rule, stopping a reader with `close()`, cleanup, and a per-client
  outbox pattern so one slow client cannot stall `Hub.broadcast` for everyone.

## 1.9.2

Requires Geblang 1.42.1 or later.

### Security

- Routes gated by `@Auth`, `@RequiresRole`, `@RequiresPermission` or `@Can`
  now fail closed with a 500 when no authenticator is configured. Previously
  the gate was skipped and the handler ran for anonymous requests.
- `@Auth`, `@RequiresRole`, `@RequiresPermission` and `@Can` on an
  `@ApiResource` class are now enforced on its generated routes and declared
  in the OpenAPI spec. Previously they were ignored and the routes were open.
- `useCsrf` now covers generated `@ApiResource` routes. POST, PUT, PATCH and
  DELETE on a resource need a valid CSRF token unless the resource class is
  `@CsrfExempt`. Token-authenticated APIs that enable `useCsrf` should mark
  their resources `@CsrfExempt`.
- Cached responses on routes that require a user are now partitioned by the
  authenticated user instead of by the `Authorization` and `Cookie` headers.
  Previously a `@Can`-only route, an API-key authenticator, or any
  authenticator reading other inputs could serve one user's cached response
  to another. The partition is `user.id` by default; set it with the new
  `gebweb.useUserScope(app, extractor)` (include the tenant when a user can
  act in several). A user with no scope is not cached.
- `@Idempotent` records on routes that require a user are now scoped to that
  user (the same `useUserScope` scope). Previously another authenticated user
  sending the same key and body received the first user's stored response.
  An authenticated `@Idempotent` route whose user has no scope answers 500.
  Records written by earlier versions for authenticated routes are not
  matched, so a retry that spans the upgrade runs the handler again.
- OIDC sign-in rejects an ID token that lacks `iss`, `sub`, `aud` or a
  future numeric `exp`, or whose issuer, audience or `azp` does not match
  the provider. Previously missing claims were accepted and `exp: 0` never
  expired, while a valid audience list was rejected. A provider configured
  without an `issuer` can no longer sign anyone in.
- OIDC providers accept a `jwksUri`; when set, the ID token signature is
  verified against the provider's published keys (refetched once on a
  mismatch, for key rotation). The Google preset sets it. See
  `oidc.validateIdTokenClaims` for the claim checks on their own.
- Requests for static assets (`useStaticAssets`) now run the app's
  `before` and `use` / `after` middleware, as routed requests do.
  Previously assets were served ahead of all middleware, so app-wide auth
  gates, rate limits, the WAF and security headers did not apply to them.
  A `before` gate that rejects signed-out users now also rejects their asset
  requests: exempt the asset prefix in the gate, or pass
  `{"middleware": false}` to `useStaticAssets` to keep assets outside
  middleware.

Requests are also covered by the HTTP server's new read timeouts in Geblang
1.42.1 (headers 10 s, body 60 s, keep-alive idle 120 s). Apps that accept
uploads slower than a minute should raise `readBodyTimeoutMs` in the server
options passed to `gebweb.serve` / `gebweb.listen` or `opts.server`.
WebSocket messages are limited to 1 MiB by the same release; raise it with the
`maxWebSocketMessageBytes` server option for `@WebSocket` routes that receive
larger messages.

### Fixed

- Policy checks (`gebweb.authorize`, `gebweb.can`, and per-row enforcement on
  `@ApiResource` routes) now pass the authenticator a `gebweb.Request`, as
  route gates do. An authenticator typed on `gebweb.Request`, or
  `useSessionAuth`, previously failed with a type error on policed resources.
  A route that already authenticated reuses that user instead of
  authenticating again.
- `useApiKeyAuth` matches the `X-API-Key` header case-insensitively. Over a
  real connection the header arrived as `X-Api-Key` and a valid key got a 401.
- A failed OIDC sign-in now redirects to the configured `failureRedirect`
  (default `/login`) with an `error` code (`access_denied`, `invalid_state`,
  `token_exchange_failed`, `invalid_id_token`, `user_rejected`, ...) and
  clears the state cookie. Previously `failureRedirect` was ignored: these
  callbacks answered 400 or 500, and a `userResolver` returning `null` still
  went to `successRedirect`. Exceptions from `userResolver` still propagate.
- `/openapi.json` no longer fails when the app has both an authenticator and
  an `@ApiResource`.

## 1.9.1

Requires Geblang 1.42.1 or later (the current unreleased patch includes the
cleanup-exception VM fix).

- Add `onRequestEnd(app, cleanup)` for guaranteed request-local cleanup after
  dispatch, including handler/middleware errors, 404s, static responses and
  admission rejections. Callbacks run in reverse order; cleanup errors are
  reported to stderr without masking an existing error or skipping callbacks.
- Allow a callable `useStaticAssets.cacheControl` policy receiving the relative
  asset URL, so independently hashed assets can have longer cache lifetimes.
- Add opt-in `useStaticAssets.precompressed` gzip sidecar serving, with encoding
  negotiation, freshness checks, correct MIME type and cache variation.

## 1.9.0

Requires Geblang 1.42.0 or later.

### Changed

- A `gebweb_jobs` table that still holds rows now blocks `useJobs` until the
  explicit `gebweb.migrateJobs` maintenance migration has run. An empty legacy
  table is ignored.
- `@Job(timeoutMs: ...)` requests cooperative cancellation and keeps the slot
  and claim until the handler returns, then retries. It no longer abandons the
  running handler and starts another copy.
- A handler that returns normally after shutdown requested cancellation is
  recorded as completed instead of retried.

### Added and fixed

- Delegate SQL jobs to the versioned queue engine with renewable fenced claims,
  retained attempts, explicit legacy migration and configured module operators.
- Add durable queued scheduled handlers while preserving legacy cron AND rules.
- Supervise independent managed broker consumers, join them on drain and close
  only after successful dispatch/acknowledgement. Multiple handles now progress
  concurrently, which can change throughput and retry timing.
- Discover inherited handlers and avoid worker self-join during shutdown.
- The job worker rides out transient database errors, and a job with an
  unusable retry policy fails on its own instead of stopping the worker. An
  unknown `retry` backoff strategy is rejected when handlers are registered.
- Changing a queued `@Scheduled` definition updates the stored schedule at
  startup instead of failing with a conflict.
- Broker reconnect budgets reset after `restartResetMs` (default 60000) of
  healthy consumption. Legacy direct-schedule occurrence markers older than
  seven days are pruned.

## 1.8.16

Requires Geblang 1.41.3 or later.

### Fixed

- A request body typed with a class from another module through an import
  alias (`model.Widget body`, `list<dto.Item> body`) failed with 400
  `json.parseAs expects a class for the second argument`, on both runtimes.
  This broke `POST /widgets` in every `gebweb new --type api` project. JSON
  and form bodies now bind to the class the handler's module names.
- Fields inherited from a base class were ignored by body binding (JSON and
  form), `@Assert` validation, `@Groups` serialization and input filtering,
  typed config and OpenAPI schemas. All of them now include inherited fields.
- `this.json`, `this.created` and `this.accepted` rejected class instances
  with `json.stringify does not support X`; they now serialize them like
  `json.stringify`.
- OpenAPI emitted a `$ref` to a schema that was never generated when a body,
  return or field type was written through an import alias. Those schemas
  are now generated and named after the class (`Widget`), using
  `module.Widget` only when two modules' classes share a name.
- Constructor injection could not autowire an unregistered dependency whose
  parameter type was written through an import alias.
- `gebweb new --type api` projects include a test for `POST /widgets`.
- Interface autowiring walked a class's parents by bare name, so a parent
  written through an import alias could be confused with another module's
  class of the same name; it now follows the real parent class.
- The startup check for unknown `@Assert` names now follows `@Valid` fields
  whose type is written through an import alias.
- OpenAPI no longer emits a `$ref` to a missing `http.Response` schema for
  handlers returning `gebweb.Response`; those, and handlers returning `any`
  or a dict, document a `200` with no body schema.

### Performance

- On Geblang 1.41.3, serving a small JSON route handles 15 to 20% more
  requests per second with about a third lower p99 latency and lower peak
  memory, from engine changes to cross-module calls; no application change
  is needed.
- The deployment chapter now covers tuning `GOGC` and `GOMEMLIMIT` for
  throughput, with measured trade-offs.

## 1.8.15

### Added

- Templates accept list literals: `[a, b, c]`, with any expressions as
  items, empty `[]` and a trailing comma allowed, e.g.
  `{% for level in ['super', 'mega', 'ultra'] %}`. Each render builds its
  own list. Previously `[` at the start of an expression failed with
  `views: unexpected token lbracket`.
- A `title` filter: each whitespace-separated word starts upper case and
  continues lower case (`{{ 'hELLO wORLD' | title }}` gives `Hello World`).

## 1.8.14

### Fixed

- A queued email whose transport could not be used as a mailer failed with
  `mailer: no mailer registered on app when delivering job`, hiding the real
  error. The job now fails with the underlying error.
- On the bytecode VM before Geblang 1.40.4, a transport declared as
  `implements gebweb.MailerContract` could not be used by the queued mail job,
  so every email sent with `gebweb.send` while a job queue was registered
  failed. Use Geblang 1.40.4 or later.

## 1.8.13

### Added

- `ViewEngine(dir, options)` and `useViews(app, dir, options)` accept a boolean
  `reload` override. Source production can cache/preload without file checks;
  bundled deployments can opt into reload checks. Omission preserves defaults.

### Fixed

- A failed file lookup during template cache validation always releases its
  read lock; later renders can recover. Cache publication also releases its lock
  after errors.
- Template inheritance and include cycles raise errors. Active chains are
  bounded at 128 templates; repeated sibling includes remain valid.
- The `round` filter rounds negative values half away from zero.

### Performance

- The `join` filter uses a builder rather than repeatedly copying its output.
- Template parsing appends nodes without validating the entire growing node
  list on each append.

## 1.8.12

### Fixed

- Response-cache keys include the query string, so search, filtering and
  pagination requests do not reuse another query's result.
- Idempotency fingerprints include query parameters. Reusing a key with a
  different query returns 422 instead of replaying the previous response.
- `useEtag` limits conditional 304 responses to GET and HEAD. It no longer
  converts a successful POST response into an empty 304 after the handler runs.

## 1.8.11

### Fixed

- A fixed path segment now takes precedence over a `{parameter}` in the same
  place across the controllers mounted together, so `/pages/new` is no longer
  taken by `/pages/{id}`. Which route won depended on the handler methods'
  names.

## 1.8.10

### Documentation

- Middleware and agent guide examples now use typed requests and responses,
  the supported `perSecond` rate-limit option, and a working authenticator
  setup. A test runs the documented middleware examples.

## 1.8.9

### Fixed

- Dependency injection clears its resolution stack when a factory or autowiring
  throws, so subsequent attempts do not report a false dependency cycle.

## 1.8.8

Requires Geblang 1.37.4 or later.

### Fixed

- The abuse guard and WAF return the standard `about:blank` Problem Details
  type for generic 403 responses instead of a URL on an unowned domain.

## 1.8.7

Requires Geblang 1.37.4 or later.

### Fixed

- Views: `{% if x is null %}` and `{% if x is not null %}` work as documented;
  they failed to compile with `expected test name`.
- The views guide now shows the engine's `{% elseif %}` tag; it documented
  `{% elif %}`, which the engine rejects as an unknown tag.
- The agent guide and the bundled Claude skill use `{% elseif %}` (they also
  said `elif`), note that `{% for %}` takes one loop variable, and describe
  sharing deep-frozen read-only data between requests through `store.Store`.

## 1.8.6

Requires Geblang 1.37.4 or later.

### Added

- `gebweb.useJobs(app, conn, {"inProcessWorker": true})` runs the job worker
  inside the serving process (from the first listen until `gebweb.shutdown`),
  so a single binary queues and retries mail and other jobs without a separate
  `gebweb worker`. Pass a dict of `runWorker` options instead of `true` to
  configure it.
- `runWorker` accepts `queueConcurrency` (for example `{"reports": 1}`) to cap
  how many jobs of one queue run at once within `maxConcurrency`.
- `gebweb.cli(app, {"server": {...}})` passes `http.listen` options
  (`trustedProxies`, `maxConns`, ...) to every listener it starts, and
  `--trusted-proxies` / `GEBWEB_TRUSTED_PROXIES` set the trusted proxies, so
  `request.clientIp()` and the rate limiter see real client addresses behind a
  load balancer.
- `gebweb.shutdown` waits, within its timeout, for an in-process worker's
  in-flight jobs.

### Fixed

- CSRF protection reuses the token from the request's cookie. Every response
  used to mint a new token, so a page making more than one request (or a second
  tab) sent a stale token and got `403 CSRF token invalid`.
- In a built binary, `useViews` and `useStaticAssets` use an absolute directory
  as given; only relative directories resolve under the bundle.
- An unknown `@Assert.<name>` on a field stops the app with an
  `UnknownAssertionError` when it starts handling requests; it used to be
  skipped, so the field was silently not validated.
- The rate limiter computes its stale-bucket timeout in whole milliseconds.
- Calling a service facade before its setup (`gebweb.view` without `useViews`,
  `gebweb.put` without `useStorage`, `gebweb.send` without `useMailer`, and the
  job, scheduler, event and messaging equivalents) throws the intended
  `InternalServerError` naming the missing call; it threw
  `no matching overload for HttpException`.
- The server-rendered blog example uses the real validator names.

## 1.8.5

Requires Geblang 1.37.0 or later.

### Fixed

- The SES mailer and S3 storage request helpers declare their `http.Response`
  return type correctly, so they run under the runtime return checks in
  Geblang 1.37.0.
- Validation converts the `typeof` result to a string explicitly when testing
  for class instances.
- `gebweb.Request`, `gebweb.Response`, `gebweb.GebwebApp`, `gebweb.UploadedFile`,
  `gebweb.Page`, `gebweb.Cursor`, `gebweb.CursorPage`, and
  `gebweb.OidcProvider` are exported type aliases, so they keep working as type
  annotations under Geblang 1.37.0, where `from`-imported names are no longer
  re-exported.
- `useLlm` registers the client so constructor parameters typed `llm.Client`
  resolve when reflection reports the interface as `llm.contract.Client`.

## 1.8.4

### Fixed

- File responses carry their descriptor as first-class response state through
  the middleware pipeline: header and status middleware pass it through, and a
  response-phase middleware that replaces the body (including with an empty
  body) genuinely overrides the file. The marker re-attach heuristic is gone.
- `@Cache` and `@Idempotent` store and replay file responses correctly; the
  descriptor is persisted server-side and rebuilt on replay. Previously a
  cached file route could fail to serialize or replay an empty body.
- `gebweb.etag()` skips file responses so the engine's size and mtime ETag
  applies; a changed file now invalidates conditional requests.
- The profiler bar skips file responses instead of replacing their content.
- `TestClient` returns `404` for a file response whose file does not exist,
  matching the production server.
- Static-asset serving returns `404` instead of an uncaught error when path
  resolution fails mid-request.

### Performance

- The static-asset root is resolved once at startup, symlinks included,
  instead of on every request.

## 1.8.3

### Added

- `gebweb build --geblang <path>` (or the `GEBLANG_BIN` env var) pins the exact
  geblang binary used to compile the bundle, instead of resolving `geblang` from
  `PATH`.

### Changed

- `gebweb.file(path, opts)` and the static-asset handler now stream files
  directly from disk instead of buffering them in memory, and the server
  answers `HEAD`, `Range` (`206 Partial Content`), `If-None-Match`/`ETag`,
  and `If-Modified-Since` (`304 Not Modified`) requests, setting
  `Content-Length` automatically. A missing file passed to `gebweb.file` now
  returns `404` instead of raising an error. Response-phase middleware that
  only adds headers still applies to a streamed file; a middleware that
  replaces the response wins over the file (see Security).

### Security

- The static-asset pipeline in dev and non-fingerprint mode now confirms the
  resolved file, with symlinks followed, stays inside the configured asset
  root before serving. A symlink or a `..` path that escapes the root is
  refused with `404`, while a filename that merely contains `..` (for example
  `my..file.css`) is served normally. Fingerprint mode was already limited to
  the built manifest and is unchanged.
- The file marker `gebweb.file` and the asset handler return is now an opaque
  native value. A handler that returns attacker-controlled data as its response
  (for example a parsed JSON body) can no longer forge a file response and read
  an arbitrary file from disk.
- A response-phase middleware that returns a different response (a deny, an
  error page, or negotiated content, detected by a changed status or a
  non-empty body) now overrides a file response; the file no longer streams
  underneath it. Header-only transforms still keep the streamed file.
- Streamed file responses now carry a default `ETag` derived from the file
  size and modification time when none is set, so `If-None-Match` conditional
  requests return `304` for `gebweb.file` and asset responses.

### Fixed

- The `compress` middleware no longer stamps `Content-Encoding: gzip` on an
  empty body (a streamed file response, a `204`, a redirect), which could
  otherwise corrupt a streamed file when `minBytes` was set to `0`.
- S3 storage and SES mailer request signing no longer fails on current
  Geblang runtimes. The SigV4 signing-key derivation and signature
  computation now pass the derived key bytes directly instead of
  round-tripping them through a string.

## 1.8.2

### Added

- A deterministic template-rendering benchmark corpus now measures cold parse
  and first-render cost separately from warm uncached rendering. It covers
  static text, output nodes, context width, loops, inheritance, includes,
  filters, expressions, and escaping on both Geblang execution backends.
- A socket-level website harness records first-response latency and warm
  concurrency results for representative dynamic and generated pages.
- `gebweb.preloadViews(app, names)` and `ViewEngine.preload(names)` compile
  named templates during production startup. Development remains lazy and
  modification-time aware.

### Performance

- Templates now compile to integer node and expression opcodes instead of
  dispatching on string node kinds for every render. Compilation also merges
  adjacent static text, folds safe literal-only expressions, and resolves
  built-in filter slots while preserving custom filters and overrides.
- Loop rendering now overlays small local scope frames instead of copying the
  complete template context for every iteration. Wide-context loops allocate
  substantially less memory while retaining variable shadowing, `set`,
  include, block, and input-immutability semantics.
- Template tokenization now scans a predecoded character list instead of
  allocating progressively shorter substrings at each character. Static
  templates use a direct fast path, and the tokenizer's tag-heavy scan now
  scales linearly with source length.

## 1.8.1

### Fixed

- Cache-store capability detection no longer crashes a built application when
  the configured store does not provide distributed tags, such as
  `web.cache.MemoryCacheStore`.

## 1.8.0

### Added

- `gebweb.useAdmissionControl(app, {maxConcurrent, onOverload})` bounds the number
  of requests served concurrently. While `maxConcurrent` are in flight, further
  requests get a 503 (with `Retry-After`) before any handler runs, so a traffic
  spike sheds load instead of exhausting memory. The whole dispatch path is gated,
  static assets and request-phase short circuits included, and every admitted
  request releases its slot even if it throws. Use the HTTP server limit for a
  whole-server cap. Complementary to the per-client `rateLimit`. Customise the
  rejection with an `onOverload` callable. Choose `maxConcurrent` from measured
  per-request memory under load.
- Cross-process `@Cache` tag invalidation when the cache store provides shared
  tags (the Redis store): `gebweb.cacheInvalidate` advances a shared generation
  and deletes the tag's entries atomically with a Lua script, so an invalidation
  on one instance is seen by every instance sharing that Redis (the entry is
  dropped, and any response computed against the old generation goes stale on
  read across all instances). In-memory and file stores remain process-local.

### Fixed

- The static-asset manifest is now fingerprinted eagerly at `useStaticAssets`
  setup (production mode) rather than lazily on first use, matching the documented
  "built once at startup" behaviour. This removes a latent data race where
  concurrent first-requests could populate the manifest simultaneously. Dev mode
  now returns logical (non-fingerprinted) asset URLs and no longer mutates the
  shared manifest per request, removing a dev-mode data race across concurrent
  renders.
- Static-asset serving is restricted to GET and HEAD (405 with an `Allow` header
  for other methods), the asset handler no longer allocates a closure per
  request, and dev serving is contained to the configured source directory (a
  `..` path is rejected).
- With `fingerprint: false`, production serves assets at their logical URL (for
  example `/assets/app.css`); the request previously returned 404.
- The `@Cache` tag index is bounded by size once a tag grows large: the oldest
  keys are dropped with no per-key backing-store reads, so a never-invalidated
  high-cardinality tag stays bounded. The tag generation still detects stale
  entries on read.
- `@Cache` tag invalidation is race-safe against concurrent cache writes. Each
  tag carries a generation that `gebweb.cacheInvalidate` advances; a request
  captures the generation before computing its response and stamps it on the
  cache entry, so a response stored just before being indexed (racing the
  invalidation) is detected as stale on read and never served. The tag-index
  swap is also atomic, so no entry is orphaned.
- A handler or `onOverload` callback that returns null or a non-response value
  now yields a 500 instead of crashing the dispatcher with a cast error.

## 1.7.3

### Fixed

- A `HEAD` request is now served by the matching `@Get` handler (same status and
  headers, no body) instead of returning 404. Health checks, uptime monitors,
  and `curl -I` against a GET route now succeed.

## 1.7.2

### Added

- Request bodies sent as `application/x-www-form-urlencoded` (a posted HTML
  `<form>`) now bind to a typed DTO parameter, the same as a JSON body. Each
  form field is matched to a class field by name, URL-decoded, and coerced to
  the field's declared type (`string`, `int`, `float`, `bool`). The content
  type selects the decoder, so JSON handlers are unaffected.

## 1.7.1

### Fixes

- View-context injectors registered with `gebweb.registerViewContext` now
  receive a rich `Request` (matching `before` / `after` / `use` middleware)
  instead of a raw request dict. An injector whose parameter was typed
  `dict<string, any>` must change it to `gebweb.Request`. The rich Request
  still supports dict-style access (`request["key"]`, `request.contains`,
  `request.set`), so injector bodies need no other change.
- `gebweb routes` now works for any app that calls `gebweb.serve`, with no
  app-side cooperation. `serve` honours the `GEBWEB_PRINT_ROUTES` env var the
  CLI sets, printing the route table and returning before it binds the port.
  Previously the CLI relied on a convention the framework never implemented, so
  `gebweb routes` hung on the running server. The route table renderer is
  exported as `gebweb.formatRouteTable(routes)` for apps that build their own
  listing from `gebweb.routes(app)`.

## 1.7.0

### Features

- New `@Produces` handler decorator for content negotiation: declare the formats
  a handler supports (`@Produces("json", "csv", "xml")` or full MIME types) and
  the framework serializes the handler's returned data to the format the client
  requests via `Accept`. q-values and wildcards are honored; no `Accept` or
  `*/*` falls back to the first declared format; an unmatched `Accept` returns
  406. `@Groups` field filtering is applied before encoding across all three
  formats. CSV requires tabular data; a non-tabular shape yields 500.

- New `gebweb.redisCacheStore(opts)` cache store backend: plugs into
  `gebweb.useCacheStore` and shares the response cache across app instances
  via Redis. Fail-open by default - a Redis outage degrades to origin serving
  rather than surfacing errors. Requires geblang 1.28.0+.
- New `gebweb.redisRateLimit(opts)` middleware: distributed token-bucket rate
  limiter backed by Redis (atomic Lua script; matching in-memory `rateLimit`
  semantics). A single bucket is shared across all instances; exhaustion returns
  429 with `Retry-After`. `failOpen: false` switches to 503 on Redis failure
  (default is fail-open). Requires geblang 1.28.0+.
- New `gebweb.redisPool(opts)` shared connection pool: pass it as `"pool"` to
  both `redisCacheStore` and `redisRateLimit` so one app shares one set of
  Redis connections.

- New `@Idempotent` handler decorator: makes POST/PUT/PATCH endpoints safe
  to retry. A duplicate request with the same `Idempotency-Key` replays the
  stored response; a concurrent duplicate receives 409; a key reused with a
  different body receives 422. Register a store via
  `gebweb.useIdempotencyStore`: `gebweb.memoryIdempotencyStore()` for
  single-instance deployments, `gebweb.redisCacheStore(opts)` for shared
  distributed state. Transient failures release the marker so retries
  re-run the handler.

- Extended `@Assert.*` validator set with Symfony-parity constraints:
  presence (`isNull`, `blank`); boolean (`isTrue`, `isFalse`); type
  (`type(name)` for int/float/string/bool/list/dict); numeric sign
  (`negative`, `positiveOrZero`, `negativeOrZero`); numeric comparison
  (`greaterThan`, `greaterThanOrEqual`, `lessThan`, `lessThanOrEqual`);
  equality (`equalTo`, `notEqualTo`); collection size (`count(min, max)`);
  unified string length (`length(min, max)`); date/time (`date`, `datetime`,
  `time`); network and format (`ip`, `json`). All new constraints follow the
  existing null-skip rule; presence constraints remain `notBlank` and
  `notNull`.

### Security

- New `gebweb.waf` Web Application Firewall middleware. Register it with
  `gebweb.before`: it inspects each request for SQL-injection, XSS, RCE, and
  path-traversal signatures (across the query string, body, and headers),
  enforces IP allow/deny lists (plain IPs and IPv4/IPv6 CIDR), user-agent
  filtering, and request method/size/header constraints. Runs in `block` mode
  (403 problem+json) or `log` mode (detect-only, for tuning), with an `onBlock`
  hook and structured logging, and can optionally escalate repeat offenders to a
  timed IP ban. Sibling to `abuseGuard`; the two compose.

## 1.6.1

### Fixes

- `gebweb generate resource` now scaffolds a working resource. The entity class
  carries `@ApiResource` and a static `repositoryClass()`, paired with an
  in-memory `Repository<T>` implementation and a same-module test. The previous
  output declared a `repository()` method that `@ApiResource` does not recognise,
  so the generated app failed at startup.
- `gebweb help migrate` documents `down [--steps <n>]`, the flag the command
  actually accepts, instead of `--target`.

## 1.6.0

### Security

- New `gebweb.abuseGuard` middleware auto-bans credential-scanner and exploit
  bots. Register it with `gebweb.before`: a request whose path matches a built-in
  list of unambiguous probe patterns (`/.aws/credentials`, `.git-credentials`,
  `/.git/`, `/.env`, `/wp-admin`, `/phpmyadmin`, path traversal, ...) bans the
  client IP for a TTL (default 1 hour) and short-circuits all its further
  requests with 403 before routing - so a scanner hammering your service costs
  almost nothing. Configurable `threshold`, `banSeconds`, extra `badPaths`,
  `allowIps`, `keyFn`, and an `onBan` callback; ban records are swept once they
  lapse so memory stays bounded.

## 1.5.2

### Fixes

- Rate limiter: the token-bucket refill now uses integer division, so a
  partial-second window refills a whole number of tokens instead of producing a
  fractional count. Both `rateLimit` and route-scoped `@RateLimit` are fixed.
- Request binding: a handler that takes both a body DTO and a request parameter
  (the rich `gebweb.Request`, or a `dict<string, any>` named `request`) now has
  the request injected instead of returning 400 for an unbound parameter.

## 1.5.1

### OpenAPI docs

- The OpenAPI spec (`/openapi.json`) and SwaggerUI (`/docs`) routes can be
  disabled for production, independently. `gebweb.app` gained an optional `opts`
  argument: `{"docs": false}` turns both off, `{"swaggerUi": false}` keeps the
  spec but drops the UI, `{"openapi": false}` turns both off (the UI needs the
  spec). `GEBWEB_DOCS=off` / `GEBWEB_ENV=production` do the same via the
  environment; an explicit option always wins.

### Documentation

- The getting-started guide now leads with auto-discovery: a `@Service`
  autowired into an auto-mounted `@Controller`, with `gebweb.app()` called with
  no controller list, replacing the manual-registration example. Adds the
  serving / TLS reference: plain HTTP, local self-signed HTTPS, production
  Let's Encrypt autocert, and listening on two ports at once.
- New `examples/notes.gb`: a zero-config in-memory JSON CRUD that demonstrates
  auto-discovery and listens on plain HTTP and self-signed HTTPS at once.

## 1.5.0

### Worker enhancements

- Priority queues: `@Job("name", priority: "high")` (or `gebweb.enqueue(app,
  name, payload, {priority: "high"})`) sets a job's priority; the worker drains
  higher-priority jobs before lower ones. Configure the drain order with
  `gebweb.runWorker(app, {queues: ["high", "default", "low"]})`. The
  `gebweb_jobs` table gains a `priority` column, added in place for a table
  created by an older version.
- Unique jobs: `@Job("name", unique: "$payload.userId")` (or `enqueue` opts
  `unique`) dedupes by a computed key while a job is active; re-enqueuing the
  same work returns the existing job id instead of a duplicate. A completed or
  failed job no longer blocks a fresh enqueue.
- Per-handler retry: `@Job("name", retry: {maxAttempts: 5, backoff:
  "exponential"})` overrides the queue-wide retry policy; `backoff` is `fixed`,
  `linear`, or `exponential` over `baseMs`, or a `retry: fn(attempt): ms`
  callable for full control.
- Per-job timeout: `@Job("name", timeoutMs: 30000)` releases the job's claim for
  retry when a handler runs past the deadline (cooperative; the handler's own
  work finishes in the background, it is not forcibly interrupted).
- Dead-letter CLI: `gebweb worker dlq list|retry|purge` inspects and recovers
  jobs that exhausted their retries (status `failed`). `retry` re-queues them
  (attempts reset); `purge` deletes them; both take job ids or `--all`. Connects
  directly via `$DATABASE_URL`, like `gebweb migrate`.
- Stale-claim recovery: a job left `running` by a crashed worker is reclaimed to
  `pending` once its lock is older than `reclaimAfterMs` (default 15 minutes;
  must exceed your longest job; `0` disables). A job past the retry ceiling is
  sent to the dead-letter queue instead, so a poison job cannot loop forever.
- Graceful shutdown: a worker finishes its in-flight job and stops cleanly on
  SIGTERM/SIGINT instead of being killed mid-job. `gebweb.runWorker` traps the
  signals in its long-running mode (via `gebweb.shutdown(app)`), and the `gebweb
  worker` CLI forwards termination signals to the worker process, so a container
  stop drains in-flight work before exit.
- Intra-worker concurrency: `gebweb.runWorker(app, {maxConcurrency: N})` runs up
  to N jobs at once in one worker via a bounded async pool (default 1, the
  existing sequential behaviour). Handlers then run concurrently and must be
  concurrency-safe (no shared mutable state); running multiple worker processes
  remains the fully isolated scaling path.

### Authorization

- Policy-based authorization beyond flat RBAC. A policy class declares one
  method per action tagged `@Policy("TypeName")` (user + subject -> bool),
  registered via `gebweb.registerPolicies(app, [...])` (discovered by
  reflection). `gebweb.authorize(app, request, action, subject)` resolves the
  authenticated user, runs the matching policy, and throws `403` when denied or
  unpoliced; `gebweb.can(...)` is the non-throwing variant.
- `@ApiResource` enforces a registered policy per row automatically: the
  auto-CRUD routes load the row and run the policy for the action (`view` on
  read, `update` on PUT/PATCH, `delete` on DELETE), returning `403` when denied.
  Opt-in per action, so resources without a policy are unaffected.
- `@Can("action", "Type")` on a handler (or its controller class) gates the
  route at the type level: the policy method runs with just the user (no row)
  before the handler, returning `403` when denied or unpoliced. Implies
  authentication.

### Validation

- `@Valid` cascades validation into nested values: a nested DTO, each element of
  a `list<DTO>`, or each value of a `dict<string, DTO>`. Nested failures carry a
  dotted / indexed / keyed field path (`shipTo.postcode`, `items[1].sku`,
  `notes[intro].text`). Request bodies are deserialized into real nested
  instances first, so it works the same on a posted body as on a hand-built
  object; a null nested value is skipped.

### Discovery

- Component discovery now runs automatically (once) the first time an app starts
  handling requests, so `gebweb.discover(app)` is no longer required. `@Policy`
  classes are added to the sweep and auto-registered, so `registerPolicies` is
  optional too. A startup line summarises what was wired.
- `gebweb.app()` can be called with no controller list: `@Controller` classes
  are auto-mounted. Passing an explicit list keeps it as the complete controller
  set (no other `@Controller` classes are mounted); services, policies, and
  tagged handlers are still discovered. An explicitly-listed controller is never
  double-registered.
- Optional discovery cache: `gebweb.serve(app, addr, {discoveryCache: true})`
  (or a path string, or `gebweb.discoverCached(app, path)`) persists the sweep
  to a manifest and reloads it on the next run when the loaded-class set is
  unchanged, skipping the scan. Adding/removing a class invalidates it
  automatically via a fingerprint; delete the file after a decorator-only
  change.

## 1.4.0

### Fixes

- The generated Docker image starts: `gebweb docker` now uses
  `gcr.io/distroless/base-debian12` (the binary links glibc
  dynamically; the previous static base could not exec it), and the
  entrypoint reads `GEBWEB_PORT` (the variable the generated
  Dockerfile, compose file, and scaffold `.env` set) with
  `GEBWEB_HTTP_PORT` kept as a fallback.

### Performance

- Route dispatch is dramatically faster on geblang 1.18.0: the
  representative typed JSON route serves ~20x more requests per
  second than on 1.17.0 (RouteMeta registration-time reflection,
  DI-scope skip for apps without per-request bindings, and engine
  serve-path work). Median latency on the benchmark route is ~1 ms.

### JWKS

- `gebweb.useJwks(app, keys)` mounts the app's public signing keys at
  `/.well-known/jwks.json` (RFC 7517). Pairs with the engine's
  `crypt.jwk` / `crypt.jwks` builders and JWKS-aware
  `crypt.jwtVerify` (kid selection + per-key alg pinning). Requires
  geblang >= 1.18.0.

### Request context, typed config, cache tags, conditional GET

- `gebweb.useRequestContext(app)`: every request carries a correlation
  id (inbound `X-Request-Id` or generated), readable via
  `req.requestId()`, echoed on the response;
  `gebweb.requestLogger(req)` binds it into structured log entries.
- `gebweb.bindConfig(app, ConfigClass)` hydrates a config class from
  env vars (`APP_FIELD_NAME`) and the parameter store with type
  coercion and `@Assert` validation at boot; required fields with no
  value fail fast naming the env var.
- `@Cache(tags: ["user:{id}"])` records cached responses under
  resolved tags; `gebweb.cacheInvalidate(app, "user:42")` drops every
  entry carrying the tag. Placeholders resolve from path parameters.
- `gebweb.etag()` response middleware: weak ETags on 200 GET/HEAD
  responses and empty 304 replies to matching `If-None-Match`
  revalidations.

### Ops bundle

- `gebweb.useOps(app, probes)` mounts the production endpoint bundle:
  liveness + readiness probes (as `useHealth`) plus a Prometheus
  `/metrics` endpoint (`gebweb.useMetrics`) reporting per-route
  request counts, latency sum/count, and an in-flight gauge, labelled
  by route template.
- `gebweb.shutdown(app, {timeoutMs})` drains gracefully: readiness
  flips to 503 ("draining"), in-flight requests finish within the
  deadline, then the listener closes and `gebweb.serve` returns.
  `gebweb.isDraining(app)` lets workers and schedulers exit cleanly.
  `gebweb.cli` performs a graceful drain on SIGINT / SIGTERM.
  Requires geblang >= 1.18.0 (`http.wait`).

### Security and robustness

- Request bodies are capped at 10 MB by default: oversize requests get
  a 413 Problem Details response before routing, and the cap forwards
  to the HTTP server (`maxBodyBytes`) so oversize uploads are cut off
  at the socket. `gebweb.useMaxBodyBytes(app, n)` adjusts or disables
  (0) the cap; `@MaxBody(bytes)` tightens it per route. Requires
  geblang >= 1.18.0 for the server-level cut-off.
- `@Cache` on authenticated routes: authentication now runs before the
  cache lookup (a hit no longer bypasses auth), and the cache key
  varies on `Authorization` and `Cookie` automatically, so one user's
  cached response is never served to another. Anonymous routes keep
  the cache-first fast path.
- Rate limiters sweep token buckets that have fully refilled, bounding
  limiter memory under client-key churn. The per-route limiter keys on
  the engine-resolved client IP (trusted-proxy aware) instead of
  falling back to the spoofable raw `X-Forwarded-For` header.
- Apps with no `registerPerRequest` bindings skip DI request-scope
  setup per request.

### Standard server entrypoint

- `--http off|redirect|serve` (GEBWEB_HTTP / opts.http) controls the
  plain-HTTP port while TLS is active: nothing, a 301 redirect to the
  TLS host (path + query preserved), or the full app on both ports.
  Defaults keep prior behaviour (autocert: redirect; self-signed:
  off). All listeners the entrypoint starts - including redirect and
  dual-port ones - are tracked for graceful drain.
- `--cert-out FILE` (GEBWEB_CERT_OUT / opts.certOut) writes the
  self-signed server certificate PEM to a file so it can be added to
  the developer's local trust store; `gebweb.cli.writeCertFile` is
  the programmatic form.
- `gebweb.cli(app, opts)` serves an app with a shared operational
  surface: `--port` / `--tls-port` / `--host` flags with `GEBWEB_*`
  environment fallbacks and `opts` defaults, `--domain` for LetsEncrypt
  autocert (with an HTTP-to-HTTPS redirect listener), `--self-signed`
  for local HTTPS with a generated certificate, `--no-tls`, and
  `--help`. Prints a "serving ... Ctrl+C to stop" banner and exits
  cleanly on SIGINT / SIGTERM. Requires geblang >= 1.18.0.

### Fixes

- Path parameters bound by the name heuristic coerce to the declared
  parameter type (int, decimal, bool) the same way `@PathParam` always
  has, instead of failing overload selection with a raw string.
- Handler parameters with declared defaults bind their default when the
  request omits the value (query, `@QueryParam`, and `@Header` sources)
  instead of answering 400. Nullable parameters keep binding null.
  Defaults must trail the bound parameters (a defaulted parameter
  followed by a non-defaulted one still requires the value).
- Qualified decorator forms (`@gebweb.Get`, aliased `@gw.Post`, and the
  rest of the routing, auth, cache, streaming, jobs, events, messaging,
  scheduler, and parameter-binding decorators) now register exactly
  like the bare forms. Previously they were accepted by the compiler
  but silently ignored by discovery.

### Dev profiler bar

- `gebweb.useProfilerBar(app)` injects a collapsible profiler toolbar into HTML
  responses. It shows total request time, a timeline of recorded Server-Timing
  entries, memory (heap delta and peak), and request info (method, path, status,
  content-type). Each panel expands on click.
- Handlers feed the timeline via `gebweb.recordTiming(request, label,
  durationMs)`; the bar also renders standalone with an empty timeline when none
  are recorded.
- Enabled in non-prod environments by default (gated on `GEBWEB_ENV`, which
  defaults to `prod`); pass `{"enabled": true}` to force it on. Mounting in prod
  is a no-op with no registered middleware.
- Only HTML responses are touched; JSON and other non-HTML responses pass
  through unchanged.
- Requires geblang >= 1.14.0.

## 1.3.0

### Asset pipeline and bundling

- `gebweb build` now compiles, minifies, and embeds assets and templates into
  the single-binary release. Declare an `assets:` block in `geblang.yaml`
  (`sourceDir`, `outDir`, `entryPoints`, optional `templatesDir`/`publicDir`)
  and the build bundles JS/TS/JSX/CSS via esbuild, compiles SASS via dart-sass,
  minifies HTML templates (preserving `{{ }}` and `{% %}`), and embeds the
  compiled output, templates, and public files. The binary is self-contained.
- The view engine and static-asset handler are bundle-aware: a built binary
  serves the embedded copies (resolved via `sys.bundleDir()`), while `gebweb dev`
  and plain `geblang` runs serve from disk unchanged. Application code is
  identical in both cases.
- `gebweb build --no-minify` skips minification; `--no-sass` skips SASS
  compilation when dart-sass is absent (otherwise a `.scss` entry with no
  dart-sass fails the build with an actionable message).
- `gebweb dev` compiles the asset entry points once (unminified) before starting
  so the dev server serves them from disk.

### Offline SwaggerUI

- `gebweb build` downloads the pinned SwaggerUI assets once (cached under the
  user cache dir), embeds them, and serves them from local `/docs/...` routes,
  so the built binary's API docs work offline with no CDN dependency. Dev still
  loads SwaggerUI from the CDN. `--no-swagger` skips embedding.

### Docker and Compose generation

- `gebweb docker` generates a `Dockerfile` and `compose.yaml`; `gebweb build
  --docker` builds the binary first, then generates them. The Dockerfile copies
  the host-built static binary into a distroless image and wires `GEBWEB_PORT`.
- `compose.yaml` runs the app with the port and `.env` wired in, plus an
  optional database service for the chosen `--db`: sqlite (named volume, no DB
  service), postgres, pgvector (`pgvector/pgvector:pg16`), or mysql, each with a
  healthcheck and named volume.
- Generation never overwrites an existing `Dockerfile` / `compose.yaml` without
  `--force`.

### Project wizard

- `gebweb new` is now an interactive wizard: it prompts for project name, type
  (app vs API), database (sqlite/postgres/pgvector/mysql), Docker, and port,
  with flags and `--yes` for non-interactive/CI use. It scaffolds a buildable
  entry module, `.env`, a sample controller + model + repository, a TestClient
  suite, a `.gitignore`, and (for app) a template plus a CSS/TS asset wired
  through the asset pipeline; `--docker` also emits the Docker files.
- `gebweb build` now passes the entry as a module name to `geblang build`
  (previously a file path, which failed to resolve), so building a project
  works. Scaffolded entries are `module` files that `export func main`, run
  directly under `gebweb dev`, and build with `gebweb build`.

## 1.2.0

The HTTP layer release: rich Request and Response objects everywhere, plus
TLS / mutual TLS / trusted proxies exposed through `gebweb.serve`. This line
has breaking changes to the request/response contract.

### Rich Request and Response (breaking)

- Handlers receive a `gebweb.Request` object: `req.method()`, `req.path()`,
  `req.scheme()`, `req.isSecure()`, `req.host()`, `req.clientIp()`,
  `req.clientCert()`, `req.header(name)`, `req.cookie(name)`, typed query
  getters (`req.query`, `req.queryInt`, `req.queryBool`, `req.queryAll`),
  `req.isJson()`, `req.text()`, `req.json()`, route params
  (`req.routeParam(name)`, `req.routeParams()`), plus framework context
  (`req.locale`, `req.tenant`, `req.user`, `req.csrfToken`, `req.cspNonce`). It
  stays index-compatible (`req["headers"]`) for migration.
  Declare a handler parameter as `gebweb.Request` to receive it.
- Controller response builders (`json`/`html`/`text`/`created`/`accepted`/
  `noContent`/`redirect`/`problem`/`view`/`partial`/`back`) return a
  `Response`; handlers may also return one directly (`http.response(body,
  status)`, `http.jsonResponse(value, status)`, `http.redirect(url, status)`).
  Response header names are canonicalized.
- Middleware (`before`/`use`/`after`) receive a `gebweb.Request` and (for
  response-phase) a `Response`; the built-in factories (`cors`,
  `securityHeaders`, `requestId`, `requestLog`, `compress`, `rateLimit`) and
  the framework's own middleware were rewritten onto the objects.
- Authenticators (`useAuthenticator`/`useApiKeyAuth`/`useSessionAuth`), the
  docs guards, and `oidcLoginUrl` now receive a `gebweb.Request`.

### TLS and deployment

- `gebweb.serve`/`gebweb.listen` forward TLS options to the server: native
  HTTPS (`tls: {cert, key}` or `selfSigned`), automatic certificates
  (`tls: {autoCert: "host"}`, ACME / Let's Encrypt), HTTP/2 over TLS, and
  mutual TLS (`tls: {clientCa, clientAuth}`) with the verified peer cert on
  `req.clientCert()`.
- `trustedProxies` server option makes `req.clientIp()`/`scheme()`/`host()`
  honour `X-Forwarded-*` only from trusted peers.

### API versioning

- `@ApiVersion("v2")` on a controller prefixes its routes with `/v2` and groups
  them under a `v2` tag in OpenAPI; a method-level `@ApiVersion` overrides the
  controller's. Routes without it are unchanged.
- `@Deprecated` (on a method or controller) emits a `Deprecation: true` response
  header; `@Deprecated("<date>")` also emits a `Sunset` header and an `x-sunset`
  field on the OpenAPI operation.

### Concurrency

- gebweb is now safe under concurrent load (the production VM serves each
  request on its own goroutine). The DI container's per-request scope and
  cycle-detection state are keyed per goroutine, the singleton cache uses
  double-checked locking, and the view-engine template cache is mutex-guarded;
  the rate limiter and `MemoryStorage` moved to a thread-safe `store.Store`
  (atomic token bucket), and `MemoryMailer` is mutex-guarded. Previously a
  gebweb app could crash under concurrent requests (`concurrent map writes`).
  Share mutable state across requests through a `store.Store` or a backing
  store, not a plain captured container.

### Internal

- gebweb's own outbound calls (SSO, webhooks) and the generated OpenAPI client
  use the request builder and the rich `Response`.

## 1.1.1

### Fixes

- `broadcast.Hub` is now goroutine-safe. The subscriber set is guarded by a
  mutex, so concurrent connection handlers can `join`, `leave`, and
  `broadcast` at once without racing; broadcasts snapshot the subscribers and
  send outside the lock, so a slow connection never blocks membership changes.

## 1.1.0

Production essentials. The 1.1 line fills in the gaps a 1.0 SaaS
app routinely needed external libraries for: localisation,
multi-tenancy, health probes, SSO, outbound webhooks, soft
delete, response caching, and timing observability.

### Internationalisation (i18n)

- `gebweb.useI18n(app, opts)` mounts a request-phase middleware
  that resolves the active locale from URL prefix (`/de/...`),
  sticky cookie, and `Accept-Language` header. The matched URL
  prefix is stripped before route matching so routes stay
  locale-agnostic.
- `gebweb.Locale` is injected into handlers as a typed parameter.
- `gebweb.Translator` is injected the same way once a catalog is
  loaded. Catalogs are YAML files at `messages/<tag>.yaml` with
  nested keys flattened to dotted strings (`auth.login.title`).
- `gebweb.t(app, locale, key, args)` is the programmatic surface;
  templates get a `t(key, args)` view helper auto-bound to the
  request locale.
- Pluralisation: catalog entries with `one` / `other` (CLDR
  variants `zero`, `two`, `few`, `many` per locale) are selected
  by the `count` arg. Hand-coded rules for en, de, fr, es, it,
  pt, ru, pl, ar, zh, ja, ko; unknown languages fall back to
  English.
- Validation error localisation: `@Assert.*` failures are
  translated through `validation.<code>` keys with `{field}` and
  rule-specific params; the raw English message stays as the
  fallback.
- Locale-aware number and date formatting via
  `i18n.formatNumber`, `i18n.numberSeparators`, `i18n.formatDate`
  (short and long styles).

### Multi-tenancy

- `gebweb.useTenant(app, resolver, opts)` mounts a request-phase
  middleware that resolves the active tenant via a user-supplied
  callable. `opts.required` (default true) short-circuits with a
  400 Problem Details when resolution returns null.
- `gebweb.Tenant` is injected into handlers as a typed parameter.
- Helpers for shared-schema tenancy: `gebweb.stampTenant(entity,
  tenant)` writes `entity.tenant_id`, `gebweb.tenantOwns(entity,
  tenant)` guards reads, and `gebweb.scopedQuery(query, tenant)`
  appends `tenant_id = ?` to a query.Query.

### Health checks

- `gebweb.useHealth(app, instances, opts)` mounts `/healthz`
  (liveness) and `/readyz` (readiness) endpoints and discovers
  every `@HealthCheck(name, kind, timeout)` method on the
  supplied instances.
- Each probe runs under a per-probe timeout (default 5 s);
  failures and time-outs aggregate into a 503 JSON response with
  per-probe status and duration.

### Security headers and CSP nonce

- The 1.0 `gebweb.useSecurity(app, opts)` surface is now
  documented (`docs/27-security.md`): set
  `opts.csp.scriptSrc = ["'self'", "'nonce'"]` to mint a fresh
  per-request nonce, splice it into the `script-src` directive,
  and expose it to templates as the `cspNonce` view variable.

### OIDC client

- `gebweb.useOidc(app, opts)` mounts callback routes for one or
  more OAuth2 / OIDC providers at `/auth/<provider>/callback`.
- Provider presets: `gebweb.oidcGoogle(clientId, secret)`,
  `gebweb.oidcGithub(clientId, secret)`, `gebweb.oidcGeneric({...})`.
- Authorization-code-with-PKCE flow with the verifier carried
  through an HMAC-signed state cookie; on success the framework
  validates the `iss` / `aud` / `exp` claims, invokes
  `opts.userResolver(claims, provider)` to build the session
  data, and writes the session via the configured store.
- ID-token signature verification against the provider's JWKS is
  out of scope for 1.1; the response is trusted as authentic
  because it was returned over TLS by a direct POST to the
  provider's token endpoint. JWKS verification is planned for
  1.2.

### Outbound webhooks

- `gebweb.useWebhooks(app, opts)` mounts a job-queue-backed
  delivery pipeline; requires a prior `useJobs(...)` call.
- `gebweb.subscribeWebhook(app, event, url, secret)` / `unsubscribeWebhook`
  manage in-memory subscriptions; `gebweb.dispatchWebhook(app,
  event, payload)` enqueues one job per matching subscription.
- Outgoing requests are signed with HMAC-SHA256 over the body
  and carried in the `X-Gebweb-Signature` header by default
  (configurable name and pluggable `opts.signer` callable).
  `X-Gebweb-Timestamp` accompanies every send.
- Failures retry under the job queue's backoff schedule
  (`1s, 5s, 30s, 2m, 10m`). After the final attempt
  `opts.deadLetter(event, payload, lastError)` is called when
  supplied.
- `gebweb.verifyWebhookSignature(body, secret, header)` is the
  constant-time receiver-side verifier.

### Soft delete

- `gebweb.markDeleted(entity)` stamps `entity.deleted_at` with
  the current Unix time; `gebweb.restore(entity)` clears it;
  `gebweb.isDeleted(entity)` is the predicate.
- Query helpers: `gebweb.excludeDeleted(q)` appends
  `deleted_at IS NULL`, `gebweb.onlyTrashed(q)` appends
  `deleted_at IS NOT NULL`, `gebweb.withTrashed(q)` is a
  pass-through that documents intent at admin call sites.

### ETag and conditional GET

- `gebweb.useEtag(app, opts)` mounts a response-phase middleware
  that computes a weak SHA-256 ETag for every eligible 2xx
  response and rewrites the response to 304 when the request's
  `If-None-Match` matches. Skips error responses, empty bodies,
  and bodies outside the configured `minBytes` / `maxBytes`
  window.

### Server-Timing

- `gebweb.useServerTiming(app)` mounts middleware that emits a
  `Server-Timing` header populated from a per-request timing
  list. `gebweb.recordTiming(request, label, ms)` and
  `gebweb.measureTiming(request, label, fn)` append entries.

### Engine-level changes that ride with 1.1

- The web request handler now runs every app-level
  before-middleware once against the original request before
  route matching. Middleware can rewrite `request["path"]` and
  have routes match the rewritten value. Path parameters are no
  longer present on the request dict during before-middleware
  execution; that surface is a routing concern.
- A subclass whose name matches its parent's and whose
  constructor forwards via `parent(...)` no longer crashes on
  the evaluator with `no matching overload`. Facade re-exports
  in `gebweb/src/gebweb.gb` use this pattern routinely.
- `import X;` followed by a top-level `func X(...)` is now a
  compile-time error on both backends. The VM used to silently
  let the function declaration shadow the import. Use
  `import X as Y;` when the local name is taken.

## 1.0.2

Bug fixes.

- Error handling: job, scheduler, message, and event handlers, plus
  request body/parameter binding and the auto-CRUD resource, now catch
  the full `Error` hierarchy. Previously they caught only `RuntimeError`,
  so a handler throwing `IOError` (a network/DB failure) escaped the
  retry/aggregation path, and a malformed JSON body produced a 500
  instead of a 400.
- CSRF: a custom `cookieName` passed to `useCsrf` is now honoured by
  token validation. Previously validation read a hardcoded cookie name,
  so a custom name rejected every unsafe request with 403.
- `jwt.decode` returns null on a malformed token instead of throwing.

## 1.0.1

- Expanded CLI help text; documented the OpenAPI client generator.
- Fixed scheduler error logging.

## 1.0.0

Initial public release. Gebweb is a typed, decorator-driven web
framework for Geblang, modelled on FastAPI / Symfony / API Platform.
The 1.0 surface covers:

### Routing and request handling

- Decorator-driven routing: `@Get`, `@Post`, `@Put`, `@Patch`,
  `@Delete`, `@Route(method, path)`; controller-level `@Prefix`.
- Typed handler signatures with automatic parameter binding from
  the path, query string, body, or request headers.
- Explicit parameter decorators that override the binding
  heuristic: `@PathParam("name")`, `@QueryParam("name")`, `@Body`,
  `@Header("Header-Name")` (case-insensitive lookup).
- Raw-request escape hatch: a single `dict<string, any>` /
  `Request` parameter receives the request unchanged.

### Validation and serialization

- `@Assert.*` validator chain (Email, NotBlank, Length, Range,
  Pattern, Choice, plus custom validators via
  `gebweb.registerAssertion`).
- `@Groups` serialization filtering: declare read / write groups
  per field, render each response under the appropriate view.
- Validation failures become RFC 7807 Problem Details (422) for
  JSON clients; HTML clients get a 303 redirect with submitted
  body and per-field errors stashed in the session.

### Responses

- Automatic JSON wrapping of dict / list / instance returns.
- `gebweb.html`, `gebweb.htmlView`, `gebweb.file`, `gebweb.stream`,
  `gebweb.redirect` helpers.
- `HttpException` family (`BadRequestError`, `NotFoundError`,
  `ConflictError`, ...) for explicit failure responses.

### Authentication and authorization

- Pluggable `gebweb.useAuthenticator(app, UserClass, fn)`; bearer
  / API-key / session strategies via `gebweb.useApiKeyAuth` and
  `gebweb.useSessionAuth`.
- JWT helpers: `gebweb.jwtSign`, `gebweb.jwtVerify` (HS256 /
  HS384 / HS512 / RS256 / RS384 / RS512 / ES256 / ES384 / ES512).
- `@Auth`, `@RequiresRole("admin", ...)`,
  `@RequiresPermission("widgets.write")` decorators.
- OpenAPI security schemes auto-published; `bearerAuth` default,
  `gebweb.useSecurityScheme` for API keys / OAuth2 / HTTP basic.

### Data layer

- `Repository<T>` interface with `@ApiResource` auto-CRUD that
  wires up list / get / create / update / delete handlers from
  the repository.
- Query DSL: `gebweb.eq` / `neq` / `gt` / `ge` / `lt` / `le` /
  `like` / `in_` / `isNull` / `notNull` / `raw`, composable with
  `.and` / `.or` / `.not`, threaded through
  `gebweb.Query("table").where(...).orderBy(...).limit(n)
  .offset(m).select(cols) / count() / delete()`.
- Offset (`Page<T>`) and cursor (`CursorPage<T>`) pagination.
- Schema migrations via `gebweb migrate <create|up|down|status>`
  against sqlite / postgres / mysql.

### Server-rendered UX

- CSRF protection (`gebweb.useCsrf`, `@CsrfExempt`) with
  JWT-signed tokens read from `_csrf` form field or
  `X-CSRF-Token` header; current token published to templates as
  `{{ csrf }}`.
- Session-backed flash messages (`gebweb.flash`,
  `{{ flashes }}`) with one-shot semantics.
- Form-state rehydration on validation failure: submitted body
  and error map preserved across the post-redirect-get with
  `{{ old("field") }}` and `{{ errors("field") }}`.
- Static asset pipeline with content-hash fingerprinting:
  `gebweb.useStaticAssets(app, dir)` plus the `asset` view filter.
- Security headers (`gebweb.useSecurity`): X-Content-Type-Options
  / X-Frame-Options / Referrer-Policy by default; opt-in CSP with
  per-request nonce expansion; opt-in HSTS.

### Views

- Geblang-native Twig-style template engine
  (`gebweb.useViews(app, dir)`, `gebweb.view(app, name, ctx)`)
  with `{{ var|filter }}`, `{% if %}`, `{% for %}`, `{% extends %}`
  + `{% block %}`, `{% include %}`, `{# comment #}`, inline
  ternaries (`a ? b : c`), and `is [not] defined / null / empty`
  tests.
- 17 built-in filters; auto HTML-escape by default; custom
  filters via `gebweb.registerFilter`.
- Per-request view context injection via
  `gebweb.registerViewContext(app, name, fn)`; framework-supplied
  injectors for `csrf`, `flashes`, `old`, `errors`, `cspNonce`,
  and `asset`.

### Streaming and uploads

- `@WebSocket` and `@Sse` decorators for streaming endpoints.
- Multipart file uploads bound as `UploadedFile` or
  `dict<string, UploadedFile>` handler parameters;
  `UploadedFile.saveToStorage` for direct hand-off to the
  storage abstraction.

### Dependency injection

- Constructor injection with autowiring through
  `gebweb.app([Controllers...])`.
- `gebweb.register(app, Type, factory)`,
  `gebweb.registerInstance(app, Type, instance)`,
  `gebweb.registerPerRequest(app, Type, factory)`.
- `@Param("key")` constructor parameter decorator pulls primitive
  config (db URLs, secrets, feature flags) from
  `gebweb.parameter(app, key, value)`; class and parameter deps
  coexist in the same constructor.
- `di.registerInterfaceInstance(c, "Pkg.IfaceName", instance)`
  registers an instance for an interface-typed constructor
  parameter. The framework uses this internally so any wired
  service exposed as an interface (e.g. `llm.Client`) resolves
  automatically when a handler constructor depends on it.

### Declarative configuration: services.yaml

- `config/services.yaml` is auto-loaded by `gebweb.app()` when
  present. Top-level sections: `imports`, `parameters`,
  `services`, `bindings`.
- Parameters support `%env(NAME)%`, `%secret(name)%`, `%ref%`
  cross-references, and `%%` escapes. Single-token strings
  preserve the referenced value's native type.
- Services entries support `class:`, `args:` (with literals,
  `%marker%` interpolation, and `@service-ref`), `tags:`,
  `shared:` (singleton vs transient), and `aliases:`. A bare
  `"@target"` string registers an alias.
- `@Service("custom.id")` decorator registers a class for
  discovery; `gebweb.service(app, id)`, `gebweb.hasService`,
  `gebweb.serviceIds` are the matching read API.
- `bindings:` maps an interface name to a service id;
  `di.bindInterface(c, name, id)` is the programmatic surface.
  Single-implementation interfaces auto-bind on first resolve;
  multi-implementation interfaces without a binding throw at
  warm-up with the candidates listed.
- Tags: `gebweb.taggedServices(app, tag)` returns instances in
  registration order, `gebweb.taggedServiceIds(app, tag)`
  returns ids without resolving, `gebweb.tagsForService(app, id)`
  introspects.
- Per-environment overlays: `services_${GEBWEB_ENV}.yaml`
  alongside the base file merges on top. `gebweb.currentEnv()`
  exposes the active name (defaults to `prod`).
- Imports: `imports:` directive supports `optional: true` for
  files that may be absent; cycles throw at load time.

### Encrypted secrets vault

- `gebweb.useSecrets(app, provider)` wires a `SecretsProvider`
  so `%secret(name)%` markers in YAML resolve. Pluggable
  interface; custom backends (Vault, AWS Secrets Manager, etc.)
  ship as user-side classes implementing `getSecret` /
  `hasSecret`.
- Built-in `gebweb.encryptedFileSecrets()` provider reads
  `config/secrets.enc` (AES-256-GCM, base64, 80-col chunked,
  PEM-style markers) using a 32-byte key from
  `GEBWEB_SECRETS_KEY` (base64 env var, wins when set) or
  `config/secrets.key`.
- `gebweb secrets <init|edit|set|get|list>` CLI manages the
  vault: generates the AES-256 key, encrypts an empty vault,
  opens `$VISUAL` / `$EDITOR` on a JSON pretty-print of the
  current vault for interactive editing, or operates non-
  interactively for CI.

### Background work

- Background jobs: `@Job("name")` handlers,
  `gebweb.enqueue(app, name, payload)`,
  `gebweb.useJobs(app, conn)`, retry with exponential backoff,
  multi-worker safe via atomic conditional updates.
- Scheduled tasks: `@Scheduled("0 3 * * *")` with leader
  election so multiple worker processes don't double-fire.
- In-process event bus: `@On("user.created")`,
  `gebweb.publish(app, "user.created", payload)`.
- Message brokers: `@OnMessage("orders")` handlers with
  pluggable backends (RabbitMQ / STOMP / SQS / SNS / Kafka topics +
  queues); `gebweb.useMessageQueue`, `gebweb.useMessageTopic`,
  `gebweb.runMessageWorker`.

### Integrations

- Mailer abstraction (`gebweb.Mailable`, `gebweb.useMailer`,
  `gebweb.send`) with SMTP / AWS SES / memory / log transports; async
  send via the job queue when one is configured.
- File storage abstraction (`gebweb.useStorage`,
  `gebweb.put` / `get` / `storageExists` / `storageDelete` /
  `storageUrl`) with memory / local disk / S3 (sigv4, also
  works against MinIO / R2 / B2) backends.
- Response caching via `gebweb.useCacheStore(app, store)` and
  `@Cache(ttl, vary)` per route.
- LLM client (`gebweb.useLlm`, `gebweb.llmClient`) wrapping the
  stdlib `llm` module: one Geblang interface for chat completions,
  text embeddings, image analysis, and image generation across
  OpenAI, Anthropic, and AWS Bedrock. The registered client is
  resolvable through DI autowiring (constructor params typed
  `llm.Client` are injected automatically) and via the
  `gebweb.llm(app)` getter for non-DI call sites.

### Security policies

- Per-route `@RateLimit(perSecond, burst)`, `@Cors({...})`.

### OpenAPI 3.1 + Swagger UI

- Auto-generated spec at `/openapi.json` from handler
  signatures; SwaggerUI mounted at `/docs`.
- `@Tag("group")`, `@Summary`, `@Description` flowing into
  OpenAPI per-operation and per-parameter fields.
- `@ApiResponse(status, description)` for explicit additional
  responses.

### Middleware

- `gebweb.use` (response phase) / `gebweb.before` (request
  phase) / `gebweb.after` (after phase) hooks.
- Built-in middleware factories: `cors`, `securityHeaders`,
  `requestId`, `requestLog`, `compress`, `rateLimit`.

### Plugins

- `gebweb.plugin(app, instance)` install hook and `Plugin`
  base class; sibling packages plug in cleanly.

### CLI

- `gebweb new <name>` scaffolds a new project.
- `gebweb dev` runs the project with file-watch hot-reload.
- `gebweb build` produces a release binary.
- `gebweb routes` prints the route table.
- `gebweb generate <controller|dto|repository|resource> <Name>`
  scaffolds boilerplate.
- `gebweb generate client <spec> <Name>` generates a typed HTTP
  client from an OpenAPI 3.x spec (YAML or JSON): one DTO per
  component schema, one method per operation, automatic auth
  handling for bearer / basic / apiKey (header, query, or cookie)
  security schemes.
- `gebweb migrate <create|up|down|status>` runs schema
  migrations.
- `gebweb worker` runs the background-job + messaging worker;
  `--job` / `--handle` flags filter to a subset of work so
  different servers can drain different pools.

### Testing

- `gebweb.TestClient(app)` for in-process request dispatch;
  `client.get` / `post` / `put` / `delete` / `request` /
  `multipart`; `r.assertStatus`, `r.json`, `r.text`.
- Integrates with the `test.Test` base class.
