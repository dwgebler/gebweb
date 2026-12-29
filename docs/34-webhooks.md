# Outbound webhooks

<!-- doctest:strict -->

An outbound webhook tells another system that something happened in your app, by
sending an HTTP POST to a URL that system registered. Use it to let customers or
partner services react to your events, such as a new order. (To receive
webhooks, see the verification example under [Signatures](#signatures).)

A `webhooks` section in `config/services.yaml` turns this on. Your app keeps a
list of subscriptions in memory, and dispatching an event writes one job per
matching subscription to the [job queue](18-background-jobs.md). A worker later
signs and POSTs each delivery, so the HTTP request that triggered the event
waits only for the database writes.

## Wiring

Webhooks need the job queue, so configure the database, the queue and the
dispatcher together, in the producer and the worker alike. The
`gebweb.webhook.send` handler joins the queue automatically:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
jobs:
  maxAttempts: 5
webhooks:
  maxAttempts: 5
```

This complete example uses that in-memory queue and a local receiver. The
first `subscribeWebhook` or `dispatchWebhook` applies the sections, so this
works before the app starts. In a real application, use a durable database
shared by producer and worker processes, then run the worker independently
with the same configuration. The receiver runs on this machine, so the example
sets `GEBWEB_ENV` to `dev`: outside `dev` and `test`, deliveries to loopback and
private addresses are refused (see [Configuration](#configuration)).

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.jobs as jobs;
import http;
import io;
import sys;

sys.setenv("GEBWEB_ENV", "dev");
let receiver = http.listen(
    "127.0.0.1:0",
    func(dict<string, any> request): dict<string, any> { return {"status": 204, "body": ""}; }
);
let app = gebweb.app([], {"docs": false});
try {
    gebweb.subscribeWebhook(
        app,
        "user.created",
        "http://" + http.serverAddr(receiver) + "/hook",
        "example-only-webhook-secret-0123456789"
    );

    io.println(gebweb.dispatchWebhook(app, "user.created", {"id": "u1"}));
    gebweb.runWorker(app, {"drainOnce": true});
    io.println(jobs.stats(app.jobConfig)["completed"]);
} finally {
    http.shutdown(receiver, 1000);
}
```

```text
1
1
```

In code, `gebweb.useJobs(app, conn, {"maxAttempts": 5})` and
`gebweb.useWebhooks(app, {"maxAttempts": 5})` set up the same; a call given
options wins over its section, and `gebweb doctor` reports the section it
overrides. For a continuously running worker, omit `drainOnce`. See the jobs
chapter for worker shutdown, queue migrations, concurrency and operational
configuration.

## Subscriptions

`subscribeWebhook(app, event, url, secret)` appends a subscription; it does not
deduplicate registrations. Events match exactly. An empty secret selects
unsigned delivery. Any other secret must have at least 32 characters, with at
least 8 different characters, or `ValueError` is thrown; this is the
[CSRF secret rule](23-csrf.md). Use a randomly generated secret for
authenticated receivers, and keep subscription management behind application
authorization.

The registry is local to the app process. Persist subscriptions in your own
model and replay them at startup, or pass `seed: list<WebhookSubscription>` to
`useWebhooks` (a list of instances has no configuration key). There is no
built-in persistent subscription store. Configure subscriptions before serving
concurrent requests, or provide your own synchronization for changes.

`unsubscribeWebhook(app, event, url)` removes all exact event/URL matches and
returns whether anything was removed. Already queued jobs retain their URL,
secret and payload; removing a subscription does not cancel them.

## Dispatch

`dispatchWebhook(app, event, payload)` returns the number of enqueued
deliveries. It returns zero when webhooks are unconfigured or no subscription
matches; with webhooks configured but no job queue it throws. The delivery
handler joins the queue whichever of `useWebhooks` and `useJobs` comes first.
Fan-out consists of separate enqueues: a later failure can leave earlier
deliveries queued. Application writes and webhook enqueues do not form an
automatic transaction or outbox.

Each POST contains JSON with this shape:

```json
{"event":"user.created","data":{"id":"u1"},"at":1795680000}
```

`at` is generated during each delivery attempt. A retry can have a different
body and signature. Delivery is at least once; receivers need an application
identifier in `data` and durable deduplication before performing repeat-sensitive
effects. The envelope does not provide a delivery ID.

Subscription URLs are outbound HTTP destinations without framework destination
validation. Accept trusted endpoints and enforce your own URL and network egress
policy. Queue payloads include the subscription secret, so protect queue storage
and operational access to it.

## Signatures

With a nonempty secret, the sender adds `X-Gebweb-Signature: sha256=<hex>`, an
HMAC-SHA256 over the exact JSON body. Every delivery also adds
`X-Gebweb-Timestamp`, containing Unix seconds. Empty-secret deliveries omit the
signature header.

Verify the original body before parsing or changing it. This receiver example
uses a fixed example secret; load the real shared secret from protected
configuration. Put it in `src/webhook_receiver.gb`:

<!-- doctest:file webhook_receiver.gb -->
```gb
import gebweb;

@Controller("/hooks")
class WebhookReceiver {
    @Post("/inbound")
    func receive(gebweb.Request request): dict<string, any> {
        string signature = request.header("X-Gebweb-Signature") ?? "";
        if (!gebweb.verifyWebhookSignature(request.text(), "example-only-webhook-secret-0123456789", signature)) {
            return gebweb.html("Invalid signature", 401);
        }
        return gebweb.html("Accepted", 202);
    }
}
```

This runnable check exercises the receiver with valid and invalid signatures:

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import gebweb.webhooks as webhooks;
import io;
import webhook_receiver;

let client = gebweb.TestClient(gebweb.app());
string body = '{"id":"u1"}';
string signature = webhooks.defaultSign(body, "example-only-webhook-secret-0123456789");
io.println(client.request("POST", "/hooks/inbound", body, {
    "Content-Type": "application/json",
    "X-Gebweb-Signature": signature,
}).status);
io.println(client.request("POST", "/hooks/inbound", body, {
    "Content-Type": "application/json",
    "X-Gebweb-Signature": "invalid",
}).status);
```

```text
202
401
```

For a [CSRF-enabled application](23-csrf.md), exempt the signed external
callback with `@CsrfExempt` on this handler. Keep signature verification in
place; external senders do not have a browser CSRF token.

A runnable verification example:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.webhooks as webhooks;
import io;

string body = '{"event":"created","data":{"id":"u1"}}';
string signature = webhooks.defaultSign(body, "example-only-webhook-secret-0123456789");
io.println(gebweb.verifyWebhookSignature(body, "example-only-webhook-secret-0123456789", signature));
io.println(
    gebweb.verifyWebhookSignature(body + " ", "example-only-webhook-secret-0123456789", signature)
);
```

```text
true
false
```

The helper uses a constant-time comparison. It verifies only the default
signature format, without freshness or replay protection. It returns `false`
when the secret or the header value is empty, so a receiver with no configured
secret rejects every request instead of accepting unsigned ones. A nonempty
secret that breaks the secret rule makes `verifyWebhookSignature` and
`webhooks.defaultSign` throw `ValueError`. The timestamp header is not part of
the HMAC input. `timestampSkewSeconds` is stored configuration but is not
enforced by either delivery or verification. Implement a receiver policy using
authenticated event data and durable replay tracking when required.

Custom `signatureHeader` and `timestampHeader` options change outgoing names.
A `signer(body, secret): string` replaces the default signer for nonempty-secret
subscriptions. Pair it with your own receiver verification; the default helper
does not invoke custom signers.

## Retries and dead-lettering

A final 2xx response succeeds. A non-2xx response or network error throws and
lets the job queue retry; the
[HTTP client](34a-http-client.md#gebwebs-own-outbound-calls) makes one attempt
per delivery. The HTTP client follows redirects, so the final response
determines success. Queue configuration controls retry count and backoff; by
default there are five attempts, with retry delays drawn from
`[1000, 5000, 30000, 120000, 600000]` milliseconds. The fifth failed attempt
ends the job, so the last delay is not used by that default limit.

The webhook `maxAttempts` option is a separate threshold for calling
`deadLetter(event, payload, lastError): void`. It does not configure queue
retries. Set it to the job queue's attempt limit to run the callback on the
final failed attempt. A lower threshold calls it on multiple failures; a higher
threshold can prevent it from running. Keep the callback idempotent and persist
failure details if operators need to replay deliveries. Callback errors also
escape through the worker failure path.

## Configuration

The `webhooks` section sets up the dispatcher at startup, or on the first
`subscribeWebhook`, `unsubscribeWebhook` or `dispatchWebhook` before it, with
the data options of `useWebhooks`: `httpClient` as a client name,
`signatureHeader`, `timestampHeader`, `timestampSkewSeconds`,
`maxAttempts` and `allowPrivateNetworks`.

```yaml
jobs: {}
webhooks:
  signatureHeader: X-Shop-Signature
  maxAttempts: 8
```

`signer`, `deadLetter` and `seed` take values only code can supply, so pass
them to `useWebhooks`, which replaces the section.

See [Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

| Helper | Behavior |
|--------|----------|
| `gebweb.useWebhooks(app, opts = {})` | Store config and register the built-in handler if jobs are already configured. |
| `gebweb.subscribeWebhook(app, event, url, secret = "")` | Append and return a `WebhookSubscription`, applying the `webhooks` section on first use; throws without webhook setup. |
| `gebweb.unsubscribeWebhook(app, event, url)` | Remove all matches; false without setup. |
| `gebweb.dispatchWebhook(app, event, payload)` | Enqueue one delivery per match and return the count. |
| `gebweb.verifyWebhookSignature(body, secret, headerValue)` | Compare the default HMAC signature; `false` for an empty secret or header. |
| `webhooks.deliverNow(cfg, sub, event, payload)` | Return `http.Response` on success; throw on delivery failure. Import `gebweb.webhooks as webhooks`. |

| `useWebhooks` option | Default | Purpose |
|----------------------|---------|---------|
| `seed` | `[]` | Initial `list<WebhookSubscription>`. |
| `signatureHeader` | `X-Gebweb-Signature` | Outgoing signature header. |
| `timestampHeader` | `X-Gebweb-Timestamp` | Outgoing timestamp header. |
| `signer` | `null` | Custom signing callable. |
| `deadLetter` | `null` | Failure callback at or above the webhook threshold. |
| `maxAttempts` | `5` | Callback threshold; keep aligned with queue retries. |
| `timestampSkewSeconds` | `300` | Stored only; no freshness check. |
| `httpClient` | a `webhooks` client | A `gebweb.HttpClient` or the name of a registered client; client retries are never used. |
| `allowPrivateNetworks` | `true` in `dev` and `test`, otherwise `false` | When `false`, the default `webhooks` client refuses receivers on loopback, private, link-local and other non-public addresses, checked after name resolution and on every redirect. The check also applies when deliveries go through a proxy, against the app's own resolution of the name; the proxy resolves it again. A client passed as `httpClient` keeps its own `blockPrivateNetworks` setting. |
