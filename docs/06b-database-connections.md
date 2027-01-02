# Database connections and concurrency

<!-- doctest:strict -->

A Gebweb app shares one database connection pool across all of its requests,
jobs and scheduled tasks. Configuration usually builds the pool: the app opens
it at startup and closes it at shutdown. An entry point can also open the pool
itself and register it. This chapter covers both, how many requests and
connections to allow, what happens when traffic exceeds them, and SQLite's
limits.

The pool is Geblang's `db.Connection`; its options and statistics are
described in the Geblang manual's database reference, under "Pool sizing and
concurrency".

| You want to | See |
|---|---|
| Declare the database | [Configuring connections](#configuring-connections) |
| Size the pool | [One pool per process](#one-pool-per-process), [Choosing the numbers](#choosing-the-numbers) |
| Use the connection in a repository | [Giving the pool to the app](#giving-the-pool-to-the-app) |
| Open the pool yourself | [Opening the pool in code](#opening-the-pool-in-code) |
| Run several statements as one unit | [Transactions](#transactions), [Transactions that repositories join](06c-transactions.md) |
| Decide what happens under too much load | [Requests, connections and queues](#requests-connections-and-queues) |
| Count connections across apps and workers | [Workers and the connection budget](#workers-and-the-connection-budget) |
| Use a second database | [Multiple databases](#multiple-databases) |
| See whether the pool is too small | [Watching the pool](#watching-the-pool) |
| Run on SQLite | [SQLite](#sqlite) |

## Configuring connections

Declare the connections in `config/services.yaml`:

```yaml
database:
  url: "%env(APP_DATABASE:-sqlite:var/app.db)%"
  maxOpenConns: 16
  connMaxLifetimeMs: 1800000
  connections:
    reports: {}
```

`DATABASE_URL` overrides the default connection's `url` and
`DATABASE_REPORTS_URL` supplies the `reports` URL. The rules:

- **The section turns connections on.** `database: {}` with `DATABASE_URL` set
  creates the default connection, while `DATABASE_URL` without a section creates
  none.
- **Injection.** The default injects as `db.Connection`. A parameter marked
  `@Connection("reports")` receives the named one, and
  `gebweb.connection(app, "reports")` returns it.
- **Opening.** The startup phase of `gebweb.cli`, `serve`, `listen`,
  `TestClient` and the workers opens every declared connection, so a bad URL
  fails before the app serves.
- **Closing.** `gebweb.shutdown` closes them after the shutdown hooks.

The full key list, precedence rules and a runnable example are in
[Configuration](29b-configuration-sections.md#databases).

Registering `db.Connection` from code replaces the configured default; the
framework never opens the default then, and never closes a connection it did
not build. See [Opening the pool in code](#opening-the-pool-in-code).

## One pool per process

`db.Connection` is a pool. Each query borrows a connection and returns it when
the query finishes, so concurrent requests using the same `db.Connection` run
in parallel, up to the pool's `maxOpenConns`. Each connection of the
`database` section is one pool for the whole process, sized by these keys:

| Option | Effect |
|--------|--------|
| `maxOpenConns` | The most connections open at once; extra queries wait for one. Unlimited by default. |
| `maxIdleConns` | Idle connections kept for reuse; defaults to `maxOpenConns` when only that is set. |
| `connMaxLifetimeMs` | Replace connections after this age, for databases or proxies that drop old ones. |
| `connMaxIdleTimeMs` | Close connections idle for this long. |

Never open a connection per request, repository or controller: each pays the
connect and authentication cost, and the number of database connections then
grows with traffic instead of staying within the pool.

## Giving the pool to the app

Repositories take the pool in their constructor, and everything that needs a
repository asks for it as a constructor parameter. With the connection
declared in configuration, the container builds the whole chain:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
  maxOpenConns: 1
```

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

class OrderRepository {
    db.Connection conn;

    func OrderRepository(db.Connection conn) {
        this.conn = conn;
    }

    func count(): int {
        let row = this.conn.queryOne("SELECT count(*) AS n FROM orders");
        return (row as dict<string, any>)["n"] as int;
    }
}

@Controller("/orders")
class OrderController {
    OrderRepository orders;

    func OrderController(OrderRepository orders) {
        this.orders = orders;
    }

    @Get("/count")
    func count(): dict<string, any> {
        return {"count": this.orders.count()};
    }
}

let app = gebweb.app();
let client = gebweb.TestClient(app);
let conn = gebweb.connection(app);
conn.exec("CREATE TABLE orders (id INTEGER PRIMARY KEY)");
conn.exec("INSERT INTO orders (id) VALUES (1), (2)");
io.println(client.get("/orders/count").text());
io.println("pool size ${conn.stats()["maxOpenConnections"]}");
```

Output:

```text
{"count":2}
pool size 1
```

The repository is shared by every request, which is safe because its only state
is the pool. Never keep per-request state, such as "the current user" or "the
open transaction", in a repository's fields; see
[Give database resources an owner](39-best-practices.md#give-database-resources-an-owner).
The `TestClient` starts the app, which opens the connection, and
`gebweb.shutdown` closes it.

### Opening the pool in code

When a connection cannot be described in configuration, for example because
its settings are assembled at runtime, the entry point can open the pool,
register it as `db.Connection` and own its cleanup. A registered connection
replaces the configured default, which the framework then never opens, and
stays yours to close:

<!-- doctest:code-config shows the code alternative to the database section -->
<!-- doctest:run file=main.gb -->
```gb
module main;
import db;
import gebweb;
import gebweb.cli as cli;
import sys;

@Controller("/orders")
class OrderController {
    db.Connection conn;

    func OrderController(db.Connection conn) {
        this.conn = conn;
    }

    @Get("/count")
    func count(): dict<string, any> {
        return this.conn.queryOne("SELECT count(*) AS n FROM orders") as dict<string, any>;
    }
}

export func main(list<string> args): int {
    cli.checkArgs(args, {"name": "orders"});
    let conn = db.Connection({
        "driver": "sqlite",
        "dsn": sys.getenv("ORDERS_DB") ?? "orders.db",
        "maxOpenConns": 4,
    });
    let app = gebweb.app();
    gebweb.onShutdown(app, "database", func(): void {
        conn.close();
    });
    gebweb.registerInstance(app, db.Connection, conn);
    gebweb.cli(app, {"name": "orders"});
    return 0;
}
```

```text
METHOD  PATH                          HANDLER
GET     /orders/count                 OrderController.count
```

The shutdown hook closes the pool after the server stops taking requests.
[Deployment](37-deployment.md#setup-and-resource-ownership) shows how to keep
cleanup correct when setup fails before serving.

## Transactions

Begin a transaction in the method that owns the operation, pass the
`db.Transaction` to every step that belongs to it, and commit or roll back
before returning. Queries made through the pool while a transaction is open
use a different connection and are not part of it.

<!-- doctest:fragment context=script -->
```gb
class AccountRepository {
    db.Connection conn;

    func AccountRepository(db.Connection conn) {
        this.conn = conn;
    }

    func transfer(int from, int to, int amount): void {
        let tx = this.conn.begin(2000);
        try {
            tx.exec("UPDATE accounts SET balance = balance - ? WHERE id = ?", amount, from);
            tx.exec("UPDATE accounts SET balance = balance + ? WHERE id = ?", amount, to);
            tx.commit();
        } catch (Error e) {
            tx.rollback();
            throw e;
        }
    }
}
```

A transaction holds its connection for its whole life, so keep network calls
(HTTP clients, mail, message brokers) outside it. `begin(2000)` gives it a
two-second budget, which includes waiting for a free connection.

## Requests, connections and queues

Each request runs on its own goroutine, with no limit unless you set one.
Three independent limits sit between a client and the database:

```text
client
  |
  v
server limit     maxConcurrent / queueSize / onOverload   (gebweb.cli "server" options)
  |              at the cap: reject with 503, queue, or drop
  v
admission gate   maxConcurrent                             (admissionControl section)
  |              at the cap: 503 with Retry-After, no queue
  v
handler
  |
  v
database pool    maxOpenConns                              (database section)
                 at the cap: wait for a free connection
```

### Server limit

The server's `maxConcurrent` caps the handlers running at once. `queueSize`
holds further requests until a slot opens. `onOverload` says what happens when
the queue is full too: `"reject"` (a 503), `"wait"` (queue without limit) or
`"drop"` (close the connection). Set them in the `server` section:

```yaml
server:
  maxConcurrent: 128
  queueSize: 256
  onOverload: reject
```

or in the `server` options of `gebweb.cli`, which override the section key by
key:

<!-- doctest:fragment context=app -->
```gb
gebweb.cli(app, {
    "name": "orders",
    "port": 8080,
    "server": {"maxConcurrent": 128, "queueSize": 256, "onOverload": "reject"},
});
```

This is the only limit that queues, and the only one applied before a request
reaches the app. A WebSocket connection holds a slot for its whole life.

### Admission gate

An `admissionControl` section with `maxConcurrent: N` counts requests inside
the app. Above `N`, a request gets an immediate 503 with `Retry-After: 1`
before any middleware or handler runs. It never queues.

- **When to use it.** To shed load with your own response, or when a platform
  you do not control sets the server limit.
- **Your own response.** An `onOverload` callable returning a response replaces
  the 503. Since it is a callable, it is passed in code only, to
  `gebweb.useAdmissionControl`.
- **With a server limit.** Keep the admission limit below the server's
  `maxConcurrent`, or it never triggers.

See [Middleware](09a-built-in-middleware.md#admission-control).

### Waiting for the pool

A request that passes both limits and finds every connection busy waits in
the pool. An untimed query waits as long as it takes. A timed one,
`queryWithTimeout(ms, sql, args...)`, `execWithTimeout` or `begin(ms)`, counts
the wait against its budget and throws `TimeoutError`, which is a 500 unless
you catch it. Answering 503 tells clients and load balancers to retry:

<!-- doctest:fragment context=script -->
```gb
class OrderController extends gebweb.Controller {
    db.Connection conn;

    func OrderController(db.Connection conn) {
        parent();
        this.conn = conn;
    }

    @Get("/orders/{id}")
    func show(int id): dict<string, any> {
        ?dict<string, any> row = null;
        try {
            row = this.conn.queryWithTimeout(500, "SELECT id, total FROM orders WHERE id = ?", id).first();
        } catch (TimeoutError e) {
            throw errors.HttpException(503, "database busy", "Service Unavailable");
        }
        if (row == null) {
            this.notFound("no order ${id}");
        }
        return row as dict<string, any>;
    }
}
```

In a real app the query lives in a repository, which lets the timeout
propagate; the controller decides that a timeout means 503.

### Choosing the numbers

| Limit | Protects | Size it from |
|-------|----------|--------------|
| `maxOpenConns` | The database | The database's connection limit, divided among every process that opens a pool |
| Server `maxConcurrent` | Memory and file descriptors | Memory per request under load; usually several times `maxOpenConns` |
| `queueSize` | Latency | How long a client should wait, divided by the typical request time, times `maxConcurrent` |
| Query and transaction budgets | Request latency | Shorter than the client's or load balancer's timeout |

`maxConcurrent` can safely exceed `maxOpenConns`: requests also spend time
rendering, serialising and calling other services, and many routes never touch
the database. Set them equal only when nearly every request holds a connection
for most of its life.

Choose the overload behaviour by what clients should see at the cap. Rejecting
turns a spike into fast 503s that clients or a load balancer can retry
elsewhere. Queuing turns it into latency, which suits a single instance whose
clients would rather wait.

## Workers and the connection budget

A `jobs` section keeps the job table in the default database. An in-process
worker (`inProcessWorker: true`) shares the app's pool, so its jobs compete with
requests for connections. A worker run as its own process (`gebweb worker`)
opens its own pool. Count every pool against the database's limit:

```text
total connections = (app instances x app maxOpenConns)
                  + (worker processes x worker maxOpenConns)
                  + migrations, admin tools and other clients
                  <= database connection limit
```

A worker usually runs far fewer queries at once than a web process, so give it a
smaller pool sized from its job concurrency. See
[Background jobs](18-background-jobs.md).

## Multiple databases

An app can hold several pools: the default connection and any number of named
ones under `connections`, for a reporting replica, an analytics store or a
legacy database. Each named connection is a separate pool with its own
settings. It does not inherit the default connection's pool keys, so give each
one its own `maxOpenConns`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:shop.db"
  maxOpenConns: 8
  connections:
    analytics:
      url: "sqlite:analytics.db"
      maxOpenConns: 2
```

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

class Dashboard {
    db.Connection orders;
    db.Connection analytics;

    func Dashboard(db.Connection orders, @Connection("analytics") db.Connection analytics) {
        this.orders = orders;
        this.analytics = analytics;
    }
}

@Controller("/dashboard")
class DashboardController {
    Dashboard dashboard;

    func DashboardController(Dashboard dashboard) {
        this.dashboard = dashboard;
    }

    @Get("")
    func show(): dict<string, any> {
        let row = this.dashboard.analytics.queryOne("SELECT count(*) AS n FROM visits");
        return {"visits": (row as dict<string, any>)["n"]};
    }
}

let app = gebweb.app([DashboardController], {"docs": false});
let client = gebweb.TestClient(app);
let analytics = gebweb.connection(app, "analytics");
analytics.exec("DROP TABLE IF EXISTS visits");
analytics.exec("CREATE TABLE visits (id INTEGER PRIMARY KEY)");
analytics.exec("INSERT INTO visits (id) VALUES (1), (2), (3)");
io.println(client.get("/dashboard").text());
io.println("default pool ${gebweb.connection(app).stats()["maxOpenConnections"]}");
io.println("analytics pool ${analytics.stats()["maxOpenConnections"]}");
```

Output:

```text
{"visits":3}
default pool 8
analytics pool 2
```

- **Injection.** `db.Connection` is the default; a constructor parameter
  marked `@Connection("analytics")` receives the named pool, and
  `gebweb.connection(app, "analytics")` returns it. Repositories, transactions
  and `gebweb.Database` use the default unless built with another connection.
- **Features.** The job queue, the scheduler, account flows, transactions and
  the `database` drivers of the session, feature-flag and lock stores take a
  `connection` key naming the pool they use, so the job table can live apart
  from the application data; see [Configuration](29b-configuration-sections.md#databases).
- **Budget.** Every pool counts against its database's connection limit in
  every process, as in [the budget above](#workers-and-the-connection-budget).
  Size each pool from the queries that use it: a reporting pool serving a few
  slow queries needs fewer connections than the default.
- **Environment.** `DATABASE_ANALYTICS_URL` supplies or replaces the named
  URL, so `analytics: {}` is enough when the environment holds it.
- **Migrations.** `gebweb migrate up --connection analytics` applies the
  project's `migrations/` directory to that connection. There is one
  migrations directory, so every migration runs against each database you
  migrate; keep a database whose schema differs in its own project, or manage
  its schema outside `gebweb migrate`. See [Migrations](17-migrations.md).
- **Tests.** The `connections` option of `gebweb.app` replaces any URL, so a
  test can point every pool at `sqlite::memory:` (an in-memory database always
  has a one-connection pool):
  `gebweb.app([], {"connections": {"default": "sqlite::memory:", "analytics": "sqlite::memory:"}})`.

## Watching the pool

`conn.stats()` reports `openConnections`, `inUse`, `idle`,
`maxOpenConnections`, `waitCount`, `waitDurationMs` and counts of connections
closed for idleness or age. Compare `waitCount` and `waitDurationMs` between
samples. Steady growth while the database has spare capacity means the pool is
too small or connections are held too long; growth while the database is
saturated means the pool is too large for it, and the fix is a smaller pool
with a lower request limit in front of it. `http.serverStats(handle)` reports
the server limit's `active`, `queued` and `rejected` counts.

A readiness probe that runs `SELECT 1` borrows a connection like any query.
Run it with `queryWithTimeout` so a saturated pool reports not ready promptly
instead of waiting; see [Health checks](32-health-checks.md).

## SQLite

SQLite allows one writer at a time, whatever the pool size:

- Use a file database in production. An in-memory database (`:memory:`) is
  private to one connection, so it serialises every request; it suits tests.
- Keep `maxOpenConns` modest. More connections let reads run in parallel but
  cannot speed up writes.
- Turn on `wal: true` so readers do not block the writer, and set
  `txLock: "immediate"` when transactions read and then write, so they wait for
  the write lock at the start rather than failing halfway. `busyTimeoutMs` sets
  how long a writer waits for the lock (five seconds by default).

## Testing

Tests build the same app as the entry point with
`{"connections": {"default": "sqlite::memory:"}}` passed through to
`gebweb.app`, or with `database: {url: "sqlite::memory:"}` in the test
configuration, so the wiring is exercised exactly as in production. An in-memory
pool has a single connection, so a test that holds a cursor or transaction open
while issuing another query through the pool waits forever. Close cursors and
finish transactions before the next query, which is the same discipline
production code needs.

## Reference

- The `database` section: `url`, the pool and SQLite options below, and
  `connections`; see [Configuration](29b-configuration-sections.md#databases).
- `gebweb.connection(app, name = "default")`: a configured connection.
- `db.Connection({...})` options: `driver`, `dsn`, `maxOpenConns`,
  `maxIdleConns`, `connMaxLifetimeMs`, `connMaxIdleTimeMs`; for SQLite also
  `wal`, `busyTimeoutMs`, `txLock` and the other pragmas in the Geblang
  database reference.
- Connection methods such as `begin`, the timeout query variants, `stats` and
  `close`: see the Geblang manual's database reference.
- `gebweb.cli(app, {"server": {"maxConcurrent", "queueSize", "onOverload"}})`.
- `gebweb.useAdmissionControl(app, {"maxConcurrent": N, "onOverload": fn})`.
- `http.serverStats(handle)`: `active`, `queued`, `rejected`.
