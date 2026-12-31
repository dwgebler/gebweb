# Gebweb CLI, testing and deployment

<!-- doctest:strict -->

The `gebweb` command, in-process testing with `TestClient`, and serving in
production, for Gebweb 1.15.1. The `gebweb` binary runs `geblang`, so both
must be on `$PATH`; `gebweb help <command>` prints version-matched help.

## The gebweb CLI

| Command | Use |
|---|---|
| `gebweb new [name] [--namespace NS] [--type app\|api\|realtime\|mcp\|agent\|worker\|mcp-stdio\|serve] [--auth SCHEME] [--db sqlite\|postgres\|mysql\|pgvector] [--docker] [--port N] [--security minimal\|standard\|strict] [--trusted-proxies none\|private\|LIST] [--ci\|--no-ci] [--with LIST] [--yes]` | Scaffold a project (interactive without flags); the security profile writes the `abuseGuard`, `rateLimit` and `waf` sections (and for api/agent a `cors` section with `enabled: "%env(bool:CORS_ENABLED:-false)%"` and `origin: "%env(CORS_ORIGIN)%"`: no CORS headers until `CORS_ENABLED=true`, and it then fails at startup without `CORS_ORIGIN`); proxies go to `server.trustedProxies`; CI is `.github/workflows/ci.yml`. Modules are namespaced (`--namespace`, default from the name) and grouped into `src/domain`, `storage`, `web`, `background`, `clients`; tests in `tests/`, shared setup in `tests/support/test_app.gb`. `--with` adds services (`connections=a+b`, `redis`, `jobs`, `scheduler`, `broker=rabbitmq\|kafka\|sqs\|stomp`, `logging=FORMAT:SINK`, `mailer=log\|smtp\|ses`, `storage=file\|s3`, `llm=anthropic\|openai\|bedrock`, `secrets`, `metrics`, `i18n`, `auth`, or `all`), each with config, a sample and a test; tests use `config/services_test.yaml` + `.env.test` stand-ins; jobs/broker add `src/worker.gb` (`gebweb worker --entry NS.worker [--messaging-only]`). `--auth` schemes depend on the type (app: none\|accounts; api: none\|accounts\|apikey; worker: none\|token; realtime: none\|session\|token; mcp: apikey\|jwt\|oauth\|none; agent: none\|accounts\|apikey); options that do not apply to a type are refused. `--type worker` has no public HTTP: `src/worker.gb` serves `/healthz`, `/readyz`, `/metrics` on `OPS_ADDRESS` (default 127.0.0.1:9090) and runs `gebweb.workerCli`; `--auth token` guards `/metrics` with `OPS_TOKEN`. `--type realtime` adds `src/web/room_controller.gb` (GET `/room` page, `/room/ws` WebSocket chat, `/room/events` via `gebweb.sseHub`, POST `/room/widgets` broadcasting) with real-listener tests. `--type mcp` has no REST controller; `src/mcp/widget_tools.gb` (an `McpProvider`) is mounted by the `mcp` section at `/mcp`, tested with `mcp.connect`. `--type mcp-stdio` is a plain Geblang package (no gebweb dependency): `src/server.gb` + `src/main.gb` (`serveStdio`), tests via `mcp.connectTo`, built with `geblang build --entry <ns>.main --out build/server`. `--type serve` (needs Geblang 1.54.0+) is a minimal gebweb app for `geblang serve`: `src/main.gb` exports `handle`/`serverOptions`/`shutdown` via the serve adapter, no config/, database or compose; built with `geblang build --serve --entry <ns>.main --out build/app`. `--type agent` adds `/chat` + `/chat/stream` (SSE) over `llm.conversation` with `WidgetTools` methods as tools, a `ChatLimit` route middleware (per account, or per IP with `--auth none`), and tests that `gebweb.useLlm(app, llm.fake(...))` BEFORE creating the TestClient (creating it starts the app and builds controllers). Run `geblang install` next. |
| `gebweb doctor [--entry PATH] [--static] [--strict]` | Check manifest, toolchain and sources, then start the app in route-printing mode (opens connections, builds controllers, runs discovery). First stop for a missing route or failed startup. |
| `gebweb dev [--entry PATH]` | Run with hot reload; restarts on source, config, env, template and asset changes. Sets `GEBWEB_ENV=dev` unless set. |
| `gebweb routes [--entry PATH]` | Print the route table without serving. |
| `gebweb build [--entry PATH] [--out build/app] [--no-minify] [--no-sass] [--no-swagger] [--docker]` | Process assets and templates, then `geblang build` a single binary with them embedded (plus the per-environment secret files). |
| `gebweb docker` | Write a Dockerfile, `compose.yaml` and `.dockerignore`. |
| `gebweb generate <kind> <Name>` | Starter files; kinds: `controller`, `form` (input class, controller, page and test), `test`, `dto`, `entity`, `repository`, `factory`, `seeder`, `migration`, `resource`, `job`, `listener`, `scheduled`, `message`, `middleware`, `plugin`, `mail`. Writes into the concern directory with a `<namespace>.<dir>.<file>` module when the manifest name is a namespace, else flat into `src/`; tests go to `tests/`. Prints the import to add to `src/app.gb`. Writes nothing if a target exists. |
| `gebweb generate client <spec> <Name>` | A typed client from an OpenAPI document, written to `src/clients/<name>_client.gb` (`<namespace>.clients.<name>_client`), or flat `src/<name>_client.gb` without a namespace. |
| `gebweb migrate create\|up\|down\|status\|diff` | SQL migrations; see [data.md](data.md#migrations). |
| `gebweb db seed [--class NAME]` | Run the app's seeders in one transaction. |
| `gebweb search reindex [Entity]` | Rebuild full-text indexes. |
| `gebweb config [--env NAME] [--section NAME] [--json]` | The loaded configuration, markers as comments, secrets masked. |
| `gebweb openapi [--out FILE] [--format json\|yaml]` | Export the OpenAPI document; the app does not start. |
| `gebweb bans list\|ban\|unban` | WAF and abuse-guard bans in a shared (redis) bans store. |
| `gebweb secrets init\|set\|get\|list\|rm\|edit [--env ENV]` | The encrypted secrets that `%secret(NAME)%` reads. |
| `gebweb worker --entry MODULE [--once] [--max-jobs N] [stats\|dlq list\|retry\|purge]` | Run the job and message worker through a module entry point. |
| `gebweb version`, `gebweb licenses` | CLI version, third-party notices. |

- `dev`, `routes`, `doctor`, `migrate diff`, `db seed`, `search reindex`,
  `config`, `openapi` and `bans` run `src/main.gb` (or `--entry`) up to
  `gebweb.cli` / `gebweb.serve`, which then do the command instead of serving.
- `generate` prints the import to add to `src/app.gb`; discovery only sees
  imported modules. Generated `@ApiResource` starters keep data in a
  `store.Store` and lose it on restart.
- Secrets: `gebweb secrets init --env prod` creates `config/secrets/prod.key`
  (never commit it) and `config/secrets/prod/` (commit the `.enc` files);
  `gebweb secrets set NAME --stdin --env prod < file`.
  `GEBWEB_SECRETS_KEY` supplies the key in production.

Manual: [cli](https://geblang.com/gebweb/docs/cli.html).

## Testing with TestClient

`gebweb.TestClient(app, opts)` sends requests through the router in process:
binding, DI, validation, auth, middleware and error rendering all run. Build
the app with the same `build` function as the entry point, and give each test
its own in-memory database:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:notes.db"
logger:
  level: warn
```

`gebweb.shutdown` logs its phases at info level to stdout; the `logger`
section keeps test output to warnings and errors.

<!-- doctest:file notes.gb -->
```gb
module notes;
import db;
import gebweb;

class NewNote {
    @Assert.notBlank
    string text;
}

@Controller("/notes")
export class NotesController extends gebweb.Controller {
    db.Connection conn;

    func NotesController(db.Connection conn) {
        parent();
        this.conn = conn;
    }

    @Get("/count")
    func count(): dict<string, any> {
        return this.conn.queryOne("SELECT count(*) AS n FROM notes") as dict<string, any>;
    }

    @Post("")
    func create(@Body NewNote input): gebweb.Response {
        this.conn.exec("INSERT INTO notes (text) VALUES (?)", input.text);
        return this.created({"text": input.text}, "/notes");
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

<!-- doctest:file notes_test.gb -->
```gb
import gebweb;
import notes;
import test;

export class NotesTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = notes.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.connection(this.app).exec("CREATE TABLE notes (text TEXT NOT NULL)");
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func createsANote(): void {
        let created = this.client.post("/notes", {"text": "milk"});
        created.assertStatus(201);
        this.assertEquals(1, this.client.get("/notes/count").json()["n"]);
    }

    @test
    func rejectsABlankNote(): void {
        let bad = this.client.post("/notes", {"text": ""});
        this.assertEquals(422, bad.status);
        this.assertEquals("notBlank", bad.json()["errors"][0]["code"]);
    }
}
```

Run the tests with `geblang test tests/` (VM) and
`geblang test --runtime evaluator tests/` (evaluator). This block runs the same
cases by hand:

<!-- doctest:run -->
```gb
import io;
import notes_test;

let t = notes_test.NotesTest();
for (name in ["createsANote", "rejectsABlankNote"]) {
    t.setUp();
    if (name == "createsANote") {
        t.createsANote();
    } else {
        t.rejectsABlankNote();
    }
    t.tearDown();
    io.println("${name} passed");
}
```

```text
createsANote passed
rejectsABlankNote passed
```

- Requests: `get(path)`, `post(path, body)`, `put`, `patch`, `delete(path)`,
  `request(method, path, body, headers)`, `form(path, fields, headers)`,
  `submitForm(path, fields, headers)` (as a browser: HTML, CSRF token, rows, files),
  `multipart(path, parts, headers)`. A dict body is sent as JSON.
- Responses: `status`, `headers`, `body`, `json()`, `text()`, `header(name)`,
  `assertStatus(n)`, `assertMatchesSchema()`, `profile()` (the stored
  profiler profile when the `profiler` is on, e.g. to assert no N+1 queries).
- The client keeps cookies across requests (`cookie(name)`,
  `cookieJar()`), so browser flows with sessions, CSRF and redirects work.
- Options: `{"transaction": true}` runs the requests in one transaction that
  `client.rollback()` discards; `{"validateSchemas": true}` checks every
  response against the app's OpenAPI document; `{"clientIp": ...}`;
  `{"viaTrustedProxy": true}` keeps the headers in `server.trustedHeaders`.
- Replace collaborators before creating the client: `registerInstance` for a
  class, `di.registerInterfaceInstance(app.container, "mod.Iface", fake)` for
  an interface. Creating the client starts the app.
- With `GEBWEB_ENV=test`, `gebweb.app()` reads `.env.test` and the
  `config/services_test.yaml` overlay.
- Build test rows with factories; see [data.md](data.md#factories-and-seeders).
- `TestClient` does not cover TLS, the WebSocket handshake and handler, or
  live streams. A wire-level test starts `gebweb.listen`, waits for
  readiness and shuts the server down; never coordinate with sleeps.

Manual: [testing](https://geblang.com/gebweb/docs/testing.html).

## Deployment

`gebweb.cli(app, opts)` is the production entry point:

| Flag | Environment | `opts` key | Default |
|---|---|---|---|
| `--port N` | `GEBWEB_PORT` | `port` | 8080 |
| `--host ADDR` | `GEBWEB_HOST` | `host` | all interfaces |
| `--tls-port N` | `GEBWEB_TLS_PORT` | `tlsPort` | 443 |
| `--domain HOST` | `GEBWEB_DOMAIN` | `domain` | LetsEncrypt autocert |
| `--self-signed` | `GEBWEB_SELF_SIGNED` | `selfSigned` | local HTTPS |
| `--trusted-proxies LIST` | `GEBWEB_TRUSTED_PROXIES` | `server.trustedProxies` | none |
| `--dev` | `GEBWEB_ENV=dev` | - | off |

- Flags win over the environment, which wins over `opts`. `server` passes
  `http.listen` options (`maxConcurrent`, `queueSize`, `onOverload`). The
  `server:` section of services.yaml sets the same listener options
  (`trustedProxies`, `trustedHeaders`, timeouts); code options override it per
  key. A header in `trustedHeaders` is removed unless a trusted proxy sent it.
- On SIGINT/SIGTERM it stops accepting, drains in-flight requests, then runs
  `gebweb.onShutdown` hooks and closes configured resources. Readiness
  reports draining (`gebweb.isDraining(app)`).
- An unset `GEBWEB_ENV` is production: no API docs, generic 500s. In `prod`,
  loading a `.env` file logs a warning: supply real environment variables or
  `NAME_FILE` paths instead (`%env(NAME)%` reads the file named by
  `NAME_FILE` when `NAME` is unset).
- Deploy the binary `gebweb build` produced and tested; it embeds templates,
  assets, configuration and the per-environment secret files.
- `geblang serve` (Geblang 1.54.0+) is the other production server: the
  entry exports `let handle = gebweb.serveHandler(app)`,
  `serverOptions()` returning `gebweb.serveOptions(app)` and `shutdown()`
  calling `gebweb.stopServing(app)`; no `main`, no `gebweb.cli`. Address and
  HTTPS come from `geblang serve` flags (`GEBWEB_HOST`/`PORT`/TLS variables
  are ignored with a warning); `server:` options and
  `GEBWEB_TRUSTED_PROXIES` still apply. `geblang serve --dev` reloads but
  does not set `GEBWEB_ENV=dev`.

Manual: [deployment](https://geblang.com/gebweb/docs/deployment.html),
[best-practices](https://geblang.com/gebweb/docs/best-practices.html).
