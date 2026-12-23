# Signed URLs

<!-- doctest:strict -->

A signed URL is a link that carries its own proof: the app signed the path,
the query parameters and an expiry time, and changing any of them breaks the
signature. Use signed URLs for links you send to someone who is not signed in,
or that should stop working after a while: email verification, password
reset, unsubscribe links and temporary downloads.

## A complete example

Configure the signing key in `config/services.yaml`. The key comes from the
environment, with no fallback, so a missing key fails startup:

<!-- doctest:file config/services.yaml -->
```yaml
signedUrls:
  keys: ["%env(LINK_KEY)%"]
```

For these examples a `.env` file supplies a placeholder; set `LINK_KEY` in the
real environment in deployment:

<!-- doctest:file .env -->
```text
LINK_KEY=example-signing-key-0123456789abcdef
```

Put this application in `src/downloads_app.gb`. `@ValidSignature` guards the
download route, and the `share` route hands out a link valid for ten minutes:

<!-- doctest:file downloads_app.gb -->
```gb
import gebweb;

@Controller("/reports")
class ReportController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func ReportController(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Get("/{id}/share")
    func share(string id): dict<string, string> {
        return {"url": gebweb.signedUrl(this.app, "/reports/{id}/download", {"id": id}, 600)};
    }

    @Get("/{id}/download")
    @ValidSignature
    func download(string id): gebweb.Response {
        return this.text("report " + id);
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app([ReportController], {"docs": false});
}
```

The signed link opens the report. The bare path, and the link with its id
changed, get 403:

<!-- doctest:run -->
```gb
import downloads_app;
import gebweb;
import io;

let client = gebweb.TestClient(downloads_app.build());
string url = client.get("/reports/7/share").json()["url"] as string;
io.println(url.startsWith("/reports/7/download?expires="));
io.println(client.get(url).text());
io.println(client.get("/reports/7/download").status);
io.println(client.get(url.replace("/7/", "/8/")).status);
```

```text
true
report 7
403
403
```

## Building links

`gebweb.signedUrl(app, routeOrPath, params = {}, ttlSeconds = 3600, opts = {})`
returns the link as a string.

- `routeOrPath` is a path such as `"/reports/{id}/download"`, or a route
  named as `"ReportController.download"`, whose path template is used. The
  named route must answer GET, or one of the `methods` below.
- `params` fill the `{name}` segments of the path. A path value must be a
  non-empty string or number without `/`. The remaining entries become query
  parameters; a list value repeats the parameter.
- `ttlSeconds` must be positive. The link stays valid for at least that many
  seconds and expires less than one second after that (`expires` is a whole
  Unix second, rounded up).
- The link is absolute when a `publicBaseUrl` is configured, and a path
  otherwise. `{"absolute": false}` asks for a path anyway, and
  `{"absolute": true}` without a `publicBaseUrl` raises an error.
- A link is valid only for GET and HEAD requests unless `opts.methods` lists
  the HTTP methods it may be used with, as one name or a list, such as
  `{"methods": ["POST"]}`. Names are case-insensitive, and listing GET also
  allows HEAD. A link for an unsafe method still needs whatever CSRF or
  authentication checks the route applies.

`expires`, `signature` and `signedMethods` are added to the query and cannot
be used as parameter names.

## Configuration

The `signedUrls` section sets the keys and the base URL. In code,
`gebweb.useSignedUrls(app, opts)` takes the same options; a call given options
wins over the section, and `gebweb doctor` reports the section it overrides:

```yaml
signedUrls:
  keys: ["%secret(links.key)%"]
  publicBaseUrl: "https://app.example.com"
```

| Option | Effect |
|--------|--------|
| `keys` | One key or a list of keys, each at least 32 characters with at least 8 different characters, or `ValueError`. The first key signs; every key is accepted when verifying. |
| `publicBaseUrl` | The scheme and host for absolute links, such as `https://app.example.com`. Defaults to the `publicBaseUrl` given to `useOidc`. |
| `clock` | Code only: a callable returning the current time in Unix milliseconds, used to set and check `expires`. Defaults to the system clock; tests pass a controllable one to check expiry without waiting. |

Without `keys`, and on an app with neither the section nor a `useSignedUrls`
call, Gebweb derives a signing key from the [CSRF](23-csrf.md) secret, so an
app with CSRF protection can sign links with no further setup. The derived key
differs from the CSRF secret itself. Configure `keys` explicitly when the CSRF secret might change
independently of outstanding links. With neither keys nor CSRF configured,
`signedUrl` raises an error.

Keep keys with your other secrets, in the environment or as a `%secret(...)%`
marker (see [Configuration](29-services-yaml.md#secrets)).

### Rotating keys

1. Add the new key at the front: `keys: [newKey, oldKey]`. New links are
   signed with `newKey`; links signed with `oldKey` keep working.
2. Once the longest-lived link signed with the old key has expired, remove
   `oldKey`.

Removing a key immediately invalidates every link it signed.

## Verifying requests

`@ValidSignature` on a method, or on a controller for all its routes, answers
403 with a problem details body unless the request carries a valid, unexpired
signature. A controller that extends a `@ValidSignature` controller, in the
same module or another, inherits it: its inherited routes and its own routes
all need a signed link. There is no way for a subclass to drop it, so put
routes that must stay open in a controller that does not extend one. An
`@ApiResource` class uses only its own `@ValidSignature`. The check runs before the handler and before CSRF handling. Other
ways to check a request:

| Function | Use |
|----------|-----|
| `gebweb.verifySignedUrl(app, request)` | Returns `"valid"`, `"missing"`, `"invalid"` or `"expired"`, for handlers that respond differently, such as offering to resend an expired verification email. |
| `gebweb.requireValidSignature(app)` | A `before` middleware that answers 403 for any request without a valid signature. Register it with `gebweb.before` when every route of the app is a signed link. |

A request is rejected when the signature is missing or repeated, when the
path, a query parameter, `expires` or `signedMethods` was changed, added or
removed, when the request method is not one the link allows, when the
signature was made with a key that is not configured, or when the expiry has
passed. A wrong method is reported as `"invalid"`. Signatures are compared in constant time.

## What is signed

The signature is a hex HMAC-SHA256 over the decoded path, the query
parameters sorted by name and value (including `expires` and
`signedMethods`, excluding `signature`), and a fixed version label. A link
without `signedMethods`, including every link signed before the parameter
existed, is valid for GET and HEAD only. The host is not signed, so a link
built as a path and the same link made absolute verify alike, and so do links
served under more than one host name.

A signed link grants access to anyone holding it until it expires. Keep the
lifetime short, send links only over HTTPS, and make one-time actions, such as
a password reset, also record that the link was used.
