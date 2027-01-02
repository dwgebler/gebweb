# Session stores

<!-- doctest:strict -->

A session is data your app keeps about one visitor between requests, such as who
is signed in or what is in the cart. The browser sends a cookie with each
request, and the session store finds the data that belongs to it. A `session`
section in `config/services.yaml` turns sessions on and chooses the store:
files, Redis, a database, memory or an encrypted cookie. Flash messages, form
state, session authentication and OIDC sign-in all use it.

| You want to | See |
|---|---|
| Compare the stores | [The built-in stores](#the-built-in-stores) |
| Turn sessions on | [Choosing the store in configuration](#choosing-the-store-in-configuration) |
| Read and write session data in a handler | [Using the store in your code](#using-the-store-in-your-code) |
| Sign users in safely | [Rotation when the signed-in user changes](#rotation-when-the-signed-in-user-changes) |
| Write your own store | [Custom stores](#custom-stores) |

## The built-in stores

The stores come from Geblang's `web.session` module and all implement
`web.session.SessionStore`:

| Store | Where the data lives | Shared across instances | Notes |
|-------|----------------------|-------------------------|-------|
| `fileSessionStore(directory, ttl)` | JSON files | Only on a shared disk | Simple single-server deployments. |
| `redisSessionStore(client, prefix, ttl)` | Redis keys | Yes | Rotation on sign-in is one atomic script. |
| `databaseSessionStore(conn, table, ttl)` | A SQL table | Yes | Call `install()` to create the table. |
| `memorySessionStore(ttl, maxSessions)` | Process memory | No | Development, tests and single-process apps. |
| `cookieSessionStore(keys, ttl)` | The browser cookie, encrypted | Yes, nothing is stored | Data is limited to about 4 KiB and sessions cannot be revoked early. |

Every store keeps one session id across ordinary saves and issues a new one
when the signed-in identity changes; see
[Authentication](08-auth.md) and the Geblang manual's `web.session` reference
for the store contract.

### Database store

`session.databaseSessionStore(conn, table, ttl)` keeps each session as a row.
When the app uses the store, through `useSession` or a `session` section with
`driver: database`, its statements join a request transaction open on the same
connection, so a `@Transactional` route never waits for its own session, on
SQLite as on a server database. Session writes are kept when the request rolls
back: a flash message added to a 422 response, or a new session id in its
cookie, is still there on the next request. `gebweb.sessionStore(app)` returns
this store; it is still a `session.DatabaseSessionStore`. See
[Transactions](06c-transactions.md#framework-stores).

### Memory store

`session.memorySessionStore(ttl = 3600, maxSessions = 10000)` keeps sessions in
the process. It is safe for concurrent requests, expires each session `ttl`
seconds after its last save, removes expired sessions during saves at most once
a minute, and evicts the oldest session when a new one would exceed
`maxSessions`. Sessions are lost on restart and each instance has its own, so a
load-balanced deployment needs sticky sessions or another store.

### Encrypted cookie store

`session.cookieSessionStore(keys, ttl = 3600)` encrypts the whole session with
AES-256-GCM into the cookie, so there is no server-side storage.

- Each key is 32 bytes: 64 hex characters, base64 text or a `bytes` value.
  Pass a list to rotate keys: the first encrypts, every key decrypts.
- The expiry travels inside the encrypted cookie. A modified, expired or
  foreign-key cookie reads as an empty session.
- A session that would make the cookie larger than 4096 bytes raises an error
  when it is saved; keep large data in the database and store its id.
- Signing out deletes the cookie in that browser, but a copy of the cookie
  taken earlier stays valid until it expires. Use a short `ttl`, or a
  server-side store when sessions must be revocable.

Each save writes a new cookie value, and Gebweb's [CSRF](23-csrf.md) cookie is
re-bound to it automatically, so forms rendered earlier keep working.

## Choosing the store in configuration

A `session:` section in the loaded configuration turns sessions on when the
app starts, and `gebweb.sessionStore(app)` returns the store it builds. Put
this in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
session:
  driver: memory
  ttl: 1800
  maxSessions: 5000
  cookie:
    sameSite: Strict
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import web.session as session;

let app = gebweb.app([], {"docs": false});
let store = gebweb.sessionStore(app) as session.MemorySessionStore;
io.println([store.ttl, store.maxSessions]);
io.println(app.sessionCookieOptions["sameSite"]);
```

```text
[1800, 5000]
Strict
```

`driver` selects the store. `ttl` (default 3600 seconds) and `cookieName`
(default `geb_sid`) apply to every driver, `cookie` holds the session cookie
attributes that `useSession` accepts as `opts.cookie`, `identityKeys` the
list it accepts as `opts.identityKeys` (see
[Rotation](#rotation-when-the-signed-in-user-changes)), and the other options
depend on the driver:

| Driver | Options |
|--------|---------|
| `file` | `directory` (required) |
| `memory` | `maxSessions` (10000), `sweepIntervalSeconds` (60) |
| `redis` | `client` (a client of the [`redis` section](29c-backend-sections.md#redis-clients), or `@service-id` of a Redis client) or `address` (`host:port`) with `tls` and `timeoutMs`, `prefix` (`session:`); with neither, the default client of the `redis` section |
| `database` | `connection` (`@service-id`; defaults to the registered `db.Connection`), `table` (`sessions`), `install` (`false`) |
| `cookie` | `keys` (required), `maxBytes` (4096) |

Values may use the usual markers, for example `keys: ["%secret(session.key)%"]`
(see [Configuration](29a-secrets.md#secrets)). A key no driver accepts, or
a value of the wrong type, fails when the file loads, naming the file, section
and key. An unknown driver, an option the chosen driver does not accept or a
missing required option raises an error naming it when the store is built, at
startup or in `useSession`.

In code, `gebweb.useSession(app, store, opts)` registers a store, such as a
[custom store](#custom-stores), and replaces the section entirely;
`gebweb doctor` reports the section it overrides. `useSession(app, null,
{"driver": "memory", "cookie": {...}})` builds its store from those options
alone, so options without a store need `driver`. `enabled: false` in the
section leaves sessions off unless code calls `useSession`.

`gebweb.sessionStoreFromConfig(app, config)` builds a store from a dictionary
of the same shape without registering it, for example to build the store in
code from your own settings:

<!-- doctest:fragment context=script -->
```gb
func sessionsFor(gebweb.GebwebApp app, string key): any {
    return gebweb.sessionStoreFromConfig(app, {"driver": "cookie", "keys": [key], "ttl": 900});
}
```

## Rotation when the signed-in user changes

A session id that survives sign-in allows session fixation: someone who planted
the id in the victim's browser before sign-in shares the signed-in session
afterwards. Calling `session.regenerate` in the login handler avoids that, and
Gebweb also checks every response for it. When a request sends a session
cookie and the response saves under that same id, Gebweb compares the
session's identity keys before and after the request. If they differ, it moves
the saved data to a new id, deletes the old record, keeps the cookie attributes
the handler chose (such as a longer `maxAge`) and rotates the
[CSRF](23-csrf.md) nonce as an explicit sign-in does.

This login handler only calls `save`, and still gets a new id. It uses the
configured store, injected as described in
[Using the store in your code](#using-the-store-in-your-code).

A store writes only the cookie options it is given plus `Path=/`, `Max-Age`,
`HttpOnly` and `SameSite=Lax`. With an empty options dictionary, `{}`, the
cookie has no `Secure` flag, even over HTTPS, and the `session` section's
`cookie` keys are not applied. The handlers here pass
`gebweb.sessionCookieOptions(app, request)`, which adds `Secure` over HTTPS and
then those keys:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import web.session as session;

class LoginPages {
    session.SessionStore sessions;
    gebweb.GebwebApp app;

    func LoginPages(session.SessionStore sessions, gebweb.GebwebApp app) {
        this.sessions = sessions;
        this.app = app;
    }

    @Post("/cart")
    func cart(gebweb.Request request): dict<string, any> {
        let data = this.sessions.load(request.toDict());
        data["cart"] = 2;
        return this.saveSession({"status": 204, "headers": {}, "body": ""}, data, request);
    }

    @Post("/login")
    func login(gebweb.Request request): dict<string, any> {
        let data = this.sessions.load(request.toDict());
        data["user"] = "ada";
        let response = {"status": 303, "headers": {"Location": "/"}, "body": ""};
        return this.saveSession(response, data, request);
    }

    func saveSession(dict<string, any> response, dict<string, any> data, gebweb.Request request): dict<string, any> {
        let options = gebweb.sessionCookieOptions(this.app, request);
        return this.sessions.save(response, data, options, request.toDict());
    }
}

func setCookie(any headers): string {
    let cookie = (headers as dict<string, any>)["Set-Cookie"];
    return (cookie instanceof list ? (cookie as list<any>)[0] : cookie) as string;
}

func sessionId(any headers): string {
    return setCookie(headers).split(";")[0].substring("geb_sid=".length());
}

let app = gebweb.app([LoginPages], {"docs": false});
let sessions = gebweb.sessionStore(app);
let client = gebweb.TestClient(app, {"baseUrl": "https://example.test/"});

string before = sessionId(client.request("POST", "/cart", "", {}).headers);
let response = client.request("POST", "/login", "", {"Cookie": "geb_sid=" + before});
string after = sessionId(response.headers);
io.println(after != before);
io.println(setCookie(response.headers).contains("Secure"));
io.println(sessions.load({"headers": {"Cookie": "geb_sid=" + before}}));
io.println(sessions.load({"headers": {"Cookie": "geb_sid=" + after}}));
```

```text
true
true
{}
{"cart": 2, "user": "ada"}
```

The identity keys default to `user`, `id`, `userId`, `user_id` and `sub`, which
cover `web.auth.login` (it stores `user`) and the usual `useSessionAuth`
loaders. Name your own with `identityKeys`, or set `[]` to turn the check off:

```yaml
session:
  driver: memory
  identityKeys: [accountId, tenant]
```

The rules:

- Signing in, signing out by removing the keys, and switching to another user
  all rotate the id.
- Other changes (a cart, flash messages, form state) keep the id, so a second
  tab or a slow request still using the cookie keeps working.
- A response that already set a different id (from `regenerate`, `clear` or a
  first save) is left alone, and so is a request without a session cookie,
  because its first save issues a fresh id anyway.
- When the request fails, with an exception, a failed COMMIT or an error status,
  and its response does not send the session cookie, a sign-in or switch of user
  that it saved under the existing id is undone by deleting that session. Other
  changes, a sign-out included, are kept. This applies to stores from the
  `session` section, except `cookie`, which has nothing to undo, and to database
  stores passed to `useSession`, when `save` gets the request as its fourth
  argument.
- The check loads the session once more per request that sends a session
  cookie, and once more after a save that kept the id.
- Encrypted cookie sessions get a new cookie value on every save, so they never
  need rotating.
- Only the store registered with `useSession` (or `useSessionAuth`) is
  checked; a store used only through `sessionAuthenticator` is not.

## Using the store in your code

The store the app uses, whether the `session` section built it or
`useSession` set it, injects into a constructor parameter typed
`web.session.SessionStore`, and `gebweb.sessionStore(app)` returns it. A
handler that writes its own session data, such as a sign-in, uses it:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import web.session as session;

class Visits {
    session.SessionStore sessions;
    gebweb.GebwebApp app;

    func Visits(session.SessionStore sessions, gebweb.GebwebApp app) {
        this.sessions = sessions;
        this.app = app;
    }

    @Post("/visit")
    func visit(gebweb.Request request): dict<string, any> {
        let data = this.sessions.load(request.toDict());
        data["visits"] = ((data.get("visits") ?? 0) as int) + 1;
        let response = {"status": 200, "headers": {}, "body": "visit " + (data["visits"] as string)};
        let options = gebweb.sessionCookieOptions(this.app, request);
        return this.sessions.save(response, data, options, request.toDict());
    }
}

let app = gebweb.app([Visits], {"docs": false});
let client = gebweb.TestClient(app, {"cookieJar": true});
io.println(client.post("/visit", {}).text());
io.println(client.post("/visit", {}).text());
io.println(gebweb.sessionStore(app) instanceof session.MemorySessionStore);
```

```text
visit 1
visit 2
true
```

Called before the app starts, `gebweb.sessionStore` builds the section's store
then. An app with neither a section nor a `useSession` call has no store, and
both the accessor and the injection fail with an error saying so.

## Custom stores

A custom store implements `web.session.SessionStore`. This one, in
`src/audited_sessions.gb`, logs each rotation:

<!-- doctest:file audited_sessions.gb -->
```gb
module audited_sessions;
import io;
import web.session as session;

export class AuditedSessions implements session.SessionStore {
    session.MemorySessionStore inner;
    string cookieName;

    func AuditedSessions() {
        this.inner = session.memorySessionStore();
        this.cookieName = this.inner.cookieName;
    }

    func load(dict<string, any> request): dict<string, any> {
        return this.inner.load(request);
    }

    func save(dict<string, any> response, dict<string, any> data, dict<string, any> options, dict<string, any> request = {}): dict<string, any> {
        return this.inner.save(response, data, options, request);
    }

    func regenerate(dict<string, any> response, dict<string, any> data, dict<string, any> options, dict<string, any> request = {}): dict<string, any> {
        io.println("session rotated");
        return this.inner.regenerate(response, data, options, request);
    }

    func clear(dict<string, any> response, dict<string, any> request): dict<string, any> {
        return this.inner.clear(response, request);
    }
}
```

`useSession` checks the store when it is registered:

- **Older stores.** Stores written before the interface existed, with only
  `load(request)` and `save(response, data, options)` methods, are still
  accepted. Without `regenerate`, a sign-in calls the store's `clear`, when it
  has one, and then `save`.
- **Automatic rotation** uses the same path, so it needs a store with
  `regenerate`, or with `clear` and a `save` that issues a new id once the old
  record is gone. A store with neither cannot rotate: the response keeps its id
  and Gebweb logs a warning.
- **Anything else**, such as a dictionary or an object missing `save`, is
  rejected with an error naming what is missing.
- **The cookie name** is read from a `cookieName` field, `geb_sid` when there is
  none.
