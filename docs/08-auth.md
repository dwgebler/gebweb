# Authentication, JWTs and authorization

<!-- doctest:strict -->

Authentication establishes who is calling; authorization decides what that
caller may do. Gebweb separates the two:

- **Authenticators** turn a request's credentials (a bearer token, an API key,
  a session cookie) into your user object, or reject them.
- **Gates** on routes (`@Auth`, `@RequiresRole`, `@RequiresPermission`, `@Can`)
  stop a request before the handler runs.
- **Policies** decide actions that depend on application data, such as "only
  the owner may edit this document".

Choose the credential to fit the client: sessions for a browser app, JWT
bearer tokens for an API whose tokens come from an issuer, API keys for
service accounts. An application declares its authenticators in the `auth`
section of `config/services.yaml` ([Authenticators](#authenticators)). For a
complete password-login application, see
[Building authentication](40-authentication.md); for verification, password
reset, remember-me and two-factor sign-in, see [Account flows](40a-account-flows.md).

Protecting a route takes three steps:

1. Configure at least one authenticator in the `auth` section, as in the
   examples below. Without one, a protected route answers 500.
2. Put a gate on the handler, or on the controller class for all of its
   routes: `@Auth` for any signed-in caller, or `@RequiresRole`,
   `@RequiresPermission` or `@Can` for a narrower rule ([Gating
   routes](#gating-routes)).
3. Declare a parameter of your user class to receive the caller. The
   parameter alone does not protect the route; the gate does.

## Signed tokens (JWT)

A JWT is a signed set of claims, such as the account id (`sub`), the issuer
(`iss`), the API it is meant for (`aud`) and an expiry (`exp`). With RSA, the
issuer signs with a **private key** and APIs verify with the matching **public
key**, so an API that only verifies tokens never holds the private key.

The `auth` section names the user class handlers receive and a JWT
authenticator. `JWT_PUBLIC_KEY` supplies the verification key, and the
resolver class turns verified claims into a user:

<!-- doctest:file config/services.yaml -->
```yaml
auth:
  user: CurrentUser
  jwt:
    key: "%env(JWT_PUBLIC_KEY)%"
    alg: RS256
    issuer: "https://auth.example"
    audience: orders-api
    resolver: ClaimsUsers
```

<!-- doctest:run -->
```gb
import crypt;
import gebweb;
import io;
import sys;

class CurrentUser {
    string id;
    list<string> roles;

    func CurrentUser(string id, list<string> roles) {
        this.id = id;
        this.roles = roles;
    }
}

@Controller("/account")
class AccountController {
    @Get("/me")
    @Auth
    func me(CurrentUser user): dict<string, any> {
        return {"id": user.id, "roles": user.roles};
    }

    @Get("/admin")
    @RequiresRole("admin")
    func admin(): dict<string, any> {
        return {"area": "admin"};
    }
}

class ClaimsUsers implements gebweb.JwtUserResolver {
    func fromClaims(dict<string, any> claims): ?any {
        return claims["sub"] == "user-42" ? CurrentUser("user-42", ["editor"]) : null;
    }
}

let privatePem = crypt.generateRsaKey(3072);
sys.setenv("JWT_PUBLIC_KEY", crypt.publicKey(privatePem));

let app = gebweb.app();

let claims = {"sub": "user-42", "iss": "https://auth.example", "aud": "orders-api"};
let token = gebweb.jwtIssue(privatePem, claims, 900, {"alg": "RS256", "kid": "key-1"});
let forged = gebweb.jwtIssue(crypt.generateRsaKey(3072), claims, 900, {"alg": "RS256"});

let client = gebweb.TestClient(app);
io.println(client.get("/account/me").status);
io.println(client.request("GET", "/account/me", null, {"Authorization": "Bearer ${token}"}).text());
io.println(
    client.request("GET", "/account/admin", null, {"Authorization": "Bearer ${token}"}).status
);
io.println(client.request("GET", "/account/me", null, {"Authorization": "Bearer ${forged}"}).status);
```

Output:

```text
401
{"id":"user-42","roles":["editor"]}
403
401
```

1. Without credentials, the `@Auth` route answers 401.
2. With the token, the authenticator checks the signature against the public
   key and the configured algorithm, issuer, audience and expiry, and only then
   calls `ClaimsUsers.fromClaims`. The returned `CurrentUser` is injected into
   `me`.
3. The same user lacks the `admin` role, so `/admin` answers 403.
4. A token signed with any other key fails verification: 401.

The resolver is where the application decides whether the account is
allowed in. In a real app it loads the account by the verified `sub`, rejects
missing or disabled accounts, and takes the account's **current** roles from
the database. Returning `null` rejects a token even with a valid signature.
Never take roles from unverified claims or let a request choose them.

The example generates keys on every run and sets `JWT_PUBLIC_KEY` itself so
that it is self-contained. A real issuer generates the key pair once, keeps
the private key out of source control, and gives verifiers only the public
key, here through the environment; `examples/rsa-auth` in the
framework source shows that as three separate scripts. The JWT functions take
PEM **contents**: read key files with `io.readText`.

### Issuing tokens

`gebweb.jwtIssue(key, claims, ttlSeconds, opts = {})` signs the claims and adds
`iat` and, for a positive TTL, `exp`. Claims you pass override those. The
algorithm defaults to HS256 even with an RSA key, so pass `{"alg": "RS256"}`
explicitly; supported algorithms are HS256/384/512 (a random shared secret),
RS256/384/512, ES256/384/512 and EdDSA (a private PEM). Unsigned `none` tokens
are never accepted. `kid` labels the key for rotation.

A string key that is not in PEM form is an HS shared secret when the
algorithm is HS256/384/512, or when `jwtVerify` has no `allowedAlgs`. It must
have at least 32 characters, with at least 8 different characters, or
`jwtIssue`, `jwtVerify`, `jwtAuthenticator` and the `auth.jwt` section throw
`ValueError`. This is the [CSRF secret rule](23-csrf.md). A `bytes` key used
the same way must have at least 32 bytes, with at least 8 different byte
values, or the same calls throw `ValueError`; a key of 32 zero bytes, as an
unset buffer gives, is refused. Generate one with `secrets.randomBytes(32)`.

Issue a token only after checking credentials and loading an active account,
and use that account's id as `sub`. Never expose an endpoint that signs
whatever subject or roles the caller asks for. A token is signed, not
encrypted: anyone holding it can read its claims, so keep secrets out of them.

### Verifying tokens

`gebweb.jwtVerify(key, token, opts = {})` returns the claims, or `null` when
the signature or any configured check fails. `jwtAuthenticator` applies the
same options:

| Option | Meaning |
|--------|---------|
| `allowedAlgs` | Algorithms to accept; required by `jwtAuthenticator`. Always set it. |
| `issuer` | Require this exact `iss`. |
| `audience` | Require `aud` to equal this string, or to be a list containing it. |
| `requiredClaims` | Claims that must be present and non-null; the authenticator defaults to `["sub", "exp"]`. |
| `requireExp` | Reject a token without `exp`; default `true`. Set `false` only for tokens that are meant never to expire. |
| `leewaySeconds` | Tolerance for clock skew on `exp` and `nbf`; default 0. |
| `maxAgeSeconds` | Require `iat` and reject tokens older than this. |

Any other key throws `ValueError` (`jwt.verify: unknown option "audiance"`),
so a misspelt option cannot silently turn a check off. `jwtAuthenticator`
checks its options when it is built, and the `auth.jwt` section rejects an
unknown key when the configuration loads.

A token without `exp` is rejected unless `requireExp` is `false`, and an `exp` in
the past is always rejected. A token issued with a TTL of 0 has no `exp`, so it
only verifies with `{"requireExp": false}`. A valid signature alone does not
show the token was meant for your API, which is why `issuer` and `audience`
matter. The authenticator reads the `Authorization: Bearer` header only, never
a URL or query parameter.
`gebweb.jwt.decode` reads a token without verifying it; never treat decoded
claims as proof of anything.

`gebweb.jwtVerify` does not say why it rejected a token. When the reason
matters, for example to tell a client to refresh an expired token rather than
sign in again, also call the Geblang `crypt.jwtVerifyDetailed(token, key, opts)`
(note the argument order). It returns `{valid, payload, reason}` with codes such
as `expired`, `bad_signature` and `algorithm_not_allowed`; the Geblang manual's
security reference lists them under "Why verification failed". It checks only
the signature, the algorithm and the time claims, not `issuer`, `audience`,
`requiredClaims` or `maxAgeSeconds`, so keep `gebweb.jwtVerify` as the decision
to accept a token.

### Publishing keys: JWKS

A `jwks` section in `config/services.yaml` serves public keys as a JSON Web
Key Set at `/.well-known/jwks.json`, so other services can verify your
tokens. `keys` is a list of `{pem, kid}` entries or a key-set dictionary:

```yaml
jwks:
  keys:
    - pem: "%env(JWT_PUBLIC_KEY)%"
      kid: key-1
```

The route mounts when the file loads, so `gebweb routes` lists it. The `path`
option changes the URL. Never publish a private key.

`jwtVerify` and `jwtAuthenticator` also accept a JWKS dictionary instead of a
PEM and pick the key matching the token's `kid`. Neither fetches it for you:
load the key set from your configured issuer, refresh it on a schedule, and
never from a URL the token names.

To rotate keys, publish the new and old public keys under different `kid`s,
start signing with the new key, and keep the old public key until every token
it signed has expired.

## Authenticators

The `auth` section of `config/services.yaml` names your user class and the
authenticators. Each built-in scheme takes a lookup class by name, which DI
builds at startup, so it can take a repository or a `db.Connection`. The
class's module must be imported before the app is built. A chain that accepts
a session cookie, a bearer token and an API key:

```yaml
session:
  driver: file
  directory: var/sessions
auth:
  user: CurrentUser
  apiKey:
    resolver: KeyUsers
  jwt:
    key: "%env(JWT_PUBLIC_KEY)%"
    alg: RS256
    issuer: "https://auth.example"
    audience: orders-api
    resolver: ClaimsUsers
  session:
    loader: SessionUsers
```

| Key | Reads | Class implements |
|-----|-------|------------------|
| `authenticators` | whatever each class reads | `gebweb.authentication.Authenticator`; see [Custom authenticators](#custom-authenticators) |
| `apiKey` | `X-API-Key`; `header` changes it, `bearer: true` also accepts `Authorization: Bearer` | `gebweb.ApiKeyResolver`: `findByKey(string key): ?any` |
| `jwt` | `Authorization: Bearer` | `gebweb.JwtUserResolver`: `fromClaims(dict<string, any> claims): ?any` |
| `session` | the cookie of the `session` section's store (`geb_sid` by default) | `gebweb.SessionUserLoader`: `load(dict<string, any> session): ?any` |

The chain runs the listed `authenticators`, then `apiKey`, `jwt` and
`session`; [Building authentication](40-authentication.md#configuration)
lists every key. Each authenticator reports one of three outcomes for a
request:

| Outcome | Meaning | Chain |
|---------|---------|-------|
| `absent` | No credentials of its kind. | Try the next authenticator. |
| `rejected` | Credentials present but not accepted. | Remember the rejection; try the next. |
| `authenticated` | Credentials identify an accepted user. | Stop; use this user. |

The first authenticator to accept wins. If none accepts, the request is
rejected when any authenticator rejected, and absent otherwise. A rejected
credential never grants anything, so an expired token does not block a valid
API key in the same request.

Each resolver returns your user class or `null`, loads the account itself, and
rejects disabled or deleted accounts. Store API keys hashed and look the
account up by key. Never log the raw credentials a resolver receives.

`gebweb.useAuth(app, UserClass, authenticators, opts = {})` builds the chain in
code from authenticator values (`jwtAuthenticator`, `apiKeyAuthenticator`,
`sessionAuthenticator`, see the [Reference](#reference)) in any order. It
replaces the `auth` section, and `gebweb doctor` reports the section it
overrides.

[Account flows](40a-account-flows.md) add their own authenticator, which reads
the session they sign users into and the remember-me cookie. Once the flows
are configured it joins the chain without being listed: after the listed
`authenticators` of the `auth` section, or on its own when the app configures
no other authentication.

Authentication runs when a protected route needs it. On a public route, call
`gebweb.authenticate(app, request)` to resolve an optional user;
`request.user()` then returns it or `null`. The decision is made once per
request and shared by every gate and policy check in it.

### Custom authenticators

Implement the `gebweb.authentication.Authenticator` interface (`name()` and
`authenticate(request)`) and list the class under `authenticators`:

```yaml
auth:
  user: Device
  authenticators: [DeviceTokens]
```

<!-- doctest:fragment context=script -->
```gb
import gebweb.authentication as auth;

class Device {
    string id;

    func Device(string id) {
        this.id = id;
    }
}

class DeviceTokens implements auth.Authenticator {
    func name(): string {
        return "device-token";
    }

    func authenticate(gebweb.Request request): auth.AuthResult {
        let token = request.header("X-Device-Token");
        if (token == null) {
            return auth.AuthResult("absent");
        }
        return token == "valid" ? auth.AuthResult("authenticated", Device("sensor-1")) : auth.AuthResult("rejected");
    }
}
```

For a `useAuth` list in code, `auth.CallbackAuthenticator(name, callable)`
wraps a function instead. Names must be unique within a chain. Return `rejected` for bad credentials,
and throw for an infrastructure failure such as an unreachable database, so an
outage can never be mistaken for "try the next authenticator".

### Failure responses

A protected route that fails authentication answers 401 Problem Details, with
`WWW-Authenticate: Bearer` when a JWT authenticator is in the chain. The
`auth` section's `challenge` key replaces that header. The `loginPath` key
sends browsers to the sign-in page instead: a request that prefers HTML gets a
303 redirect to that local path, and API clients keep the 401.

The redirect names the page the browser asked for, so that sign-in can return
to it: a signed-out request for `/account?tab=2` goes to
`/auth/login?return_to=%2Faccount%3Ftab%3D2`. Only a full-page `GET` is named;
a form post, an htmx fragment or an address over 2000 characters goes to plain
`loginPath`. The [account flow routes](40a-account-flows.md#returning-to-the-page-that-was-wanted)
use the address for you. A sign-in page of your own must check that `return_to`
is a path on your site before redirecting to it.

```yaml
auth:
  user: Account
  session:
    loader: SessionAccounts
  loginPath: /auth/login
```

The `onFailure` option replaces the response entirely; it is a callable, so it
is the one case for building the chain in code:

<!-- doctest:fragment context=script -->
```gb
import gebweb.authentication as auth;

class CurrentUser {
    string id;
}

func toLogin(gebweb.Request request, auth.AuthResult result): any {
    return http.redirect("/login", 303);
}

gebweb.useAuth(gebweb.app(), CurrentUser, [], {"onFailure": toLogin});
```

`onFailure` and `loginPath` handle failed authentication only, and
`onFailure` wins when both are set. A signed-in user who lacks a role or fails
a policy still gets 403, never a login redirect. `loginPath` must start with a
single `/`; redirect only to fixed or validated local paths.

### Older registration helpers

`useAuthenticator(app, UserClass, fromClaims)`, `useSessionAuth(app, store,
UserClass, fromSession)` and `useApiKeyAuth(app, UserClass, fromKey)` each
register a single strategy in code and replace the `auth` section. They remain
supported; prefer the section. `useApiKeyAuth` also accepts
`Authorization: Bearer <key>`.

## Gating routes

| Gate | Question | Example |
|------|----------|---------|
| `@Auth` | Is the request authenticated? | Any signed-in account may read `/me`. |
| `@RequiresRole("admin", "owner")` | Does the user have at least one of these roles? | Administrators or owners may enter an admin area. |
| `@RequiresPermission("docs.write", "docs.publish")` | Does the user have every one of these permissions? | Publishing needs both. |
| `@Can("create", "Doc")` | Does the type-level policy allow it? | The user may create documents. |
| `gebweb.authorize(app, request, "update", doc)` | Does the policy allow it on this object? | The user owns this document. |

Gates go on a handler or on the controller class, where they apply to every
route in it. A gate on the handler adds to the class gates.

- Role, permission and `@Can` gates imply `@Auth`.
- A typed user parameter on its own does not protect a route.
- A protected route on an app with no authenticator answers 500, a
  configuration error, rather than letting the request in.
- `@Public` opens routes; see [Public routes](#public-routes).

A subclass of a gated controller keeps the gates of every class it extends,
in its own module or another, for its own routes and the routes it inherits:

- `@Auth` and `@RequiresVerified` from any level apply.
- For `@RequiresRole`, `@RequiresPermission` and `@Can`, the nearest class in
  the chain that declares the decorator supplies it and replaces the classes
  further up. A subclass `@RequiresRole("editor")` replaces a parent's
  `@RequiresRole("admin")`, and a subclass
  `@RequiresPermission("reports.export")` replaces a parent's
  `@RequiresPermission("reports.read")`.

For a protected route, Gebweb runs, in order: request middleware;
authentication (failure: 401); role, permission and `@Can` gates (denial:
403); binding and validation; the handler, which may load an object, answer
404, and call `authorize`.

### Combining gates

<!-- doctest:fragment context=script -->
```gb
class CurrentUser {
    string id;
    list<string> roles;
}

@RequiresRole("editor", "admin")
class PublishingController {
    @Post("/publish")
    @RequiresPermission("docs.write", "docs.publish")
    @Can("create", "Doc")
    func publish(CurrentUser user): dict<string, any> {
        return {"publisher": user.id};
    }
}
```

This route needs an authenticated user who has `editor` **or** `admin`, has
**both** permissions, and passes the `Doc.create` policy.

- Role names from the class and the method form one any-of list: a class
  `@RequiresRole("editor")` plus a method `@RequiresRole("admin")` admits either
  role. Put an admin-only route in its own controller, or use a policy.
- Every permission listed, on the class or the method, is required.
- Every `@Can` must pass.

### Public routes

`@Public` on a handler opens that route in a gated controller: the class gates
do not apply to it.

`@Public` on a controller class opens every handler in it. In a class
hierarchy, the nearest class in the chain, starting at the controller class
and in its own module or another, that carries `@Public` or a gate of its own
decides:

- When it carries `@Public`, every handler is open. The class gates, its own
  or inherited ones, do not apply; only a gate on a handler itself does.
- When it carries a gate, the class gates apply as described in [Gating
  routes](#gating-routes), and a `@Public` further up does not.

A handler with both `@Public` and a gate of its own stops the app at startup.
So does the deciding class when it carries both, the controller class
included. The OpenAPI document marks the same routes as secured.

<!-- doctest:fragment context=script -->
```gb
@Controller("/members")
@Auth
class MembersController {
    @Get("/dashboard")
    func dashboard(): string {
        return "members only";
    }

    @Public
    @Get("/about")
    func about(): string {
        return "anyone";
    }
}
```

On an `@ApiResource` class, `@Public` serves every generated route to anyone;
see [Policies on `@ApiResource` routes](#policies-on-apiresource-routes).

### Roles and permissions

Roles are read from the user's `roles` field and permissions from its
`permissions` field, each a `list<string>`. Change that with an extractor
class named in the `permissions` or `roleExtractor` section, implementing
`gebweb.PermissionExtractor` or `gebweb.RoleExtractor`:

```yaml
permissions:
  extractor: DocPermissions
roleExtractor:
  extractor: UserRoles
```

<!-- doctest:fragment context=script -->
```gb
class CurrentUser {
    string id;
    list<string> roles;
}

class DocPermissions implements gebweb.PermissionExtractor {
    func permissions(any user): list<string> {
        let roles = (user as CurrentUser).roles;
        if (roles.contains("admin")) {
            return ["docs.write", "docs.publish"];
        }
        return roles.contains("editor") ? ["docs.write"] : [];
    }
}

class UserRoles implements gebweb.RoleExtractor {
    func roles(any user): list<string> {
        return (user as CurrentUser).roles;
    }
}
```

A user without a `permissions` field and no extractor has no permissions, so
every permission gate denies. The `permissions`, `roleExtractor` and
`userScope` sections attach to whichever authenticator the app has, and
startup fails, naming the section, when it has none.

| Situation | Response |
|-----------|----------|
| No credentials, or credentials rejected | 401, or the `onFailure` response |
| Authenticated, but a role, permission or policy denies | 403 |
| No policy matches a `@Can` or `authorize` check | 403 |
| The handler finds no such object | 404 |
| Protected route, no authenticator configured | 500 |

## Authorization policies

A policy is a method returning `bool`, marked `@Policy("Type")`. The string
names the subject type and the method name names the action. This app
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

Policy classes are found by discovery when their module is loaded, and built
by the container, so they can take repositories in their constructor. They
are shared across requests: keep request data in method arguments. To register
policies explicitly, use `gebweb.registerPolicies(app, [DocPolicy()])`. The
controller gets the app through its constructor, as
[Dependency injection](06a-dependency-injection.md#lifetimes) describes.

A cached handler can skip its body on a cache hit, and with it any `authorize`
call inside. Leave handlers with instance checks uncached, or invalidate the
cache when ownership changes.

### Policies on `@ApiResource` routes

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

In addition, generated routes call instance policies on a loaded entity:

| Generated operation | Policy method |
|---------------------|---------------|
| GET one entity | `view(user, entity)` |
| GET the list | `view(user, entity)` for each item |
| POST, or PUT to an id with no row | `create(user, entity)` |
| PUT or PATCH an existing row | `update(user, entity)` |
| DELETE | `delete(user, entity)` |

Each is optional: a missing `view` policy leaves GET unrestricted even if
`update` exists. The list leaves out the items `view` denies and then omits
`total`; see [Paging](06-repositories.md#paging). `create` receives the new
entity with the request body applied, before validation and before `save`, so
it can check fields such as an owner id. Generated routes call `create` only
when it takes the entity as well as the user: a one-argument `create(user)` is
the type-level rule that `@Can("create", "Doc")` runs, so the two shapes do not
conflict. A class-level `@Can("create", "Doc")` applies to every generated
route, not only POST. The policy is looked up by the entity's
class name; a policy for a base class does not cover subclasses.

## Browser sessions and CSRF

A browser signs in once and is then identified by a session cookie.

- **Sign in.** The login handler checks the password, then starts a session
  under a new id with
  `session.regenerate(store, response, data, gebweb.sessionCookieOptions(app, request), request)`,
  so a pre-login id cannot carry over. It sets an `HttpOnly` cookie with
  `Secure` and `SameSite` set for your deployment. Other saves (flash
  messages, form state) keep the id.
- **A login that only saves.** A login handler that only calls `store.save`
  is protected too: when a response keeps the session id but the identity
  keys (`user`, `id`, `userId`, `user_id`, `sub`, or the `identityKeys` given
  to `useSession`) changed, Gebweb moves the session to a new id; see
  [Session stores](24a-session-stores.md#rotation-when-the-signed-in-user-changes).
- **Sign out.** Logout calls `store.clear(response, request)`, which expires
  the cookie and, with the database, Redis, file or memory store, deletes the
  server-side session. The encrypted cookie store keeps no server-side
  session, so a copy of the cookie taken earlier stays valid until its `ttl`
  runs out; see
  [Session stores](24a-session-stores.md#encrypted-cookie-store).
- **CSRF.** Because browsers send cookies automatically, every
  state-changing request authenticated by a cookie needs
  [CSRF protection](23-csrf.md), even when the cookie holds a JWT.

[Building authentication](40-authentication.md) walks through a complete
login, and the [event-booking tutorial](38-tutorial-event-booking.md) shows
sessions with forms.

## OpenAPI security schemes

The generated OpenAPI document lists security schemes for the built-in
authenticators in the chain (bearer JWT, API key with its header name, session
cookie with its cookie name) and marks protected operations. For custom
credentials, describe the scheme yourself in a `securitySchemes` section:

```yaml
securitySchemes:
  deviceToken:
    type: apiKey
    in: header
    name: X-Device-Token
    default: true
```

`default: true` makes it the default for protected operations. Without any
scheme, protected operations carry `x-authentication-required: true`. See
[OpenAPI and SwaggerUI](13-openapi.md).

## Reference

| API | Purpose |
|-----|---------|
| `auth`, `permissions`, `roleExtractor`, `userScope`, `jwks`, `securitySchemes` sections | Configure authentication; see [Hook sections](29-services-yaml.md#hook-sections). |
| `gebweb.useAuth(app, UserClass, authenticators, opts = {})` | The `auth` section in code; `opts`: `onFailure`, `challenge`, `securitySchemes`, `defaultScheme`. |
| `gebweb.jwtAuthenticator(key, fromClaims, opts)` | Bearer JWT; options as in the verification table. |
| `gebweb.apiKeyAuthenticator(fromKey, opts = {})` | API key; `opts`: `header`, `bearer`. |
| `gebweb.sessionAuthenticator(store, fromSession)` | Session cookie. |
| `gebweb.authenticate(app, request): AuthResult` | Resolve the user on a public route. |
| `gebweb.jwtIssue(key, claims, ttlSeconds, opts = {})` / `gebweb.jwtVerify(key, token, opts = {})` | Sign and verify tokens. |
| `gebweb.useJwks(app, keys, opts = {})` | Publish public keys. |
| `gebweb.usePermissions(app, fn)` / `gebweb.useRoleExtractor(app, fn)` | Read permissions and roles from your user. |
| `gebweb.useUserScope(app, fn)` | The user id used to partition caches; see [Caching](10-caching.md#authenticated-routes). |
| `gebweb.can(app, request, action, subject)` / `gebweb.authorize(...)` | Ask or enforce a policy. |
| `gebweb.registerPolicies(app, policies)` | Register policy instances explicitly. |
| `gebweb.useSecurityScheme(app, name, definition, setAsDefault)` | Add an OpenAPI security scheme. |
| `@Auth`, `@RequiresRole(...)`, `@RequiresPermission(...)`, `@Can(action, type)`, `@Policy(type)` | Gates and policy methods. |
| `@Public` | Opens a handler in a gated controller, every handler of a controller class, or every route of an `@ApiResource`. |
| `@RequiresVerified` | Implies `@Auth`; 403 for a user whose email address is unverified. Needs [account flows](40a-account-flows.md#email-verification). |
