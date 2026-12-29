# Feature flags

<!-- doctest:strict -->

Feature flags turn code paths on and off without a deploy: hide an unfinished
page, roll a change out to a share of users, or open it to named users,
tenants or roles first. A `features:` section in `config/services.yaml` turns
them on, `@Feature` gates routes, `gebweb.flags(app)` answers in code, and
`feature(name)` answers in templates.

## A first flag

Flags are defined in the `features:` section of `config/services.yaml`, which
also turns flags on when the app starts. A flag is `true`, `false` or a
mapping of rules:

<!-- doctest:file config/services.yaml -->
```yaml
features:
  flags:
    search: true
    new-checkout:
      percentage: 25
      users: ["ada"]
      roles: [staff]
    reports: false
```

A route or controller marked `@Feature("name")` answers `404` while the flag
is off, exactly like a path that does not exist:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class SearchController {
    @Get("/search")
    @Feature("search")
    func search(): dict<string, any> {
        return {"results": []};
    }
}

@Feature("reports")
class ReportsController {
    @Get("/reports")
    func index(): dict<string, any> {
        return {"reports": []};
    }
}

let app = gebweb.app([SearchController(), ReportsController()], {"docs": false});
let client = gebweb.TestClient(app);
io.println(client.get("/search").status);
io.println(client.get("/reports").status);
io.println(gebweb.flags(app).enabled("search"));
```

```text
200
404
true
```

Every `@Feature` on a route must be on: one on the controller and one on the
method both apply, and so do two on one method. As with Gebweb's other class
decorators, a subclass does not inherit its parent's class-level `@Feature`;
repeat it. An `@ApiResource` class may carry `@Feature` to gate all of its
generated routes.

The flag is checked before authentication, so a signed-out caller also gets
`404` from a disabled route rather than `401`. A route with `@Feature` in an
app with neither a `features` section nor a `useFeatures` call answers `500`.

## Rules

A flag mapping takes these keys; any other key is an error:

| Key | Meaning |
|-----|---------|
| `enabled` | Default `true`. `false` turns the flag off for everyone, whatever the other rules say. |
| `users` | User ids that get the flag. |
| `tenants` | Tenant ids that get the flag. |
| `roles` | Roles that get the flag; one match is enough. |
| `percentage` | An int from 0 to 100: the share of users that get the flag. |

A mapping with no `users`, `tenants`, `roles` or `percentage` is on. With any
of them, the flag is on when one of them matches: the user is listed, the
tenant is listed, the user has a listed role, or the user falls in the
percentage. An unknown flag is off.

The percentage is sticky: a user's bucket is a hash of the flag name and the
user id, so the same user gets the same answer on every request and every
instance, and raising the percentage only adds users. Different flags put the
same user in different buckets. A request without a user only passes
`percentage: 100`.

## Checking flags in code

`gebweb.flags(app).enabled(name, user, context)` takes the user as an object,
a dictionary or an id. The id is the user's `id` field, or what the
`userScope` extractor returns; roles come from the user's `roles` field, or
from the `roleExtractor` (see [Hook sections](29b-configuration-sections.md#hook-sections)).
`context` may give a `tenant` (a `gebweb.Tenant` or an id) and `roles`, which
replace the user's. The first `gebweb.flags(app)` applies the `features`
section, so no setup call is needed:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Member {
    string id;
    list<string> roles;

    func Member(string id, list<string> roles) {
        this.id = id;
        this.roles = roles;
    }
}

let app = gebweb.app([], {"docs": false});
let flags = gebweb.flags(app);
io.println(flags.enabled("new-checkout", Member("ada", [])));
io.println(flags.enabled("new-checkout", Member("lin", ["staff"])));
io.println(flags.enabled("new-checkout", "user-9") == flags.enabled("new-checkout", "user-9"));
io.println(flags.enabled("new-checkout", null, {"roles": ["staff"]}));
io.println(flags.enabled("new-checkout"));
```

```text
true
true
true
true
false
```

`flags.enabledFor(request, name)` checks for the request's user, tenant and
roles. The user is the authenticated user when the app has an authenticator
(see [Authentication](08-auth.md)), and the tenant is the one the `tenant`
section or `useTenant` resolved (see [Multi-tenancy](31-multi-tenancy.md)). `@Feature` and the view
helper use the same check:

<!-- doctest:fragment context=script -->
```gb
class CheckoutController {
    gebweb.GebwebApp app;

    func CheckoutController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Get("/cart")
    func cart(gebweb.Request request): dict<string, any> {
        string flow = gebweb.flags(this.app).enabledFor(request, "new-checkout") ? "new" : "classic";
        return {"flow": flow};
    }
}
```

## Templates

Flags add a `feature(name)` helper to every view rendered with the
request, such as through `this.view` or `gebweb.htmlView`:

```html
{% if feature("new-checkout") %}
  <a href="/checkout/new">Try the new checkout</a>
{% endif %}
```

## Environment overrides

`GEBWEB_FEATURE_<NAME>` forces a flag on or off on one instance, ahead of the
store. The name is upper-cased with every character other than a letter or
digit replaced by `_`, so `new-checkout` is `GEBWEB_FEATURE_NEW_CHECKOUT`.
The value is `on`, `off`, `true`, `false`, `1`, `0`, `yes` or `no`; an empty
value is ignored and any other value raises an error naming the variable.

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

let app = gebweb.app([], {"docs": false});
sys.setenv("GEBWEB_FEATURE_REPORTS", "on");
io.println(gebweb.flags(app).enabled("reports"));
```

```text
true
```

## Stores and caching

The `driver` key of the `features:` section chooses where definitions live:

| Driver | Options |
|--------|---------|
| `config` (default) | `flags`: the definitions above |
| `database` | `connection` (a connection of the `database` section, or `@service-id`; defaults to the default connection), `table` (`gebweb_feature_flags`), `install` (`true`) |
| `redis` | `client` (a client of the [`redis` section](29c-backend-sections.md#redis-clients), or `@service-id` of a Redis client), `address` (`host:port`) with `password`, `db`, `poolSize` and `tls`, and `key` (`gebweb:features`); with no `client` or `address`, the default client of the `redis` section |

```yaml
features:
  driver: database
  cacheTtl: 10
```

The database store keeps one row per flag with its definition as JSON, and
creates its table on start unless `install` is `false` (use the columns
`name VARCHAR(191) PRIMARY KEY` and `definition TEXT` in your own migration).
The Redis store keeps the definitions as fields of one hash. Both work on
SQLite, PostgreSQL and MySQL, or any Redis server, and are shared by every
instance.

Each definition is cached in the process for `cacheTtl` seconds (default 5;
`0` turns the cache off), including the answer that a flag does not exist. A
change made through `flags.set` or `flags.delete` clears that flag on the
instance that made it; other instances see it once their cache expires, and
`flags.clearCache()` drops every cached definition. If the store fails, a
flag keeps its last cached definition, or is off when it has none, and the
failure is logged as a warning.

`flags.set(name, definition)` checks the definition, so a bad one is rejected
before it reaches the store. This application keeps its flags in a database
store on a throwaway in-memory database:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
features:
  driver: database
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let flags = gebweb.flags(app);
flags.set("beta-search", {"tenants": ["acme"]});
io.println(flags.enabled("beta-search", null, {"tenant": "acme"}));
io.println(flags.names());
try {
    flags.set("beta-search", {"percentage": 150});
} catch (ValueError e) {
    io.println(e.message);
}
```

```text
true
["beta-search"]
gebweb feature 'beta-search': percentage must be an int from 0 to 100
```

`enabled: false` in the section leaves flags off.
`gebweb.featureStoreFromConfig(app, config)` builds a store from a dictionary
shaped like the section.

### Custom stores

A store implements `gebweb.FlagStore`: `get(name)` returns the definition (a
bool or a mapping) or null, and `set`, `delete` and `names` manage them. This
one, in `src/remote_flags.gb`, reads flags another service publishes. A store
instance comes from code: `gebweb.useFeatures(app, store, opts)` replaces the
section entirely, and `gebweb doctor` reports the section it overrides;
`useFeatures(app)` with neither a store nor options reads the section.

<!-- doctest:file remote_flags.gb -->
```gb
module remote_flags;
import gebweb;

export class RemoteFlags implements gebweb.FlagStore {
    dict<string, any> published;

    func RemoteFlags(dict<string, any> published) {
        this.published = published;
    }

    func get(string name): any {
        return this.published[name] ?? null;
    }

    func set(string name, any definition): void {
        throw RuntimeError("remote flags are read-only");
    }

    func delete(string name): void {
        throw RuntimeError("remote flags are read-only");
    }

    func names(): list<string> {
        list<string> out = [];
        for (name in this.published.keys()) {
            out.push(name as string);
        }
        return out;
    }
}
```

<!-- doctest:code-config a custom store instance has no section form -->
<!-- doctest:run -->
```gb
import gebweb;
import io;
import remote_flags;

let app = gebweb.app([], {"docs": false});
gebweb.useFeatures(app, remote_flags.RemoteFlags({"dark-mode": {"percentage": 100}}));
io.println(gebweb.flags(app).enabled("dark-mode"));
```

```text
true
```
