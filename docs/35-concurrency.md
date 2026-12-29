# Concurrency and shared state

<!-- doctest:strict -->

Gebweb handles many HTTP requests at the same time, and reuses one instance of
each controller and singleton service for all of them. Two requests can
therefore read and change the same field at once. Keep those services stateless,
or protect shared state with synchronized operations. This chapter shows what is
shared and how to share it safely. A local variable is private to its call; an
object it references may still be shared.

| You want to | See |
|---|---|
| Keep a counter or a small cache | [Sharing mutable state safely](#sharing-mutable-state-safely) |
| Know what requests share | [What is shared, and what is not](#what-is-shared-and-what-is-not) |
| Compare with PHP | [Coming from Laravel or Symfony](#coming-from-laravel-or-symfony) |
| Share a list or an object | [Shared lists and objects](#shared-lists-and-objects) |
| Change a value based on its old value | [Atomic operations and snapshots](#atomic-operations-and-snapshots) |
| Share state between app instances | [Beyond one process](#beyond-one-process) |

## Sharing mutable state safely

This application keeps counters in a `store.Store`. Each increment is atomic,
so concurrent requests cannot overwrite one another's increments. Put it in
`src/metrics_app.gb`:

<!-- doctest:file metrics_app.gb -->
```gb
import gebweb;
import store;

export class Metrics {
    store.Store hits;

    func Metrics() {
        this.hits = store.Store();
    }

    func record(string route): int {
        return this.hits.incr(route);
    }

    func count(string route): int {
        return (this.hits.get(route) ?? 0) as int;
    }
}

class HitCount {
    int hits;

    func HitCount(int hits) {
        this.hits = hits;
    }
}

@Controller("/metrics")
class MetricsController {
    Metrics counters;

    func MetricsController(Metrics counters) {
        this.counters = counters;
    }

    @Post("/hit")
    func hit(): HitCount {
        return HitCount(this.counters.record("/metrics/hit"));
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

The container builds one `Metrics` and injects it into the controller. This
runnable check resolves that same instance, exercises the route and then calls
the service from several tasks. Only the parent task modifies the task-handle
list, and it observes every task's result before reading the final count:

<!-- doctest:run -->
```gb
import async;
import gebweb;
import io;
import metrics_app;

let app = metrics_app.build();
let counters = gebweb.resolve(app, metrics_app.Metrics) as metrics_app.Metrics;
let response = gebweb.TestClient(app).request("POST", "/metrics/hit", null, {});
io.println(response.status);
io.println(counters.count("/metrics/hit"));

list<Task<int>> tasks = [];
for (i in range(1, 8)) {
    tasks.push(async.run(func(): int {
        for (j in range(1, 100)) {
            counters.record("background");
        }
        return 100;
    }));
}
int completed = 0;
for (task in tasks) {
    completed = completed + async.await(task);
}
io.println(completed);
io.println(counters.count("background"));
```

```text
200
1
800
800
```

## What is shared, and what is not

| Lifetime | Examples | Consequence |
|----------|----------|-------------|
| App lifetime | Controllers, default DI services, registered instances, module variables, class statics | All requests use the same object or variable. |
| Request scope | Services registered with `registerPerRequest` and resolved during dispatch | One instance per active request scope. |
| Call lifetime | Handler locals, request wrappers, newly constructed DTOs | Private unless passed to another task or linked to shared state. |
| External resource | Database pool, configured cache or session backend | Use the backend's own concurrency and transaction contract. |

Module variables behave differently here from a plain Geblang server. A handler
passed to `http.serve` gets its own copy of them for each request unless the
server sets `shareHandler: true`. Gebweb sets it, so a module variable that one
request changes is changed for every request, and needs the same care as a
controller field.

A per-request service injected into a controller at construction can remain
captured for the controller's lifetime. Resolve request-scoped dependencies
within the active request instead; see
[DI lifetimes](06a-dependency-injection.md#lifetimes). A shallow collection copy
also keeps links to nested objects. It does not isolate everything a handler can
reach.

## Coming from Laravel or Symfony

Under PHP-FPM, Laravel and Symfony build the container, the controllers and
the services again for every request and throw them away when it ends, so a
controller property holds one request's data. A Gebweb app works like a PHP
app in a worker mode, such as Laravel Octane or Symfony on FrankenPHP or
RoadRunner: the app is built once, when it starts, and every request uses the
same controllers and singleton services. Unlike a PHP worker, which handles
one request at a time, Gebweb handles many requests at once in one process,
so two requests can be inside the same controller method at the same moment.

A controller property therefore is not per-request state. This controller
counts in a field, and the second request sees the first one's value:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/visits")
class VisitController {
    int visits = 0;

    @Get("")
    func show(): dict<string, any> {
        this.visits = this.visits + 1;
        return {"visits": this.visits};
    }
}

let client = gebweb.TestClient(gebweb.app([VisitController], {"docs": false}));
io.println(client.get("/visits").text());
io.println(client.get("/visits").text());
```

```text
{"visits":1}
{"visits":2}
```

Under concurrent requests the same field can also lose updates. Put
per-request data here instead:

- **Handler parameters and locals.** Path, query, body and header values,
  the signed-in user and a `gebweb.Request` parameter belong to the call that
  receives them. Pass them to the services that need them; see
  [Parameter binding](03-parameter-binding.md).
- **The session.** Data that must last across one visitor's requests goes in the
  session store; see
  [Session stores](24a-session-stores.md#using-the-store-in-your-code).
- **A per-request service.** A class registered with
  `gebweb.registerPerRequest(app, T, factory)` gets one instance per request.
  Resolve it during the request with `gebweb.resolve(app, T)`, never in a
  constructor; see [DI lifetimes](06a-dependency-injection.md#lifetimes).

Data shared by every request, such as counters or a cache, goes in a
`store.Store` or a database, as the sections above and below show. Each `Store`
operation is atomic, but several of them, even when each is safe on its own, do
not form a transaction; see
[Atomic operations and snapshots](#atomic-operations-and-snapshots) and
[Request transactions](06c-transactions.md).

The same rules hold however the app is started. `gebweb.cli`,
`gebweb.serve` and `gebweb.listen` share one app across requests, and so does
a `geblang serve` entry that exports `gebweb.serveHandler(app)` as `handle`
and `gebweb.serveOptions(app)` from `serverOptions()`; see
[Serving with `geblang serve`](37b-geblang-serve.md#serving-with-geblang-serve).

## The one rule

Do not mutate an unprotected `dict`, `list`, `set` or object shared by requests
or tasks. Concurrent reads and writes can race, lose updates or crash the
process. Making the service a singleton does not synchronize its methods.
Read-only configuration is safe to share once startup has finished and no
aliases can mutate it.

`store.Store` is suitable for shared data snapshots and counters. Keep
infrastructure handles such as database connections in their owning services;
do not treat storing a handle as a way to synchronize all operations on the
resource it represents. For custom shared object invariants, use a lock around
all relevant reads and writes, with release in a `finally` block.

## Shared lists and objects

A `store.Store` copies values in and out, so it is not the right place for a
list that requests keep appending to. Keep the list in a service and guard it
with an `async.sync` lock instead. Take the lock for every read and write, and
give callers a copy taken under the lock. Put it in `src/activity_app.gb`:

<!-- doctest:file activity_app.gb -->
```gb
module activity_app;
import async.sync as sync;
import gebweb;

export class RecentActivity {
    list<string> paths = [];
    sync.Mutex guard;

    func RecentActivity() {
        this.guard = sync.Mutex();
    }

    func record(string path): void {
        this.guard.lock();
        try {
            this.paths.push(path);
            if (this.paths.length() > 50) {
                this.paths.removeAt(0);
            }
        } finally {
            this.guard.unlock();
        }
    }

    func snapshot(): list<string> {
        this.guard.lock();
        try {
            return this.paths.copy();
        } finally {
            this.guard.unlock();
        }
    }
}

class Recorded {
    int seen;

    func Recorded(int seen) {
        this.seen = seen;
    }
}

@Controller("/activity")
class ActivityController {
    RecentActivity activity;

    func ActivityController(RecentActivity activity) {
        this.activity = activity;
    }

    @Post("/visit")
    func visit(): Recorded {
        this.activity.record("/activity/visit");
        return Recorded(this.activity.snapshot().length());
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

`record` holds the lock across the append and the trim, so the list never goes
over 50 entries. `snapshot` returns a copy: callers can iterate it, encode it
or pass it to a database or HTTP call while requests keep recording. The check
below records from one request and from eight tasks at once:

<!-- doctest:run -->
```gb
import async;
import gebweb;
import io;
import activity_app;

let app = activity_app.build();
let activity = gebweb.resolve(app, activity_app.RecentActivity) as activity_app.RecentActivity;
let response = gebweb.TestClient(app).request("POST", "/activity/visit", null, {});
io.println(response.status);

list<Task<int>> tasks = [];
for (i in range(1, 8)) {
    tasks.push(async.run(func(): int {
        for (j in range(1, 10)) {
            activity.record("/background");
        }
        return 10;
    }));
}
for (task in tasks) {
    async.await(task);
}
let recent = activity.snapshot();
io.println(recent.length());
io.println(recent[recent.length() - 1]);
```

```text
200
50
/background
```

The same rule covers every callback that runs alongside requests: WebSocket and
SSE handlers, event subscribers, message handlers, scheduled tasks and
in-process background tasks. State they share with requests or with each other
goes through a lock, a Store, an atomic or a channel to one owning task. Each
single read or write of a list, dict or set is safe on its own; a sequence of
them, such as a length check followed by an index, is not. The Geblang manual's
async chapter shows these patterns in full.

## Atomic operations and snapshots

Each Store operation is synchronized, but `get` followed by `set` is two
operations: another request may change the value between them. Use `incr`,
`compareAndSet` or `update` for a read-modify-write on one key. Store values are
isolated snapshots; changing a retrieved dictionary does not change the stored
value until you write it back.

`update` may run its callback more than once, so keep external effects such as
email, payment, enqueue or response writes out of it. Several keys do not form a
transaction, and neither do `keys()` followed by individual `get()` calls. Store
a related invariant under one key, or use a lock or database transaction. The
Geblang manual's async reference, under "Sharing state safely", describes Store
semantics in full.

## Beyond one process

An in-memory Store belongs to one process. Multiple app instances have separate
counters, and restarting loses the data. Use a database or an appropriate
shared backend for durable or cross-instance state. A cache or session store's
safe individual operations do not automatically make an application-level
read-modify-write atomic. Check the selected backend's contract.

An `async` action is waited for before the response is sent
([Async actions](02-routing.md#async-actions)); a task it starts and does not
await is not. Bound background work and observe its result or failure. Request
completion does not make unobserved tasks finish successfully. Use the framework's
[background jobs](18-background-jobs.md) for durable work, and coordinate task
ownership and shutdown for in-process work. Size request concurrency and the
database pool together; see [database connections](06b-database-connections.md).

## Framework state

The framework's own shared state, such as rate-limit buckets, `MemoryStorage`
entries and WebSocket broadcast membership, is synchronized. This does not make
application state or callbacks safe to mutate concurrently.

## Reference

| Operation or pattern | Use |
|----------------------|-----|
| `store.Store().incr(key, delta = 1)` | Atomic integer addition; absent keys start at zero. |
| `getOrSet(key, value)` | Atomically use the existing value or install the supplied value; constructing that argument happens before the call. |
| `compareAndSet(key, expected, next)` | Replace a matching value atomically; null also matches an absent key. |
| `update(key, callback)` | Retry a pure transformation of one key's value. |
| `registerInstance(app, T, instance)` | Share an existing service; does not add synchronization. |
| `registerPerRequest(app, T, factory)` | Resolve a service within the active request scope. |

The Geblang manual covers the language-level Store, locks, atomics, channels
and task primitives. The framework-specific lifetime rules are in
[dependency injection](06a-dependency-injection.md); backend sharing is covered
by [database connections](06b-database-connections.md).
