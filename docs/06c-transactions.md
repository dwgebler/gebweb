# Request transactions

<!-- doctest:strict -->

A request transaction groups everything one request writes. Either all of it
is committed or none of it is: an order row, its line items and the
confirmation email job either all exist after the request or none do.

Transactions are opt-in. Mark a controller method or a whole controller with
`@Transactional`, or turn them on for every request with
`gebweb.useTransactions(app, conn, {"all": true})`. Code that should join the
transaction reaches the database through `gebweb.Database`. Registering a
`db.Connection` with the app is the only setup a `@Transactional` route needs.

## A complete example

Put this application in `src/orders_app.gb`. The repository takes
`gebweb.Database` instead of `db.Connection`, so its statements run in the
request's transaction:

<!-- doctest:file orders_app.gb -->
```gb
import db;
import gebweb;

class OrderInput {
    @Assert.notBlank
    string item;
    int quantity;
}

class OrderRepository {
    gebweb.Database database;

    func OrderRepository(gebweb.Database database) {
        this.database = database;
    }

    func add(string item, int quantity): void {
        this.database.exec(
            "insert into orders (item, quantity) values (?, ?)",
            item,
            quantity
        );
    }

    func count(): int {
        let row = this.database.queryOne("select count(*) as n from orders");
        return (row ?? {"n": 0})["n"] as int;
    }
}

@Controller("/orders")
class OrderController extends gebweb.Controller {
    OrderRepository orders;

    func OrderController(OrderRepository orders) {
        this.orders = orders;
    }

    @Post("")
    @Transactional
    func create(OrderInput body): gebweb.Response {
        this.orders.add(body.item, body.quantity);
        if (body.quantity <= 0) {
            return this.json({"error": "quantity must be positive"}, 422);
        }
        return this.json({"orders": this.orders.count()}, 201);
    }

    @Get("/count")
    func count(): dict<string, int> {
        return {"orders": this.orders.count()};
    }
}

export func build(db.Connection conn): gebweb.GebwebApp {
    conn.exec("create table if not exists orders (item text not null, quantity integer not null)");
    let app = gebweb.app([], {"docs": false});
    gebweb.registerInstance(app, db.Connection, conn);
    gebweb.addControllers(app, [OrderController]);
    return app;
}
```

The handler writes the row before it checks the quantity. The 422 response
rolls that write back:

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;
import orders_app;

let client = gebweb.TestClient(orders_app.build(db.Connection("sqlite", ":memory:")));
io.println(client.post("/orders", {"item": "lamp", "quantity": 2}).status);
io.println(client.post("/orders", {"item": "desk", "quantity": 0}).status);
io.println(client.get("/orders/count").json()["orders"]);
```

```text
201
422
1
```

Register the connection before `gebweb.addControllers` or discovery, so that
controllers and repositories asking for `gebweb.Database` can be built. A
connection registered in `config/services.yaml` is ready before then.

## Commit and rollback

| Outcome of the request | Result |
|------------------------|--------|
| Response status below 400 (2xx, 3xx, and 101 for upgrades) | Commit |
| Response status 400 or above, including errors thrown as HTTP exceptions such as `gebweb.notFound(...)` | Roll back |
| Any other exception | Roll back, then the exception continues to the normal error handling |

The commit happens after the handler returns and before the response is sent.
If the commit itself fails, for example because the transaction's deadline
passed, the request fails with the commit error and nothing is written.

## Choosing the connection

Transactions use the `db.Connection` registered with
`gebweb.registerInstance(app, db.Connection, conn)` or in
`config/services.yaml`, set up the first time they are needed. Call
`gebweb.useTransactions(app, conn, opts)` to use a different connection or any
of the options below. When `conn` is omitted, the registered connection is
used; with neither, `useTransactions` raises an error.

| Option | Default | Effect |
|--------|---------|--------|
| `all` | `false` | Run every routed request in a transaction, not only `@Transactional` routes. |
| `methods` | all methods | With `all`, only these HTTP methods, such as `["POST", "PUT", "PATCH", "DELETE"]`. |
| `timeoutMs` | none | A deadline for the whole transaction, passed to `conn.begin`. |
| `isolation` | driver default | `readCommitted`, `repeatableRead` or `serializable`, passed to `conn.begin`. |

A route marked `@Transactional` on an app with no registered connection and no
`useTransactions` call fails with an error naming the route.

## Joining the transaction

Inject `gebweb.Database` into repositories and services, or get it with
`gebweb.database(app)`. It is the app's one transaction-aware database; a
`gebweb.Database(conn)` you build yourself never joins a request transaction.

| Method | Effect |
|--------|--------|
| `exec(sql, args...)` | Runs on the current transaction, or on the connection outside one. |
| `query(sql, args...)` | The same, returning `db.Rows`. |
| `queryOne(sql, args...)` | The first row or `null`. |
| `transaction()` | The current `db.Transaction`, or `null`. |
| `inTransaction()` | Whether a request or test transaction is open. |
| `connection()` | The underlying `db.Connection`. |

`gebweb.currentTransaction(app)` returns the same transaction for code that
works with `db.Transaction` directly.

Code that uses the `db.Connection` itself does not join. Its statements run on
another pooled connection, outside the request's transaction, and do not see
the request's uncommitted writes. On SQLite a write from another connection
also waits for the request transaction to finish, so keep such code, and a
`DatabaseSessionStore`, off the database the request is writing to.

### Background jobs

`gebweb.enqueue(app, name, payload)` writes the job in the request's
transaction when the job queue uses the same connection, so the job exists
only if the request commits. A job enqueued by a rolled-back request is never
run. Outbound webhooks and queued mail, which are enqueued the same way, join
too. `gebweb.enqueueIn(app, tx, name, payload)` enqueues in a transaction you
pass explicitly; it must belong to the job queue's connection.

A job queue on a different connection keeps its own transactions, so its jobs
are enqueued even when the request later rolls back.

## Nesting

A request has at most one transaction:

- `@Transactional` on both a controller and its method opens one transaction.
- With `{"all": true}`, a `@Transactional` route joins the request-wide one.
- The decorator is inherited with the method, including from a base controller
  in another module.

## The middleware form

`{"all": true}` wraps the whole routed request, including `gebweb.before` and
`gebweb.after` middleware, so a middleware that writes to the database joins
the same transaction. Static assets served by `useStaticAssets` and requests
rejected before routing, such as over-size bodies, do not open a transaction.

## Streaming and long-lived responses

A streaming response, a server-sent event stream or a WebSocket upgrade commits
when the handler returns the response, before any data is streamed. Code that
runs while the stream is written, or in a WebSocket message handler, runs
outside the request transaction and uses the connection directly. Do the
transactional work in the handler and stream from committed data.

## Concurrency

The transaction belongs to the task handling the request. A task started with
`async` inside the handler does not join it. Each open request transaction
holds one pooled connection until it commits or rolls back, so size
`maxOpenConns` for the number of concurrent transactional requests (see
[Database connections and concurrency](06b-database-connections.md)).

## Testing with rollback

`gebweb.TestClient(app, {"transaction": true})` opens a transaction that every
request through the client joins, and so does test code using
`gebweb.Database`. Call `client.rollback()` in `tearDown` to discard
everything the test wrote. Each request runs in a savepoint, so a request that
fails still undoes only its own writes:

<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;
import orders_app;

let conn = db.Connection("sqlite", ":memory:");
let app = orders_app.build(conn);
let client = gebweb.TestClient(app, {"transaction": true});
client.post("/orders", {"item": "lamp", "quantity": 2});
client.post("/orders", {"item": "desk", "quantity": 0});
io.println(gebweb.database(app).queryOne("select count(*) as n from orders")["n"]);
client.rollback();
io.println(conn.queryOne("select count(*) as n from orders")["n"]);
```

```text
1
0
```

Factories and seeders built on `gebweb.database(app)` join the same test
transaction, so fixture rows go with the rollback too; see
[Factories and seeders](06e-factories-and-seeders.md#factories-in-tests).

Only one test transaction can be open on a task; creating a second
transactional client before rolling back the first raises an error. While the
test transaction is open, read through `gebweb.Database`: with an in-memory
SQLite database the transaction holds the only connection, so a direct
`conn.query` waits for it. The job queue's own statistics and worker queries
also run outside the test transaction.
