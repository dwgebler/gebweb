# Generators

<!-- doctest:package myapp -->

<!-- doctest:strict -->
<!-- docsite:split-from 15-cli.md -->

`gebweb generate` writes the first version of a class so that you do not start
from an empty file: a controller, an entity, a job, a mail message or a test.
`gebweb generate client` writes a typed class for calling someone else's HTTP API
from its OpenAPI description. The files are yours to edit, except the client,
which you regenerate.

| You want to | See |
|---|---|
| Write a starting-point class or file | [`gebweb generate`](#gebweb-generate-kind-name) |
| Look up what a kind writes | [Kinds](#kinds) |
| Know where the files go | [Where the files go](#where-the-files-go) |
| Make the app find a generated class | [Using what it wrote](#using-what-it-wrote) |
| See examples of the code | [Generated code](#generated-code) |
| Call an HTTP API that has an OpenAPI spec | [`gebweb generate client`](#gebweb-generate-client-spec-name) |
| Create a whole project | [Creating a project](15a-new-projects.md) |

## `gebweb generate <kind> <Name>`

Give it a kind and a name:

    gebweb generate controller Invoice    # src/web/invoice_controller.gb
    gebweb generate test Invoice          # tests/invoice_controller_test.gb
    gebweb generate form Contact          # src/web/contact_form.gb + templates/contact_form.html + a test
    gebweb generate job SendInvoice       # src/background/send_invoice_job.gb
    gebweb generate mail Welcome          # src/background/welcome_mail.gb + templates/emails/welcome.html
    gebweb generate migration AddEmails   # migrations/<timestamp>_add_emails.sql

- **`Name`** must be PascalCase (letters and digits, starting with a capital).
  File and module names use its snake_case form, so `OrderLine` becomes
  `order_line`.
- **Existing files are safe.** The command checks every target first and writes
  nothing when any of them already exists.

### Kinds

| Kind | Writes | Contents |
|------|--------|----------|
| `controller` | `src/web/<name>_controller.gb` | Exported `<Name>Controller` with `GET /<names>` and `GET /<names>/{id}` stubs. |
| `form` | `src/web/<name>_form.gb`, `templates/<name>_form.html`, `tests/<name>_form_test.gb` | Input class and controller for a page with a form at `/<name>`, the page and a `TestClient` test. The page needs a `views` section; see [Forms](25-forms.md). |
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

`generate entity`, `factory` and `seeder` with the same name fit together: the
factory imports the entity module and fills its `name` field. See
[Entities and repositories](06d-entities.md) and
[Factories and seeders](06e-factories-and-seeders.md).

### Where the files go

Generated modules follow the project's layout; see
[Project layout](01a-project-layout.md). The `name` in `geblang.yaml` decides
which:

- **A valid module namespace**, as in a project from `gebweb new`: each file goes
  to the directory for its concern and its module is named
  `<namespace>.<directory>.<file>`, such as `myapp.web.invoice_controller`. Tests
  go to `tests/`. The table above shows these paths.
- **Not a namespace**, such as `my-app`: files go straight into `src/` with short
  module names, and tests sit beside them. `generate repository OrderLine` writes
  `src/order_line_repository.gb`, with an `@Entity("order_lines")` class and an
  `OrderLineRepository` that extends `gebweb.SqlRepository`.

`generate form` writes a page that extends `templates/layout.html` when that file
has a `main` block, as in a project from `gebweb new`; otherwise it writes a whole
page.

### Using what it wrote

For a generated controller, resource, handler or middleware, add the import
printed by the generator to `src/app.gb`. Discovery sees imported modules, not
every source file: it mounts imported `@Controller` and `@ApiResource` classes,
and `gebweb.discover(app)` picks up tagged handlers once their module is
imported. Use `gebweb routes` to verify controller registration before sending
requests.

Generated classes are exported, pass `geblang check --strict` and run on both
runtimes. Replace the placeholder fields, payload checks and routes before
relying on them. See [Background jobs](18-background-jobs.md),
[Events](19-events.md) and [Message brokers](22-messaging.md) for the handlers.

Generated resources use a process-local `store.Store` and an atomic ID
sequence. Deleting a record does not recycle its ID. This starter repository
loses its data on restart; use `generate repository` and a database for durable
application data. The generated resource tests include deletion followed by
creation to protect existing records.

## Generated code

### A controller and its test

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

### A job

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

### A mail message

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

### Running them together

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

## `gebweb generate client <spec> <Name>`

Generates a typed HTTP-client class from an OpenAPI 3.x spec, in YAML or JSON
(JSON is parsed as the YAML subset it is). The spec must be a local file; the
generator does not fetch URLs:

```sh
gebweb generate client spec.yaml Petstore
```

In a project named `myapp`, `Petstore` writes
`src/clients/petstore_client.gb`, imported as
`import myapp.clients.petstore_client as petstore;`, and the class is
`PetstoreClient`. The constructor is `PetstoreClient(string baseUrl,
dict<string, any> auth = {})`; supply the base URL explicitly. Generated methods
and data class fields depend on the spec, so inspect that output before writing
calls.

The output is a single self-contained module, `src/clients/<name>_client.gb` with
`module <namespace>.clients.<name>_client;` when the manifest name is a namespace
and `src/<name>_client.gb` with `module <name>_client;` otherwise. `<name>` is
the snake_case form of `Name`. The module holds:

- One exported data class per `components/schemas/*` object (`Pet`,
  `NewPet`, ...). Schema fields become typed Geblang fields; the
  schema's `required` list controls nullability (non-required
  becomes `?type`).
- A `<Name>Client` class wrapping the stdlib `http` module, with one method per
  operation. Each method returns the schema-declared type, decoded with
  `json.parse` or `json.parseAs`.

The client imports only the modules its code uses, so `geblang check --strict`
passes on the generated file. Unsupported union and composition shapes fall back
to `any`; this is a practical client generator rather than a complete OpenAPI
validator.

**Failed requests.** A 4xx / 5xx response raises `RuntimeError` with the HTTP
method, path, status and response body, which callers can `catch`.

**Regenerating.** The generated file carries a "do not edit" header. To update
it, change the source spec and run the command again. The CLI refuses to overwrite
an existing file, so delete the old output first.

### Client authentication

The constructor's `auth` dict covers the four common security schemes of
`components/securitySchemes`:

| Auth key | Default | Effect when the spec declares the scheme |
|----------|---------|-----------------------------------------|
| `bearerToken` | `null` | Send an HTTP bearer token. |
| `basicUser`, `basicPassword` | `null` | Send HTTP Basic credentials when both are set. |
| `apiKey` | `null` | Send the key at the location declared by the spec. |

An `apiKey` is routed to the header, query parameter or cookie the spec
configures. For OAuth2 / OIDC schemes the client uses a supplied bearer token; it
does not acquire or refresh it.

The client exposes the supplied schemes through shared request-building helpers.
Do not assume it selects credentials per operation or implements OAuth login.
Use a client instance configured for its intended API and trust boundary.

### How requests are built

Each method builds the address, headers and body and calls
`http.requestWithOptions`:

- **Path parameters** are percent-encoded. A value of `.` or `..` is sent as
  `%2E` or `%2E%2E`, and a segment whose template text and values together read as
  `.` or `..` is sent with every dot as `%2E`.
- **Query parameters** are percent-encoded into the query string.
- **Headers** are the configured auth and the declared header parameters.
- **The body** is `json.stringify` of the typed data class.
- **Spec text is never code.** Text from the spec is emitted as plain string
  literals and comment text: a `${...}` in a path, parameter or key name is sent
  as literal characters, and a `*/` in a title or description is written as
  `* /`. Control characters, line and paragraph separators and bidirectional
  formatting characters in comment text become spaces.
- **Unusual paths.** A `{name}` placeholder with no matching path parameter stays
  literal text in the path. The command fails, naming the path, when a spec path
  does not start with `/`.

### Parameter names

Path parameters come first, then query, then header parameters. The request body
parameter is always `body`. The query key, header name and path placeholder stay
the spec's names, but a method's parameter names have to be valid Geblang:

- A name that is a valid identifier is unchanged; any other becomes camelCase
  (`a-b` becomes `aB`).
- A name ending in `__` becomes a camelCase name, because generated names such as
  the `url` module alias `gebweb_url__` use that suffix.
- A name that is already taken gets the lowest number from 2 that gives a name no
  other parameter of the method uses. `type` becomes `type2`, and with `a-b`,
  `aB` and `aB2` in that order the parameters are `aB`, `aB3` and `aB2`.

Taken names are Geblang keywords, data class names, the modules the client uses
(`http`, `json`, `encoding`), `RuntimeError`, `trimTrailingSlash`, the client
class name, the method's own variables (`path`, `query`, `qs`, `requestUrl`,
`extra`, `headers`, `bodyStr`, `r`, `body`) and any name an earlier parameter of
the same method already has.
