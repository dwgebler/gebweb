# Outbound HTTP clients

<!-- doctest:strict -->

Calls to other services fail in ways a request handler should not have to
handle one by one: a dependency restarts, a load balancer returns `503`, a
slow upstream ties up every request thread. A Gebweb HTTP client wraps the
engine's `http` client with the usual defences:

- **Retry** with exponential backoff and jitter, for idempotent methods only
  unless you say otherwise, honouring `Retry-After`.
- **Circuit breaker**: after a run of consecutive failures the client stops
  calling the dependency for a cool-down, then lets one probe through.
- **Bulkhead**: a cap on requests in flight, so one slow dependency cannot
  hold every request.
- **Events, logs and metrics** for each attempt.

Each client has a name, a base URL, default headers and its own breaker and
bulkhead. Declare clients in the `httpClients` section of
`config/services.yaml` (see
[Configuring clients in services.yaml](#configuring-clients-in-servicesyaml)),
or register them in code.

## A first client

`gebweb.registerHttpClient(app, name, opts)` creates a client and registers it
with the app; its options are the keys of an `httpClients` entry. This example
registers one in code because its upstream listens on a port chosen at run
time. The local upstream fails twice before answering, and the client's
retries hide that from the caller:

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;
import store;

let state = store.Store();
let upstream = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
    if (state.incr("calls") < 3) {
        return {"status": 503, "body": "busy"};
    }
    return {"status": 200, "body": "{\"id\": 7, \"name\": \"boot\"}"};
});

let app = gebweb.app([], {"docs": false});
let catalog = gebweb.registerHttpClient(app, "catalog", {
    "baseUrl": "http://" + http.serverAddr(upstream),
    "headers": {"Accept": "application/json"},
    "retry": {"baseDelayMs": 10},
});

let response = catalog.get("/items/7");
io.println(response.status());
io.println(response.json()["name"]);
io.println(state.get("calls"));
io.println(gebweb.httpClient(app, "catalog") == catalog);
http.shutdown(upstream, 1000);
```

Output:

```text
200
boot
3
true
```

A client returns the engine's `http.Response` (`status()`, `ok()`, `json()`,
`header(name)`, ...). An error status is a normal response, as with the
engine client; a transport failure raises `IOError` (`TimeoutError` for a
timeout, `TlsError` for a certificate problem).

`gebweb.newHttpClient(name, opts)` builds a client without registering it,
for scripts and libraries.

## Configuring clients in services.yaml

The `httpClients:` section of `config/services.yaml` declares clients by name.
Each is registered as the service `httpClient.<name>` and built the first time
it is used, so its parameter markers resolve only then:

<!-- doctest:file config/services.yaml -->
```yaml
httpClients:
  github:
    baseUrl: https://api.github.com
    timeoutMs: 5000
    connectTimeoutMs: 1000
    readTimeoutMs: 3000
    headers:
      Accept: application/vnd.github+json
    auth:
      bearer: "%env(GITHUB_TOKEN)%"
    retry:
      maxAttempts: 4
      baseDelayMs: 200
    circuitBreaker:
      failureThreshold: 5
      cooldownMs: 30000
    bulkhead:
      maxConcurrent: 20
      mode: wait
      waitTimeoutMs: 500

services:
  repo.stats:
    class: RepoStats
    args:
      github: "@httpClient.github"
```

A service receives its client through an `args` reference, as `repo.stats`
does; code can also look one up with `gebweb.httpClient(app, "github")`. A
client registered in code with `registerHttpClient` is a service the same way.
A constructor parameter typed `gebweb.HttpClient` with no reference is not
filled in with one of several named clients; name the one you mean.

<!-- doctest:fragment context=script -->
```gb
class RepoStats {
    gebweb.HttpClient github;

    func RepoStats(gebweb.HttpClient github) {
        this.github = github;
    }

    func stars(string repo): int {
        let response = this.github.get("/repos/" + repo);
        if (!response.ok()) {
            throw RuntimeError("github returned " + (response.status() as string));
        }
        return response.json()["stargazers_count"] as int;
    }
}
```

### Client options

| Option | Default | Meaning |
|--------|---------|---------|
| `baseUrl` | none | Prefix for relative request URLs. |
| `timeoutMs` | `30000` | Deadline for each attempt, from connecting to reading the whole response; `0` for none. |
| `connectTimeoutMs` | off | Limit on getting a connection (DNS, connect and TLS handshake) within an attempt. |
| `readTimeoutMs` | off | Limit on waiting for the response headers, then on each wait for more body data. |
| `headers` | none | Headers sent with every request. |
| `auth` | none | `{bearer: token}`, `{basic: {username, password}}` or `{header: {name, value}}`. |
| `retry` | on | Retry policy (below), or `false`. |
| `circuitBreaker` | on | Breaker settings (below), or `false`. |
| `bulkhead` | off | Concurrency cap (below). |
| `onEvent` | none | `func(dict<string, any> event): void`, called for each event. |
| `tls`, `proxy`, `proxyFromEnv`, `followRedirects`, `maxResponseBytes`, `maxIdleConns`, `keepAlive`, `blockPrivateNetworks` | engine defaults | Passed to the engine's `http.newClient`. |

An unknown option is an error, so a misspelt key fails at startup instead of
being ignored. `connectTimeoutMs` and `readTimeoutMs` apply under
`timeoutMs`: a dependency that is down fails fast on the connect limit, and
one that stops sending fails on the read limit even while a large response
is still within the overall deadline. Each raises `TimeoutError` with a
message naming the limit that fired, and counts as a failed attempt for
retries and the circuit breaker.

## Making requests

| Method | Sends |
|--------|-------|
| `get(url, opts)`, `head(url, opts)`, `delete(url, opts)` | No body. |
| `post(url, value, opts)`, `put(url, value, opts)`, `patch(url, value, opts)` | `value` as JSON when it is not null. |
| `request(method, url, opts)` | Any method. |

Request options:

| Option | Meaning |
|--------|---------|
| `headers` | Extra headers for this request. |
| `query` | A dict appended to the URL as a query string; list values repeat the key and null values are skipped. |
| `json` / `form` / `body` | A JSON body, a form-encoded body or a raw string body; use one. |
| `timeoutMs` | This request's per-attempt deadline. |
| `connectTimeoutMs` / `readTimeoutMs` | This request's connect and read limits, overriding the client's; `0` turns one off. |
| `idempotent` | `true` lets a POST or PATCH be retried, for example when it carries an idempotency key. |
| `retry` | `false` disables retries for this request. |

## Retries

| `retry` option | Default | Meaning |
|----------------|---------|---------|
| `maxAttempts` | `3` | Attempts including the first. |
| `baseDelayMs` | `100` | Delay ceiling after the first attempt; it doubles after each attempt. |
| `maxDelayMs` | `5000` | Largest delay ceiling. |
| `jitter` | `true` | Wait a random time up to the ceiling ("full jitter"), so many clients do not retry in step; `false` waits the ceiling exactly. |
| `methods` | `GET HEAD OPTIONS PUT DELETE TRACE` | Methods that are retried. |
| `statuses` | `408 429 500 502 503 504` | Response statuses that are retried. |
| `maxRetryAfterMs` | `30000` | The longest `Retry-After` the client will wait. |

A transport error is retried like a retryable status; a TLS error is not.
POST and PATCH are never retried unless they are in `methods` or the request
sets `idempotent: true`, since repeating them can repeat their effect. When a
retryable response carries `Retry-After` (seconds or an HTTP date), the client
waits at least that long; if it asks for longer than `maxRetryAfterMs`, the
client returns the response instead of waiting. When the attempts run out,
the last response is returned or the last transport error raised.

## Circuit breaker

The breaker counts consecutive failures: transport errors and `5xx`
responses. A `4xx` response is the caller's problem and counts as a success.

| `circuitBreaker` option | Default | Meaning |
|-------------------------|---------|---------|
| `failureThreshold` | `5` | Consecutive failed attempts that open the circuit. |
| `cooldownMs` | `30000` | How long the circuit stays open. |

While the circuit is open, every request raises `gebweb.CircuitOpenError` at
once, without contacting the dependency; `e.retryAfterMs` says how long until
the cool-down ends. After the cool-down the circuit is half-open: one request
goes through as a probe while others are still rejected. A successful probe
closes the circuit; a failed one opens it for another cool-down. Retries stop
when the circuit opens.

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;

let upstream = http.listen(
    "127.0.0.1:0",
    func(dict<string, any> request): dict<string, any> { return {"status": 500, "body": "down"}; }
);
let client = gebweb.newHttpClient("billing", {
    "baseUrl": "http://" + http.serverAddr(upstream),
    "retry": false,
    "circuitBreaker": {"failureThreshold": 2, "cooldownMs": 60000},
});

io.println(client.get("/invoices").status());
io.println(client.get("/invoices").status());
io.println(client.circuitState());
try {
    client.get("/invoices");
} catch (gebweb.CircuitOpenError e) {
    io.println("rejected: " + e.client);
}
http.shutdown(upstream, 1000);
```

Output:

```text
500
500
open
rejected: billing
```

`CircuitOpenError` and `BulkheadFullError` are `IOError`s, so a handler that
already catches transport failures handles them too. `client.circuitState()`
returns `closed`, `open` or `half-open`; `client.resetCircuit()` closes the
circuit. The breaker belongs to the client and is shared by every request
that uses it, so one client per dependency gives each its own breaker.

## Bulkhead

| `bulkhead` option | Default | Meaning |
|-------------------|---------|---------|
| `maxConcurrent` | `0` | Requests in flight at once; `0` means no limit. |
| `mode` | `reject` | `reject` raises `gebweb.BulkheadFullError` when full; `wait` waits for a free slot. |
| `waitTimeoutMs` | `1000` | In `wait` mode, how long to wait before raising `BulkheadFullError`. |

A request holds its slot for all its attempts, including the delays between
them.

## Events, logs and metrics

`onEvent` receives a dict for each step, with `type`, `client` and, for
requests, `method`, `url` and `attempt`:

| `type` | Extra fields |
|--------|--------------|
| `response` | `status`, `durationMs` |
| `error` | `error` (the message), `durationMs` |
| `retry` | `delayMs`, `reason` (the status, or `error`) |
| `rejected` | `reason` (`circuit_open` or `bulkhead_full`) |
| `circuit_open`, `circuit_half_open`, `circuit_closed` | none |

A client registered with the app, from code or `services.yaml`, also writes to
the app logger: a warning for each transport error and when the circuit
opens, and an info line when it closes. Retries are not logged; count them
with `onEvent` or the metrics. With
[`gebweb.useMetrics(app)`](32-health-checks.md) the `/metrics` endpoint gains:

| Metric | Labels |
|--------|--------|
| `gebweb_http_client_requests_total` | `client`, `method`, `outcome` (the status code, `error`, `circuit_open` or `bulkhead_full`) |
| `gebweb_http_client_retries_total` | `client` |
| `gebweb_http_client_request_duration_milliseconds` (summary) | `client` |

Each attempt counts as one request.

## Gebweb's own outbound calls

The [OIDC](33-oidc.md) token exchange, key-set fetch and GitHub profile
request use a client per provider, named `oidc.<provider>` with the default
retry and breaker settings; pass `{"httpClient": client}` to
`oidcGoogle`, `oidcGithub` or `oidcGeneric` to use your own. The token
exchange is a POST, so it is never retried.

[Webhook](34-webhooks.md) delivery uses a client named `webhooks` with retries
and the breaker turned off: a failed delivery is retried by the job queue, and
one breaker across every subscriber's URL would let one broken receiver block
the rest. `useWebhooks(app, {"httpClient": "name"})` uses a registered client
instead (for example, one with a proxy or mutual TLS); deliveries still make a
single attempt each.

Both log and record metrics through the app once OIDC or webhooks are set
up, from their section or a `use*` call.

## Reference

- `gebweb.registerHttpClient(app, name, opts)`: create and register a client.
- `gebweb.httpClient(app, name)`: a registered client.
- `gebweb.newHttpClient(name, opts)`: an unregistered client.
- `gebweb.HttpClient`: `get`, `head`, `delete`, `post`, `put`, `patch`,
  `request`, `circuitState`, `resetCircuit`.
- `gebweb.CircuitOpenError` (`client`, `retryAfterMs`) and
  `gebweb.BulkheadFullError` (`client`).
- `httpClients:` in `config/services.yaml`; see
  [Configuration](29-services-yaml.md).
