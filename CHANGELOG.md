# Gebweb changelog

## 1.22.0

Requires Geblang 1.58.0 or later.

### Added

- `gebweb.transaction(app, work)` runs a function in one transaction outside a request.
  `gebweb.Database`, repositories and `gebweb.enqueue` join it. It commits when the
  function returns, and rolls back and rethrows when it throws. See
  [Transactions outside a request](docs/06c-transactions.md#transactions-outside-a-request).
- `gebweb.hasJobs(app)` tells whether the app has a job queue.
- `gebweb.handlerTag(app, tag, register)` lets a package have handler classes of its
  own, as jobs and events have: discovery builds every class with the tag and passes the
  instances to `register` before the first request or job. `gebweb.decoratedMethods`
  reads the decorators of their methods, inherited ones included. See
  [Handler classes for a plugin](docs/16-plugins.md#handler-classes-for-a-plugin).
- The `app.ready` event is sent once in every process, workers and the scheduler
  included, before the first request or job. `app.start` is unchanged. See
  [Startup in every process](docs/19-events.md#startup-in-every-process).
- A plugin can have its own section in `config/services.yaml`: add a method
  `section(): dict<string, any>` and read it with `gebweb.pluginSection(app, name)`. See
  [A configuration section of its own](docs/16-plugins.md#a-configuration-section-of-its-own).
- A warning, at startup and in `gebweb doctor`, for a class whose `@Tag` nothing reads,
  such as one that is missing `@Service`.

### Changed

- `@Transactional` on a job, a scheduled task or a message handler, or on its class, now
  takes effect. It had none before. Each run has its own transaction, which rolls back
  when the handler throws; the failure is still recorded and retried. A job that ends
  after its `timeoutMs` rolls back.
- An unknown section in the `config/services.yaml` that `gebweb.app()` loads is reported
  when the app starts, not in `gebweb.app()`, because a plugin may claim it. The message is the
  same.
- A warning, at startup and in `gebweb doctor`, for `@Transactional` on an `@On` event
  handler or its class, where it has no effect because the handler runs in the
  publisher's transaction, and for a job, task or message handler with both
  `@Transactional` and `@NoTransaction`, which runs without a transaction.

### Fixed

- When the COMMIT of a request transaction failed, writes that are meant to survive a
  rollback were lost: session changes, failed sign-in counts, rotated remember-me tokens
  and spent two-factor codes. They are now kept, as on any other rollback.
- When a request signed in by a remember-me cookie failed with an unexpected exception,
  the browser did not get its new cookie. Its next request then counted as a copied token,
  which ended all of the user's sessions and sent `auth.remember_token_reused`. The error
  response now sends the sign-in cookies, also when the COMMIT fails. A session renewed for
  the same user by a request that then fails is kept in the same way.
- A session saved during a password change that rolled back could become valid after the
  user's next password change or sign-out everywhere.
- A request signed in by a remember-me cookie that was revoked meanwhile, for example by
  the handler or by a password reset on another device, no longer gets a new session.
- When an app's own sign-in code saved a new user into the existing session and the
  request then failed, the browser was signed in anyway. That session now ends. See
  [Session stores](docs/24a-session-stores.md#rotation-when-the-signed-in-user-changes).
- When a browser sent two session cookies with the same name, the change to a new session
  id at sign-in looked at the second one, while the session stores use the first.
- Signing out in the request that signed the user in now also revokes the remember-me
  token that request issued.
- When a request answered with an error status after its transaction's `timeoutMs`, the
  client got a 500 instead of that answer, and session changes and failed sign-in counts
  were lost.

## 1.21.0

Requires Geblang 1.58.0 or later.

### Added

- The WAF tells `onBlock` and `gebweb.WafMatchHook` which `field` matched and, in
  `match`, the text around the match. The text of cookies and of fields with names
  such as `password` or `token` is hidden, and `mask` adds names. See
  [the hit](docs/27a-waf.md#trial-rules-and-collect-diagnostics).
- `onBan` for the WAF, as an option and as `hooks.onBan` in the `waf` section. On
  both the WAF and the abuse guard it can take a second parameter with the rule,
  the reason, the path, the count and the ban's length. A `gebweb.BanDetailHook`
  class does the same. Callbacks that take only the key work as before. See
  [Reacting to a ban](docs/27d-bans-abuse-guard.md#reacting-to-a-ban).
- `gebweb.cancelJob(app, id)` cancels a job that is waiting, and asks a running one to
  stop. In a request transaction it only takes effect if the request commits. See
  [Cancelling a job](docs/18-background-jobs.md#cancelling-a-job).
- `gebweb.useErrorPage(app, page)` replaces the plain "Internal Server Error" for a
  handler that threw an unexpected error. The function gets the request, with its id,
  and the error. See [A page for unexpected errors](docs/04-responses.md#a-page-for-unexpected-errors).
- `trustedHeaders` in the `server` section lists headers that only a trusted proxy may
  set, such as `X-Forwarded-User` or `X-Request-Id`. They are removed from any other
  request. `request.viaTrustedProxy()` and the `TestClient` option of the same name go
  with it, and `gebweb new` lists `X-Request-Id`. See
  [Trusted headers](docs/37-deployment.md#trusted-headers).
- The `gebweb_connections_dropped_total` metric counts the connections and requests
  the server refused because of a connection blocklist.

### Changed

- `request.requestId()` returns `""` for an `X-Request-Id` header with characters other
  than letters, digits, `.`, `_` and `-`, or longer than 128, when no `requestContext`
  has given the request an id. It used to return the header as sent.

## 1.20.0

Requires Geblang 1.57.0 or later.

### Added

- `gebweb.Form<ContactInput>` as a handler parameter. The handler runs for every
  form a browser posts, valid or not, and reads `isSubmitted()`, `isValid()`,
  `data()` and `errors()`, adds its own errors with `addError`, and fills an edit
  page with `fill`. Other clients still get the 400 and 422 responses.
- Template helpers that draw a form from its input class: `renderForm`,
  `formStart`, `formRow`, `formLabel`, `formInput`, `formErrors`, `formRows`,
  `formField` and `formEnd`. A file under `templates/form/` replaces the supplied
  template of the same name.
- `@Field` sets a field's label, help, widget, placeholder, attributes and
  choices. Choices can come from a class in the container, and a post with any
  other value is refused, on plain input classes too.
- Form posts fill lists from repeated names, nested classes from names such as
  `address.city`, and rows from names such as `lines[0].sku`.
- `gebweb.UploadedFile`, and a list of them, as a field of an input class, in
  rows and nested classes too. `@Assert.fileSize("5 MB")` and
  `@Assert.fileType("image/png", "image/jpeg")` check it. The type is found from
  the file's content, and `UploadedFile.detectedType()` returns it.
- `gebweb.Wizard<Signup>` as a handler parameter, for a form split over several
  pages. Each field of the input class is a step with its own input class.
  Finished steps are kept in the session, or in a `gebweb.WizardStore` given to
  `gebweb.useWizards`, for an hour and up to 64 KB. Steps cannot be skipped, and
  all are validated again before the last one completes. Other parameters in the
  route, such as `/shops/{shop}/{step}`, give each address its own steps.
- `gebweb generate form Contact` writes an input class, a controller, a page and a
  test.
- A page that shows a submitted form with errors has the status 422, from
  `this.view` and `gebweb.htmlView`. Give a status to send another one. Requests
  from htmx get a 200.
- `client.submitForm(path, fields)` in tests posts a form as a browser does, with
  the CSRF token, lists, rows and files.
- A field whose rule refuses a blank value, such as `@Assert.email`, is drawn as
  `required`.
- `this.redirectLocal(target, fallback)` redirects only to a path on the same site,
  and `gebweb.isLocalPath` checks one.
- `gebweb.safeHtml` marks markup from a template helper as already escaped.

### Changed

- A browser that posts a value of the wrong type goes back to the form with an
  error on the field, as it does for a failed rule. It got a 400 page. Without a
  session, and for other clients, the response is still a 400.
- New projects have a `templates/layout.html` that every page extends, and styles
  for forms. `gebweb generate form` uses that layout.
- A mistake in `config/services.yaml` suggests the name you probably meant. Under a
  `gebweb` command it is one line, with exit status 2.
- The notice that the prod environment loaded a `.env` file is printed once for each
  `gebweb` command, and says how to select development settings.
- Old input keeps every value of a list field. It leaves out fields that the input
  class names as secret, or gives the `password` widget, under any input name.

### Fixed

- `client.form` and `client.multipart` in tests send a list as a repeated name.
  `client.form` sent its printed text.
- A page no longer fails with a 500 while the profiler is on when its view data
  has an object that holds a class.

## 1.19.5

Requires Geblang 1.55.2 or later. Use Geblang 1.56.1 for the full effect of the
idle worker fix.

### Added

- `inProcess: true` in the `scheduler` section, or in `gebweb.useScheduler`,
  runs scheduled tasks inside the web server without a job queue or a worker.
  See [In the web server, without a job queue](docs/18b-scheduled-tasks.md#in-the-web-server-without-a-job-queue).

### Fixed

- Job, scheduler and message workers no longer use CPU while they have nothing
  to do. An app with an idle in-process worker and scheduler used over a quarter
  of a CPU core, and now uses about 3%.

## 1.19.4

Requires Geblang 1.55.2 or later.

### Added

- Signing in returns people to the page they wanted. The `loginPath` redirect
  adds the address as `return_to`, and the account flow routes go there after
  the password and any second factor, instead of to `homePath`. JSON clients
  that send `return_to` get it back as `redirect`. Only paths on the same site
  are accepted. See
  [Returning to the page that was wanted](docs/40a-account-flows.md#returning-to-the-page-that-was-wanted).
- Sign-in with an external provider does the same for a `return_to` parameter on
  the request given to `gebweb.oidcLoginUrl`.

### Changed

- The longest chapters of the manual are split into shorter pages, for example
  [Creating a project](docs/15a-new-projects.md),
  [Secrets](docs/29a-secrets.md) and
  [Tuning the WAF](docs/27e-waf-tuning.md). Longer pages open with a table of
  what you might want to do and where to find it. Old addresses in the online
  manual still work.
- The `loginPath` redirect has a query string, so a test that compares its
  `Location` with the bare path needs updating. This includes `AccountsTest` in
  projects that `gebweb new` created with accounts, which should expect
  `/auth/login?return_to=%2Faccount`. A replacement `login` template needs a
  hidden `return_to` field to use the address; without it, sign-in goes to
  `homePath` as before.
- `auth.logout` is emitted for every sign-out. `user` is null when nobody was
  signed in, for example because the session had expired, so a listener that uses
  `user` must check it.

### Fixed

- `gebweb.runWorker`, `gebweb.runMessageWorker` and `inProcessWorker` refuse an
  option they do not know and list the ones they do. A misspelt `drainOnce`
  made the worker run forever. `pollIntervalMs` was accepted there and ignored;
  set it in the `jobs` section.

## 1.19.3

Requires Geblang 1.55.2 or later.

### Added

- `@NoTransaction` runs a route outside the request-wide transaction of
  `{"all": true}`, for a method, a controller or an `@ApiResource` class. Use it for
  routes that wait for another service, which otherwise hold a database connection
  all that time. See
  [Routes without a transaction](docs/06c-transactions.md#routes-without-a-transaction).

### Fixed

- A client declared under `httpClients:` in `services.yaml` works for every
  request. It served one request and then failed with `client handle not found`.
  The same applies to a client made with `gebweb.newHttpClient`, a single sign-on
  provider or a webhook configuration created while serving a request. Geblang
  1.55.2 contains the fix.

## 1.19.2

Requires Geblang 1.54.0 or later. Geblang 1.55.1 also makes the JWT and
single sign-on checks stricter, so upgrade it too if you use them.

### Security

- Signing in replaces a remembered user. When a request carried one user's
  remember-me cookie and the app checked authentication on it, for example in a
  `before` hook, another user who signed in became the remembered one, and a
  pending two-factor sign-in was lost.
- The same applies to signing in with an external provider when the app also uses
  account flows.
- Signing out in such a request signs out. The remembered user was signed in
  again at once. After either, `request.user()` no longer returns the old user.
- Signing in revokes the remember-me token the browser already had and removes or
  replaces its cookie. On a shared browser, the earlier user came back when the
  new session ended. A user who signs in again without `remember` is no longer
  remembered on that device.
- `flows.authenticate` uses a remember-me token only once per request. A second
  call looked like a copied token and ended all of the user's sessions.
- A sign-in attempt for an account without a password takes as long as any other
  wrong password. It answered at once, which showed that the account existed.

### Added

- Account events: `auth.login`, `auth.logout`, `auth.login_failed`, `auth.locked`,
  `auth.password_changed`, `auth.email_verified`, `auth.two_factor_enabled`,
  `auth.two_factor_disabled`, `auth.recovery_code_used` and
  `auth.remember_token_reused`
  ([Account events](docs/40a-account-flows.md#account-events)). Sign-in with
  an external provider emits the first and third.
- `job.failed`, `schedule.failed` and `message.dead_lettered` events for background
  work that failed for good
  ([Lifecycle events](docs/19-events.md#framework-lifecycle-events)).
- `flows.renewSession` gives a signed-in user a fresh session without emitting
  `auth.login`, for your own password-change route. `flows.reportFailedLogin` emits
  `auth.login_failed` from a custom route.

### Changed

- `TestClient` emits `app.start` when it starts the app, as serving does, so setup
  in a listener also runs in tests. `address` is empty. If a listener throws,
  creating the client throws.

## 1.19.1

Requires Geblang 1.54.0 or later. Rebuild applications made with
`gebweb build`: the template fixes below apply to newly built binaries.

### Security

- `gebweb build` no longer removes the quotes around a template value. A
  template with `class="{{x}}"`, written without spaces inside the braces,
  was embedded as `class={{x}}`, so a value containing a space could add
  attributes, such as an event handler, to the element. If you cannot
  rebuild with 1.19.1, build with `--no-minify`.

### Fixed

- `gebweb build` no longer changes view tags when it minifies templates. Loops
  and conditions directly inside a `<select>` or after an `<option>` were
  dropped, and a condition inside an HTML tag, such as
  `{% if role == 'admin' %}checked{% endif %}`, was rewritten and could fail
  when rendered. A template whose tags would change is now embedded as
  written ([Asset pipeline](docs/26-assets.md)).
- A body limit of `0` removes the limit. `gebweb.useMaxBodyBytes(app, 0)` and
  `maxBytes: 0` still refused bodies over the HTTP server's own 10 MiB default
  ([Request body limits](docs/27-security.md#request-body-limits)).
- The `auth.gb` and `tasks` examples accept signed-in requests again. Every
  such request failed with a 500 error, because their authenticator was
  declared to take a dict and receives a `gebweb.Request`. If you copied it,
  declare the parameter as `gebweb.Request` and read
  `request.header("Authorization")`. These two, `hello.gb`,
  `widgets.gb`, `notes.gb` and `feature_tour` now serve the `/docs` page they
  mention, and the `curl` command in `notes.gb` sends its note as JSON.

## 1.19.0

Requires Geblang 1.54.0 or later. Upgrade both together: on Geblang 1.54.0,
earlier Gebweb versions run `@Policy` methods on a copy of the policy object.

### Added

- The WAF can ban a client that sends a burst of near-certain attacks, in
  `log` mode too: `"ban": {"burst": {}}` bans after 20 traversal, null byte or
  control character matches in a minute, for 15 minutes, then an hour, then a
  day. It is off by default
  ([Burst bans](docs/27d-bans-abuse-guard.md#burst-bans)).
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
  ([Logging](docs/37a-logging.md)).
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
  ([The abuse guard](docs/27d-bans-abuse-guard.md#the-abuse-guard)).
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
  ([Serving with `geblang serve`](docs/37b-geblang-serve.md)).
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
  ([Large bodies](docs/27e-waf-tuning.md#large-bodies)).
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

## Older releases

Changes in 1.0.0 to 1.18.1 are in [CHANGELOG-ARCHIVE.md](CHANGELOG-ARCHIVE.md).
