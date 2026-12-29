# Logging

<!-- doctest:strict -->
<!-- docsite:split-from 37-deployment.md -->

Gebweb writes its own messages, such as startup, shutdown and failed tasks,
through one framework logger built on the stdlib `log` module. You can log your
own messages through it too, choose their level and format in
`config/services.yaml`, and send them to files, a database or a cloud service.

| You want to | See |
|---|---|
| Know what is logged, and where it goes | [What you get without configuration](#what-you-get-without-configuration) |
| Write your own messages | [Log your own messages](#log-your-own-messages) |
| Log less, or as JSON | [Level and format](#level-and-format) |
| Send entries to several places | [Several destinations](#several-destinations) |
| Rotate log files | [Files and rotation](#files-and-rotation) |
| Know what happens when a destination is slow or down | [Queued sinks](#queued-sinks) |
| Use a logger you built yourself | [Supplying your own logger](#supplying-your-own-logger) |
| Log each request | [Request lines](#request-lines) |

## What you get without configuration

Gebweb writes readable lines prefixed with the app name: information to stdout,
warnings and errors to stderr. These go through the framework logger:

- the serving banner, shutdown phases and the discovery summary;
- failing listeners and finalizers, and development errors;
- failed scheduled tasks and schedule updates;
- job-worker and broker warnings (reconnects, drain deadlines);
- OIDC sign-in failures.

Command-line usage errors and `--help` output stay plain console output.

## Log your own messages

`gebweb.logger(app)` returns the framework logger. Pass it to the functions of
`log`, with fields for the details:

<!-- doctest:fragment context=app -->
```gb
log.info(gebweb.logger(app), "cache warmed", {"entries": 120});
log.warn(gebweb.logger(app), "disk almost full", {"freePercent": 4});
```

## Level and format

A `logger` section sets the lowest level written and the format:

```yaml
logger:
  level: warn
  format: json
```

`json` writes one JSON object per line on stdout, with structured fields such as
`durationMs`, `status` and `hook`. `GEBWEB_LOG_FORMAT=json` in the environment
does the same when the section sets no `format`.

## Several destinations

The section's `sinks` send the same entries to several destinations at once, each
with its own `level` and, for `stdout`, `stderr` and `file`, its own `format`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
logger:
  level: info
  sinks:
    - driver: stdout
    - driver: database
      level: warn
```

The drivers are `stdout`, `stderr`, `file`, `syslog`, `database`, `s3` and
`cloudwatch`; [Configuration](29c-backend-sections.md#logger-sinks) lists their keys.

This program logs two messages. Both reach stdout, and only the warning reaches
the database. The database sink queues entries and writes them in batches off the
request path; `gebweb.flushLogger(app)` delivers what is queued now and
`gebweb.loggerStats(app)` reports each sink's counters:

<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import io;
import log;

export func main(list<string> args): int {
    let app = gebweb.app([]);
    let logger = gebweb.logger(app);
    log.info(logger, "cache warmed", {"entries": 120});
    log.warn(logger, "disk almost full", {"freePercent": 4});
    gebweb.flushLogger(app);
    let rows = gebweb.connection(app).query("SELECT level, message, context, app FROM gebweb_logs").all();
    io.println(rows);
    io.println(gebweb.loggerStats(app));
    return 0;
}
```

```text
gebweb: cache warmed
gebweb: disk almost full
[{"level": "warn", "message": "disk almost full", "context": "{\"freePercent\":4}", "app": "gebweb"}]
[{"driver": "stdout"}, {"driver": "database", "queued": 0, "delivered": 1, "dropped": 0, "fallback": 0, "failures": 0}]
```

### Files and rotation

A `file` sink follows external rotation: it opens the path for each write, so
after `logrotate` moves or truncates the file the next line lands in the new one.
Gebweb does not rotate files itself.

### Queued sinks

The `database`, `s3` and `cloudwatch` sinks never block a request. Each keeps a
bounded queue that a background task delivers:

- **When.** Whenever `batchSize` entries (100) are waiting or `flushMs` (1000) has
  passed.
- **Full queue.** The queue holds `bufferSize` entries (10000). When it is full the
  oldest entry is dropped, and the drop count is reported on stderr every ten
  seconds.
- **Failures.** A batch that fails three times is reported once on stderr and its
  entries are written there as JSON lines.
- **Shutdown.** `gebweb.shutdown` delivers what the database sink holds before it
  closes the connections, and the other sinks after its final message.

## Supplying your own logger

`gebweb.useLogger(app, handle)` replaces the section with a `log` handle
built in code, for example `log.file("/var/log/myapp.log")`:

<!-- doctest:fragment context=app -->
```gb
gebweb.useLogger(app, log.file("myapp.log"));
log.info(gebweb.logger(app), "cache warmed", {"entries": 120});
```

`useLogger` also takes an object that implements `log.LogInterface`. If it has
a `flush()` method, `gebweb.shutdown` calls it once after its last message, so
a logger that queues entries can write everything before the process exits.
`gebweb.flushLogger(app)` calls it too:

<!-- doctest:code-config a logger object can only be supplied in code -->
<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import io;
import log;

class QueuedLogger implements log.LogInterface {
    list<string> queue = [];

    func handle(string level, string message, dict<string, any> fields): void {
        this.queue.push(level);
    }

    func flush(): void {
        io.println("writing ${this.queue.length()} entries");
        this.queue.clear();
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([]);
    gebweb.useLogger(app, QueuedLogger());
    log.info(gebweb.logger(app), "cache warmed");
    gebweb.flushLogger(app);
    gebweb.shutdown(app);
    return 0;
}
```

```text
writing 1 entries
writing 2 entries
```

- **Time.** `flush()` gets whatever is left of the shutdown timeout. If it throws
  or runs out of time, Gebweb reports that on stderr.
- **Closing.** Gebweb never closes a logger you supply.
- **`log.custom`.** A logger built with `log.custom(handler)` is not flushed: pass
  the handler itself.
- **Hooks.** A [shutdown hook](37-deployment.md#shutdown-hooks) is too early for a
  final flush, because Gebweb logs its last messages after the hooks have run.

## Request lines

In the dev environment every request is logged as one line
(`GET /docs/ 200 (4ms)`). An app that installs the
[`requestLog` middleware](09a-built-in-middleware.md#request-log) keeps its own access log instead,
without the extra line.
