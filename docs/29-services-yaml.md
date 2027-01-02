# Configuration

<!-- doctest:strict -->
<!-- docsite:nav-after 01-getting-started.md -->

A Gebweb application takes its setup from one file, `config/services.yaml`, and
from environment variables. The file turns framework features on, names the
database and other connections, and holds your own settings. Values that differ
between machines, and every secret, come from the environment.

This page covers how the file works. Three more pages belong to it:
[Secrets](29a-secrets.md), [Configuration sections](29b-configuration-sections.md),
which lists every section you can write, and
[Backend configuration](29c-backend-sections.md).

| You want to | See |
|---|---|
| Write your first configuration file | [The shape](#the-shape) |
| Decide what belongs in YAML, in the environment or in code | [A recommended configuration path](#a-recommended-configuration-path) |
| Read a setting, or take one from an environment variable | [Parameters](#parameters) |
| Use `.env` files on your own machine | [Environment files](#environment-files) |
| Turn on a framework feature | [Feature sections](29b-configuration-sections.md#feature-sections) |
| Connect to a database | [Databases](29b-configuration-sections.md#databases) |
| Set up mail, storage, logging, Redis or a message broker | [Backend configuration](29c-backend-sections.md) |
| Keep passwords and keys out of the file | [Secrets](29a-secrets.md) |
| Build your own classes from the file | [Services entries](#services-entries) |
| Choose which class implements an interface | [Bindings](#bindings) |
| Collect related services | [Tags](#tags-and-taggedservices) |
| Use different settings in development and production | [Per-environment overlays](#per-environment-overlays) |
| Split the file into several | [Imports](#imports) |
| Ship the configuration inside a binary | [Embedded configuration](#embedded-configuration-in-a-built-binary) |
| Read settings into a typed, validated object | [Typed configuration binding](#typed-configuration-binding) |
| Understand an error message | [Errors](#errors) |
| Look up a function | [Reference](29b-configuration-sections.md#reference) |

## The shape

Start with `config/services.yaml`. This one holds only parameters, the
application's own settings:

<!-- doctest:file config/services.yaml -->
```yaml
parameters:
  app.name: catalog
  app.port: 8080
  copied.port: "%app.port%"
  app.url: "http://localhost:%app.port%"
  progress: "50%%"
  app.workers: "%env(int:APP_WORKERS:-4)%"
```

`gebweb.app()` loads the file from the working directory when it exists, and
your code reads the values:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
io.println(gebweb.getParameter(app, "app.name"));
io.println(gebweb.getParameter(app, "copied.port") instanceof int);
io.println(gebweb.getParameter(app, "app.url"));
io.println(gebweb.getParameter(app, "progress"));
```

```text
catalog
true
http://localhost:8080
50%
```

The dot in `app.name` is part of the key, not a nested path. `%app.port%` is a
**marker**: it is replaced with another value; see
[Marker substitution](#marker-substitution).

Each top-level section is optional:

| Section | Purpose |
|---------|---------|
| `parameters` | Flat string keys mapped to values, including lists and dictionaries; see [Parameters](#parameters). |
| `services` | Service IDs mapped to class/configuration entries or aliases; see [Services entries](#services-entries). |
| `bindings` | Interface names mapped to registered service IDs; see [Bindings](#bindings). |
| `imports` | Load other YAML files first, relative to the declaring file; see [Imports](#imports). |
| `database` | The default and named database connections; see [Databases](29b-configuration-sections.md#databases). |
| Feature sections | `session`, `features`, `locks`, `broadcast` and more: each turns its feature on at startup; see [Feature sections](29b-configuration-sections.md#feature-sections). |
| Hook sections | `auth`, `permissions`, `tenant`, `oidc`, `auth_flows` and more: each names an imported class that dependency injection (DI) builds; see [Hook sections](29b-configuration-sections.md#hook-sections). |
| Backend sections | `logger`, `mailer`, `storage`, `cache`, `redis`, `messaging` and more; see [Backend configuration](29c-backend-sections.md). |
| `httpClients` | Named outbound HTTP clients; see [Outbound HTTP clients](34a-http-client.md#configuring-clients-in-servicesyaml). |

- **Unknown sections fail.** An unknown top-level section stops configuration
  loading, and the error names the file and the permitted sections. A
  misspelled feature section must not silently disable its configuration, so
  put application-specific keys under `parameters`. A
  [plugin](16-plugins.md#a-configuration-section-of-its-own) can add a section. In the
  file that `gebweb.app()` loads, a section that no installed plugin has stops the app
  when it starts.
- **Classes must be imported.** A class named in YAML must already be loaded
  through your program's imports. YAML names do not import source modules or
  scan directories.
- **Other files.** `gebweb.loadConfig(app, path)` loads an additional or
  differently named file.
- **Load during setup.** Load configuration before resolving anything that uses
  it, not on each request. Reloading a file does not rebuild existing singleton
  services, and registering an already-bound ID to a different class is an
  error.

## A recommended configuration path

Decide who owns each setting before choosing how to configure it:

1. `gebweb.app()` loads `.env.local`, then `.env` (see
   [Environment files](#environment-files)); process values take precedence
   over files. The entry point checks CLI arguments, then calls the app
   factory and `gebweb.cli`.
2. `config/services.yaml` declares the framework features: the database and
   other connections, stores and backends, hook classes, and the feature
   sections. The framework opens what they describe at startup and closes it
   at shutdown.
3. The app factory, `build(opts = {})`, passes `opts` to `gebweb.app`. Tests
   call the same factory, replacing connections with the `connections` option.
   Code registers only what no section describes.
4. Bind a typed configuration object once when multiple services need validated
   settings; see [Typed configuration binding](#typed-configuration-binding).

Use one owner for each setting rather than repeating defaults in several
modules. Two rules follow:

- **CLI settings are separate.** Framework CLI settings such as `GEBWEB_PORT`
  are not YAML parameters: defining `app.port` does not configure the server
  automatically. Pass that value deliberately as a CLI default if you want it
  to.
- **Secrets fail when missing.** Required production secrets should fail rather
  than fall back: never give a secret a `:-` default (see
  [Rules for secrets](29a-secrets.md#rules-for-secrets)).

See [Deployment](37-deployment.md#configuration-and-secrets-in-production) for
production.

## Parameters

A parameter is a named setting of your own. Read one with
`gebweb.getParameter(app, key)`, which returns `any`, replaces markers
everywhere inside list and dictionary values, and throws for an unknown key.
Set one in code with `gebweb.parameter(app, key, value)`.

Containers without markers can be shared by reference, so treat configuration
as read-only after setup.

A constructor takes a parameter with `@Param`, which uses the same resolver:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class StartupBanner {
    string name;
    int port;

    func StartupBanner(@Param("app.name") string name, @Param("app.port") int port) {
        this.name = name;
        this.port = port;
    }
}

let app = gebweb.app([], {"docs": false});
let banner = gebweb.resolve(app, StartupBanner) as StartupBanner;
io.println(banner.name + ":" + banner.port.toString());
```

```text
catalog:8080
```

### Marker substitution

| Marker | Resolution |
|--------|------------|
| `%env(NAME)%` | Nonempty process environment string, else the content of the file `NAME_FILE` names; unset or empty throws. |
| `%env(NAME:-default)%` | The variable, or `default` when it is unset or empty. |
| `%env(int:NAME)%` | The variable as an `int`; `bool` and `decimal` work the same way. |
| `%env(int:NAME:-4)%` | A typed marker with a default; the default is converted too. |
| `%secret(name)%` | The secret, from the registered provider or the per-environment store; see [Secrets](29a-secrets.md). A missing secret throws, naming it. |
| `%other.key%` | Another parameter, recursively; unknown keys and cycles throw. |
| `%%` | Literal percent sign. |

The first file above sets `app.workers` to `"%env(int:APP_WORKERS:-4)%"`, so it
is an `int` and falls back to 4:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let workers = gebweb.getParameter(app, "app.workers");
io.println(workers instanceof int);
io.println(workers);
```

```text
true
4
```

**Types.** A value that is exactly one marker keeps the referenced type, as
`copied.port` does above. Markers inside longer text compose text, so a typed
marker there is converted back to text. `%env(NAME)%` gives a string; add `int`,
`bool` or `decimal` before the name to convert it:

- An `int` or `decimal` value must parse completely.
- A `bool` value must be `true` or `false` (in any case), `1` or `0`.
- A value that does not convert throws, naming the variable and the type.

**Values in files.** When `NAME` is unset or empty and `NAME_FILE` is set, the
marker reads the file `NAME_FILE` names, removes one trailing newline and
applies the same conversion. A secret mounted as a file (Docker or Kubernetes
secrets) then needs no wrapper script.

- `NAME` itself wins when it is set, and the `:-` default applies only when both
  give nothing.
- A file that cannot be read throws, naming the variable and the path but not
  the content.
- The `*_URL` overrides such as `DATABASE_URL`, `REDIS_URL` and `MAILER_URL`
  accept a `_FILE` variable the same way.

**When markers resolve.**

- Markers in `parameters` resolve each time the parameter is read, not when the
  file loads. A parameter with an unset `%env()%` variable or a missing
  `%secret()%` therefore fails on its first read. For a constructor `@Param`
  that is when the container first builds that service, not necessarily at
  startup.
- Markers in a feature section resolve when the section applies at startup, so a
  missing value there stops the app from starting.
- Run `gebweb doctor` to list unset parameter references before deploying.

**Literal values can be read back.** Any value written literally in `config/` is
embedded in a `gebweb build` binary and can be read back out of it. Keep
credentials in the environment or the secrets store and refer to them with
markers; `gebweb build` and `gebweb doctor` warn about literal values under
secret-like keys.

### Environment files

On your own machine, put environment variables in a file instead of exporting
them. `gebweb.app()` loads `.env.local`, then `.env`, from the working directory
before it reads `config/services.yaml`:

<!-- doctest:file .env.local -->
```text
APP_GREETING=hello from .env.local
```

<!-- doctest:file .env -->
```text
APP_GREETING=hello from .env
APP_WORKERS=8
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

let app = gebweb.app([], {"docs": false});
io.println(sys.getenv("APP_GREETING"));
io.println(gebweb.getParameter(app, "app.workers"));
```

```text
hello from .env.local
8
```

- **Order.** A file never replaces a variable the process already has, even an
  empty one, so the real environment wins, then `.env.local`, then `.env`.
  Calling `gebweb.app()` again changes nothing, because every variable is
  already set.
- **Missing files** are skipped; a file that cannot be read fails with its path.
- **Lines.** A line is blank, a `#` comment or `KEY=VALUE`, optionally prefixed
  with `export `. Any other line fails, naming the file and the line without
  echoing the line's text:
  `gebweb: cannot load environment file .env.local: dotenv: .env.local: line 3: expected KEY=VALUE`.

Pass `"env": false` to load no files, for example in tests that must not
depend on a developer's `.env.local`:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

let app = gebweb.app([], {"docs": false, "env": false});
io.println(sys.getenv("APP_WORKERS") == null);
io.println(gebweb.getParameter(app, "app.workers"));
```

```text
true
4
```

**The environment name** is chosen in this order: the `--dev` argument, the real
`GEBWEB_ENV`, otherwise `prod`.

- A `.env` file cannot choose it: a `GEBWEB_ENV` line in any environment file is
  ignored, and the app says so once on stderr, so a stray file cannot turn a
  production server into a development one.
- `gebweb.app()` sees `--dev` among the process arguments and sets
  `GEBWEB_ENV=dev` before it loads YAML, so the `services_dev.yaml`
  [overlay](#per-environment-overlays) applies; `gebweb.cli` still validates
  every argument.
- When the process runs with `GEBWEB_ENV=test`, `.env.test` is loaded instead of
  `.env.local`, so a developer's local settings do not leak into tests.

**Production.** Keep `.env` files a local convenience; do not ship them in a
release or commit credentials. Production settings belong in the real
environment or a secrets provider. When the environment is `prod` and any
environment file was loaded, the app logs one line on stderr naming the files,
never their values:

```text
gebweb: the prod environment loaded .env; production should use the real environment
```

A `gebweb` command such as `routes` or `migrate up` prints it once. When `GEBWEB_ENV`
is not set, it adds that `GEBWEB_ENV=dev` selects the development settings.

**Mistakes.** An unknown section or key stops the app, and the message suggests the
name you probably meant:

```text
gebweb config: unknown section 'veiws' in config/services.yaml; did you mean 'views'?
```

Under a `gebweb` command that message is the only output, and the exit status is 2.

## Services entries

A service is an object the application builds for you and passes to the
constructors that ask for it; see
[Dependency injection](06a-dependency-injection.md). A `services` entry gives
one a name and its constructor arguments.

For the following examples, put these classes in `src/catalog_services.gb`.
The delivery classes return labels rather than sending messages:

<!-- doctest:file catalog_services.gb -->
```gb
export interface Delivery {
    func label(): string;
}

export class EmailDelivery implements Delivery {
    string name;

    func EmailDelivery(string name) {
        this.name = name;
    }

    func label(): string {
        return "email:" + this.name;
    }
}

export class WebhookDelivery implements Delivery {
    func label(): string {
        return "webhook";
    }
}

export class AlertService {
    Delivery delivery;

    func AlertService(Delivery delivery) {
        this.delivery = delivery;
    }

    func label(): string {
        return this.delivery.label();
    }
}

export class Scratch {
    int count = 0;
}
```

Create `config/catalog.yaml`. It is explicitly loaded in these examples; a
real app can place its service entries in `config/services.yaml` instead:

<!-- doctest:file config/catalog.yaml -->
```yaml
services:
  delivery.email:
    class: EmailDelivery
    args:
      name: "%app.name%"
    tags: [app.delivery]
  delivery.webhook:
    class: WebhookDelivery
    tags: [app.delivery]
  app.alert:
    class: AlertService
    aliases: [alert]
  app.scratch:
    class: Scratch
    shared: false
  delivery.primary: "@delivery.email"
bindings:
  Delivery: "@delivery.email"
```

Import the classes before loading the file. Resolve by service ID when using
its YAML arguments or scope:

<!-- doctest:run -->
```gb
import catalog_services;
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.loadConfig(app, "config/catalog.yaml");
let alert = gebweb.service(app, "alert") as catalog_services.AlertService;
io.println(alert.label());
io.println(gebweb.hasService(app, "delivery.primary"));
io.println((gebweb.service(app, "delivery.primary") as catalog_services.EmailDelivery).label());
let first = gebweb.service(app, "app.scratch") as catalog_services.Scratch;
first.count = 7;
io.println((gebweb.service(app, "app.scratch") as catalog_services.Scratch).count);
```

```text
email:catalog
true
email:catalog
0
```

| Entry field | Default | Purpose |
|-------------|---------|---------|
| `class` | The service ID | Name of an already-loaded class. |
| `args` | Omitted | Named constructor argument overrides; missing arguments use normal DI resolution. |
| `tags` | `[]` | Names for tagged service collection. |
| `shared` | `true` | Singleton when true; a fresh instance per resolution when false. |
| `aliases` | `[]` | Additional IDs resolving to this service. |

An entry can instead be `alias: "@target"`. Aliases redirect lookup; they are
not additional services in `serviceIds`. An alias cannot shadow a real service
ID, and alias cycles fail on resolution.

A transient service (`shared: false`) is fresh on each resolution, not
automatically once per HTTP request. A singleton holding a transient dependency
still holds that particular instance. Controllers and shared services can serve
concurrent requests; use request scope or concurrency-safe state rather than the
mutable counter used only for this single-threaded demonstration.

### Args values

A top-level argument string beginning with `@` is the ID of a service to pass.
Other values use parameter-marker resolution, including markers within
collections:

<!-- doctest:file config/alternate.yaml -->
```yaml
services:
  app.directAlert:
    class: AlertService
    args:
      delivery: "@delivery.webhook"
```

<!-- doctest:run -->
```gb
import catalog_services;
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.loadConfig(app, "config/catalog.yaml");
gebweb.loadConfig(app, "config/alternate.yaml");
io.println((gebweb.service(app, "app.directAlert") as catalog_services.AlertService).label());
```

```text
webhook
```

- Argument keys must match constructor parameter names.
- An `@service` reference nested inside a list or dictionary is not resolved as
  a service; only percent markers are replaced inside collections.
- Primitive parameters without an override normally need `@Param` or a default;
  DI does not invent their values.

## Bindings

When a constructor asks for an interface and several classes implement it, a
binding says which one to use. The `Delivery` binding above selects
`delivery.email` for the interface-typed constructor parameter of
`AlertService`.

- A binding may use `"@id"` or `"id"`; its target must exist and implement the
  named interface. Interfaces of a parent class count.
- Use names matching the loaded declaration/constructor metadata, not an
  unrelated interface with the same short name.
- With one registered implementation, DI can select it at first resolution
  without a binding.
- With several and no binding, configuration/discovery conflict detection
  throws; choose the implementation before resolving consumers.

Resolution prefers an explicit interface instance (for example from `useLlm`),
then an explicit binding, then the sole implementation.

### Programmatic bindings

The equivalent code, after registering the services, is:

<!-- doctest:fragment context=app -->
```gb
import gebweb.di as di;

di.bindInterface(app.container, "Delivery", "delivery.email");
```

`bindInterface` is idempotent for the same target; attempting to rebind to a
different ID throws. See [Dependency injection](06a-dependency-injection.md)
for registration and constructor rules.

## Tags and `taggedServices`

Tags collect related services without choosing an interface binding:

<!-- doctest:run -->
```gb
import catalog_services;
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.loadConfig(app, "config/catalog.yaml");
io.println(gebweb.taggedServiceIds(app, "app.delivery").join(","));
for (service in gebweb.taggedServices(app, "app.delivery")) {
    io.println((service as catalog_services.Delivery).label());
}
io.println(gebweb.tagsForService(app, "delivery.email").join(","));
```

```text
delivery.email,delivery.webhook
email:catalog
webhook
app.delivery
```

Collection preserves registration order and resolves each service normally,
including transient scope. `@Tag` on an `@Service` class also registers tags.
Framework-reserved tags such as `event.subscriber`, `job.handler`,
`message.handler` and `scheduled` belong to their dedicated registrars.

`taggedServices` only finds services. A class with `@Tag` but without `@Service` is
not one, so Gebweb logs a warning at startup, and `gebweb doctor` prints it, when
nothing reads the tag of such a class. Controllers are left out, because their tags
name groups in the API docs. A package can claim a tag with
[`gebweb.handlerTag`](16-plugins.md#handler-classes-for-a-plugin); its classes need no
`@Service`.

## Per-environment overlays

An overlay is a second file with the environment's name in it, such as
`services_dev.yaml`, that changes some values of the base file. Exactly one
overlay loads, chosen by `GEBWEB_ENV`. This example uses an isolated base file
so it does not change the earlier service registrations:

<!-- doctest:file config/environment.yaml -->
```yaml
parameters:
  label: base
  options: {retries: 2, verbose: false}
```

<!-- doctest:file config/environment_dev.yaml -->
```yaml
parameters:
  label: development
  options: {verbose: true}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

sys.setenv("GEBWEB_ENV", "dev");
let app = gebweb.app([], {"docs": false});
gebweb.loadConfig(app, "config/environment.yaml");
io.println(gebweb.currentEnv());
io.println(gebweb.getParameter(app, "label"));
let options = gebweb.getParameter(app, "options") as dict<string, any>;
io.println(options["retries"]);
io.println(options["verbose"]);
```

```text
dev
development
2
true
```

Overlay dictionaries merge recursively. Other values, including lists, replace
the base value. Loading occurs at setup; changing `GEBWEB_ENV` does not reload
existing configuration or reconstruct services.

[`gebweb config --env NAME`](15-cli.md#gebweb-config) prints the merged result
for an environment, with each marker beside the value it resolved to and
secrets masked.

**Which file loads.** `currentEnv()` normalizes the environment for framework
behavior. Overlay filenames use the trimmed, lower-cased `GEBWEB_ENV` value
without the `development` and `production` aliases, so an existing
`services_development.yaml` still loads. Unset or blank uses `prod`:

| `GEBWEB_ENV` | `currentEnv()` | Overlay for `services.yaml` |
|--------------|----------------|-------------------------------|
| Unset / blank | `prod` | `services_prod.yaml` |
| `dev`, `DEV`, `Dev` | `dev` | `services_dev.yaml` |
| `development`, `DEVELOPMENT` | `dev` | `services_development.yaml` |
| `production` | `prod` | `services_production.yaml` |

With both `services_dev.yaml` and `services_development.yaml` present,
`GEBWEB_ENV=dev` reads only the first and `GEBWEB_ENV=development` only the
second. Use consistent short lowercase names in deployments.

## Imports

`imports` splits a large file into several:

<!-- doctest:file config/shared.yaml -->
```yaml
parameters:
  import.label: shared
  import.retained: true
```

<!-- doctest:file config/imports.yaml -->
```yaml
imports:
  - shared.yaml
  - {resource: optional_local.yaml, optional: true}
parameters:
  import.label: local
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.loadConfig(app, "config/imports.yaml");
io.println(gebweb.getParameter(app, "import.label"));
io.println(gebweb.getParameter(app, "import.retained"));
```

```text
local
true
```

Imports are processed in order, followed by the importing file's own values,
then its sibling environment overlay. Later values take precedence when merged.
A required missing import or an import cycle throws; `optional` only permits
a missing file, not malformed contents.

## Embedded configuration in a built binary

A built binary often runs where there is no `config/` directory, such as
`/srv` or a distroless image. When the binary embeds `config/`, the app keeps
its configuration in any working directory.

`gebweb build` embeds `config/` automatically, like `templates/` and
`public/`. With a plain `geblang build`, list the files under `resources:` in
`geblang.yaml`:

```yaml
resources:
  - config/*.yaml
  - templates
```

Each file is resolved on its own: the base file, every import and the
environment overlay (`services_<env>.yaml`) are read from the working directory
when that file exists there, and from the embedded copy otherwise.

| Working directory | Embedded | File read |
|-------------------|----------|-----------|
| `config/services.yaml` | - | the working-directory file |
| - | `config/services.yaml` | the embedded file |
| `config/services.yaml` | `config/services.yaml` | the working-directory file |
| - | - | none; `gebweb.app()` loads no configuration |

- **Overriding one file.** A deployment can override a single file. A
  `config/services_prod.yaml` in the working directory replaces the embedded
  overlay but still merges onto the embedded `services.yaml`.
- **Absolute paths** given to `loadConfig` never fall back.
- **Markers.** `%env()%` and `%secret()%` markers resolve at run time, as they
  do for files on disk.
- **Errors** name an embedded file as `embedded config/services.yaml`.
- **Secrets.** Encrypted secret files can be embedded, keys cannot; see
  [Secrets in a built binary](29a-secrets.md#secrets-in-a-built-binary).

## Typed configuration binding

`bindConfig` builds and validates a configuration object at startup, so the rest
of your code reads typed fields instead of parameter names. Nonempty
environment values win over same-named parameter fields:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

class CatalogConfig {
    @Assert.range(min: 1)
    int poolSize;
    bool debugMode;
    list<string> features;
    ?string sentryDsn;
}

let app = gebweb.app([], {"docs": false});
gebweb.parameter(app, "poolSize", 4);
sys.setenv("MANUALCFG_POOL_SIZE", "12");
sys.setenv("MANUALCFG_DEBUG_MODE", "yes");
sys.setenv("MANUALCFG_FEATURES", '["search","billing"]');
let config = gebweb.bindConfig(app, CatalogConfig, {"prefix": "MANUALCFG"}) as CatalogConfig;
io.println(config.poolSize);
io.println(config.debugMode);
io.println(config.features.join(","));
io.println(config.sentryDsn == null);
```

```text
12
true
search,billing
true
```

| Binding rule | Behavior |
|--------------|----------|
| `prefix` option | Defaults to `APP`; `poolSize` becomes `APP_POOL_SIZE`. |
| Resolution | Nonempty environment string, then parameter under exact field name, then absent. |
| Environment coercion | Integers, decimal/float, booleans (`true/1/yes`, `false/0/no`, case-insensitive). Lists/dictionaries parse JSON. |
| Parameter values | Passed directly; supply the declared type. This path does not run percent-marker substitution. |
| Validation | `@Assert` failures throw during `bindConfig`. |

Absent optional fields retain their class initializer, normally null. Required
fields must resolve even if a class declares a default.

Call binding once during setup and pass the resulting configuration to services.
It does not register the object in DI automatically. Resolve any marker-bearing
parameter explicitly with `getParameter` before using it as a typed field.

## Errors

| Symptom | Check |
|---------|-------|
| Unknown class during YAML loading | Import its module before building/loading configuration. |
| A hook class `does not implement` an interface | Implement the interface the section's key names; see [Hook sections](29b-configuration-sections.md#hook-sections). |
| `cannot build` a hook class | Register what its constructor needs, or declare the connection it takes. |
| Missing env/secret/parameter marker | Supply the value, `NAME_FILE` or secret before reading or resolving consumers; `gebweb doctor` lists unset parameter references. |
| Cyclic parameter or import error | Remove the configuration dependency cycle. |
| `not found in the working directory or the embedded resources` | Add the file to `config/`, embed it, or pass the path that exists. |
| ID registered to a different class | Use distinct IDs; loading another file is not service replacement. |
| Multiple interface implementations | Add the explicit `bindings` entry. |
| Missing typed configuration field | Supply the named environment variable or correctly typed parameter. |
| Unknown key or wrong type in a feature section | Use the keys of the matching `use*` options; the message names the file, section and key. |
| Unknown key in the `database` section | Use `url`, a pool or SQLite option, or `connections`; the message names the file and section. |
| Database connection has no URL | Set the named `DATABASE_..._URL` variable or the connection's `url`. |
| A backend section `needs url or driver` | Set `url`, `driver` or the `MAILER_URL` / `STORAGE_URL` variable. |
| `no AWS credentials` | Set `accessKey` and `secretKey`, or `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. |
| Redis client has no URL or fails to open | Set `REDIS_URL` / `REDIS_<NAME>_URL` or the client's `url`; the message names the client and its masked URL. |
| Invalid key / authentication failure | Check the decoded key length, vault/key pairing and ciphertext integrity. |

The functions this page uses are on `gebweb`; the
[Reference](29b-configuration-sections.md#reference) lists them. See also
[Dependency injection](06a-dependency-injection.md), [CLI](15-cli.md),
[Deployment](37-deployment.md) and [Security](27-security.md).
