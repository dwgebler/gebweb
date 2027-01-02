# Scheduled tasks

<!-- doctest:strict -->
<!-- docsite:split-from 18-background-jobs.md -->

A scheduled task is a method that Gebweb runs at set times, such as every hour or
every Monday at midnight. Mark it with `@Scheduled` and a cron expression, and
turn the scheduler on in `config/services.yaml`. When several instances of the app
run, they coordinate through the database, so a task does not run once per
instance.

| You want to | See |
|---|---|
| Run a method on a schedule | [Direct scheduling](#direct-scheduling) |
| Write the time expression | [Cron expressions](#cron-expressions) |
| Run tasks inside the web server, without a queue | [In the web server](#in-the-web-server-without-a-job-queue) |
| Retry failed runs, or catch up on missed ones | [Queued scheduled handlers](#queued-scheduled-handlers) |
| Skip a run while the last one is still going | [Runs that must not overlap](#runs-that-must-not-overlap) |
| Set the interval or the connection | [Scheduler options](#scheduler-options) |
| Run work once, soon or at a given time | [Enqueuing jobs](18-background-jobs.md#enqueuing-and-handlers) |

## Direct scheduling

A `scheduler` section turns the scheduler on at startup. The `jobs` section is for
the worker that runs it, and the `locks` section is for the [runs that must not overlap](#runs-that-must-not-overlap) below:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:reports.db"
  txLock: immediate
jobs: {}
scheduler: {}
locks:
  driver: database
```

A scheduled method takes no arguments; use constructor injection for its
dependencies. This example uses an expression that always matches, and
`tickScheduler` checks the schedule once:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Maintenance {
    @Scheduled("* * * * *")
    func sweep(): void {
        io.println("maintenance");
    }
}

let app = gebweb.app([], {"connections": {"default": "sqlite::memory:"}});
gebweb.registerScheduledTasks(app, [Maintenance()]);
gebweb.tickScheduler(app);
```

```text
maintenance
```

**A worker checks the schedule.** Start one with `gebweb worker`, or run it inside
the web server with [`inProcessWorker`](18-background-jobs.md#in-process-worker).
It checks every 30 seconds by default. If you have no job queue, the web server
can [check it by itself](#in-the-web-server-without-a-job-queue). Without either,
scheduled tasks do not run.

Mark a service with `@Tag("scheduled")` and discovery constructs and registers it
for you, so you do not need `registerScheduledTasks`.

The default `execution: "direct"` invokes the method in the scheduler. It
coordinates through database leader and occurrence records, logs callback
exceptions and continues, but does not retry or recover a callback lost after
dispatch. Use [queued execution](#queued-scheduled-handlers) when that matters.

### In the web server, without a job queue

Set `inProcess` to run scheduled tasks inside the web server. You need a database
connection, but no `jobs` section and no worker:

```yaml
database:
  url: "sqlite:reports.db"
scheduler:
  inProcess: true
```

The scheduler starts when the app first listens and stops with
[shutdown](37-deployment.md#shutdown-and-drain), which waits for a task that is
running. Every instance of the server may use it: the database decides which one
runs each task. A long task shares the server's CPU and memory, so prefer a
separate worker for heavy work.

The option does nothing when the server already runs an
[in-process worker](18-background-jobs.md#in-process-worker), which checks the
schedule itself. With `execution: queued` it only publishes the jobs, and a worker
still has to run them.

## Cron expressions

An expression has five numeric fields and runs in UTC:

| Field | Range |
|-------|-------|
| Minute | `0..59` |
| Hour | `0..23` |
| Day of month | `1..31` |
| Month | `1..12` |
| Day of week | `0..6`, Sunday `0`; `7` also maps to Sunday. |

Fields accept `*`, an integer, comma-separated values, a range, `*/N` or a
stepped range such as `1-10/2`:

| Expression | Runs |
|---|---|
| `0 * * * *` | Every hour, on the hour |
| `*/15 * * * *` | Every 15 minutes |
| `30 2 * * *` | Every day at 02:30 |
| `0 0 * * 1` | Every Monday at midnight |

When both day of month and day of week are restricted, **both** must match:
`0 0 1 * 1` means midnight on a Monday that is also the first of the month.

## Queued scheduled handlers

Use `execution: queued` when scheduled work should run through durable job
claims, retries and worker concurrency. Publication and cursor advancement
commit together; the worker executes the generated scheduled job later.

```yaml
jobs: {}
scheduler:
  execution: queued
```

<!-- doctest:fragment context=app -->
```gb
class Reports {
    @Scheduled("0 * * * *", id: "reports.hourly", priority: "reports", missed: "latest", overlap: "skip")
    func generate(): void {
        io.println("generate hourly report");
    }
}

gebweb.registerScheduledTasks(app, [Reports()]);
```

- Select the `reports` queue in the worker that runs this handler.
- Queued scheduling needs the job queue and requires the **same connection
  instance** as it.
- Register scheduled handlers before starting either scheduler or worker, or mark
  the service with `@Tag("scheduled")` and let discovery construct and register it
  once.

| Queued `@Scheduled` argument | Default | Effect |
|------------------------------|---------|--------|
| `id` | Bare `Class.method` | Stable persisted schedule identity; specify an explicit unique ID across modules and class renames. |
| `priority` | `"default"` | Generated job's queue. |
| `retry`, `timeoutMs` | Job defaults | Execution policy for the generated job. |
| `missed` | `"skip"` | `skip`, `latest` or `all` missed-run policy. |
| `overlap` | `"allow"` | `skip` avoids publication while an earlier occurrence remains pending/running. |
| `batchSize` | `100` | Catch-up publication bound per schedule tick. |
| `maxAgeMs` | `86400000` | Catch-up age bound in milliseconds. |

### Schedule IDs and deployments

Default schedule IDs do not include the declaring module. Use explicit stable
IDs when classes in different modules can share a name, and keep the ID when
renaming or moving a task.

Changing a queued definition updates its stored schedule at startup, re-enables
it and logs the change. An old instance stops publishing a schedule whose stored
definition no longer matches its own. Finish rolling deployments rather than
leaving old and new definitions active indefinitely.

### A process that only schedules

Use a dedicated publisher when saturated workers could delay schedule checks:

```sh
gebweb worker --entry welcome_worker --scheduler-only
```

That command requires the entry module's app to have a scheduler: add a
`scheduler` section and register the scheduled handlers first.

## Runs that must not overlap

`withoutOverlapping: true` holds a [distributed lock](18a-distributed-locks.md)
named `scheduler:<id>` while the task runs, in either execution mode. A run
that finds the lock held by an earlier run, on this instance or another, is
skipped and logged. The lock expires after `lockTtl` seconds (default `3600`)
even if its holder crashes, so set it above the longest expected run:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Rebuild {
    @Scheduled("* * * * *", withoutOverlapping: true, lockTtl: 600)
    func run(): void {
        io.println("rebuilding");
    }
}

let app = gebweb.app([], {"connections": {"default": "sqlite::memory:"}});
gebweb.registerScheduledTasks(app, [Rebuild()]);
let busy = gebweb.locks(app).acquire("scheduler:Rebuild.run", 60);
gebweb.tickScheduler(app);
io.println(busy != null);
```

```text
gebweb: scheduled task Rebuild.run skipped: a previous run still holds its lock
true
```

The run was skipped because the lock was already held. The lock comes from
the `locks` section when the app has one, and otherwise from a database store
on the scheduler's connection. The `id` argument, when given, replaces
`Class.method` in the lock name in both modes.

## Tasks in a transaction

`@Transactional` on a scheduled method, or on its class, runs each run in a database
transaction that rolls back when the task throws. With `withoutOverlapping`, the lock
is held until the transaction has ended. See
[Transactions outside a request](06c-transactions.md#transactions-outside-a-request).

## Scheduler options

```yaml
scheduler:
  tickIntervalMs: 1000
```

| Scheduler option | Default | Effect |
|------------------|---------|--------|
| `execution` | `"direct"` | Direct callbacks or durable queued publication. |
| `connection` | Job queue's connection | Declared connection used by scheduling; queued mode must use the queue's connection. |
| `tickIntervalMs` | `30000` | Positive interval between checks. |
| `leaseSec` | `60` | Direct scheduler's leader lease in seconds. |
| `inProcess` | `false` | Run the scheduler [in the web server](#in-the-web-server-without-a-job-queue). |
| `workerId` | `<hostname>:<pid>` | Direct scheduler's leader identity. |

- **Connection.** The scheduler runs on the connection that `connection` names,
  else on the job queue's connection when jobs are configured, else on the default
  connection. The `conn` option of earlier versions is rejected; use `connection`.
- **Startup.** Like the queue, it resolves the connection and creates its tables at
  startup, so the queue and the scheduler may be set up in either order.
- **In code.** `gebweb.useScheduler` given options or a connection replaces the
  section. See [Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

| API | Purpose |
|-----|---------|
| `scheduler` section | Configure the scheduler. |
| `gebweb.useScheduler(app, opts = {})` | The `scheduler` section in code. |
| `gebweb.registerScheduledTasks(app, instances)` | Register decorated no-argument scheduled methods. |
| `gebweb.tickScheduler(app)` | Execute one scheduler check. |
| `locks` section | The locks `withoutOverlapping` uses; see [Distributed locks](18a-distributed-locks.md). |
| `gebweb.scheduler.parseCron(text)` | Parse a supported numeric five-field expression. |
| `gebweb.runWorker(app, opts = {})` | Run queued tasks; see [Background jobs](18-background-jobs.md#worker-options-and-priorities). |
