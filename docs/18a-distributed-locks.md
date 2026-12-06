# Distributed locks

<!-- doctest:strict -->

A distributed lock lets one process, out of every instance of the app, do a
piece of work at a time: rebuild a report, charge a subscription, or run a
scheduled task. A `locks` section in `config/services.yaml` chooses where
locks live (see [Configuration](#configuration)) and `gebweb.locks(app)` hands
them out.

A lock is a lease: it has an owner token and an expiry. Only the owner can
release or extend it, and once it expires anyone can take it, so a crashed
holder never blocks the work for longer than the lease.

## Acquiring a lock

The examples keep locks in process memory:

<!-- doctest:file config/services.yaml -->
```yaml
locks:
  driver: memory
```

`acquire(key, ttlSeconds)` returns a `gebweb.Lock`, or null when another owner
holds the key. `release()` and `extend(ttlSeconds)` return false once the lock
is no longer yours, because it expired or was released:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let locks = gebweb.locks(app);

let lock = locks.acquire("invoice:42", 30);
io.println(lock != null);
io.println(locks.acquire("invoice:42", 30) == null);
let held = lock as gebweb.Lock;
io.println(held.extend(60));
io.println(held.release());
io.println(held.release());
io.println(locks.acquire("invoice:42", 30) != null);
```

```text
true
true
true
true
false
true
```

A key is 1 to 191 characters and the TTL is a positive number of seconds.
Choose a TTL longer than the work, or call `extend` while it runs: a lock that
expires mid-task can be taken by another instance.

## withLock

`withLock(key, ttlSeconds, fn, waitSeconds = 0)` runs `fn` while holding the
lock, returns its result and releases the lock afterwards, also when `fn`
throws. If the lock is held it waits up to `waitSeconds`, checking every
`pollMs` (100 by default), and then throws `gebweb.LockUnavailableError`:

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
let locks = gebweb.locks(app);

io.println(locks.withLock("report", 60, func(): string { return "built"; }));

locks.acquire("report", 60);
try {
    locks.withLock("report", 60, func(): string { return "built"; }, waitSeconds: 1);
} catch (gebweb.LockUnavailableError e) {
    io.println("busy: ${e.key}");
}
```

```text
built
busy: report
```

In a controller, inject the app and take the lock around the work:

<!-- doctest:fragment context=script -->
```gb
class BillingController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func BillingController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Post("/accounts/{id}/charge")
    func charge(int id): gebweb.Response {
        try {
            gebweb.locks(this.app).withLock("charge:${id}", 30, func(): void {
                io.println("charging ${id}");
            });
        } catch (gebweb.LockUnavailableError e) {
            return this.json({"status": "already running"}, 409);
        }
        return this.json({"status": "charged"});
    }
}
```

## Scheduled tasks

`@Scheduled(..., withoutOverlapping: true)` runs a task under the lock
`scheduler:<id>`, so a run is skipped while an earlier one is still going on
any instance. See [Background jobs](18-background-jobs.md#runs-that-must-not-overlap).

## Stores

| Store | Where leases live | Shared across instances |
|-------|-------------------|-------------------------|
| `gebweb.DatabaseLockStore(conn, table = "gebweb_locks", install = true)` | A SQL table on SQLite, PostgreSQL or MySQL | Yes |
| `gebweb.RedisLockStore(opts)` | Redis keys set with `NX` and `PX` | Yes |
| `gebweb.MemoryLockStore()` | Process memory | No; tests, development and single-instance apps |

The database store keeps one row per held key with its owner token and expiry
in milliseconds. Taking a lock inserts the row, or takes over a row whose
expiry has passed; release and extend only touch a row whose owner matches.
Expiry is compared with each instance's clock, so keep instance clocks in
sync. The store creates its table when constructed; pass `install = false`
and create it in a migration instead if you prefer:

```sql
CREATE TABLE gebweb_locks (
    lock_key VARCHAR(191) NOT NULL PRIMARY KEY,
    owner VARCHAR(64) NOT NULL,
    expires_at BIGINT NOT NULL
);
```

The Redis store sets `<prefix><key>` (prefix `gebweb:lock:`) to the owner
token with a millisecond expiry, and releases and extends with a script that
first checks the token, so expiry follows the Redis server clock. It takes
`address` with optional `password`, `db`, `poolSize` and `tls`, or `client` (one
Redis client, used by one caller at a time), or `pool`. Unlike the Redis cache
store it does not fail open: a Redis error is raised to the caller.

## Configuration

A `locks:` section in `config/services.yaml` turns locks on when the app
starts, or at the first `gebweb.locks(app)` before that; `enabled: false`
leaves them off:

```yaml
locks:
  driver: redis
  client: locking
  prefix: "myapp:lock:"
  pollMs: 50
```

| Driver | Options |
|--------|---------|
| `database` (default) | `connection` (a declared connection name or `@service-id`; defaults to the default connection), `table` (`gebweb_locks`), `install` (`true`) |
| `redis` | `client` (a client of the [`redis` section](29-services-yaml.md#redis-clients), or `@service-id` of a Redis client) or `address` with `password`, `db`, `poolSize` and `tls`; `prefix` (`gebweb:lock:`); with neither, the default client of the `redis` section |
| `memory` | none |

`pollMs` applies to every driver. With no `driver` the database driver is
used on the default connection:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
locks: {}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.locks(app).acquire("nightly", 60);
let conn = gebweb.connection(app);
io.println(conn.query("SELECT lock_key FROM gebweb_locks").all()[0]["lock_key"]);
```

```text
nightly
```

In code, `gebweb.useLocks(app, store)` or `gebweb.useLocks(app, options)`
replaces the section entirely, and `gebweb doctor` reports the section it
overrides; `gebweb.useLocks(app)` with neither reads the section, and with no
section uses the database driver on the default connection. Without a section
or a call, `gebweb.locks(app)` fails. An unknown driver or an option the driver does not
accept raises an error naming it. `gebweb.lockStoreFromConfig(app, config)` builds a store from a
dictionary shaped like the section without registering it.

## Custom stores

A store implements `gebweb.LockStore` with three methods taking the key, the
owner's token and, where relevant, a TTL in milliseconds:
`acquire(key, token, ttlMs)`, `release(key, token)` and
`extend(key, token, ttlMs)`, each returning whether it succeeded. Acquire must
succeed only when the key is free or its lease has expired, and release and
extend only for the token that holds an unexpired lease. A store instance has
no configuration key, so register it in code. This one, in
`src/audited_locks.gb`, logs each lock taken:

<!-- doctest:file audited_locks.gb -->
```gb
module audited_locks;
import gebweb;
import io;

export class AuditedLocks implements gebweb.LockStore {
    gebweb.MemoryLockStore inner;

    func AuditedLocks() {
        this.inner = gebweb.MemoryLockStore();
    }

    func acquire(string key, string token, int ttlMs): bool {
        bool taken = this.inner.acquire(key, token, ttlMs);
        if (taken) {
            io.println("locked ${key}");
        }
        return taken;
    }

    func release(string key, string token): bool {
        return this.inner.release(key, token);
    }

    func extend(string key, string token, int ttlMs): bool {
        return this.inner.extend(key, token, ttlMs);
    }
}
```

<!-- doctest:run -->
```gb
import audited_locks;
import gebweb;

let app = gebweb.app([], {"docs": false});
gebweb.useLocks(app, audited_locks.AuditedLocks());
gebweb.locks(app).withLock("export", 30, func(): void {});
```

```text
locked export
```
