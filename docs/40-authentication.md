# Building authentication

<!-- doctest:strict -->

Use Geblang 1.58.0 or later with Gebweb 1.21.0.

Authentication has several steps: verify a credential, identify the account,
check that it is still active, then enforce access rules. A JWT handles only
part of that process. This guide builds a JWT API with one configured account,
then shows asymmetric keys and extension hooks. See
[Authentication and roles](08-auth.md) for the API reference.

| You want to | See |
|---|---|
| Build a JWT login step by step | [The application](#the-application) |
| Understand what the login route does | [What happens at login](#what-happens-at-login) |
| Check the account behind a token | [Verification is followed by account lookup](#verification-is-followed-by-account-lookup) |
| Choose between a shared secret and a key pair | [Shared secrets versus asymmetric keys](#shared-secrets-versus-asymmetric-keys) |
| Decide between sessions and tokens | [Sessions, token storage and logout](#sessions-token-storage-and-logout) |
| Look up the `auth` section | [Configuration](#configuration) |
| Add password reset, two-factor or lockout | [Account flows](40a-account-flows.md) |
| Sign in with Google or GitHub | [OIDC](33-oidc.md) |

## The application

The application has a login route that verifies a password and issues a
token, and two protected routes. Its configuration names the user class and
a JWT authenticator whose resolver class turns verified claims into the
account; the credentials come from the environment:

<!-- doctest:file config/services.yaml -->
```yaml
parameters:
  auth.username: "%env(AUTH_USERNAME)%"
  auth.passwordHash: "%env(AUTH_PASSWORD_HASH)%"
  auth.signingKey: "%env(JWT_SECRET)%"
auth:
  user: CurrentUser
  jwt:
    key: "%env(JWT_SECRET)%"
    alg: HS256
    issuer: example-auth
    audience: example-api
    resolver: AccountClaims
security: {}
```

Set `AUTH_USERNAME`, `AUTH_PASSWORD_HASH` (from `crypt.passwordHash`) and a
random `JWT_SECRET` of at least 32 characters with at least 8 different
characters, for example from `secrets.randomBase64(48)`; a weaker secret fails
startup. Never place the password, hash or signing key in
committed source or a public configuration file; a missing variable fails
startup, naming it. The application uses one configured account to keep the
entire flow visible. A real application supplies a user repository instead.

### `src/security_app.gb`

The controller and the resolver take their settings as `@Param` constructor
arguments. `build` checks them before the app serves, and the password hash
and signing key stay on the server:

<!-- doctest:file security_app.gb -->
```gb
module security_app;
import crypt;
import gebweb;
import gebweb.errors as errors;
import http;

export class CurrentUser {
    string id;
    string name;
    list<string> roles;
    func CurrentUser(string id, string name) {
        this.id = id;
        this.name = name;
        this.roles = ["user"];
    }
}

export class AccountClaims implements gebweb.JwtUserResolver {
    string username;

    func AccountClaims(@Param("auth.username") string username) {
        this.username = username;
    }

    func fromClaims(dict<string, any> claims): ?any {
        if (claims["sub"] != "account-1") {
            return null;
        }
        return CurrentUser("account-1", this.username);
    }
}

class LoginInput {
    string username;
    string password;
}

@Controller("")
class AuthController {
    string username;
    string passwordHash;
    string signingKey;

    func AuthController(@Param("auth.username") string username, @Param("auth.passwordHash") string passwordHash, @Param("auth.signingKey") string signingKey) {
        this.username = username;
        this.passwordHash = passwordHash;
        this.signingKey = signingKey;
    }

    @Post("/login")
    @RateLimit(2, 5)
    func login(LoginInput input): http.Response {
        bool passwordValid = crypt.passwordVerify(input.password, this.passwordHash);
        if (input.username != this.username || !passwordValid) {
            throw errors.UnauthorizedError("invalid credentials");
        }
        let token = gebweb.jwtIssue(
            this.signingKey,
            {"sub": "account-1", "iss": "example-auth", "aud": "example-api"},
            900
        );
        return http.response({
            "status": 200,
            "headers": {"Cache-Control": "no-store"},
            "body": {"access_token": token, "token_type": "Bearer", "expires_in": 900},
        });
    }

    @Get("/me")
    @Auth
    func me(CurrentUser user): CurrentUser {
        return user;
    }

    @Get("/admin")
    @RequiresRole("admin")
    func admin(): string {
        return "admin";
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let app = gebweb.app([], opts);
    string username = gebweb.getParameter(app, "auth.username") as string;
    string passwordHash = gebweb.getParameter(app, "auth.passwordHash") as string;
    string signingKey = gebweb.getParameter(app, "auth.signingKey") as string;
    if (username.trim().isEmpty() || passwordHash.trim().isEmpty() || (signingKey as bytes).length() < 32) {
        throw ValueError("configure a username, password hash and signing key of at least 32 bytes");
    }
    gebweb.after(app, func(gebweb.Request request, http.Response response): http.Response {
        return response.withHeader("Cache-Control", "no-store");
    });
    return app;
}
```

This runnable check sets temporary test credentials and never prints a token.
It exercises the public login, identity and role gates:

<!-- doctest:run -->
```gb
import crypt;
import gebweb;
import io;
import security_app;
import sys;

sys.setenv("AUTH_USERNAME", "ada");
sys.setenv("AUTH_PASSWORD_HASH", crypt.passwordHash("example-only-password"));
sys.setenv("JWT_SECRET", "example-only-signing-key-at-least-32-bytes");
let client = gebweb.TestClient(security_app.build());
io.println(client.get("/me").status);
io.println(client.post("/login", {"username": "ada", "password": "wrong"}).status);
let login = client.post("/login", {"username": "ada", "password": "example-only-password"});
io.println(login.status);
io.println(login.headers["Cache-Control"]);
io.println(login.json()["token_type"]);
io.println(login.json()["expires_in"]);
let headers = {"Authorization": "Bearer " + (login.json()["access_token"] as string)};
let me = client.request("GET", "/me", null, headers);
io.println(me.status);
io.println(me.json()["name"]);
io.println(client.request("GET", "/admin", null, headers).status);
io.println(client.request("GET", "/me", null, {"Authorization": "Bearer broken"}).status);
```

```text
401
401
200
no-store
Bearer
900
200
ada
403
401
```

The entry point checks CLI arguments before anything reads the credentials.
Use the standard `--host` / `--port` flags or `GEBWEB_HOST` / `GEBWEB_PORT` to
change the loopback address.

### `src/main.gb`

<!-- doctest:file main.gb -->
```gb
module main;
import gebweb;
import gebweb.cli as cli;
import security_app;

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "authentication"});
    gebweb.cli(security_app.build(), {"name": "authentication", "host": "127.0.0.1"});
    return 0;
}
```

`--help` and `--version` can exit before credentials are loaded. This
application has no database or other handle to close; the CLI supplies
graceful request draining.

The `examples/authentication` application in the framework repository is
this application, with tests, a README covering credential generation and a
`verify.sh` that exercises real HTTP and built binaries.

## What happens at login

The public `POST /login` route accepts a typed username/password body. It uses
`crypt.passwordVerify` against the stored password hash. It verifies the password
even when the username is wrong and returns the same generic failure either
way. Do not return details such as "account exists" or "password was wrong".

After successful credential verification, the handler issues a 15-minute token
using trusted `sub`, `iss` and `aud` values. `sub` is a stable account identifier,
`iss` identifies the issuer and `aud` identifies the intended consumer. The
response includes `access_token`, `token_type: Bearer` and `expires_in: 900`,
with `Cache-Control: no-store`. The app also sets `no-store` on other responses.

`jwtIssue` adds `iat` and, for a positive TTL, `exp`. Supplied claims can override
those generated values. Build the claims from trusted server data, rather than
passing a client-supplied dictionary to the issuer. A zero or negative TTL omits
the generated expiry, and `jwtVerify` rejects tokens without an expiry unless
called with `{"requireExp": false}`.

The client sends the token on subsequent requests:

```http
GET /me HTTP/1.1
Authorization: Bearer <access_token>
```

The example uses `@RateLimit(2, 5)`: a bucket with two tokens per second and a
burst of five, keyed by IPv4 address or IPv6 /64 network. IPv6 clients sharing a
/64 consume the same bucket. This is an in-process limit. In production, combine
request and account-aware limits using shared storage when there are several app
instances. Use HTTPS; a password or bearer token sent over unencrypted HTTP can
be stolen.

## Verification is followed by account lookup

The `auth` section registers `CurrentUser` with a JWT authenticator. Its
verification policy is explicit:

| Setting | Example value | Effect |
|---------|---------------|--------|
| `alg` / `allowedAlgs` | `HS256` | Only accept this signature algorithm; `alg` becomes `allowedAlgs: [alg]`. Required. |
| `issuer` | `example-auth` | Require this exact `iss`. |
| `audience` | `example-api` | Require this `aud`, or membership in an audience list. |
| `requiredClaims` | Default `["sub", "exp"]` | Require identity and expiry; keep these defaults for this flow. |
| `leewaySeconds` | Default `0` | Tolerance for expiry and not-before checks. |

For HS256, `key` is the same random secret used to sign. The allow-list,
signature, claim types, issuer, audience, expiry and optional `nbf` checks run
before the resolver:

- Expiry and subject are required by default.
- `iat` must be an integer if present. Checking its age requires
  `maxAgeSeconds`, which this example does not configure.

The resolver class loads the account using `sub`, returns `null` for a deleted
or disabled account, and returns an instance of `CurrentUser` otherwise.

The example recognizes its configured account and obtains its roles from server
code. In an application, load those roles from trusted account data. Accepting
client-supplied roles at login would let the client choose its privileges.
Loading current roles also avoids waiting for token expiry after a role change.

`@Auth` requires a user; `@RequiresRole("admin")` also requires an admin role.
The user parameter is injected by its resolved class identity, including when
the account class is imported through an alias. The handler can also read
`request.user()`.

A missing or invalid token produces 401. A valid token for a user without the
required role produces 403. This is why `/admin` returns 403 for the example's
ordinary account even after a successful login.

## Shared secrets versus asymmetric keys

For complete key-generation, RSA issuance, verification and API scripts, see
[RSA JWTs in the main authentication chapter](08-auth.md#signed-tokens-jwt).

With HMAC, every verifier knows the signing secret and can mint tokens. That is
suitable when issuance and verification belong to the same trust boundary.

With RSA, ECDSA or EdDSA, the issuer holds a private key while API consumers need
only a public key. For example, generate an RSA key pair outside the application:

```sh
umask 077
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out jwt-private.pem
openssl pkey -in jwt-private.pem -pubout -out jwt-public.pem
```

Load production PEM files through your configuration/secret provider. This
runnable example generates throwaway keys, signs with RS256 and verifies using
only the public key:

<!-- doctest:run -->
```gb
import crypt;
import gebweb;
import io;

string privatePem = crypt.generateRsaKey(3072);
string publicPem = crypt.publicKey(privatePem);
let claims = {"sub": "account-1", "iss": "example-auth", "aud": "example-api"};
string token = gebweb.jwtIssue(privatePem, claims, 900, {"alg": "RS256", "kid": "example-key"});
let policy = {
    "allowedAlgs": ["RS256"],
    "issuer": "example-auth",
    "audience": "example-api",
    "requiredClaims": ["sub", "exp"],
};
let verified = gebweb.jwtVerify(publicPem, token, policy) as dict<string, any>;
io.println(verified["sub"]);
string forged = gebweb.jwtIssue(crypt.generateRsaKey(3072), claims, 900, {"alg": "RS256"});
io.println(gebweb.jwtVerify(publicPem, forged, policy) == null);
```

```text
account-1
true
```

Configure consumers with the public key and `allowedAlgs: ["RS256"]`. Do not
include HMAC algorithms in an asymmetric verification policy. ECDSA uses the
appropriate EC key and ES algorithm; EdDSA uses an Ed25519 key.

For rotation, distribute a JWKS containing both current and retiring public
keys, each with a unique `kid`. New tokens use the current private key and its
`kid`; consumers select the matching public key. Keep the old public key until
its tokens have expired, including permitted clock tolerance. `useJwks` can
publish this set, while `jwtAuthenticator` accepts an already loaded JWK/JWKS
dictionary as its verification key. Replace configuration during a controlled
restart or deployment; registration is not a concurrent key-management API.

The JWT helper does not fetch keys or trust token-provided URLs. For an external
identity provider, use trusted issuer configuration and deliberate key retrieval;
see [OIDC](33-oidc.md). An OIDC ID token and an API access token have different
purposes and must not be accepted interchangeably just because both are JWTs.

## Sessions, token storage and logout

For browser-rendered applications, server-side sessions are often simpler than
JWTs:

- Set HttpOnly, Secure and appropriate SameSite cookie attributes.
- Rotate session identifiers at login with `session.regenerate`. Gebweb also
  rotates a plain save that changes the signed-in user.
- Invalidate server-side sessions at logout with `store.clear`. The encrypted
  cookie store only expires the cookie in that browser; use a short `ttl` or a
  server-side store when a session must be revocable.
- Validate CSRF tokens on state-changing requests.

See [CSRF](23-csrf.md) and the
[event-booking tutorial](38-tutorial-event-booking.md).

A signed JWT is readable, not encrypted. Keep passwords, secrets and unnecessary
personal data out of it. Avoid putting tokens in URLs, logs or JavaScript-accessible
persistent browser storage. If authentication uses a cookie, apply CSRF
protection; choosing JWT as the cookie's content does not remove that need.

Deleting a bearer token from a client does not invalidate stolen copies. The
example intentionally has no refresh or revocation endpoint; tokens remain valid
until expiry, unless account lookup rejects the account. Immediate per-token
revocation needs server-side state, usually keyed by a token identifier (`jti`).
A refresh flow needs its own stored, expiring credentials, atomic rotation and
reuse detection. Do not implement refresh by repeatedly accepting an expired
access token. These mechanisms are not supplied by `jwtIssue`.

For browser sign-in with sessions, [Account flows](40a-account-flows.md)
provides remember-me tokens that rotate on use, session invalidation on
password change, email verification, password reset, two-factor sign-in and
lockout.

## Hook into authentication and request handling

Use a custom `Authenticator` class for another credential format, and list it
under the `auth` section's `authenticators` to compose it with the built-ins.
Explicitly distinguish absent credentials from rejected ones. See the
[custom authenticator contract](08-auth.md#custom-authenticators).

Use `gebweb.authenticate(app, request)` when middleware or a public handler needs
an optional identity. Repeated calls and protected route gates share the same
request decision. Do not store a current user on a shared controller or service.

Use `auth.authenticated`, `auth.rejected` and `auth.absent` events for audit
observers. Record selected fields such as outcome, authenticator name and account
id, never the Authorization header or raw request body. The event payload includes
the request, so indiscriminate logging would expose credentials.

Middleware controls request admission and response transformation. Lifecycle
events provide shared extension points for plugins and application listeners.
For event names, ordering and failure behavior, see
[Events](19-events.md#framework-lifecycle-events).

## Configuration

The `auth` section of `config/services.yaml` composes authenticators as
`useAuth` does, with each built-in scheme configured by a lookup class:

```yaml
auth:
  user: Account
  authenticators: [PartnerSignature]
  apiKey:
    resolver: ApiKeyLookup
    header: X-API-Key
  jwt:
    key: "%env(JWT_SECRET)%"
    alg: HS256
    resolver: ClaimsAccounts
    issuer: "https://app.example"
  session:
    loader: SessionAccounts
```

| Key | Built as | Class interface |
|-----|----------|-----------------|
| `user` | the user class handlers receive | - |
| `authenticators` | each class, in order | `Authenticator` |
| `apiKey` | `apiKeyAuthenticator(resolver, {header, bearer})` | `ApiKeyResolver`: `findByKey(string key): ?any` |
| `jwt` | `jwtAuthenticator(key, resolver, opts)`; `alg` becomes `allowedAlgs: [alg]`, and `allowedAlgs`, `issuer`, `audience`, `requireExp`, `maxAgeSeconds`, `requiredClaims`, `leewaySeconds` pass through | `JwtUserResolver`: `fromClaims(dict<string, any> claims): ?any` |
| `session` | `sessionAuthenticator(store, loader)` over the store of the `session` section or `useSession` | `SessionUserLoader`: `load(dict<string, any> session): ?any` |
| `challenge`, `defaultScheme`, `loginPath` | the `useAuth` options | - |
| `rateLimit` | the limit on `@AuthRateLimit` routes | - |

Put `@AuthRateLimit` on an app's own sign-in, token and registration routes.
Outside the `dev` and `test` environments each client address may then make 10
requests a minute to each such route; the next one gets 429 with `Retry-After`.
`rateLimit: {limit: 5, window: 60}` changes the numbers, `rateLimit: false`
turns the limit off and `rateLimit: true` turns the default on in `dev` and
`test` too. The [account flows](40a-account-flows.md#routes) use the same
limit and can set it with their own `rateLimit` option instead; setting it in
both places fails.

The chain runs the listed `authenticators` first, then `apiKey`, `jwt` and
`session`. `user` and at least one authenticator are required. Each class is
built through DI at startup, so a lookup class can take a repository or a
`db.Connection`. The `permissions`, `roleExtractor` and `userScope` sections
attach a `PermissionExtractor`, `RoleExtractor` or `UserScopeExtractor`
class the same way.

`useAuth`, `useAuthenticator`, `useApiKeyAuth` and `useSessionAuth` replace the
section, and `gebweb doctor` reports the section they override.
`apiKeyAuthenticator`, `jwtAuthenticator`, `sessionAuthenticator`,
`useApiKeyAuth` and `useSessionAuth` also take an instance of the interface in
place of the callable. See [Hook sections](29b-configuration-sections.md#hook-sections).

## Verify and extend the application

The `examples/authentication` application has five tests covering credentials,
no-store responses, identity/role gates, malformed signatures,
issuer/audience/time policy failures, unknown accounts and incomplete
configuration; run them with `geblang test tests/` and
`geblang test --runtime=evaluator tests/`. Its `verify.sh` additionally tests
real HTTP on the VM and evaluator, a second VM launch, imported custom
authenticators and standalone binaries with source files removed. It requires
Bash and Python 3, uses temporary credentials and storage, and cleans up its
server processes.

Keep account activation, role lookup and credential storage in a repository as
the application grows. Controllers and registered services are shared; retain
request identity on the request rather than in a shared service field. For the
full construction and lifetime rules, see
[dependency injection](06a-dependency-injection.md) and
[concurrency](35-concurrency.md).

## Reference

| Surface | Responsibility |
|---------|----------------|
| `crypt.passwordVerify(password, hash)` | Verify the submitted password against a stored hash. |
| `gebweb.jwtIssue(key, claims, ttlSeconds, opts = {})` | Sign trusted claims; does not perform account lookup. |
| `gebweb.jwtAuthenticator(key, resolver, opts)` | Verify the bearer token before resolving an account. |
| `auth` section | Configure identity resolution and injection for the app. |
| `gebweb.useAuth(app, UserType, authenticators)` | The same in code. |
| `@Auth` / `@RequiresRole("admin")` | Require authentication / a trusted role. |
| `@AuthRateLimit` | Limit each client on a sign-in, token or registration route; see [Configuration](#configuration). |
| `gebweb.authenticate(app, request)` | Resolve an optional identity through the request's cached decision. |

See [authentication and roles](08-auth.md), [security](27-security.md),
[CSRF](23-csrf.md) and [OIDC](33-oidc.md) for the corresponding API contracts.
