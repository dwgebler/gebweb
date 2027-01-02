# The `gebweb` CLI

<!-- doctest:strict -->

The `gebweb` command creates projects, restarts them while you work, builds
release binaries and looks after the database, secrets and workers of a running
application. This page covers installing it and the commands you use on an
existing project. [Creating a project](15a-new-projects.md) and
[Generators](15b-generators.md) have pages of their own.

<a id="when-to-use-each"></a>
<a id="reference"></a>

## Commands

| You want to | Command | See |
|---|---|---|
| Create a project | `gebweb new` | [Creating a project](15a-new-projects.md) |
| Run the app and restart it on save | `gebweb dev` | [Development server](#gebweb-dev) |
| Write a starting-point controller, entity, job or test | `gebweb generate <kind> <Name>` | [Generators](15b-generators.md) |
| Write a typed HTTP client from an OpenAPI spec | `gebweb generate client` | [Client generator](15b-generators.md#gebweb-generate-client-spec-name) |
| Find out why a route is missing or startup fails | `gebweb doctor` | [Doctor](#gebweb-doctor) |
| List the routes, for debugging or in CI | `gebweb routes` | [Routes](#gebweb-routes) |
| See the loaded configuration of an environment, secrets masked | `gebweb config` | [Configuration](#gebweb-config) |
| Create, apply, roll back or generate SQL migrations | `gebweb migrate` | [Migrate](#gebweb-migrate-createupdownstatusdiff), [Database migrations](17-migrations.md) |
| Fill a development or demo database | `gebweb db seed` | [Seeding](#gebweb-db-seed) |
| Rebuild full-text indexes | `gebweb search reindex` | [Reindexing](#gebweb-search-reindex-entity) |
| Build a self-contained release binary | `gebweb build` | [Build](#gebweb-build) |
| Generate a Dockerfile and `compose.yaml` | `gebweb docker` | [Docker](#gebweb-docker) |
| Export the OpenAPI document, for client generation or contract checks in CI | `gebweb openapi` | [OpenAPI](#gebweb-openapi) |
| Run background jobs and message handlers | `gebweb worker` | [Worker](#gebweb-worker) |
| Manage encrypted secrets | `gebweb secrets` | [Secrets](#gebweb-secrets-initsetgetlistrmedit), [How markers resolve](29a-secrets.md) |
| List, add and lift WAF and abuse-guard bans | `gebweb bans` | [Bans](#gebweb-bans-listbanunban) |
| Read help for all commands or one command | `gebweb help [COMMAND]` | |
| Print the installed CLI version | `gebweb version` | |
| Print third-party attribution notices | `gebweb licenses` | |

`dev`, `doctor`, `routes`, `config`, `openapi`, `migrate diff`, `db seed`,
`search reindex` and `bans` run your application's entry file, `src/main.gb`.
Choose another with `--entry PATH`. `build` takes the same option and writes
`build/app`.

## Install

Gebweb 1.22.0 requires Geblang 1.58.0 or later. Install the Geblang toolchain
first, then download a `gebweb` CLI archive for
your platform from the [Gebweb releases](https://github.com/dwgebler/gebweb/releases/latest).
Extract the binary and put it on your `PATH`. With Go installed, you can install
the CLI from its module instead:

```sh
go install github.com/dwgebler/gebweb/cmd/gebweb@v1.22.0
```

The CLI and the framework package install separately. `gebweb` shells out to
`geblang`, so keep both binaries on your `PATH`. `gebweb new myapp` declares the
framework package in the generated `geblang.yaml`, pinned to the CLI's own
version; run `geblang install` inside `myapp` to fetch it so `import gebweb;`
resolves. In an existing project, `geblang install github.com/dwgebler/gebweb@v1.22.0`
adds and fetches it. See [Getting started](01-getting-started.md#install-gebweb)
for the full sequence.

## An entry point the CLI can run

`dev`, `routes`, `build` and the other commands above expect `src/main.gb` to
build the app and hand it to `gebweb.cli`. A project from `gebweb new` already
has this shape. Keep building the app separate from the entry point, so that
tests can build the same app without starting a server.

This small application declares its database in `config/services.yaml`, keeps
the connection in a repository and lets discovery construct the controller:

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
is built. `gebweb.cli` handles the HTTP flags and graceful shutdown; see
[Deployment](37-deployment.md).

## `gebweb dev`

Runs the project and restarts it when you save a file:

    cd myapp
    geblang install
    gebweb dev

Arguments it does not know, as in `gebweb dev --port 9000`, are forwarded to the
app.

| Option | Default | Effect |
|--------|---------|--------|
| `--entry PATH` | `src/main.gb` | Entry file to restart. |

- **What it watches.** The project, recursively: root `.env` files,
  `geblang.yaml`, `config/`, `src/`, templates, assets and public files,
  including directories created after launch. Generated `build/`, dependency
  and VCS directories are excluded.
- **How it restarts.** It sends `SIGTERM` to the child, allows its normal
  graceful-shutdown budget, and starts a new one. Burst saves are coalesced via
  a 200 ms debounce.
- **Assets.** When the project has an `assets:` block, the asset entry points
  are compiled unminified before each start, so changed assets are ready when
  the child starts. A failed asset build reports the error and waits for a
  correction; it does not start a child using stale output.
- **Address.** The app listens on `127.0.0.1` only. Pass `--host 0.0.0.0` (or
  set `GEBWEB_HOST` or the `host` option) to accept connections from other
  machines, or from a browser on Windows when the app runs under WSL.
- **Templates.** View-template reload outside the dev process remains a separate
  policy; see [Templates](04a-views.md).

**Environment.** `gebweb dev` runs the app with `GEBWEB_ENV=dev` unless
`GEBWEB_ENV` is already set to a non-blank value, and prints the value it uses in
its start line. So locally the API docs (`/openapi.json`, `/docs`), development
error details, the request log and the
[profiler](36-profiler-bar.md#when-it-runs) (from a `profiler` section without
`enabled`) are on. Set `GEBWEB_ENV=prod` (or `test`) before `gebweb dev` to run
another environment. A deployed app is not started through `gebweb dev`, so an
unset `GEBWEB_ENV` there still counts as production and keeps those off.

## `gebweb doctor`

Run it from the project root before investigating a missing route or a failed
startup:

```sh
gebweb doctor
gebweb doctor --entry src/main.gb
gebweb doctor --static
gebweb doctor --strict
```

It works in stages; fix the reported stage before retrying:

1. It checks the manifest, the toolchain and strict source resolution. Missing
   dependencies point to `geblang install`.
2. It runs the application's entry point in route-printing mode with the startup
   phase enabled. That opens the configured database connections, builds every
   controller and runs discovery, so configuration, required settings and
   dependency injection are exercised without opening a listener. The app then
   shuts down.
3. It prints the route table, which shows what was actually loaded. If no routes
   are registered but controller files exist, the report explains the required
   import from `src/app.gb`. Discovery does not scan source directories.

| Option / environment | Default | Effect |
|----------------------|---------|--------|
| `--entry PATH` | `src/main.gb` | Entry file to check. |
| `--static` | Disabled | Check sources and dependencies without running setup; use it when startup requires unavailable infrastructure or has side effects. |
| `--strict` | Disabled | Turn warnings into a failure (exit 1). |
| `GEBLANG_BIN` | `geblang` on `PATH` | The compiler executable. |

Warnings leave the exit status at 0 without `--strict`.

### Configuration that code overrides

Doctor warns about every configuration section that code overrides:

- an enabled section whose feature a `use*` call configured with options, a
  backend or a hook;
- a `messaging` section replaced by `useMessageQueue` or `useMessageTopic`;
- a `database` section whose default connection a code-registered
  `db.Connection` replaces.

Each warning names the section, the file it came from (after imports and the
environment overlay) and the call. Remove the section or the code options,
whichever should not apply:

```text
warning: session section in config/services.yaml is ignored: useSession(app, ...) in code configures session
```

### Tags that nothing reads

Doctor warns about a class whose `@Tag` has no effect: it is not a `@Service`, has no
routes, and no package claimed the tag. See
[Tags and taggedServices](29-services-yaml.md#tags-and-taggedservices).

### Transaction decorators without effect

Doctor warns about `@Transactional` on an `@On` event handler, and about a job,
scheduled task or message handler that has both `@Transactional` and `@NoTransaction`.
See [Transactions](06c-transactions.md#jobs-scheduled-tasks-and-message-handlers).

### Secrets in the project

Doctor checks how the project handles secrets, and never prints a value:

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

## `gebweb routes`

Prints the route table without starting a server:

    $ gebweb routes
    METHOD  PATH                          HANDLER
    GET     /                             PagesController.index
    GET     /hello/{who}                  PagesController.hello

Use `--entry PATH` for a different entry file (default `src/main.gb`). To format
a table in your own code, use `gebweb.formatRouteTable(gebweb.routes(app))`.

**It runs your app.** The command sets `GEBWEB_PRINT_ROUTES=1`. `gebweb.cli` and
`gebweb.serve` detect the variable, print the table and return without binding a
port. Unlike `gebweb doctor`, it skips the startup phase, so it opens no
configured connection and builds no controller. Code that runs before
`gebweb.cli`, such as reading required configuration, still runs, and can open
databases, run migrations or require secrets; give CI the configuration your
startup needs.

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

| Option | Default | Effect |
|--------|---------|--------|
| `--env NAME` | `GEBWEB_ENV`, else `prod` | Load as `GEBWEB_ENV=NAME`. |
| `--section NAME` | All sections | Print one top-level section. |
| `--json` | Disabled | Print the values as JSON, without comments. |
| `--entry PATH` | `src/main.gb` | Entry file to run. |

It runs the entry with `GEBWEB_CONFIG_DUMP` set; the app does not start. A marker
that does not resolve prints as `null`, with the reason in its comment.

### What is masked

These print as `xxxxx`:

- **Secret-like keys.** Every value under a key whose name contains `key`,
  `secret`, `token`, `password`, `passwd`, `passcode`, `passphrase`,
  `credential` or `authorization`, ignoring case, `_` and `-`, at any depth. So
  `signingKey`, `credentials` and an `Authorization` header all count, and so do
  the names `gebweb build` [warns about](#secrets-the-build-refuses-or-reports).
- **`pass` and `pwd`.** Every value under a key with either as a whole word of
  its name, such as `smtpPass`, `SMTP_PASS` or `db.pwd`, but not `bypass`.
- **Private keys.** Every value that starts with `-----BEGIN` and contains
  `PRIVATE KEY`, under any name.
- **Secret markers.** Every `%secret(...)%` value.
- **Passwords in URLs**, including a `pwd` query parameter, which prints as
  `pwd=xxxxx`, like `password`.
- **Connection strings without `://`.** One with a `user:password@` part, such
  as `app:pass@tcp(db:3306)/shop`, prints as `xxxxx@tcp(db:3306)/shop`. One
  containing `password=` or a `pwd=` key prints as `xxxxx`.
- **Webhook URLs**, whose path or query carries the secret, print as their scheme
  and host followed by `/xxxxx`. A URL counts as one when its key name contains
  `webhook` (ignoring case), at any depth, or when its host starts with `hooks.`
  or its path contains `webhook`.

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

### What the binary contains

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
leaves out. See
[embedded configuration](29-services-yaml.md#embedded-configuration-in-a-built-binary)
for the precedence rules.

`--no-swagger` does not disable the documentation routes. Disable SwaggerUI
in the app or provide its assets separately when using that flag; see
[OpenAPI](13-openapi.md).

`gebweb build --docker` also generates a Dockerfile and `compose.yaml` after
building; see [`gebweb docker`](#gebweb-docker).

### Secrets the build refuses or reports

**Refused.** Before compiling, the build refuses a `resources:` entry in
`geblang.yaml` that would include one of those vault or key files: a folder that
contains one (such as `.`, `config` or `config/secrets`), a glob that matches one
(such as `config/*.key`), or the file itself. The error names each entry and
file. List the specific files or subfolders the app needs instead, such as
`config/services.yaml` or `config/secrets/prod`; `gebweb build` embeds `config/`
without its secrets files by itself.

- Entries are compared by real path, so a symbolic link to one of those files, a
  folder that holds such a link, and a `../` or absolute spelling of a project
  path count the same.
- An entry that resolves outside the project is refused.
- The templates and `public/` folders the build embeds are checked the same way.
- A link in `config/` to a secrets file is left out like the file.

**Reported.** Anything else in `config/` can be extracted from the binary. The
build warns on stderr, naming the file and key path but never the value, when it
embeds:

- a literal value (one without a `%env()%` or `%secret()%` marker) under a
  secret-like key: `secret`, `password`, `passwd`, `apiKey` or `api_key`,
  `secretKey`, `accessKey`, `token`, `privateKey`, `stateSecret` and `keys`,
  matched case-insensitively and as a suffix (`csrfSecret`, `dbPassword`);
- a key, PEM or `.env` file.

```text
gebweb build: warning: config/services.yaml: mailer.password holds a literal value that is embedded in the binary; use %env(NAME)% or %secret(NAME)%
```

The warnings do not stop the build.

## `gebweb docker`

Generates a `Dockerfile`, `compose.yaml` and `.dockerignore` for the project:

    gebweb docker                      # sqlite, port 8080
    gebweb docker --db postgres
    gebweb docker --db pgvector --port 9000
    gebweb docker --out dist/myapp     # use a custom build output
    gebweb docker --force              # overwrite existing files

| Option | Default | Effect |
|--------|---------|--------|
| `--db DRIVER` | `sqlite` | Choose the [database service](#the-compose-file). |
| `--out PATH` | `build/app` | Binary copied into the image, with its adjacent `.NOTICES.txt` file. |
| `--port PORT` | `8080` | Published application port. |
| `--force` | Disabled | Replace existing generated files. |

Existing `Dockerfile`, `compose.yaml` and `.dockerignore` are left untouched
unless `--force` is given, so your edits are safe. The same flags work on
`gebweb build --docker`, which builds the binary first and then generates the
files.

Build for the target container platform before packaging: this command generates
files and does not cross-compile the executable.

### Build, migrate and start

The binary does not run migrations. The database services publish their port
(5432 or 3306), so `gebweb migrate` and `gebweb dev` on the host reach them with
the `.env` URL. Apply the migrations from the host before starting the app:

```sh
gebweb build --docker
docker compose up -d db
gebweb migrate up
docker compose up --build
```

With `sqlite`, migrate the mounted file instead:
`DATABASE_URL=sqlite:./var/data/app.db gebweb migrate up`.

### The image

The Dockerfile copies the host-built binary (`gebweb build`) into a
`gcr.io/distroless/base-debian12` image (including glibc) and wires
`GEBWEB_PORT`. It does not copy `config/`: the binary embeds it, without key
files. Inject secrets when the container starts, never into the image. A
legacy `config/secrets.enc` vault is not embedded, so mount it or move its
values to the [per-environment store](#gebweb-secrets-initsetgetlistrmedit).

`.dockerignore` keeps local secrets and data out of the build context:
`.git`, `.env` and `.env.*` (except `.env.example`), `*.key`, `*.pem`,
`config/secrets.key`, `config/secrets/*.key`, SQLite database files and `var/`.

### The compose file

The compose file runs the app service with the port and `.env` wired in, plus
an optional database service, which `--db` chooses:

- `sqlite` (default): no DB service; `./var/data` on the host is mounted at
  `/data` and holds the database file.
- `postgres`: `postgres:16` with a healthcheck and named volume.
- `pgvector`: `pgvector/pgvector:pg16` (postgres with the vector extension).
- `mysql`: `mysql:8` with a healthcheck and named volume.

The parts that depend on where it runs:

- **Port.** The container always listens on the generated port. `GEBWEB_PORT` in
  the shell or `.env` only chooses the published host port, as in
  `GEBWEB_PORT=9090 docker compose up`.
- **Variables.** Its `env_file` is for local runs; a comment in the file says so.
  In production pass the variables through the orchestrator or
  `docker run --env-file`; see
  [Deployment](37-deployment.md#configuration-and-secrets-in-production).
- **Database URL.** When the project has `config/services.yaml`, the app service
  sets `DATABASE_URL` to the database service (for `sqlite`, a file in the
  `/data` volume), which wins over the value in `.env`.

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
authenticator to publish its own scheme is built. Settings the app requires,
such as environment variables without a default, must still be set. See
[OpenAPI](13-openapi.md#spec-access-from-code).

## `gebweb worker`

Runs [background jobs](18-background-jobs.md) and
[message handlers](22-messaging.md) in a process of their own. Give it a module
that exports `main(list<string> args): int`, builds the app (with its `jobs`
section and handlers), and returns `gebweb.workerCli(app, args)`;
[Running a worker](18-background-jobs.md#running-a-worker) shows a complete one.

```sh
gebweb worker --entry app.worker
gebweb worker --entry app.worker --once
gebweb worker --entry app.worker --max-jobs 10
gebweb worker --entry app.worker stats --format json
gebweb worker --entry app.worker dlq list
```

A module entry (no `.gb` suffix) delegates to `geblang worker --entry MODULE`.
Options after `--entry` are forwarded to the module's `main`, which passes them
to `workerCli`, not to `cli.checkArgs` as the HTTP entry point does:

- `--once` and `--max-jobs N` bound job processing.
- `stats` and `dlq list|retry|purge` operate through that app's configured
  engine.
- `--help` through the module lists its worker options; see also
  [the table of options](18-background-jobs.md#running-a-worker).

Multiple workers can share a work pool: job claims are atomic and broker
consumers coordinate through their broker. Size pools to the database and
external services they use.

### Legacy file bootstrap

Prefer a module entry for new apps. With no `--entry`, or with a `.gb` file path,
the command starts the file (default `src/main.gb`) with `GEBWEB_RUN=worker`.
Your entry point must branch on that variable and select the worker loop:
`gebweb.cli` is an HTTP entry point and does not select worker mode
automatically.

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

The legacy `gebweb worker dlq list|retry|purge` commands without a module entry
use `DATABASE_URL`; prefer the module form when the app configures its own job
engine.

## `gebweb secrets <init|set|get|list|rm|edit>`

Manages the encrypted secrets that `%secret(NAME)%` markers in
`config/services.yaml` resolve to:

```sh
gebweb secrets init --env prod                  # creates config/secrets/prod.key and config/secrets/prod/
gebweb secrets set STRIPE_KEY --stdin --env prod < stripe-key.txt
gebweb secrets set MAIL_PASSWORD "<value>" --env staging
gebweb secrets get STRIPE_KEY --env prod
gebweb secrets list --env prod                  # names only; needs no key
gebweb secrets rm STRIPE_KEY --env prod
```

`get` prints plaintext. A value given on the command line can be kept in shell
history, so prefer `--stdin`. Commit the `.enc` files; never commit a key. Keep
keys out of source control, images and release bundles; inject
`GEBWEB_SECRETS_KEY` in production. See
[Secrets](29a-secrets.md) for how markers resolve and
[Deployment](37-deployment.md#configuration-and-secrets-in-production) for
running with them.

| Option / environment | Default | Effect |
|----------------------|---------|--------|
| `--env ENV` | Current environment | Use the per-environment store for `ENV`. |
| `--stdin` | Disabled | Read the value for `set` from standard input, removing one trailing newline. |
| `GEBWEB_SECRETS_KEY` | Unset | The key (base64); wins over any key file. |
| `--key-file PATH` | `config/secrets.key` | Legacy vault key file. |
| `--file PATH` | `config/secrets.enc` | Legacy vault file. |
| `--force` | Disabled | Allow `init` to replace an existing key (and, for the vault, the vault). |

### The two stores

- **The per-environment store** has one file per secret,
  `config/secrets/<env>/NAME.enc`, encrypted with that environment's key,
  `config/secrets/<env>.key`.
- **The legacy vault** is one file, `config/secrets.enc`, holding every secret as
  an encrypted JSON object, with the key in `config/secrets.key`.

A command uses the per-environment store when `--env` is given, or when
`config/secrets/` already exists; otherwise it uses the legacy vault, so
existing projects keep working unchanged. `--file` or `--key-file` always
select the legacy vault, and cannot be combined with `--env`. Without `--env`,
`<env>` is the lower-cased `GEBWEB_ENV`, or `prod` when it is unset: the same
name the `services_<env>.yaml` overlay uses.

### Rules for keys and names

- **`init`** writes a fresh 32-byte key (base64, mode 0600) and refuses to
  replace an existing key without `--force`; re-keying makes the secrets
  encrypted with the old key unreadable.
- **`.gitignore`.** When the project's `.gitignore` does not already cover the
  key path, `init` appends it; without a `.gitignore`, `init` creates one listing
  the key. A key path outside the project is left out.
- **`set`** replaces an existing secret.
- **Names** use letters, digits, `_`, `.` and `-`; anything else, such as a path
  separator, is rejected.
- **File format.** Each file holds one line of base64, the nonce followed by the
  AES-256-GCM ciphertext. The secret's name is bound in as additional data, so a
  renamed or swapped file fails to decrypt instead of supplying the wrong value.

### The legacy vault

The legacy vault takes the same `init`, `set`, `get`, `list` and `rm` commands
without `--env`, plus `edit`:

```sh
gebweb secrets init                    # config/secrets.key and an empty config/secrets.enc
gebweb secrets set stripe.key --stdin < stripe-key.txt
gebweb secrets edit
```

`edit` decrypts the vault to a temporary JSON file, opens it in `$VISUAL` or
`$EDITOR` and re-encrypts it on save. It does not apply to the per-environment
store; use `set` and `rm`.

- The edited file must remain a JSON object of name and value strings.
- The temporary file has mode 0600 in a new directory with mode 0700 under the
  system temporary directory. Both are removed when `edit` ends, whether the edit
  is saved, the editor fails, the JSON is invalid, or `gebweb` gets `SIGINT` or
  `SIGTERM`.
- On a signal `edit` stops the editor, leaves the vault unchanged and exits with
  130 or 143.
- The editor's own swap or backup files are its own to clean up.

## `gebweb bans <list|ban|unban>`

Lists, adds and lifts the bans the [WAF and abuse guard](27d-bans-abuse-guard.md#manage-bans)
share, in the store of the `bans` section:

    gebweb bans list [--json]
    gebweb bans ban 203.0.113.9 --seconds 3600 [--reason TEXT]
    gebweb bans unban 203.0.113.9

The store must be shared (`driver: redis`): a memory store lives inside the
server process, and the command fails on one. As in the guards, an IPv6 address
bans and unbans its /64. `unban` fails for a key that is not banned. It runs the
entry with `GEBWEB_BANS` set, and `gebweb.cli` or `gebweb.serve` runs the action
instead of serving.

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

## Related chapters

[Getting started](01-getting-started.md), [Testing](14-testing.md),
[Migrations](17-migrations.md), [Background jobs](18-background-jobs.md), [Assets](26-assets.md),
[Configuration and secrets](29-services-yaml.md), and
[Deployment](37-deployment.md).
