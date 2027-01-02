# Plugins

<!-- doctest:strict -->

A plugin packages application setup behind a named object. It can install
middleware, register services, add routes or configure authentication through
the public Gebweb API. Use one when several applications need the same setup,
or when a feature needs configuration and a small API of its own. A single
middleware function does not need a plugin wrapper.

## A response-tagging plugin

This plugin adds a response header and counts responses by request path.
Configuration stays on the instance; counters use atomic `store.Store`
operations because middleware runs concurrently across requests.

Put it in `src/response_tag.gb`:

<!-- doctest:file response_tag.gb -->
```gb
import gebweb;
import http;
import store;

export class ResponseTagPlugin extends gebweb.Plugin {
    string headerValue;
    store.Store counters;

    func ResponseTagPlugin(string headerValue) {
        parent("response-tag");
        this.headerValue = headerValue;
        this.counters = store.Store();
    }

    func install(any application): void {
        let app = application as gebweb.GebwebApp;
        this.counters.incr("installs");
        let self = this;
        gebweb.use(app, func(gebweb.Request request, http.Response response): http.Response {
            self.counters.incr("path:" + request.path());
            return response.withHeader("X-Application", self.headerValue);
        });
    }

    func responses(string path): int {
        return (this.counters.get("path:" + path) ?? 0) as int;
    }

    func installations(): int {
        return (this.counters.get("installs") ?? 0) as int;
    }
}
```

Install it while constructing the app, before creating a `TestClient` or
starting the HTTP server:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import response_tag;

class Health {
    bool ok = true;
}

@Controller("/health")
class HealthController {
    @Get("")
    func show(): Health {
        return Health();
    }
}

let app = gebweb.app();
let tag = response_tag.ResponseTagPlugin("catalog");
gebweb.plugin(app, tag);

let client = gebweb.TestClient(app);
let response = client.get("/health");
io.println(response.status);
io.println(response.headers["X-Application"]);
io.println(response.text());
client.get("/health");
io.println(tag.responses("/health"));
io.println(tag.installations());
```

```text
200
catalog
{"ok":true}
2
1
```

`gebweb.Plugin` supplies `name()` and a no-op `install(any app): void`.
Its constructor accepts the name, so subclasses call `parent("name")` and
override `install`. The plugin above uses `withHeader`, which returns a changed
response while preserving its status and body.

Response middleware follows the usual dispatch rules: it runs after a handler
or a request-middleware short-circuit, in reverse registration order. It is not
an unconditional request finalizer and does not see every failed dispatch. The
counter above measures responses that reach this middleware, not all incoming
requests. See [Middleware](09-middleware.md).

## Implementing the contract directly

A class can implement `gebweb.PluginContract` instead of extending the base
class. It must provide both `name(): string` and `install(any app): void`.
Having methods with those names alone does not declare the interface.

<!-- doctest:run -->
```gb
import gebweb;
import io;

class FeaturePlugin implements gebweb.PluginContract {
    func name(): string {
        return "feature-flags";
    }

    func install(any application): void {
        let app = application as gebweb.GebwebApp;
        gebweb.parameter(app, "features.search", true);
    }
}

let app = gebweb.app();
gebweb.plugin(app, FeaturePlugin());
io.println(gebweb.getParameter(app, "features.search"));
let found = gebweb.findPlugin(app, "feature-flags");
if (found != null) {
    io.println(found.name());
}
io.println(gebweb.findPlugin(app, "missing") == null);
```

```text
true
feature-flags
true
```

`install` receives the application as `any`; cast it to `gebweb.GebwebApp`
before using the typed facade helpers. Keep this signature when implementing
the contract or overriding the base method.

## Handler classes for a plugin

A plugin can have its own kind of handler class, as Gebweb has for jobs and
events. `gebweb.handlerTag(app, tag, register)` makes
[discovery](06a-dependency-injection.md#discovery-and-its-cache) build every loaded
class with `@Tag(tag)` through dependency injection and give the list of instances
to `register`. `gebweb.decoratedMethods(instance, name)` then finds the methods with
the plugin's decorator.

Put this in `src/payment_events.gb`:

<!-- doctest:file payment_events.gb -->
```gb
module payment_events;
import async;
import gebweb;

export class PaymentEventsPlugin extends gebweb.Plugin {
    dict<string, callable> handlers;

    func PaymentEventsPlugin() {
        parent("payment-events");
        this.handlers = {};
    }

    func install(any application): void {
        gebweb.handlerTag(application as gebweb.GebwebApp, "payment.handler", this.register);
    }

    func register(list<any> instances): void {
        for (instance in instances) {
            for (used in gebweb.decoratedMethods(instance, "PaymentEvent")) {
                this.handlers[used.args[0] as string] = used.method as callable;
            }
        }
    }

    func receive(string event): any {
        return async.call(this.handlers[event]);
    }
}
```

An application marks its class with the tag and its methods with the decorator:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import payment_events;

@Tag("payment.handler")
class Receipts {
    @PaymentEvent("invoice.paid")
    func paid(): string {
        return "receipt sent";
    }
}

let app = gebweb.app();
let payments = payment_events.PaymentEventsPlugin();
gebweb.plugin(app, payments);
let client = gebweb.TestClient(app);
io.println(payments.receive("invoice.paid"));
```

```text
receipt sent
```

- `register` is called once per app, before the first request or job, in the web
  server, every worker and `TestClient`. Commands that run discovery, such as
  `gebweb routes`, call it too.
- It gets an empty list when no class has the tag.
- Called after discovery has run, `handlerTag` calls `register` at once.
- An error in `register` stops the app.
- A class that is also a `@Service` is the same instance that the container gives
  everyone else.
- The tag must be on the class itself: a subclass does not inherit it, and `tags:` in
  `config/services.yaml` does not count.
- Gebweb's own tags (`event.subscriber`, `job.handler`, `message.handler`,
  `scheduled`) and a tag registered twice are refused.

`gebweb.decoratedMethods` takes an instance or a class. It gives one
`gebweb.DecoratedMethod` for each use of the decorator, inherited methods included,
with the method's `name`, the `method`, and the decorator's `args` and `namedArgs`.
A decorator written with a module name, such as `@payments.PaymentEvent`, matches by
its last part. Read an instance when you want to call the methods.

## Registration and lookup

`gebweb.plugin(app, instance)` appends the instance to the app's plugin list,
then calls `install(app)` synchronously. It returns the same app for setup
composition. It does not discover plugin classes, instantiate them through DI
or wait until the first request.

| Behavior | Rule |
|----------|------|
| Installation | Once per call to `gebweb.plugin`, including repeated calls with the same instance. |
| Names | Supplied by `name()`; choose a stable name for peer lookup. |
| Duplicate names | Allowed; every registration still installs. |
| Lookup | `gebweb.findPlugin(app, name)` returns the first registered match, or `null`. |
| Lookup order | Registration order; names are compared exactly. |
| Installation failure | The exception propagates; the instance has already been appended. |

For example, duplicate names do not replace an earlier plugin or suppress its
installation:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import response_tag;

let app = gebweb.app();
let first = response_tag.ResponseTagPlugin("first");
let second = response_tag.ResponseTagPlugin("second");
gebweb.plugin(app, first);
gebweb.plugin(app, second);
gebweb.plugin(app, first);

io.println(first.installations());
io.println(second.installations());
let found = gebweb.findPlugin(app, "response-tag");
if (found != null) {
    io.println((found as response_tag.ResponseTagPlugin).headerValue);
}
```

```text
2
1
first
```

Use inferred types for a lookup result and cast to the concrete plugin class
when you need its extra API. Prefer passing a dependency explicitly when you
can; name lookup is useful for optional integration, not a substitute for a
plugin's required constructor arguments.

## A configuration section of its own

A plugin can read its options from its own section of `config/services.yaml`. Add a
method `section()` that returns the section's `name` and its `keys`, each with its type. Put
this in `src/invoicing.gb`:

<!-- doctest:file invoicing.gb -->
```gb
module invoicing;
import gebweb;

export class InvoicingPlugin extends gebweb.Plugin {
    string currency = "EUR";
    int keepDays = 365;

    func InvoicingPlugin() {
        parent("invoicing");
    }

    func section(): dict<string, any> {
        return {
            "name": "invoicing",
            "keys": {"currency": "string", "keepDays": "int", "recipients": "string|list"},
        };
    }

    func install(any application): void {
        let options = gebweb.pluginSection(application as gebweb.GebwebApp, "invoicing") ?? {};
        this.currency = options.get("currency") ?? "EUR";
        this.keepDays = options.get("keepDays") ?? 365;
    }
}
```

The application writes the section as it writes Gebweb's own:

<!-- doctest:file config/services.yaml -->
```yaml
parameters:
  invoices.days: 90
invoicing:
  currency: GBP
  keepDays: "%invoices.days%"
```

<!-- doctest:run -->
```gb
import gebweb;
import invoicing;
import io;

let app = gebweb.app();
let plugin = invoicing.InvoicingPlugin();
gebweb.plugin(app, plugin);
io.println("${plugin.currency} ${plugin.keepDays}");
io.println(gebweb.pluginSection(app, "invoicing"));
```

```text
GBP 90
{"currency": "GBP", "keepDays": 90, "enabled": true}
```

- **Types.** `int`, `bool`, `string`, `list`, `dict` or `any`; join alternatives with
  `|`. A value may be a marker such as `"%secret(PAY_KEY)%"` whatever the key's type is.
- **Checks.** An unknown key or a wrong type stops the app when the plugin is installed,
  with the file, the section and the key in the message. The type of a marker's value is
  checked when the section is read.
- **Reading.** `gebweb.pluginSection(app, name)` returns the options with their markers
  resolved, merged from [imports](29-services-yaml.md#imports) and the
  [environment's overlay](29-services-yaml.md#per-environment-overlays). It returns `null`
  when the file has no such section, and works from `install` on. A name that no
  installed plugin declared is an error.
- **`enabled`.** Every section accepts it, so do not list it. It is always set when you
  read the section, and is `true` by default. What `false` means is up to the plugin.
- **Names.** A name that Gebweb or another plugin uses is refused. Choose one that
  starts with the plugin's own name.
- **Without the plugin.** When no installed plugin has the section, the app stops at
  startup with the error for a misspelled section. Install the plugin before the app
  starts.

The method must take no arguments and declare the return type `dict<string, any>` or
`?dict<string, any>`; return `null` for no section. Any other method or field named
`section` is left alone.

## Setup order and resource ownership

Install plugins in the application's `build` factory, alongside any code
registration and other framework setup, before calling `gebweb.cli`. Short
examples use `TestClient` to exercise that configuration without a listener;
see [Getting started](01-getting-started.md) for the full entry-point pattern.

- With `gebweb.app()` discovery, install service-registering plugins before
  discovery runs. Creating a `TestClient`, explicitly calling `gebweb.discover`
  or asking for routes can trigger discovery and construct controllers.
- An explicit `gebweb.app([ControllerClass])` list registers its routes but
  builds the controllers at startup, like discovery. A plugin installed before
  the app starts can still supply their constructor dependencies.
- When one plugin requires another, register the dependency first and validate
  it during setup. There is no dependency resolver or automatic install order.
- A plugin that opens a pool or another long-lived resource should register a
  named `gebweb.onShutdown` hook to close it. The plugin contract has no
  separate stop or uninstall method. See [Deployment](37-deployment.md).
- Treat configuration as immutable once requests begin. For shared writes,
  use `store.Store`, a database or another concurrency-safe service. Keep
  request-specific data out of plugin fields.

Installation is not transactional. If a plugin throws after registering a
service or middleware, that setup is not rolled back, and the plugin remains
visible to `findPlugin`. Let startup fail and fix its configuration rather than
catching the exception and serving a partially configured app. Re-registering
can add the same middleware twice.

The plugin mechanism adds no sandbox or permission boundary. Install trusted
code, and use the same capability and configuration controls as the application
that loads it. Runtime-dependent features can also expose ordinary setup
functions; not every optional framework facility is a `Plugin` subclass.

## Reference

| API | Contract |
|-----|----------|
| `gebweb.Plugin(name)` | Convenience base class with a stored name and no-op `install`. |
| `gebweb.PluginContract` | Interface requiring `name(): string` and `install(any app): void`. |
| `gebweb.plugin(app, instance)` | Append and immediately install a plugin; return the app. |
| `gebweb.findPlugin(app, name)` | Return the first matching registered plugin or `null`. |
| `section(): dict<string, any>` | Optional method of a plugin: the `name` and `keys` of its configuration section. |
| `gebweb.pluginSection(app, name)` | The options of an installed plugin's section, or `null` without one. |
| `gebweb.handlerTag(app, tag, register)` | Have discovery build the classes with `@Tag(tag)` and pass them to `register`; return the app. |
| `gebweb.decoratedMethods(target, decorator)` | Each use of a decorator on the methods of an instance or a class, as `gebweb.DecoratedMethod`. |

A plugin takes its configuration from its constructor, as the first example's
`headerValue`, or from its own
[section](#a-configuration-section-of-its-own).

Related chapters: [Dependency injection](06a-dependency-injection.md),
[Middleware](09-middleware.md), [Testing](14-testing.md),
[Concurrency and shared state](35-concurrency.md), and
[Deployment](37-deployment.md).
