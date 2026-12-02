# Session stores

<!-- doctest:strict -->

`gebweb.useSession(app, store)` gives the app a session: the store that flash
messages, form state, session authentication and OIDC sign-in read and write.
This chapter covers the stores Geblang provides, how to choose one from
configuration, and what a custom store must implement.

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

### Memory store

`session.memorySessionStore(ttl = 3600, maxSessions = 10000)` keeps sessions in
the process. It is safe for concurrent requests, expires each session `ttl`
seconds after its last save, removes expired sessions during saves at most once
a minute, and
evicts the oldest session when a new one would exceed `maxSessions`. Sessions
are lost on restart and each instance has its own, so a load-balanced
deployment needs sticky sessions or another store.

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

This login handler only calls `save`, and still gets a new id:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import web.session as session;

let sessions = session.memorySessionStore();

class LoginPages {
    @Post("/login")
    func login(gebweb.Request request): dict<string, any> {
        let data = sessions.load(request.toDict());
        data["user"] = "ada";
        let response = {"status": 303, "headers": {"Location": "/"}, "body": ""};
        return sessions.save(response, data, {}, request.toDict());
    }
}

func sessionId(any headers): string {
    let cookie = (headers as dict<string, any>)["Set-Cookie"];
    let first = (cookie instanceof list ? (cookie as list<any>)[0] : cookie) as string;
    return first.split(";")[0].substring("geb_sid=".length());
}

let app = gebweb.app([LoginPages()], {"docs": false});
gebweb.useSession(app, sessions);

string before = sessionId(sessions.save({}, {"cart": 2}, {})["headers"]);
let client = gebweb.TestClient(app);
let response = client.request("POST", "/login", "", {"Cookie": "geb_sid=" + before});
string after = sessionId(response.headers);
io.println(after != before);
io.println(sessions.load({"headers": {"Cookie": "geb_sid=" + before}}));
io.println(sessions.load({"headers": {"Cookie": "geb_sid=" + after}}));
```

```text
true
{}
{"cart": 2, "user": "ada"}
```

The identity keys default to `user`, `id`, `userId`, `user_id` and `sub`, which
cover `web.auth.login` (it stores `user`) and the usual `useSessionAuth`
loaders. Name your own with `identityKeys`, or pass `[]` to turn the check off:

<!-- doctest:fragment context=app -->
```gb
gebweb.useSession(app, session.memorySessionStore(), {"identityKeys": ["accountId", "tenant"]});
```

The rules:

- Signing in, signing out by removing the keys, and switching to another user
  all rotate the id.
- Other changes (a cart, flash messages, form state) keep the id, so a second
  tab or a slow request still using the cookie keeps working.
- A response that already set a different id (from `regenerate`, `clear` or a
  first save) is left alone, and so is a request without a session cookie,
  because its first save issues a fresh id anyway.
- The check loads the session once more per request that sends a session
  cookie, and once more after a save that kept the id.
- Encrypted cookie sessions get a new cookie value on every save, so they never
  need rotating.
- Only the store registered with `useSession` (or `useSessionAuth`) is
  checked; a store used only through `sessionAuthenticator` is not.

## Choosing the store in configuration

With no store argument, `gebweb.useSession(app)` builds the store from the
`session:` section of the loaded configuration. Put this in
`config/services.yaml`:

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
gebweb.useSession(app);
let store = app.sessionStore as session.MemorySessionStore;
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
list it accepts as `opts.identityKeys`, and the other options
depend on the driver:

| Driver | Options |
|--------|---------|
| `file` | `directory` (required) |
| `memory` | `maxSessions` (10000), `sweepIntervalSeconds` (60) |
| `redis` | `client` (`@service-id` of a Redis client) or `address` (`host:port`), `prefix` (`session:`) |
| `database` | `connection` (`@service-id`; defaults to the registered `db.Connection`), `table` (`sessions`), `install` (`false`) |
| `cookie` | `keys` (required), `maxBytes` (4096) |

Values may use the usual markers, for example
`keys: ["%secret(session.key)%"]` (see [services.yaml](29-services-yaml.md)).
An unknown driver, an option the driver does not accept, a missing required
option or a wrong value type raises an error naming it when `useSession` runs.

`gebweb.sessionStoreFromConfig(app, config)` builds a store from a dictionary
of the same shape without registering it, for example to build the store in
code from your own settings:

<!-- doctest:fragment context=script -->
```gb
func sessionsFor(gebweb.GebwebApp app, string key): any {
    return gebweb.sessionStoreFromConfig(app, {"driver": "cookie", "keys": [key], "ttl": 900});
}
```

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

`useSession` checks the store when it is registered. Stores written before the
interface existed, with only `load(request)` and
`save(response, data, options)` methods, are still accepted: without
`regenerate`, a sign-in calls the store's `clear`, when it has one, and then
`save`. Automatic rotation uses the same path, so it needs a store with
`regenerate`, or with `clear` and a `save` that issues a new id once the old
record is gone. A store with neither cannot rotate: the response keeps its id
and Gebweb logs a warning. Anything
else, such as a dictionary or an object missing `save`, is rejected with an
error naming what is missing. The cookie name is read from a `cookieName`
field, `geb_sid` when there is none.
