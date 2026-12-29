# OpenAPI and SwaggerUI

<!-- doctest:strict -->

OpenAPI is a standard way to describe an HTTP API as a JSON document. Gebweb
builds an OpenAPI 3.1 document from your routes, handler types and decorators,
so you do not write it by hand. Use it to try an API in the browser with
SwaggerUI, generate a client, or check that a response change has not silently
changed the public contract. The JSON is served at `/openapi.json`; the
interactive page is at `/docs` when enabled.

| You want to | See |
|---|---|
| Get a document from your handlers | [Start with typed handlers](#start-with-typed-handlers) |
| Set the title, version and description | [Customising the spec](#customising-the-spec) |
| Describe one operation | [Operation-level metadata](#operation-level-metadata) |
| Know which schema a type produces | [Schema inference](#schema-inference) |
| Declare error responses | [Documenting error responses](#documenting-error-responses) |
| Turn `/docs` on or off | [Choosing which routes to mount](#choosing-which-routes-to-mount) |
| Protect the docs | [Hiding the docs in production](#hiding-the-docs-in-production) |
| Describe API keys or tokens | [Security schemes](#security-schemes) |
| Write the document to a file | [Spec access from code](#spec-access-from-code), [`gebweb openapi`](15-cli.md#gebweb-openapi) |

## Start with typed handlers

Declare the JSON shapes as classes. Here the input and output are separate:
the client supplies a name, while the server assigns an identifier.

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.errors as errors;
import io;
import json;

class UserInput {
    @Assert.notBlank
    string name;
}

class User {
    string id;
    string name;

    func User(string id, string name) {
        this.id = id;
        this.name = name;
    }
}

@Controller("/users")
@Tag("Users")
class UserController extends gebweb.Controller {
    @Get("/{id}")
    @Summary("Get a user")
    @OperationId("getUser")
    @ApiResponse(404, "Not found", schema: errors.Problem)
    func get(string id): User {
        if (id != "u1") {
            this.notFound("user not found");
        }
        return User(id, "Ada");
    }

    @Post("")
    @ApiResponse(201, "Created", schema: User)
    func create(UserInput input): gebweb.Response {
        return this.created(User("u2", input.name), "/users/u2");
    }
}

let app = gebweb.app([], {"docs": true});
gebweb.setInfo(app, {"title": "Users API", "version": "1.0.0"});
let client = gebweb.TestClient(app);
let spec = client.get("/openapi.json").json();
let getUser = spec["paths"]["/users/{id}"]["get"];
let create = spec["paths"]["/users"]["post"];

io.println("${spec["openapi"]} ${spec["info"]["title"]}");
io.println("${getUser["operationId"]} ${getUser["summary"]}");
io.println(json.stringify(getUser["responses"]["200"]["content"]["application/json"]["schema"]));
io.println(json.stringify(create["requestBody"]["content"]["application/json"]["schema"]));
io.println(getUser["responses"]["404"]["content"].keys()[0]);
io.println(client.get("/users/u1").json()["name"]);
```

Output:

```text
3.1.0 Users API
getUser Get a user
{"$ref":"#/components/schemas/User"}
{"$ref":"#/components/schemas/UserInput"}
application/problem+json
Ada
```

The empty controller list enables `@Controller` discovery. `TestClient` loads
the registered routes and asks for the same spec the server serves. In an
application, make these settings in the `build` factory before calling `gebweb.cli`;
see [Getting started](01-getting-started.md) for the entry point and configuration
pattern.

## Customising the spec

`gebweb.setInfo(app, info)` merges keys into the `info` object and returns the
app. A later value replaces the earlier value for that key. The initial
`info` is `{"title": "Gebweb API", "version": "0.1.0"}`.

| Common `info` key | Initial value | Effect |
|-------------------|---------------|--------|
| `title` | `Gebweb API` | API title; also used as the SwaggerUI page title. |
| `version` | `0.1.0` | Your API's version, independent of the framework version. |
| `description` | Absent | API description passed through into the document. |

Other keys are passed through unchanged. Keep API descriptions and deployment
addresses in configuration rather than editing the generated JSON.

## Operation-level metadata

| Decorator | Where it applies | Generated field |
|-----------|------------------|-----------------|
| `@Summary("text")` | Handler | `summary`; omitted when not set. |
| `@Description("text")` | Handler or parameter | Operation or parameter `description`; a body parameter describes `requestBody`. |
| `@Tag("name")` | Handler, then controller | `tags`; otherwise the controller name without a trailing `Controller`. |
| `@OperationId("id")` | Handler | `operationId`; omitted when not set. |
| `@Deprecated` | Handler or controller | `deprecated: true`. A supplied date also becomes `x-sunset`. |
| `@ApiResponse(status, description, schema: Class)` | Handler | Adds or updates an entry in `responses`; multiple annotations are allowed. |

Choose explicit, stable operation identifiers when generated clients depend on
them. See [Routing](02-routing.md) for versioned routes and deprecation headers.
Unknown decorators remain general metadata; they are not rejected at startup.

## Schema inference

| Declared type | Generated schema |
|---------------|------------------|
| `string`, `int`, `float` / `decimal`, `bool` | `string`, `integer`, `number`, `boolean` respectively. |
| `bytes` | String with `contentEncoding: base64`. |
| `?T` for a primitive, `list<T>`, `set<T>` or class | Nullable primitive/container type, or `oneOf` with a class reference and null. |
| User class | Reference to `components.schemas`, including inherited fields and referenced field classes. |
| `list<T>` or `set<T>` | Array with an element schema. |
| Bare `list` or `set` | Array without an item schema. |
| `dict` / `dict<K, V>` or `any` used as a schema | Object with additional properties allowed. |

Primitive containers keep their element types through nesting and nullability:

<!-- doctest:run -->
```gb
import gebweb.openapi as openapi;
import io;
import json;

io.println(json.stringify(openapi.schemaFor("set<int>")));
io.println(json.stringify(openapi.schemaFor("?set<?int>")));
io.println(json.stringify(openapi.schemaFor("list<set<string>>")));
```

Output:

```text
{"type":"array","items":{"type":"integer"}}
{"type":["array","null"],"items":{"type":["integer","null"]}}
{"type":"array","items":{"type":"array","items":{"type":"string"}}}
```

Handler class references are resolved in their declaring module, including
import aliases. Components normally use the bare class name (`User`). When two
modules contribute classes with the same name, both component names become
`module.Class` to keep them distinct.

Non-nullable class fields are listed as required. `@Assert` rules validate
requests, but they are not translated into schema constraints such as
`minLength` or `pattern`. Field doc comments are not currently emitted as
property descriptions. Do not infer a validation guarantee from an absent
constraint in the spec; see [Validation](05-validation.md).

### Documenting error responses

A `void` handler infers a 204 response. Other handlers infer 200; a typed class
or primitive return documents its body, while `gebweb.Response` (or any other
built-in class), `any` and dict returns leave the body schema unspecified. Use
`@ApiResponse` when returning a response object with a known body, as the 201
example above does.

Without `schema`, an annotation changes the description and preserves an
inferred body schema at that status. An explicit class replaces that status's
content schema. An annotation for another status adds an entry; it does not
remove the inferred success response or change the actual HTTP status.

`schema:` takes a user class reference, including an imported class. A string,
dict, interface, enum, function or null raises `ValueError` when building the
spec. Explicit classes include inherited fields and nested classes.

`errors.Problem` and its subclasses use `application/problem+json`; other
classes use `application/json`. The Problem schema exposes `type`, `title`,
`status` and `detail`, projecting its source field `typeUri` to `type` on the
wire. Use an `HttpException` or a controller's error helpers to emit the actual
response; do not serialize a bare Problem instance as an error body. See
[Errors](04-responses.md#errors) and `examples/response_schemas.gb`.

To verify that responses match these declarations, use
[contract tests](14-testing.md#contract-tests-against-openapi).

## SwaggerUI mount

SwaggerUI fetches the spec from `/openapi.json` and uses `info.title` as its page
title. Configure it during app construction; changes to application source
still need the normal restart.

### Choosing which routes to mount

Options belong to `gebweb.app(controllers, opts)`, not to `setInfo`:

| Option | Type | Default | Effect |
|--------|------|---------|--------|
| `docs` | `bool` | Environment policy below | Shared fallback for both docs routes. |
| `openapi` | `bool` | `docs`, then environment policy | Whether `/openapi.json` is mounted. |
| `swaggerUi` | `bool` | `docs`, then environment policy | Whether `/docs` is mounted; always disabled when OpenAPI is disabled. |

An explicit option wins over `docs`, which wins over the environment default:

- **`GEBWEB_DOCS`** set to `off`, `false`, `no` or `0` disables the routes;
  another nonempty value enables them.
- **`GEBWEB_ENV`** decides without that override. The routes are mounted only
  when it is explicitly `dev` (or `development`) or `test`. An unset
  `GEBWEB_ENV`, which the configuration treats as production, does not mount
  them, nor does `prod` or any other value; pass `{"docs": true}` to mount them
  anyway.
- **`gebweb dev`** sets `GEBWEB_ENV=dev` for the app unless it is already set,
  so the routes are mounted in the local loop ([CLI](15-cli.md#gebweb-dev)).

An enabled spec is public unless protected with a docs guard.

<!-- doctest:run -->
```gb
import gebweb;
import io;

let hidden = gebweb.TestClient(gebweb.app([], {"docs": false}));
io.println([hidden.get("/openapi.json").status, hidden.get("/docs").status]);
let specOnly = gebweb.TestClient(gebweb.app([], {"openapi": true, "swaggerUi": false}));
io.println([specOnly.get("/openapi.json").status, specOnly.get("/docs").status]);
```

Output:

```text
[404, 404]
[200, 404]
```

### Offline assets in a built binary

When serving source, SwaggerUI loads its CSS and JavaScript from a pinned
`swagger-ui-dist` version on the jsDelivr CDN. The `<link>` and `<script>` tags
carry Subresource Integrity hashes for exactly those files, so the browser
refuses a modified copy. The page still depends on the CDN being reachable.
`gebweb build` downloads the pinned assets once into the user cache, embeds
them, and serves them from local `/docs/...` routes so the built docs page can
work offline. Those local assets use the same docs guard as the page and spec.

`gebweb build --no-swagger` skips embedding. Use it when the built-in UI is
disabled or you provide its assets yourself; an enabled built-in page still
points at local assets in a built binary. See [CLI](15-cli.md).

## Hiding the docs in production

If you enable docs in production, protect them with a guard. It applies to
the page, the JSON spec and the bundled assets. A guard class implements
`gebweb.DocsGuard` and is named in the `docsAuth` section; DI builds it, so it
can take its credentials as a parameter:

<!-- doctest:file config/services.yaml -->
```yaml
parameters:
  docs.key: "%env(DOCS_KEY)%"
docsAuth:
  guard: DocsKeyGuard
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import sys;

class DocsKeyGuard implements gebweb.DocsGuard {
    string key;

    func DocsKeyGuard(@Param("docs.key") string key) {
        this.key = key;
    }

    func deny(gebweb.Request request): ?dict<string, any> {
        if (request.header("X-Docs-Key") == this.key) {
            return null;
        }
        return {"status": 403, "headers": {"Content-Type": "text/plain"}, "body": "Forbidden"};
    }
}

sys.setenv("DOCS_KEY", "example-only");
let client = gebweb.TestClient(gebweb.app([], {"docs": true}));
io.println(client.get("/docs").status);
io.println(client.request("GET", "/docs", null, {"X-Docs-Key": "example-only"}).status);
io.println(
    client.request("GET", "/openapi.json", null, {"X-Docs-Key": "example-only"}).json()["openapi"]
);
```

Output:

```text
403
200
3.1.0
```

The example sets `DOCS_KEY` itself; an application takes it from the
environment or a `%secret(...)%` marker.

The built-in guards are functions, which a section cannot name, so they are
the case for `useDocsAuth` in code, before `gebweb.cli` or the first request.
A `useDocsAuth` call replaces the section:

<!-- doctest:fragment context=app -->
```gb
gebweb.useDocsAuth(app, gebweb.basicAuthGuard("docs", sys.getenv("DOCS_PASSWORD") ?? ""));
```

| Guard | Result when denied |
|-------|--------------------|
| `basicAuthGuard(user, password)` | 401 with an HTTP Basic challenge for missing, malformed or wrong credentials; user and password are compared in constant time. |
| `bearerTokenGuard(expected)` | 401 with a Bearer challenge for a missing or wrong shared token, compared in constant time. |
| `requireAppAuth(app, requiredRoles = [])` | 401 without an authenticated user, 403 if none of the required roles match. Auth must already be configured. |

A guard function receives a `gebweb.Request` and returns null to continue or
a response dict to deny access, like a `DocsGuard`'s `deny`.

### SwaggerUI with CSRF protection

With CSRF protection on (a `csrf` section), a successful `/docs` request issues
the CSRF cookie and embeds its token in the page's request interceptor.
SwaggerUI sends `X-CSRF-Token` on "Try it out" requests; it does not need to
read the HttpOnly cookie in JavaScript. A rejected docs guard does not issue the
token.

The in-process client does not keep a browser cookie jar, so this test sends
both the cookie and header explicitly:

<!-- doctest:file config/services.yaml -->
```yaml
csrf:
  secret: "%env(CSRF_SECRET)%"
```

For this example a `.env` file supplies a placeholder `CSRF_SECRET`; a
deployment sets a real value in the environment:

<!-- doctest:file .env -->
```text
CSRF_SECRET=example-only-csrf-secret-0123456789
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Note {
    string text;
}

@Controller("/notes")
class NoteController {
    @Post("")
    func save(Note note): Note {
        return note;
    }
}

let client = gebweb.TestClient(gebweb.app([], {"docs": true}));
let page = client.get("/docs");
let setCookie = page.headers["Set-Cookie"];
string cookie = (setCookie instanceof list ? (setCookie as list<any>)[0] : setCookie) as string;
cookie = cookie.split(";")[0];
string token = cookie.substring("geb_csrf=".length());

io.println(client.post("/notes", {"text": "hi"}).status);
let result = client.request("POST", "/notes", {"text": "hi"}, {
    "Cookie": cookie,
    "X-CSRF-Token": token,
});
io.println(result.status);
io.println(page.text().contains("X-CSRF-Token"));
io.println(result.json()["text"]);
```

Output:

```text
403
200
true
hi
```

For forms and other clients, see [CSRF](23-csrf.md).

## Security schemes

Schemes describe credentials to API clients; declaring a scheme does not
install an authenticator. Configure authentication first, then name and
describe the scheme in the `securitySchemes` section of
`config/services.yaml`. This app authenticates API keys and publishes their
scheme as `serviceKey`:

<!-- doctest:file config/services.yaml -->
```yaml
auth:
  user: CurrentUser
  apiKey:
    resolver: ServiceKeys
securitySchemes:
  serviceKey:
    type: apiKey
    in: header
    name: X-API-Key
    default: true
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import json;

class CurrentUser {
    string id = "u1";
}

class ServiceKeys implements gebweb.ApiKeyResolver {
    func findByKey(string key): ?any {
        return key == "example-only" ? CurrentUser() : null;
    }
}

@Controller("/private")
class PrivateController {
    @Get("/me")
    @Auth
    func me(CurrentUser user): CurrentUser {
        return user;
    }
}

let client = gebweb.TestClient(gebweb.app([], {"docs": true}));
let spec = client.get("/openapi.json").json();

io.println(json.stringify(spec["paths"]["/private/me"]["get"]["security"]));
io.println(spec["components"]["securitySchemes"]["serviceKey"]["in"]);
io.println(client.get("/private/me").status);
io.println(client.request("GET", "/private/me", null, {"X-API-Key": "example-only"}).json()["id"]);
```

Output:

```text
[{"serviceKey":[]}]
header
401
u1
```

A definition is passed through as supplied. Without a section, the `auth`
section's schemes publish their own: `jwt` as `bearerAuth` (HTTP bearer, JWT
format), `apiKey` as `apiKeyAuth` with its header name and `session` as
`cookieAuth` with the session store's cookie name. With no default, the
published schemes are alternatives. A custom authenticator without a scheme
marks gated operations with `x-authentication-required` instead.

### Configuration

The `securitySchemes` section of `config/services.yaml` maps scheme names to
their definitions, as `useSecurityScheme` takes them; `default: true` marks the
default scheme, and more than one default fails when the file loads. The schemes
are checked when the file loads and registered on the authenticator at startup,
so the section needs an authenticator from the `auth` section or code. In code,
`useSecurityScheme(app, name, definition, setAsDefault)` registers one scheme
and replaces the whole section. See
[Hook sections](29b-configuration-sections.md#hook-sections).

Role, permission and policy gates mark an operation as requiring authentication;
the required roles are not expressed as bearer scopes. The injected user is not
documented as a client-supplied parameter. For the full authentication
contracts, see [Authentication](40-authentication.md) and
[Auth and permissions](08-auth.md).

## Spec access from code

`gebweb.routes(app)` ensures controller discovery and returns the route
metadata. Use the builder when exporting a spec for a client-generation or
contract-checking job, including when the HTTP docs routes are disabled:

<!-- doctest:fragment context=app -->
```gb
import gebweb.openapi as openapi;
import json;

let spec = openapi.build(app.info, gebweb.routes(app), app.auth);
io.writeText("openapi.json", json.stringify(spec));
```

Keep this generated file out of hand-edited source. Rebuild it from the same
configured app you deploy, so auth schemes and discovered controllers agree.
[`gebweb openapi`](15-cli.md#gebweb-openapi) writes the same document from the
command line, as JSON or YAML.

## Reference

| API | Purpose |
|-----|---------|
| `gebweb.setInfo(app, info): GebwebApp` | Merge OpenAPI `info` values. |
| `gebweb.app(controllers = [], opts = null): GebwebApp` | Construct the app; `docs`, `openapi` and `swaggerUi` control mounts. |
| `gebweb.useSecurityScheme(app, name, definition, setAsDefault): GebwebApp` | Register a security scheme after configuring authentication. |
| `docsAuth` section / `gebweb.useDocsAuth(app, guard): GebwebApp` | Protect `/docs`, `/openapi.json` and bundled assets with a `DocsGuard` class, or a guard function in code. |
| `gebweb.basicAuthGuard(user, password): callable` | Build an HTTP Basic docs guard. |
| `gebweb.bearerTokenGuard(expected): callable` | Build a shared-token docs guard. |
| `gebweb.requireAppAuth(app, requiredRoles = []): callable` | Reuse app authentication, optionally requiring any listed role. |
| `gebweb.openapi.build(info, routes, auth): dict<string, any>` | Build the OpenAPI document from route metadata. |
| `gebweb.openapi.schemaFor(typeName): dict<string, any>` | Map a declared type name to a schema. |

## Serialization contracts

[Serialization groups](07-serialization-groups.md) choose which fields a handler
sends or accepts. The document follows them:

- **Names.** Declared field aliases and class naming strategies appear in schema
  property names.
- **Requests.** An explicit `@WriteGroups` context produces a request schema
  containing only permitted tagged fields. Method write contexts override
  controller defaults.
- **Responses.** A handler's output `@Groups` produces a separate response view
  for its success responses. `@ApiResponse` schemas for error statuses, such as
  `errors.Problem`, stay ungrouped because error bodies are not filtered.
- **Nested and inherited fields** follow the same contract.
- **Resources.** Resource read/write contexts are also represented, and resource
  PATCH request fields are optional.
- **Untagged fields.** The full component schema named after a class that tags
  any field with `@Groups` leaves out its fields without `@Groups`, as every
  group view does. A handler without `@Groups` that returns such a class still
  sends those fields, so give it a group set.

See [Serialization groups](07-serialization-groups.md) for a complete example.
