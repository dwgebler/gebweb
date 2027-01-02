# Serving with `geblang serve`

<!-- doctest:strict -->
<!-- docsite:split-from 37-deployment.md -->

`geblang serve`, available in Geblang 1.54.0 or later, runs a file that exports
`handle`. It opens the listeners and handles HTTPS, `--dev` reloading and signals
itself, so the entry has no `main` and does not call `gebweb.cli`. Use it to run a
Gebweb app the same way as your other `geblang serve` programs; otherwise use the
standard entry point in [Deployment](37-deployment.md).

| You want to | See |
|---|---|
| Write the entry file | [The entry file](#the-entry-file) |
| Know what the three adapter functions do | [How the app is adapted](#how-the-app-is-adapted) |
| Set the port, HTTPS or listener limits | [Options and flags](#options-and-flags) |
| Know what happens on Ctrl+C | [Stopping](#stopping) |
| Build a binary or generate a project | [Building](#building) |

## The entry file

This is the entry point from
[Start with a server](37-deployment.md#start-with-a-server), written for
`geblang serve`:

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

[Getting started](01-getting-started.md#with-geblang-serve) serves its
database-backed notes app this way.

## How the app is adapted

**`gebweb.serveHandler(app)`** starts the app and returns the dispatcher, the
function that answers requests.

- It wires discovery as `gebweb.cli` does, emits `app.ready` and `app.start`, and starts the
  in-process job worker when the `jobs` section enables it. The worker starts when
  `geblang serve` imports the entry, before it binds its listener.
- Every request shares the one app, its controllers, its singleton services and
  its database connections, as under `gebweb.cli`; see
  [Coming from Laravel or Symfony](35-concurrency.md#coming-from-laravel-or-symfony)
  for where per-request state belongs.
- When startup or a listener of either event fails, it shuts the app down and throws,
  so `geblang serve` exits with status 1 without listening.

**`gebweb.serveOptions(app)`** returns the listen options: the `server` section of
`config/services.yaml` and the security configuration, with the handler shared.
`GEBWEB_TRUSTED_PROXIES` (comma-separated) sets the trusted proxies.

**`gebweb.stopServing(app)`** runs the shutdown phases and hooks once, as
[Shutdown and drain](37-deployment.md#shutdown-and-drain) describes, and closes the
configured database connections. When a phase times out or a hook fails it throws,
so `geblang serve` exits with status 1, as `gebweb.cli` does.

## Options and flags

Listener options such as `maxConcurrent`, `queueSize`, `onOverload`, the
timeouts and `trustedProxies` go in the `server` section of
`config/services.yaml`, as for `gebweb.cli` (see
[Options and precedence](37-deployment.md#options-and-precedence)). The address
and HTTPS come from `geblang serve` flags instead of the `gebweb.cli` ones:

| `gebweb.cli` | `geblang serve` |
|---|---|
| `--host`, `--port` | `--host`, `--port` |
| `--tls-port` | `--https-port`, with `--tls-cert` and `--tls-key`, `--self-signed` or `--autocert` |
| `--self-signed` | `--self-signed` |
| `--domain`, `--acme-email`, `--acme-cache` | `--autocert`, `--autocert-email`, `--autocert-cache` |
| `--trusted-proxies` | `trustedProxies` in the `server` section, or `GEBWEB_TRUSTED_PROXIES` |
| `--dev` | `GEBWEB_ENV=dev` |

- **Development mode.** `geblang serve --dev` reloads the app when a file changes
  and sends stack traces in 500 responses. It does not turn on Gebweb's
  [development mode](37-deployment.md#development-mode), so set `GEBWEB_ENV=dev` as
  well for that.
- **Ignored variables.** `GEBWEB_HOST`, `GEBWEB_PORT` and the other `GEBWEB_*`
  listener variables are ignored, and the app logs a warning naming any that are
  set.

## Stopping

On SIGINT or SIGTERM, `geblang serve` stops accepting connections and gives
in-flight requests up to five seconds to finish. It then calls the entry's
`shutdown()`, so `gebweb.stopServing` drains the job worker and runs the
shutdown hooks. Readiness does not report draining first, because the
listeners have already stopped.

## Building

Build a server binary with `geblang build --serve`. `gebweb new --type serve`
generates a project laid out this way; see
[Serve projects](15a-new-projects.md#serve-projects).
