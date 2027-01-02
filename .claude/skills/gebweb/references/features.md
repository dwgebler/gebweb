# Gebweb feature catalogue

<!-- doctest:strict -->

Every Gebweb 1.15.1 feature beyond routing, binding and data. Most features
turn on with a section in `config/services.yaml` (the section is the `use*`
function name without `use`, so `session:` equals `gebweb.useSession(app)`),
and the same `use*` call works in code. Read the linked chapter before using a
feature: the option tables live there.

## Security and identity

| Feature | Turn on | Main API | Manual |
|---|---|---|---|
| Authentication | `auth:` (`user`, `jwt`, `apiKey`, `session`, `authenticators`) | `gebweb.useAuth(app, User, [authenticators])`, `jwtAuthenticator(key, fromClaims, opts)`, `apiKeyAuthenticator`, `sessionAuthenticator`, `gebweb.authenticate(app, req)` | [auth](https://geblang.com/gebweb/docs/auth.html), [authentication](https://geblang.com/gebweb/docs/authentication.html) |
| Route gates | decorators | `@Auth`, `@RequiresRole("admin")`, `@RequiresPermission("x")`, `@RequiresVerified`, `@Public`; inherited by subclasses, the nearest class with `@Public` or a gate decides; a parameter typed as the user class receives the user | [auth](https://geblang.com/gebweb/docs/auth.html#gating-routes) |
| Policies | `@Policy(Type)` methods on a discovered class | `@Can(action, Type)`, `gebweb.can(app, req, action, subject)`, `gebweb.authorize(...)` | [auth](https://geblang.com/gebweb/docs/auth.html#authorization-policies) |
| JWT | - | `gebweb.jwtIssue(key, claims, ttl, {"alg": ...})`, `gebweb.jwtVerify(key, token, opts)`; HS*, RS*, ES*, EdDSA; HS256 is the default | [auth](https://geblang.com/gebweb/docs/auth.html#signed-tokens-jwt) |
| JWKS endpoint | `jwks:` | `gebweb.useJwks(app, keys, opts)` | [auth](https://geblang.com/gebweb/docs/auth.html#publishing-keys-jwks) |
| Account flows | `auth_flows:` | sign-up, email verification, password reset, remember-me, 2FA, lockout | [account-flows](https://geblang.com/gebweb/docs/account-flows.html) |
| OIDC / OAuth2 sign-in | `oidc:` | `gebweb.useOidc`, `oidcLoginUrl`, `oidcGeneric` (PKCE) | [oidc](https://geblang.com/gebweb/docs/oidc.html) |
| Sessions | `session:` | `gebweb.useSession(app)`, `gebweb.sessionStore(app)`; memory, database or Redis stores | [session-stores](https://geblang.com/gebweb/docs/session-stores.html) |
| Forms | `views:` | `gebweb.Form<Input>` parameter: `isValid()`, `data()`, `errors()`, `addError(field, msg)`, `fill(input)`; `{{ renderForm(form, "Send") }}` or `formStart`/`formRow`/`formEnd`; `@Field("Label", help:, widget:, choices:, placeholder:, attrs:)`; names `address.city`, `lines[0].sku`; override `templates/form/*.html` | [forms](https://geblang.com/gebweb/docs/forms.html), [drawing-forms](https://geblang.com/gebweb/docs/drawing-forms.html) |
| Form files | in code | a `gebweb.UploadedFile` (or list) field with `@Assert.fileSize("5 MB")`, `@Assert.fileType("image/png")` (checked on content) | [forms](https://geblang.com/gebweb/docs/forms.html#files) |
| Multi-step forms | `views:`, `session:` | `gebweb.Wizard<Signup>` on a route ending `{step}`; each field of `Signup` is a step's input class; `form()`, `advance()`, `isLast()`, `data()`, `finish(url)`, `progress()`; secrets and files only in the last step; `gebweb.useWizards(app, store, {"ttl":, "maxBytes":})` | [multi-step-forms](https://geblang.com/gebweb/docs/multi-step-forms.html) |
| CSRF | `csrf:` (`secret`) | a hidden `_csrf` input with `{{ csrf }}` in forms; `@CsrfExempt` on a handler or controller | [csrf](https://geblang.com/gebweb/docs/csrf.html) |
| Flash messages | needs a session | `this.flash(req, response, category, msg)`, `this.redirectWithFlash(req, loc, category, msg)`; templates read `flashes.<category>` | [flash](https://geblang.com/gebweb/docs/flash.html) |
| Security headers, body limit | `security:` (`routes:` per path prefix), `maxBodyBytes:` | `gebweb.useSecurity(app)`, `@Security({...})` per controller or handler (wins over prefixes, handler over class, `false`/`null` turns a header off), `gebweb.securityHeaders(opts)`, `@MaxBody(bytes)` | [security](https://geblang.com/gebweb/docs/security.html) |
| Web application firewall | `waf` / `abuseGuard` sections or code | sections or `gebweb.useWaf(app, opts)` / `useAbuseGuard`; hook classes `WafCheck`, `WafMatchHook`, `ClientKey`, `BanDetailHook` (key and ban details) or `BanHook` (key only); a hit has `rule`, `action`, `target`, `field`, `match` (masked for secret names, add more with `mask`) and unmasked `value`; `onBan(key, ban)` on both guards; `wafRuleSet` / `wafCheck`; `blocklist: true` feeds `gebweb.blocklist(app)`; factory `gebweb.before(app, gebweb.waf(opts))`; `ruleSets`, `customChecks`, `rules`, `targets`, `actions`, `scopes`; `@Waf({...})` per route (skip/rules/targets/actions/exclusions), a handler's replacing its controller's; `maxScanBytes` defaults to 256 KiB, and a body over it whose `Content-Type` is JSON (`application/json`, `+json`) or urlencoded, or any body to a route that binds `@Body` (multipart too, unless the route also takes a `dict<string, gebweb.UploadedFile>`; needs `"routes": app` with the factory), gets 403 in every `mode` (other bodies, such as uploads, log) unless the `scanLimit` action is set: `@Waf({"actions": {"scanLimit": "log"}})` on the route (needs `"routes": app` with the factory), a scope, app-wide `actions`, or a larger `maxScanBytes`; field exclusions also cover a field's raw multipart part; a served app answers 400 for `%2f`, `%5c` or dot-segment paths before the WAF runs; `gebweb.bans(app)` to list and lift bans | [waf](https://geblang.com/gebweb/docs/waf.html) |
| Signed URLs | `signedUrls:` | `gebweb.signedUrl(app, routeOrPath, params, ttl)`, `verifySignedUrl`, `requireValidSignature`; `@ValidSignature` on a controller also guards its subclasses' routes | [signed-urls](https://geblang.com/gebweb/docs/signed-urls.html) |
| Secrets | `secrets:` and `%secret(NAME)%` | `gebweb secrets` CLI, per-environment encrypted files | [services-yaml](https://geblang.com/gebweb/docs/services-yaml.html#secrets) |
| Multi-tenancy | `tenant:` | `gebweb.useTenant(app, resolver)`, `gebweb.Tenant` parameter, `scopedQuery`, `tenantOwns`, `stampTenant` | [multi-tenancy](https://geblang.com/gebweb/docs/multi-tenancy.html) |

Gotchas: `jwtAuthenticator` requires `allowedAlgs`; pass `{"alg": "RS256"}`
to `jwtIssue` for an RSA key, or it signs HS256. A tenant resolver identifies
the tenant but does not authorize the caller for it or filter queries.

## Request pipeline

| Feature | Turn on | Main API | Manual |
|---|---|---|---|
| Middleware | in code | `gebweb.before(app, fn, opts)` (may return a response to stop), `gebweb.use(app, fn, opts)` / `gebweb.after` (adjust the response), `opts` = `{"priority": n, "name": s}` (higher runs earlier before the handler, later after it; app default 0, framework 100-1100), `req.skipMiddleware(names...)`, `gebweb.onRequestEnd(app, fn)` | [middleware](https://geblang.com/gebweb/docs/middleware.html#order-and-priority) |
| Refusal reasons | in code | `request.rejection()` in after-middleware or a `request.finish` listener returns `?gebweb.Rejection` (`source`, `code`, `status`, `detail`); `gebweb.reject(request, source, code, status, detail)` records one for your own guard, which still returns its response | [middleware](https://geblang.com/gebweb/docs/middleware.html#finding-out-why-a-request-was-refused) |
| Middleware classes | decorator | `@Middleware({"priority": n, "name": s})` on a class implementing `gebweb.RequestMiddleware` (`handle(req): ?gebweb.Response`) and/or `gebweb.ResponseMiddleware` (`handle(req, res): gebweb.Response`); registered by `gebweb.discover`, DI-built | [middleware](https://geblang.com/gebweb/docs/middleware.html#middleware-classes) |
| Built-in middleware | in code or sections | `cors`, `requestId`, `requestLog`, `compress`, `rateLimit`, `redisRateLimit`, `abuseGuard`; sections `cors` (origin list), `rateLimit` (memory or redis), `requestContext`, `etag`, `serverTiming`, `admissionControl` | [middleware](https://geblang.com/gebweb/docs/middleware.html#built-in-middleware) |
| Per-route policy | decorators | `@RateLimit(perSecond, burst)`, `@Cors(opts)`, `@MaxBody(bytes)`, `@Middleware(SomeClass, ...)` on a handler or controller; a controller subclass takes `@RateLimit`, `@AuthRateLimit`, `@MaxBody`, `@Waf`, `@Cors` and `@ValidSignature` from the nearest class that has them | [middleware](https://geblang.com/gebweb/docs/middleware.html#per-route-overrides) |
| Response cache | `cache:` | `@Cache(ttl: 60, vary: [...], tags: [...])`, `gebweb.cacheInvalidate(app, tag)`, `useUserScope` for per-user entries | [caching](https://geblang.com/gebweb/docs/caching.html) |
| Idempotency keys | `idempotency:` | `Idempotency-Key` replay for unsafe methods | [caching](https://geblang.com/gebweb/docs/caching.html) |
| Serialization groups | decorators | `@Groups("read")`, `@WriteGroups`, `@SerializedName`, `@NamingStrategy("snake_case")`, `this.json(data, 200, ["admin"])` | [serialization-groups](https://geblang.com/gebweb/docs/serialization-groups.html) |
| File uploads | a `dict<string, gebweb.UploadedFile>` parameter | `file.bytes()`, `size()`, `saveTo(path)`, `saveToStorage(app, name)`; `TestClient.multipart`; a part with a `Content-Transfer-Encoding` other than `7bit`/`8bit`/`binary` gets 400 unless `gebweb.useQuotedPrintableParts(app)` accepts `quoted-printable` | [file-uploads](https://geblang.com/gebweb/docs/file-uploads.html) |
| WebSockets, SSE | decorators | `@WebSocket` (one `web.websocket.Connection` parameter), `@Sse` (returns frames from `web.sse`), `gebweb.Hub`, `gebweb.sseHub(hub)` (live SSE feed of a hub), `broadcast:` for a shared hub across instances; `@Auth` gates answer 401 before the upgrade | [websockets-and-sse](https://geblang.com/gebweb/docs/websockets-and-sse.html) |
| i18n | `i18n:` | `gebweb.Locale` and `gebweb.Translator` parameters, `gebweb.t(app, locale, key, args)`, YAML catalogues | [i18n](https://geblang.com/gebweb/docs/i18n.html) |
| Feature flags | `features:` | `gebweb.flags(app)`; percentage and named-user rollouts | [feature-flags](https://geblang.com/gebweb/docs/feature-flags.html) |
| Static assets | `staticAssets:` | `asset` template filter; `gebweb build` bundles and fingerprints | [assets](https://geblang.com/gebweb/docs/assets.html) |

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

@Controller("/status")
class StatusController {
    @Get("")
    func status(): dict<string, any> {
        return {"ok": true};
    }
}

func maintenance(gebweb.Request req): ?http.Response {
    if (req.header("X-Maintenance") == "1") {
        return http.response("Down for maintenance", 503);
    }
    return null;
}

func stamp(gebweb.Request req, http.Response res): http.Response {
    return res.withHeader("X-Served-By", "app-1");
}

let app = gebweb.app();
gebweb.before(app, maintenance);
gebweb.use(app, stamp);
let client = gebweb.TestClient(app);
let ok = client.get("/status");
io.println("${ok.status} ${ok.headers["X-Served-By"]}");
let down = client.request("GET", "/status", null, {"X-Maintenance": "1"});
io.println("${down.status} ${down.text()}");
```

```text
200 app-1
503 Down for maintenance
```

## Background work

Handler classes are found by discovery only when tagged:
`@Tag("job.handler")`, `@Tag("event.subscriber")`, `@Tag("scheduled")` or
`@Tag("message.handler")`, with `@Job`, `@On`, `@Scheduled` or `@OnMessage` on
their methods. Their constructors are injected like controllers.

| Feature | Turn on | Main API | Manual |
|---|---|---|---|
| Jobs (durable DB queue) | `jobs:` | `@Job("name", unique:, retry:, timeoutMs:, priority:)`, `gebweb.enqueue(app, name, payload, opts)`, `gebweb.cancelJob(app, id)`, `gebweb.runWorker(app, {"drainOnce": true})` in tests, `gebweb.workerCli(app, args)` in a worker entry | [background-jobs](https://geblang.com/gebweb/docs/background-jobs.html) |
| Scheduler | `scheduler:` | `@Scheduled("<5-field cron>")`, `gebweb.tickScheduler(app)`; leader election through the database | [background-jobs](https://geblang.com/gebweb/docs/background-jobs.html#scheduled-tasks) |
| Distributed locks | `locks:` | `gebweb.locks(app)`; memory, database or Redis | [distributed-locks](https://geblang.com/gebweb/docs/distributed-locks.html) |
| Events (in-process, synchronous) | `events:` | `@On("name")`, `gebweb.publish(app, name, payload)`, `gebweb.on(app, name, fn, priority)`, `gebweb.off` | [events](https://geblang.com/gebweb/docs/events.html) |
| Message brokers | `messaging:` (named handles) | `@OnMessage("handle")`, `gebweb.runMessageWorker(app, opts)`, `gebweb.publishMessage(app, name, payload)`; RabbitMQ, STOMP, Kafka, SQS, SNS | [messaging](https://geblang.com/gebweb/docs/messaging.html) |
| Outbound webhooks | `webhooks:` | `gebweb.subscribeWebhook`, `dispatchWebhook`, `verifyWebhookSignature`; delivered by the job worker | [webhooks](https://geblang.com/gebweb/docs/webhooks.html) |

- `gebweb.enqueue` inside a `@Transactional` request on the queue's
  connection joins the transaction. Handlers must tolerate running twice:
  make their effect idempotent (a unique key, `INSERT OR IGNORE`).
- `@Transactional` on a job, scheduled task or message handler rolls back its
  database work when it throws. `gebweb.hasJobs(app)` tells whether a queue is set up.
- `retry` takes a dict (`maxAttempts`, `backoff`: `fixed` / `linear` /
  `exponential`, `baseMs`) or a function `(int attempt) => delayMs`.
- `app.ready` is sent once in every process, workers included; `app.start` only
  where requests are served.
- Events are synchronous and in-process; use a job for work that must
  survive a crash or run elsewhere.
- Worker entry: a module exporting `main(list<string> args): int` that
  returns `gebweb.workerCli(app.build(), args)`; run it with
  `gebweb worker --entry app.worker`.

## Integrations and operations

| Feature | Turn on | Main API | Manual |
|---|---|---|---|
| Mailer | `mailer:` (`smtp://`, `ses://`, `log:`, `memory:`) | `gebweb.Mailable` subclass, `gebweb.send(app, mail)`, `gebweb.mailer(app)`, `memoryMailer` in tests | [mailer](https://geblang.com/gebweb/docs/mailer.html) |
| File storage | `storage:` (`file:DIR`, `s3://`, `memory:`) | `gebweb.put`, `get`, `storageExists`, `storageDelete`, `storageUrl` | [storage](https://geblang.com/gebweb/docs/storage.html) |
| Redis | `redis:` | `gebweb.redisClient(app, name)`; shared by cache, sessions, locks, rate limits | [services-yaml](https://geblang.com/gebweb/docs/services-yaml.html#redis-clients) |
| Outbound HTTP | `httpClients:` | `gebweb.httpClient(app, name)` with retries, timeouts and a circuit breaker (`CircuitOpenError`) | [http-client](https://geblang.com/gebweb/docs/http-client.html) |
| LLM | `llm:` | inject `llm.Client`; `gebweb.llmClient(opts)` | [llm](https://geblang.com/gebweb/docs/llm.html) |
| MCP server | `mcp:` (`provider`, `path`, `auth`, `roles`, `allowedHosts`) | `gebweb.useMcp(app, provider, opts)`; provider is an `mcp.Server` or a DI-built class implementing `gebweb.McpProvider` (`func server(): mcp.Server`); bearer auth required unless `auth: false`; tools read the user from `ctx.auth` | [mcp](https://geblang.com/gebweb/docs/mcp.html) |
| Health, metrics | `health:`, `metrics:`, `ops:` | `/healthz`, `/readyz`, `gebweb.passing()`, `gebweb.failing(msg)`, `gebweb.isDraining(app)` | [health-checks](https://geblang.com/gebweb/docs/health-checks.html) |
| Logging | `logger:` (`level`, `format`, `sinks`) | `gebweb.logger(app)`, `gebweb.requestLogger(req)` | [deployment](https://geblang.com/gebweb/docs/deployment.html) |
| Shutdown hooks | in code | `gebweb.onShutdown(app, name, hook, opts)`, `gebweb.shutdown(app)` | [deployment](https://geblang.com/gebweb/docs/deployment.html) |
| Dev profiler | `profiler:` (`enabled`, `bar`, `keep`, `allowIps`, `token`, `mask`) | on in dev, or `enabled: true` outside prod (enabled + prod/unset `GEBWEB_ENV` refuses to start); per-request profiles (db, http, views, logs, events, cache, mail, security, config) at `/_profiler` for loopback/allowIps/token (in dev a profile's own `/_profiler/TOKEN` link opens it from any address; outside dev the bar and `X-Debug-Token-Link` only go to those clients), `X-Debug-Token` header, bar on full HTML pages with popups listing entries; static asset and public-file responses not profiled; `response.profile()` in tests; `gebweb.measureTiming` | [profiler-bar](https://geblang.com/gebweb/docs/profiler-bar.html) |
| Plugins | in code | a `gebweb.Plugin` subclass with `name()` and `install(app)`, `gebweb.plugin(app, p)`, `gebweb.findPlugin`; `gebweb.handlerTag(app, tag, register)` for handler classes of its own, `section()` with `gebweb.pluginSection(app, name)` for its own configuration section, `gebweb.decoratedMethods(instance, "Name")` | [plugins](https://geblang.com/gebweb/docs/plugins.html) |

## Tutorials

Two complete applications put the features together:
[an event-booking site](https://geblang.com/gebweb/docs/tutorial-event-booking.html)
(server-rendered, sessions, CSRF, mail) and
[a team task board](https://geblang.com/gebweb/docs/tutorial-task-board.html)
(JSON API, JWT, jobs, a TypeScript front end).
