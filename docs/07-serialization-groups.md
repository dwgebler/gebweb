# Serialization groups

<!-- doctest:strict -->

`@Groups` tags each field of a class with the views it belongs to. One class
can then be sent as a short summary, a full record or an admin view, and can
accept only the fields a client is allowed to write, without a separate class
for each shape.

## Tagging fields

<!-- doctest:run -->
```gb
import gebweb.serialization as serialization;
import io;

class User {
    @Groups("summary", "detail", "admin")
    int id;

    @Groups("summary", "detail", "admin")
    string name;

    @Groups("detail", "admin")
    string email;

    @Groups("admin")
    string role;

    @Groups("write")
    string password;

    string createdAt;

    func User() {
        this.id = 7;
        this.name = "Ada";
        this.email = "ada@example.com";
        this.role = "editor";
        this.password = "secret";
        this.createdAt = "2026-01-01";
    }
}

let user = User();
io.println(serialization.serialize(user, ["summary"]));
io.println(serialization.serialize(user, ["detail"]));
io.println(serialization.serialize(user, ["admin"]));
```

Output:

```text
{"id": 7, "name": "Ada"}
{"email": "ada@example.com", "id": 7, "name": "Ada"}
{"email": "ada@example.com", "id": 7, "name": "Ada", "role": "editor"}
```

- A field is included when one of its groups is among the requested groups.
- A field without `@Groups`, like `createdAt`, is in no view: once any field
  of a class has `@Groups`, every field must name its views. A class with no
  `@Groups` at all keeps all its fields in every view.
- `@Groups("a", "b")` and `@Groups(["a", "b"])` mean the same.
- `password` is only in `write`, so no read view ever includes it.

Filtering only happens when groups are requested. A route that returns a
`User` with no group set sends every field, `password` included, although
the class's OpenAPI component schema leaves untagged fields out, so that
route's documented response lists fewer fields than it sends. Give every
route that returns a class with private or write-only fields an explicit
group set, as below.

## Choosing the view for a route

Put `@Groups` on the handler to filter what it returns:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class User {
    @Groups("summary", "detail")
    int id;

    @Groups("summary", "detail")
    string name;

    @Groups("detail")
    string email;

    @Groups("write")
    string password;

    func User(int id, string name) {
        this.id = id;
        this.name = name;
        this.email = "${name}@example.com";
        this.password = "secret";
    }
}

@Controller("/users")
class UserController extends gebweb.Controller {
    @Get("")
    @Groups("summary")
    func list(): list<User> {
        return [User(1, "ada"), User(2, "lin")];
    }

    @Get("/{id}")
    @Groups("detail")
    func show(int id): User {
        return User(id, "ada");
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.get("/users").text());
io.println(client.get("/users/1").text());
```

Output:

```text
[{"id":1,"name":"ada"},{"id":2,"name":"lin"}]
{"email":"ada@example.com","id":1,"name":"ada"}
```

Handler groups apply to returned class instances, including each instance in
a returned list, and work with `@Produces` for CSV and XML too. A plain dict
has no field tags and is sent as is. So is a response the handler builds
itself (`this.json(user)`): return the instance and let Gebweb encode it when
the groups should apply.

## Write groups and resources

On an `@ApiResource`, `readGroups` choose the view used for responses and
`writeGroups` choose the fields a request body may set. Fields outside the
write groups are ignored when the body is applied, which stops a client from
setting fields it should not control:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.repository as repository;
import io;
import store;

@Public
@ApiResource("/accounts", {"readGroups": ["read"], "writeGroups": ["write"]})
class Account {
    @Groups("read")
    string id;

    @Groups("read", "write")
    string name;

    @Groups("read")
    string role;

    static func repositoryClass(): any {
        return AccountRepository;
    }
}

class AccountRepository implements repository.Repository<Account> {
    store.Store rows = store.Store();

    func find(string id): ?Account {
        return this.rows.get(id) as ?Account;
    }

    func list(repository.Page page): list<Account> {
        return [];
    }

    func save(Account a): Account {
        if (a.id == null || a.id == "") {
            a.id = "a1";
            a.role = "member";
        }
        this.rows.set(a.id, a);
        return a;
    }

    func delete(string id): void {}
}

let client = gebweb.TestClient(gebweb.app([Account]));
io.println(client.post("/accounts", {"name": "Ada", "role": "admin", "id": "x"}).text());
io.println(client.request("PATCH", "/accounts/a1", {"role": "admin"}, {}).text());
```

Output:

```text
{"id":"a1","name":"Ada","role":"member"}
{"id":"a1","name":"Ada","role":"member"}
```

The client's `role` and `id` were ignored on create and on update, because
only `name` is in the `write` group. Without options, resources read through
`["read"]` and write through `["write"]`. An untagged field is never written,
and is read only when the class tags none of its fields. See [Repositories](06-repositories.md).

## Groups outside a request

`gebweb.serialization` exposes the same filtering for code that builds
payloads itself, such as a job writing to a queue:

| Function | Effect |
|----------|--------|
| `serialization.serialize(instance, groups)` | A dict of the fields visible in `groups`; an empty list means every field, untagged ones included. |
| `serialization.applyInput(instance, data, groups, opts = {})` | Sets fields from `data`, skipping those outside `groups`; returns the instance. |
| `serialization.handlerGroups(handler)` | The groups declared on a handler. |

## Restricting writes on controller routes

Output groups and input groups are separate decisions. A route can return an
admin view while accepting only profile-edit fields. Use `@WriteGroups` on a
handler, on its controller as a default, or on its input class. The most
specific declaration wins: handler, controller, then input class.

Field-level `@Groups` declares membership; it does not by itself select an
operation's input or output context. A legacy class-level `@Groups` also works
as the input class's default write context; prefer `@WriteGroups` so the purpose
is explicit. `@Groups` on a handler continues to choose output only;
`@Groups` on a controller class does not select output.

With explicit write groups, only matching tagged fields are writable.
Untagged fields and fields in other groups are discarded before type conversion
and validation. They retain their initial values on a new DTO and their existing
values when `applyInput` updates an object. Unknown JSON keys are ignored.
An empty `@WriteGroups([])` permits no fields; no write policy preserves normal
typed-body binding. A class that builds itself with a static `__deserialize`
is protected the same way: the fields outside the write context are removed
from its input before the hook runs, while keys that are not fields reach it
unchanged (see [Request bodies](03-parameter-binding.md#request-bodies)). Groups control field exposure, not who may call the route;
use authentication and authorization for that decision.

## JSON names and a complete read/write contract

`@SerializedName("public_name")` changes one field's name on the wire.
`@NamingStrategy("snake_case")` on a class converts its field names, including
inherited fields. An explicit field name wins over the strategy. These names
apply to JSON and form input, JSON output, validation paths, the field
names in a 400 input error detail, and OpenAPI.
`@Column` still controls database columns independently.

<!-- doctest:run -->
```gb
import gebweb;
import io;

@NamingStrategy("snake_case")
class Profile {
    @Groups("read", "profile:write")
    @Assert.notBlank
    string displayName;

    @SerializedName("contact_email")
    @Groups("read", "profile:write")
    @Assert.email
    ?string emailAddress;

    @Groups("read")
    string role = "member";

    @Groups("admin")
    string internalNote = "private";
}

@Controller("/profiles")
@WriteGroups("profile:write")
class ProfileController {
    @Post("")
    @Groups("read")
    func create(@Body Profile input): Profile {
        return input;
    }
}

let client = gebweb.TestClient(gebweb.app());
let response = client.post("/profiles", {
    "display_name": "Ada",
    "contact_email": "ada@example.test",
    "role": "admin",
    "internal_note": "overwrite",
});
io.println(response.status);
io.println(response.text());
```

```text
200
{"display_name":"Ada","contact_email":"ada@example.test","role":"member"}
```

The attempted role change was discarded; the read view still includes the
server's role. OpenAPI describes writable fields in the request schema and
readable fields in the response schema. Different contexts get separate schema
components, including nested DTOs. Duplicate public names are configuration
errors; they fail during app preparation, rather than choosing a field silently.
Use public names exclusively when a field is renamed.

This behavior also applies to nested typed objects, lists, sets, `dict<string, T>`
values and inherited fields, and to form-encoded bodies. A class nested more
deeply than one container, as in `dict<string, list<Address>>`, cannot be
filtered: a route or resource whose write context reaches such a field fails
during app preparation. Hold the inner list in a class field instead. Validation skips fields excluded by the
write context. A failed rule on `displayName` is reported as `display_name`.
Class naming strategies are inherited; a subclass can declare its own strategy.

### Resources and partial updates

`@ApiResource` has `readGroups` and `writeGroups` options. Its writes use the
same tagged-fields-only policy as `@WriteGroups`, through `["write"]` when
`writeGroups` is not set. An explicit `writeGroups: []` blocks every input
field, and `writeGroups: "all"` also accepts untagged fields.

`PATCH` updates supplied fields; an absent field keeps its value. Explicit null
sets a nullable field to null. A nested object updates only the fields it
supplies, so fields outside the write context keep their stored values. When
`T` is a class, entries of a `dict<string, T>` field merge by key, and a null
entry removes its key. Lists, sets, other dicts and `money.Money` values are
replaced. This is an in-memory merge, not a recursive database update. `PUT` builds a fresh
entity before applying input. Request schemas for resource PATCH operations do
not require omitted fields.

For code updating an existing instance, use
`serialization.applyInput(instance, data, groups, {"strict": true})` to select
the same explicit write policy. Without `strict`, the helper preserves its
legacy rule allowing untagged fields. Rename and conversion rules still apply.

### Choosing status and headers

Returning a DTO lets the handler's output `@Groups` apply. A response built by
you is already encoded, so select groups in that builder instead:

<!-- doctest:fragment context=controller -->
```gb
@Post("/widgets")
func create(@Body WidgetInput input): gebweb.Response {
    return this.created(input, "/widgets/1", ["read"]);
}
```

`this.json(data, status, groups)` and `this.created(data, location, groups)`
use the shared serializer for names and nested groups. Describe the response
class with `@ApiResponse` when the return type is a response builder; see
[OpenAPI](13-openapi.md). `serialization.normalize(value, groups = [])` exposes
the same conversion for payloads outside a request, including lists and dicts.

### Custom output with `__serialize`

Without output groups, the JSON serializer honors an instance's `__serialize()`
method. The returned dictionary defines its own public names. Explicit output
groups use reflected fields instead, so a custom hook cannot bypass filtering.
Aliases and naming strategies work with group-filtered fields; use those for
ordinary API field naming. A custom output hook does not define typed input or
the class's generated schema. Prefer declared DTO contracts when input, output
and documentation must agree.

## Reference

- `@Groups("a", "b")` or `@Groups(["a", "b"])` on a field: the views it
  belongs to. In a class that tags any field, untagged fields are in no view;
  in a class that tags none, every field is in every view.
- `@Groups(...)` on a handler: the view applied to returned instances.
- `@ApiResource(path, {"readGroups": [...], "writeGroups": [...]})`: defaults
  `["read"]` and `["write"]`.
- `import gebweb.serialization as serialization` for `serialize`,
  `applyInput` and `handlerGroups`.

- `@WriteGroups(...)`: explicit writable-field context on a handler, controller
  or input class. Untagged fields are blocked.
- `@SerializedName("name")`: one field's public input/output name.
- `@NamingStrategy("snake_case")`: class-wide public naming strategy.
- `serialization.normalize(value, groups = [])`: recursively build public data.
