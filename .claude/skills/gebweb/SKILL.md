---
name: gebweb
description: >-
  Building, running, testing, and deploying web applications with Gebweb, the
  Geblang web framework. Use this whenever you write or modify a Gebweb app -
  controllers, routes, request/parameter binding, views/templates, validation,
  entities and repositories, config/services.yaml, auth, middleware, background
  jobs, websockets - or operate the `gebweb` CLI (new / dev / build / routes /
  doctor / generate / migrate / db seed / worker / secrets). Trigger it on
  mentions of Gebweb, `import gebweb`, route decorators (`@Get`, `@Post`,
  `@Controller`, `@ApiResource`, `@Auth`), `gebweb.app`, `gebweb.cli`, the
  `TestClient`, or `.gb` web code. Gebweb has framework-specific conventions
  (exact `@Assert.*` names, discovery through imports, `repositoryClass()`,
  shared-state concurrency rules) that are easy to get wrong - use this skill
  to stay correct. Pair it with the `geblang` skill, which covers the
  underlying language.
---

# Gebweb

<!-- doctest:strict -->

Gebweb is the web framework for Geblang: a typed, decorator-driven framework
with constructor injection, validation, OpenAPI, HTML views, data access,
background work and a CLI. An app is a set of controller classes whose methods
are routes, plus `config/services.yaml` for the infrastructure. This skill
covers Gebweb 1.15.1 on Geblang 1.51.1.

**This skill assumes the `geblang` skill** for the language itself (syntax,
types, gotchas such as `//` being integer division and `parent()` instead of
`super`, the `geblang` CLI). The `gebweb` CLI runs the `geblang` binary, so
both must be on `$PATH`.

## Looking things up

Check facts in this order, and never assume a name from another framework
(Symfony, Laravel, Spring, FastAPI):

1. **The installed framework.** `geblang doc <path-to-gebweb>/src/gebweb.gb`
   prints the facade's signatures; `gebweb help <command>` documents a CLI
   command; `gebweb routes` prints the route table the app really has;
   `gebweb doctor` exercises configuration, DI and discovery without serving.
2. **The online manual** at https://geblang.com/gebweb/docs/ (the Geblang
   manual is at https://geblang.com/docs/). Every chapter has tested
   examples; the reference files below link the chapter for each topic.

| Topic | Manual page |
|---|---|
| A complete app, start to finish | [getting-started](https://geblang.com/gebweb/docs/getting-started.html) |
| config/services.yaml, environment files, secrets | [services-yaml](https://geblang.com/gebweb/docs/services-yaml.html) |
| House rules with avoid/prefer examples | [best-practices](https://geblang.com/gebweb/docs/best-practices.html) |
| Shared state under concurrent requests | [concurrency](https://geblang.com/gebweb/docs/concurrency.html) |
| Testing with `TestClient` | [testing](https://geblang.com/gebweb/docs/testing.html) |
| The `gebweb` CLI | [cli](https://geblang.com/gebweb/docs/cli.html) |
| Serving, shutdown and logging in production | [deployment](https://geblang.com/gebweb/docs/deployment.html) |

## The app in one glance

Input and output classes, a service, a controller, and an in-process request
through `TestClient`:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NewUser {
    @Assert.notBlank
    @Assert.maxLength(80)
    string name;

    @Assert.email
    string email;
}

class User {
    int id;
    string name;

    func User(int id, string name) {
        this.id = id;
        this.name = name;
    }
}

class UserService {
    func find(int id): ?User {
        return id == 1 ? User(1, "Ada") : null;
    }

    func add(NewUser input): User {
        return User(2, input.name);
    }
}

@Controller("/users")
class UserController extends gebweb.Controller {
    UserService users;

    func UserController(UserService users) {
        parent();
        this.users = users;
    }

    @Get("/{id}")
    func show(int id): User {
        let user = this.users.find(id);
        if (user == null) {
            this.notFound("no user ${id}");
        }
        return user as User;
    }

    @Post("")
    func create(@Body NewUser input): gebweb.Response {
        let user = this.users.add(input);
        return this.created(user, "/users/${user.id}");
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.get("/users/1").text());
io.println(client.get("/users/7").json()["detail"]);
let made = client.post("/users", {"name": "Grace", "email": "grace@example.com"});
io.println("${made.status} ${made.headers["Location"]}");
let bad = client.post("/users", {"name": "", "email": "nope"});
io.println("${bad.status} ${bad.json()["errors"].length()}");
```

```text
{"id":1,"name":"Ada"}
no user 7
201 /users/2
422 2
```

- `{id}` binds to the `int id` parameter; a non-number is a 400.
- The `@Body` parameter is bound and validated before the method runs; an
  invalid body is a 422 Problem Details response listing every failure.
- `UserService` needs no registration: the container builds a concrete class
  from its constructor.
- A returned class instance, dict or list is encoded as JSON.

In a real project the app is built by a `build` function in `src/app.gb` and
served by `src/main.gb`; see the project layout in
[references/app.md](references/app.md).

## Gotchas

1. **Discovery sees loaded classes, not files.** `gebweb.app()` mounts every
   `@Controller` / `@ApiResource` class in a module the program has imported.
   A new controller file does nothing until `src/app.gb` imports it (mark the
   module doc block `@allowUnusedImports` for imports used only for this).
   Confirm with `gebweb routes`.
2. **Controllers and services are shared by parallel requests.** Never keep
   per-request state in their fields or in module variables, which Gebweb
   shares too, or mutate a shared `dict`/`list`/object.
   Use `store.Store` atomic operations (`incr`, `update`, `compareAndSet`),
   a database, or a `registerPerRequest` service resolved during the request.
   A `get` followed by a `set` is two operations, not one.
3. **Infrastructure belongs in `config/services.yaml`**, not top-level code:
   the `database` section builds the pool, injects it as `db.Connection` and
   closes it at shutdown. `DATABASE_URL` overrides the URL; a test passes
   `{"connections": {"default": "sqlite::memory:"}}` to `gebweb.app`. An
   unknown top-level section fails at load.
4. **Register fakes before creating the `TestClient`.** Creating the client
   (or calling `cli`, `serve`, `listen`, `dispatcher`) starts the app, which
   runs discovery and builds the controllers. An interface dependency takes
   `di.registerInterfaceInstance(...)`; class-keyed `registerInstance` does
   not satisfy it.
5. **The error helpers throw.** `this.notFound(detail)`, `badRequest`,
   `unauthorized`, `forbidden`, `conflict`, `unprocessable(detail, errors)`
   return `void`: call them as statements, never `return this.notFound(...)`.
   Outside a controller the factories only build the exception: write
   `throw gebweb.notFound(detail)` (or `throw errors.HttpException(status,
   detail, title)` with `import gebweb.errors as errors;`).
6. **`@Assert.*` names are exact** (`notBlank`, `email`, `maxLength(n)`,
   `range(min: 1, max: 5)`, `choice([...])`, ...). An unknown name fails at
   the first request with `UnknownAssertionError`. Every rule except the
   presence rules skips `null`, so add `@Assert.notNull` or `notBlank` to make
   a field required.
7. **One body parameter per handler**: a parameter typed as one of your
   classes (or a `list` of one), or marked `@Body`. Keep input classes
   separate from output classes so a client can never set fields such as `id`.
8. **`@ApiResource` needs `static func repositoryClass(): any`** on the
   decorated class, returning the repository class (or
   `gebweb.SqlRepository`). Without it startup fails. A request body sets
   only fields tagged `@Groups("write")` (or the `writeGroups` option).
9. **There is no `gebweb.redirect`.** Use `this.redirect(location, status)`;
   after a form post use 303.
10. **Templates are Twig-style with differences**: `{% elseif %}` (not
    `elif`), `{% for item in items %}` takes one loop variable, and a name
    missing from the context prints as an empty string.
11. **API docs mount only in dev or test.** `/openapi.json` and `/docs` exist
    when `GEBWEB_ENV` is `dev` or `test`; an unset `GEBWEB_ENV` counts as
    production. `gebweb dev` sets `dev`.
12. **JWT algorithms are explicit.** `gebweb.jwtIssue(key, claims, ttl, opts)`
    defaults to HS256 even with an RSA key: pass `{"alg": "RS256"}`.
    `jwtAuthenticator` requires `allowedAlgs`.
13. **`TestClient` does not drive live streams.** It skips TLS, the WebSocket
    handshake and handler, and chunked streams; a buffered `@Sse` return can
    be checked in-process. Wire-level tests own a real server.
14. **Background handlers need a tag.** Job, event, scheduled and message
    handler classes are discovered only with `@Tag("job.handler")`,
    `@Tag("event.subscriber")`, `@Tag("scheduled")` or
    `@Tag("message.handler")` on the class. Any other tag is read only through
    `gebweb.taggedServices`, which also needs `@Service`, or by a package that
    called `gebweb.handlerTag`.
15. **Close the app in tests**: `gebweb.shutdown(app)` in `tearDown` closes
    configured connections. With `GEBWEB_ENV=test`, `gebweb.app()` reads
    `.env.test` instead of `.env.local`.

## Workflow

1. `gebweb new myapp --type api --db sqlite --yes`, then `cd myapp` and
   `geblang install`. In an existing project add the framework with
   `geblang install github.com/dwgebler/gebweb@v1.15.1`.
2. Write input/output classes, a repository or entity, a controller; import
   the controller module from `src/app.gb`.
3. Configure infrastructure in `config/services.yaml`; write migrations with
   `gebweb migrate create <name>` (or `gebweb migrate diff` from entities)
   and apply with `gebweb migrate up`.
4. `gebweb routes` to confirm routing; `gebweb doctor` if startup fails.
5. Test with `TestClient`: `geblang test tests/`, then
   `geblang test --runtime evaluator tests/` for parity.
6. `gebweb dev` to run with hot reload; `gebweb build` for a release binary.

## Reference files

- **[references/app.md](references/app.md)** - project layout and entry
  point, configuration, discovery and DI lifetimes, routing, binding,
  responses and errors, validation, views, OpenAPI.
- **[references/data.md](references/data.md)** - connections, raw SQL with
  `gebweb.Database`, entities and `SqlRepository`, request transactions,
  migrations, factories and seeders, `@ApiResource`, the query builder.
- **[references/features.md](references/features.md)** - a catalogue of every
  other feature (auth, sessions, CSRF, security, WAF, caching, jobs, events,
  messaging, mail, storage, i18n, tenancy, health, ...) with its setup call,
  configuration section and manual chapter.
- **[references/cli-and-testing.md](references/cli-and-testing.md)** - every
  `gebweb` command, testing with `TestClient` and a database per test,
  deployment.
- **[references/recipes.md](references/recipes.md)** - complete, tested
  patterns: a database-backed JSON API, an `@ApiResource`, a form with
  validation, a background job, JWT auth.
