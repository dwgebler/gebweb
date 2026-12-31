# Gebweb application reference

<!-- doctest:strict -->
<!-- doctest:package myapp -->

The programming model of a Gebweb 1.15.1 application. Every example runs on
both Geblang backends. Each section links its manual chapter, which has the
full option tables.

## Project layout and entry point

`gebweb new` generates this shape; keep it in hand-written projects too. Every
module except `main` is named under the package namespace (the manifest
`name`), as `<namespace>.<directory>.<file>`, which keeps clear of built-in
module names such as `config`, `jobs` or `log`. A small app may keep flat
modules in `src/` instead; `gebweb generate` follows whichever the manifest
name implies (see the manual's Project layout chapter):

```text
myapp/
  geblang.yaml            package manifest (name: myapp), depends on gebweb
  config/services.yaml    infrastructure: database, sessions, mail, ...
  .env                    local values (not committed); .env.example is
  .env.test               test values, read when GEBWEB_ENV=test
  migrations/             versioned SQL
  templates/              views (server-rendered apps)
  src/
    main.gb               module main; checks arguments, then gebweb.cli
    app.gb                module myapp.app; build(opts), imports every controller module
    domain/               entities, data classes, domain services
    storage/              repositories, seeders, factories
    web/                  controllers, middleware, plugins, resources
    background/           jobs, listeners, scheduled tasks, message handlers, mail
    clients/              OpenAPI clients from gebweb generate client
  tests/                  *_test.gb; geblang test tests/
```

`build` is shared by the entry point and the tests, so a test gets the same
app with overrides and never starts a server:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

<!-- doctest:file web/status_controller.gb -->
```gb
module myapp.web.status_controller;
import db;
import gebweb;

@Controller("/status")
export class StatusController extends gebweb.Controller {
    db.Connection conn;

    func StatusController(db.Connection conn) {
        parent();
        this.conn = conn;
    }

    @Get("")
    func show(): dict<string, any> {
        return {"db": this.conn.queryOne("SELECT 1 AS ok")["ok"] == 1};
    }
}
```

<!-- doctest:file app.gb -->
```gb
/**
 * Builds the application.
 * @allowUnusedImports
 */
module myapp.app;
import myapp.web.status_controller;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.setInfo(gebweb.app([], opts), {"title": "Status", "version": "1.0.0"});
}
```

<!-- doctest:run file=main.gb -->
```gb
module main;
import myapp.app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "status"});
    gebweb.cli(application.build(), {"name": "status", "port": 8080});
    return 0;
}
```

`gebweb routes` (and this example, which runs in route-printing mode) prints
the route table instead of serving:

```text
METHOD  PATH                          HANDLER
GET     /status                       StatusController.show
```

- `cli.checkArgs` answers `--help` / `--version` and rejects unknown flags
  before anything opens. `--dev` switches to the dev environment.
- `gebweb.cli(app, opts)` reads flags, then `GEBWEB_*` variables, then `opts`
  (`name`, `port`, `host`, TLS options), serves, and on SIGINT/SIGTERM drains
  in-flight requests and runs shutdown hooks.
- `gebweb.serve(app, addr, opts)` blocks without flags or signals;
  `gebweb.listen(app, addr, opts)` serves in the background and returns a
  handle for `http.wait` / `http.shutdown`; `gebweb.dispatcher(app, n?)` returns
  the in-process handler (pass your own `http.listen` `maxBodyValues` as `n`);
  `gebweb.routes(app)` the route table.
- Under `geblang serve` (Geblang 1.54.0+) the entry has no `main`: it
  exports `handle = gebweb.serveHandler(app)`, `serverOptions()` and
  `shutdown()` (`gebweb.serveOptions` / `gebweb.stopServing`).
- A worker entry point returns `gebweb.workerCli(app, args)` instead; see
  [features.md](features.md#background-work).

Manual: [getting-started](https://geblang.com/gebweb/docs/getting-started.html),
[deployment](https://geblang.com/gebweb/docs/deployment.html).

## Configuration

`gebweb.app()` loads `config/services.yaml` when it exists, plus `.env.local`
then `.env` from the working directory (`.env.test` instead when
`GEBWEB_ENV=test`). Variables already set in the environment win. Top-level
sections:

| Section kind | Sections |
|---|---|
| Values and wiring | `imports`, `parameters`, `services`, `bindings` |
| Connections | `database` (default + `connections`), `redis` |
| Backends | `secrets`, `logger`, `cache`, `idempotency`, `storage`, `mailer`, `messaging`, `llm`, `httpClients` |
| Features (each equals a `use*` call) | `session`, `features`, `locks`, `broadcast`, `jobs`, `scheduler`, `events`, `transactions`, `security`, `requestContext`, `admissionControl`, `maxBodyBytes`, `etag`, `serverTiming`, `i18n`, `health`, `metrics`, `ops`, `views`, `staticAssets`, `csrf`, `profiler`, `jwks`, `signedUrls`, `webhooks` |
| Hooks (name an imported class DI builds) | `auth`, `permissions`, `tenant`, `oidc`, `auth_flows`, `docsAuth`, `mcp`, ... |

- An unknown section fails at load, naming the file. Put your own keys under
  `parameters` and read them with `gebweb.getParameter(app, key)` or a
  `@Param("key")` constructor parameter.
- Markers: `%env(NAME)%`, typed with a default `%env(int:NAME:-4)%`,
  `%secret(NAME)%` for the encrypted secrets store, `%app.port%` for another
  parameter, and `%%` for a literal `%`.
- A present section enables its feature; `enabled: false` leaves it off.
- `config/services_<env>.yaml` overlays the base file for the current
  environment (`dev`, `test`, `prod` when `GEBWEB_ENV` is unset).
- Environment URLs win over a section's `url`: `DATABASE_URL`, `REDIS_URL`,
  `STORAGE_URL`, `MAILER_URL`, `MESSAGING_<NAME>_URL`.
- `gebweb.bindConfig(app, ConfigClass)` builds and validates a typed
  configuration object from parameters and the environment at startup.

Manual: [services-yaml](https://geblang.com/gebweb/docs/services-yaml.html).

## Discovery, DI and lifetimes

- Discovery runs once, when the app starts (the first `TestClient`, `cli`,
  `serve`, `listen` or `dispatcher`). It mounts every loaded `@Controller` /
  `@ApiResource` class and registers `@Service` classes, `@Policy` methods and
  tagged job, event, message and scheduled handlers. Only modules in the
  import graph are seen.
- `gebweb.app([CtrlA, CtrlB], opts)`: a nonempty list is the complete
  controller set; services and handlers are still discovered. Listed
  controllers are built at startup too, not when the list is created.
- The container builds any concrete class from its constructor, recursively.
  A `db.Connection` parameter gets the default connection;
  `@Connection("name") db.Connection` a named one; a `gebweb.GebwebApp`
  parameter the app itself.
- Register only what the container cannot build, before startup:
  `gebweb.registerInstance(app, T, obj)`, `gebweb.register(app, T, factory)`,
  `gebweb.registerPerRequest(app, T, factory)`,
  `di.registerInterfaceInstance(app.container, "mod.Iface", obj)`
  (`import gebweb.di as di;`). One registered implementation of an interface
  is selected automatically.
- `gebweb.resolve(app, T)` returns the instance (cast it); use it at the
  edges and for per-request services during a request.

| Lifetime | How | Each resolve gives |
|---|---|---|
| Shared (default) | constructor, `register`, `registerInstance` | one instance for the app's life |
| Per request | `registerPerRequest(app, T, factory)` | one per HTTP request |
| New every time | `services:` entry with `shared: false` | a new instance |

Shared objects are used by parallel requests. Keep counters and shared
mutable data in a `store.Store` and change them with one atomic operation:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import store;

class HitCounter {
    store.Store hits = store.Store();

    func record(string page): int {
        return this.hits.incr(page);
    }
}

@Controller("/pages")
class PageController extends gebweb.Controller {
    HitCounter counter;

    func PageController(HitCounter counter) {
        parent();
        this.counter = counter;
    }

    @Get("/{name}")
    func show(string name): dict<string, any> {
        return {"page": name, "hits": this.counter.record(name)};
    }
}

let client = gebweb.TestClient(gebweb.app());
client.get("/pages/home");
io.println(client.get("/pages/home").text());
```

```text
{"page":"home","hits":2}
```

`incr`, `update(key, fn)` and `compareAndSet` are single operations; a `get`
followed by a `set` is not. Store values are copies: changing a value read
from the store does not change the stored one.

Manual: [dependency-injection](https://geblang.com/gebweb/docs/dependency-injection.html),
[concurrency](https://geblang.com/gebweb/docs/concurrency.html).

## Routing

- `@Controller("/prefix")` on the class; `@Get`, `@Post`, `@Put`, `@Patch`,
  `@Delete`, `@Options(path)`, `@Route(method, path)` or
  `@Route(["GET", "POST"], path)` on methods. `@Get` also answers HEAD.
- A routed path answers OPTIONS with 204 and `Allow` unless an `@Options`
  route or CORS preflight answers it. `autoOptions: false` restores 405; the
  sources, in precedence order: the options of `gebweb.listen` /
  `gebweb.serve` (or `gebweb.cli`'s `server` options), then
  `gebweb.useAutoOptions(app, false)`, then the `server` section. They are
  read once when the app starts, so only the first listener's options count.
  A non-bool value raises `ValueError`.
- Paths join as written: `@Post("")` is the prefix itself, `@Post("/")` adds
  a trailing slash. Path parameters are `{name}`.
- A controller need not extend `gebweb.Controller`, but the response and
  error helpers come from it.
- Routes declared on a parent controller class are inherited, and so are
  its auth gates and `@Public` (next bullet), and `@RateLimit`,
  `@AuthRateLimit`, `@MaxBody`, `@Waf`, `@Cors` and `@ValidSignature` from
  the nearest class that carries each; a subclass's own instance replaces the
  parent's, and a handler's replaces the class one. Other class decorators
  are not inherited. An `@ApiResource` takes those policies only from its own
  class.
- Class gates (`@Auth`, `@RequiresRole`, `@RequiresPermission`, `@Can`,
  `@RequiresVerified`) guard a subclass's own and inherited routes. The
  nearest class in the chain with `@Public` or a gate of its own decides:
  `@Public` there opens the class routes (a handler's own gate still
  applies). Otherwise the nearest class declaring `@RequiresRole`,
  `@RequiresPermission` or `@Can` supplies that gate, replacing those further
  up, and `@Auth` / `@RequiresVerified` apply from any level. `@Public` and a
  gate on the same handler, or on the nearest deciding class, stop the app.
  `@ApiResource` classes are decided the same way.
- `@ApiVersion("v2")` prefixes `/v2`; `@Deprecated` / `@Deprecated(sunset)`
  adds `Deprecation` / `Sunset` headers.
- Module-qualified forms (`@gebweb.Get`) avoid clashes with other modules'
  decorators.

Manual: [routing](https://geblang.com/gebweb/docs/routing.html).

## Parameter binding

Each handler parameter is filled by the first rule that matches:

1. `@PathParam("n")`, `@QueryParam("n")`, `@Header("Name")` or `@Body`.
2. A name matching a `{name}` path segment.
3. A parameter typed as the authenticated user class.
4. `dict<string, gebweb.UploadedFile>`: the uploaded files.
5. One of your classes, or a `list` of one: the body (JSON or form-encoded).
   At most one per handler. `@Body` also binds lists, sets and
   `dict<string, T>` of scalars, `any` or classes, checked element by
   element; a mismatch is a 400 naming the element, such as
   `request body must be list<Tag>: [1].name is not a string`. Details use
   input names, never class or enum names. An `@Body` type no body can bind
   (`dict<int, ...>`, `bytes`, an enum, or a type holding one) stops
   `gebweb.app` at startup; read raw bytes from a `gebweb.Request` instead.
6. `gebweb.Request`, or `dict<string, any>` / `any` for the raw request dict; `@Body dict<string, any>` (or `@Body any`) is the parsed JSON body instead.
7. Anything else: the query parameter of the same name; `list<T>` collects
   repeated keys; a default value makes it optional.

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/search")
class SearchController extends gebweb.Controller {
    @Get("/{kind}")
    func find(string kind, string q, gebweb.Request req, int page = 1, @Header("X-Client") string client = "web"): dict<string, any> {
        return {"kind": kind, "q": q, "page": page, "client": client, "method": req.method()};
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.request("GET", "/search/books?q=dune", null, {"X-Client": "cli"}).text());
let bad = client.get("/search/books?q=dune&page=x");
io.println("${bad.status} ${client.get("/search/books").status}");
```

```text
{"kind":"books","q":"dune","page":1,"client":"cli","method":"GET"}
400 400
```

A value that does not convert, a missing required value or a malformed body is
a 400; a body that fails validation is a 422. `gebweb.Request` offers
`method()`, `path()`, `host()`, `scheme()`, `isSecure()`, `clientIp()`,
`viaTrustedProxy()`, `header(n)`, `cookie(n)`, `query(n)`, `queryInt(n)`, `queryBool(n)`,
`queryAll(n)`, `isJson()`, `text()` and `json()`.

Manual: [parameter-binding](https://geblang.com/gebweb/docs/parameter-binding.html).

## Responses and errors

A handler returns data (a class instance, dict or list, encoded as JSON) or a
`gebweb.Response` from a controller helper:

| Helper | Response |
|---|---|
| `this.json(data, status = 200, groups = [])` | JSON |
| `this.created(data, location)` | 201 with `Location` |
| `this.accepted(data = null)`, `this.noContent()` | 202, 204 |
| `this.text(body, status)`, `this.html(body, status, headers)` | plain text, HTML |
| `this.redirect(location, status = 302)` | redirect; 303 after a form post |
| `this.back(request, fallback = "/")` | 303 to a same-origin `Referer` |
| `this.problem(status, title, detail, extras)` | Problem Details, not thrown |
| `this.view(request, name, ctx, status)`, `this.partial(...)` | rendered template |
| `this.stream(handler, opts)` | streaming response |

A `Response` is immutable: `withStatus`, `withHeader` and `withBody` return a
copy. `gebweb.file(path, opts)` serves a file. `@Produces("json", "csv",
"xml")` negotiates the format.

Errors are exceptions rendered as RFC 9457 Problem Details
(`application/problem+json`):

| Throw | Status |
|---|---|
| `this.badRequest(d)` / `gebweb.badRequest(d)` | 400 |
| `this.unauthorized(d)` / `gebweb.unauthorized(d)` | 401 |
| `this.forbidden(d)` / `gebweb.forbidden(d)` | 403 |
| `this.notFound(d)` / `gebweb.notFound(d)` | 404 |
| `this.conflict(d)` / `gebweb.conflict(d)` | 409 |
| `this.unprocessable(d, errs)` / `gebweb.unprocessableEntity(d, errs)` | 422 |
| `gebweb.internalServerError(d)` | 500 |
| `errors.HttpException(status, detail, title)` | any |

The controller helpers throw; the `gebweb.*` factories return the exception,
so write `throw gebweb.notFound(d)`. Every one extends `errors.HttpException`
(`import gebweb.errors as errors;`).
Any other exception is a 500 that reveals nothing, except in the dev
environment, where the 500 carries the exception and the stack is logged.

Manual: [responses](https://geblang.com/gebweb/docs/responses.html).

## Validation

`@Assert.<rule>` on fields of an input class. Rules (exact names):

| Group | Rules |
|---|---|
| Presence | `notBlank`, `notNull`, `isNull`, `blank` |
| Boolean, type | `isTrue`, `isFalse`, `type("int")` |
| Numbers | `positive`, `negative`, `positiveOrZero`, `negativeOrZero`, `greaterThan(n)`, `greaterThanOrEqual(n)`, `lessThan(n)`, `lessThanOrEqual(n)`, `range(min: n, max: m)` |
| Equality, membership | `equalTo(v)`, `notEqualTo(v)`, `choice([...])` (`in([...])` is the legacy name) |
| Strings | `email`, `url`, `uuid`, `regex(pattern)`, `minLength(n)`, `maxLength(n)`, `length(min: n, max: m)`, `ip`, `json` |
| Dates (ISO) | `date`, `datetime`, `time` |
| Collections | `count(min: n, max: m)` |

- Only presence rules see `null`; every other rule skips it.
- `@Valid` on a field validates a nested object, list elements or dict values.
- Custom rules: `gebweb.registerAssertion(app, "name", fn)` where
  `fn(any value, list<any> args, dict<string, any> named): ?string` returns
  `null` when valid or a message.
- A JSON failure is a 422 with an `errors` list of `{field, code, message}`;
  an HTML form with a session redirects back with the input and errors, unless
  the handler takes a `gebweb.Form<Input>`, which is then called with them.

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NewEvent {
    @Assert.notBlank
    string title;

    @Assert.range(min: 1, max: 500)
    int seats;

    @Assert.choice(["talk", "workshop"])
    string kind = "talk";

    @Assert.email
    ?string contact = null;
}

@Controller("/events")
class EventController extends gebweb.Controller {
    @Post("")
    func create(@Body NewEvent input): dict<string, any> {
        return {"title": input.title, "kind": input.kind};
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.post("/events", {"title": "Intro", "seats": 30}).text());
let bad = client.post("/events", {"title": " ", "seats": 0, "kind": "party"});
for (e in bad.json()["errors"] as list<any>) {
    io.println("${e["field"]} ${e["code"]}");
}
```

```text
{"title":"Intro","kind":"talk"}
kind choice
seats range
title notBlank
```

Manual: [validation](https://geblang.com/gebweb/docs/validation.html),
[forms](https://geblang.com/gebweb/docs/forms.html).

## Views

A `views` section attaches the template engine; templates live in
`templates/` relative to the working directory.

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
```

<!-- doctest:file templates/layout.html -->
```html
<title>{% block title %}Shop{% endblock %}</title>
{% block content %}{% endblock %}
```

<!-- doctest:file templates/products.html -->
```html
{% extends "layout.html" %}
{% block title %}Products ({{ items | length }}){% endblock %}
{% block content %}{% for p in items %}
{{ loop.index }}. {{ p.name | upper }}{% if p.price > 10 %} (premium){% elseif p.price == 0 %} (free){% endif %}{% endfor %}
{{ note | default("no note") }} {{ html }}{% endblock %}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/products")
class ProductPages extends gebweb.Controller {
    @Get("")
    func index(gebweb.Request request): gebweb.Response {
        let items = [
            {"name": "pen", "price": 2},
            {"name": "lamp", "price": 40},
            {"name": "sticker", "price": 0},
        ];
        return this.view(request, "products.html", {"items": items, "html": "<b>"});
    }
}

io.println(gebweb.TestClient(gebweb.app()).get("/products").text());
```

```text
<title>Products (3)</title>

1. PEN
2. LAMP (premium)
3. STICKER (free)
no note &lt;b&gt;
```

- Syntax: `{{ expr }}`, `{# comment #}`, `{% if %}...{% elseif %}...{% else
  %}...{% endif %}`, `{% for x in xs %}` (one variable; `loop.index`,
  `loop.first`, `loop.last`), `{% set %}`, `{% include %}`, `{% extends %}` /
  `{% block %}`, `{% raw %}`, `a ? b : c`, list literals, and the tests
  `is [not] defined`, `null`, `empty`.
- Printed values are HTML-escaped; `raw` / `safe` marks trusted HTML. Other
  filters: `upper`, `lower`, `capitalize`, `title`, `trim`, `length`,
  `default(v)`, `json`, `date(fmt)`, `replace(a, b)`, `join(sep)`,
  `split(sep)`, `first`, `last`, `abs`, `round`.
- `gebweb.viewsFilter(app, name, fn)` adds a filter;
  `gebweb.registerViewContext(app, name, fn)` adds a value to every template.
- Outside a controller: `gebweb.htmlView(app, request, name, ctx)` returns a
  response; `gebweb.view(app, name, ctx, request = null)` returns a string
  (for example an email body).
- HTMX: `this.partial(...)`, `req.isHtmx()`, `gebweb.htmxRedirect(resp, url)`
  and the other `htmx*` response helpers.

Manual: [views](https://geblang.com/gebweb/docs/views.html),
[assets](https://geblang.com/gebweb/docs/assets.html).

## OpenAPI

The app builds an OpenAPI 3.1 document from routes, parameter types and
return types. `/openapi.json` and SwaggerUI at `/docs` mount when
`GEBWEB_ENV` is `dev` or `test`; `{"docs": true}` or `GEBWEB_DOCS=on` mounts
them elsewhere, `{"docs": false}` or `GEBWEB_DOCS=off` never, and a
`docsAuth` section or `gebweb.useDocsAuth(app, guard)` puts them behind a
check (`gebweb.basicAuthGuard`, `bearerTokenGuard`, `requireAppAuth`).

- `gebweb.setInfo(app, {"title": ..., "version": ...})`.
- `@Summary`, `@Description`, `@Tag`, `@OperationId`,
  `@ApiResponse(404, "Missing", schema: errors.Problem)`; `schema` takes a
  class reference.
- `gebweb.useSecurityScheme(app, name, definition, setAsDefault)` declares a
  security scheme.
- `gebweb generate client <spec> <Name>` writes a typed client.

Manual: [openapi](https://geblang.com/gebweb/docs/openapi.html).
