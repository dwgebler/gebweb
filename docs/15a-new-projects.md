# Creating a project

<!-- doctest:strict -->
<!-- docsite:split-from 15-cli.md -->

`gebweb new` writes a complete project that runs, has tests and is configured for
production: a website, a JSON API, a WebSocket room, an MCP server, an LLM agent
or a background worker. This page covers its options, what it generates and how
to add services such as Redis, mail or a message broker.
[Install the CLI](15-cli.md#install) first.

| You want to | See |
|---|---|
| Create a project | [`gebweb new`](#gebweb-new-name) |
| Choose what kind of project | [Project types](#project-types) |
| Require sign-in, a token or an API key | [Authentication](#authentication) |
| Set the firewall, rate limits, CORS and proxies | [Security profile](#security-profile) |
| Know what each generated file is for | [The generated project](#the-generated-project) |
| Add Redis, jobs, mail, storage, an LLM or another service | [More services](#more-services) |
| Chat or push events to a browser | [Realtime projects](#realtime-projects) |
| Give AI clients tools | [MCP projects](#mcp-projects), [Stdio MCP servers](#stdio-mcp-servers) |
| Build an assistant on an LLM | [Agent projects](#agent-projects) |
| Run under `geblang serve` | [Serve projects](#serve-projects) |
| Run jobs without a public web server | [Worker projects](#worker-projects) |
| Add classes to a project you already have | [Generators](15b-generators.md) |

## `gebweb new [<name>]`

Run it with no flags and it asks what you want, or give the answers as flags:

    gebweb new                                   # fully interactive
    gebweb new blog --type app --db sqlite --yes
    gebweb new api  --type api --db postgres --docker --port 9000 --security strict --yes
    gebweb new shop --type api --with redis,jobs,broker=kafka,mailer=smtp --docker --yes
    gebweb new jobs --type worker --auth token --with jobs,scheduler --yes

The wizard prompts for the project name, type, database, Docker, port and
security profile, asks about each item of the profile, then about trusted
proxies, a CI workflow and [more services](#more-services). Pass any of them as
flags to skip the matching prompt, or `--yes` (or pipe stdin) to take defaults
non-interactively.

Then install the framework, create the tables and start the app. Do this for an
`app` or `api` project; the README of every project lists its own steps:

```sh
cd blog
geblang install
gebweb migrate up
gebweb dev
```

Run `geblang install` inside the new project before `gebweb dev` or
`gebweb build`. The options are:

| Option | Default | Effect |
|--------|---------|--------|
| `--namespace NS` | From the name: `my-app` becomes `my_app` | Package name and module namespace; a name geblang already provides, such as `log`, is refused. |
| `--type TYPE` | `app` | The kind of project; see [Project types](#project-types). |
| `--auth SCHEME` | The type's first scheme | How callers authenticate; the schemes depend on the type. |
| `--db DRIVER` | `sqlite` | `sqlite`, `postgres`, `pgvector` or `mysql`. |
| `--docker` / `--no-docker` | No Docker files | Generate or explicitly decline Docker files. |
| `--port PORT` | `8080` | Port written to `src/main.gb`, `.env` and Docker configuration. |
| `--security PROFILE` | `standard` | `minimal`, `standard` or `strict`; see [Security profile](#security-profile). |
| `--trusted-proxies SPEC` | `none`; `private` with `--docker` | `none`, `private`, or a comma list of IPs and CIDRs, written to `server.trustedProxies`. |
| `--ci` / `--no-ci` | CI workflow | Generate or decline `.github/workflows/ci.yml`. |
| `--with LIST` | No more services | Comma-separated services, each `name` or `name=variant`; repeatable; `all` picks every service with its default variant. See [More services](#more-services). |
| `--yes`, `-y` | Interactive on a terminal | Accept unspecified defaults without prompts; a project name is still required. |

## Project types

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

An option that does not apply to the type is refused with a message naming the
type, and interactive mode asks only the questions that apply: a `worker` takes
no `--security` or `--trusted-proxies`, and `mcp-stdio` and `serve` take only
`--namespace`, `--docker` and `--ci`.

### Authentication

- **`accounts`** is the `auth` service described under
  [More services](#more-services), and `--with auth` stays a spelling of it on
  `app`, `api` and `agent`.
- **`apikey`** on `api` and `agent` checks one key. Callers send `API_KEY` in the
  `X-API-Key` header, an `ApiKeys` resolver compares digests, `@Auth` gates the
  generated API controllers, and production reads the key with
  `%secret(API_KEY)%`.
- The schemes of the other types are described with the type.

## Security profile

`--security` chooses the request guards:

| Profile | Generates |
|---------|-----------|
| `minimal` | Security headers only. |
| `standard` | Security headers, the [abuse guard](27d-bans-abuse-guard.md#the-abuse-guard) with its defaults, the [WAF](27a-waf.md) in `block` mode (`log` in the `dev` and `test` environments), a rate limit of 20 requests a second (burst 40) per client and, for an `api` or `agent` project, a CORS section that is off until `CORS_ENABLED=true`. |
| `strict` | As `standard`, but the WAF blocks and bans a client after 5 matches in 10 minutes for 15 minutes, the abuse guard bans after 2 probes, both ban into the [connection blocklist](09a-built-in-middleware.md#connection-blocklist), and the rate limit is 10 a second (burst 20). |

The profile writes the `abuseGuard`, `rateLimit` and `waf` sections of
`config/services.yaml`. For an `api` or `agent` project it also writes a `cors`
section switched by the environment, unless you answer no to the CORS prompt.
`minimal` writes none of these sections.

### CORS

A browser stops a page from calling an API on another origin unless the API
allows it with CORS headers. The generated section is:

```yaml
cors:
  enabled: "%env(bool:CORS_ENABLED:-false)%"
  origin: "%env(CORS_ORIGIN)%"
```

With nothing set, CORS is off and the app sends no CORS headers. To let a
browser on another origin call the API, set `CORS_ENABLED=true` and set
`CORS_ORIGIN` to that origin, for example in `.env`; `.env.example` lists
both. With `CORS_ENABLED=true` and no `CORS_ORIGIN`, the app does not start.

### The firewall in development and tests

With the WAF, `config/services_dev.yaml` and `config/services_test.yaml` set
`waf: {mode: log}`, so a false match during development or in the tests is
logged, not blocked; see [Actions](27a-waf.md#actions-block-log-and-count).

### Trusted proxies

Behind a reverse proxy or load balancer, the app sees the proxy's address
unless it trusts the proxy's `X-Forwarded-*` headers. The answer becomes the
[`server` section](37-deployment.md)'s `trustedProxies`; `private` trusts the
private ranges, which covers a Docker Compose network. `GEBWEB_TRUSTED_PROXIES`
replaces the list for one deployment.

## The generated project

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

With `--docker` the project also gets a `Dockerfile` and `compose.yaml`; see
[`gebweb docker`](15-cli.md#gebweb-docker).

### The entry point and the app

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

`src/web/audit_middleware.gb` is the class `gebweb generate middleware Audit`
writes: a `@Middleware` class implementing both phases, which passes every
request and response through unchanged. Put cross-cutting request handling
there, or delete it and its import; see
[Middleware classes](09-middleware.md#middleware-classes).

### The configuration file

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

server:
  ## Headers only a trusted proxy may set; they are removed from other requests.
  trustedHeaders:
    - "X-Request-Id"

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

### Environment files

- **`.env`** sets `DATABASE_URL` as a URL: `sqlite:./app.db`,
  `postgres://app:app@localhost:5432/app?sslmode=disable` or
  `mysql://app:app@localhost:3306/app`. An `app` project also gets a random
  `CSRF_SECRET`. Git ignores the file because it holds that secret; set the same
  variables in the real environment in production.
- **`.env.example`** is the committed template: the same names with placeholder
  values and a reminder to generate a secret with `openssl rand -hex 32`. Copy it
  to `.env` on a new checkout.
- **`.env.test`** points at an `app_test` database and is read instead of
  `.env.local` when `GEBWEB_ENV=test` (`GEBWEB_ENV=test gebweb migrate up`
  prepares it). In an `app` project it also holds a `CSRF_SECRET` labelled
  test-only, so a fresh clone's tests pass without a `.env`. The generated tests
  set `GEBWEB_ENV=test` before they build the app.

`.gitignore` also covers `.env.*.local`, `config/secrets.key` and
`config/secrets/*.key`. See [Configuration](29-services-yaml.md) for every
section and the order in which the environment and the files apply.

### Entities and migrations

Repositories return typed entities; create input has validation and no
writable ID. The reversible initial migration lives in
`migrations/001_create_widgets.sql`, and an `app` project's
`migrations/002_create_sessions.sql` creates the table its database sessions
use; run `gebweb migrate up` before starting the app. Schema changes belong in
migrations, not constructors.

### Tests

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

### Continuous integration

The CI workflow runs on every push and pull request: it downloads the Geblang
release the framework needs, runs `geblang install` and
`geblang check --strict` on `src/` and `tests/`, and runs `tests/` on the VM
and on the evaluator.

## More services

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

### The worker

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

## Realtime projects

`--type realtime` is an `app` project plus a room in
`src/web/room_controller.gb`, built on the shared
[`gebweb.Hub`](11-websockets-and-sse.md#broadcasting-with-a-hub):

| Route | Does |
|-------|------|
| GET `/room` | A page (`templates/room.html`, `assets/room.ts`) that chats and lists announcements. |
| GET `/room/ws` | A `@WebSocket` chat: each message goes to everyone else in the room. |
| GET `/room/events` | The room as server-sent events, through [`gebweb.sseHub`](11-websockets-and-sse.md#live-sse-from-a-hub). |
| POST `/room/widgets` | Creates a widget and broadcasts it to the room. |

- **`--auth session`** adds the accounts pages of the `auth` service and puts
  `@Auth` on every room route, so the upgrade and the feed need the session
  cookie.
- **`--auth token`** instead verifies a JWT signed with `JWT_SECRET` (HS256) from
  the `Authorization` header, through a `MemberClaims` resolver. It has no page,
  since browsers cannot send that header on a WebSocket, and the POST route is
  `@CsrfExempt` because the bearer token already authenticates it.
- **`--with redis`** makes the `broadcast` section use the Redis backplane, so
  every instance's room sees each message.

`tests/room_test.gb` checks the announcement in process, then starts a real
listener with `gebweb.listen` and drives the WebSocket and SSE routes, signed
in or with a token when the project has authentication.

## MCP projects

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

## Agent projects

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

## Stdio MCP servers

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

## Serve projects

`--type serve` generates an app for `geblang serve`, which needs Geblang 1.54.0
or later: `src/main.gb` exports `handle`, `serverOptions` and `shutdown`
through the adapter in
[Serving with `geblang serve`](37b-geblang-serve.md),
`src/web/hello_controller.gb` holds the routes and `tests/` tests them with
the `TestClient`. Run it with `geblang serve --dev src/main.gb` and build it
with `geblang build --serve --entry <namespace>.main --out build/app`.
`--docker` adds a `Dockerfile` that runs that binary on `0.0.0.0:8080`. There
is no `config/`, database or `compose.yaml`; `--db`, `--with`, `--auth`,
`--port`, `--security` and `--trusted-proxies` do not apply.

## Worker projects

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

### Who may read the metrics

- **With `--auth token`**, `src/ops/metrics_token.gb`, an `@Middleware` class,
  answers `/metrics` with 401 unless the request carries `Authorization: Bearer`
  and the `OPS_TOKEN` value, and the `metrics` section's `token` has the same
  value. The probes stay open for the orchestrator. `.env` gets a random token,
  and with `secrets` `config/services_prod.yaml` reads it with
  `%secret(OPS_TOKEN)%`.
- **Without it**, the `metrics` section has `allowIps: ["127.0.0.1"]`, so outside
  `dev` and `test` only the same host may read `/metrics`; add your Prometheus
  host or a `token`. With a reverse proxy on the same host, set
  `server.trustedProxies`, as the comment above it says, or every client the
  proxy forwards counts as 127.0.0.1.

With `--docker`, the Dockerfile runs `build/worker`, and `compose.yaml` binds the
ops listener to all interfaces inside the container and publishes it on
`127.0.0.1:9090` only.
