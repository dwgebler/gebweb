# The `gebweb` CLI

<!-- doctest:package myapp -->

<!-- doctest:strict -->

The `gebweb` binary is the developer interface to the framework. It
scaffolds projects, runs them with hot-reload, builds release
binaries, prints the routes table, emits boilerplate files, runs
schema migrations, and drives the background-job + messaging worker.

## An entry point the CLI can run

`dev`, `routes` and `build` use `src/main.gb` by default. Keep application
construction separate from the entry point so tests can build the same app
without starting a server. This small application declares its database in
`config/services.yaml`, keeps the connection in a repository and lets
discovery construct the controller:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:status.db"
```

Put this in `src/status_app.gb`:

<!-- doctest:file status_app.gb -->
```gb
import db;
import gebweb;

class StatusRepository {
    db.Connection conn;

    func StatusRepository(db.Connection conn) {
        this.conn = conn;
    }

    func ready(): bool {
        return this.conn.queryOne("SELECT 1 AS ready")["ready"] == 1;
    }
}

@Controller("/health")
class HealthController {
    StatusRepository repository;

    func HealthController(StatusRepository repository) {
        this.repository = repository;
    }

    @Get("")
    func show(): dict<string, bool> {
        return {"ready": this.repository.ready()};
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

Then `src/main.gb` checks the arguments and serves; the framework opens the
configured database at startup and closes it at shutdown:

<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import gebweb.cli as cli;
import status_app;

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "status"});
    gebweb.cli(status_app.build(), {"name": "status", "port": 8080});
    return 0;
}
```

`gebweb routes` prints this table and returns without opening a listener:

```text
METHOD  PATH                          HANDLER
GET     /health                       HealthController.show
```

The same factory works in a test or a short diagnostic script, here with the
default connection replaced by an in-memory database:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import status_app;

let client = gebweb.TestClient(status_app.build({"connections": {"default": "sqlite::memory:"}}));
let response = client.get("/health");
io.println(response.status);
io.println(response.json()["ready"]);
```

```text
200
true
```

`DATABASE_URL` replaces the configured URL. `cli.checkArgs` answers `--help`
and `--version`, rejects unknown arguments and applies `--dev` before the app
is built. `gebweb.cli` handles the
HTTP flags and graceful shutdown; see [Deployment](37-deployment.md).

## Install

Gebweb 1.19.0 requires Geblang 1.54.0 or later. Install the Geblang toolchain
first, then download a `gebweb` CLI archive for
your platform from the [Gebweb releases](https://github.com/dwgebler/gebweb/releases/latest).
Extract the binary and put it on your `PATH`. With Go installed, you can install
the CLI from its module instead:

```sh
go install github.com/dwgebler/gebweb/cmd/gebweb@v1.19.0
```

The CLI and the framework package install separately. `gebweb` shells out to
`geblang`, so keep both binaries on your `PATH`. `gebweb new myapp` declares the
framework package in the generated `geblang.yaml`, pinned to the CLI's own
version; run `geblang install` inside `myapp` to fetch it so `import gebweb;`
resolves. In an existing project, `geblang install github.com/dwgebler/gebweb@v1.19.0`
adds and fetches it. See [Getting started](01-getting-started.md#install-gebweb)
for the full sequence.

## `gebweb new [<name>]`

Interactive project wizard. Run with no flags, it prompts for the project
name, type, database, Docker, port and security profile, asks about each
item of the profile, then about trusted proxies, a CI workflow and
[more services](#more-services); pass any of them as flags to skip the
matching prompt, or `--yes` (or pipe stdin) to take defaults
non-interactively.

    gebweb new                                   # fully interactive
    gebweb new blog --type app --db sqlite --yes
    gebweb new api  --type api --db postgres --docker --port 9000 --security strict --yes
    gebweb new shop --type api --with redis,jobs,broker=kafka,mailer=smtp --docker --yes
    gebweb new jobs --type worker --auth token --with jobs,scheduler --yes

| Option | Default | Effect |
|--------|---------|--------|
| `--namespace NS` | From the name: `my-app` becomes `my_app` | Package name and module namespace; a name geblang already provides, such as `log`, is refused. |
| `--type TYPE` | `app` | The kind of project; see [Project types](#project-types). |
| `--auth SCHEME` | The type's first scheme | How callers authenticate; the schemes depend on the type. |
| `--db DRIVER` | `sqlite` | `sqlite`, `postgres`, `pgvector` or `mysql`. |
| `--docker` / `--no-docker` | No Docker files | Generate or explicitly decline Docker files. |
| `--port PORT` | `8080` | Port written to `src/main.gb`, `.env` and Docker configuration. |
| `--security PROFILE` | `standard` | `minimal`, `standard` or `strict`; see the table below. |
| `--trusted-proxies SPEC` | `none`; `private` with `--docker` | `none`, `private`, or a comma list of IPs and CIDRs, written to `server.trustedProxies`. |
| `--ci` / `--no-ci` | CI workflow | Generate or decline `.github/workflows/ci.yml`. |
| `--with LIST` | No more services | Comma-separated services, each `name` or `name=variant`; repeatable; `all` picks every service with its default variant. See [More services](#more-services). |
| `--yes`, `-y` | Interactive on a terminal | Accept unspecified defaults without prompts; a project name is still required. |

### Project types

| Type | Generates | `--auth` schemes (first is the default) |
|------|-----------|------------------------------------------|
| `app` | Server-rendered pages with templates, assets, sessions and CSRF. | `none`, `accounts` |
| `api` | A JSON API. | `none`, `accounts`, `apikey` |
| `realtime` | A WebSocket and SSE room with a browser page; see [Realtime projects](#realtime-projects). | `none`, `session`, `token` |
| `mcp` | An MCP server over HTTP with [`gebweb.useMcp`](28a-mcp.md); see [MCP projects](#mcp-projects). | `apikey`, `jwt`, `oauth`, `none` |
| `agent` | An LLM agent API with tools and streaming; see [Agent projects](#agent-projects). | `none`, `accounts`, `apikey` |
| `worker` | Jobs, scheduled tasks and message handlers, with health and metrics on a private ops address; see [Worker projects](#worker-projects). | `none`, `token` |
| `mcp-stdio` | A plain Geblang MCP server over stdio; see [Stdio MCP servers](#stdio-mcp-servers). | |
| `serve` | A minimal app for `geblang serve` (Geblang 1.54.0 or later); see [Serve projects](#serve-projects). | |

`--auth accounts` is the `auth` service below, and `--with auth` stays a
spelling of it on `app`, `api` and `agent`. `--auth apikey` on `api` and `agent` checks
one key: callers send `API_KEY` in the `X-API-Key` header, an `ApiKeys`
resolver compares digests, `@Auth` gates the generated API controllers, and
production reads the key with `%secret(API_KEY)%`. An option that does not apply to the type
is refused with a message naming the type, and interactive mode asks only the
questions that apply: a `worker` takes no `--security` or
`--trusted-proxies`, and `mcp-stdio` and `serve` take only `--namespace`,
`--docker` and `--ci`.

The security profile chooses the request guards:

| Profile | Generates |
|---------|-----------|
| `minimal` | Security headers only. |
| `standard` | Security headers, the [abuse guard](27a-waf.md#the-abuse-guard) with its defaults, the [WAF](27a-waf.md) in `block` mode (`log` in the `dev` and `test` environments), a rate limit of 20 requests a second (burst 40) per client and, for an `api` or `agent` project, a CORS section that is off until `CORS_ENABLED=true`. |
| `strict` | As `standard`, but the WAF blocks and bans a client after 5 matches in 10 minutes for 15 minutes, the abuse guard bans after 2 probes, both ban into the [connection blocklist](09-middleware.md#connection-blocklist), and the rate limit is 10 a second (burst 20). |

The profile writes the `abuseGuard`, `rateLimit` and `waf` sections of
`config/services.yaml`. For an `api` or `agent` project it also writes a `cors`
section switched by the environment, unless you answer no to the CORS prompt
(`minimal` writes none of these sections):

```yaml
cors:
  enabled: "%env(bool:CORS_ENABLED:-false)%"
  origin: "%env(CORS_ORIGIN)%"
```

With nothing set, CORS is off and the app sends no CORS headers. To let a
browser on another origin call the API, set `CORS_ENABLED=true` and set
`CORS_ORIGIN` to that origin, for example in `.env`; `.env.example` lists
both. With `CORS_ENABLED=true` and no `CORS_ORIGIN`, the app does not start.
With the WAF, `config/services_dev.yaml` and
`config/services_test.yaml` set `waf: {mode: log}`, so a false match during
development or in the tests is logged, not blocked; see
[Actions](27a-waf.md#actions-block-log-and-count).

Behind a reverse proxy or load balancer, the app sees the proxy's address
unless it trusts the proxy's `X-Forwarded-*` headers. The answer becomes the
[`server` section](37-deployment.md)'s `trustedProxies`; `private` trusts the
private ranges, which covers a Docker Compose network. `GEBWEB_TRUSTED_PROXIES`
replaces the list for one deployment.

The CI workflow runs on every push and pull request: it downloads the Geblang
release the framework needs, runs `geblang install` and
`geblang check --strict` on `src/` and `tests/`, and runs `tests/` on the VM
and on the evaluator.

The generated project takes its setup from configuration, so the code holds
only the application. Its modules live under the `myapp` namespace, the
package name in `geblang.yaml`, and are grouped by concern; see
[Project layout](01a-project-layout.md) for the other layouts and when to use
them:

```text
myapp/
  geblang.yaml            package manifest (name: myapp); depends on the framework package
  config/services.yaml    the framework features the app uses
  .env                    GEBWEB_PORT, DATABASE_URL and (app) CSRF_SECRET; not committed
  .env.example            the same names with placeholder values; committed
  .env.test               test-only values, read when GEBWEB_ENV=test
  .gitignore              build/, *.db, .env, .env.local, .env.*.local and key files
  .github/workflows/ci.yml  check and test on every push (unless --no-ci)
  migrations/001_create_widgets.sql
  migrations/002_create_sessions.sql  app only: the session section's table
  src/
    main.gb               module main; the entry point
    app.gb                module myapp.app; build(): the app
    domain/widget.gb      module myapp.domain.widget; the entity and its input type
    storage/widget_repository.gb
    web/home_controller.gb  (widget_controller.gb for api)
    web/audit_middleware.gb  an example @Middleware class
  tests/
    app_test.gb           TestClient suite
    support/test_app.gb   module myapp.tests.support.test_app; the shared test setup
  templates/, assets/     app only: a page and a CSS/TS asset
```

`src/main.gb` checks the arguments with `cli.checkArgs`, which answers
`--help` and `--version` and rejects unknown flags before the app is built,
then hands the app to `gebweb.cli`, which handles `--port` and `--dev`, opens
the configured database at startup and closes it on Ctrl+C or SIGTERM; see
[Deployment](37-deployment.md):

<!-- doctest:skip generated by gebweb new; the CLI tests check it matches -->
```gb
module main;
import myapp.app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    let defaults = {"name": "myapp", "port": 8080};
    cli.checkArgs(args, defaults);
    gebweb.cli(application.build(), defaults);
    return 0;
}
```

`src/app.gb` builds the app and imports the controllers and the example
middleware so discovery finds them. It takes no connection: the repository's
constructor asks for the database and the container supplies the default
connection:

<!-- doctest:skip generated by gebweb new; the CLI tests check it matches -->
```gb
/**
 * Builds the app; configuration comes from config/services.yaml and the environment.
 * @allowUnusedImports
 */
module myapp.app;
import myapp.web.audit_middleware;
import myapp.web.home_controller;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

Every project's `config/services.yaml` turns on the database, request ids,
security headers and the `/healthz` and `/readyz` endpoints. An `app` project
adds database-backed sessions, CSRF protection, views from `templates/` and
the compiled assets; an `api` project carries a commented `securitySchemes`
example instead, because that section needs an authenticator. The profile's
guard sections follow, and both end with commented `jobs`, `mailer`, `redis`
and `cache` sections to uncomment. The `standard` `app` file:

```yaml
## Each section turns a framework feature on; see Configuration in the
## Gebweb manual. The database URL comes from DATABASE_URL.
database: {}
requestContext: {}
security: {}
health: {}
session:
  driver: database
csrf:
  secret: "%env(CSRF_SECRET)%"
views:
  dir: templates
staticAssets:
  dir: build/assets

## Request guards (standard profile); see the WAF chapter of the manual.
abuseGuard: {}
rateLimit:
  perSecond: 20
  burst: 40
waf:
  mode: block                        # the dev and test overlays log instead

## More features: uncomment a section to turn it on.
# jobs:
#   maxAttempts: 5
# mailer:
#   url: "log:"                     # MAILER_URL overrides
#   from: "noreply@example.com"
# redis:
#   url: "redis://localhost:6379/0"  # REDIS_URL overrides
# cache:
#   driver: redis
#   ttl: 300
```

`.env` sets `DATABASE_URL` as a URL: `sqlite:./app.db`,
`postgres://app:app@localhost:5432/app?sslmode=disable` or
`mysql://app:app@localhost:3306/app`. An `app` project also gets a random
`CSRF_SECRET`. `.env` is ignored by git because it holds that secret; set the
same variables in the real environment in production. `.env.example` is the
committed template: the same names with placeholder values and a reminder to
generate a secret with `openssl rand -hex 32`. Copy it to `.env` on a new
checkout. `.gitignore` also covers `.env.*.local`, `config/secrets.key` and
`config/secrets/*.key`.

`.env.test` points at an `app_test` database and is read instead of
`.env.local` when `GEBWEB_ENV=test` (`GEBWEB_ENV=test gebweb migrate up`
prepares it). In an `app` project it also holds a `CSRF_SECRET` labelled
test-only, so a fresh clone's tests pass without a `.env`. The generated tests
set `GEBWEB_ENV=test` before they build the app. See
[Configuration](29-services-yaml.md) for every section and the order in which
the environment and the files apply.

The test suite builds the same app on an in-memory SQLite database through the
`connections` option, whatever the project's database, so it never touches the
development database and needs no database server. `tests/support/test_app.gb`
(module `myapp.tests.support.test_app`) holds that setup once for every test
file: it sets `GEBWEB_ENV=test` before it builds the app, lowers the framework
logger to warnings so startup and shutdown lines stay out of the test output,
and creates the tables the migrations would:

<!-- doctest:skip generated by gebweb new; the CLI tests run it -->
```gb
export func build(): gebweb.GebwebApp {
    sys.setenv("GEBWEB_ENV", "test");
    dict<string, string> connections = {"default": "sqlite::memory:"};
    let app = application.build({"connections": connections});
    gebweb.useLogger(app, log.stdout({"level": "warn"}));
    let conn = gebweb.connection(app);
    conn.exec(
        "CREATE TABLE widgets (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)"
    );
    conn.exec(
        "CREATE TABLE sessions (id TEXT PRIMARY KEY, data TEXT NOT NULL, expires_at INTEGER NOT NULL)"
    );
    return app;
}
```

Each test builds a fresh app from it and shuts it down afterwards:

<!-- doctest:skip generated by gebweb new; the CLI tests run it -->
```gb
func setUp(): void {
    this.app = test_app.build();
    this.client = gebweb.TestClient(this.app);
}

func tearDown(): void {
    gebweb.shutdown(this.app);
}
```

The same module defines `Visitor`, a client for writes. In an `app` project it
keeps a cookie jar and sends the CSRF cookie back in `X-CSRF-Token`, so posts
pass the `csrf` check; in an `api` project it posts as it is.

`src/web/audit_middleware.gb` is the class `gebweb generate middleware Audit`
writes: a `@Middleware` class implementing both phases, which passes every
request and response through unchanged. Put cross-cutting request handling
there, or delete it and its import; see
[Middleware classes](09-middleware.md#middleware-classes).

Repositories return typed entities; create input has validation and no
writable ID. The reversible initial migration lives in
`migrations/001_create_widgets.sql`, and an `app` project's
`migrations/002_create_sessions.sql` creates the table its database sessions
use; run `gebweb migrate up` before starting the app. Schema changes belong in migrations, not constructors. With
`--docker` the project also gets a `Dockerfile` and `compose.yaml`; see
[`gebweb docker`](#gebweb-docker). Run `geblang install` inside the new
project before running `gebweb dev` or `gebweb build`.

### More services

`--with`, or the interactive "Configure more services?" question, adds
services beyond the database. Each one writes its `config/services.yaml`
section, its variables in `.env`, `.env.example` and `.env.test`, a small
working sample module placed by the layout, and a test of that sample. The
first variant is the default:

| Service | Variants | Generates |
|---------|----------|-----------|
| `connections` | Names joined by `+`, default `reporting` | Named connections on the project's driver, each from `DATABASE_<NAME>_URL`, and GET `/status/connections`. |
| `redis` | | A `redis` section; the cache, sessions, rate limits, bans, idempotency keys and locks move onto it; a cached GET `/token`. |
| `jobs` | | A `jobs` section, a `@Job` handler, POST `/welcome` and `src/worker.gb`. |
| `scheduler` | | A `scheduler` section and a `@Scheduled` task; selects `jobs`, whose worker ticks it. |
| `broker` | `rabbitmq`, `kafka`, `sqs`, `stomp` | An `events` handle, an `@OnMessage` handler and POST `/events`, which calls `gebweb.publishMessage`. |
| `logging` | `FORMAT:SINK`, default `text:stdout` | A `logger` section; formats `text`, `json`; sinks `stdout`, `file`, `syslog`, `cloudwatch`, `s3`, `database`. |
| `mailer` | `log`, `smtp`, `ses` | A `mailer` section, a mail template and POST `/contact`. |
| `storage` | `file`, `s3` | A `storage` section and POST `/uploads`. |
| `llm` | `anthropic`, `openai`, `bedrock` | An `llm` section, a client module and POST `/summary`. |
| `secrets` | | `config/services_prod.yaml`, which reads production values with `%secret()%`. |
| `metrics` | | Prometheus text at GET `/metrics`. The section has `allowIps: ["127.0.0.1"]`, so outside `dev` and `test` only the same host may read it; add your Prometheus host or a `token` ([Health checks](32-health-checks.md#who-may-read-metrics)). |
| `i18n` | | `messages/en.yaml` and `messages/fr.yaml`, and GET `/greeting`. |
| `auth` | | `app`: sign-up, sign-in and an account page that sends signed-out browsers to the sign-in page (`loginPath`), and selects `mailer`. `api`: POST `/auth/register`, POST `/auth/token` (a JWT signed with `JWT_SECRET`) and GET `/me`. Both add a `users` migration. |

Credentials are `%env()%` markers. The tests need no running services:
`config/services_test.yaml` applies when `GEBWEB_ENV=test` and moves Redis
features to memory, switches the broker and the logger section off, and
`.env.test` points mail and storage at `memory:` (the environment wins over a
section's `url`). Named connections and the job queue use in-memory SQLite,
the LLM test injects a stub client, and the broker test registers a recording
queue in code.

With `jobs` or a `broker`, `src/worker.gb` (module `myapp.worker`) builds the
app and returns `gebweb.workerCli(app, args)`. Run the job worker, which also
ticks scheduled tasks, and the message consumers as separate processes:

```sh
gebweb worker --entry myapp.worker
gebweb worker --entry myapp.worker --messaging-only
```

`gebweb build --entry src/worker.gb --out build/worker` builds it as a second
binary. With `--docker`, the Dockerfile copies it beside the app, and
`compose.yaml` runs a `worker` and a `messaging-worker` service and the
backing services for development: Redis, Mailpit for SMTP, MinIO with its
bucket for S3, and RabbitMQ, Kafka, LocalStack SQS or ActiveMQ for the broker.
Extra databases on PostgreSQL or MySQL are created by
`docker/initdb/01-databases.sql` on the database's first start.

### Realtime projects

`--type realtime` is an `app` project plus a room in
`src/web/room_controller.gb`, built on the shared
[`gebweb.Hub`](11-websockets-and-sse.md#broadcasting-with-a-hub):

| Route | Does |
|-------|------|
| GET `/room` | A page (`templates/room.html`, `assets/room.ts`) that chats and lists announcements. |
| GET `/room/ws` | A `@WebSocket` chat: each message goes to everyone else in the room. |
| GET `/room/events` | The room as server-sent events, through [`gebweb.sseHub`](11-websockets-and-sse.md#live-sse-from-a-hub). |
| POST `/room/widgets` | Creates a widget and broadcasts it to the room. |

`--auth session` adds the accounts pages of the `auth` service and puts
`@Auth` on every room route, so the upgrade and the feed need the session
cookie. `--auth token` instead verifies a JWT signed with `JWT_SECRET` (HS256)
from the `Authorization` header, through a `MemberClaims` resolver; it has no
page, since browsers cannot send that header on a WebSocket, and the POST route
is `@CsrfExempt` because the bearer token already authenticates it. With
`--with redis`, the `broadcast` section uses the Redis backplane, so every
instance's room sees each message.

`tests/room_test.gb` checks the announcement in process, then starts a real
listener with `gebweb.listen` and drives the WebSocket and SSE routes, signed
in or with a token when the project has authentication.

### MCP projects

`--type mcp` serves the widgets to AI clients at `/mcp` instead of a REST API.
`src/mcp/widget_tools.gb` is the provider named by the `mcp` section of
`config/services.yaml`: the `listWidgets` and `createWidget` tools, the
`widgets://all` resource and the `describeWidget` prompt.

| `--auth` | Clients send | Configured as |
|----------|--------------|---------------|
| `apikey` | `MCP_API_KEY` as a bearer token | An `apiKey` authenticator whose `McpKeys` resolver compares digests; production reads the key with `%secret(MCP_API_KEY)%`. |
| `jwt` | A JWT signed with `JWT_SECRET` (HS256) | A `jwt` authenticator with the `MemberClaims` resolver. |
| `oauth` | An RS256 token from the authorization server at `OAUTH_ISSUER`, with `MCP_RESOURCE` as its audience | A `jwt` authenticator keyed by `OAUTH_PUBLIC_KEY`, and `resourceMetadata` so clients discover the authorization server (RFC 9728). |
| `none` | Nothing | `auth: false`; `src/main.gb` binds to 127.0.0.1 and the README warns that anyone who can reach the port can call the tools. With `--docker`, compose sets `GEBWEB_HOST: 0.0.0.0` inside the container and publishes the port on the host's 127.0.0.1 only. |

`tests/mcp_test.gb` starts a real listener and calls the tools, resource and
prompt with `mcp.connect`; with authentication it also checks that a caller
without a token gets `401`. The endpoint answers loopback host names only, so
list the public host name in `allowedHosts` before deploying.

### Agent projects

`--type agent` is an `api` project plus an assistant that answers questions
about the widgets. It turns on the `llm` service (`--with llm` picks the
provider; Anthropic by default) and skips the `llm` service's summary sample.

| Route | Does |
|-------|------|
| POST `/chat` | Runs the conversation and returns `{reply, turns}`; a provider failure is `503`. |
| POST `/chat/stream` | The same, as server-sent events: `tool` for each tool call, `text` as the reply streams, then `done`, or `error`. |

The request body is `{"messages": [...]}`, up to 20 messages with the role
`user` or `assistant`: the client keeps the conversation. `Assistant`
(`src/agent/assistant.gb`) runs `llm.conversation` with the methods of
`WidgetTools` as tools, streaming with `stream: true` on `/chat/stream`. When
`AGENT_MCP_URL` is set it also connects to that MCP server, with
`AGENT_MCP_TOKEN` as the bearer token, and offers its tools.

`ChatLimit`, a route middleware on the chat controller, limits each caller to
`chat.burst` requests at once and `chat.perSecond` after that. With
`--auth accounts` or `--auth apikey` the routes need authentication and the
limit is per account; with `--auth none` it is per IP address.
`tests/chat_test.gb` registers an `llm.fake` before the first request, so it
makes no provider calls, and streams over a real listener.

### Stdio MCP servers

`--type mcp-stdio` is a plain Geblang package with no Gebweb dependency, for
an MCP server that desktop AI applications start as a child process:
`src/server.gb` builds the server (the `countWords` tool, the `about://server`
resource and the `explain` prompt) and `src/main.gb` serves it on standard
input and output. `tests/server_test.gb` calls it in process with
`mcp.connectTo`. Build it with `geblang build --entry <namespace>.main --out
build/server`; the README shows the client configuration that points at the
binary. `--docker` adds a `Dockerfile` for that binary, run by clients with
`docker run -i --rm`, and no `compose.yaml`. `--db`, `--with`, `--auth`,
`--port`, `--security` and `--trusted-proxies` do not apply.

### Serve projects

`--type serve` generates an app for `geblang serve`, which needs Geblang 1.54.0
or later: `src/main.gb` exports `handle`, `serverOptions` and `shutdown`
through the adapter in
[Serving with `geblang serve`](37-deployment.md#serving-with-geblang-serve),
`src/web/hello_controller.gb` holds the routes and `tests/` tests them with
the `TestClient`. Run it with `geblang serve --dev src/main.gb` and build it
with `geblang build --serve --entry <namespace>.main --out build/app`.
`--docker` adds a `Dockerfile` that runs that binary on `0.0.0.0:8080`. There
is no `config/`, database or `compose.yaml`; `--db`, `--with`, `--auth`,
`--port`, `--security` and `--trusted-proxies` do not apply.

### Worker projects

`--type worker` generates a project that serves no public HTTP. `--with` takes
`redis`, `jobs`, `scheduler`, `broker`, `logging` and `secrets`, and selects
`jobs` when none of `jobs`, `scheduler` or `broker` is given. The `jobs`
sample is a `widget.process` job that loads a widget by id; the `broker`
sample is the `@OnMessage` handler alone, since another app publishes.

`src/worker.gb` builds the app, starts the ops listener with `gebweb.listen`
on the `ops.address` parameter, then returns `gebweb.workerCli(app, args)`.
The listener serves `/healthz`, `/readyz` and `/metrics` and nothing else.
`OPS_ADDRESS` sets it, and the default `127.0.0.1:9090` keeps it off the
network. With only a broker, the worker runs the message handlers without
`--messaging-only`.

```sh
gebweb worker --entry myapp.worker
```

`--auth token` adds `src/ops/metrics_token.gb`, an `@Middleware` class that
answers `/metrics` with 401 unless the request carries
`Authorization: Bearer` and the `OPS_TOKEN` value, and sets the `metrics`
section's `token` to the same value; the probes stay open for the
orchestrator. Without `--auth token`, the `metrics` section has
`allowIps: ["127.0.0.1"]`, so outside `dev` and `test` only the same host may
read `/metrics`; add your Prometheus host or a `token`. With a reverse proxy
on the same host, set `server.trustedProxies`, as the comment above it says,
or every client the proxy forwards counts as 127.0.0.1. `.env` gets a random token, and with `secrets`
`config/services_prod.yaml` reads it with `%secret(OPS_TOKEN)%`. With
`--docker`, the Dockerfile runs `build/worker`, and `compose.yaml` binds the
ops listener to all interfaces inside the container and publishes it on
`127.0.0.1:9090` only.

## `gebweb doctor`

Run `gebweb doctor` from the project root before investigating a missing route
or a failed startup. It checks the manifest, toolchain and strict source
resolution, then runs the application's entry point in route-printing mode
with the startup phase enabled. That opens the configured database
connections, builds every controller and runs discovery, so configuration,
required settings and dependency injection are exercised without opening a
listener; the app then shuts down. Fix the reported stage before
retrying; the route table shows what was actually loaded.

```sh
gebweb doctor
gebweb doctor --entry src/main.gb
gebweb doctor --static
gebweb doctor --strict
```

`gebweb routes` runs the entry point too but skips the startup phase, so it
opens no connection and builds no controller. `--static` checks sources and dependencies without running
setup; use it when startup requires unavailable infrastructure or has side
effects. The default entry is `src/main.gb`; `GEBLANG_BIN` can select the
compiler executable. Missing dependencies point to `geblang install`. If no
routes are registered but controller files exist, the report explains the
required import from `src/app.gb`. Discovery does not scan source directories.

Doctor also warns about every configuration section that code overrides: an
enabled section whose feature a `use*` call configured with options, a
backend or a hook, a `messaging` section replaced by `useMessageQueue` or
`useMessageTopic`, and a `database` section whose default connection a
code-registered `db.Connection` replaces. Each warning names the section, the
file it came from (after imports and the environment overlay) and the call:

```text
warning: session section in config/services.yaml is ignored: useSession(app, ...) in code configures session
```

It also checks how the project handles secrets, and never prints a value:

- a key file under `config/` that git tracks (`git ls-files`; skipped outside
  a git repository);
- a literal value under a secret-like key in `config/`, as `gebweb build`
  reports it;
- a `%env(NAME:-default)%` marker under a secret-like key: a secret should fail
  when it is missing rather than fall back to a known value;
- `%env()%` variables and `%secret()%` secrets referenced from `parameters`
  that are not set, collected in one warning by name.

```text
warning: config/services.yaml: csrf.secret has a :- default; a secret should fail when it is missing, not fall back
warning: parameters reference values that are not set: env STRIPE_KEY, secret MAIL_PASSWORD
```

Warnings leave the exit status at 0; `--strict` turns them into a failure
(exit 1). Remove the section or the code options, whichever should not apply.

## `gebweb dev`

Runs the project with hot-reload. The CLI watches the project
recursively, including new directories. Source, configuration, environment,
template and asset changes trigger a restart. It sends `SIGTERM` to the child,
allows its normal graceful-shutdown budget, and starts a new one. Burst saves are coalesced via
a 200 ms debounce.

    cd myapp
    geblang install
    gebweb dev

By default, the entry point is `src/main.gb`. Override with
`--entry`. When the project has an `assets:` block, `gebweb dev`
compiles the asset entry points unminified before each start so changed
assets are ready when the child starts. A failed asset build reports the error
and waits for a correction; it does not start a child using stale output.

| Option | Default | Effect |
|--------|---------|--------|
| `--entry PATH` | `src/main.gb` | Entry file to restart. |

The watcher includes root `.env` files, `geblang.yaml`, `config/`, `src/`,
templates, assets and public files, including directories created after launch.
Generated `build/`, dependency and VCS directories are excluded. Arguments such
as `gebweb dev --port 9000` are forwarded to the app. The app runs in the `dev`
environment and listens on `127.0.0.1` only; pass `--host 0.0.0.0` (or set
`GEBWEB_HOST` or the `host` option) to accept connections from other machines,
or from a browser on Windows when the app runs under WSL. View-template reload
outside the dev process remains a separate policy; see [Templates](04a-views.md).

`gebweb dev` runs the app with `GEBWEB_ENV=dev` unless `GEBWEB_ENV` is already
set to a non-blank value, and prints the value it uses in its start line. So
locally the API docs (`/openapi.json`, `/docs`), development error details, the
request log and the [profiler](36-profiler-bar.md#when-it-runs) (from a
`profiler` section without `enabled`) are on. Set
`GEBWEB_ENV=prod` (or `test`) before `gebweb dev` to run another environment.
A deployed app is not started through `gebweb dev`, so an unset `GEBWEB_ENV`
there still counts as production and keeps those off.

## `gebweb build`

Processes assets/templates and wraps `geblang build` for the bundling step:

    gebweb build               # builds ./build/app
    gebweb build --out dist/myapp
    gebweb build --no-minify   # skip minification
    gebweb build --no-sass     # skip SASS when dart-sass is absent
    gebweb build --no-swagger  # skip embedding SwaggerUI assets

| Option | Default | Effect |
|--------|---------|--------|
| `--entry PATH` | `src/main.gb` | Entry module to bundle. |
| `--out PATH` | `build/app` | Output executable. |
| `--geblang PATH` | `GEBLANG_BIN`, then `geblang` on `PATH` | Compiler used for this build. |
| `--no-minify` | Minification enabled | Leave assets and templates unminified. |
| `--no-sass` | SASS enabled | Skip SASS when its compiler is absent; an installed compiler still runs. |
| `--no-swagger` | SwaggerUI assets embedded | Skip downloading and embedding the UI assets. |
| `--docker` | Disabled | Generate Docker files after a successful build. |
| `--db DRIVER` | `sqlite` | Database service for `--docker`. |
| `--port PORT` | `8080` | Port for generated Docker files, not a compiled-in HTTP setting. |
| `--force` | Disabled | Overwrite Docker files when used with `--docker`. |

`--geblang` and `GEBLANG_BIN` select the compiler for `build`, and `doctor`
honours `GEBLANG_BIN`. Every other command that runs Geblang invokes
`geblang` from `PATH`.

With an `assets:` block in `geblang.yaml`, the asset entry points are
compiled and minified (JS/TS/JSX/CSS via esbuild, SASS via dart-sass),
HTML templates are minified, and the compiled output, `templates/`, and
`public/` are embedded in the binary so it is self-contained. The app
resolves them at run time via `sys.bundleDir()`. See the
[asset pipeline](26-assets.md) chapter for the full config.

`config/` is embedded too, so the binary runs from any directory. The
legacy secrets vault and every key file are left out: `config/secrets.enc`,
`config/secrets.key`, any `.key` file under `config/secrets/`, and any file
the `secrets` section names as `file` or `keyFile`. Per-environment secret
files (`config/secrets/<env>/NAME.enc`) are embedded; they are encrypted and
the binary still needs the key at run time. The build prints each file it
leaves out.

Before compiling, the build refuses a `resources:` entry in `geblang.yaml`
that would include one of those vault or key files: a folder that contains
one (such as `.`, `config` or `config/secrets`), a glob that matches one
(such as `config/*.key`), or the file itself. Entries are compared by real
path, so a symbolic link to one of those files, a folder that holds such a
link, and a `../` or absolute spelling of a project path count the same, and
an entry that resolves outside the project is refused. The templates and
`public/` folders the build embeds are checked the same way, and a link in
`config/` to a secrets file is left out like the file. The error names each
entry and file. List the specific files or subfolders the app needs instead, such as
`config/services.yaml` or `config/secrets/prod`; `gebweb build` embeds
`config/` without its secrets files by itself.

Anything else in `config/` can be extracted from the binary. The build warns
on stderr, naming the file and key path but never the value, when it embeds:

- a literal value (one without a `%env()%` or `%secret()%` marker) under a
  secret-like key: `secret`, `password`, `passwd`, `apiKey` or `api_key`,
  `secretKey`, `accessKey`, `token`, `privateKey`, `stateSecret` and `keys`,
  matched case-insensitively and as a suffix (`csrfSecret`, `dbPassword`);
- a key, PEM or `.env` file.

```text
gebweb build: warning: config/services.yaml: mailer.password holds a literal value that is embedded in the binary; use %env(NAME)% or %secret(NAME)%
```

The warnings do not stop the build. See
[embedded configuration](29-services-yaml.md#embedded-configuration-in-a-built-binary)
for the precedence rules.

`--no-swagger` does not disable the documentation routes. Disable SwaggerUI
in the app or provide its assets separately when using that flag; see
[OpenAPI](13-openapi.md).

`gebweb build --docker` also generates a Dockerfile and compose.yaml after
building (see `gebweb docker` below).

## `gebweb docker`

Generates a `Dockerfile`, `compose.yaml` and `.dockerignore` for the project:

    gebweb docker                      # sqlite, port 8080
    gebweb docker --db postgres
    gebweb docker --db pgvector --port 9000
    gebweb docker --out dist/myapp     # use a custom build output
    gebweb docker --force              # overwrite existing files

The Dockerfile copies the host-built binary (`gebweb build`) into a
`gcr.io/distroless/base-debian12` image (including glibc) and wires
`GEBWEB_PORT`. It does not copy `config/`: the binary embeds it, without key
files. Inject secrets when the container starts, never into the image. A
legacy `config/secrets.enc` vault is not embedded, so mount it or move its
values to the per-environment store described under `gebweb secrets` below.

The compose file runs the app service with the port and `.env` wired in, plus
an optional database service. The container always listens on the generated
port; `GEBWEB_PORT` in the shell or `.env` only chooses the published host
port, as in `GEBWEB_PORT=9090 docker compose up`. Its `env_file` is for local runs; a comment in
the file says so. In production pass the variables through the orchestrator or
`docker run --env-file`; see [Deployment](37-deployment.md#configuration-and-secrets-in-production).
When the project has `config/services.yaml`, the app service sets
`DATABASE_URL` to the database service (for `sqlite`, a file in the `/data`
volume), which wins over the value in `.env`:

- `sqlite` (default): no DB service; `./var/data` on the host is mounted at
  `/data` and holds the database file.
- `postgres`: `postgres:16` with a healthcheck and named volume.
- `pgvector`: `pgvector/pgvector:pg16` (postgres with the vector extension).
- `mysql`: `mysql:8` with a healthcheck and named volume.

The database services publish their port (5432 or 3306), so `gebweb migrate`
and `gebweb dev` on the host reach them with the `.env` URL. The binary does
not run migrations; apply them from the host before starting the app:

```sh
gebweb build --docker
docker compose up -d db
gebweb migrate up
docker compose up --build
```

With `sqlite`, migrate the mounted file instead:
`DATABASE_URL=sqlite:./var/data/app.db gebweb migrate up`.

| Option | Default | Effect |
|--------|---------|--------|
| `--db DRIVER` | `sqlite` | Choose the database service described above. |
| `--out PATH` | `build/app` | Binary copied into the image, with its adjacent `.NOTICES.txt` file. |
| `--port PORT` | `8080` | Published application port. |
| `--force` | Disabled | Replace existing generated files. |

Build for the target container platform before packaging: this command generates
files and does not cross-compile the executable.

`.dockerignore` keeps local secrets and data out of the build context:
`.git`, `.env` and `.env.*` (except `.env.example`), `*.key`, `*.pem`,
`config/secrets.key`, `config/secrets/*.key`, SQLite database files and `var/`.

Existing `Dockerfile`, `compose.yaml` and `.dockerignore` are left untouched
unless `--force` is given, so your edits are safe. The same flags work on `gebweb build --docker`,
which builds the binary first and then generates the files.

## `gebweb routes`

Runs the app with `GEBWEB_PRINT_ROUTES=1` set. `gebweb.cli` and
`gebweb.serve` detect the variable, print the route table and return
without binding a port. Code that runs before them, such as reading
required configuration, still runs. To format a table in your own code,
use `gebweb.formatRouteTable(gebweb.routes(app))`.

`--entry PATH` selects a different entry file (default `src/main.gb`). Because
the app executes, route inspection can still open databases, run migrations or
require secrets; give CI the configuration its startup needs.

    $ gebweb routes
    METHOD  PATH                          HANDLER
    GET     /                             PagesController.index
    GET     /hello/{who}                  PagesController.hello

## `gebweb config`

Prints the configuration the app loads: `config/services.yaml`, its imports and
the overlay for the environment, with markers resolved. A value that came from
a marker carries it as a comment, and each section names the file it came from.

    $ gebweb config --env prod
    # from config/services.yaml
    database:
      url: postgres://app:xxxxx@db.internal/app # %env(DATABASE_URL)%
    # from config/services_prod.yaml
    cors:
      origin: https://example.com

Passwords in URLs, every value under a key whose name contains `key`,
`secret`, `token`, `password`, `passwd`, `passcode`, `passphrase`,
`credential` or `authorization` (ignoring case, `_` and `-`, at any depth, so
`signingKey`, `credentials` and an `Authorization` header all count), every
value under a key with `pass` or `pwd` as a whole word of its name (such as
`smtpPass`, `SMTP_PASS` or `db.pwd`, but not `bypass`), every value that
starts with `-----BEGIN` and contains `PRIVATE KEY` under any name, the names
`gebweb build` warns about, and every `%secret(...)%` value print as `xxxxx`.
A connection string without `://` is masked the same way: one with a
`user:password@` part, such as `app:pass@tcp(db:3306)/shop`, prints as
`xxxxx@tcp(db:3306)/shop`, and one containing `password=` or a `pwd=` key
prints as `xxxxx`. A `pwd` query parameter in a URL prints as `pwd=xxxxx`,
like `password`.
A webhook URL prints as its scheme and host followed by `/xxxxx`, since its
path or query carries the secret. A URL counts as a webhook URL when its key
name contains `webhook` (ignoring case), at any depth, or when its host starts
with `hooks.` or its path contains `webhook`. A marker that does not resolve
prints as `null`, with the reason in its comment. `--env NAME` loads as
`GEBWEB_ENV=NAME` (default: `GEBWEB_ENV`, else `prod`), `--section NAME` prints
one top-level section and `--json` prints the values as JSON, without comments.
It runs the entry with `GEBWEB_CONFIG_DUMP` set; the app does not start.

## `gebweb openapi`

Writes the app's OpenAPI document, the one `/openapi.json` serves, also when
the docs routes are turned off:

    gebweb openapi                        # JSON on stdout
    gebweb openapi --out openapi.yaml     # YAML, from the suffix
    gebweb openapi --format yaml          # YAML on stdout

It runs the entry with `GEBWEB_OPENAPI` set. The app does not start: the
security schemes are read from the `auth`, `auth_flows`, `session` and
`securitySchemes` settings, so no database, session store or user provider is
opened for them. Only a class in `auth.authenticators` that extends the built-in
authenticator to publish its own scheme is built. Settings the app requires, such as environment variables without a
default, must still be set. See
[OpenAPI](13-openapi.md#spec-access-from-code).

## `gebweb generate <kind> <Name>`

Emits starting-point files for one class or file. `Name` must be PascalCase
(letters and digits, starting with a capital). File and module names use its
snake_case form, so `OrderLine` becomes `order_line`. The command checks every
target first and writes nothing when any of them already exists.

Generated modules follow the project's layout. When the `name` in
`geblang.yaml` is a valid module namespace, as in a project from `gebweb new`,
each file goes to the directory for its concern and its module is named
`<namespace>.<directory>.<file>`: `myapp.web.invoice_controller`. Tests go to
`tests/`. When the name is not a namespace, such as `my-app`, files go
straight into `src/` with short module names and tests sit beside them. See
[Project layout](01a-project-layout.md). The table shows the layered paths:

    gebweb generate controller Invoice    # src/web/invoice_controller.gb
    gebweb generate test Invoice          # tests/invoice_controller_test.gb
    gebweb generate job SendInvoice       # src/background/send_invoice_job.gb
    gebweb generate mail Welcome          # src/background/welcome_mail.gb + templates/emails/welcome.html
    gebweb generate migration AddEmails   # migrations/<timestamp>_add_emails.sql

| Kind | Writes | Contents |
|------|--------|----------|
| `controller` | `src/web/<name>_controller.gb` | Exported `<Name>Controller` with `GET /<names>` and `GET /<names>/{id}` stubs. |
| `test` | `tests/<name>_controller_test.gb` | `TestClient` test for the controller that `generate controller <Name>` writes. |
| `dto` | `src/domain/<name>_dto.gb` | Class with example fields to replace. |
| `entity` | `src/domain/<name>.gb` | `@Entity("<name>s")` class with an `@Id` and a `name` field, and its `CREATE TABLE` in a comment. |
| `repository` | `src/storage/<name>_repository.gb` | An entity plus `<Name>Repository` extending `gebweb.SqlRepository`. |
| `factory` | `src/storage/<name>_factory.gb` | `<Name>Factory` extending `gebweb.Factory` for the `generate entity <Name>` class. |
| `seeder` | `src/storage/<name>_seeder.gb` | `<Name>Seeder` extending `gebweb.Seeder`. |
| `migration` | `migrations/<timestamp>_<name>.sql` | The same up/down file as `gebweb migrate create <name>`. |
| `resource` | `src/web/<name>.gb`, `tests/<name>_test.gb` | `@ApiResource` class marked `@Public` (replace it with an auth gate to restrict the routes), with an in-memory repository and a `TestClient` test. |
| `job` | `src/background/<name>_job.gb` | `@Tag("job.handler")` `<Name>Job` with a `@Job("<name>")` handler. |
| `listener` | `src/background/<name>_listener.gb` | `@Tag("event.subscriber")` `<Name>Listener`; `InvoicePaid` listens for `invoice.paid`. |
| `scheduled` | `src/background/<name>_task.gb` | `@Tag("scheduled")` `<Name>Task` with an hourly `@Scheduled` method, id `"<name>"`. |
| `message` | `src/background/<name>_message_handler.gb` | `@Tag("message.handler")` `<Name>MessageHandler` for handle `"<name>"`. |
| `middleware` | `src/web/<name>_middleware.gb` | `@Middleware` class `<Name>Middleware` implementing `gebweb.RequestMiddleware` and `gebweb.ResponseMiddleware`, named `"<name>"` in lower camel case. |
| `plugin` | `src/web/<name>_plugin.gb` | `<Name>Plugin` extending `gebweb.Plugin`. |
| `mail` | `src/background/<name>_mail.gb`, `templates/emails/<name>.html` | `<Name>Mail` extending `gebweb.Mailable` and its template. |

Generated classes are exported, pass `geblang check --strict` and run on both
runtimes. Tagged handlers are picked up by `gebweb.discover(app)` once their
module is imported; see [Background jobs](18-background-jobs.md),
[Events](19-events.md) and [Message brokers](22-messaging.md). Replace the
placeholder fields, payload checks and routes before relying on them.

Generated resources use a process-local `store.Store` and an atomic ID
sequence. Deleting a record does not recycle its ID. This starter repository
loses its data on restart; use `generate repository` and a database for durable
application data. The generated resource tests include deletion followed by
creation to protect existing records.

For a generated controller, resource, handler or middleware, add the import
printed by the generator to `src/app.gb`; discovery mounts imported `@Controller` and
`@ApiResource` classes. Discovery sees imported modules, not every source file. Use
`gebweb routes` to verify controller registration before sending requests.

### Generated code

`gebweb generate controller Invoice` writes:

<!-- doctest:file web/invoice_controller.gb -->
```gb
module myapp.web.invoice_controller;

@Controller("")
export class InvoiceController {
    @Get("/invoices")
    func list(): list<any> {
        return [];
    }

    @Get("/invoices/{id}")
    func get(int id): dict<string, any> {
        return {"id": id};
    }
}
```

and `gebweb generate test Invoice` writes a test that `geblang test tests/` runs.
In a project with `tests/support/test_app.gb`, as `gebweb new` creates, it
builds the app through `test_app.build()`, the same setup as the project's own
tests: the real configuration on an in-memory SQLite database with the
migrated tables, `GEBWEB_ENV=test` and the framework logger lowered to
warnings. It adds the controller with `gebweb.addControllers`, so it runs
before you import the module in `src/app.gb`. The `resource` test is built the
same way and sends its writes through `test_app.Visitor`, which carries the
CSRF token when the project enables `csrf`. Without the helper, both tests
build the app themselves with the same settings.

<!-- doctest:skip imports the scaffold's tests/support/test_app.gb; the CLI tests run it -->
```gb
import myapp.tests.support.test_app as test_app;
import myapp.web.invoice_controller as controller;
import gebweb;
import test;

class InvoiceControllerTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = test_app.build();
        gebweb.addControllers(this.app, [controller.InvoiceController]);
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func listRespondsOk(): void {
        let response = this.client.get("/invoices");
        response.assertStatus(200);
    }

    @test
    func getReturnsTheRequestedId(): void {
        let response = this.client.get("/invoices/7");
        response.assertStatus(200);
        this.assertEquals(7, response.json()["id"]);
    }

    @test
    func unknownRouteIsNotFound(): void {
        let response = this.client.get("/invoices/7/missing");
        response.assertStatus(404);
    }
}
```

`gebweb generate job SendInvoice` writes a handler that rejects a payload
without an id, so a bad enqueue fails in the worker rather than silently:

<!-- doctest:file background/send_invoice_job.gb -->
```gb
module myapp.background.send_invoice_job;
import gebweb;

@Tag("job.handler")
export class SendInvoiceJob {
    @Job("send_invoice")
    func handle(gebweb.Job job): void {
        any id = job.payload["id"];
        if (!(id instanceof string) || (id as string).isEmpty()) {
            throw ValueError("send_invoice needs a non-empty string id");
        }
    }
}
```

`gebweb generate mail Welcome` writes the mailable and its template:

<!-- doctest:file templates/emails/welcome.html -->
```html
<p>Hello {{ name }}</p>
```

<!-- doctest:file background/welcome_mail.gb -->
```gb
module myapp.background.welcome_mail;
import gebweb;

export class WelcomeMail extends gebweb.Mailable {
    string name;

    func WelcomeMail(string to, string name) {
        parent();
        this.to = to;
        this.name = name;
    }

    func subject(): string {
        return "Hello, " + this.name;
    }

    func template(): string {
        return "emails/welcome.html";
    }

    func context(): dict<string, any> {
        return {"name": this.name};
    }
}
```

The job queue, the mailer and the views are turned on in
`config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
jobs:
  pollIntervalMs: 1
mailer:
  url: "memory:"
views:
  dir: templates
```

Importing the modules is enough for discovery to register the job handler.
With a job queue, `gebweb.send` queues the message as a job too, so this
program enqueues one invoice job, queues one message and drains both:

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import gebweb.jobs as jobsmod;
import io;
import myapp.background.send_invoice_job;
import myapp.background.welcome_mail as welcome_mail;
import myapp.web.invoice_controller as invoice_controller;

let app = gebweb.app([invoice_controller.InvoiceController()], {"docs": false});
let client = gebweb.TestClient(app);
gebweb.enqueue(app, "send_invoice", {"id": "inv-1"});
gebweb.send(app, welcome_mail.WelcomeMail("ada@example.test", "Ada"));
gebweb.runWorker(app, {"drainOnce": true});
io.println(jobsmod.stats(app.jobConfig as jobsmod.JobConfig)["completed"]);
io.println(client.get("/invoices/7").text());
io.println((gebweb.mailer(app) as gebweb.MemoryMailer).sent[0]["subject"]);
```

```text
2
{"id":7}
Hello, Ada
```

See [Background jobs](18-background-jobs.md), [Mail](20-mailer.md) and
[Views](04a-views.md) for the sections' keys.

`generate repository OrderLine` writes `src/order_line_repository.gb` with an
`@Entity("order_lines")` class and an `OrderLineRepository` that extends
`gebweb.SqlRepository`. `generate entity`, `factory` and `seeder` with the same
name fit together: the factory imports the entity module and fills its `name`
field. See [Entities and repositories](06d-entities.md) and
[Factories and seeders](06e-factories-and-seeders.md).

## `gebweb generate client <spec> <Name>`

Generates a typed HTTP-client class from an OpenAPI 3.x spec. Accepts
YAML or JSON (JSON is parsed as the YAML subset it is). The output is
a single self-contained module, `src/clients/<name>_client.gb` with
`module <namespace>.clients.<name>_client;` when the manifest name is a
namespace and `src/<name>_client.gb` with `module <name>_client;` otherwise.
`<name>` is the snake_case form of `Name`. The module holds:

- One exported data class per `components/schemas/*` object (`Pet`,
  `NewPet`, ...). Schema fields become typed Geblang fields; the
  schema's `required` list controls nullability (non-required
  becomes `?type`).
- A `<Name>Client` class wrapping the stdlib `http` module. The
  constructor takes a base URL plus an optional `auth` config dict.
  One method per operation; each builds the URL (percent-encoded path
  parameter values, with a value of `.` or `..` sent as `%2E` or `%2E%2E`,
  and a segment whose template text and values together read as `.` or `..`
  sent with every dot as `%2E`; query string from percent-encoded query
  parameters), the headers
  (configured auth and declared header parameters), and the body (`json.stringify`
  of typed DTOs), calls `http.requestWithOptions`, and decodes the
  response into the schema-declared return type via `json.parse`
  or `json.parseAs`. Unsupported union/composition shapes fall back to `any`;
  this is a practical client generator rather than a complete OpenAPI validator.
- Auth: covers the four common security schemes from `components/
  securitySchemes`. The constructor's `auth` dict accepts:
  `bearerToken` (HTTP bearer), `basicUser` + `basicPassword` (HTTP
  basic), and `apiKey` (apiKey scheme, automatically routed to the
  configured header / query parameter / cookie). OAuth2 / OIDC
  schemes use a supplied bearer token; the client does not acquire or refresh it.
- A 4xx / 5xx response raises `RuntimeError` with the HTTP method,
  path, status, and response body so callers can `try` / `catch`
  cleanly.

The spec must be a local file; the generator does not fetch URLs:

```sh
gebweb generate client spec.yaml Petstore
```

In a project named `myapp`, `Petstore` writes
`src/clients/petstore_client.gb`, imported as
`import myapp.clients.petstore_client as petstore;`, and the class is
`PetstoreClient`. The constructor is `PetstoreClient(string baseUrl,
dict<string, any> auth = {})`; supply the base URL explicitly. Generated methods
and DTO fields depend on the spec, so inspect that output before writing calls.

| Auth key | Default | Effect when the spec declares the scheme |
|----------|---------|-----------------------------------------|
| `bearerToken` | `null` | Send an HTTP bearer token. |
| `basicUser`, `basicPassword` | `null` | Send HTTP Basic credentials when both are set. |
| `apiKey` | `null` | Send the key at the location declared by the spec. |

The client exposes the supplied schemes through shared request-building helpers.
Do not assume it selects credentials per operation or implements OAuth login.
Use a client instance configured for its intended API and trust boundary.

Text from the spec is emitted as plain string literals and comment text: a
`${...}` in a path, parameter or key name is sent as literal characters, and a
`*/` in a title or description is written as `* /`. Control characters, line
and paragraph separators and bidirectional formatting characters in comment
text become spaces. A `{name}` placeholder with no matching path parameter
stays literal text in the path. The command fails, naming the path, when a
spec path does not start with `/`. A parameter name ending in `__` becomes a
camelCase name, because generated names such as the `url` module alias
`gebweb_url__` use that suffix.

A method's parameter names come from the spec names, unchanged when they are
valid identifiers and camelCase otherwise (`a-b` becomes `aB`). A name that is
a Geblang keyword, a data class name, a module the client uses (`http`,
`json`, `encoding`), `RuntimeError`, `trimTrailingSlash`, the client class name,
one of the method's own variables (`path`, `query`, `qs`, `requestUrl`,
`extra`, `headers`, `bodyStr`, `r`, `body`) or a name an earlier parameter
of the same method already has, gets the lowest number from 2 that gives a
name no other parameter of the method uses: `type` becomes `type2`, and with
`a-b`, `aB` and `aB2` in that order the parameters are `aB`, `aB3` and `aB2`.
Path parameters come first, then query, then header parameters. The query
key, header name and path placeholder stay the spec's names. The request
body parameter is always `body`.

The client imports only the modules its code uses, so `geblang check
--strict` passes on the generated file.

Regenerate from the source spec; the generated file carries a "do
not edit" header. The CLI refuses to overwrite an existing file,
so delete the old output first when re-running.

## `gebweb migrate <create|up|down|status|diff>`

Applies versioned SQL migrations to the database in `DATABASE_URL`.
See [Database migrations](17-migrations.md) for the file format
and the full subcommand reference.

    gebweb migrate create add_users     # writes migrations/<timestamp>_add_users.sql
    gebweb migrate create auth_flows --auth-flows   # the account-flow tables
    gebweb migrate up                   # applies all pending
    gebweb migrate down --steps 1       # rolls back the most recent
    gebweb migrate status               # prints applied / pending
    gebweb migrate diff --name orders   # writes a migration from @Entity changes

`diff` runs the entry (`src/main.gb`, or `--entry PATH`) up to `gebweb.cli` or
`gebweb.serve` to read the app's `@Entity` classes, compares them with the live
schema and writes a new migration without applying it. Destructive and
type-changing statements are written commented out for review. See
[Generating a migration from entities](17-migrations.md#generating-a-migration-from-entities).

## `gebweb db seed`

Runs the app's seeders: every loaded `gebweb.Seeder` subclass, in ascending
`order()` and then by class name, in one transaction on the app's database.

    gebweb db seed                      # every seeder
    gebweb db seed --class TeamSeeder   # one seeder
    gebweb db seed --entry src/main.gb  # the default entry

Like `routes`, it runs the entry with an environment variable set, here
`GEBWEB_SEED`, and `gebweb.cli` or `gebweb.serve` seeds instead of serving. See
[Factories and seeders](06e-factories-and-seeders.md).

## `gebweb search reindex [<Entity>]`

Rebuilds the full-text index of every `@Searchable` entity, or of the entity
class named on the command line, from the rows already in its table.

    gebweb search reindex                    # every searchable entity
    gebweb search reindex Article            # one entity class
    gebweb search reindex --entry src/main.gb

It runs the entry with `GEBWEB_SEARCH_REINDEX` set, and `gebweb.cli` or
`gebweb.serve` reindexes instead of serving. It prints one line per entity and
fails for a name that is not a searchable entity, or on MySQL. See
[Full-text search](06f-full-text-search.md#rebuilding-an-index).

## `gebweb bans <list|ban|unban>`

Lists, adds and lifts the bans the [WAF and abuse guard](27a-waf.md#manage-bans)
share, in the store of the `bans` section:

    gebweb bans list [--json]
    gebweb bans ban 203.0.113.9 --seconds 3600 [--reason TEXT]
    gebweb bans unban 203.0.113.9

The store must be shared (`driver: redis`): a memory store lives inside the
server process, and the command fails on one. As in the guards, an IPv6 address
bans and unbans its /64. `unban` fails for a key that is not banned. It runs the
entry with `GEBWEB_BANS` set, and `gebweb.cli` or `gebweb.serve` runs the action
instead of serving.

## `gebweb secrets <init|set|get|list|rm|edit>`

Manages the encrypted secrets that `%secret(NAME)%` markers in
`config/services.yaml` resolve to. The CLI has two stores:

- the per-environment store: one file per secret,
  `config/secrets/<env>/NAME.enc`, encrypted with that environment's key,
  `config/secrets/<env>.key`;
- the legacy vault: one file, `config/secrets.enc`, holding every secret as an
  encrypted JSON object, with the key in `config/secrets.key`.

A command uses the per-environment store when `--env` is given, or when
`config/secrets/` already exists; otherwise it uses the legacy vault, so
existing projects keep working unchanged. `--file` or `--key-file` always
select the legacy vault, and cannot be combined with `--env`. Without `--env`,
`<env>` is the lower-cased `GEBWEB_ENV`, or `prod` when it is unset: the same
name the `services_<env>.yaml` overlay uses.

```sh
gebweb secrets init --env prod                  # creates config/secrets/prod.key and config/secrets/prod/
gebweb secrets set STRIPE_KEY --stdin --env prod < stripe-key.txt
gebweb secrets set MAIL_PASSWORD "<value>" --env staging
gebweb secrets get STRIPE_KEY --env prod
gebweb secrets list --env prod                  # names only; needs no key
gebweb secrets rm STRIPE_KEY --env prod
```

`init` writes a fresh 32-byte key (base64, mode 0600) and refuses to replace
an existing key without `--force`; re-keying makes the secrets encrypted with
the old key unreadable. When the project's `.gitignore` does not already
cover the key path, `init` appends it; without a `.gitignore`, `init` creates
one listing the key. A key path outside the project is left out. `set`
replaces an existing secret. A name uses letters, digits, `_`, `.` and `-`;
anything else, such as a path separator, is rejected. Each file holds one line of base64, the nonce
followed by the AES-256-GCM ciphertext, and the secret's name is bound in as
additional data, so a renamed or swapped file fails to decrypt instead of
supplying the wrong value. Commit the `.enc` files; never commit a key.

| Option / environment | Default | Effect |
|----------------------|---------|--------|
| `--env ENV` | Current environment | Use the per-environment store for `ENV`. |
| `--stdin` | Disabled | Read the value for `set` from standard input, removing one trailing newline. |
| `GEBWEB_SECRETS_KEY` | Unset | The key (base64); wins over any key file. |
| `--key-file PATH` | `config/secrets.key` | Legacy vault key file. |
| `--file PATH` | `config/secrets.enc` | Legacy vault file. |
| `--force` | Disabled | Allow `init` to replace an existing key (and, for the vault, the vault). |

The legacy vault takes the same `init`, `set`, `get`, `list` and `rm`
commands without `--env`, plus `edit`, which decrypts the vault to a temporary
JSON file, opens it in `$VISUAL` or `$EDITOR` and re-encrypts it on save. The
edited file must remain a JSON object of name and value strings. The
temporary file has mode 0600 in a new directory with mode 0700 under the
system temporary directory; both are removed when `edit` ends, whether the
edit is saved, the editor fails, the JSON is invalid, or `gebweb` gets
`SIGINT` or `SIGTERM`. On a signal `edit` stops the editor, leaves the vault
unchanged and exits with 130 or 143. The editor's own swap or backup files are
its own to clean up. `edit` does not apply to the per-environment store; use
`set` and `rm`.

```sh
gebweb secrets init                    # config/secrets.key and an empty config/secrets.enc
gebweb secrets set stripe.key --stdin < stripe-key.txt
gebweb secrets edit
```

`get` prints plaintext. A value given on the command line can be kept in shell
history, so prefer `--stdin`. Keep keys out of source control, images and
release bundles; inject `GEBWEB_SECRETS_KEY` in production. See
[Configuration](29-services-yaml.md#secrets) for how markers resolve and
[Deployment](37-deployment.md#configuration-and-secrets-in-production) for
running with them.

## `gebweb worker`

Prefer a module entry exporting `main(list<string> args): int` and returning
`gebweb.workerCli(app, args)` after building the app (with its `jobs`
section) and discovering handlers.
Unlike the HTTP entry point, it passes worker arguments to `workerCli`, not
`cli.checkArgs`. See [Background jobs](18-background-jobs.md) for setup.

```sh
gebweb worker --entry app.worker
gebweb worker --entry app.worker --once
gebweb worker --entry app.worker --max-jobs 10
gebweb worker --entry app.worker stats --format json
gebweb worker --entry app.worker dlq list
```

A module entry (no `.gb` suffix) delegates to `geblang worker --entry MODULE`.
Worker options after `--entry` are forwarded to the module's `main`. `--once`
and `--max-jobs N` bound job processing; `stats` and `dlq list|retry|purge`
operate through that app's configured engine. Run `--help` through the module
for its worker options.

### Legacy file bootstrap

With no `--entry`, or with a `.gb` file path, the command starts the file
(default `src/main.gb`) with `GEBWEB_RUN=worker`. Your entry point must branch
on that variable and select the worker loop: `gebweb.cli` is an HTTP entry
point and does not select worker mode automatically.

| Legacy option | Default | Effect |
|---------------|---------|--------|
| `--entry PATH.gb` | `src/main.gb` | File bootstrap. |
| `--job NAME` | All job names | Repeatable job-name selection via `GEBWEB_WORKER_JOBS`. |
| `--handle NAME` | All configured handles | Repeatable messaging selection via `GEBWEB_WORKER_HANDLES`. |
| `--jobs-only` | No kind selection | Set `GEBWEB_WORKER_KIND=jobs`. |
| `--messaging-only` | No kind selection | Set `GEBWEB_WORKER_KIND=messaging`. |

The job and message loops honour their respective name/handle environment
filters. The bootstrap must use `GEBWEB_WORKER_KIND` to choose which loop to
start; setting it does not make `gebweb.cli` run workers. Do not run two
blocking loops consecutively expecting them to consume concurrently. Prefer
separate processes for jobs and messaging:

```sh
gebweb worker --jobs-only --job email --job sms
gebweb worker --messaging-only --handle orders
```

These commands require a cooperating file bootstrap. For module messaging
workers, use `--entry MODULE --messaging-only --handle NAME` instead.

Multiple workers can share a work pool: job claims are atomic and broker
consumers coordinate through their broker. Size pools to the database and
external services they use. The legacy `gebweb worker dlq list|retry|purge`
commands without a module entry use `DATABASE_URL`; prefer the module form
when the app configures its own job engine.

## When to use each

| Command | Workflow |
|---------|----------|
| `gebweb new` | One-off; scaffold a new project. |
| `gebweb dev` | Inner loop; restarts on save. |
| `gebweb build` | Release; bundles a self-contained binary. |
| `gebweb docker` | Release; generate Dockerfile + compose.yaml. |
| `gebweb routes` | CI / debugging; static dump of the routes table. |
| `gebweb generate` | Boilerplate; emit a new class skeleton. |
| `gebweb migrate` | Schema versioning; apply / roll back SQL, generate it from entities. |
| `gebweb db seed` | Development and demos; fill the database from seeders. |
| `gebweb search reindex` | Maintenance; rebuild full-text indexes. |
| `gebweb config` | Debugging; the loaded configuration per environment, secrets masked. |
| `gebweb openapi` | CI; export the OpenAPI document for client generation or contract checks. |
| `gebweb bans` | Operations; list, add and lift WAF and abuse-guard bans. |
| `gebweb worker` | Long-running; drain the background-job queue. |
| `gebweb secrets` | One-off; manage encrypted secrets (see [Configuration](29-services-yaml.md#secrets)). |

## Claude Code skill

Gebweb ships a Claude Code skill that equips Claude to build and operate Gebweb
applications: configuration, controllers and routing, parameter binding,
dependency injection, views, validation, entities and `@ApiResource`, every
other framework feature, and the `gebweb` CLI commands documented above. It
pairs with the `geblang` language skill.

The skill is bundled at `.claude/skills/gebweb/`: a `SKILL.md` with the
framework's gotchas and workflow, plus reference files for the application
model, data access, a catalogue of every feature, the CLI and testing, and
complete recipes. Every example in it runs on both Geblang backends in the
framework's test suite, and each section links its chapter of this manual.
Claude Code
loads it automatically as a project skill inside a checkout of this repo; to use
it elsewhere, copy it into your user skills directory:

```sh
cp -r .claude/skills/gebweb ~/.claude/skills/gebweb
```

## Reference

| Command | Purpose / defaults |
|---------|--------------------|
| `gebweb help [COMMAND]` | Help for all commands or one command. |
| `gebweb version` | Installed CLI version. |
| `gebweb licenses` | Third-party attribution notices. |
| `gebweb dev`, `gebweb routes`, `gebweb migrate diff`, `gebweb db seed`, `gebweb search reindex`, `gebweb config`, `gebweb openapi`, `gebweb bans` | Run `src/main.gb`; override with `--entry PATH`. |
| `gebweb build` | Build `src/main.gb` to `build/app`. |
| `gebweb worker --entry MODULE` | Pass worker operations to the module entry point. |

Related chapters: [Getting started](01-getting-started.md),
[Testing](14-testing.md), [Migrations](17-migrations.md),
[Background jobs](18-background-jobs.md), [Assets](26-assets.md),
[Configuration and secrets](29-services-yaml.md), and
[Deployment](37-deployment.md).
