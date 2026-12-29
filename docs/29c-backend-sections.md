# Backend configuration

<!-- doctest:strict -->
<!-- docsite:split-from 29-services-yaml.md -->

Backend sections of `config/services.yaml` connect an application to the systems
around it: where log lines go, how mail is sent, where files are stored, and
which Redis server and message brokers it uses. How the file works is in
[Configuration](29-services-yaml.md); every other section is in
[Configuration sections](29b-configuration-sections.md).

| You want to | See |
|---|---|
| Look up a section's keys, URL forms and environment variable | [Backend sections](#backend-sections) |
| Send mail or store files | [Mail, storage, cache and idempotency](#mail-storage-cache-and-idempotency) |
| Cache responses, or remember idempotency keys | [Cache and idempotency stores](#cache-and-idempotency-stores) |
| Call a language model | [Language models](#language-models) |
| Choose the log level and format | [Secrets and logging](#secrets-and-logging) |
| Send logs to files, syslog, a database, S3 or CloudWatch | [Logger sinks](#logger-sinks) |
| Connect to Redis | [Redis clients](#redis-clients) |
| Connect to RabbitMQ, STOMP, Kafka, SQS or SNS | [Message broker handles](#message-broker-handles) |

## Backend sections

A backend section builds the shared client or backend that the rest of the app
uses. Most take a `url`:

```yaml
mailer:
  url: "smtp://localhost:1025"
  from: "noreply@example.com"
storage:
  url: "file:storage"
```

| Section | URL schemes | Environment | Keys |
|---------|-------------|-------------|------|
| `secrets` | | | `file` (`config/secrets.enc`), `keyFile` (`config/secrets.key`) |
| `logger` | | | `level` (`debug`, `info`, `warn`, `error`), `format` (`text`, `json`), `sinks`, or `driver` with one sink's keys (see [Logger sinks](#logger-sinks)) |
| `redis` | `redis://[:password@]host[:port][/db]`, `rediss://` (TLS) | `REDIS_URL`, `REDIS_<NAME>_URL` | `url`, `poolSize` (8), `tls`, `clients` |
| `cache` | | | `driver` (`memory`, `redis`), `ttl` (300), `capacity` (memory), `client` (redis) |
| `idempotency` | | | `driver` (`memory`, `redis`, `database`), `client` (redis), `connection`, `table` (`gebweb_idempotency`), `install` (`true`) (database) |
| `storage` | `file:DIR`, `s3://BUCKET?region=R&endpoint=E`, `memory:` | `STORAGE_URL` | `url` or `driver` (`file`, `s3`, `memory`); `dir`, `urlPrefix` (file); `bucket`, `region`, `endpoint`, `accessKey`, `secretKey`, `sessionToken`, `timeoutMs` (s3) |
| `mailer` | `smtp://user:pass@host:port?startTLS=&tls=&requireTLS=`, `smtps://`, `ses://REGION?endpoint=E`, `log:`, `memory:` | `MAILER_URL` | `url` or `driver` (`smtp`, `ses`, `log`, `memory`); `from`; `host`, `port`, `username`, `password`, `startTLS`, `tls`, `requireTLS` (smtp); `region`, `endpoint`, `accessKey`, `secretKey`, `sessionToken` (ses) |
| `messaging` | `amqp://user:pass@host:port/vhost`, `amqps://`, `stomp://user:pass@host:port`, `stomp+ssl://`, `kafka://B1,B2` | `MESSAGING_<NAME>_URL` | per handle: `url` or `driver` (`rabbitmq`, `stomp`, `kafka`, `sqs`, `sns`), `kind` (`queue`, `topic`); `queue`, `exchange`, `routingKey`, `durable` (rabbitmq); `virtualHost`, `destination`, `ackMode`, `tls` (stomp); `topic`, `groupId`, `autoCreateTopic` (kafka); `queueUrl`, `region`, `accessKey`, `secretKey`, `sessionToken` (sqs); `topicArn`, `region`, `accessKey`, `secretKey`, `sessionToken`, `queueUrl`, `endpoint` (sns) |
| `llm` | | | the options of `gebweb.llmClient`: `provider`, `apiKey`, `endpoint`, `apiVersion`, `organization`, `timeoutMs`, `region`, `accessKey`, `secretKey`, `sessionToken`, `controlEndpoint` |

**The URL.**

- A URL from the environment wins over the section's `url`. `<NAME>` is the
  client name upper-cased with `-` and `.` as `_`.
- A section must be present for its variable to apply: `redis: {}` with
  `REDIS_URL` set is enough.
- A URL scheme the section does not support fails when the file loads and lists
  the supported ones.
- Every error that shows a URL masks its password as `xxxxx`.
- A literal `%` in a URL, as in a percent-escaped password, is written `%%`.

**The section.** As with
[feature sections](29b-configuration-sections.md#rules-for-feature-sections), a
section is checked when the file loads, a present section is enough to enable it,
`enabled: false` leaves it off, and a `use*` call given a backend replaces it
while a bare call reads it.

**Order.** Backend sections apply first at startup: `secrets` and `logger`, then
the connections (`database`, `redis`), then the stores and backends that use
them.

## Mail, storage, cache and idempotency

This application gets its mailer, its file storage and its response cache
from configuration alone:

<!-- doctest:file config/services.yaml -->
```yaml
mailer:
  url: "memory:"
  from: "noreply@example.com"
storage:
  url: "file:storage"
cache:
  ttl: 120
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import store;

const served = store.Store();

class NoteBody {
    string text;
}

class SavedMail extends gebweb.Mailable {
    func SavedMail() {
        parent();
        this.to = "ada@example.com";
    }

    func subject(): string {
        return "Note saved";
    }

    func html(): string {
        return "<p>Your note is safe.</p>";
    }
}

class NotesController {
    gebweb.GebwebApp app;

    func NotesController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Post("/notes/{name}")
    func save(string name, NoteBody body): dict<string, any> {
        gebweb.put(this.app, "notes/" + name, body.text);
        gebweb.send(this.app, SavedMail());
        return {"saved": name};
    }

    @Get("/stats")
    @Cache(ttl: 60)
    func stats(): dict<string, any> {
        return {"computed": served.incr("stats")};
    }
}

let app = gebweb.app([NotesController], {"docs": false});
let client = gebweb.TestClient(app);
io.println(client.post("/notes/today.txt", {"text": "buy milk"}).status);
io.println(io.readText("storage/notes/today.txt"));
let mail = gebweb.mailer(app) as gebweb.MemoryMailer;
io.println(mail.sent[0]["subject"] + " from " + mail.sent[0]["from"]);
io.println(client.get("/stats").json()["computed"]);
io.println(client.get("/stats").json()["computed"]);
```

```text
200
buy milk
Note saved from noreply@example.com
1
1
```

### Choosing a mailer or a file store

A backend with a URL takes `url`, or `driver` with that driver's keys, not
both.

- Keys a URL cannot carry (the mailer's `from`, a file store's `urlPrefix`, AWS
  credentials, `timeoutMs`) sit beside it.
- A URL from `MAILER_URL` or `STORAGE_URL` replaces the section's `url` or
  `driver`, and the section's keys for the other driver are then ignored.
- SMTP credentials are percent-decoded from the URL; `smtps://` means implicit
  TLS on port 465, `smtp://` defaults to port 587.

**AWS.** `ses://` and `s3://` take no credentials in the URL. They read
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`, unless
the section sets `accessKey` and `secretKey` (and optionally
`sessionToken`), which then replace all three:

```yaml
storage:
  url: "s3://media?region=eu-west-1"
mailer:
  url: "ses://eu-west-1"
  from: "noreply@example.com"
  accessKey: "%secret(ses.key)%"
  secretKey: "%secret(ses.secret)%"
```

### Cache and idempotency stores

The `cache` and `idempotency` sections choose a store by `driver`:

| Driver | Keeps entries | For |
|---|---|---|
| `memory` (the default) | In this process | Both |
| `redis` | In a shared [Redis client](#redis-clients) | Both |
| `database` | In a table on the default connection or `connection` | `idempotency` only |

### Language models

The `llm` section takes the options of `gebweb.llmClient`; keep keys in the
environment or the [secrets store](29a-secrets.md). A `bedrock` provider without
`accessKey` and `secretKey` reads the same three AWS variables as `ses://` and
`s3://`:

```yaml
llm:
  provider: anthropic
  apiKey: "%secret(anthropic.key)%"
  timeoutMs: 60000
```

### Configured backends in code

A bare call (`gebweb.useMailer(app)`, `useStorage`, `useCacheStore`,
`useIdempotencyStore`, `useLlm`) reads the section at once; given a
transport, backend, store or client it replaces the section. The first use of
`gebweb.mailer(app)`, `gebweb.send`, `gebweb.put` and the other storage
helpers, `gebweb.llm(app)` or `cacheInvalidate` before startup applies its
section.

## Secrets and logging

The `logger` section configures the framework logger described in
[Logging](37a-logging.md). The `secrets` section names the vault that
`%secret()%` markers fall back to; it is described in
[Secrets](29a-secrets.md#the-secrets-section).

```yaml
secrets:
  file: config/secrets.enc
csrf:
  secret: "%secret(csrf.key)%"
logger:
  level: warn
  format: json
```

`level` is the lowest level written and `format: json` writes one JSON object
per line, as `GEBWEB_LOG_FORMAT=json` does. Without `sinks` or `driver`, text
lines go to stdout with warnings and errors on stderr, and JSON lines go to
stdout. `gebweb.useLogger(app, logger)` replaces the section.

### Logger sinks

A sink is a destination for log lines. `sinks` lists them, and every entry goes
to each sink whose `level` admits it:

<!-- doctest:file config/services.yaml -->
```yaml
logger:
  format: json
  sinks:
    - driver: file
      path: app.log
    - driver: file
      path: errors.log
      level: error
      format: text
```

<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import io;
import json;
import log;

export func main(list<string> args): int {
    let app = gebweb.app([]);
    log.info(gebweb.logger(app), "order placed", {"order": 42});
    log.error(gebweb.logger(app), "payment declined", {"order": 42});
    for (line in io.readText("app.log").trim().split("\n")) {
        let entry = json.parse(line as string) as dict<string, any>;
        io.println("app.log: ${entry["level"]} ${entry["message"]} ${entry["fields"]}");
    }
    string error = io.readText("errors.log").trim();
    io.println("errors.log: " + error.substring(error.indexOf(" ") + 1));
    return 0;
}
```

```text
app.log: info order placed {"order": 42}
app.log: error payment declined {"order": 42}
errors.log: ERROR gebweb: payment declined
```

A sink's `level` and `format` default to the section's, and `level` to `debug`
when neither sets it. A section with `driver` instead of `sinks` is shorthand
for one sink: `logger: { driver: file, path: /var/log/myapp.log }`. `%env()%`
and `%secret()%` markers work in every key.

| Driver | Required | Optional |
|--------|----------|----------|
| `stdout`, `stderr` | | `format` (`text`, `json`) |
| `file` | `path` | `format` (`text`, `json`) |
| `syslog` | `address` (unless `network: local`) | `network` (`udp`, `tcp`, `local`; `udp`), `facility` (`user`), `app` (the app name) |
| `database` | | `connection` (`default`), `table` (`gebweb_logs`), `install` (`true`) |
| `s3` | `bucket`, `region` | `prefix`, `endpoint`, `accessKey`, `secretKey`, `sessionToken`, `timeoutMs` |
| `cloudwatch` | `region`, `group` | `stream` (the app name and host name), `createGroup` (`false`), `createStream` (`false`), `endpoint`, `accessKey`, `secretKey`, `sessionToken` |

Every sink also takes `level`. The `database`, `s3` and `cloudwatch` sinks
queue entries and take `batchSize` (100), `flushMs` (1000) and `bufferSize`
(10000); [Logging](37a-logging.md) describes delivery, dropping and the stderr
fallback.

The section is checked when the file loads: an unknown driver, a missing
required key, a key that belongs to another driver or a value of the wrong type
names the sink, as in
`section logger of config/services.yaml, sinks[1]: the s3 driver needs bucket`.

**Line formats.** A text line in a file starts with the time and level
(`2026-03-01T09:15:02.481Z WARN myapp: disk almost full`); on stdout and
stderr it is the app name and message. A JSON line has `level`, `message`,
`fields` and `time`.

**Database.** The sink creates its table on first delivery unless
`install: false`. An app that creates the table itself, for example in a
migration, needs these columns:

| Column | Holds |
|---|---|
| `logged_at` | The time, as RFC 3339 UTC with milliseconds |
| `level`, `message` | The entry |
| `context` | The fields, as JSON |
| `app` | The app name |

**AWS credentials.** The `s3` and `cloudwatch` sinks take them as the `storage`
section does: `accessKey` and `secretKey` (with an optional `sessionToken`), or
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` from the
environment.

**S3.** The sink writes each batch as one object of newline-delimited JSON
records (`time`, `level`, `message`, `context`, `app`) under
`prefix/YYYY/MM/DD/<time>-<id>-<n>.jsonl`.

**CloudWatch.** The sink sends `PutLogEvents` calls, sorted by time and split to
stay within the API's limits of 10000 events, 1 MB and 24 hours per call; an
event over 256 KB is truncated. `createGroup` and `createStream` create the log
group and stream on first delivery and accept ones that already exist.

This section writes to four sinks:

```yaml
logger:
  level: info
  sinks:
    - driver: stdout
    - driver: syslog
      network: udp
      address: "logs.internal:514"
      facility: local0
      level: warn
    - driver: s3
      bucket: acme-logs
      region: eu-west-1
      prefix: shop
    - driver: cloudwatch
      region: eu-west-1
      group: /acme/shop
      createStream: true
      accessKey: "%env(CW_ACCESS_KEY)%"
      secretKey: "%secret(cloudwatch.secret)%"
```

## Redis clients

The `redis` section builds one connection pool per client: the default from
`url` and `poolSize`, and a named one for each entry of `clients`:

```yaml
redis:
  url: "redis://localhost:6379/0"
  poolSize: 16
  clients:
    locking:
      url: "redis://locks.internal:6379/0"   # REDIS_LOCKING_URL overrides
session:
  driver: redis
locks:
  driver: redis
  client: locking
```

- **Who uses it.** Every Redis-backed store (sessions, feature flags, locks,
  bans, the broadcast backplane, the cache and the idempotency store) uses the
  default client unless its section names another with `client`. A store's own
  `address` or `pool` keys still take precedence.
- **When it connects.** Clients connect when the app starts, so a wrong address
  fails before serving, and close at shutdown after the shutdown hooks, in
  reverse order of opening.
- **From code.** `gebweb.redisClient(app, name = "default")` returns a client's
  pool, for code such as
  `gebweb.redisRateLimit({"pool": gebweb.redisClient(app)})`.
- **Services as clients.** A `client` value that starts with `@` is a service
  id; a bare name is a client of the section first, then a service id.

### Redis over TLS

A `rediss://` URL connects over TLS (default port 6379), verifying the server
against the system trust store:

```yaml
redis:
  url: "rediss://:%secret(redis.password)%@cache.internal:6380/0"
  tls:
    caCerts: "%env(REDIS_CA_PEM)%"
```

A client's `tls` key turns TLS on for a `redis://` URL too, and as a mapping
sets:

| Key | Sets |
|---|---|
| `caCerts` | More certificate authorities to trust, as PEM text, not a path |
| `caCertsOnly` | Trust only `caCerts`, not the system trust store |
| `clientCert`, `clientKey` | The client certificate and key, for mutual TLS |
| `serverName` | The name to verify the server's certificate against |
| `verify` | `false` turns verification off, only for testing |

- `tls: false` with a `rediss://` URL is an error rather than a silent
  downgrade.
- A store that connects by `address` (features, locks, the broadcast `redis`
  setting, sessions) takes the same `tls` key beside it. With `client` or
  `pool`, TLS belongs to that client and a `tls` key is an error.

## Message broker handles

Each entry of the `messaging` section is a named broker handle, the name
that [`@OnMessage`](22-messaging.md) refers to. It is a queue unless
`kind: topic`:

```yaml
messaging:
  orders:
    url: "amqp://app:%secret(amqp.password)%@rabbit:5672/"
    queue: orders
  audit:
    url: "kafka://kafka-1:9092,kafka-2:9092"
    topic: audit
    kind: topic
  jobs:
    driver: sqs
    queueUrl: "https://sqs.eu-west-1.amazonaws.com/123456789012/jobs"
    region: eu-west-1
```

A handle is what `gebweb.useMessageQueue` or `gebweb.useMessageTopic` registers
from the options of `messaging.connect` or `messaging.topic`. Registering any
handle in code replaces the whole section.

- **URLs from the environment.** `MESSAGING_<NAME>_URL` (the name upper-cased,
  `-` and `.` as `_`) replaces a handle's `url` or `driver`.
- **SQS and SNS** take `driver` with their keys and read `AWS_ACCESS_KEY_ID`,
  `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` unless `accessKey` and
  `secretKey` (and optionally `sessionToken`) are set, which then replace all
  three; SNS also takes `endpoint`.
- **STOMP over TLS.** `stomp+ssl://` connects to the broker over TLS (default
  port 61614). A STOMP handle's `tls` key takes the same mapping as a
  [Redis client's](#redis-over-tls), or `true` to use TLS with a `stomp://` URL.
- **Opening and closing.** Handles open when the app starts, so an unreachable
  broker fails before serving, and close at shutdown in reverse order of
  opening.

**Turning brokers off.** `enabled` is the section's switch, not a handle name:
`enabled: false` opens no handles, which lets an environment overlay turn the
broker off. Discovery then leaves `@OnMessage` handlers unregistered, logging
their class names at info level, so the app still starts;
`gebweb.publishMessage` and `gebweb.runMessageWorker` fail naming the switch. A
handle registered in code still works.
