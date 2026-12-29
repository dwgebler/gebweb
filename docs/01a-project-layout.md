# Project layout

<!-- doctest:strict -->
<!-- doctest:package shop -->

A Gebweb app is a Geblang package, so it can take any of the layouts in the
Geblang manual's Project Layout section. No layout is required. Start with the
smallest one that fits and move to the next when the scope, the size or the
number of domain concerns calls for it. This chapter shows each shape, the
one `gebweb new` writes, and what every layout must do so discovery finds the
controllers.

## One file

A prototype or a small internal tool can live in one file: the controllers,
the app and the call that serves it.

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/status")
class StatusController extends gebweb.Controller {
    @Get("")
    func status(): dict<string, string> {
        return {"status": "ok"};
    }
}

let app = gebweb.app();
io.println(gebweb.TestClient(app).get("/status").json()["status"]);
```

```text
ok
```

Replace the last line with `gebweb.cli(app)` to serve it. Once the file holds
more than a few routes, or the code needs tests that do not start the
server, split it.

## Flat modules

One module per part, side by side in `src/`, with a `geblang.yaml` that names
the package. [Getting started](01-getting-started.md#a-first-api) builds a
notes API this way:

```text
notes/
  geblang.yaml            name: notes
  config/services.yaml
  migrations/
  src/
    main.gb               module main; the entry point
    app.gb                module app; build(): the app
    note.gb               module note;
    note_repository.gb    module note_repository;
    notes_controller.gb   module notes_controller;
  tests/
    notes_test.gb
```

Short module names are quick to write, but each must differ from every
built-in module. A Gebweb app is likely to want names such as `config`,
`jobs`, `mailer`, `http`, `web`, `i18n`, `log`, `metrics`, `secrets` or `llm`,
and all of them are taken: `module jobs;` loses `import jobs` to the built-in
module. `geblang resolve NAME` prints `builtin: NAME` for a taken name.
`gebweb generate` writes flat files only when the manifest name is not a
module namespace, such as `my-app`; with a name such as `notes` it writes
namespaced modules by concern, which work beside the flat ones.

## Namespaced modules by concern

`gebweb new` names every module under the package namespace, the `name` in
`geblang.yaml`, and groups the modules into directories by concern. The
namespace removes the collisions above, and the directories keep a growing app
readable:

```text
shop/
  geblang.yaml            name: shop
  config/                 services.yaml and its per-environment overlays
  migrations/             SQL migrations, applied by gebweb migrate
  templates/              views and mail templates (app projects)
  assets/                 CSS and TypeScript, compiled to build/assets
  src/
    main.gb               module main; the entry point
    app.gb                module shop.app; build(): the app
    domain/               entities, data classes, domain services
    storage/              repositories, seeders, factories
    web/                  controllers, middleware, plugins, API resources
    background/           jobs, listeners, scheduled tasks, message handlers, mail
    clients/              typed clients for outside APIs (gebweb generate client)
  tests/                  test files; geblang test tests/ runs them
```

A module's name is the namespace, its directory and its file name:
`src/domain/catalog.gb` declares `module shop.domain.catalog;`. Other modules
import it by that name, usually with a short alias:

<!-- doctest:file domain/catalog.gb -->
```gb
module shop.domain.catalog;

export class Catalog {
    func names(): list<string> {
        return ["coffee", "tea"];
    }
}
```

<!-- doctest:file web/catalog_controller.gb -->
```gb
module shop.web.catalog_controller;
import shop.domain.catalog as catalog;
import gebweb;

@Controller("/products")
export class CatalogController extends gebweb.Controller {
    catalog.Catalog products;

    func CatalogController(catalog.Catalog products) {
        parent();
        this.products = products;
    }

    @Get("")
    func list(): list<string> {
        return this.products.names();
    }
}
```

`src/main.gb` keeps `module main;` so `geblang run -m main` and
`gebweb build` find the entry point. Everything else, `src/app.gb` included,
carries the namespace:

<!-- doctest:file app.gb -->
```gb
/**
 * Builds the shop.
 * @allowUnusedImports
 */
module shop.app;
import shop.web.catalog_controller;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

<!-- doctest:run -->
```gb
import shop.app as application;
import gebweb;
import io;

let client = gebweb.TestClient(application.build());
io.println(client.get("/products").json());
```

```text
["coffee", "tea"]
```

`gebweb generate` follows the same layout when the manifest name is a
namespace: `gebweb generate controller Invoice` writes
`src/web/invoice_controller.gb` with `module shop.web.invoice_controller;`.
The [CLI chapter](15b-generators.md#gebweb-generate-kind-name) lists where each kind
goes. `gebweb new --namespace acme.shop` picks a dotted namespace; the default
comes from the project name, with `my-app` becoming `my_app`.

These directories are a starting point, not a rule. When one business area
grows its own controllers, entities and jobs, a directory per area reads
better than one per kind of class: `src/billing/` with
`shop.billing.invoice_controller` and `shop.billing.invoice`, beside
`src/catalog/`. The generators write by concern; move a file and rename its
module declaration and imports to regroup it.

## Discovery follows imports

Gebweb finds controllers, API resources, middleware, jobs, listeners,
scheduled tasks and message handlers among the classes that are loaded. It
does not scan `src/`: a module is loaded only when the entry point's import
graph reaches it. In every layout, `src/app.gb` imports each module that holds
such a class, even when it names nothing from it, and its
`@allowUnusedImports` tag tells `geblang check` the import is deliberate. After
adding a controller, `gebweb routes` shows whether it is registered.

## Tests

Test files end in `_test.gb`. `geblang test tests/` runs every one under
`tests/`, which can mirror `src/` as it grows; files beside their modules also
work and suit small packages. A test builds the same app the entry point
serves and imports modules by their full names:

<!-- doctest:file tests/catalog_test.gb -->
```gb
import shop.app as application;
import gebweb;
import test;

class CatalogTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = application.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func listsTheCatalog(): void {
        let response = gebweb.TestClient(this.app).get("/products");
        response.assertStatus(200);
        this.assertEquals(["coffee", "tea"], response.json());
    }
}
```

Helpers that only tests use, such as fixtures or a schema loader, live in
`tests/` under the package's `tests` namespace: `tests/support/fixtures.gb`
declares `module shop.tests.support.fixtures;`. Those names resolve only for
code that starts inside `tests/`, a test file or a script such as
`geblang run tests/try.gb`, so application code in `src/` cannot depend on
them. `geblang build` and `gebweb build` bundle only the modules the entry
point imports, so test files and their helpers never ship. See [Testing](14-testing.md).

## Several packages

When parts of a system need their own versions or dependencies, such as a
domain package shared by the web app and a separate worker, make them a
Geblang workspace of packages. Each package keeps its own namespace and one of
the layouts above, and the web app depends on the others in its
`geblang.yaml`.
