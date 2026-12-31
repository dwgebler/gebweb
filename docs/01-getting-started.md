# Getting started

<!-- doctest:strict -->

A Gebweb app is a Geblang program built from a few kinds of parts:

- **Data classes** describe what the API accepts and returns. Gebweb binds
  request bodies to them and validates them with `@Assert.*` decorators.
- **Repositories and services** hold the application logic and talk to the
  database. They are ordinary classes.
- **Controllers** map HTTP routes to methods. Each method declares typed
  parameters and a typed return value, and Gebweb does the HTTP plumbing.
- **Configuration** in `config/services.yaml` turns framework features on:
  the database, sessions, CSRF protection, mail and the rest.
- **A `build` function** creates the app, which reads that configuration and
  discovers the controllers.
- **An entry point**, `main`, checks the command line, calls `build`, and hands
  the app to `gebweb.cli`, which serves it with production-ready flags, HTTPS
  and graceful shutdown.

This chapter installs Gebweb, then builds a small notes API from those parts.
Every example in it runs as shown.

## Install Gebweb

Install the [Geblang toolchain](https://github.com/dwgebler/geblang), version
1.58.0 or later, first.
Gebweb has two parts: the framework package that your program imports and an
optional CLI for creating, developing, and building projects.

Download the `gebweb` CLI for your platform from the
[Gebweb releases](https://github.com/dwgebler/gebweb/releases/latest), extract
it, and put the binary on your `PATH`. If you have Go installed, you can build
the CLI instead:

```sh
go install github.com/dwgebler/gebweb/cmd/gebweb@v1.21.0
```

Keep both `geblang` and `gebweb` on your `PATH`. Create a project, then fetch
its dependencies:

```sh
gebweb new myapp
cd myapp
geblang install
gebweb migrate up
gebweb dev
```

The wizard writes a runnable project and a `geblang.yaml` that declares the
framework package at the CLI's version; `geblang install` fetches it so
`import gebweb;` resolves. Run `geblang test tests/` and `geblang test --runtime evaluator tests/` for the
generated tests. Apply the generated migration before starting the app.

The generated project is configuration-driven. `src/main.gb` checks the
arguments, then passes the app that `src/app.gb` builds to `gebweb.cli`. `config/services.yaml` turns on
the database, request ids, security headers and health endpoints, plus
sessions, CSRF protection, views and assets in an `app` project, and the
request guards of the security profile you chose (`--security`, default
`standard`: the abuse guard, the WAF in `log` mode and a per-client rate
limit). `.env` holds
`DATABASE_URL` (such as `sqlite:./app.db`) and, for an `app`, a random
`CSRF_SECRET`. Repositories receive the database connection by injection, and
the tests build the same app on an in-memory SQLite database. The
[CLI chapter](15-cli.md) shows every generated file,
[Project layout](01a-project-layout.md) explains how its modules are named and
grouped, and
[Configuration](29-services-yaml.md) covers each section. The rest of this
chapter builds the same kind of app one part at a time.

`.env` is for development only: git ignores it, and the committed
`.env.example` lists the same names for a new checkout to copy. In production,
set the variables in the real environment and keep `.env` files off the
server; a `.env` file cannot switch the environment, and production logs a
notice when it loads one. See
[Deployment](37-deployment.md#configuration-and-secrets-in-production).

In an existing Geblang project, add and fetch the framework from the project
root:

```sh
geblang install github.com/dwgebler/gebweb@v1.21.0
```

Use `@latest` instead of a version tag to select the newest release. The CLI is
optional when you run applications directly with Geblang.

## A first route

Before adding a database, a controller and an app are enough. In a project with
Gebweb installed, save this as `src/hello.gb`:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/hello")
class HelloController extends gebweb.Controller {
    @Get("")
    func hello(@QueryParam string name = "world"): dict<string, string> {
        return {"message": "Hello, ${name}!"};
    }
}

let app = gebweb.app();
let response = gebweb.TestClient(app).get("/hello?name=Ada");
io.println(response.json()["message"]);
```

```text
Hello, Ada!
```

`@Controller` and `@Get` describe the route. `@QueryParam` binds `name` from the
query string; the default applies when it is absent. Returning a dictionary
produces JSON. `TestClient` prepares the app and sends an in-process request,
so this example needs no running server.

For a live server, replace the last two lines with `gebweb.cli(app)` and run
`geblang run src/hello.gb`. Open `/hello?name=Ada` on the reported address.
Use `geblang run src/hello.gb --help` for application flags: arguments after
the script path go to the program, so do not insert a `--` separator. The
[deployment chapter](37-deployment.md) explains serving and shutdown ownership.

Discovery sees loaded classes. A controller in another module must be imported
by the app's import graph; merely creating a source file does not load it.
The scaffold's `src/app.gb` is the place to import generated controllers.

<a id="a-first-api"></a>

## Build a database-backed API


The notes API stores notes in SQLite and serves three routes: list notes,
fetch one, and create one. It is small, so it keeps one flat module per part
in `src/`; [Project layout](01a-project-layout.md) shows the namespaced
layout `gebweb new` uses as an app grows:

```text
notes/
  geblang.yaml
  src/
    note.gb               the data the API accepts and returns
    note_repository.gb    SQL behind a small typed API
    notes_controller.gb   the HTTP routes
    app.gb                build(): creates the app
    main.gb               entry point: checks the arguments, then gebweb.cli
  config/
    services.yaml         the database connection
  migrations/
    001_create_notes.sql  the notes table
```

### Data classes

`Note` is what the API returns. `NewNote` is what a client sends to create
one; it has no `id`, because the database assigns it, and its decorators say
what a valid note is.

<!-- doctest:file note.gb -->
```gb
module note;

export class Note {
    int id;
    string text;

    func Note(int id, string text) {
        this.id = id;
        this.text = text;
    }
}

export class NewNote {
    @Assert.notBlank
    @Assert.maxLength(500)
    string text;
}
```

Keeping input and output classes separate means a client can never set a
field it should not control, such as `id`. See [Validation](05-validation.md)
for every `@Assert` rule.

### A repository

The repository owns the SQL and returns typed values, so nothing else in the
app deals in database rows. It holds the shared `db.Connection`, which is a
connection pool that every request can use at the same time, and no other
state. The app builds that connection from configuration and injects it.

<!-- doctest:file note_repository.gb -->
```gb
module note_repository;
import db;
import note;

export class NoteRepository {
    db.Connection conn;

    func NoteRepository(db.Connection conn) {
        this.conn = conn;
    }

    func all(): list<note.Note> {
        return this.conn.query("SELECT id, text FROM notes ORDER BY id").mapTo(note.Note);
    }

    func find(int id): ?note.Note {
        return this.conn.queryOne(note.Note, "SELECT id, text FROM notes WHERE id = ?", id);
    }

    func add(note.NewNote input): note.Note {
        let result = this.conn.exec("INSERT INTO notes (text) VALUES (?)", input.text);
        return note.Note(result["lastInsertId"] as int, input.text);
    }
}
```

`mapTo` and `queryOne(Class, ...)` build `Note` values from the rows, calling
the constructor with the matching columns. Values always go through `?`
placeholders, never into the SQL string. Requests run in parallel and share
the repository, so it must not keep per-request state in its fields; see
[Concurrency and shared state](35-concurrency.md).
[Entities and repositories](06d-entities.md) covers `SqlRepository`, which
writes the common queries for you.

### A controller

`@Controller("/notes")` marks the class for discovery and prefixes its routes.
Each route method declares what it needs, and Gebweb supplies it:

<!-- doctest:file notes_controller.gb -->
```gb
module notes_controller;
import gebweb;
import note;
import note_repository as repo;

@Controller("/notes")
export class NotesController extends gebweb.Controller {
    repo.NoteRepository notes;

    func NotesController(repo.NoteRepository notes) {
        parent();
        this.notes = notes;
    }

    @Get("")
    @Summary("List notes")
    func list(): list<note.Note> {
        return this.notes.all();
    }

    @Get("/{id}")
    @Summary("Fetch one note")
    func show(int id): note.Note {
        let found = this.notes.find(id);
        if (found == null) {
            this.notFound("no note ${id}");
        }
        return found as note.Note;
    }

    @Post("")
    @Summary("Create a note")
    func create(@Body note.NewNote input): gebweb.Response {
        let saved = this.notes.add(input);
        return this.created(saved, "/notes/${saved.id}");
    }
}
```

- The constructor asks for a `NoteRepository`. Gebweb's dependency-injection
  container supplies it when it builds the controller.
- `show(int id)` receives the `{id}` path segment converted to an `int`. A
  segment that is not a number gets a 400 response before the method runs.
- `create(@Body note.NewNote input)` receives the JSON (or form) body as a
  validated `NewNote`. An invalid body gets a 422 response listing every
  failing field, and the method never runs.
- `list` and `show` return typed values, which Gebweb encodes as JSON.
  `create` returns a response built with `this.created`, which sets the 201
  status and the `Location` header.
- `this.notFound(...)` throws an HTTP exception that becomes a 404 response.

With `GEBWEB_ENV=dev`, every route also appears in the generated OpenAPI
document at `/openapi.json` and in SwaggerUI at `/docs`, with `@Summary` as
its title.

### Configuration

`config/services.yaml` declares the database. The app opens the connection at
startup, so a wrong URL fails before it serves; injects it into any
constructor that takes a `db.Connection`, such as `NoteRepository`'s; and
closes it at shutdown:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:notes.db"
```

`DATABASE_URL` in the environment or `.env` replaces the URL, so production
points the same app at another database without a code change. The
[Configuration](29b-configuration-sections.md#databases) chapter lists the URL forms and
pool options, and
[Database connections](06b-database-connections.md#configuring-connections)
covers named connections.

The schema is a migration that `gebweb migrate up` applies. It reads the same
section and `DATABASE_URL`:

<!-- doctest:file migrations/001_create_notes.sql -->
```sql
-- +gebweb up
CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL);

-- +gebweb down
DROP TABLE notes;
```

See [Database migrations](17-migrations.md) for the file format and the other
commands.

### Building the app

<!-- doctest:file app.gb -->
```gb
/**
 * Builds the notes application; configuration comes from config/services.yaml.
 * @allowUnusedImports
 */
module app;
import gebweb;
import notes_controller;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.setInfo(gebweb.app([], opts), {"title": "Notes", "version": "0.1.0"});
}
```

- `gebweb.app()` loads `config/services.yaml` and, with an empty controller
  list, discovers every loaded class marked `@Controller` (or `@ApiResource`).
  Discovery only sees classes in modules that have been imported, which is why
  `app.gb` imports `notes_controller` without naming anything from it. The
  `@allowUnusedImports` tag in the file's doc block tells `geblang check` that
  the import is deliberate.
- The container builds `NotesController`, then the `NoteRepository` it asks
  for, then hands the repository the configured connection. Nothing is
  registered by hand.
- `opts` passes through to `gebweb.app`, so a test can build the same app on
  another database.

### The entry point

<!-- doctest:run file=main.gb -->
```gb
module main;
import app;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "notes"});
    gebweb.cli(app.build(), {"name": "notes", "port": 8080});
    return 0;
}
```

`gebweb routes` runs this entry point but prints the routes instead of serving:

```text
METHOD  PATH                          HANDLER
POST    /notes                        NotesController.create
GET     /notes                        NotesController.list
GET     /notes/{id}                   NotesController.show
```

- `cli.checkArgs` answers `--help` and `--version` and rejects unknown flags
  before anything else happens, so a mistyped flag never opens the database.
- `gebweb.cli` serves the app. Run `gebweb migrate up`, then `gebweb dev` (or
  `geblang run src/main.gb`), and it listens on port 8080; `--port`, `--host`,
  `--self-signed`, `--domain` and more are covered in
  [Deployment](37-deployment.md). On shutdown it finishes the in-flight
  requests, then closes the database.

### Trying it

`gebweb.TestClient` sends requests straight to the app without opening a
port. This script builds the app with its default connection replaced by an
in-memory SQLite database, as the generated tests do, creates the table and
exercises each route:

<!-- doctest:run -->
```gb
import app;
import gebweb;
import io;

let notes = app.build({"connections": {"default": "sqlite::memory:"}});
gebweb.connection(notes).exec(
    "CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL)"
);
let client = gebweb.TestClient(notes);

let created = client.post("/notes", {"text": "buy milk"});
io.println("${created.status} ${created.headers["Location"]} ${created.text()}");

io.println(client.get("/notes").text());

let missing = client.get("/notes/99");
io.println("${missing.status} ${missing.json()["detail"]}");

let invalid = client.post("/notes", {"text": ""});
io.println("${invalid.status} ${invalid.json()["errors"]}");
```

Output:

```text
201 /notes/1 {"id":1,"text":"buy milk"}
[{"id":1,"text":"buy milk"}]
404 no note 99
422 [{"field": "text", "code": "notBlank", "message": "must not be blank"}]
```

Error responses use the RFC 9457 Problem Details format, so clients get a
`status`, a `title` and a `detail` on every error, plus an `errors` list for
validation failures. The same calls from a shell, with the app running:

```sh
curl -i -X POST localhost:8080/notes -H 'Content-Type: application/json' -d '{"text": "buy milk"}'
curl localhost:8080/notes
```

Put the same calls in test classes to keep them as tests; see
[Testing](14-testing.md).

## How a request is handled

A request passes through these steps:

1. **Routing.** The method and path are matched against the route table and
   the path parameters are extracted. No match is a 404.
2. **Request middleware.** Functions registered with `gebweb.before` run. One
   that returns a response ends the request there. See
   [Middleware](09-middleware.md).
3. **Authentication and authorization.** `@Auth`, `@RequiresRole` and policy
   gates run, and failures become 401 or 403. See
   [Authentication](08-auth.md).
4. **Cache lookup.** An authorized request to a handler marked `@Cache` can
   be answered from the response cache. See [Caching](10-caching.md).
5. **Binding.** Path, query, header and body values are converted to the
   handler's parameter types. A value that cannot be converted is a 400. See
   [Parameter binding](03-parameter-binding.md).
6. **Validation.** A bound body object is checked against its `@Assert` rules.
   Failures are a 422.
7. **The handler** runs.
8. **Response shaping.** A returned value is encoded as JSON; a response
   built with a controller helper is sent as built. See
   [Responses](04-responses.md).
9. **Response middleware.** Functions registered with `gebweb.use` can adjust
   the response, for example to add headers or compress it.

## App construction

`gebweb.app()` creates the app and loads `config/services.yaml` when that file
exists (see [Configuration](29-services-yaml.md)). Called with no arguments, it
discovers controllers: when the app first handles a request, through
`gebweb.cli`, `serve`, `listen`, `TestClient` or `dispatcher`, Gebweb mounts
every loaded class marked `@Controller` or `@ApiResource`. The same sweep
registers `@Service` classes, `@Policy` methods and tagged event, job,
message and scheduled handlers. It runs once per app.

Discovery inspects the classes that are loaded, not the files on disk. A
module that nothing imports is never loaded, so its controllers are never
found. Import every module that holds controllers or handlers from the module
that builds the app, as `app.gb` does above.

The container builds each controller by resolving its constructor
parameters. A parameter typed as a class is resolved recursively: the
container constructs it from its own constructor, so a chain of services
needs no registration. A `db.Connection` parameter receives the connection of
the `database` section, and the other sections supply their stores and
backends the same way. Register only what neither the container nor
configuration can build, with `registerInstance` or a factory before the
first request. See [Dependency injection](06a-dependency-injection.md) for
factories, per-request services, configuration parameters and interfaces.

To mount only some controllers, pass them to `gebweb.app`. A nonempty list is
the complete controller set; other `@Controller` classes are not mounted,
though services, policies and handlers are still discovered. The list takes
controller classes (built by the container), already-constructed controller
instances, and `@ApiResource` classes ([Repositories](06-repositories.md)).
`gebweb.app([])` behaves like `gebweb.app()`.

`gebweb.setInfo(app, info)` sets the OpenAPI `info` object, as `build` does
above. The `/openapi.json` and `/docs` routes are mounted when `GEBWEB_ENV`
is `dev` or `test`. `gebweb dev` sets `GEBWEB_ENV=dev` unless you set it
yourself; when you run the entry file another way, set `GEBWEB_ENV=dev` for
local development. An unset `GEBWEB_ENV` counts as production and mounts
neither; pass
`gebweb.app([], {"docs": true})` or set `GEBWEB_DOCS=on` to mount them there.
`{"docs": false}` or `GEBWEB_DOCS=off` turns them off everywhere, and
`{"swaggerUi": false}` keeps the spec but drops SwaggerUI.
A `docsAuth` section naming a guard class (implementing `gebweb.DocsGuard`),
or `gebweb.useDocsAuth(app, guard)` in code, keeps them mounted behind a
check. See
[OpenAPI and SwaggerUI](13-openapi.md).

## Serving

`gebweb.cli(app, opts)` is the entry point for a deployable app, as in
`main.gb` above. It reads the port, address and TLS settings from command-line
flags, then `GEBWEB_*` environment variables, then the defaults in `opts`;
prints a banner; and on SIGINT or SIGTERM stops accepting requests, finishes
the in-flight ones and runs the shutdown hooks. Its `opts` and flags are
listed in [Deployment](37-deployment.md#options-and-precedence).

The other ways to run an app are for programs that manage their own process:

| Function | Use |
|----------|-----|
| `gebweb.serve(app, address, opts)` | Serve on one address and block until shutdown. No flags, banner or signal handling. |
| `gebweb.listen(app, address, opts)` | Start serving in the background and return a handle for `http.wait` or `http.shutdown`, for example to serve several ports. |
| `gebweb.dispatcher(app, maxBodyValues?)` | Start the app and return the in-process request handler that `TestClient` uses. A program that serves it with its own `http.listen(address, handler, {"maxBodyValues": n})` passes the same `n`, so the framework parses request bodies within that limit; without it, the `server` section's value or the default applies. |
| `gebweb.routes(app)` | Return the registered route table. |

`serve` and `listen` take the server options of `http.listen` in `opts`, such
as `tls`, `maxConcurrent`, `queueSize`, `onOverload` and `trustedProxies`.

### With `geblang serve`

`geblang serve`, available in Geblang 1.54.0 or later, runs the app without
`main.gb`. It takes an entry file that exports the app's request handler; this
`serve.gb` serves the same notes app, database included:

<!-- doctest:file serve.gb -->
```gb
/** Entry for geblang serve: the notes app's handler, listen options and shutdown. */
import app;
import gebweb;

let notes = app.build();

export let handle = gebweb.serveHandler(notes);

export func serverOptions(): dict<string, any> {
    return gebweb.serveOptions(notes);
}

export func shutdown(): void {
    gebweb.stopServing(notes);
}
```

```sh
gebweb migrate up
geblang serve src/serve.gb
```

`gebweb.serveHandler` starts the app, which opens the database from
`config/services.yaml` once. Every request's `NoteRepository` uses that one
connection pool, and `gebweb.stopServing` closes it when the server stops.
[Serving with `geblang serve`](37b-geblang-serve.md#serving-with-geblang-serve)
covers the options and flags.

## Reference

- `gebweb.app(list<any> controllers = [], ?dict<string, any> opts = null): GebwebApp`
- `gebweb.setInfo(GebwebApp app, dict<string, any> info): GebwebApp`
- `gebweb.cli(GebwebApp app, dict<string, any> opts = {}): void`
- `cli.checkArgs(list<string> args, dict<string, any> opts = {}): dict<string, any>`, from `import gebweb.cli as cli;`
- `gebweb.connection(GebwebApp app, string name = "default"): db.Connection`
- `gebweb.serve(GebwebApp app, string address, ?dict<string, any> opts = null): void`
- `gebweb.listen(GebwebApp app, string address, ?dict<string, any> opts = null): http.ServerHandle`
- `gebweb.dispatcher(GebwebApp app, ?int maxBodyValues = null): callable`
- `gebweb.routes(GebwebApp app): list<dict<string, any>>`
- `gebweb.TestClient(GebwebApp app, dict<string, any> opts = {}): TestClient`
