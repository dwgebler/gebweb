# Configuration sections

<!-- doctest:strict -->
<!-- docsite:split-from 29-services-yaml.md -->

Each top-level section of `config/services.yaml` sets up one part of Gebweb. This
page lists the sections, their keys and the rules they share: use it to look up a
section by name or by what you want to do. How the file itself works is in
[Configuration](29-services-yaml.md).

| You want to set up | Sections | See |
|---|---|---|
| Database connections | `database` | [Databases](#databases) |
| Sessions, feature flags, locks, bans, messages to WebSocket clients | `session`, `features`, `locks`, `bans`, `broadcast` | [Shared state](#shared-state) |
| Jobs, schedules, events, transactions, webhooks | `jobs`, `scheduler`, `events`, `transactions`, `webhooks` | [Background work and events](#background-work-and-events) |
| Security headers, CORS, CSRF, rate limits, request limits, the firewall | `security`, `cors`, `csrf`, `rateLimit`, `waf`, `abuseGuard`, `admissionControl`, `maxBodyBytes`, `signedUrls` | [Protection and limits](#protection-and-limits) |
| Templates, static files, translations, the profiler | `views`, `staticAssets`, `i18n`, `profiler` | [Pages and assets](#pages-and-assets) |
| Request ids, ETags, timing headers, server timeouts and proxies | `requestContext`, `etag`, `serverTiming`, `server` | [Request handling and the server](#request-handling-and-the-server) |
| Health checks, metrics, published keys, an MCP server | `health`, `metrics`, `ops`, `jwks`, `mcp` | [Endpoints](#endpoints) |
| Sign-in, roles, permissions, tenants, access to the API docs | `auth`, `auth_flows`, `oidc`, `permissions`, `roleExtractor`, `userScope`, `securitySchemes`, `tenant`, `docsAuth` | [Hook sections](#hook-sections) |
| Logging and the secrets vault | `logger`, `secrets` | [Logging](29c-backend-sections.md#secrets-and-logging) |
| Mail, file storage, caching, idempotency, a language model | `mailer`, `storage`, `cache`, `idempotency`, `llm` | [Mail, storage, cache and idempotency](29c-backend-sections.md#mail-storage-cache-and-idempotency) |
| Redis | `redis` | [Redis clients](29c-backend-sections.md#redis-clients) |
| Message queues and topics | `messaging` | [Message broker handles](29c-backend-sections.md#message-broker-handles) |
| Clients for calling other services | `httpClients` | [Outbound HTTP clients](34a-http-client.md#configuring-clients-in-servicesyaml) |
| Your own settings, services and extra files | `parameters`, `services`, `bindings`, `imports` | [Configuration](29-services-yaml.md#the-shape) |

You may also want the [rules for every section](#rules-for-feature-sections), the
[order middleware runs in](#middleware-order) or the
[function reference](#reference).

## Databases

The `database` section builds the app's connections, so an app needs no
connection code. This one opens a default connection and a second, named one:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:notes.db"
  foreignKeys: true
  connections:
    reports:
      url: "sqlite::memory:"
```

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

class NoteStore {
    db.Connection notes;
    db.Connection reports;

    func NoteStore(db.Connection notes, @Connection("reports") db.Connection reports) {
        this.notes = notes;
        this.reports = reports;
    }
}

class NotesController {
    NoteStore store;

    func NotesController(NoteStore store) {
        this.store = store;
    }

    @Get("/notes/count")
    func count(): dict<string, any> {
        let row = this.store.notes.queryOne("SELECT count(*) AS n FROM notes") as dict<string, any>;
        return {"notes": row["n"]};
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let notes = gebweb.connection(app);
notes.exec("CREATE TABLE IF NOT EXISTS notes (body TEXT)");
notes.exec("DELETE FROM notes");
notes.exec("INSERT INTO notes (body) VALUES ('first')");
let client = gebweb.TestClient(app);
io.println(client.get("/notes/count").text());
io.println(notes.queryOne("PRAGMA foreign_keys"));
io.println(gebweb.connection(app, "reports") is notes);
```

```text
{"notes":1}
{"foreign_keys": 1}
false
```

The default connection injects as `db.Connection`, and `gebweb.Database`,
repositories and transactions use it. A named one injects into a constructor
parameter marked `@Connection("name")`, whose type must be `db.Connection`, or
comes from `gebweb.connection(app, name)`. An unknown name is an error listing
the declared connections.

| Key | Sets |
|---|---|
| `url` | The default connection's address |
| `maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs`, `connMaxIdleTimeMs` | The connection pool |
| `busyTimeoutMs`, `wal`, `synchronous`, `foreignKeys`, `cacheSizeKb`, `mmapSizeMb`, `tempStoreMemory`, `txLock` | SQLite options, for file databases only |
| `connections` | Named connections, each with the same keys |

The URL forms and options are those of Geblang's `db.Connection`; an option key
wins over the same option in the URL.

**Features that need a database** (`useJobs`, `useScheduler`, `authFlows`,
`useTransactions`, and the `database` drivers of the session, feature-flag and
lock stores) use the default connection, or a named one given as their
`connection` option; see
[Background jobs](18-background-jobs.md#queue-configuration).

### Database URLs from the environment

Environment variables win over the file:

| Variable | Replaces |
|---|---|
| `DATABASE_URL` | The default connection's `url` |
| `DATABASE_<NAME>_URL` | A named connection's `url`. The name is upper-cased, with `-` and `.` turned into `_`: `reports-db` reads `DATABASE_REPORTS_DB_URL` |
| `DB_DRIVER` | Names the driver for a URL without a scheme: `sqlite`, `postgres` or `postgresql`, `mysql` |

- The framework creates connections only when the `database` section exists: an
  empty `database: {}` with `DATABASE_URL` set is enough, but `DATABASE_URL`
  without the section opens nothing.
- A named connection must still be declared, but `reports: {}` is enough when
  its URL comes from the environment.
- A declared connection with no URL anywhere fails at startup, naming the
  variable to set.

### When connections open and close

Connections open lazily, but the startup phase of `gebweb.cli`, `serve`,
`listen`, `TestClient` and the worker entry points opens every one of them, so
a wrong URL or an unreachable server fails before the app serves. Printing
routes and exporting the entity schema open nothing.

- **A failure** shuts the app down, closing what had opened, and rethrows with
  the connection's name and its URL, with the password masked as `xxxxx`
  (`gebweb: database connection 'default' (postgres://app:xxxxx@db/app) failed
  to open: ...`).
- **At shutdown** the framework closes the connections it built during
  `gebweb.shutdown`, after the shutdown hooks, in reverse opening order.

### Connections from code and in tests

Tests can replace URLs without touching the environment:

<!-- doctest:fragment context=script -->
```gb
let app = gebweb.app([], {
    "connections": {"default": "sqlite::memory:", "reports": "sqlite::memory:"},
});
```

The keys of a connections option must be declared connections; the option
wins over the environment and the file.

Code wins over configuration: when the app registers `db.Connection` itself
(`registerInstance`, `register` or `registerPerRequest`), the configured
default is never opened, and the registered connection stays the caller's to
close. `gebweb doctor` warns when a code registration replaces a configured
default connection. A `services` entry for `db.Connection` together with a
`database` section is an error, because either could build it.

`gebweb migrate` and `gebweb worker dlq` read the same section; see
[Migrations](17-migrations.md).

## Feature sections

A feature section turns its feature on when the app starts. Writing the section
is enough; an empty one (`events: {}`) uses the defaults. The section name is the
name of a `gebweb.use*` function without `use`, in lower camel case, its keys are
that function's options, and it does what calling the function would.

This application turns on feature flags, CSRF protection, security headers,
request ids and the metrics endpoint from configuration alone. `CSRF_SECRET`
comes from the environment; here a `.env` file supplies an example value:

<!-- doctest:file .env -->
```text
CSRF_SECRET=example-only-csrf-secret-0123456789abcdef
```

<!-- doctest:file config/services.yaml -->
```yaml
features:
  flags:
    beta: true
csrf:
  secret: "%env(CSRF_SECRET)%"
security:
  frameOptions: SAMEORIGIN
requestContext: {}
metrics:
  allowIps: [127.0.0.1]
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NotesController {
    @Get("/beta")
    @Feature("beta")
    func beta(): dict<string, any> {
        return {"beta": true};
    }

    @Post("/notes")
    func create(dict<string, any> body): dict<string, any> {
        return body;
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let client = gebweb.TestClient(app);
let page = client.get("/beta");
io.println(page.status);
io.println(page.headers["X-Frame-Options"]);
io.println(page.headers.contains("X-Request-Id"));
io.println(client.post("/notes", {"text": "hi"}).status);
io.println(client.get("/metrics").status);
```

```text
200
SAMEORIGIN
true
403
200
```

The tables below list every feature section, by what it is for.

### Shared state

| Section | Same as | Keys |
|---------|---------|------|
| `session` | `useSession(app)` | see [Session stores](24a-session-stores.md#choosing-the-store-in-configuration); the store injects as `web.session.SessionStore` |
| `features` | `useFeatures(app)` | see [Feature flags](31a-feature-flags.md#stores-and-caching) |
| `locks` | `useLocks(app)` | see [Distributed locks](18a-distributed-locks.md#configuration) |
| `bans` | `useBans(app)` | `driver` (`memory` or `redis`), `syncSeconds`, and for redis `prefix` and the client keys; see [Manage bans](27d-bans-abuse-guard.md#manage-bans) |
| `broadcast` | `useBroadcast(app)` | see [WebSockets and SSE](11-websockets-and-sse.md#configuring-the-shared-hub) |

### Background work and events

| Section | Same as | Keys |
|---------|---------|------|
| `jobs` | `useJobs(app)` | see [Background jobs](18-background-jobs.md#queue-configuration) |
| `scheduler` | `useScheduler(app)` | see [Scheduled tasks](18b-scheduled-tasks.md#scheduler-options) |
| `events` | `useEvents(app)` | none; see [Events](19-events.md#configuration) |
| `transactions` | `useTransactions(app)` | see [Transactions](06c-transactions.md#configuration) |
| `webhooks` | `useWebhooks(app)` | see [Webhooks](34-webhooks.md#configuration) |

### Protection and limits

| Section | Same as | Keys |
|---------|---------|------|
| `security` | `useSecurity(app)` | on without the section; see [Security](27-security.md#configuration) |
| `cors` | `useCors(app)` | `origin` (string or list), `methods`, `headers`, `credentials`, `maxAge`; see [CORS](09a-built-in-middleware.md#cors) |
| `csrf` | `useCsrf(app)` | see [CSRF](23-csrf.md#configuration) |
| `rateLimit` | `useRateLimit(app)` | `perSecond`, `burst`, `message`, `driver` (`memory` or `redis`), for redis `client`, `prefix`, `failOpen`, and `hooks`; see [Rate limiting](09a-built-in-middleware.md#rate-limiting) |
| `abuseGuard` | `useAbuseGuard(app)` | the `abuseGuard` options, `blocklist: true` and `hooks`; see [Abuse guard](27d-bans-abuse-guard.md#abuse-guard-options) |
| `waf` | `useWaf(app)` | the `waf` options, `blocklist: true`, `checks` and `hooks`; see [WAF](27a-waf.md#configuration) |
| `admissionControl` | `useAdmissionControl(app, opts)` | `maxConcurrent` |
| `maxBodyBytes` | `useMaxBodyBytes(app, maxBytes, maxJsonBytes)` | `maxBytes`, `maxJsonBytes` (at least one); see [Request body limits](27-security.md#request-body-limits) |
| `signedUrls` | `useSignedUrls(app)` | `keys`, `publicBaseUrl`; see [Signed URLs](27b-signed-urls.md#configuration) |

### Pages and assets

| Section | Same as | Keys |
|---------|---------|------|
| `views` | `useViews(app)` | `dir`, `reload`; see [Views](04a-views.md#configuration) |
| `staticAssets` | `useStaticAssets(app, dir, opts)` | `dir` (required) and the options; see [Assets](26-assets.md#configuration) |
| `i18n` | `useI18n(app)` | see [Internationalisation](30-i18n.md#configuration) |
| `profiler` | `useProfiler(app)` | `bar`, `keep`, `allowIps`, `token`, `mask`; `enabled: true` turns it on outside dev and stops the app in prod; see [Profiler](36-profiler-bar.md#configuration) |

### Request handling and the server

| Section | Same as | Keys |
|---------|---------|------|
| `requestContext` | `useRequestContext(app)` | none; see [Middleware](09a-built-in-middleware.md#configuration) |
| `etag` | `useEtag(app)` | `minBytes`, `maxBytes`, `weak` |
| `serverTiming` | `useServerTiming(app)` | none |
| `server` | read by `gebweb.cli`, `serve` and `listen`; `autoOptions` by the dispatcher | `autoOptions` (see [Routing](02-routing.md#head-and-options)), `trustedProxies`, `trustedHeaders`, `maxConcurrent`, `queueSize`, `onOverload`, `maxConnections`, `maxStreams`, `maxBodyValues`, the read, write and WebSocket timeouts, `webSocketAllowedOrigins`; code options override per key; see [Deployment](37-deployment.md#options-and-precedence) |

### Endpoints

| Section | Same as | Keys |
|---------|---------|------|
| `health` | `useHealth(app, [])` | `livenessPath`, `readinessPath`, `checks` (see [Hook sections](#hook-sections)); see [Health checks](32-health-checks.md#configuration) |
| `metrics` | `useMetrics(app)` | `path`, `token`, `allowIps` |
| `ops` | `useOps(app)` | the keys of `health` and `metrics` |
| `jwks` | `useJwks(app, keys, opts)` | `keys` (required), `path` |
| `mcp` | `useMcp(app, provider, opts)` | `provider` (required, an imported class implementing `McpProvider`), `path`, `auth`, `roles`, `allowedHosts`, `allowedOrigins`, `sessionTtlMs`, `maxSessions`, `resourceMetadata`; see [MCP servers](28a-mcp.md#configuration) |

`health`, `ops`, `metrics` and `jwks` mount their routes when the file loads, so
`gebweb routes`, the route table and the OpenAPI document list them without
starting the app. A later `use*` call for one of them replaces the routes the
section mounted: a path it no longer serves answers 404 and leaves the route
table, and no route is listed twice.

### Rules for feature sections

**Turning a section on and off.** A section that is present, even empty
(`features: {}`), enables its feature; `enabled: false` leaves it off. The
environment overlay can switch a section either way, and `enabled` takes markers
such as `"%env(bool:FLAGS_ON:-false)%"`.

A section that `enabled` turns off is not resolved: `%env()%` and other markers
in its other keys are left alone, so they can name environment variables that
are not set. Key names and value types are still checked when the file loads.
Once the section is turned on, startup fails on the first variable that is not
set.

**Keys are checked when the file loads.** An unknown key or a value of the wrong
type fails, naming the file, the section and the key.

**Code wins, wholesale.**

- A `use*` call given options or a backend (a store, a connection) uses only
  those and the section is ignored.
- A bare call (`gebweb.useFeatures(app)`) reads the section at once, even one
  with `enabled: false`, and the startup phase then leaves the feature alone.
- `gebweb doctor` warns about each section that code overrides this way (see
  [CLI](15-cli.md)).
- Options that only code can supply (callables such as `onOverload`, or probe
  instances) have no key; pass them in a `use*` call instead.

**When sections apply.** `health`, `ops`, `metrics` and `jwks` mount when the
file loads; see [Endpoints](#endpoints). The others apply in a fixed order,
dependencies first, during the startup phase of `gebweb.cli`, `serve`, `listen`,
`TestClient` and the worker entry points:

1. Stores: `session`, `features`, `locks`, `bans`.
2. Infrastructure: `jobs`, `scheduler`, `events`, `broadcast`, `transactions`.
3. The request pipeline: `security`, `cors`, `abuseGuard`, `rateLimit`, `waf`,
   `requestContext`, `admissionControl`, `maxBodyBytes`, `etag`, `serverTiming`,
   `i18n`, `tenant`.
4. Views: `views`, `staticAssets`, `csrf`, `profiler`.
5. Auth: `auth_flows`, `auth`, `permissions`, `userScope`, `roleExtractor`,
   `securitySchemes`, `oidc`, `signedUrls`, `docsAuth`.
6. `webhooks`, then `mcp`.

Controllers are built last. `httpClients` and `database` are not feature
sections: `httpClients` registers named clients when the file loads, and
`database` is described [above](#databases).

**A feature used before startup** applies its section on that first use, once,
even from concurrent tasks:

| Call | Section |
|---|---|
| `registerJobHandlers`, `enqueue` | `jobs` |
| `publish` | `events` |
| `flags` | `features` |
| `locks`, `bans` | `locks`, `bans` |
| `gebweb.view`, a template `Mailable` | `views` |
| `gebweb.t` | `i18n` |
| `subscribeWebhook`, `dispatchWebhook` | `webhooks` |
| `signedUrl` | `signedUrls`, else `csrf` |
| `broadcastHub` | `broadcast` |
| `database` | `transactions` |
| `authenticate` | `auth` |
| `sessionStore` | `session` |

### Middleware order

Framework middleware runs at a fixed priority, whether a section or a `use*`
call in code installs it. Higher runs earlier in the request phase and later
in the response phase. Application middleware registered without a priority
is `0`, so it runs inside all of them:

| Priority | Request phase | Response phase |
|----------|---------------|----------------|
| | `admissionControl` sheds load | |
| | `maxBodyBytes` rejects large bodies; `staticAssets` serves files | |
| 1100 | `requestContext` assigns the request id | `requestContext` adds `X-Request-Id` (last) |
| 1000 | `serverTiming` starts timing | `serverTiming` adds `Server-Timing` |
| 900 | `security` makes the CSP nonce visible | |
| 850 | `cors` answers preflights | `cors` adds the CORS headers |
| 800 | `abuseGuard` refuses banned clients and probes | |
| 700 | `rateLimit` answers 429 when the bucket is empty | |
| 600 | `waf` inspects the request | |
| 500 | | `etag` adds `ETag` or answers 304 |
| 400 | | `session` clears flash and form state |
| 300 | `i18n` picks the locale | |
| 200 | `tenant` resolves the tenant | |
| 0 | application middleware | application middleware |

The `security` headers are added after the whole response phase, whatever
the priority. The `profiler` wraps the whole dispatch, outside every row, and
times each middleware.

The first two rows run in the dispatcher before any middleware. The response
phase runs from priority 0 back up to 1100, so every section header lands on
the final response and the ETag covers the body the application middleware
produced. CSRF checks run at the route, after all middleware.

A section's `priority` key moves its middleware, and application middleware
can take any priority, including one between two framework entries; see
[Order and priority](09-middleware.md#order-and-priority).

## Hook sections

A hook section configures a feature that needs application code, such as looking
up a user. It names a class instead of a value, and the class implements one of
the framework interfaces below.

This application configures authentication, permissions and a readiness
check without any setup code. The hook classes live in their own module:

<!-- doctest:file members.gb -->
```gb
module members;
import db;
import gebweb;

export class Member {
    string id;
    list<string> grants;

    func Member(string id, list<string> grants) {
        this.id = id;
        this.grants = grants;
    }
}

export class ApiKeys implements gebweb.ApiKeyResolver {
    db.Connection conn;

    func ApiKeys(db.Connection conn) {
        this.conn = conn;
    }

    func findByKey(string key): ?any {
        let row = this.conn.queryOne("SELECT id, grants FROM members WHERE api_key = ?", [key]);
        if (row == null) {
            return null;
        }
        let r = row as dict<string, any>;
        string grants = r["grants"] as string;
        return Member(r["id"] as string, grants.isEmpty() ? [] : grants.split(","));
    }
}

export class Grants implements gebweb.PermissionExtractor {
    func permissions(any user): list<string> {
        return (user as Member).grants;
    }
}

export class DatabaseCheck {
    db.Connection conn;

    func DatabaseCheck(db.Connection conn) {
        this.conn = conn;
    }

    @HealthCheck(name: "database", kind: "readiness")
    func database(): bool {
        return this.conn.queryOne("SELECT 1 AS ok") != null;
    }
}

export class Reports {
    @Get("/reports")
    @Auth
    @RequiresPermission("reports.read")
    func list(Member user): dict<string, any> {
        return {"for": user.id};
    }
}
```

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:members.db"
auth:
  user: Member
  apiKey:
    resolver: ApiKeys
permissions:
  extractor: Grants
health:
  checks: [DatabaseCheck]
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import members;

let app = gebweb.app([members.Reports], {"docs": false});
let client = gebweb.TestClient(app);
let conn = gebweb.connection(app);
conn.exec("CREATE TABLE IF NOT EXISTS members (id TEXT PRIMARY KEY, api_key TEXT, grants TEXT)");
conn.exec("DELETE FROM members");
conn.exec("INSERT INTO members VALUES ('ada', 'key-ada', 'reports.read'), ('lin', 'key-lin', '')");
io.println(client.get("/reports").status);
io.println(client.request("GET", "/reports", null, {"X-API-Key": "key-ada"}).json()["for"]);
io.println(client.request("GET", "/reports", null, {"X-API-Key": "key-lin"}).status);
io.println(client.get("/readyz").status);
```

```text
401
ada
403
200
```

- **Import the class.** It must be loaded through the import graph, as for
  `services` entries: import its module before the app is built. A name that
  resolves to no class, or to a class that does not implement the interface
  (directly, through a parent class or through an interface that extends it),
  fails when the file loads, naming the section and the key.
- **Constructor.** DI builds each class at startup, after the connections and
  stores, so its constructor can take a `db.Connection`, a
  `@Connection("name")` connection, a repository, `@Param` values or any
  registered service, as a controller's can. A constructor DI cannot satisfy
  fails startup, naming the key.
- **From code.** The interfaces are on `gebweb` (`gebweb.ApiKeyResolver`, ...).
  Each mirrors the callable the matching `use*` call takes, and that call also
  accepts an instance: `gebweb.usePermissions(app, Grants())` is the same as
  passing the extractor function.

### Hook classes and their interfaces

| Section | Key | Interface | Method |
|---------|-----|-----------|--------|
| `auth` | `user` | the user class | - |
| `auth` | `authenticators` | `Authenticator` | `name(): string`, `authenticate(Request request): AuthResult` |
| `auth` | `apiKey.resolver` | `ApiKeyResolver` | `findByKey(string key): ?any` |
| `auth` | `session.loader` | `SessionUserLoader` | `load(dict<string, any> session): ?any` |
| `auth` | `jwt.resolver` | `JwtUserResolver` | `fromClaims(dict<string, any> claims): ?any` |
| `permissions` | `extractor` | `PermissionExtractor` | `permissions(any user): list<string>` |
| `roleExtractor` | `extractor` | `RoleExtractor` | `roles(any user): list<string>` |
| `userScope` | `extractor` | `UserScopeExtractor` | `scope(any user): ?string` |
| `tenant` | `resolver` | `TenantResolver` | `resolve(Request request): ?Tenant` |
| `docsAuth` | `guard` | `DocsGuard` | `deny(Request request): ?dict<string, any>` (null lets the request through) |
| `oidc` | `userResolver` | `OidcUserResolver` | `resolve(dict<string, any> claims, OidcProvider provider): ?dict<string, any>` |
| `auth_flows` | `provider` | `UserProvider` | see [Account flows](40a-account-flows.md#connect-your-user-store) |
| `health` | `checks` | a list of classes with `@HealthCheck` methods | - |
| `waf` | `checks` | a map of check name to `WafCheck` class | `check(Request request): any` (null passes) |
| `waf` | `hooks.onBlock` | `WafMatchHook` | `onMatch(Request request, dict<string, any> hit): void` |
| `waf`, `abuseGuard`, `rateLimit` | `hooks.keyFn` | `ClientKey` | `key(Request request): string` |
| `waf`, `abuseGuard` | `hooks.onBan` | `BanDetailHook`, or `BanHook` for the key alone | `onBan(string key, dict<string, any> ban): void`, or `onBan(string key): void` |

### Hook section keys

The sections, their equivalent calls and the keys they take besides the hook:

| Section | Same as | Other keys |
|---------|---------|------------|
| `auth` | `useAuth(app, user, authenticators)` | `challenge`, `defaultScheme`, `loginPath`, `rateLimit`; see [Authentication](40-authentication.md#configuration) |
| `permissions` | `usePermissions(app, extractor)` | |
| `roleExtractor` | `useRoleExtractor(app, extractor)` | |
| `userScope` | `useUserScope(app, extractor)` | |
| `tenant` | `useTenant(app, resolver, opts)` | `required`; see [Multi-tenancy](31-multi-tenancy.md#configuration) |
| `docsAuth` | `useDocsAuth(app, guard)` | |
| `oidc` | `useOidc(app, opts)` | see [OIDC](33-oidc.md#configuration) |
| `auth_flows` | `authFlows(app, provider, opts)` and `useAuthFlows(app)`; a code `authFlows(app, provider, opts)` call ignores the whole section | see [Account flows](40a-account-flows.md#configuration) |
| `health` | `useHealth(app, checks)` | `livenessPath`, `readinessPath` |
| `securitySchemes` | `useSecurityScheme(app, name, definition, default)` | see [OpenAPI](13-openapi.md#configuration) |

### Rules for hook sections

The [rules of feature sections](#rules-for-feature-sections) hold: a present
section enables the feature, `enabled: false` leaves it off, keys are checked at
load, and a `use*` call given a callable or an instance wins over the whole
section. In addition:

- `useAuth`, `useAuthenticator`, `useApiKeyAuth` and `useSessionAuth` all
  replace the `auth` section.
- `permissions`, `roleExtractor` and `userScope` need an authenticator, from
  the `auth` section, the account flows or code; without one startup fails.
- Configured account flows (an `auth_flows` section or a `gebweb.authFlows`
  call) join the authentication: after the `auth` section's listed
  `authenticators` and before `apiKey`, `jwt` and `session`, so `auth` may
  name only `user`. With no `auth` section they authenticate alone: the
  `@Auth` and role gates work, but a handler receives the user as a typed
  parameter only once `auth` names its class. See
  [Account flows](40a-account-flows.md#configuration).
- The `health` routes mount when the file loads, the check classes are built
  at startup. The `oidc` callback routes and the `auth_flows` account routes
  also mount at load, from the provider names, so the route table lists them
  without starting the app.
- `useAuthenticator(app, user, callable)` stays code-only; to configure a
  custom scheme, implement `Authenticator` and list the class under
  `auth.authenticators`.

## Reference

| API | Purpose |
|-----|---------|
| `loadConfig(app, path = "config/services.yaml")` | Load parameters/services/bindings and imports/overlay; returns the app. |
| `currentEnv()` | Normalized framework environment name. |
| `connection(app, name = "default")` | The default or a named configured `db.Connection`. |
| `sessionStore(app)` | The session store of the `session` section or `useSession`; also injected as `web.session.SessionStore`. |
| `parameter(app, key, value)` / `getParameter(app, key)` | Store a value / read with marker resolution. |
| `service(app, id)` / `hasService(app, id)` | Resolve a service / check registration. |
| `serviceIds(app)` | Registered service IDs, excluding aliases. |
| `pluginSection(app, name)` | The options of a [plugin's section](16-plugins.md#a-configuration-section-of-its-own), markers resolved; `null` without one. |
| `taggedServices(app, tag)` / `taggedServiceIds(app, tag)` | Tagged instances / IDs in registration order. |
| `tagsForService(app, id)` | Tags for one service. |
| `interfaceBindings(app)` | Interface-name to service-ID bindings. |
| `useSecrets(app, provider = null)` | Attach a secrets provider; with none, the per-environment store with the `secrets` section's legacy vault. |
| `environmentSecrets(root = "config/secrets")` | The per-environment store as a `SecretsProvider`. |
| `encryptSecretValue(name, value, key)` | One per-environment secret file body, bound to `name`. |
| `redisClient(app, name = "default")` | The pool of a client of the `redis` section. |
| `encryptedFileSecrets(path)` / `encryptSecrets(values, key)` | Read a vault provider / create encrypted vault text. |
| `bindConfig(app, ConfigClass, opts = {})` | Hydrate and validate a typed configuration object. |

These APIs are on `gebweb`. See [Dependency injection](06a-dependency-injection.md),
[CLI](15-cli.md), [Deployment](37-deployment.md) and [Security](27-security.md).
