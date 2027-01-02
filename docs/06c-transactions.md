# Transactions

<!-- doctest:strict -->

A request transaction groups everything one request writes. Either all of it
is committed or none of it is: an order row, its line items and the
confirmation email job either all exist after the request or none do.

Transactions are opt-in. Mark a controller method or a whole controller with
`@Transactional`, or turn them on for every request with a `transactions`
section (`all: true`) in `config/services.yaml`. Code that should join the
transaction reaches the database through `gebweb.Database`. A `database`
section is the only setup a `@Transactional` route needs.

Jobs, scheduled tasks and message handlers take `@Transactional` too, and
`gebweb.transaction` runs any other code in a transaction. See
[Transactions outside a request](#transactions-outside-a-request).

## A complete example

Declare the database in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

Put this application in `src/orders_app.gb`. The repository takes
`gebweb.Database` instead of `db.Connection`, so its statements run in the
request's transaction:

<!-- doctest:file orders_app.gb -->
```gb
import gebweb;

class OrderInput {
    @Assert.notBlank
    string item;
    int quantity;
}

export class OrderRepository {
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

export func build(): gebweb.GebwebApp {
    let app = gebweb.app([OrderController], {"docs": false});
    gebweb.connection(app).exec(
        "create table if not exists orders (item text not null, quantity integer not null)"
    );
    return app;
}
```

The handler writes the row before it checks the quantity. The 422 response
rolls that write back:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import orders_app;

let client = gebweb.TestClient(orders_app.build());
io.println(client.post("/orders", {"item": "lamp", "quantity": 2}).status);
io.println(client.post("/orders", {"item": "desk", "quantity": 0}).status);
io.println(client.get("/orders/count").json()["orders"]);
```

```text
201
422
1
```


## Commit and rollback

| Outcome of the request | Result |
|------------------------|--------|
| Response status below 400 (2xx, 3xx, and 101 for upgrades) | Commit |
| Response status 400 or above, including errors thrown as HTTP exceptions such as `gebweb.notFound(...)` | Roll back |
| Any other exception | Roll back, then the exception continues to the normal error handling |

The commit happens after the handler returns and before the response is sent.
If the commit itself fails, for example because the transaction's deadline
passed, the request fails with the commit error and its data is not written. The
writes of [framework stores](#framework-stores) that are kept on a rollback are kept
then too.

## Choosing the connection

Transactions use the default connection of the
[database section](29b-configuration-sections.md#databases), set up the first time they
are needed. A `transactions` section chooses a different connection or any of
the options below:

```yaml
transactions:
  connection: reports
  all: true
```

The connection resolves at startup; an unknown name or a missing default
fails startup with a message naming it.

| Option | Default | Effect |
|--------|---------|--------|
| `connection` | `default` | The name of a connection declared in the `database` section. |
| `all` | `false` | Run every routed request in a transaction, not only `@Transactional` routes. A route can opt out with [`@NoTransaction`](#routes-without-a-transaction). |
| `methods` | all methods | With `all`, only these HTTP methods, such as `["POST", "PUT", "PATCH", "DELETE"]`. |
| `timeoutMs` | none | A deadline for the whole transaction, passed to `conn.begin`. |
| `isolation` | driver default | `readCommitted`, `repeatableRead` or `serializable`, passed to `conn.begin`. |

A route marked `@Transactional` on an app with no default connection fails
with an error naming the route.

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
| `inTransaction()` | Whether a transaction is open. |
| `connection()` | The underlying `db.Connection`. |

`gebweb.currentTransaction(app)` returns the same transaction for code that
works with `db.Transaction` directly.

Code that uses the `db.Connection` itself does not join. Its statements run on
another pooled connection, outside the request's transaction, and do not see
the request's uncommitted writes. On SQLite a write from another connection
also waits for the request transaction to finish, so keep such code off the
database the request is writing to.

### Framework stores

Gebweb's own stores on the request's connection join its transaction, so they
never wait for it. Some writes belong to the response rather than to the
request's data, and are kept when the request rolls back:

| Store | Kept when the request rolls back | Rolls back with the request |
|-------|----------------------------------|-----------------------------|
| Database session store | Every session write, so the store matches the response's cookie | Nothing |
| Account flows | Failed sign-in counts, issued and rotated tokens, spent two-factor codes | `invalidateSessions`, `unlock` and the other changes your code asks for |
| Database idempotency store | Nothing: a rolled-back request leaves no record, so a retry runs again | The record of the request |
| Database feature flag store | Nothing | Flag changes |
| Database lock store | On SQLite, leases as the route left them; on other databases leases use their own connection, so other workers see them at once | Nothing |
| A `web.cache` database store given to `useCacheStore` | Nothing | Cached entries |

### Background jobs

`gebweb.enqueue(app, name, payload)` writes the job in the request's
transaction when the job queue uses the same connection, so the job exists
only if the request commits. A job enqueued by a rolled-back request is never
run. Outbound webhooks and queued mail, which are enqueued the same way, join
too. `gebweb.enqueueIn(app, tx, name, payload)` enqueues in a transaction you
pass explicitly; it must belong to the job queue's connection. `gebweb.cancelJob`
joins the request's transaction in the same way, so a rolled-back request cancels
nothing.

A job queue on a different connection keeps its own transactions, so its jobs
are enqueued even when the request later rolls back.

## Transactions outside a request

### `gebweb.transaction`

`gebweb.transaction(app, work)` runs a function in one transaction. Everything
that [joins a request's transaction](#joining-the-transaction) joins this one:
`gebweb.Database`, repositories, `gebweb.enqueue` and the framework stores.

<!-- doctest:run -->
```gb
import gebweb;
import io;
import orders_app;

let app = orders_app.build();
let orders = gebweb.resolve(app, orders_app.OrderRepository) as orders_app.OrderRepository;
let stored = gebweb.transaction(app, func(): int {
    orders.add("lamp", 2);
    orders.add("desk", 1);
    return orders.count();
});
io.println(stored);
try {
    gebweb.transaction(app, func(): void {
        orders.add("chair", 4);
        throw RuntimeError("out of stock");
    });
} catch (RuntimeError error) {
    io.println(error.message);
}
io.println(orders.count());
```

```text
2
out of stock
2
```

- It commits when `work` returns and gives back its value. When `work` throws, it
  rolls back and the same error continues. When the commit fails, the work's data is
  not written and the commit's error is thrown.
- `work` may be `async`; the call waits for it.
- Inside an open transaction, such as a `@Transactional` route, it joins that one:
  nothing is committed until the outer one ends. Catching an error of the inner
  `work` does not undo what it wrote, unless the outer transaction rolls back.
- It uses the connection, `timeoutMs` and `isolation` of the
  [transactions section](#choosing-the-connection). Without a database it throws
  an error that says so.
- A queue on a different connection does not join: a job enqueued in `work` stays
  queued when `work` fails.

### Jobs, scheduled tasks and message handlers

`@Transactional` on a `@Job`, `@Scheduled` or `@OnMessage` method runs each call in
a transaction of its own, which rolls back when the handler throws. With a `jobs`
section added:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
jobs: {}
```

the failed first attempt of this job leaves nothing behind:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import orders_app;

class RestockJobs {
    orders_app.OrderRepository orders;

    func RestockJobs(orders_app.OrderRepository orders) {
        this.orders = orders;
    }

    @Job("restock", retry: {"maxAttempts": 2, "backoff": "fixed", "baseMs": 0})
    @Transactional
    func restock(gebweb.Job job): void {
        this.orders.add("attempt ${job.attempts}", 1);
        if (job.attempts == 1) {
            throw RuntimeError("supplier unavailable");
        }
    }
}

let app = orders_app.build();
let orders = gebweb.resolve(app, orders_app.OrderRepository) as orders_app.OrderRepository;
gebweb.registerJobHandlers(app, [RestockJobs(orders)]);
gebweb.enqueue(app, "restock", {});
gebweb.runWorker(app, {"drainOnce": true});
io.println(gebweb.database(app).queryOne("select item from orders")["item"]);
io.println(orders.count());
```

```text
attempt 2
1
```

- The decorator works on the method or on the class. A subclass takes it from the
  class it extends, and `@NoTransaction` on a method takes that method out. With both on
  one method, or on one class, the handler runs without a transaction and the app logs a
  warning.
- A failed job is still recorded as failed or retried. Each attempt has a new
  transaction, and a job the failed attempt enqueued on the same connection is not
  queued.
- A job that ends after its `timeoutMs` rolls back, even when it returns normally.
- The job is marked completed after its transaction commits. A worker that stops
  between the two runs the job again, so keep handlers
  [safe to repeat](18-background-jobs.md).
- A message with several handlers gives each its own transaction. When one fails,
  the others stay committed and the redelivered message runs all of them again.
- A scheduled task is not retried unless it is
  [queued](18b-scheduled-tasks.md#queued-scheduled-handlers).
- Without a database the handler fails each time it runs, with an error naming it.
- Keep these handlers short. On SQLite, which has one connection, requests and the
  job queue wait until the handler's transaction ends.

**It has no effect on event handlers.** An `@On` method runs in the publisher's
transaction when there is one, and in none otherwise. `@Transactional` on it, or on its
class, does not change that: the app logs a warning naming the handler at startup, and
`gebweb doctor` prints it. In a `@Transactional` class that also has jobs, put
`@NoTransaction` on the `@On` method to say so and avoid the warning.

## Nesting

A request has at most one transaction:

- `@Transactional` on both a controller and its method opens one transaction.
- With `{"all": true}`, a `@Transactional` route joins the request-wide one.
- The decorator is inherited with the method, including from a base controller
  in another module.

## Routes without a transaction

With `{"all": true}`, `@NoTransaction` runs a route outside the request-wide
transaction. Use it for a route that waits for another service, such as a payment
or sign-in provider's callback, because the open transaction would hold a pooled
connection for the whole wait. On SQLite, which has one connection, every other
request that needs the database would wait too.

<!-- doctest:fragment context=script -->
```gb
@Controller("/payments")
class PaymentController extends gebweb.Controller {
    @Post("/callback")
    @NoTransaction
    func callback(): gebweb.Response {
        # Call the provider here, then write what it answered.
        return this.json({"received": true});
    }
}
```

- The route's middleware runs without the transaction as well. Each statement
  commits on its own, so an error does not undo earlier writes. Use
  `conn.begin()` for writes that must commit together.
- On a controller or an `@ApiResource` class it applies to every route. A
  `@Transactional` method in that class still gets a transaction, and
  `@NoTransaction` on a method takes it out of a `@Transactional` class.
- Both decorators on the same method, or on the same class, stop the app at
  startup with an error naming it.
- A subclass does not inherit it from the class it extends, only from the methods
  it inherits.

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

The transaction belongs to the task handling the request. An `async` action or
middleware runs in that task and uses the transaction like any other. A task the
handler starts itself, with `async.run` or by calling an `async` method, does
not join it: do the writes that must commit together in the action's own body.
To call an `async` method inside the transaction, use
`async.call(this.save, order)`. Each open request transaction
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
import gebweb;
import io;
import orders_app;

let app = orders_app.build();
let conn = gebweb.connection(app);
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

## Configuration

A `transactions:` section in `config/services.yaml` configures request
transactions at startup with the options of
[Choosing the connection](#choosing-the-connection):

```yaml
transactions:
  all: true
  methods: [POST, PUT, PATCH, DELETE]
  connection: reports
```

The code alternative, `gebweb.useTransactions(app, conn = null, opts = {})`,
takes the same options or a `db.Connection` and replaces the section;
`gebweb doctor` reports the section it overrides. With no arguments it reads
the section. See [Feature sections](29b-configuration-sections.md#feature-sections).
