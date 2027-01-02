# Deployment: the standard server entrypoint

<!-- doctest:strict -->

`gebweb.cli(app, opts)` is the standard way to serve an app in production. It
gives every Gebweb binary the same operational surface: port and bind-address
flags with environment fallbacks, HTTPS via LetsEncrypt or a generated local
certificate, a startup banner, `--help`, `--version`, and a graceful drain on
SIGINT / SIGTERM.

| You want to | See |
|---|---|
| Write the entry point | [Start with a server](#start-with-a-server) |
| Run it and pass arguments | [Running the app](#running-the-app-and-passing-arguments) |
| Supply settings and secrets on systemd, Docker or Kubernetes | [Configuration and secrets](#configuration-and-secrets-in-production) |
| Know who opens and closes the database | [Setup and resource ownership](#setup-and-resource-ownership) |
| Relax rules on your own machine | [Development mode](#development-mode) |
| Look up a flag, variable or option | [Options and precedence](#options-and-precedence) |
| Run behind a load balancer | [Trusted proxies](#trusted-proxies) |
| Serve HTTPS | [HTTPS modes](#https-modes) |
| Stop without dropping requests | [Shutdown and drain](#shutdown-and-drain) |
| Tune memory and throughput | [Operational notes](#operational-notes) |
| Choose where log messages go | [Logging](37a-logging.md) |
| Serve with `geblang serve` instead | [Serving with `geblang serve`](37b-geblang-serve.md) |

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
passes them to `main(list<string> args)` as `["--port", "9000"]`. `args` does
not contain the executable name.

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

### Checking the arguments early

The entry point uses the defaults twice. `defaults`, the `opts` of `gebweb.cli`,
is the dictionary written in your code; `args` is what the user typed.

- **`cli.checkArgs(args, defaults)`** validates the arguments before app setup.
  It prints help or version information and exits 0 for `--help` or `--version`;
  invalid options or missing values print an error and exit 2. Otherwise it
  returns the resolved configuration and execution continues. It does not start
  the server. Call it before reading required secrets, opening connections or
  creating files. It also applies `--dev` before setup-time environment
  decisions.
- **`gebweb.cli(app, defaults)`** reads the process arguments itself and resolves
  them again when serving, so you do not pass `args` to it. Give both calls the
  same defaults so they agree.

### Running without the project directory

A built binary does not need the project directory. `gebweb build` embeds
`config/`, `templates/` and `public/`, so the binary can run from `/srv` or a
distroless image with no files beside it.

- **Overrides.** A `config/` file in the working directory still wins over its
  embedded copy, file by file, so a deployment can override one overlay such as
  `config/services_prod.yaml`.
- **Secrets.** Key files and the legacy secrets vault are never embedded;
  per-environment secret files (`config/secrets/<env>/NAME.enc`) are, and need
  the key at run time.
- **`geblang build`.** A plain `geblang build` embeds only what `resources:`
  lists in `geblang.yaml`, so list `config/*.yaml` there.

See
[embedded configuration](29-services-yaml.md#embedded-configuration-in-a-built-binary).

## Configuration and secrets in production

In production, configuration comes from the real environment.

- **Keep `.env` files out** of the deploy directory, the image and the release
  bundle; they are a development convenience. A `.env` file cannot select the
  environment (`GEBWEB_ENV` comes only from the real environment or `--dev`), and
  when the `prod` environment does load one the app logs a line naming it on
  stderr; treat that line as a deployment mistake.
- **Never give a secret a `%env(NAME:-default)%` fallback.** Without one, a
  missing secret fails instead of running with a value anyone can read in your
  repository.
- **Check before you deploy.** `gebweb doctor` lists the variables and secrets
  that `parameters` reference but the environment does not supply.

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
[Secrets](29a-secrets.md) for the resolution order.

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
[Configuration](29b-configuration-sections.md#databases).

### Opening a connection in code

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
can fail.

- The `finally` also calls shutdown if configuration or serving throws, or if a
  command such as `gebweb routes` returns without serving. Setup before the CLI
  call still needs it.
- Shutdown hooks run once, so a completed shutdown does not close the connection
  again. The CLI's signal path performs shutdown before exiting the process
  itself.
- The CLI also shuts down if discovery or listener startup fails, including when
  an HTTP sidecar (the plain-HTTP listener beside HTTPS) has started but TLS
  cannot bind. It rethrows the original failure after cleanup.
- A failed CLI startup ends that app's lifecycle; create a new app to retry.

### Who is responsible for what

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

### Work before the first request

Use `gebweb.on(app, "app.start", listener)` only for work that must run just
before the first application listener binds. Register it during setup. It runs
normally once per app; if it throws, binding is prevented and a retry may run
it again. `TestClient` runs it as well. It is not an after-listen notification. Workers
do not run it: use `app.ready` for work that every process needs. `app.stopping` and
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
serving banner.

- **Address.** Unless `--host`, `GEBWEB_HOST` or the `host` option gives an
  address, development mode listens on `127.0.0.1` only; other environments
  listen on all interfaces. Under WSL, a browser on Windows may not reach a
  server that listens only on the WSL side's `127.0.0.1`, depending on the WSL
  networking setup; pass `--host 0.0.0.0` there.
- **Environment.** When `cli.checkArgs` sees `--dev` it also switches the process
  environment to `dev`, so everything that reads `gebweb.currentEnv()` agrees.
  Call `checkArgs` before building the app so those setup-time decisions see it.
- **What changes.** A [profiler](36-profiler-bar.md#when-it-runs) section without
  `enabled` mounts, `services_dev.yaml` overlays load, and 500 responses carry
  error details, as an HTML page for browsers (see
  [Responses](04-responses.md#server-error-details)).

Beyond that, the app decides what dev mode relaxes. A typical use is accepting a
built-in development secret so a built binary can run locally, while production
(no flag, `GEBWEB_ENV` unset or any other value) keeps refusing it. The returned
configuration lets setup make the same decision:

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

### Listener options

`opts.server` is a dict of `http.listen` options applied to every listener the
entrypoint starts (the main listener, the TLS listener and the plain-HTTP
sidecar):

<!-- doctest:fragment context=app -->
```gb
gebweb.cli(app, {
    "name": "myapp",
    "port": 8080,
    "server": {"trustedProxies": ["10.0.0.0/8"], "maxConcurrent": 512, "queueSize": 1024},
});
```

The `server` section of `config/services.yaml` holds the same listener options
that YAML can express, and `gebweb.cli`, `gebweb.serve` and `gebweb.listen` apply
it to every listener:

```yaml
server:
  trustedProxies: ["10.0.0.0/8"]
  maxConcurrent: 512
  queueSize: 1024
  maxConnections: 4096
  idleTimeoutMs: 60000
```

A key given in code overrides the same key of the section. The section's values
are checked when the file loads.

| Key | Effect |
|-----|--------|
| `trustedProxies` | Addresses, CIDRs or `private`; see [Trusted proxies](#trusted-proxies). |
| `trustedHeaders` | Headers only a trusted proxy may set; see [Trusted headers](#trusted-headers). |
| `maxConcurrent`, `queueSize` | Requests handled at once, and requests waiting. |
| `onOverload` | What happens when both are full: `reject`, `wait` or `drop`. |
| `maxConnections` | Open TCP connections. A client over the cap waits to be accepted until one closes. |
| `maxStreams` | Open WebSockets and streams; one more gets 503. |
| `maxBodyValues` | The most values a request body parsed as JSON may hold, 1000000 by default, `0` for no limit. A program running `gebweb.dispatcher(app, n)` under its own `http.listen` passes it as `n`. |
| `readHeaderTimeoutMs`, `readBodyTimeoutMs`, `idleTimeoutMs`, `writeTimeoutMs` | The four read and write timeouts. |
| `webSocketPingIntervalMs`, `webSocketIdleTimeoutMs`, `webSocketWriteTimeoutMs` | The three WebSocket timeouts. |
| `webSocketAllowedOrigins` | Origins that may open a WebSocket; see [WebSockets](11-websockets-and-sse.md#allowed-origins). |
| `autoOptions` | Whether to answer `OPTIONS` on routed paths; see [Routing](02-routing.md#head-and-options). |
| `maxBodyBytes` | `opts.server` only; configuration has its own `maxBodyBytes` section, see [Operational notes](#operational-notes). |

How to size `maxConcurrent` and `queueSize` against the database pool, and
what `onOverload` does when both are full, is covered in
[Database connections and concurrency](06b-database-connections.md#requests-connections-and-queues).

### Trusted proxies

Behind a reverse proxy or load balancer, every request arrives from the proxy's
address. Set the trusted proxies in the `server` section, or with
`--trusted-proxies` or `GEBWEB_TRUSTED_PROXIES`, which replace
`server.trustedProxies`. Only then does `request.clientIp()`, and so the rate
limiter, audit logs and anything keyed on the client, see the real client address
instead of the proxy's. `request.viaTrustedProxy()` tells whether a request came
from one of these addresses.

### Trusted headers

A proxy can add headers of its own, such as the signed-in user, a country code or
a request id. A client can send the same headers, so list the ones that only your
proxy may set:

<!-- doctest:skip configuration fragment -->
```yaml
server:
  trustedProxies: ["10.0.0.0/8"]
  trustedHeaders: ["X-Request-Id", "X-Forwarded-User"]
```

A listed header is removed from every request that did not come through a trusted
proxy, before middleware and handlers run. `request.header("X-Forwarded-User")` is
then either what the proxy sent or `null`. Without `trustedProxies`, listed headers
are always removed.

- **The proxy must replace the header.** Many proxies pass on what the client sent.
  In nginx, `proxy_set_header X-Request-Id $request_id;` replaces it, and
  `proxy_set_header X-Forwarded-User "";` removes it.
- **Request ids.** With `X-Request-Id` listed, a request from anywhere else gets a
  new id. `gebweb new` lists it. Services that call each other directly must be in
  `trustedProxies` for their ids to be kept.
- **Tests.** `TestClient` removes the listed headers of the `server` section too,
  unless it is made with `{"viaTrustedProxy": true}`.

## HTTPS modes

### Production (LetsEncrypt)

Pass `--domain example.com` (or set `GEBWEB_DOMAIN`). The app serves HTTPS on the
TLS port with certificates obtained and renewed automatically, and a second
listener on the plain-HTTP port answers every request with a 301 to the HTTPS
host.

- **Before you start.** The domain must resolve to the host and ports 80/443 must
  be reachable. That is a requirement of ACME, the protocol LetsEncrypt uses to
  issue certificates, not a Gebweb one.
- **`--acme-cache`.** Set it to a persistent directory so restarts reuse
  certificates instead of re-requesting them (ACME providers rate-limit issuance).
- **`--acme-email`.** Set it to receive expiry notices.

### Local development (self-signed)

Pass `--self-signed`. The app serves HTTPS with a certificate generated at
startup for `localhost`. Browsers warn on first visit because the certificate is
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

### The plain-HTTP port alongside TLS

`--http` controls what the plain-HTTP port does while TLS is serving:

- **`off`**: no HTTP listener (the self-signed default).
- **`redirect`**: a 301 redirect to the TLS host, preserving path and query (the
  LetsEncrypt default). The redirect targets the autocert domain, or the
  request's own Host header in self-signed mode, where it carries
  `Cache-Control: no-store`. In self-signed mode a Host header that is not a host
  name, IPv4 address or bracketed IPv6 address, with an optional port 1-65535,
  gets `400` and no redirect.
- **`serve`**: the full app on both ports at once (plain HTTP for internal
  callers, TLS for external ones).

```text
./myapp --self-signed --http redirect   # 443 TLS + 80 redirecting
./myapp --self-signed --http serve      # the app on both 80 and 443
./myapp --domain example.com --http off # TLS only, no port-80 listener
```

Every listener the entrypoint starts is tracked for graceful drain,
so `gebweb.shutdown` (and SIGTERM) stops redirect and dual-port
listeners along with the TLS server.

### Other cases

- **TLS ends at a proxy.** `--no-tls` overrides both modes, which is handy when TLS
  terminates at a proxy in one environment but not another, with the same binary.
- **Your own certificates.** Apps that need certificate options the entrypoint
  does not expose (mTLS client CAs, explicit cert/key pairs) call
  `gebweb.serve(app, addr, {"tls": {...}})` directly with the full engine TLS
  option set (see the geblang `http` module reference).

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

In order:

1. Readiness flips to 503 `{"status": "draining"}` so load balancers stop routing
   new traffic. Pair with the `ops` section so the orchestrator actually polls
   `/readyz`.
2. The app's shared broadcast hub closes, ending `gebweb.sseHub` feeds and
   hub-joined WebSockets.
3. The listeners stop accepting connections, and in-flight requests and the job
   and message workers in the process drain.
4. Pending password-reset mail is delivered.
5. The [shutdown hooks](#shutdown-hooks) run.

**Time.** The last quarter of the 10-second budget is kept for the hooks, so the
drain gets at most 7.5 seconds; a request still running then is logged as a
problem rather than raised, and the hooks still run. Change the reserve with
`hooksMs` (`0` to `timeoutMs`); the whole shutdown stays within `timeoutMs`, so
it fits the orchestrator's grace period.

**Exit code.** The process exits 0 when every phase finished in time, and 1 when a
phase timed out or a hook failed (the last line then reads
`stopped with N problem(s)`). A second Ctrl+C or SIGTERM during shutdown exits
immediately with code 130.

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

- **Order.** Hooks run at most once, after the listener and worker drain phases,
  latest registered first (like `defer`), so something registered later can still
  use what was registered earlier.
- **Time.** The hooks get the `hooksMs` reserve plus whatever the drain left over;
  a hook is skipped and reported as a shutdown problem if the overall deadline has
  already expired. `timeoutMs` caps one hook; without it a hook may use whatever
  is left of the overall budget.
- **Failures.** A hook that throws or runs out of time is logged; later hooks run
  if there is still time.
- **Late registration.** Registering a hook after the app starts serving throws a
  `RuntimeError`.

The `app.stopping` and `app.stopped` events still fire (see
[Events](19-events.md#framework-lifecycle-events)); use them to observe
shutdown and `onShutdown` to release resources.

### Shutting down from your own code

`gebweb.shutdown(app, opts)` returns `true` for a clean shutdown and `false`
otherwise, and `opts.reason` prefixes the first log line.

- **From a job, scheduled task or message handler** it returns before the
  connections close; see
  [Graceful shutdown](18-background-jobs.md#graceful-shutdown-and-crash-recovery).
- **From your own signal handler**, an app that serves with `gebweb.serve` gets
  the same phases: `serve` returns only after the hooks have finished. A signal
  handler works on copies of the program's objects, so have it send on an
  `async.channel` channel and call `gebweb.shutdown` from a task that receives; a
  custom logger otherwise loses the entries it has queued.
- **Long-running loops the entrypoint does not own** (job workers, scheduler
  ticks) should poll `gebweb.isDraining(app)` and exit when it flips. The
  in-process job worker (`jobs: { inProcessWorker: true }`) does this itself, and
  shutdown waits up to the same deadline for its in-flight jobs.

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
