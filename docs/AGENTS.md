# AGENTS.md: Gebweb for AI agents

<!-- doctest:strict -->

This is a framework cheatsheet for editing Gebweb applications. Use Geblang
1.58.0 or later with Gebweb 1.22.0. Consult the language manual for syntax and
runtime primitives, and the linked chapters for complete framework contracts.
Ground APIs in the installed version rather than borrowing conventions from
another language or framework.

## What Gebweb is

Gebweb provides typed routes, DI, validation, OpenAPI, views, authentication,
repositories and background work. Controllers and singleton services are shared
across requests, as are module variables. Discovery inspects decorated classes already loaded through
the import graph; it does not scan source directories for controllers.

## The minimum app

Use typed input and output, an injected repository, framework features
declared in `config/services.yaml` and a `build` factory that the entry point
and the tests share. Declare the database:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:contacts.db"
```

`DATABASE_URL` overrides the URL. The schema is a migration that
`gebweb migrate up` applies, in `migrations/001_contacts.sql`:

<!-- doctest:file migrations/001_contacts.sql -->
```sql
-- +gebweb up
CREATE TABLE contacts (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL);

-- +gebweb down
DROP TABLE contacts;
```

Put this in `src/contacts_app.gb`:

<!-- doctest:file contacts_app.gb -->
```gb
import db;
import gebweb;

class NewContact {
    @Assert.email
    string email;
}

class Contact {
    int id;
    string email;

    func Contact(int id, string email) {
        this.id = id;
        this.email = email;
    }
}

class ContactRepository {
    db.Connection conn;

    func ContactRepository(db.Connection conn) {
        this.conn = conn;
    }

    func all(): list<Contact> {
        return this.conn.query("SELECT id, email FROM contacts ORDER BY id").mapTo(Contact);
    }

    func find(int id): ?Contact {
        return this.conn.queryOne(Contact, "SELECT id, email FROM contacts WHERE id = ?", id);
    }

    func add(NewContact input): Contact {
        let result = this.conn.exec("INSERT INTO contacts (email) VALUES (?)", input.email);
        return Contact(result["lastInsertId"] as int, input.email);
    }
}

@Controller("/contacts")
class ContactController extends gebweb.Controller {
    ContactRepository contacts;

    func ContactController(ContactRepository contacts) {
        parent();
        this.contacts = contacts;
    }

    @Get("")
    func all(): list<Contact> {
        return this.contacts.all();
    }

    @Get("/{id}")
    func show(int id): Contact {
        let contact = this.contacts.find(id);
        if (contact == null) {
            this.notFound("contact not found");
        }
        return contact as Contact;
    }

    @Post("")
    func create(@Body NewContact input): gebweb.Response {
        let contact = this.contacts.add(input);
        return this.created(contact, "/contacts/" + (contact.id as string));
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

The app is a local teaching API with no authentication. Add access controls
before exposing private data. The framework opens the configured connection at
startup, injects it into `ContactRepository` and closes it at shutdown; nothing
is registered by hand. This is the standard `src/main.gb`:

<!-- doctest:file main.gb -->
```gb
module main;
import contacts_app;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "contacts"});
    gebweb.cli(contacts_app.build(), {"name": "contacts", "host": "127.0.0.1"});
    return 0;
}
```

Check arguments before anything else. The CLI handles
flags, environment defaults and graceful drain. `--help` and `--version` go
directly to the app; do not insert `-- --help`. For full commands and packaging,
see [CLI](15-cli.md) and [deployment](37-deployment.md).

## Routing

`@Controller("/prefix")` opts a class into discovery and supplies its prefix.
Method paths append literally: `@Post("")` is the prefix itself, `@Post("/")`
adds a trailing slash. Use an empty controller prefix for root paths.

Methods include `@Get`, `@Post`, `@Put`, `@Patch`, `@Delete`, `@Options` and
`@Route(["GET", "POST"], "/search")`. GET routes also answer HEAD. Register
explicit controller lists only when you deliberately want explicit wiring.
See [routing](02-routing.md).

## Parameter binding

Use `@PathParam`, `@QueryParam`, `@Header` and `@Body` to make a boundary
explicit. Typed body classes are bound and validated before the handler runs.
A `gebweb.Request` parameter provides request helpers; `request.toDict()` is
the escape hatch for APIs requiring the raw dictionary. An `UploadedFile` or
typed upload dictionary binds multipart files. See [binding](03-parameter-binding.md)
and [uploads](12-file-uploads.md).

## Validation

Use `@Assert.email`, `url`, `uuid`, `notBlank`, `minLength`, `maxLength`,
`range`, `regex` and `choice` with their documented arguments. Names are exact and
case-sensitive; unknown assertions fail during app preparation. Custom rules
use `registerAssertion` and return null on success or an error string on failure.

For HTML forms, take `gebweb.Form<ContactInput> form`, show the page again
unless `form.isValid()`, read `form.data()`, and draw it with
`{{ renderForm(form, "Send") }}`. Set labels, widgets and choices with `@Field`.
Use `gebweb.Wizard<Signup>` for several pages. A form's file field is a
`gebweb.UploadedFile` with `@Assert.fileSize` and `@Assert.fileType`.

JSON failures become 422 Problem Details. For a plain input class, HTML validation redirects need
session setup; errors and old input survive one render. Multipart old input
contains text fields, not uploaded files. See [validation](05-validation.md)
and [forms](25-forms.md).

## Response shapes

| Handler result | Effect |
|----------------|--------|
| Typed output object or collection | JSON response. |
| Native `http.Response` / `gebweb.Response` | Explicit status, headers and body through the builder API. |
| `gebweb.html`, `file`, `stream` helpers | Shaped response dictionaries; declare `dict<string, any>` when returning them directly. |
| `null` | Empty 204 response. |

Controllers extending `gebweb.Controller` call `parent()` in their constructor.
Their `json`, `text`, `created`, `noContent`, `view` and `redirect` helpers return
native responses. Error helpers such as `this.notFound(detail)` throw and
return void: call them as statements. For free functions, use `gebweb.errors`
exceptions or documented exception factories. Never guess a constructor on a
type alias. See [responses](04-responses.md).

## Dependency injection

Declare infrastructure in `config/services.yaml`: the `database` section's
connection injects as `db.Connection` (a named one with `@Connection("name")`),
and the session, mailer, storage, cache, jobs and other sections supply their
backends. Register in code only what no section describes, before the first
discovery/dispatch, when controllers are built. Explicit controller lists build
immediately, so supplying a factory after that point cannot replace an already
injected dependency.

| Registration | Lifetime |
|--------------|----------|
| `register(app, T, factory)` | Shared, built on first resolution. |
| `registerInstance(app, T, instance)` | Shared, supplied instance. |
| `registerPerRequest(app, T, factory)` | One per active request scope. |

A request-scoped service captured by a startup controller can remain shared.
Resolve it within the active request. Keep mutable shared data in a Store or
protect all accesses with an appropriate lock; separate safe operations do not
form a transaction. Use a database for durable or cross-instance invariants.
See [DI](06a-dependency-injection.md), [pools](06b-database-connections.md) and
[concurrency](35-concurrency.md).

`services.yaml` also supports parameters, named services, interface bindings,
tags and overlays. A whole `%parameter%` marker preserves its type; embedding a
marker in text produces a string. `%env(int:NAME:-4)%` converts to `int`,
`bool` or `decimal` with an optional default. `gebweb.app()` loads
`.env.local` (or `.env.test` when `GEBWEB_ENV=test`), then `.env`, never
replacing a set variable; `{"env": false}` opts out. A `.env` file cannot set
`GEBWEB_ENV`. `%env(NAME)%` falls back to the file `NAME_FILE` names.
`%secret(NAME)%` reads `NAME`/`NAME_FILE`, then `config/secrets/<env>/NAME.enc`,
then the legacy `config/secrets.enc`; never give a secret a `:-` default or a
literal value in `config/`. In a built binary each config file falls back to
the embedded copy when the working directory lacks it; `gebweb build` embeds
`config/` without key files or the legacy vault. See
[configuration](29-services-yaml.md), [secrets](29a-secrets.md) and the
[section list](29b-configuration-sections.md).

## Auth

The `auth` section names the user class and composes JWT, session, API-key or
custom authenticators, naming each resolver or `Authenticator` class; hook
sections such as `permissions` and `tenant` name classes the same way. Distinguish absent from rejected credentials. Any
successful authenticator wins; without success, a rejection wins over absence.
`authenticate(app, request)` and route gates share one request decision.

JWT authenticators require explicit `allowedAlgs` and default to required
`sub` and `exp`. Configure issuer/audience, then resolve a current active
account and trusted roles. `jwtIssue` signs supplied claims; it does not query
accounts or provide revocation. Do not pass client claims directly to it.

`@Auth`, `@RequiresRole`, `@RequiresPermission` and `@Can` gate routes. User
injection uses the registered type identity, including imported aliases.
Session auth needs cookie policy and a `csrf` section for browser writes. See
[auth APIs](08-auth.md), [policies](08a-authorization-policies.md), [the login application](40-authentication.md) and
[OIDC](33-oidc.md). The `session` section picks the store (file, Redis,
database, memory or encrypted cookie); see
[session stores](24a-session-stores.md).

Expiring links for emails and downloads come from `gebweb.signedUrl(app, path,
params, ttlSeconds)` and are checked by `@ValidSignature`; see
[signed URLs](27b-signed-urls.md).

For email verification, password reset, remember-me, TOTP and lockout, implement
`gebweb.UserProvider` over your accounts and name it in the `auth_flows`
section (default connection unless `connection` names another); the flows'
authenticator joins the auth chain automatically and the account routes mount. `@RequiresVerified`
gates on a verified address. See [account flows](40a-account-flows.md).

## Middleware

`before` runs request hooks and can short-circuit. `use`/`after` register
response hooks, which run in reverse order. Keep streamed/upgraded responses
intact when changing headers. Per-route/controller `@RateLimit`, `@Cors` and
`@MaxBody` configure their documented policies. Limiters group IPv6 clients by
/64. See [middleware](09-middleware.md) and
[built-in middleware](09a-built-in-middleware.md).

Use [security](27-security.md) as the security overview. The `security` section
configures browser headers and CSP nonces; the separate [WAF](27a-waf.md) covers inspection,
byte limits, exclusions, trusted client identity and bans. Neither replaces
authentication or application validation.

## Caching

Choose the store in the `cache` section, mark routes
`@Cache(ttl: ..., vary: ..., tags: ...)`, and invalidate
through `cacheInvalidate(app, tag)` when data changes. Framework cache keys
include the negotiated locale. Do not cache private responses without a
suitable identity-aware policy. Separate idempotency stores protect retryable
writes under their documented contract. See [caching and idempotency](10-caching.md).

## Background jobs

Turn jobs on with the `jobs` section (default connection, or `connection`
names another). Tag discovered
handler classes with `@Tag("job.handler")`; `@Job("name")` marks methods.
Throw to retry, configure queue limits/backoff, and make external effects
idempotent. Workers need the same bootstrap/configuration as producers. Use
`runWorker(app, {"drainOnce": true})` for deterministic drains in tests.
See [jobs](18-background-jobs.md), [schedules](18b-scheduled-tasks.md) and [webhooks](34-webhooks.md).

## Events

Events are synchronous and in process. Configure tagged subscribers or
explicit registrations before dispatch. Ordinary subscriber errors aggregate;
an `HttpException` stops dispatch and propagates. Observe the distinction
between application events and framework lifecycle hooks.
See [events](19-events.md).

## Handler classes of a package

`gebweb.handlerTag(app, tag, register)` gives a package the instances of every
loaded class with `@Tag(tag)`, built by DI, before the first request or job.
`gebweb.decoratedMethods(instance, "Name")` reads its method decorators,
inherited ones included. `@Tag` on a class that is neither a `@Service`, a
controller nor claimed this way does nothing, and startup warns about it.
See [plugins](16-plugins.md#handler-classes-for-a-plugin).

A plugin with a method `section(): dict<string, any>` owns a section of
`config/services.yaml`, read with `gebweb.pluginSection(app, name)`.

## Repositories

`@ApiResource` generates CRUD routes from the documented repository contract.
Use `Page` / `Cursor` and typed outputs as required by that contract; do not
invent method names. Optional methods such as count/filter/cursor support
change observable pagination behavior. Tenant scoping and authorization belong
at the repository/data boundary too. See [repositories](06-repositories.md),
[groups](07-serialization-groups.md) and [tenancy](31-multi-tenancy.md).

Map rows with `conn.query(...).mapTo(Class)` or `conn.queryOne(Class, ...)`
rather than reading row dicts by hand. For a table-backed entity, mark the
class `@Entity("table")` with an `@Id` field and use `gebweb.SqlRepository<T>`
(subclass it for custom queries, or inject `gebweb.SqlRepository<Entity>`
directly); load relations with `loadMany` / `loadOne` instead of a query per
row. A resource whose `repositoryClass()` returns `gebweb.SqlRepository` needs
no repository class. See [entities and repositories](06d-entities.md).
For text search, mark the entity `@Searchable("field", ...)` and call
`repository.search(text, opts)`; pass user text in the default plain mode,
never `{"mode": "raw"}`. See [full-text search](06f-full-text-search.md).

For one transaction per request, declare the `database` section, mark routes
`@Transactional` and inject `gebweb.Database` into repositories instead of
`db.Connection` (a `transactions` section is only for another connection or
options); `gebweb.enqueue` joins the same transaction. `@Transactional` also works on
`@Job`, `@Scheduled` and `@OnMessage` methods, not on `@On`; other code uses
`gebweb.transaction(app, work)`. See [transactions](06c-transactions.md).

## Templates

Use the `views` section and `this.view(request, name, context)` so CSRF, flash, old input
and other view providers receive the active request. Default escaping protects
text, not URL scheme policy: validate stored URLs. Reserve `safe`/raw output
for trusted content. Twig-style branches use `elseif`; loops have one variable.
Use documented filters/context helpers, including callable context values such
as the i18n translator. See [views](04a-views.md), [flash](24-flash.md),
[forms](25-forms.md), [assets](26-assets.md) and [i18n](30-i18n.md).

## Testing

Test routes with real dependencies that can run locally. This check builds the
same app with its default connection replaced by an in-memory database and
verifies validation before writing:

<!-- doctest:run -->
```gb
import contacts_app;
import gebweb;
import io;

let app = contacts_app.build({"connections": {"default": "sqlite::memory:"}});
gebweb.connection(app).exec(
    "CREATE TABLE contacts (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL)"
);
let client = gebweb.TestClient(app);
let created = client.post("/contacts", {"email": "ada@example.test"});
io.println(created.status);
io.println(client.get(created.headers["Location"] as string).json()["email"]);
io.println(client.post("/contacts", {"email": "invalid"}).status);
io.println((client.get("/contacts").json() as list<any>).length());
```

```text
201
ada@example.test
422
1
```

TestClient keeps explicit response handling by default. Opt into
`{"cookieJar": true, "followRedirects": true}` for browser flows, use `form`
for encoded fields and deliberately include the CSRF token. Use multipart helpers for upload bodies. Register test
dependencies before constructing the client. Imported classes referenced by
name from a test module must be exported. See [testing](14-testing.md).

## CLI

```sh
gebweb new myapp
cd myapp
geblang install
geblang check --strict src/
geblang test tests/
geblang test --runtime=evaluator tests/
gebweb routes
gebweb build --no-swagger
```

Use `--no-swagger` when the app does not need bundled SwaggerUI assets.
`gebweb dev` watches source, environment/config, templates and assets,
including new directories, and rebuilds assets before restarting. `gebweb doctor`
checks source resolution, setup, DI and registered routes; `--static` skips setup. Worker, migration, client-generator and secrets commands
are described in the [CLI chapter](15-cli.md). The CLI executable and the
framework package dependency are installed separately.

## Idioms

- Use typed DTOs at inputs and typed classes/collections for JSON output.
- Keep SQL in repositories that borrow the connection the `database` section builds.
- Turn framework features on in `config/services.yaml`; register in code only
  what no section describes, during startup.
- Treat controllers as shared; keep identity and mutable request state local.
- Test both runtimes, then use real HTTP for proxy, listener and binary behavior.

## Anti-idioms

- Do not replace typed binding with unchecked JSON dictionaries inside services.
- Do not assume collection assignment or `copy()` recursively isolates state.
- Do not log request bodies, authorization headers, tokens or provider secrets.
- Do not use cache/session get-then-set as an atomic transaction.
- Do not weaken validation or disable CSRF just to make a test pass.

## When in doubt

Read the linked contract and inspect an observable TestClient response. Use a
real server test when transport behavior matters. The complete
[authentication](40-authentication.md) and `examples/bookmarks`
applications exercise source, cached VM, evaluator and standalone builds.

## Explicit template reload policy

`views: {reload: false}` in `config/services.yaml` enables permanent caching and
startup preload from source. `reload: true` checks mtimes and keeps preload
lazy, including in bundles. Omit it for the source/bundle defaults. Framework
source changes still require a process restart.

## Environment

`currentEnv()` normalizes `GEBWEB_ENV`: development becomes dev, production
becomes prod, and an unset value is prod. Only dev enables detailed 500 errors
and the profiler by default; `enabled: true` turns the profiler on in other
environments, and the app refuses to start with it enabled in prod. The bar
loads its CSS and script from `/_profiler/_assets/`, so a CSP must allow
`'self'` or the nonce. See [profiler](36-profiler-bar.md).

## Shutdown and logging

Configured connections, clients and backends close at shutdown on their own.
Register named `onShutdown` hooks for resources you open in code. Hooks run once, latest
first, after listeners and in-process jobs drain; failure does not skip later
hooks. `shutdown` reports whether shutdown was clean. The CLI exits 1 on failure
and 130 on a second signal. Keep a timeout budget for cleanup.

Framework logs use the app logger; the `logger` section (or
`GEBWEB_LOG_FORMAT=json`) sets level and format, its `sinks` choose destinations (stdout, stderr, file, syslog, database, s3, cloudwatch), and `useLogger` supplies a `log` handle, or a `log.LogInterface` object whose `flush()` runs last at shutdown, in code. Development requests are logged by default
unless request logging middleware is already installed.
See [logging](37a-logging.md), [deployment](37-deployment.md) and [health/ops](32-health-checks.md).

## Lifecycle hooks

`on(app, name, listener, priority = 0)` returns an id for `off`. Configure before
serving; higher priorities run first. Request start/response listeners can
reject with an `HttpException`. Auth listeners are observers, and finish/error
observers cannot skip finalizers. `app.ready` fires once in every process, workers
included; `app.start` only where requests are served. Preserve response status when adding headers
to WebSocket upgrades or streams. See [lifecycle events](19-events.md#framework-lifecycle-events).

## Reference

Use the [manual index](00-index.md) for the full API map, including
[plugins](16-plugins.md), [OpenAPI](13-openapi.md), [mail](20-mailer.md),
[storage](21-storage.md), [messaging](22-messaging.md) and [LLM integration](28-llm.md).
