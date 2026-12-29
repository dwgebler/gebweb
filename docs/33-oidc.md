# OIDC and OAuth2 sign-in

<!-- doctest:strict -->

Use this chapter to let people sign in with an account they already have, such
as Google, GitHub or your company's identity provider. OAuth2 and OpenID Connect
(OIDC), which adds identity to it, are the standards behind such buttons: your
app sends the browser to the provider, and the provider sends it back with proof
of who signed in.

An `oidc` section in `config/services.yaml` names the providers and adds the
route they send the browser back to, the callback. The callback checks the
answer, passes the provider's facts about the person (claims) to a class you
write, the user resolver, and saves what it returns in the session. Recognising
the signed-in user on later requests is a separate setting, in the `auth`
section. The flow is the authorization-code flow with PKCE.

| You want to | See |
|---|---|
| Set up a provider and a login route | [Wiring](#wiring) |
| Send the user back to the page they wanted | [Starting the flow](#starting-the-flow) |
| Look up a key | [Options](#options), [Configuration](#configuration) |
| Use a provider other than Google or GitHub | [Provider presets](#provider-presets) |
| Show why a sign-in failed | [Failed sign-in](#failed-sign-in) |
| Know which token checks are made | [ID token validation](#id-token-validation) |
| Know what is not covered | [Limitations](#limitations) |

## Wiring

Three sections work together. `oidc` names the providers, the state secret
and a resolver class that turns provider claims into session data; `session`
supplies the store the callbacks save to; and `auth` names the signed-in user
class and a loader class that rebuilds it from the session on later requests:

<!-- doctest:file config/services.yaml -->
```yaml
parameters:
  auth.providers: [google]
  auth.secure: true
session:
  driver: file
  directory: "%env(APP_SESSION_DIRECTORY:-var/sessions)%"
  cookie:
    secure: true
auth:
  user: SignedInUser
  session:
    loader: SessionAccounts
oidc:
  publicBaseUrl: https://app.example.test
  stateSecret: "%env(OIDC_STATE_SECRET)%"
  userResolver: AccountsFromClaims
  successRedirect: /account
  failureRedirect: /login
  providers:
    google:
      clientId: "%env(GOOGLE_CLIENT_ID)%"
      clientSecret: "%env(GOOGLE_CLIENT_SECRET)%"
logger:
  level: warn
```

The credentials come from the environment. For these examples a `.env` file
supplies placeholders; a deployment sets real values instead:

<!-- doctest:file .env -->
```text
OIDC_STATE_SECRET=example-only-oidc-state-secret-0123456789
GOOGLE_CLIENT_ID=example-client
GOOGLE_CLIENT_SECRET=example-secret
```

Put this application in `src/oidc_app.gb`. The login controller starts the
flow, and a before-middleware allows only the configured public host:

<!-- doctest:file oidc_app.gb -->
```gb
import gebweb;

export class SignedInUser {
    string id;

    func SignedInUser(string id) {
        this.id = id;
    }
}

export class AccountsFromClaims implements gebweb.OidcUserResolver {
    func resolve(dict<string, any> claims, gebweb.OidcProvider provider): ?dict<string, any> {
        return {"id": provider.name + ":" + (claims["sub"] as string)};
    }
}

export class SessionAccounts implements gebweb.SessionUserLoader {
    func load(dict<string, any> session): ?any {
        return session.contains("id") ? SignedInUser(session["id"] as string) : null;
    }
}

@Controller("")
class AuthController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func AuthController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Get("/login/{provider}")
    func login(string provider, gebweb.Request request): dict<string, any> {
        let names = gebweb.getParameter(this.app, "auth.providers") as list<any>;
        if (!names.contains(provider)) {
            this.notFound("Unknown sign-in provider");
        }
        let flow = gebweb.oidcLoginUrl(this.app, provider, request.toDict());
        string cookie = "geb_oidc="
            + (flow["stateCookie"] as string)
            + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=600";
        if (gebweb.getParameter(this.app, "auth.secure") as bool) {
            cookie = cookie + "; Secure";
        }
        return {
            "status": 302,
            "headers": {"Location": flow["url"], "Set-Cookie": cookie},
            "body": "",
        };
    }

    @Get("/account")
    @Auth
    func account(SignedInUser user): dict<string, any> {
        return {"id": user.id};
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let app = gebweb.app([], opts);
    gebweb.before(app, func(gebweb.Request request): any {
        string host = request.host();
        if (host.isEmpty()) {
            host = request.header("Host") ?? "";
        }
        return host == "app.example.test" ? null : gebweb.html("Unexpected host", 400);
    });
    return app;
}
```

Replace the example host with your application-owned public host policy. The
provider name/subject combination is an example identity namespace: in a real
application, look up a local account by a stable provider/issuer and subject.
Do not link accounts or grant roles solely from a display name or an email
address whose verification you have not established.

The resolver must return a session-data dictionary or null to reject the user.
The `auth.session.loader` class reconstructs the typed local user on later
requests. OIDC does not register an authenticator automatically. Its callbacks
use the session store the app has when they run. Without one, a successful
callback redirects but does not persist sign-in.

## Starting the flow

This complete program checks the login redirect without contacting Google.
The client ID/secret are placeholders; URL generation does not validate them:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import oidc_app;

let client = gebweb.TestClient(oidc_app.build());
let response = client.request("GET", "/login/google", null, {"Host": "app.example.test"});
string location = response.headers["Location"] as string;
string cookie = response.headers["Set-Cookie"] as string;
io.println(response.status);
io.println(location.startsWith("https://accounts.google.com/"));
io.println(location.contains("response_type=code"));
io.println(location.contains("code_challenge_method=S256"));
io.println(location.contains("%2Fauth%2Fgoogle%2Fcallback"));
io.println(
    cookie.contains("; HttpOnly") && cookie.contains("; Secure") && cookie.contains("; SameSite=Lax")
);
io.println(client.request("GET", "/account", null, {"Host": "app.example.test"}).status);
```

```text
302
true
true
true
true
true
401
```

`oidcLoginUrl(app, name, requestDict)` returns `{url, stateCookie}`. Send the
URL as `Location` and set the returned value as the `geb_oidc` cookie; the
helper does not set that cookie itself. Register the exact callback URI with
the identity provider: by default `/auth/<provider.name>/callback` at your
public origin.

A `return_to` query parameter on that request is where the browser goes after
signing in, instead of `successRedirect`: link to
`/login/google?return_to=/reports`. It must be a URL-encoded path on the same
site, starting with a single `/` and at most 2000 characters long; anything else
is ignored. The address travels in the signed state cookie. To choose it
yourself, set `query` in the request dictionary.

Set `publicBaseUrl` (for example `"https://app.example.test"`) to build the
`redirect_uri` from that origin on every login and code exchange:

- **Outside `dev` and `test`** it is required. In any other `GEBWEB_ENV`,
  including the default `prod`, configuring OIDC without it raises `ValueError`.
- **In `dev` and `test`,** login and code exchange without it use the
  engine-resolved request scheme/host, which is the client's `Host` header
  unless the request came through a proxy listed in `trustedProxies`; only then
  do forwarding headers set the origin. See
  [Deployment](37-deployment.md#options-and-precedence).

A successful callback saves the session with the framework's session cookie
defaults (HttpOnly, SameSite=Lax, Secure over HTTPS) under a new session id,
deletes the pre-login session record and, when CSRF is enabled, issues a new
CSRF nonce.

`TestClient` defaults to an HTTP origin and does not enforce browser cookie
rules; the program tests response construction. Use HTTPS and Secure cookies
for a deployed browser flow. Provider integration tests must exercise your
actual public callback URI, session store and proxy setup.

## Options

| `oidc` key | Default | Meaning |
|------------------|---------|---------|
| `providers` | Required | In the section, a mapping of provider names to settings (see [Configuration](#configuration)); in code, a list of provider values. Use distinct stable names. |
| `stateSecret` | Required | Server-owned HMAC secret for state cookies: at least 32 characters, with at least 8 different characters, or `ValueError`. Load it from secrets configuration. |
| `userResolver` | Required | In the section, a class implementing `gebweb.OidcUserResolver`; in code, also `func(dict<string, any> claims, gebweb.OidcProvider provider): ?dict<string, any>`. |
| `callbackPathPrefix` | `"/auth"` | Prefix for mounted GET callback routes. |
| `publicBaseUrl` | Required outside dev and test | Absolute `http(s)://host[:port]` origin used for `redirect_uri`; a trailing `/` is ignored. In dev and test it may be omitted, and the request Host is used. |
| `successRedirect` | `"/"` | Where the browser goes after signing in, unless `return_to` named a page. |
| `failureRedirect` | `"/login"` | Application-controlled failure location; receives an `error` query parameter. |

Create the callback configuration once during setup. Keep login/callback paths
reachable through app middleware; an app-wide authentication requirement must
allow the unauthenticated sign-in flow. Set success/failure destinations in
application configuration rather than accepting arbitrary redirect targets
from request input.

In production the same configuration reads the real credentials from the
environment or the secrets vault, and a missing one fails startup, naming the
variable. Serve `oidc_app.build()` through the
[standard entry point](01-getting-started.md), with persistent application-owned
session storage and appropriate shutdown/resource ownership. See
[Session cookie policy](24-flash.md) and [Authentication](40-authentication.md).

## Configuration

The `oidc` section of `config/services.yaml` takes the options above, with
`userResolver` naming a class that implements `gebweb.OidcUserResolver`
(`resolve(dict<string, any> claims, OidcProvider provider): ?dict<string, any>`)
and `providers` mapping provider names to their settings:

```yaml
oidc:
  publicBaseUrl: https://app.example.com
  stateSecret: "%env(OIDC_STATE_SECRET)%"
  userResolver: AccountsFromClaims
  successRedirect: /home
  providers:
    google:
      clientId: "%env(GOOGLE_CLIENT_ID)%"
      clientSecret: "%env(GOOGLE_CLIENT_SECRET)%"
    corp:
      issuer: "https://login.corp.example"
      clientId: app
      clientSecret: "%env(CORP_CLIENT_SECRET)%"
      authEndpoint: "https://login.corp.example/authorize"
      tokenEndpoint: "https://login.corp.example/token"
      jwksUri: "https://login.corp.example/keys"
```

`google` and `github` build their presets and take `clientId`,
`clientSecret`, `scopes` and `httpClient`. Any other name builds a generic
provider, which needs `issuer`, `clientId`, `authEndpoint` and
`tokenEndpoint` and takes `clientSecret`, `userinfoEndpoint`, `jwksUri`,
`scopes`, `flavor` and `httpClient`; endpoints are not discovered from the
issuer. `httpClient` names a client of the `httpClients` section.

The callbacks save sign-in through the `session` section's store (see
[Session stores](24a-session-stores.md#choosing-the-store-in-configuration)),
and `auth.session.loader` names a `gebweb.SessionUserLoader` class that
rebuilds the signed-in user on later requests.

The callback routes mount when the file loads, so the route table lists
them without starting the app; the providers and the resolver class are
built at startup, through DI. In code, `gebweb.useOidc(app, opts)` takes the
same options with `providers` as a list of provider values (from
`oidcGoogle`, `oidcGithub` or `oidcGeneric`) and `userResolver` as an
`OidcUserResolver` instance or a function; it replaces the section and its
routes, and `gebweb doctor` reports the overridden section. See
[Hook sections](29b-configuration-sections.md#hook-sections).

## Failed sign-in

Handled failures clear the state cookie and redirect with a short error code.
These cases require no provider network access:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import oidc_app;

let client = gebweb.TestClient(oidc_app.build());
for (query in ["error=access_denied", "", "code=example&state=wrong"]) {
    let response = client.request("GET", "/auth/google/callback?" + query, null, {
        "Host": "app.example.test",
    });
    io.println(response.status);
    io.println(response.headers["Location"]);
    io.println((response.headers["Set-Cookie"] as string).startsWith("geb_oidc=;"));
}
```

```text
302
/login?error=access_denied
true
302
/login?error=invalid_request
true
302
/login?error=invalid_state
true
```

| `error` | Cause |
|---------|-------|
| Provider code / `provider_error` | Provider returned `error`. Only up to 64 lowercase letters/underscores pass through; other values become `provider_error`. |
| `invalid_request` | Missing `code` or `state` query field. |
| `invalid_state` | State cookie missing, malformed, mismatched or incorrectly signed. |
| `token_exchange_failed` | Token endpoint request/response failed. |
| `invalid_id_token` | OIDC token decoding, signature or claim validation failed. |
| `userinfo_failed` | GitHub profile resolution failed, including an invalid profile ID. |
| `user_rejected` | Your user resolver returned null. |

These are 302 redirects, not callback 400 responses. An existing failure-page
query uses `&error=...`. Details are warnings through the framework logger as
`oidc sign-in failed (<provider>, <code>): <detail>` with corresponding fields.
Upstream error bodies may appear in those logs; restrict access and apply your
redaction policy. An exception from the application user resolver propagates
as an application error; it is not converted into `user_rejected`.

## Events

A completed sign-in emits `auth.login` with `request`, `user` and `provider`.
Here `user` is the session data your resolver returned. A failed one emits
`auth.login_failed` with `clientIp`, `provider` and one of the codes above as
`reason`; its `email` is empty and its `user` is null. See
[lifecycle events](19-events.md#framework-lifecycle-events).

## Provider presets

These are the presets shipped with the framework:

| Factory | Configuration |
|---------|---------------|
| `oidcGoogle(clientId, clientSecret, opts = {})` | Google endpoints/issuer/JWKS; default scopes `openid`, `profile`, `email`. |
| `oidcGithub(clientId, clientSecret, opts = {})` | GitHub OAuth2 endpoints; default scopes `read:user`, `user:email`. |
| `oidcGeneric(opts)` | Explicit provider configuration; no automatic discovery-document fetch. |

The Google/GitHub preset options override `scopes` and `httpClient`; they do
not override all endpoint fields. Generic provider options are:

| Field | Default / requirement |
|-------|-----------------------|
| `name`, `authEndpoint`, `tokenEndpoint`, `clientId` | Required. Names form callback paths. |
| `clientSecret` | Empty string. |
| `flavor` | `"oidc"`; `"github"` selects the separate profile flow. |
| `issuer` | Empty, but required by OIDC claim validation. |
| `jwksUri` | Empty; configure the provider's trusted key-set URL for signature verification. Without it, `tokenEndpoint` must use HTTPS (or a loopback host). |
| `scopes` | `["openid", "profile", "email"]` |
| `userinfoEndpoint` | Empty; used by the GitHub flavor, not for generic OIDC profile enrichment. |
| `httpClient` | A client named `oidc.<name>`; a `gebweb.HttpClient` for the provider's calls. |

Keep endpoints and issuer in trusted application configuration. Use HTTPS for
provider traffic. Calls to the provider go through its
[HTTP client](34a-http-client.md#gebwebs-own-outbound-calls), which sets the
timeout, retry and circuit-breaker policy.

GitHub does not use the ID-token path here. The adapter fetches the configured
profile endpoint with the access token and synthesizes `sub` from the profile
ID as a string, plus `name`, `preferred_username`, `email` and `picture`.
Some profile fields can be empty/null; it does not call a separate emails
endpoint or establish email verification from that synthesized dictionary.

## ID token validation

For the OIDC flavor, `resolveClaims` requires a nonempty ID token. With a
`jwksUri`, it verifies the signature against the configured provider key set
before returning validated claims. Key sets are cached across requests; a
verification failure triggers one refetch attempt for that resolution call.
The Google preset configures its JWKS URL.

Without `jwksUri`, the implementation only decodes the token and validates
claims; it does not verify its signature. It then relies on the TLS connection
to the token endpoint, so a provider without `jwksUri` must use an `https://`
`tokenEndpoint`; `http://localhost`, `http://127.0.0.1` and `http://[::1]` are
accepted for local development. Any other endpoint raises a `ValueError` when
the provider is created. Configure `jwksUri` to verify signatures as well.

| Claim | Enforced check |
|-------|----------------|
| `iss` | Nonempty string equal to the configured, nonempty issuer. |
| `sub` | Nonempty string. |
| `aud` | Client ID string, or a list containing it. |
| `azp` | Required for several audiences; when non-null, must equal the client ID. |
| `exp` | Integer Unix seconds strictly later than validation time. |

The lower-level claim validator is useful for deterministic checks, but does
not verify signatures. This example uses a fixed clock value:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.oidc as oidc;
import io;

let provider = gebweb.oidcGeneric({
    "name": "example",
    "issuer": "https://identity.example.test",
    "authEndpoint": "https://identity.example.test/auth",
    "tokenEndpoint": "https://identity.example.test/token",
    "clientId": "example-client",
});
let claims = {"iss": provider.issuer, "sub": "user-123", "aud": "example-client", "exp": 2000};
oidc.validateIdTokenClaims(provider, claims, 1000);
io.println("claims accepted");
try {
    oidc.validateIdTokenClaims(provider, claims, 2000);
} catch (RuntimeError error) {
    io.println("expired claims rejected");
}
```

```text
claims accepted
expired claims rejected
```

## Limitations

- The state cookie contains the random state and PKCE verifier with an HMAC.
  It is signed, not encrypted. Keep it HttpOnly, Secure and short-lived.
- Cookie `Max-Age` controls normal browser retention. The signed payload has no
  timestamp or server-side one-use record; `verifyState` does not enforce age.
  Clearing the cookie does not invalidate a separately retained copy.
- One `geb_oidc` cookie is shared by these flows. Starting another sign-in can
  replace it and make an earlier callback fail. The flow does not generate or
  validate an OIDC `nonce` claim.
- Successful callbacks save the user resolver's dictionary. Tokens are not
  passed to that resolver or automatically persisted. There is no built-in
  refresh-token, provider logout or account-linking workflow.
- `TestClient` keeps no cookies unless you pass `{"cookieJar": true}`. In an
  integration test, turn the
  [cookie jar](14-testing.md#browser-flows-with-cookies-and-redirects) on or
  carry updated `Set-Cookie` values yourself; do not assume a redirect signs in
  the next request without a session cookie.

## Reference

| Section or helper | Purpose |
|--------|---------|
| `oidc` section | Register providers and callback routes. |
| `gebweb.useOidc(app, opts)` | The same in code; return the app. |
| `gebweb.oidcLoginUrl(app, name, requestDict)` | Generate `{url, stateCookie}`. |
| `gebweb.oidcGoogle` / `oidcGithub` / `oidcGeneric` | Construct provider values. |
| `gebweb.OidcProvider` | Alias of the provider class. |
| `gebweb.oidc.verifyState(provider, cookie, state, secret)` | Recover the verifier when the cookie was issued for `provider` and its state and signature are valid; empty string otherwise. |
| `gebweb.oidc.exchangeCode(provider, code, redirectUri, verifier)` | Lower-level token exchange. |
| `gebweb.oidc.resolveClaims(provider, tokens)` | Resolve/validate OIDC or GitHub claims. |
| `gebweb.oidc.validateIdTokenClaims(provider, claims, nowSec)` | Claim checks only. |

See [Authentication](40-authentication.md), [CSRF](23-csrf.md),
[Sessions](24-flash.md), [Security](27-security.md) and
[Deployment](37-deployment.md).
