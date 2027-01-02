# Account flows

<!-- doctest:strict -->

Use Geblang 1.58.0 or later with Gebweb 1.22.0.

Most applications with password sign-in need the same account flows. Gebweb's
auth flows kit supplies them as services over your own user store:

- email verification with signed links and a `@RequiresVerified` gate;
- password reset with single-use, expiring links;
- remember-me cookies that rotate on use and detect copied tokens;
- TOTP two-factor sign-in (RFC 6238) with recovery codes;
- lockout after repeated failed sign-ins, per account and per client address.

An `auth_flows` section in `config/services.yaml` configures them, and they can
also mount ready-made `/auth/...` routes that answer JSON to API clients and
HTML forms to browsers. Read [Building authentication](40-authentication.md) and
[Authentication and roles](08-auth.md) first; this chapter builds on sessions,
[signed URLs](27b-signed-urls.md), [CSRF](23-csrf.md) and the
[mailer](20-mailer.md).

| You want to | See |
|---|---|
| Add the flows to your app | [Connect your user store](#connect-your-user-store) |
| See the pages and JSON endpoints | [Routes](#routes) |
| Use your own page templates | [Routes](#routes), the `views` option |
| Require a verified address | [Email verification](#email-verification) |
| Let people reset a password | [Password reset](#password-reset) |
| Keep people signed in | [Sessions and remember-me](#sessions-and-remember-me) |
| Add authenticator codes | [Two-factor authentication](#two-factor-authentication) |
| Slow down password guessing | [Lockout](#lockout) |
| Record sign-ins and changes | [Account events](#account-events) |
| Change lifetimes, limits or mail | [Configuration](#configuration) |

## Connect your user store

The kit never owns your user table. It reaches accounts through a
`gebweb.UserProvider` that you implement. Ids are strings at this boundary; convert
them in the provider if your ids are integers.

| Method | Contract |
|--------|----------|
| `findByEmail(email)` | The account for an address, or null. Match case-insensitively if your app treats addresses that way. |
| `findById(id)` | The account for an id, or null. Return null for a malformed id rather than throwing. |
| `idOf(user)` | The stable account id as a string. |
| `emailOf(user)` | The current address. |
| `passwordHashOf(user)` | The stored `crypt.passwordHash` value. |
| `setPasswordHash(user, hash)` | Persist a new hash. |
| `isVerified(user)` / `markVerified(user)` | Read and set the verified flag. |

The application below keeps its accounts in an `@Entity` table with a
`SqlRepository` and implements the provider. Configuration wires the rest:
the database, sessions, signed links, the mailer, the user class and the
flows, named by the provider class:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:accounts.db"
session:
  driver: memory
signedUrls:
  keys: "%env(AUTH_SECRET)%"
mailer:
  url: "memory:"
  from: "Example <accounts@example.test>"
auth:
  user: User
auth_flows:
  provider: Users
  secret: "%env(AUTH_SECRET)%"
  issuer: Example
```

The `memory:` mailer keeps sent mail for the check below; in production,
`MAILER_URL` replaces it. `AUTH_SECRET` has no fallback, so a missing secret
fails startup. For these examples a `.env` file supplies a placeholder; in
production set it in the real environment (see
[Deployment](37-deployment.md#configuration-and-secrets-in-production)):

<!-- doctest:file .env -->
```text
AUTH_SECRET=example-only-secret-of-at-least-32-chars
```

Put the application in `src/accounts_app.gb`:

<!-- doctest:file accounts_app.gb -->
```gb
module accounts_app;
import db;
import gebweb;

@Entity("users")
export class User {
    @Id
    ?int id = null;

    string email = "";

    string passwordHash = "";

    bool verified = false;
}

export class UserRepository extends gebweb.SqlRepository<User> {
    func UserRepository(db.Connection conn) {
        parent(conn, User);
    }
}

export class Users implements gebweb.UserProvider {
    UserRepository users;

    func Users(UserRepository users) {
        this.users = users;
    }

    func findByEmail(string email): ?any {
        return this.users.findOneBy({"email": email.lower()});
    }

    func findById(string id): ?any {
        try {
            return this.users.find(id.toInt());
        } catch (ValueError e) {
            return null;
        }
    }

    func idOf(any user): string {
        return (user as User).id as string;
    }

    func emailOf(any user): string {
        return (user as User).email;
    }

    func passwordHashOf(any user): string {
        return (user as User).passwordHash;
    }

    func setPasswordHash(any user, string hash): void {
        let account = user as User;
        account.passwordHash = hash;
        this.users.save(account);
    }

    func isVerified(any user): bool {
        return (user as User).verified;
    }

    func markVerified(any user): void {
        let account = user as User;
        account.verified = true;
        this.users.save(account);
    }
}

@Controller("")
class AccountController {
    @Get("/me")
    @Auth
    func me(User user): dict<string, any> {
        return {"email": user.email};
    }

    @Get("/reports")
    @RequiresVerified
    func reports(User user): dict<string, any> {
        return {"owner": user.email};
    }
}

export func migrate(db.Connection conn): void {
    conn.migrate([
        {
            "id": "001_users",
            "sql": "CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, verified BOOLEAN NOT NULL)",
        },
    ]);
}
```

DI builds `Users` at startup with its repository, and the section mounts the
[routes](#routes). The flows' authenticator reads the flow's session and
remember-me cookie, and joins the app's authentication by itself; the `auth`
section's `user` makes user injection work alongside `@Auth` and
`@RequiresVerified`. The `secret` derives the keys that seal TOTP secrets and
hash recovery codes; keep it out of source control, and keep it stable,
because changing it invalidates enrolled authenticators. Without it, the CSRF
secret is used.

The alternative, for tests or setup that only code can do, is a `build`
function that makes the same calls, here in `src/accounts_code.gb`:

<!-- doctest:code-config the code alternative to the sections above -->
<!-- doctest:file accounts_code.gb -->
```gb
module accounts_code;
import accounts_app;
import db;
import gebweb;
import web.session as session;

export func build(db.Connection conn, string secret, any mailer): gebweb.GebwebApp {
    let app = gebweb.app();
    gebweb.useSession(app, session.memorySessionStore(3600));
    gebweb.useSignedUrls(app, {"keys": [secret]});
    gebweb.useMailer(app, mailer);
    let flows = gebweb.authFlows(app, accounts_app.Users(accounts_app.UserRepository(conn)), {
        "connection": conn,
        "secret": secret,
        "issuer": "Example",
    });
    gebweb.useAuth(app, accounts_app.User, [flows.authenticator()]);
    gebweb.useAuthFlows(app);
    return app;
}
```

`authFlows` comes before `useAuthFlows`, and the session store must exist
before the first request. A `useAuth` chain that does not list
`flows.authenticator()` gets it appended. Each call wins over its section,
and `gebweb doctor` reports the sections code overrides.

This check signs a user in, shows the generic failure, and runs a password
reset through the in-memory mailer:

<!-- doctest:run -->
```gb
import accounts_app;
import crypt;
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let client = gebweb.TestClient(app);
let conn = gebweb.connection(app);
accounts_app.migrate(conn);
let user = accounts_app.User();
user.email = "ada@example.test";
user.passwordHash = crypt.passwordHash("correct horse");
accounts_app.UserRepository(conn).save(user);
let mailer = gebweb.mailer(app) as gebweb.MemoryMailer;

io.println(client.post("/auth/login", {"email": "ada@example.test", "password": "wrong"}).status);
io.println(client.post("/auth/login", {"email": "nobody@example.test", "password": "wrong"}).status);
let login = client.post("/auth/login", {"email": "ada@example.test", "password": "correct horse"});
io.println(login.json()["status"]);
let setCookie = login.headers["Set-Cookie"];
string sid = ((setCookie instanceof list ? (setCookie as list<any>)[0] : setCookie) as string).split(";")[0] as string;
io.println(client.request("GET", "/me", null, {"Cookie": sid}).json()["email"]);
io.println(client.request("GET", "/reports", null, {"Cookie": sid}).status);

io.println(client.post("/auth/password/forgot", {"email": "nobody@example.test"}).status);
io.println(client.post("/auth/password/forgot", {"email": "ada@example.test"}).status);
(gebweb.resolve(app, gebweb.AuthFlows) as gebweb.AuthFlows).drain();
io.println(mailer.sent.length());
string body = mailer.sent[0]["body"] as string;
string link = body.substring(body.indexOf("href=\"") + 6, body.indexOf("\">")).replace("&amp;", "&");
string token = link.substring(link.indexOf("token=") + 6, link.indexOf("&expires="));
io.println(
    client.post("/auth/password/reset", {"token": token, "password": "a new passphrase"}).status
);
io.println(client.post("/auth/password/reset", {"token": token, "password": "another one"}).status);
io.println(client.request("GET", "/me", null, {"Cookie": sid}).status);
```

```text
401
401
ok
ada@example.test
403
202
202
1
200
400
401
```

The two failed sign-ins return the same 401, so the response does not say
whether an account exists. `/reports` answers 403 because the address is not
verified yet. Both forgotten-password requests answer 202, but only the real
account receives mail. The reset link works once, and resetting the password
ends the earlier session.

## Routes

The `auth_flows` section mounts these routes unless its `routes` key is
`false`; in code, `gebweb.useAuthFlows(app, opts)` mounts them. They are
registered explicitly, never discovered, so an app with neither has none of
them.

| Route | Purpose |
|-------|---------|
| `GET /auth/login`, `POST /auth/login` | Sign-in form; `email`, `password`, optional `remember` and `return_to`. JSON answers `{"status": "ok"}` or `{"status": "two_factor_required"}`; a browser is redirected. |
| `POST /auth/logout` | Ends the session and revokes this device's remember-me token. |
| `GET /auth/two-factor`, `POST /auth/two-factor` | Second step for accounts with TOTP; `code` takes a TOTP code or a recovery code. |
| `GET /auth/verify-email/{id}` | The signed verification link. |
| `POST /auth/verify-email/resend` | Mails a new link to the signed-in user (202). |
| `GET /auth/password/forgot`, `POST /auth/password/forgot` | Request a reset link; always 202 with the same body. |
| `GET /auth/password/reset`, `POST /auth/password/reset` | The signed reset link shows the form; the form posts `token` and `password`. |
| `POST /auth/password/change` | Signed in: `current` and `password`. Other sessions end; this one continues. |
| `POST /auth/two-factor/enroll` | Signed in: returns `secret` and `uri` for a new authenticator. |
| `POST /auth/two-factor/confirm` | Confirms enrolment with a first `code`; returns `recoveryCodes`. |
| `POST /auth/two-factor/recovery-codes` | Replaces the recovery codes after a current TOTP `code`. |
| `POST /auth/two-factor/disable` | Turns two-factor off after a current code or recovery code. |

### Returning to the page that was wanted

With `loginPath: /auth/login`, a signed-out browser that asks for `/account`
is sent to `/auth/login?return_to=%2Faccount` and lands on `/account` after
signing in. The form carries the address through failed attempts, and the
session carries it through the second step.

You can also link to the form with an address: `/auth/login?return_to=/reports`.
A JSON client may send `return_to` with the sign-in, and the answer that
completes it has the address as `redirect`:

```json
{"status": "ok", "redirect": "/reports"}
```

`return_to` must be a URL-encoded path on the same site, starting with a single
`/` and at most 2000 characters long. Anything else is ignored, and browsers go
to `homePath`.

The built-in pages show waiting [flash messages](24-flash.md), escaped, so a
redirect to `/auth/login` can say why it happened:
`this.redirectWithFlash(request, "/auth/login", "success", "Account created.")`.
Your own page templates read them from `flashes`, as in any view.

A request whose `Accept` header prefers `text/html` gets HTML: forms, re-rendered
forms with an error, and 303 redirects after a successful sign-in or sign-out.
Other requests get JSON, with Problem Details for failures. Typical failures
are 401 for bad credentials or codes, 429 with `Retry-After` when locked out,
422 for a password that is too short or a wrong enrolment code, and 400 for a
spent or expired reset token.

With `gebweb.useCsrf`, every `POST` above needs a CSRF token, as for any other
route; the built-in forms include the `_csrf` field, and JSON clients send the
`X-CSRF-Token` header. Sign-in, the second step and sign-out rotate the session
id and the CSRF token.

Every `POST` route except sign-out and enrolment carries `@AuthRateLimit`, in
addition to the lockout below: outside the `dev` and `test` environments each
client address may make 10 requests a minute to each route, and the next one
gets 429 with `Retry-After`. The `rateLimit` option changes or removes that
limit:

```yaml
auth_flows:
  provider: Accounts
  rateLimit:
    limit: 5
    window: 60
```

`rateLimit: false` turns it off, and `rateLimit: true` turns the default on in
`dev` and `test` too. The same key can sit in the `auth` section instead, for
apps whose own sign-in or registration routes carry `@AuthRateLimit` (see
[Authentication](40-authentication.md#configuration)); setting it in both
places fails.

The routes that need a signed-in user resolve it through the app's `useAuth`
configuration, so a JWT or API-key authenticator in the same chain also works
for the JSON routes.

`opts` accepts:

| Option | Default | Effect |
|--------|---------|--------|
| `homePath` | `"/"` | Where browsers go after signing in, unless `return_to` names a page, and after signing out. |
| `views` | `{}` | Template names for the pages `login`, `twoFactor`, `forgot`, `reset` and `message`, rendered through `useViews`. |

A replacement template receives the request's view context (including `csrf`)
plus `title`, `error`, and per page `email`, `returnTo`, `token`, or `message`,
`link` and `linkText`. A `login` template returns people to the page they wanted
when its form has a hidden `return_to` field:

```html
{% if returnTo %}<input type="hidden" name="return_to" value="{{ returnTo }}">{% endif %}
```

Post to the same routes and name the fields as in the table above.
Pages are sent with `Cache-Control: no-store` and `Referrer-Policy: no-referrer`,
so a reset token in the address bar is not leaked to linked sites.

## Email verification

`flows.sendVerification(user)` mails a signed link to `/auth/verify-email/{id}`,
unless the user is already verified; it returns whether it sent one. Send it
after sign-up. The link is a [signed URL](27b-signed-urls.md), so it needs
`useSignedUrls` (or `useCsrf`, whose secret signs links by default), and it
lasts `verifyTtl` seconds (24 hours). It also carries a keyed hash of the
address, so a link stops working when the user changes their address. Opening
the link calls `markVerified`; opening it again is harmless.

`@RequiresVerified` on a route or controller implies `@Auth`: a signed-out
request gets 401 and a signed-in, unverified user gets 403. It needs
`gebweb.authFlows` to be configured, since it asks the provider's
`isVerified`.

## Password reset

`flows.requestPasswordReset(email)` returns at once and does its work in the
background, so the response takes the same time whether or not the address
belongs to an account:

- **Unknown address.** Nothing happens.
- **An account.** It replaces any earlier reset token and mails a signed link to
  `/auth/password/reset` lasting `resetTtl` seconds (one hour).
- **Failures** in that work are logged at error level as
  `password reset request failed`.
- **`flows.drain()`** waits for reset requests still running. Shutdown calls it
  before any `onShutdown` hook, so a hook that closes the database or mailer
  runs after the mail is sent, and tests call it before reading the mailer.

The token in the link is a random selector and validator; only a SHA-256 hash of
the validator is stored, and it is compared in constant time.
`flows.resetPassword(token, password)` deletes the token as it is used, so a
token works once even under concurrent requests, then:

- stores `crypt.passwordHash(password)` through the provider;
- ends every session of the user on every device and revokes their remember-me
  tokens;
- clears the account's sign-in and two-factor lockouts.

The reset request needs a mailer and fails loudly without one, for every
address, so a missing mailer does not reveal which addresses exist. A failed
delivery is logged without the link and the response stays the same. When the
app uses [background jobs](18-background-jobs.md), mail goes through the queue,
and the queued payload contains the link until the job completes.

`flows.changePassword(user, current, password, clientIp = "")` is the signed-in
variant. It returns false for a wrong current password, and while the account or
the client address is locked out. A wrong current password counts toward the
[lockout](#lockout) like a failed sign-in, and a right one clears the account
counter. `POST /auth/password/change` passes the client address and answers 429
with `Retry-After` while locked out.

Both `resetPassword` and `changePassword` throw `ValueError` for a password
shorter than `passwordMinLength`; `flows.passwordProblem(password)` returns that
message, or null, for form validation.

## Sessions and remember-me

A completed sign-in writes `userId` and `authEpoch` into a fresh session.
Every user has a session epoch in `gebweb_auth_state`;
`flows.invalidateSessions(userId)` changes it, and the authenticator rejects
any session carrying another epoch. This ends sessions in every store,
including the encrypted cookie store, whose sessions the server cannot delete.

With `remember` set, sign-in also issues a `geb_remember` cookie (HttpOnly,
SameSite=Lax, Secure over HTTPS, the `useSession` cookie overrides apply) for
`rememberTtl` seconds (30 days). Its value is `selector.validator`; the table
stores the selector and a hash of the validator. When a request has no signed-in
session but has the cookie, the authenticator checks it, starts a new session,
and replaces the validator. The selector and the original expiry stay the same.
The new cookies are also sent when the request fails: with an error status, an
exception or a failed COMMIT. So is a new session id from `flows.renewSession`,
if it signs in the user who was already signed in and holds no other data than the
old one. A new sign-in, such as one with `completeLogin`, is not sent when the request
then fails: its session is deleted and its remember-me token revoked.

If a known selector arrives with the wrong validator, someone is using a copy
of an older cookie. Gebweb then revokes all of that user's remember-me tokens
and ends their sessions. Two simultaneous requests from the same browser that
both carry the old cookie look the same, so a browser that fires parallel
requests before its first response arrives can be signed out; the session
cookie set by the first response prevents this afterwards. Sign-out revokes the
device's token, and a password change or reset revokes all of them.

Signing in, and starting a two-factor sign-in, also revokes the token the
browser already had, whoever it belonged to. Without `remember`, its cookie is
removed too, so signing in again without `remember` ends remember-me on that
device.

## Two-factor authentication

Enrolment is two steps. `flows.beginTotpEnrollment(user)` returns `secret`
(base32) and `uri`, an `otpauth://totp/` URI to show as a QR code. The secret is
stored encrypted with AES-GCM under a key derived from `opts.secret`. The user
confirms with a first code:
`flows.confirmTotpEnrollment(user, code, clientIp = "")` returns ten recovery
codes such as `k3vqa-7xh2m`, or null for a wrong code. Show the codes once; only
keyed HMAC-SHA256 hashes are stored.

After the password, an enrolled user is not signed in. Sign-in stores a pending
state in the session (for `pendingTtl` seconds, five minutes) and answers
`two_factor_required`; `POST /auth/two-factor` with a TOTP code or a recovery
code completes it. A code is accepted for the current 30-second step and
`totpWindow` steps either side (one), and each step's code works only once, so
an observed code cannot be replayed. A recovery code works once, ignoring case
and the hyphen.

Wrong codes count towards the same lockout policy as passwords: per user
(`lockoutMaxFailures`) and per client address (`ipMaxFailures`, shared with
sign-in).

- **Where it applies.** Sign-in with a code or a recovery code, confirming
  enrolment, replacing recovery codes and turning two-factor off.
- **In code.** `flows.verifySecondFactor`, `confirmTotpEnrollment`,
  `regenerateRecoveryCodes` and `disableTwoFactor` take an optional `clientIp`
  last argument for the address count, which the routes pass.
- **While locked out,** these return false or null even for a right code, and
  the routes answer 429 with `Retry-After`. A right code clears the user's
  counter.
- **Time left.** `flows.twoFactorLockRemaining(user, clientIp = "")` and
  `flows.signInLockRemaining(user, clientIp = "")` give the seconds left.

Authenticator apps expect HMAC-SHA1, six digits and 30 seconds, which are the
`totpAlgorithm`, `totpDigits` and `totpPeriod` defaults. `"SHA256"` and
`"SHA512"`, which RFC 6238 also defines, are accepted for apps that support
them.

`gebweb.totpCode(secret, unixSeconds, opts)` and `gebweb.totpUri(secret, issuer,
account, opts)` are available for your own tests and screens:

<!-- doctest:run -->
```gb
import encoding;
import gebweb;
import io;

string secret = encoding.base32Encode(bytes.fromString("12345678901234567890"));
io.println(gebweb.totpCode(secret, 59, {"digits": 8}));
io.println(gebweb.totpUri("JBSWY3DPEHPK3PXP", "Example", "ada@example.test"));
```

```text
94287082
otpauth://totp/Example:ada%40example.test?secret=JBSWY3DPEHPK3PXP&issuer=Example&algorithm=SHA1&digits=6&period=30
```

The first line is the RFC 6238 SHA-1 test vector.

## Lockout

`flows.attempt(email, password, clientIp)` is the sign-in check behind
`POST /auth/login`. It returns a `LoginResult` whose `status` is `ok`,
`two_factor`, `invalid` or `locked` (with `retryAfter` seconds). It counts
failures under two keys:

- the address, whether or not an account uses it, so lockout does not reveal
  accounts: `lockoutMaxFailures` failures (5) within `lockoutWindow` seconds
  (900) lock it for `lockoutSeconds` (900);
- the client address from `request.clientIp()` (see trusted proxies in
  [deployment](37-deployment.md)): `ipMaxFailures` failures (20) in the same
  window lock it for the same time. An IPv4 address counts on its own; an
  IPv6 address counts with every address in its /64 network.

Wrong current passwords on a password change and wrong two-factor codes
count under the same keys; see [Password reset](#password-reset) and
[Two-factor authentication](#two-factor-authentication).

While either key is locked, even the right password is refused with 429 and a
`Retry-After` header. A successful sign-in clears the account counter but not
the address counter. A password reset clears the account's sign-in and
two-factor counters. An unknown address still costs a password-hash
verification, so its response time is close to that of a wrong password.

The counters are stored in the database, so they hold across app instances and
restarts. The `@AuthRateLimit` limit on the routes is kept in each process
and slows bursts from one address; the lockout is the durable limit.

## Account events

The flows report what happens to an account on the [event bus](19-events.md),
for audit logs, alerts and "new sign-in" mails:

| Event | Payload | When |
|-------|---------|------|
| `auth.login` | `request`, `user`, `provider` | A sign-in completed, after the second factor if there is one. |
| `auth.logout` | `request`, `user` | A sign-out was requested. `user` is null when nobody was signed in, for example because the session had expired. |
| `auth.login_failed` | `email`, `user`, `clientIp`, `reason`, `provider` | A sign-in was refused. |
| `auth.locked` | `kind`, `email`, `user`, `clientIp`, `seconds` | Failures started a [lockout](#lockout); once per lockout. |
| `auth.password_changed` | `user`, `reason` | The password was changed (`change`) or reset by mail (`reset`). |
| `auth.email_verified` | `user` | A verification link was accepted for an unverified address. |
| `auth.two_factor_enabled`, `auth.two_factor_disabled` | `user` | Two-factor was turned on or off. |
| `auth.recovery_code_used` | `user`, `remaining` | A recovery code was spent; `remaining` are left. |
| `auth.remember_token_reused` | `request`, `user` | A copied remember-me cookie was used, and all of the user's sessions ended. |

- `reason` in `auth.login_failed` is `invalid` for a wrong address or password,
  `second_factor` for a wrong code, and `locked` for an attempt during a lockout.
- `kind` in `auth.locked` is `account`, `second_factor` or `address` (the client
  address). Its `email` and `user` are those of the last failed attempt.
- In `auth.login_failed` and `auth.locked`, `user` is null when no account has
  the address, and in `auth.login_failed` also for a password sign-in
  refused as `locked`. `email` is whatever was typed, so treat it as untrusted.
- `provider` is null here. [Sign-in with an external provider](33-oidc.md) emits
  `auth.login` and `auth.login_failed` with the provider's name.
- No payload has a password, code or token, but `request` has the submitted form.
  Log fields you choose, not the whole request.

<!-- doctest:fragment context=app -->
```gb
gebweb.on(app, "auth.login", func(gebweb.Event event): void {
    let request = event.payload["request"] as gebweb.Request;
    io.println("sign-in from " + request.clientIp());
});
gebweb.on(app, "auth.login_failed", func(gebweb.Event event): void {
    io.println("refused: " + (event.payload["reason"] as string));
});
```

A listener that fails is logged and changes nothing else. Listeners run before the
response is sent, so hand slow work such as mail to a [job](18-background-jobs.md).

A request signed in by a remember-me cookie, and the new session after a password
change, do not emit `auth.login`. In your own password-change route, call
`flows.renewSession`, which takes the same arguments as `completeLogin` and does
not emit the event. In your own two-factor route, call `verifySecondFactor` even
during a lockout, or report the refusal with
`flows.reportFailedLogin(email, user, clientIp, "locked")`.

## Storage

The flows use five tables, all named `gebweb_auth_*`, which `gebweb migrate diff`
never proposes to drop:

| Table | Holds |
|-------|-------|
| `gebweb_auth_tokens` | Remember-me and reset tokens: selector, purpose, user id, validator hash, expiry. |
| `gebweb_auth_state` | Each user's session epoch. |
| `gebweb_auth_throttle` | Failure counters and lock expiry, keyed by a SHA-256 of the address, the user id (second factor) or the client address (an IPv6 address by its /64). |
| `gebweb_auth_totp` | The sealed TOTP secret, whether enrolment is confirmed, and the last accepted step. |
| `gebweb_auth_recovery_codes` | Hashes of the unused recovery codes. |

The flows create whichever of them are missing on their connection at startup
(or on first use, if that comes earlier), leaving existing tables untouched, so
the example above needs no migration step. For explicit control:

- `gebweb.migrateAuthFlows(conn)` creates whatever is missing on `conn`, and
  `gebweb.migrateAuthFlows(app, connection = "default")` does the same on the
  app's default or a named connection. Both are safe to call at every start.
- `gebweb migrate create auth_flows --auth-flows` writes a versioned migration
  with the same tables, an index on `gebweb_auth_tokens.user_id` and a `down`
  block; apply it with `gebweb migrate up`. See [migrations](17-migrations.md).

Inside a request transaction on their connection, such as an `@Auth` route
marked `@Transactional`, the flows run their statements in that transaction,
so they never wait for it. What the response already depends on is kept when
the request rolls back: failed sign-in counts, issued and rotated tokens,
spent two-factor codes, and the sign-out a copied remember-me token causes.
Changes your code asks for, such as `invalidateSessions` or `unlock`, roll
back with the request. See [Transactions](06c-transactions.md).

## Configuration

`gebweb.authFlows(app, provider, opts)` configures the flows once per app and
returns them; `gebweb.authFlows(app)` returns them later, and the `AuthFlows`
type is registered for constructor injection.

An `auth_flows:` section in `config/services.yaml` takes every option except
`clock`, with the usual markers; there `connection` takes a connection name.
With `provider`, the name of a class implementing `gebweb.UserProvider`, the
section configures the flows itself and mounts the [routes](#routes):

```yaml
auth_flows:
  provider: AccountProvider
  secret: "%secret(auth_flows_secret)%"
  passwordMinLength: 12
  lockoutMaxFailures: 10
  routes:
    homePath: /dashboard
```

DI builds the provider at startup, so its constructor can take a repository
or a `db.Connection`; `gebweb.authFlows(app)` before startup builds it then.
`routes` is `true` (the default), `false` for no routes, or the options of
`useAuthFlows`. The routes are listed when the file loads and built at
startup. A section without `provider` fails startup unless code configures
the flows.

The flows' authenticator joins the app's authentication, so a configuration
needs no authentication code. With an `auth` section it runs after the
section's listed `authenticators` and before `apiKey`, `jwt` and `session`,
and the section may name only `user`:

```yaml
auth:
  user: User
auth_flows:
  provider: AccountProvider
```

Without an `auth` section the flows authenticate on their own: `@Auth`,
`@RequiresRole`, `@RequiresPermission` and `@RequiresVerified` work, but
handlers cannot receive the user as a typed parameter until `auth` names its
class. The `auth_flows` section applies before the `auth` section at startup.

A `gebweb.authFlows(app, provider, opts)` call ignores the whole section: the
flows use only `opts`, and the section mounts no routes. A bare
`gebweb.authFlows(app)` reads the section. A `gebweb.useAuthFlows(app, opts)`
call replaces the section's routes. See
[Hook sections](29b-configuration-sections.md#hook-sections).

| Option | Default | Meaning |
|--------|---------|---------|
| `connection` | the default connection | The `db.Connection`, or the name of a connection declared in the [database section](29b-configuration-sections.md#databases), holding the flow tables. An unknown name or a missing default fails startup. |
| `secret` | the CSRF secret | At least 32 characters, with at least 8 different characters, or `ValueError`; derives the sealing and hashing keys. |
| `clock` | system time | A callable returning Unix seconds; inject one in tests. |
| `issuer` | the app title | The issuer shown in authenticator apps. |
| `passwordMinLength` | `8` | Minimum length for reset and change. |
| `verifyTtl`, `resetTtl`, `rememberTtl`, `pendingTtl` | `86400`, `3600`, `2592000`, `300` | Lifetimes in seconds. |
| `rememberCookie` | `"geb_remember"` | The remember-me cookie name. |
| `lockoutMaxFailures`, `lockoutWindow`, `lockoutSeconds`, `ipMaxFailures` | `5`, `900`, `900`, `20` | Lockout policy. |
| `rateLimit` | `{limit: 10, window: 60}` outside `dev` and `test`, off in them | Requests per client address per route in `window` seconds on the `POST` routes; `false` turns it off, `true` turns the default on in every environment. |
| `maxPendingResets` | `8` | Password-reset requests still running in the background at once. Beyond it a forgot-password request gets the usual answer, but no reset is sent and `password reset dropped: too many pending` is logged as a warning. |
| `totpAlgorithm`, `totpDigits`, `totpPeriod`, `totpWindow` | `"SHA1"`, `6`, `30`, `1` | TOTP parameters: algorithm `SHA1`, `SHA256` or `SHA512`. |
| `recoveryCodeCount` | `10` | Codes issued per enrolment or regeneration. |
| `mailFrom` | the mailer's default | Sender address for flow mail. |
| `verifySubject`, `resetSubject` | `"Confirm your email address"`, `"Reset your password"` | Mail subjects. |
| `verifyMailTemplate`, `resetMailTemplate` | built-in HTML | View templates for the mail bodies. |

An unknown option is an error. A mail template receives `url` and `email`, plus
`expiresInHours` (verification) or `expiresInMinutes` (reset).

## Testing

Inject a clock to test expiry, lockout and TOTP steps without waiting, and use
`gebweb.memoryMailer()` to read the links that would be mailed. Run the tests
with an in-memory SQLite database on both runtimes. By default
`TestClient` does not keep cookies. Pass `{"cookieJar": true}`, or carry
`geb_sid`, `geb_remember` and `geb_csrf` between requests yourself; see
[testing](14-testing.md#browser-flows-with-cookies-and-redirects).

## Reference

| Surface | Purpose |
|---------|---------|
| `gebweb.authFlows(app, provider, opts)` / `gebweb.authFlows(app)` | Configure, then fetch, the `AuthFlows` service. |
| `gebweb.useAuthFlows(app, opts)` | Mount the `/auth/...` routes. |
| `gebweb.migrateAuthFlows(conn)` / `gebweb.migrateAuthFlows(app, connection = "default")` | Create missing flow tables on a connection, or on the app's default or named connection. |
| `gebweb.UserProvider` | The account-store contract you implement. |
| `flows.authenticator()` | Session and remember-me authenticator; joins the app's authentication automatically. |
| `flows.attempt`, `completeLogin`, `beginTwoFactor`, `logout` | Sign-in building blocks for custom routes. |
| `flows.renewSession` | A fresh session for a user who is already signed in, without the `auth.login` event. |
| `flows.reportFailedLogin(email, user, clientIp, reason)` | Emit `auth.login_failed` from a custom route. |
| `flows.sendVerification`, `verifyEmail` | Email verification. |
| `flows.requestPasswordReset`, `resetPassword`, `changePassword`, `passwordProblem` | Passwords. |
| `flows.drain()` | Wait for password-reset requests still running in the background. |
| `flows.invalidateSessions`, `revokeRememberTokens` | End a user's sessions or remember-me tokens. |
| `flows.beginTotpEnrollment`, `confirmTotpEnrollment`, `verifySecondFactor`, `regenerateRecoveryCodes`, `disableTwoFactor`, `hasTwoFactor` | Two-factor. |
| `gebweb.totpCode`, `gebweb.totpUri` | TOTP helpers. |
| `@RequiresVerified` | Route gate for verified addresses. |
| `@AuthRateLimit` | Per-client limit on sign-in style routes, set by `rateLimit`. |

Related chapters: [Building authentication](40-authentication.md),
[Authentication and roles](08-auth.md), [Session stores](24a-session-stores.md),
[CSRF](23-csrf.md), [Signed URLs](27b-signed-urls.md), [Mailer](20-mailer.md)
and [Migrations](17-migrations.md).
