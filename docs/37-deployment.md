# Deployment: the standard server entrypoint

<!-- doctest:strict -->

`gebweb.cli(app, opts)` is the standard way to serve an app in
production. It gives every Gebweb binary the same operational
surface: port and bind-address flags with environment fallbacks,
HTTPS via LetsEncrypt or a generated local certificate, a startup
banner, `--help`, `--version`, and a graceful drain on SIGINT / SIGTERM.

## Start with a server

Turn on the health, readiness and metrics endpoints in
`config/services.yaml`. Outside `dev` and `test`, metrics need a `token` or an
`allowIps` list; see
[Health checks](32-health-checks.md#who-may-read-metrics):

<!-- doctest:file config/services.yaml -->
```yaml
ops:
  allowIps: [127.0.0.1]
```

Put this complete entry point in `src/main.gb`. It has one route and no
external resources to open or close:

<!-- doctest:run file=main.gb -->
```gb
module main;
import gebweb;
import gebweb.cli as cli;

@Controller("/")
class HomeController {
    @Get("")
    func index(): dict<string, any> {
        return {"status": "running"};
    }
}

export func main(list<string> args): int {
    let defaults = {"name": "myapp", "port": 8080};
    cli.checkArgs(args, defaults);
    gebweb.cli(gebweb.app(), defaults);
    return 0;
}
```

`gebweb routes` runs this entry point with route printing enabled. At
`gebweb.cli` it discovers the routes, prints them, including the endpoints
the `ops` section mounts, and returns without starting a server:

```text
METHOD  PATH                          HANDLER
GET     /healthz                      gebweb.health
GET     /readyz                       gebweb.health
GET     /metrics                      gebweb.metrics
GET     /                             HomeController.index
```

For normal execution, `gebweb.cli` discovers imported controllers and
services, opens the configured listeners and waits until the server stops.
It installs SIGINT and SIGTERM handlers for graceful shutdown. The `ops`
section adds health and readiness endpoints; see
[health checks](32-health-checks.md).

## Running the app and passing arguments

Run the source entry point as a module, or build a standalone executable:

```sh
geblang run -m main --port 9000
gebweb build
./myapp --port 9000
```

Use the executable name produced by your project's build configuration.
In both commands, `--port` and `9000` are application arguments: the runtime
passes them to `main(list<string> args)` as `["--port", "9000"]`.
`args` does not contain the executable name. `opts` is different: it is the
dictionary of defaults written in your code, such as `defaults` above.

`cli.checkArgs(args, defaults)` validates the arguments before app setup.
It prints help or version information and exits 0 for `--help` or
`--version`; invalid options or missing values print an error and exit 2.
Otherwise it returns the resolved configuration and execution continues.
Call it before reading required secrets, opening connections or creating
files. It also applies `--dev` before setup-time environment decisions.

`gebweb.cli(app, defaults)` reads the process arguments itself and resolves
them again when serving. Pass the same defaults to both calls so they agree.
You do not need to pass `args` to it. Checking early does not start the server.

```text
./myapp                       # http://localhost:8080
./myapp --port 9000           # flag beats env beats opts
./myapp --port=9000           # the same, in key=value form
./myapp --self-signed         # https://localhost:443, generated cert
./myapp --domain example.com  # LetsEncrypt on :443, HTTP redirect on :80
./myapp --help                # prints the option table
./myapp --version             # app, Geblang and package versions
```

Pass `--help` directly, without an extra `--` separator. A built binary with
`main(args)` forwards `--help` and `--version` to the app. The runtime's own
flags are `--geblang-help`, `--geblang-version` and `--geblang-notices`
(third-party licence notices), recognised as the first argument.

A built binary does not need the project directory. `gebweb build` embeds
`config/`, `templates/` and `public/`, so the binary can run from `/srv` or a
distroless image with no files beside it. A `config/` file in the working
directory still wins over its embedded copy, file by file, so a deployment can
override one overlay such as `config/services_prod.yaml`. Key files and the
legacy secrets vault are never embedded; per-environment secret files
(`config/secrets/<env>/NAME.enc`) are, and need the key at run time. A plain
`geblang build` embeds only what `resources:` lists in `geblang.yaml`, so list
`config/*.yaml` there. See
[embedded configuration](29-services-yaml.md#embedded-configuration-in-a-built-binary).

## Configuration and secrets in production

In production, configuration comes from the real environment. `.env` files
are a development convenience: keep them out of the deploy directory, the image
and the release bundle. A `.env` file cannot select the environment
(`GEBWEB_ENV` comes only from the real environment or `--dev`), and when the
`prod` environment does load one the app logs a line naming it on stderr; treat
that line as a deployment mistake. Never give a secret a `%env(NAME:-default)%`
fallback; without one, a missing secret fails instead of running with a value
anyone can read in your repository. `gebweb doctor` lists the variables and
secrets that `parameters` reference but the environment does not supply.

How the variables reach the process depends on the platform.

**systemd.** Put the variables in an `EnvironmentFile` outside the deploy
directory, owned by root and readable only by root and the service group:

```ini
# /etc/systemd/system/myapp.service
[Service]
User=myapp
Group=myapp
WorkingDirectory=/srv/myapp
EnvironmentFile=/etc/myapp/env
ExecStart=/srv/myapp/myapp --port 8080
```

```sh
sudo install -d -m 0750 -o root -g myapp /etc/myapp
sudo install -m 0640 -o root -g myapp env.production /etc/myapp/env
```

**Docker.** Pass the variables when the container starts, not in the image.
`gebweb docker` writes a `.dockerignore` that keeps `.env` files and keys out
of the build context; its `compose.yaml` `env_file` is for local runs:

```sh
docker run --env-file /etc/myapp/env -p 8080:8080 myapp:1.4.0
```

**Kubernetes.** Load the variables from a Secret with `envFrom`, or pick
single keys with `secretKeyRef`:

```yaml
containers:
  - name: myapp
    image: registry.example.com/myapp:1.4.0
    envFrom:
      - secretRef:
          name: myapp-env
    env:
      - name: GEBWEB_SECRETS_KEY
        valueFrom:
          secretKeyRef:
            name: myapp-secrets-key
            key: prod
```

**Mounted secret files.** Docker and Kubernetes secrets can also be mounted
as files. Set `NAME_FILE` to the path instead of `NAME`: `%env(NAME)%`,
`%secret(NAME)%` and the `*_URL` overrides read the file, removing one
trailing newline, when `NAME` is unset.

```sh
DATABASE_URL_FILE=/run/secrets/database_url
CSRF_SECRET_FILE=/run/secrets/csrf_secret
```

**Committed encrypted secrets.** The per-environment store keeps secrets in
the repository, encrypted, as `config/secrets/<env>/NAME.enc`, and
`gebweb build` embeds them. Only the key stays outside: inject it as
`GEBWEB_SECRETS_KEY` (base64) through any of the mechanisms above, and the
binary resolves `%secret(NAME)%` from an empty directory. Production never
reads another environment's secrets, and the key for each environment is
separate:

```sh
gebweb secrets init --env prod                       # once; keep config/secrets/prod.key safe
gebweb secrets set CSRF_SECRET --stdin --env prod < csrf-secret.txt
gebweb build
GEBWEB_SECRETS_KEY="$(cat config/secrets/prod.key)" ./build/app   # or from the platform's secret store
```

A real environment variable with the secret's name still wins over the
encrypted file, so an operator can override a single value. See
[Secrets](29-services-yaml.md#secrets) for the resolution order.

## Setup and resource ownership

Configuration declares the resources and features the app needs; setup code
that runs before `gebweb.cli` registers anything else and adds lifecycle
listeners. You do not need a startup hook for each service. Imported
`@Controller` classes are discovered automatically.

A database declared in `config/services.yaml` is owned by the framework: the
startup phase opens it, so a bad URL fails before serving, and
`gebweb.shutdown` closes it after the shutdown hooks. `DATABASE_URL`
overrides the `url`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:myapp.db"
ops:
  allowIps: [127.0.0.1]
```

The default connection injects as `db.Connection`, so this replacement
`src/main.gb` has no resource code at all:

<!-- doctest:run file=main.gb -->
```gb
module main;
import db;
import gebweb;
import gebweb.cli as cli;

@Controller("/")
class HomeController {
    db.Connection conn;

    func HomeController(db.Connection conn) {
        this.conn = conn;
    }

    @Get("")
    func index(): dict<string, any> {
        return this.conn.query("SELECT 1 AS alive").all()[0] as dict<string, any>;
    }
}

export func main(list<string> args): int {
    let defaults = {"name": "myapp", "port": 8080};
    cli.checkArgs(args, defaults);
    gebweb.cli(gebweb.app(), defaults);
    return 0;
}
```

```text
METHOD  PATH                          HANDLER
GET     /healthz                      gebweb.health
GET     /readyz                       gebweb.health
GET     /metrics                      gebweb.metrics
GET     /                             HomeController.index
```

See [Database connections](06b-database-connections.md) and
[Configuration](29-services-yaml.md#databases).

The alternative, for a connection that configuration cannot describe, is an
entry point that opens it, registers it for constructor injection and owns
its cleanup. A `db.Connection` registered in code replaces the configured
default, which the framework then never opens; the controller borrows it.
This one also supplies its own framework logger in code, `log.stderr()`, so
stdout remains available for command output:

<!-- doctest:code-config shows the code alternative to the database section -->
<!-- doctest:run file=main.gb -->
```gb
module main;
import db;
import gebweb;
import gebweb.cli as cli;
import log;
import sys;

@Controller("/")
class HomeController {
    db.Connection conn;

    func HomeController(db.Connection conn) {
        this.conn = conn;
    }

    @Get("")
    func index(): dict<string, any> {
        return this.conn.query("SELECT 1 AS alive").all()[0] as dict<string, any>;
    }
}

export func main(list<string> args): int {
    let defaults = {"name": "myapp", "port": 8080};
    cli.checkArgs(args, defaults);
    let app = gebweb.app();
    gebweb.useLogger(app, log.stderr());
    let conn = db.connect("sqlite", sys.getenv("DATABASE_URL") ?? "myapp.db");
    gebweb.onShutdown(app, "database", func(): void {
        conn.close();
    });
    try {
        gebweb.registerInstance(app, db.Connection, conn);
        gebweb.cli(app, defaults);
    } finally {
        gebweb.shutdown(app);
    }
    return 0;
}
```

```text
METHOD  PATH                          HANDLER
GET     /healthz                      gebweb.health
GET     /readyz                       gebweb.health
GET     /metrics                      gebweb.metrics
GET     /                             HomeController.index
```

Register cleanup as soon as a resource has been acquired, before later setup
can fail. The `finally` also calls shutdown if configuration or serving throws,
or if a command such as `gebweb routes` returns without serving. Shutdown hooks
run once, so a completed shutdown does not close the connection again.
The CLI's signal path performs shutdown before exiting the process itself.
The CLI also shuts down if discovery or listener startup fails, including when
an HTTP sidecar has started but TLS cannot bind. It rethrows the original
failure after cleanup. Setup before the CLI call still needs the `finally`.
A failed CLI startup ends that app's lifecycle; create a new app to retry.

| Responsibility | Who handles it? |
|----------------|-----------------|
| Validate application arguments before acquiring resources | Your entry point calls `cli.checkArgs`. |
| Declare resources and features | `config/services.yaml`, or your setup code before discovery or serving. |
| Open and close configured connections, clients and backends | Gebweb: the startup phase opens them, `gebweb.shutdown` closes them after the shutdown hooks. |
| Discover imported controllers and tagged services | Gebweb, when preparing the app. |
| Start HTTP/TLS listeners and install signal handlers | `gebweb.cli`. |
| Stop tracked listeners and drain requests | `gebweb.shutdown`, called by the CLI on a termination signal. |
| Start and drain an enabled in-process job worker | Gebweb, when the `jobs` section sets `inProcessWorker: true`. |
| Close a database, cache client or other resource you supplied | Your named `onShutdown` hook. DI registration does not transfer ownership. |
| Stop your own background tasks | Your task's shutdown contract; observe `isDraining` and join the task before closing resources it uses. |

Use `gebweb.on(app, "app.start", listener)` only for work that must run just
before the first application listener binds. Register it during setup. It runs
normally once per app; if it throws, binding is prevented and a retry may run
it again. `TestClient` runs it as well. It is not an after-listen notification. `app.stopping` and
`app.stopped` observe shutdown; use `onShutdown` for resource cleanup. See
[lifecycle events](19-events.md#framework-lifecycle-events).

A reusable `build(opts = {})` factory that passes `opts` to `gebweb.app`, as
in [Getting started](01-getting-started.md#building-the-app), lets tests and
production share configuration: a test passes
`{"connections": {"default": "sqlite::memory:"}}` and the framework still owns
the connection. The minimal server above needs no factory.

## Development mode

`--dev`, or `GEBWEB_ENV=dev` / `GEBWEB_ENV=development` (any case), sets
`dev: true` in the resolved configuration and adds `(development mode)` to the
serving banner. Unless `--host`, `GEBWEB_HOST` or the `host` option gives an
address, development mode listens on `127.0.0.1` only; other environments
listen on all interfaces. Under WSL, a browser on Windows may not reach a
server that listens only on the WSL side's `127.0.0.1`, depending on the
WSL networking setup; pass `--host 0.0.0.0` there. When `cli.checkArgs` sees `--dev` it also switches the process
environment to `dev`, so everything that reads `gebweb.currentEnv()` agrees:
a [profiler](36-profiler-bar.md#when-it-runs) section without `enabled` mounts, `services_dev.yaml` overlays
load, and 500 responses carry error details, as an HTML page for browsers (see
[Responses](04-responses.md#server-error-details)). Call `checkArgs` before
building the app so those setup-time decisions see it. Beyond that, the app
decides what dev mode relaxes. A typical use is accepting a built-in development secret so a built
binary can run locally, while production (no flag, `GEBWEB_ENV` unset or any
other value) keeps refusing it. The returned configuration lets setup make the same decision:

<!-- doctest:fragment context=entrypoint -->
```gb
let cfg = cli.checkArgs(args, {"name": "myapp"});
string secret = sys.getenv("APP_SECRET") ?? "";
if (secret.isEmpty()) {
    if (!(cfg["dev"] as bool)) {
        io.stderrPrintln("myapp: APP_SECRET must be set");
        return 2;
    }
    secret = "development-only-secret-not-for-production";
}
let app = gebweb.app();
gebweb.parameter(app, "app.secret", secret);
gebweb.cli(app, {"name": "myapp"});
```

Set the parameter your authentication or session configuration actually uses;
this example only demonstrates choosing a value before configuring the app.

## Options and precedence

Resolution order is flags > environment > `opts` defaults. Every option that
takes a value accepts `--option value` or `--option=value`.

| Flag | Environment | `opts` key | Default | Meaning |
|------|-------------|-----------|---------|---------|
| `--port N` | `GEBWEB_PORT` (or `GEBWEB_HTTP_PORT`) | `port` | `8080` | plain-HTTP port |
| `--tls-port N` | `GEBWEB_TLS_PORT` | `tlsPort` | `443` | TLS port |
| `--host ADDR` | `GEBWEB_HOST` | `host` | all interfaces; `127.0.0.1` in development mode | bind address |
| `--domain HOST` | `GEBWEB_DOMAIN` | `domain` | - | LetsEncrypt autocert host |
| `--self-signed` | `GEBWEB_SELF_SIGNED` | `selfSigned` | off | local HTTPS, generated cert |
| `--no-tls` | `GEBWEB_NO_TLS` | `noTls` | off | force plain HTTP |
| `--acme-email A` | `GEBWEB_ACME_EMAIL` | `acmeEmail` | - | ACME contact address |
| `--acme-cache DIR` | `GEBWEB_ACME_CACHE` | `acmeCache` | - | certificate cache dir |
| `--http MODE` | `GEBWEB_HTTP` | `http` | see below | plain-HTTP port behaviour when TLS is active |
| `--cert-out FILE` | `GEBWEB_CERT_OUT` | `certOut` | - | write the server certificate PEM to FILE |
| `--trusted-proxies LIST` | `GEBWEB_TRUSTED_PROXIES` | `server.trustedProxies` | - | comma-separated proxy IPs/CIDRs whose `X-Forwarded-*` headers are honoured |
| - | - | `name` | `gebweb` | display name in the banner, help text and version block |
| - | - | `server` | `{}` | `http.listen` options for every listener, see below |
| `--help`, `-h` | - | - | - | print the option table |
| `--version` | - | - | - | print the app, Geblang and bundled package versions |
| `--dev` | `GEBWEB_ENV` (`dev` or `development`) | - | off | development mode, see below |

`GEBWEB_SELF_SIGNED` and `GEBWEB_NO_TLS` switch their mode on with `1`,
`true` or `yes`; like the `selfSigned` and `noTls` options, they cannot switch
off a mode another source turned on.

`opts.server` is a dict of `http.listen` options applied to every
listener the entrypoint starts (the main listener, the TLS listener and
the plain-HTTP sidecar), for example `maxConcurrent`, `queueSize`, `onOverload`, `maxBodyBytes`,
`maxConnections`, `maxStreams`, `maxBodyValues`, `trustedProxies`, the read and write timeouts (`readHeaderTimeoutMs`,
`readBodyTimeoutMs`, `idleTimeoutMs`, `writeTimeoutMs`), the WebSocket
timeouts (`webSocketPingIntervalMs`, `webSocketIdleTimeoutMs`,
`webSocketWriteTimeoutMs`) or `webSocketAllowedOrigins`:

<!-- doctest:fragment context=app -->
```gb
gebweb.cli(app, {
    "name": "myapp",
    "port": 8080,
    "server": {"trustedProxies": ["10.0.0.0/8"], "maxConcurrent": 512, "queueSize": 1024},
});
```

The `server` section of `config/services.yaml` holds the same listener
options that YAML can express: `trustedProxies` (addresses, CIDRs or
`private`), `maxConcurrent`, `queueSize`, `onOverload` (`reject`, `wait` or
`drop`), `maxConnections` (open TCP connections; a client over the cap waits
to be accepted until one closes), `maxStreams` (open WebSockets and streams;
one more gets 503), `maxBodyValues` (the most values a request body parsed as
JSON may hold, 1000000 by default, `0` for no limit; a program running
`gebweb.dispatcher(app, n)` under its own `http.listen` passes it as `n`), the
four read and write timeouts, the three WebSocket timeouts and
`webSocketAllowedOrigins` (see
[WebSockets](11-websockets-and-sse.md#allowed-origins)).
It also holds `autoOptions`, which answers `OPTIONS` on routed paths (see
[Routing](02-routing.md#head-and-options)).
`gebweb.cli`, `gebweb.serve` and `gebweb.listen` apply it to every listener.
A key given in code overrides the same key of the section, and
`--trusted-proxies` or `GEBWEB_TRUSTED_PROXIES` replaces `trustedProxies`.
Values are checked when the file loads:

```yaml
server:
  trustedProxies: ["10.0.0.0/8"]
  maxConcurrent: 512
  queueSize: 1024
  maxConnections: 4096
  idleTimeoutMs: 60000
```

How to size `maxConcurrent` and `queueSize` against the database pool, and
what `onOverload` does when both are full, is covered in
[Database connections and concurrency](06b-database-connections.md#requests-connections-and-queues).

Behind a reverse proxy or load balancer, set the trusted proxies (in the
`server` section, or with the flag or `GEBWEB_TRUSTED_PROXIES`, which replace
`server.trustedProxies`). Only then does `request.clientIp()` - and so the
rate limiter, audit logs and anything keyed on the client - see the
real client address instead of the proxy's.

## HTTPS modes

**Production (LetsEncrypt):** pass `--domain example.com` (or set
`GEBWEB_DOMAIN`). The app serves HTTPS on the TLS port with
certificates obtained and renewed automatically, and a second
listener on the plain-HTTP port answers every request with a 301 to
the HTTPS host. Set `--acme-cache` to a persistent directory so
restarts reuse certificates instead of re-requesting them (ACME
providers rate-limit issuance), and `--acme-email` to receive expiry
notices. The domain must resolve to the host and ports 80/443 must
be reachable - that is an ACME requirement, not a Gebweb one.

**Local development (self-signed):** pass `--self-signed`. The app
serves HTTPS with a certificate generated at startup for
`localhost`. Browsers warn on first visit because the certificate is
not chain-trusted; export it with `--cert-out` and add it to your
local trust store to make the warnings (and `curl -k`) go away:

```text
./myapp --self-signed --cert-out dev-cert.pem

# verify without -k:
curl --cacert dev-cert.pem https://localhost/...

# trust it system-wide:
#   Debian/Ubuntu: sudo cp dev-cert.pem /usr/local/share/ca-certificates/myapp-dev.crt
#                  sudo update-ca-certificates
#   macOS:         sudo security add-trusted-cert -d -k /Library/Keychains/System.keychain dev-cert.pem
#   Firefox:       Settings > Certificates > Import (trusts its own store)
```

The certificate is regenerated each start, so re-export after a
restart (or keep the file and re-trust only when it changes). Useful
whenever a feature needs a secure context (cookies with `Secure`,
service workers, HTTP/2). Programs using the engine directly get the
same PEM from `http.serverCert(handle)` on a `http.listen` handle.

**The plain-HTTP port alongside TLS:** `--http` controls what the
plain-HTTP port does while TLS is serving:

- `off` - no HTTP listener (the self-signed default).
- `redirect` - a 301 redirect to the TLS host, preserving path and
  query (the LetsEncrypt default; the redirect targets the autocert
  domain, or the request's own Host header in self-signed mode, where it
  carries `Cache-Control: no-store`). In self-signed mode a Host header
  that is not a host name, IPv4 address or bracketed IPv6 address, with an
  optional port 1-65535, gets `400` and no redirect.
- `serve` - the full app on both ports at once (plain HTTP for
  internal callers, TLS for external ones).

```text
./myapp --self-signed --http redirect   # 443 TLS + 80 redirecting
./myapp --self-signed --http serve      # the app on both 80 and 443
./myapp --domain example.com --http off # TLS only, no port-80 listener
```

Every listener the entrypoint starts is tracked for graceful drain,
so `gebweb.shutdown` (and SIGTERM) stops redirect and dual-port
listeners along with the TLS server.

`--no-tls` overrides both modes - handy when TLS terminates at a
proxy in one environment but not another, with the same binary.

Apps that need certificate options the entrypoint does not expose
(mTLS client CAs, explicit cert/key pairs) call `gebweb.serve(app,
addr, {"tls": {...}})` directly with the full engine TLS option set
(see the geblang `http` module reference).

## Shutdown and drain

On SIGINT or SIGTERM the entrypoint calls
`gebweb.shutdown(app, {"timeoutMs": 10000})` and logs each phase:

```text
myapp: received SIGINT, shutting down (timeout 10s)
myapp: stopped accepting connections; in-flight requests finished (120ms)
myapp: job worker stopped (30ms)
myapp: shutdown hook "cache" done (2ms)
myapp: shutdown hook "db" done (5ms)
myapp: stopped cleanly in 160ms
```

Readiness flips to 503 `{"status": "draining"}` so load balancers stop
routing new traffic, the app's shared broadcast hub closes (ending
`gebweb.sseHub` feeds and hub-joined WebSockets), the listeners stop accepting
connections, in-flight requests and the job and message workers in the process drain, pending
password-reset mail is delivered, then the shutdown hooks run. The last quarter of the 10-second budget is kept for the
hooks, so the drain gets at most 7.5 seconds; a request still running then is
logged as a problem rather than raised, and the hooks still run. Change the
reserve with `hooksMs` (`0` to `timeoutMs`); the whole shutdown stays within
`timeoutMs`, so it fits the orchestrator's grace period. The process exits 0 when every phase
finished in time, and 1 when a phase timed out or a hook failed (the last
line then reads `stopped with N problem(s)`). A second Ctrl+C or SIGTERM
during shutdown exits immediately with code 130. Pair with the `ops` section
so the orchestrator actually polls `/readyz`.

### Shutdown hooks

Register cleanup with `gebweb.onShutdown(app, name, hook, opts)` during
setup:

<!-- doctest:fragment context=app -->
```gb
gebweb.onShutdown(app, "database", func(): void {
    conn.close();
});
gebweb.onShutdown(app, "audit", func(): void {
    conn.exec("INSERT INTO audit_log (event) VALUES (?)", "shutdown");
}, {"timeoutMs": 2000});
```

The `audit` hook was registered last, so it runs first and can still use the
connection that the `database` hook then closes.

Hooks run at most once, after the listener and worker drain phases,
latest registered first (like `defer`), so something registered later can
still use what was registered earlier. The hooks get the `hooksMs` reserve plus
whatever the drain left over; a hook is skipped and reported as a shutdown
problem if the overall deadline has already expired. `timeoutMs` caps one hook; without it
a hook may use whatever is left of the overall budget. A hook that throws or
runs out of time is logged; later hooks run if there is still time. Registering a
hook after the app starts serving throws a `RuntimeError`.

`gebweb.shutdown(app, opts)` returns `true` for a clean shutdown and `false`
otherwise, and `opts.reason` prefixes the first log line. Called by a job,
scheduled task or message handler it returns before the connections close; see
[Graceful shutdown](18-background-jobs.md#graceful-shutdown-and-crash-recovery). An app that serves
with `gebweb.serve` and calls `gebweb.shutdown` from its own signal handler
gets the same phases: `serve` returns only after the hooks have finished.
A signal handler works on copies of the program's objects, so have it send on an
`async.channel` channel and call `gebweb.shutdown` from a task that receives; a
custom logger otherwise loses the entries it has queued.

The `app.stopping` and `app.stopped` events still fire (see
[Events](19-events.md#framework-lifecycle-events)); use them to observe
shutdown and `onShutdown` to release resources.

Long-running loops the entrypoint does not own (job workers,
scheduler ticks) should poll `gebweb.isDraining(app)` and exit when
it flips. The in-process job worker (`jobs: { inProcessWorker: true }`) does
this itself, and
shutdown waits up to the same deadline for its in-flight jobs.

## Logging

Framework messages go through one framework logger built on the stdlib
`log` module: the serving banner, shutdown phases, discovery summary,
failing listeners and finalizers, development errors, failed scheduled
tasks and schedule updates, job-worker and broker warnings (reconnects,
drain deadlines), and OIDC sign-in failures. Command-line usage errors and
`--help` output stay plain console output. By default it writes
readable lines prefixed with the app name: information to stdout, warnings
and errors to stderr. Set `GEBWEB_LOG_FORMAT=json` for one JSON object per
line on stdout, with structured fields such as `durationMs`, `status` and
`hook`.

A `logger` section sets the lowest level written and the format:
`logger: { level: warn, format: json }`. Its `sinks` send the same entries
to several destinations at once, each with its own `level` and, for
`stdout`, `stderr` and `file`, its own `format`:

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

Log your own messages through the framework logger, `gebweb.logger(app)`.
The database sink queues entries and writes them in batches off the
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

The drivers are `stdout`, `stderr`, `file`, `syslog`, `database`, `s3` and
`cloudwatch`; [Configuration](29-services-yaml.md#logger-sinks) lists their
keys. A `file` sink follows external rotation: it opens the path for each
write, so after `logrotate` moves or truncates the file the next line lands
in the new one. Gebweb does not rotate files itself.

The `database`, `s3` and `cloudwatch` sinks never block a request. Each
keeps a bounded queue (`bufferSize`, 10000 entries) that a background task
delivers whenever `batchSize` entries (100) are waiting or `flushMs` (1000)
has passed. When the queue is full the oldest entry is dropped, and the
drop count is reported on stderr every ten seconds. A batch that fails
three times is reported once on stderr and its entries are written there
as JSON lines. `gebweb.shutdown` delivers what the database sink holds
before it closes the connections, and the other sinks after its final
message.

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

`flush()` gets whatever is left of the shutdown timeout. If it throws or runs
out of time, Gebweb reports that on stderr. Gebweb never closes a logger you
supply, and a logger built with `log.custom(handler)` is not flushed: pass the
handler itself. A shutdown hook is too early for a final flush, because Gebweb
logs its last messages after the hooks have run.

In the dev environment every request is logged as one line
(`GET /docs/ 200 (4ms)`). An app that installs the `requestLog`
middleware keeps its own access log instead, without the extra line.

## Serving with `geblang serve`

`geblang serve`, available in Geblang 1.54.0 or later, runs a file that exports
`handle`. It opens the listeners and handles HTTPS, `--dev` reloading and
signals itself, so the entry has no `main` and does not call `gebweb.cli`. This is the entry point from
[Start with a server](#start-with-a-server), written for `geblang serve`:

<!-- doctest:file serve_entry.gb -->
```gb
import gebweb;

@Controller("/")
class HomeController {
    @Get("")
    func index(): dict<string, any> {
        return {"status": "running"};
    }
}

let app = gebweb.app([HomeController]);

export let handle = gebweb.serveHandler(app);

export func serverOptions(): dict<string, any> {
    return gebweb.serveOptions(app);
}

export func shutdown(): void {
    gebweb.stopServing(app);
}
```

```sh
geblang serve --dev src/serve_entry.gb
```

Three functions adapt the app:

- `gebweb.serveHandler(app)` starts the app, wires discovery as
  `gebweb.cli` does, emits `app.start`, starts the in-process job worker
  when the `jobs` section enables it, and returns the dispatcher. Every
  request shares the one app, its controllers, its singleton services and its
  database connections, as under `gebweb.cli`; see
  [Coming from Laravel or Symfony](35-concurrency.md#coming-from-laravel-or-symfony)
  for where per-request state belongs. When startup or an `app.start` listener fails, it
  shuts the app down and throws, so `geblang serve` exits with status 1
  without listening. The in-process job worker starts when `geblang serve`
  imports the entry, before it binds its listener.
- `gebweb.serveOptions(app)` returns the listen options: the `server` section
  of `config/services.yaml` and the security configuration, with the handler
  shared. `GEBWEB_TRUSTED_PROXIES` (comma-separated) sets the trusted proxies.
- `gebweb.stopServing(app)` runs the shutdown phases and hooks once, as
  [Shutdown and drain](#shutdown-and-drain) describes, and closes the
  configured database connections. When a phase times out or a hook fails it
  throws, so `geblang serve` exits with status 1, as `gebweb.cli` does.

[Getting started](01-getting-started.md#with-geblang-serve) serves its
database-backed notes app this way.

### Options and flags

Listener options such as `maxConcurrent`, `queueSize`, `onOverload`, the
timeouts and `trustedProxies` go in the `server` section of
`config/services.yaml`, as for `gebweb.cli` (see
[Options and precedence](#options-and-precedence)). The address and HTTPS come
from `geblang serve` flags instead of the `gebweb.cli` ones:

| `gebweb.cli` | `geblang serve` |
|---|---|
| `--host`, `--port` | `--host`, `--port` |
| `--tls-port` | `--https-port`, with `--tls-cert` and `--tls-key`, `--self-signed` or `--autocert` |
| `--self-signed` | `--self-signed` |
| `--domain`, `--acme-email`, `--acme-cache` | `--autocert`, `--autocert-email`, `--autocert-cache` |
| `--trusted-proxies` | `trustedProxies` in the `server` section, or `GEBWEB_TRUSTED_PROXIES` |
| `--dev` | `GEBWEB_ENV=dev` |

`geblang serve --dev` reloads the app when a file changes and sends stack
traces in 500 responses; it does not turn on Gebweb's development mode, so set
`GEBWEB_ENV=dev` as well for that. `GEBWEB_HOST`, `GEBWEB_PORT` and the other
`GEBWEB_*` listener variables are ignored, and the app logs a warning naming
any that are set.

### Stopping

On SIGINT or SIGTERM, `geblang serve` stops accepting connections and gives
in-flight requests up to five seconds to finish. It then calls the entry's
`shutdown()`, so `gebweb.stopServing` drains the job worker and runs the
shutdown hooks. Readiness does not report draining first, because the
listeners have already stopped.

Build a server binary with `geblang build --serve`. `gebweb new --type serve`
generates a project laid out this way; see
[Project types](15-cli.md#project-types).

## Operational notes

- Build a deployable binary with `gebweb build` (or `geblang build`,
  listing `config/*.yaml` and `templates` under `resources:`);
  the app's `main(args)` receives every argument, including `--help`
  and `--version`; the runtime answers `--geblang-help`,
  `--geblang-version` and `--geblang-notices` as the first argument.
- Memory: a VM-mode server under heavy sustained load keeps a pool of
  per-route execution state; on memory-constrained containers set
  `GOMEMLIMIT` (for example `GOMEMLIMIT=512MiB`) to bound the
  process.
- Throughput: request handling allocates many short-lived values, so
  the garbage collector setting matters. On a small JSON route at 64
  concurrent clients, `GOGC=400` served about 20% more requests per
  second than the default `GOGC=100`, with lower p99 latency, but peak
  memory roughly doubled (about 200 MB to 450 MB). Start with
  `GOGC=200` plus a `GOMEMLIMIT` below your container limit, then
  measure (`GOGC=200 GOMEMLIMIT=1GiB ./myapp`).
- Request bodies are capped at 10 MB by default
  (the `maxBodyBytes` section and `@MaxBody` adjust it; see the security
  chapter).
