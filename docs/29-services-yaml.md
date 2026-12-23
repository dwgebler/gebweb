# Configuration

<!-- doctest:strict -->
<!-- docsite:nav-after 01-getting-started.md -->

An application takes its setup from `config/services.yaml` and the
environment: database connections, sessions, mail, jobs, authentication and
the other framework features, plus parameters, services, interface bindings
and secrets. This chapter is the reference for that file.

`gebweb.app()` loads `config/services.yaml` from the working directory when it
exists. The file can populate parameters, register services, bind interfaces
and import other configuration files. Classes must already be loaded through
the import graph; YAML names do not import source modules or scan directories.

## A recommended configuration path

Keep ownership clear before choosing a configuration mechanism:

1. `gebweb.app()` loads `.env.local`, then `.env` (see
   [Environment files](#environment-files)); process values take precedence
   over files. The entry point checks CLI arguments, then calls the app
   factory and `gebweb.cli`.
2. `config/services.yaml` declares the framework features: the database and
   other connections, stores and backends, hook classes, and the feature
   sections. The framework opens what they describe at startup and closes it
   at shutdown. YAML names refer to imported classes and never load modules.
3. The app factory, `build(opts = {})`, passes `opts` to `gebweb.app`. Tests
   call the same factory, replacing connections with the `connections` option.
   Code registers only what no section describes.
4. Bind a typed configuration object once when multiple services need validated
   settings; see [Typed configuration binding](#typed-configuration-binding).

Framework CLI settings such as `GEBWEB_PORT` are separate from arbitrary YAML
parameters: defining `app.port` does not configure the server automatically.
Pass that value deliberately as a CLI default if you want it to. Use one owner
for each setting rather than repeating defaults in several modules. Required
production secrets should fail rather than fall back: never give a secret a
`:-` default (see [Secrets](#secrets)). See
[Deployment](37-deployment.md#configuration-and-secrets-in-production).

## The shape

Each section is optional:

| Section | Purpose |
|---------|---------|
| `imports` | Load other YAML files first, relative to the declaring file. |
| `parameters` | Flat string keys mapped to values, including lists and dictionaries. |
| `services` | Service IDs mapped to class/configuration entries or aliases. |
| `bindings` | Interface names mapped to registered service IDs. |
| Feature sections | `session`, `features`, `locks`, `broadcast` and more: each turns its feature on at startup; see [Feature sections](#feature-sections). |
| `httpClients` | Named outbound HTTP clients; see [Outbound HTTP clients](34a-http-client.md#configuring-clients-in-servicesyaml). |
| Hook sections | `auth`, `permissions`, `tenant`, `oidc`, `auth_flows` and more: each names an imported class that DI builds; see [Hook sections](#hook-sections). |
| `database` | The default and named database connections; see [Databases](#databases). |

Unknown top-level sections fail during configuration loading and name the
file and permitted sections. Put application-specific keys under `parameters`;
a misspelled feature section must not silently disable its configuration.

Start with `config/services.yaml`:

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

Read the automatically loaded values:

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

The dot is part of a key, not a nested path. Use
`gebweb.loadConfig(app, path)` for an additional or differently named file.
Load configuration during setup before resolving consumers, not on each
request. Reloading a file does not rebuild existing singleton services, and
registering an already-bound ID to a different class is an error.

## Parameters

Set a value in code with `gebweb.parameter(app, key, value)` and read it with
`gebweb.getParameter(app, key)`. The getter returns `any`, resolves markers
recursively through list/dictionary values and throws for an unknown key.
Marker-free containers can be shared by reference; treat configuration as
read-only after setup.

### Marker substitution

| Marker | Resolution |
|--------|------------|
| `%env(NAME)%` | Nonempty process environment string, else the content of the file `NAME_FILE` names; unset or empty throws. |
| `%env(NAME:-default)%` | The variable, or `default` when it is unset or empty. |
| `%env(int:NAME)%` | The variable as an `int`; `bool` and `decimal` work the same way. |
| `%env(int:NAME:-4)%` | A typed marker with a default; the default is converted too. |
| `%secret(name)%` | The secret, from the registered provider or the per-environment store; see [Secrets](#secrets). A missing secret throws, naming it. |
| `%other.key%` | Another parameter, recursively; unknown keys and cycles throw. |
| `%%` | Literal percent sign. |

An entire single marker preserves the referenced type, as `copied.port` does
above. Embedded markers compose text. `%env(NAME)%` gives a string; add `int`,
`bool` or `decimal` before the name to convert it. An `int` or `decimal` value
must parse completely, and a `bool` value must be `true` or `false` (in any
case), `1` or `0`. A value that does not convert throws, naming the variable
and the type. A typed marker that is the whole value keeps its type; inside
longer text it is converted back to text.

When `NAME` is unset or empty and `NAME_FILE` is set, the marker reads the
file `NAME_FILE` names, removes one trailing newline and applies the same
conversion, so a secret mounted as a file (Docker or Kubernetes secrets) needs
no wrapper script. A file that cannot be read throws, naming the variable and
the path but not the content. `NAME` itself wins when it is set, and the
`:-` default applies only when both give nothing. The `*_URL` overrides such as
`DATABASE_URL`, `REDIS_URL` and `MAILER_URL` accept a `_FILE` variable the
same way.

Markers in `parameters` resolve each time the parameter is read, not when the
file loads. A parameter with an unset `%env()%` variable or a missing
`%secret()%` therefore fails on its first read, which for a constructor
`@Param` is when the container first builds that service, not necessarily at
startup. Markers in a feature section resolve when the section applies at
startup, so a missing value there stops the app from starting. Run
`gebweb doctor` to list unset parameter references before deploying.

Any value written literally in `config/` is embedded in a `gebweb build`
binary and can be read back out of it. Keep credentials in the environment or
the secrets store and refer to them with markers; `gebweb build` and
`gebweb doctor` warn about literal values under secret-like keys.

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

Constructor `@Param` uses the same resolver:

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

### Environment files

`gebweb.app()` loads environment files from the working directory before it
reads `config/services.yaml`: `.env.local`, then `.env`. A file never replaces
a variable the process already has, even an empty one, so the real
environment wins, then `.env.local`, then `.env`. Missing files are skipped; a
file that cannot be read fails with its path. A line that is not blank, a `#`
comment or `KEY=VALUE` (optionally prefixed with `export `) also fails, naming
the file and the line without echoing the line's text:
`gebweb: cannot load environment file .env.local: dotenv: .env.local: line 3: expected KEY=VALUE`.
Calling `gebweb.app()` again changes nothing, because every variable is
already set.

<!-- doctest:file .env.local -->
```text
APP_GREETING=hello from .env.local
```

<!-- doctest:file .env -->
```text
APP_GREETING=hello from .env
APP_WORKERS=8
CSRF_SECRET=example-only-csrf-secret-0123456789abcdef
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

The environment name is chosen in this order: the `--dev` argument, the real
`GEBWEB_ENV`, otherwise `prod`. A `.env` file cannot choose it: a `GEBWEB_ENV`
line in any environment file is ignored, and the app says so once on stderr,
so a stray file cannot turn a production server into a development one.
`gebweb.app()` sees `--dev` among the process arguments and sets
`GEBWEB_ENV=dev` before it loads YAML, so the `services_dev.yaml` overlay
applies; `gebweb.cli` still validates every argument. When the process runs
with `GEBWEB_ENV=test`, `.env.test` is loaded instead of `.env.local`, so a
developer's local settings do not leak into tests.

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

Keep `.env` files a local convenience; do not ship them in a release or
commit credentials. Production settings belong in the real environment or a
secrets provider. When the environment is `prod` and any environment file was
loaded, the app logs one line on stderr naming the files, never their values:

```text
gebweb: the prod environment loaded .env; production should use the real environment
```

## Services entries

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

### Args values

A top-level argument string beginning with `@` resolves a service ID. Other
values use parameter-marker resolution, including markers within collections:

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

Argument keys must match constructor parameter names. An `@service` reference
nested inside a list or dictionary is not recursively resolved as a service;
that recursion applies to percent markers. Primitive parameters without an
override normally need `@Param` or a default; DI does not invent their values.

## Bindings

The `Delivery` binding selects `delivery.email` for the interface-typed
constructor parameter above. A binding may use `"@id"` or `"id"`; its target
must exist and implement the named interface. Inherited class interfaces
count. Use names matching the loaded declaration/constructor metadata, not an
unrelated interface with the same short name.

With one registered implementation, DI can select it at first resolution.
With several and no binding, configuration/discovery conflict detection throws;
choose the implementation before resolving consumers. Resolution prefers an
explicit interface instance (for example from `useLlm`), then an explicit
binding, then the sole implementation.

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

A transient service is fresh on each resolution, not automatically once per
HTTP request. A singleton holding a transient dependency still holds that
particular instance. Controllers and shared services can serve concurrent
requests; use request scope or concurrency-safe state rather than the mutable
counter used only for this single-threaded demonstration.

## Per-environment overlays

`currentEnv()` normalizes the environment for framework behavior. Overlay
filenames use the trimmed, lower-cased `GEBWEB_ENV` value without the
`development` and `production` aliases, so an existing
`services_development.yaml` still loads. Unset or blank uses `prod`:

| `GEBWEB_ENV` | `currentEnv()` | Overlay for `services.yaml` |
|--------------|----------------|-------------------------------|
| Unset / blank | `prod` | `services_prod.yaml` |
| `dev`, `DEV`, `Dev` | `dev` | `services_dev.yaml` |
| `development`, `DEVELOPMENT` | `dev` | `services_development.yaml` |
| `production` | `prod` | `services_production.yaml` |

Exactly one overlay loads. With both `services_dev.yaml` and
`services_development.yaml` present, `GEBWEB_ENV=dev` reads only the first and
`GEBWEB_ENV=development` only the second. Use consistent short lowercase
names in deployments. This example uses an
isolated base file so it does not change the earlier service registrations:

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

## Imports

Imports are processed in order, followed by the importing file's own values,
then its sibling environment overlay. Later values take precedence when merged.
A required missing import or an import cycle throws; `optional` only permits
a missing file, not malformed contents.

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

## Embedded configuration in a built binary

A built binary often runs where there is no `config/` directory, such as
`/srv` or a distroless image. When the binary embeds `config/`, the loader
falls back to the embedded copy, so the app keeps its configuration in any
working directory. Each file is resolved on its own: the base file, every
import and the environment overlay are read from the working directory when
that file exists there, and from the embedded copy otherwise.

| Working directory | Embedded | File read |
|-------------------|----------|-----------|
| `config/services.yaml` | - | the working-directory file |
| - | `config/services.yaml` | the embedded file |
| `config/services.yaml` | `config/services.yaml` | the working-directory file |
| - | - | none; `gebweb.app()` loads no configuration |

The same rule applies to `services_<env>.yaml` and to each import, so a
deployment can override a single file. A `config/services_prod.yaml` in the
working directory replaces the embedded overlay but still merges onto the
embedded `services.yaml`. Absolute paths given to `loadConfig` never fall
back. `%env()%` and `%secret()%` markers resolve at run time, as they do for
files on disk. Errors name an embedded file as
`embedded config/services.yaml`.

`gebweb build` embeds `config/` automatically, like `templates/` and
`public/`. With a plain `geblang build`, list the files under `resources:` in
`geblang.yaml`:

```yaml
resources:
  - config/*.yaml
  - templates
```

Per-environment secret files, `config/secrets/<env>/NAME.enc`, follow the same
per-file rule, so a binary built with them resolves `%secret()%` from any
directory once it has the key. Keys are never read from the embedded copy,
and the legacy vault is not either. The `file` and `keyFile` of the `secrets`
section, the `config/secrets.enc` and `config/secrets.key` defaults, and
`config/secrets/<env>.key` resolve against the working directory only; supply
them on the deploy host, or the key through `GEBWEB_SECRETS_KEY`.
`gebweb build` leaves those files out of the binary and prints each one, and
refuses to build when a `resources:` entry would include one. `geblang build`
embeds whatever `resources:` lists, so with it list `config/*.yaml` rather
than `config` when the directory holds a key.

## Secrets

A `%secret(NAME)%` marker resolves, in this order:

1. the environment variable `NAME`, or the file `NAME_FILE` names (as for
   `%env()%`);
2. `config/secrets/<env>/NAME.enc`, for the current environment only;
3. the legacy vault, `config/secrets.enc`, when it exists;
4. otherwise an error naming `NAME` and the places it looked, never a value.

`<env>` is the lower-cased `GEBWEB_ENV`, or `prod` when it is unset: the same
name the `services_<env>.yaml` overlay uses. There is no fallback across
environments, so production never reads a development secret. This order is
the default store, used when no provider is registered. A `secrets` section
keeps it and points the last step at its own `file` and `keyFile`; a provider
registered with `useSecrets(app, provider)` replaces it. A section with
`enabled: false` turns secrets off, and a marker then throws.

Merely loading a parameter containing `%secret(name)%` does not read the
secret. Each secret is decrypted on its first use and cached for the process
in a synchronized store, so concurrent first reads are safe.

### The per-environment store

Each secret is one file, `config/secrets/<env>/NAME.enc`, holding one line of
base64: a 12-byte nonce followed by the AES-256-GCM ciphertext and tag. The
secret's name is bound in as additional data, so a renamed or swapped file
fails to decrypt instead of supplying another secret's value. A name uses
letters, digits, `_`, `.` and `-`; a name with a path separator never reaches
the file system. Commit the `.enc` files.

Each environment has its own 32-byte key. The app reads it, base64-encoded,
from `GEBWEB_SECRETS_KEY` when that is set, otherwise from the untracked file
`config/secrets/<env>.key`. Create and fill the store with the CLI:

```sh
gebweb secrets init --env prod
gebweb secrets set MAIL_TOKEN --stdin --env prod < mail-token.txt
```

This round trip builds a store in a temporary directory with a fresh key, so
no real secret is involved. It shows the environment variable winning over
the file, and the missing secret failing without any value in the message:

<!-- doctest:code-config the store and key are created at run time -->
<!-- doctest:run -->
```gb
import bytes;
import gebweb;
import io;
import path;
import secrets;
import sys;

let root = io.tempDir("manual-secrets-");
try {
    let key = secrets.randomBytes(32);
    io.mkdir(path.join(root, "prod"), 0o755);
    io.writeText(path.join(root, "prod.key"), bytes.toBase64(key));
    io.writeText(
        path.join(root, "prod", "MAIL_TOKEN.enc"),
        gebweb.encryptSecretValue("MAIL_TOKEN", "example-only-value", key)
    );
    sys.setenv("GEBWEB_ENV", "prod");
    let app = gebweb.app([], {"docs": false, "env": false});
    gebweb.useSecrets(app, gebweb.environmentSecrets(root));
    gebweb.parameter(app, "mail.token", "%secret(MAIL_TOKEN)%");
    gebweb.parameter(app, "missing", "%secret(NOT_STORED)%");
    io.println(gebweb.getParameter(app, "mail.token") == "example-only-value");
    sys.setenv("MAIL_TOKEN", "from-the-environment");
    io.println(gebweb.getParameter(app, "mail.token"));
    try {
        gebweb.getParameter(app, "missing");
    } catch (RuntimeError e) {
        io.println(e.message.startsWith("gebweb secrets: secret 'NOT_STORED' not found"));
    }
} finally {
    io.remove(root);
}
```

```text
true
from-the-environment
true
```

`gebweb.environmentSecrets(root = "config/secrets")` returns this store as a
`SecretsProvider`; `gebweb.encryptSecretValue(name, value, key)` writes one
file body. `gebweb migrate` resolves `%secret()%` in database URLs through the
same order, using the default paths.

### Rules for secrets

- Never give a secret a `:-` default. `%env(CSRF_SECRET:-something)%` starts
  the app with a value anyone can read in your repository; without the default
  a missing secret fails instead. `gebweb doctor` warns about such defaults.
- Never write a secret literally in `config/`: `gebweb build` embeds the
  directory, and the value can be extracted from the binary.
- Keep every key file out of git, images and release bundles. Inject
  `GEBWEB_SECRETS_KEY` in production; see
  [Deployment](37-deployment.md#configuration-and-secrets-in-production).

### The legacy vault

The `secrets` section (see [Secrets and logging](#secrets-and-logging)) names
the single encrypted vault that the last step reads, `config/secrets.enc` by
default. It holds every secret as one AES-256-GCM-encrypted JSON object. The
vault is decrypted on first read and cached. A provider can also be registered
in code with `useSecrets`, which replaces the section; this round trip does so
because it creates a temporary vault and a fresh key at run time. No actual
secret or key is printed:

<!-- doctest:code-config the vault and key are created at run time -->
<!-- doctest:run -->
```gb
import gebweb;
import gebweb.secretstore as secretstore;
import io;
import path;
import secrets;

let directory = io.tempDir("manual-vault-");
try {
    let key = secrets.randomBytes(32);
    string file = path.join(directory, "secrets.enc");
    io.writeText(file, gebweb.encryptSecrets({"mail.token": "example-only-value"}, key));
    let provider = secretstore.EncryptedFileSecretsProvider(file, key);
    let app = gebweb.app([], {"docs": false});
    gebweb.parameter(app, "mail.token", "%secret(mail.token)%");
    gebweb.useSecrets(app, provider);
    io.println(provider.hasSecret("mail.token"));
    io.println(gebweb.getParameter(app, "mail.token") == "example-only-value");
    io.println(provider.hasSecret("missing"));
} finally {
    io.remove(directory);
}
```

```text
true
true
false
```

The convenience `gebweb.encryptedFileSecrets(path = "config/secrets.enc")`
loads a base64 key from nonempty `GEBWEB_SECRETS_KEY`, otherwise from
`config/secrets.key`. The key must decode to 32 bytes. The custom vault path
does not change the default key path. The factory reads the key immediately;
the encrypted file is decrypted on first access. There is no automatic vault
refresh; recreate the provider/application when rotating it.

Custom providers implement `getSecret(string name): string` and
`hasSecret(string name): bool`. Throw when a requested secret is missing. Keep
provider access bounded and safe for shared use across requests.

### `gebweb secrets` CLI

Run these commands from the project root. With `--env`, or once
`config/secrets/` exists, they manage the per-environment store; otherwise the
legacy vault. See [`gebweb secrets`](15-cli.md) for every option.

```sh
gebweb secrets init                      # legacy vault
gebweb secrets set mail.token --stdin < mail-token.txt
gebweb secrets list
gebweb secrets get mail.token
gebweb secrets rm mail.token
gebweb secrets edit
gebweb secrets init --key-file private/vault.key --file config/vault.enc
```

| Command / option | Behavior |
|------------------|----------|
| `init` | Generate a key (and an empty vault); refuse overwrites unless `--force`; add the key to `.gitignore`, creating it when the project has none. |
| `set name value` | Add or replace a value and re-encrypt. `--stdin` reads the value from standard input. |
| `get name` | Print the plaintext value; avoid logs/history captures. |
| `list` | Print sorted secret names. |
| `rm name` | Delete a secret. |
| `edit` | Legacy vault: open JSON in `$VISUAL`, then `$EDITOR`; re-encrypt valid saved JSON. |
| `--env ENV` | Use the per-environment store for `ENV`. |
| `--key-file PATH` | Alternate legacy key file; a nonempty `GEBWEB_SECRETS_KEY` still takes precedence. |
| `--file PATH` | Alternate legacy vault file. |

`init` creates key files with mode `0600`. `edit` uses a temporary plaintext
file with mode `0600` in a private directory with mode `0700`, both removed
when the command finishes, fails or is stopped with `SIGINT` or `SIGTERM`. A value given to
`set` on the command line can enter shell history and process listings; use
`--stdin` for real credentials. Keep keys out of source control and deployment
bundles. Store the encrypted files separately from their keys and arrange
production key injection explicitly.

The legacy vault's wire format is base64-encoded `12-byte nonce || ciphertext`
(including the authentication tag), wrapped at 80 columns between
`-----BEGIN GEBWEB SECRETS-----` and `-----END GEBWEB SECRETS-----`.

## Typed configuration binding

`bindConfig` builds and validates a configuration object at startup. Nonempty
environment values win over same-named parameter fields. Absent optional fields
retain their class initializer, normally null. Required fields must resolve even
if a class declares a default.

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

Call binding once during setup and pass the resulting configuration to services.
It does not register the object in DI automatically. Resolve any marker-bearing
parameter explicitly with `getParameter` before using it as a typed field.

## Databases

The `database` section builds the app's connections, so an app needs no
connection code. `url` and the pool and SQLite options (`maxOpenConns`,
`maxIdleConns`, `connMaxLifetimeMs`, `connMaxIdleTimeMs`, `busyTimeoutMs`,
`wal`, `synchronous`, `foreignKeys`, `cacheSizeKb`, `mmapSizeMb`,
`tempStoreMemory`, `txLock`) configure the default connection; `connections`
declares named ones with the same keys. The URL forms and options are those of
Geblang's `db.Connection`; an option key wins over the same option in the URL,
and the SQLite options apply to file databases only.

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:notes.db"
  foreignKeys: true
  connections:
    reports:
      url: "sqlite::memory:"
```

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

class NoteStore {
    db.Connection notes;
    db.Connection reports;

    func NoteStore(db.Connection notes, @Connection("reports") db.Connection reports) {
        this.notes = notes;
        this.reports = reports;
    }
}

class NotesController {
    NoteStore store;

    func NotesController(NoteStore store) {
        this.store = store;
    }

    @Get("/notes/count")
    func count(): dict<string, any> {
        let row = this.store.notes.queryOne("SELECT count(*) AS n FROM notes") as dict<string, any>;
        return {"notes": row["n"]};
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let notes = gebweb.connection(app);
notes.exec("CREATE TABLE IF NOT EXISTS notes (body TEXT)");
notes.exec("DELETE FROM notes");
notes.exec("INSERT INTO notes (body) VALUES ('first')");
let client = gebweb.TestClient(app);
io.println(client.get("/notes/count").text());
io.println(notes.queryOne("PRAGMA foreign_keys"));
io.println(gebweb.connection(app, "reports") is notes);
```

```text
{"notes":1}
{"foreign_keys": 1}
false
```

The default connection injects as `db.Connection` (and `gebweb.Database`,
repositories and transactions use it); a named one injects into a constructor
parameter marked `@Connection("name")`, whose type must be `db.Connection`, or
comes from `gebweb.connection(app, name)`. An unknown name is an error listing
the declared connections. Features that need a database (`useJobs`,
`useScheduler`, `authFlows`, `useTransactions`, and the `database` drivers of
the session, feature-flag and lock stores) use the default connection, or a
named one given as their `connection` option; see
[Background jobs](18-background-jobs.md#queue-configuration).

Environment variables win over the file: `DATABASE_URL` replaces the default
connection's `url`, and `DATABASE_<NAME>_URL` a named one's, with the name
upper-cased and `-` and `.` turned into `_` (`reports-db` reads
`DATABASE_REPORTS_DB_URL`). A named connection must still be declared, but
`reports: {}` is enough when its URL comes from the environment. The framework
creates connections only when the `database` section exists: an empty
`database: {}` with `DATABASE_URL` set is enough, but `DATABASE_URL` without
the section opens nothing. A declared connection with no URL anywhere fails at startup,
naming the variable to set. For a URL without a scheme, `DB_DRIVER` names the
driver (`sqlite`, `postgres` or `postgresql`, `mysql`).

Connections open lazily, but the startup phase of `gebweb.cli`, `serve`,
`listen`, `TestClient` and the worker entry points opens every one of them, so
a wrong URL or an unreachable server fails before the app serves. A failure
shuts the app down, closing what had opened, and rethrows with the
connection's name and its URL, with the password masked as `xxxxx`
(`gebweb: database connection 'default' (postgres://app:xxxxx@db/app) failed
to open: ...`). The framework closes the connections it built during
`gebweb.shutdown`, after the shutdown hooks, in reverse opening order. Printing routes and exporting the entity
schema open nothing.

Code wins over configuration: when the app registers `db.Connection` itself
(`registerInstance`, `register` or `registerPerRequest`), the configured
default is never opened, and the registered connection stays the caller's to
close. A `services` entry for `db.Connection` together with a `database`
section is an error, because either could build it. `gebweb doctor` warns
when a code registration replaces a configured default connection.

Tests can replace URLs without touching the environment:

<!-- doctest:fragment context=script -->
```gb
let app = gebweb.app([], {
    "connections": {"default": "sqlite::memory:", "reports": "sqlite::memory:"},
});
```

The keys of a connections option must be declared connections; the option
wins over the environment and the file. `gebweb migrate` and
`gebweb worker dlq` read the same section; see [Migrations](17-migrations.md).

## Feature sections

A feature section turns its feature on when the app starts, as calling its
`use*` function with the section's keys would. The section name is the
function name without `use`, in lower camel case, and its keys are that
function's options:

| Section | Same as | Keys |
|---------|---------|------|
| `session` | `useSession(app)` | see [Session stores](24a-session-stores.md#choosing-the-store-in-configuration); the store injects as `web.session.SessionStore` |
| `features` | `useFeatures(app)` | see [Feature flags](31a-feature-flags.md#stores-and-caching) |
| `locks` | `useLocks(app)` | see [Distributed locks](18a-distributed-locks.md#configuration) |
| `bans` | `useBans(app)` | `driver` (`memory` or `redis`), `syncSeconds`, and for redis `prefix` and the client keys; see [Manage bans](27a-waf.md#manage-bans) |
| `broadcast` | `useBroadcast(app)` | see [WebSockets and SSE](11-websockets-and-sse.md#configuring-the-shared-hub) |
| `jobs` | `useJobs(app)` | see [Background jobs](18-background-jobs.md#configuration) |
| `scheduler` | `useScheduler(app)` | see [Background jobs](18-background-jobs.md#configuration) |
| `events` | `useEvents(app)` | none; see [Events](19-events.md#configuration) |
| `transactions` | `useTransactions(app)` | see [Transactions](06c-transactions.md#configuration) |
| `security` | `useSecurity(app)` | on without the section; see [Security](27-security.md#configuration) |
| `requestContext` | `useRequestContext(app)` | none; see [Middleware](09-middleware.md#configuration) |
| `server` | read by `gebweb.cli`, `serve` and `listen`; `autoOptions` by the dispatcher | `autoOptions` (see [Routing](02-routing.md#options)), `trustedProxies`, `maxConcurrent`, `queueSize`, `onOverload`, `maxConnections`, `maxStreams`, `maxBodyValues`, the read, write and WebSocket timeouts, `webSocketAllowedOrigins`; code options override per key; see [Deployment](37-deployment.md#options-and-precedence) |
| `cors` | `useCors(app)` | `origin` (string or list), `methods`, `headers`, `credentials`, `maxAge`; see [CORS](09-middleware.md#cors) |
| `rateLimit` | `useRateLimit(app)` | `perSecond`, `burst`, `message`, `driver` (`memory` or `redis`), for redis `client`, `prefix`, `failOpen`, and `hooks`; see [Rate limiting](09-middleware.md#rate-limiting) |
| `abuseGuard` | `useAbuseGuard(app)` | the `abuseGuard` options, `blocklist: true` and `hooks`; see [WAF](27a-waf.md#configuration) |
| `waf` | `useWaf(app)` | the `waf` options, `blocklist: true`, `checks` and `hooks`; see [WAF](27a-waf.md#configuration) |
| `admissionControl` | `useAdmissionControl(app, opts)` | `maxConcurrent` |
| `maxBodyBytes` | `useMaxBodyBytes(app, maxBytes)` | `maxBytes` (required) |
| `mcp` | `useMcp(app, provider, opts)` | `provider` (required, an imported class implementing `McpProvider`), `path`, `auth`, `roles`, `allowedHosts`, `allowedOrigins`, `sessionTtlMs`, `maxSessions`, `resourceMetadata`; see [MCP servers](28a-mcp.md#configuration) |
| `etag` | `useEtag(app)` | `minBytes`, `maxBytes`, `weak` |
| `serverTiming` | `useServerTiming(app)` | none |
| `i18n` | `useI18n(app)` | see [Internationalisation](30-i18n.md#configuration) |
| `health` | `useHealth(app, [])` | `livenessPath`, `readinessPath`, `checks` (see [Hook sections](#hook-sections)); see [Health checks](32-health-checks.md#configuration) |
| `metrics` | `useMetrics(app)` | `path`, `token`, `allowIps` |
| `ops` | `useOps(app)` | the keys of `health` and `metrics` |
| `views` | `useViews(app)` | `dir`, `reload`; see [Views](04a-views.md#configuration) |
| `staticAssets` | `useStaticAssets(app, dir, opts)` | `dir` (required) and the options; see [Assets](26-assets.md#configuration) |
| `csrf` | `useCsrf(app)` | see [CSRF](23-csrf.md#configuration) |
| `profiler` | `useProfiler(app)` | `bar`, `keep`, `allowIps`, `token`, `mask`; `enabled: true` turns it on outside dev and stops the app in prod; see [Profiler](36-profiler-bar.md#configuration) |
| `jwks` | `useJwks(app, keys, opts)` | `keys` (required), `path` |
| `signedUrls` | `useSignedUrls(app)` | `keys`, `publicBaseUrl`; see [Signed URLs](27b-signed-urls.md#configuration) |
| `webhooks` | `useWebhooks(app)` | see [Webhooks](34-webhooks.md#configuration) |

The endpoint sections (`health`, `ops`, `metrics`, `jwks`) mount their routes
when the file loads, so `gebweb routes`, the route table and the OpenAPI
document list them without starting the app. The other sections start in
dependency order: stores (`session`, `features`, `locks`, `bans`), then
infrastructure (`jobs`, `scheduler`, `events`, `broadcast`, `transactions`),
the request pipeline (`security`, `cors`, `abuseGuard`, `rateLimit`, `waf`, `requestContext`, `admissionControl`,
`maxBodyBytes`, `etag`, `serverTiming`, `i18n`, `tenant`), views (`views`,
`staticAssets`, `csrf`, `profiler`), auth (`auth_flows`, `auth`,
`permissions`, `userScope`, `roleExtractor`, `securitySchemes`, `oidc`,
`signedUrls`, `docsAuth`) and `webhooks`.
Controllers are built last.

This application turns on feature flags, CSRF protection, security headers,
request ids and the metrics endpoint from configuration alone. `CSRF_SECRET`
comes from the environment; here the `.env` file from
[Environment files](#environment-files) supplies an example value:

<!-- doctest:file config/services.yaml -->
```yaml
features:
  flags:
    beta: true
csrf:
  secret: "%env(CSRF_SECRET)%"
security:
  frameOptions: SAMEORIGIN
requestContext: {}
metrics:
  allowIps: [127.0.0.1]
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NotesController {
    @Get("/beta")
    @Feature("beta")
    func beta(): dict<string, any> {
        return {"beta": true};
    }

    @Post("/notes")
    func create(dict<string, any> body): dict<string, any> {
        return body;
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let client = gebweb.TestClient(app);
let page = client.get("/beta");
io.println(page.status);
io.println(page.headers["X-Frame-Options"]);
io.println(page.headers.contains("X-Request-Id"));
io.println(client.post("/notes", {"text": "hi"}).status);
io.println(client.get("/metrics").status);
```

```text
200
SAMEORIGIN
true
403
200
```

- A section that is present, even empty (`features: {}`), enables its feature;
  `enabled: false` leaves it off. The environment overlay can switch a section
  either way, and `enabled` takes markers such as
  `"%env(bool:FLAGS_ON:-false)%"`.
- A section that `enabled` turns off is not resolved: `%env()%` and other
  markers in its other keys are left alone, so they can name environment
  variables that are not set. Key names and value types are still checked when
  the file loads. Once the section is turned on, startup fails on the first
  variable that is not set.
- Keys are checked when the file loads: an unknown key or a value of the
  wrong type fails, naming the file, the section and the key.
- Code wins, wholesale: a `use*` call given options or a backend (a store, a
  connection) uses only those and the section is ignored. A bare call
  (`gebweb.useFeatures(app)`) reads the section at once, even one with
  `enabled: false`, and the startup phase then leaves the feature alone.
  `gebweb doctor` warns about each section that code overrides this way
  (see [CLI](15-cli.md)).
- Options that only code can supply (callables such as `onOverload`, or
  probe instances) have no key; pass them in a `use*` call instead.
- A feature used before startup applies its section on that first use, once,
  even from concurrent tasks: `registerJobHandlers` and `enqueue` (`jobs`),
  `publish` (`events`), `flags` (`features`), `locks`, `bans`, `gebweb.view` and a
  template `Mailable` (`views`), `gebweb.t` (`i18n`), `subscribeWebhook` and
  `dispatchWebhook` (`webhooks`), `signedUrl` (`signedUrls`, else `csrf`),
  `broadcastHub` (`broadcast`), `database` (`transactions`), `authenticate`
  (`auth`) and `sessionStore` (`session`).
- Sections apply in a fixed order, dependencies first, during the startup
  phase of `gebweb.cli`, `serve`, `listen`, `TestClient` and the worker entry
  points.
- A later `use*` call for an endpoint section replaces the routes the section
  mounted: a path it no longer serves answers 404 and leaves the route table,
  and no route is listed twice.

### Middleware order

Framework middleware runs at a fixed priority, whether a section or a `use*`
call in code installs it. Higher runs earlier in the request phase and later
in the response phase. Application middleware registered without a priority
is `0`, so it runs inside all of them:

| Priority | Request phase | Response phase |
|----------|---------------|----------------|
| | `admissionControl` sheds load | |
| | `maxBodyBytes` rejects large bodies; `staticAssets` serves files | |
| 1100 | `requestContext` assigns the request id | `requestContext` adds `X-Request-Id` (last) |
| 1000 | `serverTiming` starts timing | `serverTiming` adds `Server-Timing` |
| 900 | `security` makes the CSP nonce visible | |
| 850 | `cors` answers preflights | `cors` adds the CORS headers |
| 800 | `abuseGuard` refuses banned clients and probes | |
| 700 | `rateLimit` answers 429 when the bucket is empty | |
| 600 | `waf` inspects the request | |
| 500 | | `etag` adds `ETag` or answers 304 |
| 400 | | `session` clears flash and form state |
| 300 | `i18n` picks the locale | |
| 200 | `tenant` resolves the tenant | |
| 0 | application middleware | application middleware |

The `security` headers are added after the whole response phase, whatever
the priority. The `profiler` wraps the whole dispatch, outside every row, and
times each middleware.

The first two rows run in the dispatcher before any middleware. The response
phase runs from priority 0 back up to 1100, so every section header lands on
the final response and the ETag covers the body the application middleware
produced. CSRF checks run at the route, after all middleware.

A section's `priority` key moves its middleware, and application middleware
can take any priority, including one between two framework entries; see
[Order and priority](09-middleware.md#order-and-priority).

`httpClients` and `database` are not feature sections: `httpClients`
registers named clients when the file loads, and `database` is described
above.

## Hook sections

A hook section configures a feature whose setup is application code. It
names a class instead of a value, and the class implements one of the
framework interfaces below. The class must be loaded through the import
graph, as for `services` entries: import its module before the app is built.
A name that resolves to no class, or to a class that does not implement the
interface (directly, through a parent class or through an interface that
extends it), fails when the file loads, naming the section and the key.

DI builds each class at startup, after the connections and stores, so its
constructor can take a `db.Connection`, a `@Connection("name")` connection,
a repository, `@Param` values or any registered service, as a controller's
can. A constructor DI cannot satisfy fails startup, naming the key.

| Section | Key | Interface | Method |
|---------|-----|-----------|--------|
| `auth` | `user` | the user class | - |
| `auth` | `authenticators` | `Authenticator` | `name(): string`, `authenticate(Request request): AuthResult` |
| `auth` | `apiKey.resolver` | `ApiKeyResolver` | `findByKey(string key): ?any` |
| `auth` | `session.loader` | `SessionUserLoader` | `load(dict<string, any> session): ?any` |
| `auth` | `jwt.resolver` | `JwtUserResolver` | `fromClaims(dict<string, any> claims): ?any` |
| `permissions` | `extractor` | `PermissionExtractor` | `permissions(any user): list<string>` |
| `roleExtractor` | `extractor` | `RoleExtractor` | `roles(any user): list<string>` |
| `userScope` | `extractor` | `UserScopeExtractor` | `scope(any user): ?string` |
| `tenant` | `resolver` | `TenantResolver` | `resolve(Request request): ?Tenant` |
| `docsAuth` | `guard` | `DocsGuard` | `deny(Request request): ?dict<string, any>` (null lets the request through) |
| `oidc` | `userResolver` | `OidcUserResolver` | `resolve(dict<string, any> claims, OidcProvider provider): ?dict<string, any>` |
| `auth_flows` | `provider` | `UserProvider` | see [Account flows](40a-account-flows.md#connect-your-user-store) |
| `health` | `checks` | a list of classes with `@HealthCheck` methods | - |
| `waf` | `checks` | a map of check name to `WafCheck` class | `check(Request request): any` (null passes) |
| `waf` | `hooks.onBlock` | `WafMatchHook` | `onMatch(Request request, dict<string, any> hit): void` |
| `waf`, `abuseGuard`, `rateLimit` | `hooks.keyFn` | `ClientKey` | `key(Request request): string` |
| `abuseGuard` | `hooks.onBan` | `BanHook` | `onBan(string key): void` |

The interfaces are on `gebweb` (`gebweb.ApiKeyResolver`, ...). Each mirrors
the callable the matching `use*` call takes, and that call also accepts an
instance: `gebweb.usePermissions(app, Grants())` is the same as passing the
extractor function. The sections and their equivalent calls:

| Section | Same as | Other keys |
|---------|---------|------------|
| `auth` | `useAuth(app, user, authenticators)` | `challenge`, `defaultScheme`, `loginPath`, `rateLimit`; see [Authentication](40-authentication.md#configuration) |
| `permissions` | `usePermissions(app, extractor)` | |
| `roleExtractor` | `useRoleExtractor(app, extractor)` | |
| `userScope` | `useUserScope(app, extractor)` | |
| `tenant` | `useTenant(app, resolver, opts)` | `required`; see [Multi-tenancy](31-multi-tenancy.md#configuration) |
| `docsAuth` | `useDocsAuth(app, guard)` | |
| `oidc` | `useOidc(app, opts)` | see [OIDC](33-oidc.md#configuration) |
| `auth_flows` | `authFlows(app, provider, opts)` and `useAuthFlows(app)`; a code `authFlows(app, provider, opts)` call ignores the whole section | see [Account flows](40a-account-flows.md#configuration) |
| `health` | `useHealth(app, checks)` | `livenessPath`, `readinessPath` |
| `securitySchemes` | `useSecurityScheme(app, name, definition, default)` | see [OpenAPI](13-openapi.md#configuration) |

This application configures authentication, permissions and a readiness
check without any setup code. The hook classes live in their own module:

<!-- doctest:file members.gb -->
```gb
module members;
import db;
import gebweb;

export class Member {
    string id;
    list<string> grants;

    func Member(string id, list<string> grants) {
        this.id = id;
        this.grants = grants;
    }
}

export class ApiKeys implements gebweb.ApiKeyResolver {
    db.Connection conn;

    func ApiKeys(db.Connection conn) {
        this.conn = conn;
    }

    func findByKey(string key): ?any {
        let row = this.conn.queryOne("SELECT id, grants FROM members WHERE api_key = ?", [key]);
        if (row == null) {
            return null;
        }
        let r = row as dict<string, any>;
        string grants = r["grants"] as string;
        return Member(r["id"] as string, grants.isEmpty() ? [] : grants.split(","));
    }
}

export class Grants implements gebweb.PermissionExtractor {
    func permissions(any user): list<string> {
        return (user as Member).grants;
    }
}

export class DatabaseCheck {
    db.Connection conn;

    func DatabaseCheck(db.Connection conn) {
        this.conn = conn;
    }

    @HealthCheck(name: "database", kind: "readiness")
    func database(): bool {
        return this.conn.queryOne("SELECT 1 AS ok") != null;
    }
}

export class Reports {
    @Get("/reports")
    @Auth
    @RequiresPermission("reports.read")
    func list(Member user): dict<string, any> {
        return {"for": user.id};
    }
}
```

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:members.db"
auth:
  user: Member
  apiKey:
    resolver: ApiKeys
permissions:
  extractor: Grants
health:
  checks: [DatabaseCheck]
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import members;

let app = gebweb.app([members.Reports], {"docs": false});
let client = gebweb.TestClient(app);
let conn = gebweb.connection(app);
conn.exec("CREATE TABLE IF NOT EXISTS members (id TEXT PRIMARY KEY, api_key TEXT, grants TEXT)");
conn.exec("DELETE FROM members");
conn.exec("INSERT INTO members VALUES ('ada', 'key-ada', 'reports.read'), ('lin', 'key-lin', '')");
io.println(client.get("/reports").status);
io.println(client.request("GET", "/reports", null, {"X-API-Key": "key-ada"}).json()["for"]);
io.println(client.request("GET", "/reports", null, {"X-API-Key": "key-lin"}).status);
io.println(client.get("/readyz").status);
```

```text
401
ada
403
200
```

- The rules of feature sections hold: a present section enables the
  feature, `enabled: false` leaves it off, keys are checked at load, and a
  `use*` call given a callable or an instance wins over the whole section.
  `useAuth`, `useAuthenticator`, `useApiKeyAuth` and `useSessionAuth` all
  replace the `auth` section.
- `permissions`, `roleExtractor` and `userScope` need an authenticator, from
  the `auth` section, the account flows or code; without one startup fails.
- Configured account flows (an `auth_flows` section or a `gebweb.authFlows`
  call) join the authentication: after the `auth` section's listed
  `authenticators` and before `apiKey`, `jwt` and `session`, so `auth` may
  name only `user`. With no `auth` section they authenticate alone: the
  `@Auth` and role gates work, but a handler receives the user as a typed
  parameter only once `auth` names its class. See
  [Account flows](40a-account-flows.md#configuration).
- The `health` routes mount when the file loads, the check classes are built
  at startup. The `oidc` callback routes and the `auth_flows` account routes
  also mount at load, from the provider names, so the route table lists them
  without starting the app.
- `useAuthenticator(app, user, callable)` stays code-only; to configure a
  custom scheme, implement `Authenticator` and list the class under
  `auth.authenticators`.

## Backend sections

Backend sections build the shared clients and backends the app needs. They
apply first at startup, in this order: `secrets` and `logger`, then the
connections (`database`, `redis`), then the stores and backends that use
them. Like feature sections, a section is checked when the file loads, a
present section is enough to enable it, `enabled: false` leaves it off, and
a `use*` call given a backend replaces it while a bare call reads it.

| Section | URL schemes | Environment | Keys |
|---------|-------------|-------------|------|
| `secrets` | | | `file` (`config/secrets.enc`), `keyFile` (`config/secrets.key`) |
| `logger` | | | `level` (`debug`, `info`, `warn`, `error`), `format` (`text`, `json`), `sinks`, or `driver` with one sink's keys (see [Logger sinks](#logger-sinks)) |
| `redis` | `redis://[:password@]host[:port][/db]`, `rediss://` (TLS) | `REDIS_URL`, `REDIS_<NAME>_URL` | `url`, `poolSize` (8), `tls`, `clients` |
| `cache` | | | `driver` (`memory`, `redis`), `ttl` (300), `capacity` (memory), `client` (redis) |
| `idempotency` | | | `driver` (`memory`, `redis`, `database`), `client` (redis), `connection`, `table` (`gebweb_idempotency`), `install` (`true`) (database) |
| `storage` | `file:DIR`, `s3://BUCKET?region=R&endpoint=E`, `memory:` | `STORAGE_URL` | `url` or `driver` (`file`, `s3`, `memory`); `dir`, `urlPrefix` (file); `bucket`, `region`, `endpoint`, `accessKey`, `secretKey`, `sessionToken`, `timeoutMs` (s3) |
| `mailer` | `smtp://user:pass@host:port?startTLS=&tls=&requireTLS=`, `smtps://`, `ses://REGION?endpoint=E`, `log:`, `memory:` | `MAILER_URL` | `url` or `driver` (`smtp`, `ses`, `log`, `memory`); `from`; `host`, `port`, `username`, `password`, `startTLS`, `tls`, `requireTLS` (smtp); `region`, `endpoint`, `accessKey`, `secretKey`, `sessionToken` (ses) |
| `messaging` | `amqp://user:pass@host:port/vhost`, `amqps://`, `stomp://user:pass@host:port`, `stomp+ssl://`, `kafka://B1,B2` | `MESSAGING_<NAME>_URL` | per handle: `url` or `driver` (`rabbitmq`, `stomp`, `kafka`, `sqs`, `sns`), `kind` (`queue`, `topic`); `queue`, `exchange`, `routingKey`, `durable` (rabbitmq); `virtualHost`, `destination`, `ackMode`, `tls` (stomp); `topic`, `groupId`, `autoCreateTopic` (kafka); `queueUrl`, `region`, `accessKey`, `secretKey`, `sessionToken` (sqs); `topicArn`, `region`, `accessKey`, `secretKey`, `sessionToken`, `queueUrl`, `endpoint` (sns) |
| `llm` | | | the options of `gebweb.llmClient`: `provider`, `apiKey`, `endpoint`, `apiVersion`, `organization`, `timeoutMs`, `region`, `accessKey`, `secretKey`, `sessionToken`, `controlEndpoint` |

A URL from the environment wins over the section's `url`. `<NAME>` is the
client name upper-cased with `-` and `.` as `_`. A section must be present
for its variable to apply: `redis: {}` with `REDIS_URL` set is enough. A URL
scheme the section does not support fails when the file loads and lists the
supported ones. Every error that shows a URL masks its password as `xxxxx`.
A literal `%` in a URL, as in a percent-escaped password, is written `%%`.

### Secrets and logging

The `secrets` section configures the default store of [Secrets](#secrets):
`file` and `keyFile` name the legacy vault it falls back to. `%secret(name)%`
markers in every other section and in `parameters` resolve through it,
whenever they are read, so no `useSecrets` call is needed. Without the section
the same store applies with the default paths. A `file` named here must exist
when a secret falls through to it. `gebweb.useSecrets(app, provider)` replaces
it.

```yaml
secrets:
  file: config/secrets.enc
csrf:
  secret: "%secret(csrf.key)%"
logger:
  level: warn
  format: json
```

The `logger` section configures the framework logger described in
[Deployment](37-deployment.md#logging): `level` is the lowest level written
and `format: json` writes one JSON object per line, as
`GEBWEB_LOG_FORMAT=json` does. Without `sinks` or `driver`, text lines go to
stdout with warnings and errors on stderr, and JSON lines go to stdout.
`gebweb.useLogger(app, logger)` replaces it.

### Logger sinks

`sinks` lists the logger's destinations; every entry goes to each sink
whose `level` admits it. A sink's `level` and `format` default to the
section's, and `level` to `debug` when neither sets it. A section with
`driver` instead of `sinks` is shorthand for one sink:
`logger: { driver: file, path: /var/log/myapp.log }`. `%env()%` and
`%secret()%` markers work in every key.

| Driver | Required | Optional |
|--------|----------|----------|
| `stdout`, `stderr` | | `format` (`text`, `json`) |
| `file` | `path` | `format` (`text`, `json`) |
| `syslog` | `address` (unless `network: local`) | `network` (`udp`, `tcp`, `local`; `udp`), `facility` (`user`), `app` (the app name) |
| `database` | | `connection` (`default`), `table` (`gebweb_logs`), `install` (`true`) |
| `s3` | `bucket`, `region` | `prefix`, `endpoint`, `accessKey`, `secretKey`, `sessionToken`, `timeoutMs` |
| `cloudwatch` | `region`, `group` | `stream` (the app name and host name), `createGroup` (`false`), `createStream` (`false`), `endpoint`, `accessKey`, `secretKey`, `sessionToken` |

Every sink also takes `level`. The `database`, `s3` and `cloudwatch` sinks
queue entries and take `batchSize` (100), `flushMs` (1000) and `bufferSize`
(10000); [Deployment](37-deployment.md#logging) describes delivery,
dropping and the stderr fallback.

A text line in a file starts with the time and level
(`2026-03-01T09:15:02.481Z WARN myapp: disk almost full`); on stdout and
stderr it is the app name and message. A JSON line has `level`, `message`,
`fields` and `time`. The section is checked when the file loads: an unknown
driver, a missing required key, a key that belongs to another driver or a
value of the wrong type names the sink, as in
`section logger of config/services.yaml, sinks[1]: the s3 driver needs bucket`.

<!-- doctest:file config/services.yaml -->
```yaml
logger:
  format: json
  sinks:
    - driver: file
      path: app.log
    - driver: file
      path: errors.log
      level: error
      format: text
```

<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import io;
import json;
import log;

export func main(list<string> args): int {
    let app = gebweb.app([]);
    log.info(gebweb.logger(app), "order placed", {"order": 42});
    log.error(gebweb.logger(app), "payment declined", {"order": 42});
    for (line in io.readText("app.log").trim().split("\n")) {
        let entry = json.parse(line as string) as dict<string, any>;
        io.println("app.log: ${entry["level"]} ${entry["message"]} ${entry["fields"]}");
    }
    string error = io.readText("errors.log").trim();
    io.println("errors.log: " + error.substring(error.indexOf(" ") + 1));
    return 0;
}
```

```text
app.log: info order placed {"order": 42}
app.log: error payment declined {"order": 42}
errors.log: ERROR gebweb: payment declined
```

The database sink creates its table on first delivery unless
`install: false`. Each row holds `logged_at` (RFC 3339 UTC with
milliseconds), `level`, `message`, `context` (the fields as JSON) and `app`;
an app that creates the table itself, for example in a migration, needs
those columns.

The `s3` and `cloudwatch` sinks take AWS credentials as the `storage`
section does: `accessKey` and `secretKey` (with an optional
`sessionToken`), or `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and
`AWS_SESSION_TOKEN` from the environment. The `s3` sink writes each batch
as one object of newline-delimited JSON records (`time`, `level`, `message`,
`context`, `app`) under
`prefix/YYYY/MM/DD/<time>-<id>-<n>.jsonl`. The `cloudwatch` sink sends
`PutLogEvents` calls, sorted by time and split to stay within the API's
limits of 10000 events, 1 MB and 24 hours per call; an event over 256 KB
is truncated. `createGroup` and `createStream` create the log group and
stream on first delivery and accept ones that already exist.

```yaml
logger:
  level: info
  sinks:
    - driver: stdout
    - driver: syslog
      network: udp
      address: "logs.internal:514"
      facility: local0
      level: warn
    - driver: s3
      bucket: acme-logs
      region: eu-west-1
      prefix: shop
    - driver: cloudwatch
      region: eu-west-1
      group: /acme/shop
      createStream: true
      accessKey: "%env(CW_ACCESS_KEY)%"
      secretKey: "%secret(cloudwatch.secret)%"
```

### Mail, storage, cache and idempotency

A backend with a URL takes `url`, or `driver` with that driver's keys, not
both. Keys a URL cannot carry (the mailer's `from`, a file store's
`urlPrefix`, AWS credentials, `timeoutMs`) sit beside it. A URL from
`MAILER_URL` or `STORAGE_URL` replaces the section's `url` or `driver`, and
the section's keys for the other driver are then ignored. SMTP credentials
are percent-decoded from the URL; `smtps://` means implicit TLS on port 465,
`smtp://` defaults to port 587.

`ses://` and `s3://` take no credentials in the URL. They read
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`, unless
the section sets `accessKey` and `secretKey` (and optionally
`sessionToken`), which then replace all three:

```yaml
storage:
  url: "s3://media?region=eu-west-1"
mailer:
  url: "ses://eu-west-1"
  from: "noreply@example.com"
  accessKey: "%secret(ses.key)%"
  secretKey: "%secret(ses.secret)%"
```

This application gets its mailer, its file storage and its response cache
from configuration alone:

<!-- doctest:file config/services.yaml -->
```yaml
mailer:
  url: "memory:"
  from: "noreply@example.com"
storage:
  url: "file:storage"
cache:
  ttl: 120
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import store;

const served = store.Store();

class NoteBody {
    string text;
}

class SavedMail extends gebweb.Mailable {
    func SavedMail() {
        parent();
        this.to = "ada@example.com";
    }

    func subject(): string {
        return "Note saved";
    }

    func html(): string {
        return "<p>Your note is safe.</p>";
    }
}

class NotesController {
    gebweb.GebwebApp app;

    func NotesController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Post("/notes/{name}")
    func save(string name, NoteBody body): dict<string, any> {
        gebweb.put(this.app, "notes/" + name, body.text);
        gebweb.send(this.app, SavedMail());
        return {"saved": name};
    }

    @Get("/stats")
    @Cache(ttl: 60)
    func stats(): dict<string, any> {
        return {"computed": served.incr("stats")};
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let client = gebweb.TestClient(app);
io.println(client.post("/notes/today.txt", {"text": "buy milk"}).status);
io.println(io.readText("storage/notes/today.txt"));
let mail = gebweb.mailer(app) as gebweb.MemoryMailer;
io.println(mail.sent[0]["subject"] + " from " + mail.sent[0]["from"]);
io.println(client.get("/stats").json()["computed"]);
io.println(client.get("/stats").json()["computed"]);
```

```text
200
buy milk
Note saved from noreply@example.com
1
1
```

The `cache` and `idempotency` sections choose a store by `driver`: `memory`
(the default) keeps entries in this process, `redis` shares them through a
[Redis client](#redis-clients), and the idempotency `database` driver keeps
records in a table on the default connection or `connection`. The `llm`
section takes the options of `gebweb.llmClient`; keep keys in the
environment or the secrets vault. A `bedrock` provider without `accessKey`
and `secretKey` reads the same three AWS variables as `ses://` and `s3://`:

```yaml
llm:
  provider: anthropic
  apiKey: "%secret(anthropic.key)%"
  timeoutMs: 60000
```

A bare call (`gebweb.useMailer(app)`, `useStorage`, `useCacheStore`,
`useIdempotencyStore`, `useLlm`) reads the section at once; given a
transport, backend, store or client it replaces the section. The first use of
`gebweb.mailer(app)`, `gebweb.send`, `gebweb.put` and the other storage
helpers, `gebweb.llm(app)` or `cacheInvalidate` before startup applies its
section.

### Redis clients

The `redis` section builds one connection pool per client: the default from
`url` and `poolSize`, and a named one for each entry of `clients`. Every
Redis-backed store (sessions, feature flags, locks, bans, the broadcast
backplane, the cache and the idempotency store) uses the default client unless its
section names another with `client`; a store's own `address` or `pool` keys
still take precedence. Clients connect when the app starts, so a wrong
address fails before serving, and close at shutdown after the shutdown hooks,
in reverse order of opening.

```yaml
redis:
  url: "redis://localhost:6379/0"
  poolSize: 16
  clients:
    locking:
      url: "redis://locks.internal:6379/0"   # REDIS_LOCKING_URL overrides
session:
  driver: redis
locks:
  driver: redis
  client: locking
```

`gebweb.redisClient(app, name = "default")` returns a client's pool, for
code such as `gebweb.redisRateLimit({"pool": gebweb.redisClient(app)})`. A
`client` value that starts with `@` is a service id; a bare name
is a client of the section first, then a service id.

A `rediss://` URL connects over TLS (default port 6379), verifying the server
against the system trust store. A client's `tls` key turns TLS on for a
`redis://` URL too, and as a mapping sets `caCerts` (PEM text, not a path),
`caCertsOnly`, `clientCert`, `clientKey` (mutual TLS), `serverName` and
`verify` (`false` only for testing). `tls: false` with a `rediss://` URL is an
error rather than a silent downgrade. A store that connects by `address`
(features, locks, the broadcast `redis` setting, sessions) takes the same
`tls` key beside it; with `client` or `pool`, TLS belongs to that client and a
`tls` key is an error.

```yaml
redis:
  url: "rediss://:%secret(redis.password)%@cache.internal:6380/0"
  tls:
    caCerts: "%env(REDIS_CA_PEM)%"
```

### Message broker handles

Each entry of the `messaging` section is a named broker handle, the name
that `@OnMessage` refers to. It is a queue unless `kind: topic`, and it is
what `gebweb.useMessageQueue` or `gebweb.useMessageTopic` registers from the
options of `messaging.connect` or `messaging.topic`. `MESSAGING_<NAME>_URL`
(the name upper-cased, `-` and `.` as `_`) replaces a handle's `url` or
`driver`. SQS and SNS take `driver` with their keys and read
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` unless
`accessKey` and `secretKey` (and optionally `sessionToken`) are set, which
then replace all three; SNS also takes `endpoint`. `stomp+ssl://` connects to
the broker over TLS (default port 61614); a STOMP handle's `tls` key takes the
same mapping as a Redis client's, or `true` to use TLS with a `stomp://` URL.
`enabled` is the section's switch, not a handle name: `enabled: false`
opens no handles, which lets an environment overlay turn the broker off.
Discovery then leaves `@OnMessage` handlers unregistered, logging their class
names at info level, so the app still starts; `gebweb.publishMessage` and
`gebweb.runMessageWorker` fail naming the switch. A handle registered in code
still works.

```yaml
messaging:
  orders:
    url: "amqp://app:%secret(amqp.password)%@rabbit:5672/"
    queue: orders
  audit:
    url: "kafka://kafka-1:9092,kafka-2:9092"
    topic: audit
    kind: topic
  jobs:
    driver: sqs
    queueUrl: "https://sqs.eu-west-1.amazonaws.com/123456789012/jobs"
    region: eu-west-1
```

Handles open when the app starts, so an unreachable broker fails before
serving, and close at shutdown in reverse order of opening. Registering any
handle in code replaces the whole section.

## Errors

| Symptom | Check |
|---------|-------|
| Unknown class during YAML loading | Import its module before building/loading configuration. |
| A hook class `does not implement` an interface | Implement the interface the section's key names; see [Hook sections](#hook-sections). |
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

## Reference

| API | Purpose |
|-----|---------|
| `loadConfig(app, path = "config/services.yaml")` | Load parameters/services/bindings and imports/overlay; returns the app. |
| `currentEnv()` | Normalized framework environment name. |
| `connection(app, name = "default")` | The default or a named configured `db.Connection`. |
| `sessionStore(app)` | The session store of the `session` section or `useSession`; also injected as `web.session.SessionStore`. |
| `parameter(app, key, value)` / `getParameter(app, key)` | Store a value / read with marker resolution. |
| `service(app, id)` / `hasService(app, id)` | Resolve a service / check registration. |
| `serviceIds(app)` | Registered service IDs, excluding aliases. |
| `taggedServices(app, tag)` / `taggedServiceIds(app, tag)` | Tagged instances / IDs in registration order. |
| `tagsForService(app, id)` | Tags for one service. |
| `interfaceBindings(app)` | Interface-name to service-ID bindings. |
| `useSecrets(app, provider = null)` | Attach a secrets provider; with none, the per-environment store with the `secrets` section's legacy vault. |
| `environmentSecrets(root = "config/secrets")` | The per-environment store as a `SecretsProvider`. |
| `encryptSecretValue(name, value, key)` | One per-environment secret file body, bound to `name`. |
| `redisClient(app, name = "default")` | The pool of a client of the `redis` section. |
| `encryptedFileSecrets(path)` / `encryptSecrets(values, key)` | Read a vault provider / create encrypted vault text. |
| `bindConfig(app, ConfigClass, opts = {})` | Hydrate and validate a typed configuration object. |

These APIs are on `gebweb`. See [Dependency injection](06a-dependency-injection.md),
[CLI](15-cli.md), [Deployment](37-deployment.md) and [Security](27-security.md).
