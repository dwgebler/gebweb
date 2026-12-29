# Authorization policies

<!-- doctest:strict -->
<!-- docsite:split-from 08-auth.md -->

A policy answers whether a user may do something to a particular object, such as
edit a document only its owner may edit. It is a method returning `bool`, marked
`@Policy("Type")`: the string names the subject type and the method name names the
action. For rules that depend only on the user, a role or permission
[gate](08-auth.md#gating-routes) is enough. The app needs an
[authenticator](08-auth.md#authenticators) that supplies the user.

| You want to | See |
|---|---|
| Write policies and check them in a controller | [A complete example](#a-complete-example) |
| Choose between `@Can`, `authorize` and `can` | [Checking a policy](#checking-a-policy) |
| Give a policy a repository, or register it yourself | [Policy classes](#policy-classes) |
| Control the routes of an `@ApiResource` | [Policies on `@ApiResource` routes](#policies-on-apiresource-routes) |
| Require a role or a permission | [Gating routes](08-auth.md#gating-routes) |

## A complete example

Editors may create documents, and only the owner may change one. This app
authenticates API keys:

<!-- doctest:file config/services.yaml -->
```yaml
auth:
  user: CurrentUser
  apiKey:
    resolver: AccessKeys
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class CurrentUser {
    string id;
    list<string> roles;

    func CurrentUser(string id, list<string> roles) {
        this.id = id;
        this.roles = roles;
    }
}

class Doc {
    string id;
    string ownerId;
    string title;

    func Doc(string id, string ownerId, string title) {
        this.id = id;
        this.ownerId = ownerId;
        this.title = title;
    }
}

class DocInput {
    @Assert.notBlank
    string title;
}

class DocPolicy {
    @Policy("Doc")
    func create(CurrentUser user): bool {
        return user.roles.contains("editor");
    }

    @Policy("Doc")
    func update(CurrentUser user, Doc doc): bool {
        return user.id == doc.ownerId;
    }
}

class DocRepository {
    dict<string, Doc> docs = {
        "d1": Doc("d1", "ada", "Ada's plan"),
        "d2": Doc("d2", "lin", "Lin's notes"),
    };

    func find(string id): ?Doc {
        return this.docs[id] ?? null;
    }
}

@Controller("/docs")
class DocController extends gebweb.Controller {
    gebweb.GebwebApp app;
    DocRepository docs;

    func DocController(gebweb.GebwebApp app, DocRepository docs) {
        parent();
        this.app = app;
        this.docs = docs;
    }

    func load(string id): Doc {
        let doc = this.docs.find(id);
        if (doc == null) {
            this.notFound("no document ${id}");
        }
        return doc as Doc;
    }

    @Get("/{id}")
    @Auth
    func show(gebweb.Request request, string id): dict<string, any> {
        let doc = this.load(id);
        return {"title": doc.title, "canEdit": gebweb.can(this.app, request, "update", doc)};
    }

    @Patch("/{id}")
    @Auth
    func rename(gebweb.Request request, string id, @Body DocInput input): dict<string, any> {
        let doc = this.load(id);
        gebweb.authorize(this.app, request, "update", doc);
        doc.title = input.title;
        return {"title": doc.title};
    }

    @Post("")
    @Can("create", "Doc")
    func create(CurrentUser user, @Body DocInput input): gebweb.Response {
        return this.created({"title": input.title, "ownerId": user.id}, "/docs/d3");
    }
}

class AccessKeys implements gebweb.ApiKeyResolver {
    func findByKey(string key): ?any {
        if (key == "ada-key") {
            return CurrentUser("ada", ["editor"]);
        }
        return key == "rex-key" ? CurrentUser("rex", ["reader"]) : null;
    }
}

let app = gebweb.app();
let client = gebweb.TestClient(app);
let ada = {"X-API-Key": "ada-key"};
let rex = {"X-API-Key": "rex-key"};
io.println("ada reads d2:     ${client.request("GET", "/docs/d2", null, ada).text()}");
io.println(
    "ada renames d1:   ${client.request("PATCH", "/docs/d1", {"title": "Plan v2"}, ada).status}"
);
io.println(
    "ada renames d2:   ${client.request("PATCH", "/docs/d2", {"title": "Mine"}, ada).status}"
);
io.println("ada creates:      ${client.request("POST", "/docs", {"title": "New"}, ada).status}");
io.println("rex creates:      ${client.request("POST", "/docs", {"title": "New"}, rex).status}");
io.println("anonymous reads:  ${client.get("/docs/d1").status}");
io.println("ada reads zz:     ${client.request("GET", "/docs/zz", null, ada).status}");
```

Output:

```text
ada reads d2:     {"title":"Lin's notes","canEdit":false}
ada renames d1:   200
ada renames d2:   403
ada creates:      201
rex creates:      403
anonymous reads:  401
ada reads zz:     404
```

The controller gets the app through its constructor, as
[Dependency injection](06a-dependency-injection.md#lifetimes) describes.

## Checking a policy

| Check | Policy method called | Arguments |
|-------|----------------------|-----------|
| `@Can("create", "Doc")` | `create` | the user |
| `gebweb.authorize(app, request, "update", doc)` | `update` | the user and the loaded document |
| `gebweb.can(app, request, "update", doc)` | `update` | the same, returning the decision |

- **Type-level checks** (`@Can`) run before the handler, with no object yet:
  use them for actions such as creating.
- **Instance checks** (`authorize`) run in the handler after the object is
  loaded, so they can compare its owner, tenant or status. Load first, so a
  missing object is a 404, then authorize, then change it.
- `can` answers a question, for example to show an edit button; it does not
  enforce anything. The write handler must still call `authorize`, because a
  client can send the request without the button.
- `authorize` answers 403 when the policy returns false or no policy matches.

A cached handler can skip its body on a cache hit, and with it any `authorize`
call inside. Leave handlers with instance checks uncached, or invalidate the
cache when ownership changes.

## Policy classes

Policy classes are found by discovery when their module is loaded, and built
by the container, so they can take repositories in their constructor. They
are shared across requests: keep request data in method arguments. To register
policies explicitly, use `gebweb.registerPolicies(app, [DocPolicy()])`.

## Policies on `@ApiResource` routes

An [`@ApiResource`](06-repositories.md) entity has generated routes, so there is no
handler to call `authorize` in. Gates on the class protect the routes, and policies
named after the operations decide on each entity.

### Gates and `@Public`

Class-level gates on an `@ApiResource` entity, `@RequiresVerified` included,
protect all its generated routes, as do the gates of every class it extends,
in its own module or another, with the same rules as for a controller
subclass.

Every resource must carry a gate or `@Public`, its own or an inherited one.
When `GEBWEB_ENV` is not `dev` or `test`, a resource with neither stops
`gebweb.app` with an error naming the class and its path; in `dev` and `test`
startup logs a warning instead.

As for controllers, the nearest class in the chain, starting at the resource
class, that carries `@Public` or a gate decides:

- `@Public`: the routes are open, and the gates of classes further up do not
  apply.
- A gate: the routes are gated as above.
- Both on the deciding class, the resource class included: the app stops at
  startup.

### Policies for each operation

In addition, generated routes call instance policies on a loaded entity:

| Generated operation | Policy method |
|---------------------|---------------|
| GET one entity | `view(user, entity)` |
| GET the list | `view(user, entity)` for each item |
| POST, or PUT to an id with no row | `create(user, entity)` |
| PUT or PATCH an existing row | `update(user, entity)` |
| DELETE | `delete(user, entity)` |

- **Each is optional.** A missing `view` policy leaves GET unrestricted even if
  `update` exists.
- **Lists.** The list leaves out the items `view` denies and then omits `total`;
  see [Paging](06-repositories.md#paging).
- **`create`** receives the new entity with the request body applied, before
  validation and before `save`, so it can check fields such as an owner id.
- **Two shapes of `create`.** Generated routes call `create` only when it takes the
  entity as well as the user: a one-argument `create(user)` is the type-level rule
  that `@Can("create", "Doc")` runs, so the two shapes do not conflict.
- **A class-level `@Can("create", "Doc")`** applies to every generated route, not
  only POST.
- **Subclasses.** The policy is looked up by the entity's class name; a policy for a
  base class does not cover subclasses.

## Reference

| API | Purpose |
|-----|---------|
| `@Policy(type)` | Marks a policy method. |
| `@Can(action, type)` | Gate that asks a type-level policy. |
| `gebweb.can(app, request, action, subject)` / `gebweb.authorize(...)` | Ask or enforce a policy. |
| `gebweb.registerPolicies(app, policies)` | Register policy instances explicitly. |
