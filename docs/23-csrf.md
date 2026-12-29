# CSRF protection

<!-- doctest:strict -->

Cross-site request forgery (CSRF) is an attack in which another website makes a
visitor's browser submit a request to your app, using the cookies of their
signed-in session. The protection is a token: your pages include it in every
form, and a request that changes something is refused without it. Turn it on for
any app where browsers sign in with a cookie, with a `csrf` section in
`config/services.yaml`. It is opt-in: until you configure it, nothing is
checked.

Gebweb controller routes and generated resource routes check every method
except GET, HEAD, OPTIONS and TRACE unless marked `@CsrfExempt`, so custom
verbs registered with `@Route` (such as `PURGE` or WebDAV methods) need a token
too. The four safe methods do not require a submitted token. Keep state
changes out of them.

| You want to | See |
|---|---|
| Protect a form | [A protected form](#a-protected-form) |
| Send the token from JavaScript | [JSON requests and JavaScript](#json-requests-and-javascript) |
| Protect an upload form | [Multipart upload forms](#multipart-upload-forms) |
| Accept a webhook or another service's callback | [Exempt routes](#exempt-routes) |
| Change the cookie or the token lifetime | [Configuration](#configuration) |
| Know why a token was refused | [Token flow and validation](#token-flow-and-validation) |

## A protected form

Put this template in `templates/posts/form.html`:

<!-- doctest:file templates/posts/form.html -->
```html
<form method="post" action="/posts">
    <input type="hidden" name="_csrf" value="{{ csrf }}">
    <input name="title" required>
    <button>Publish</button>
</form>
```

Turn on views and CSRF protection in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
csrf:
  secret: "%env(CSRF_SECRET)%"
```

The marker has no fallback, so a missing variable fails startup. For these
examples a `.env` file supplies a placeholder; in production set `CSRF_SECRET`
in the real environment to a dedicated, stable secret shared by every instance
(see [Deployment](37-deployment.md#configuration-and-secrets-in-production)):

<!-- doctest:file .env -->
```text
CSRF_SECRET=example-only-csrf-signing-secret
```

The app below renders the form and accepts a typed, validated body. The upload
route will also be used later in this chapter. Put it in `src/post_forms.gb`:

<!-- doctest:file post_forms.gb -->
```gb
import gebweb;

class PostInput {
    @Assert.notBlank
    string title;
}

class SavedPost {
    string title;

    func SavedPost(string title) {
        this.title = title;
    }
}

class UploadReceipt {
    int size;

    func UploadReceipt(int size) {
        this.size = size;
    }
}

@Controller("/posts")
class PostController extends gebweb.Controller {
    @Get("")
    func form(gebweb.Request request): gebweb.Response {
        return this.view(request, "posts/form.html", {});
    }

    @Post("")
    func submit(PostInput body): SavedPost {
        return SavedPost(body.title);
    }

    @Post("/upload")
    @MaxBody(1048576)
    func upload(dict<string, gebweb.UploadedFile> files): UploadReceipt {
        if (!files.contains("document")) {
            throw gebweb.badRequest("document is required");
        }
        return UploadReceipt(files["document"].size());
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app();
}
```

The later examples in this chapter use the same configuration.

For ordinary form tests, use `TestClient(app, {"cookieJar": true})` and
`client.cookie("geb_csrf")`; see [Testing](14-testing.md). The examples here
inspect the cookie explicitly to demonstrate the CSRF protocol. Extract only the
CSRF cookie's `name=value` pair from `Set-Cookie`. This helper handles both
string and list response headers; put it in `src/csrf_test_helpers.gb`:

<!-- doctest:file csrf_test_helpers.gb -->
```gb
export func cookiePair(any header, string name = "geb_csrf"): string {
    let entries = header instanceof list ? header as list<any> : [header];
    for (entry in entries) {
        string first = (entry as string).split(";")[0];
        if (first.startsWith(name + "=")) {
            return first;
        }
    }
    throw RuntimeError("CSRF cookie missing");
}
```

These tests keep the default `cookieJar: false`, so they send the cookie
and hidden-field value explicitly:

<!-- doctest:run -->
```gb
import csrf_test_helpers;
import encoding;
import gebweb;
import io;
import post_forms;

let client = gebweb.TestClient(post_forms.build());
let page = client.get("/posts");
string cookie = csrf_test_helpers.cookiePair(page.headers["Set-Cookie"]);
string token = cookie.substring("geb_csrf=".length());
io.println(page.status);
io.println(page.text().contains('name="_csrf" value="' + token + '"'));

let missing = client.post("/posts", {"title": "Notebook"});
io.println(missing.status);
io.println(missing.text());
let saved = client.request("POST", "/posts", "title=Notebook&_csrf=" + encoding.urlEncode(token), {
    "Content-Type": "application/x-www-form-urlencoded",
    "Cookie": cookie,
});
io.println(saved.status);
io.println(saved.json()["title"]);
```

```text
200
true
403
CSRF token invalid
200
Notebook
```

## Token flow and validation

1. A token is a JWT signed with `secret`. It carries a random nonce (`csrf`),
   a SHA-256 hash of the session id it was issued for (`sid`, empty when the
   visitor has no session or the app has no `useSession` store) and an expiry
   (`exp`, `ttlSeconds` after issue, two hours by default).
2. A wrapped route reads the cookie. When it is missing, badly signed, expired
   or bound to a different session id, the wrapper mints a new token for the
   current session. The token is available to that request as the
   view-context value `csrf`, and a successful wrapped response sets the new
   cookie.
3. For any method other than GET, HEAD, OPTIONS and TRACE, validation requires
   that existing cookie to be valid for the current session, and a submitted
   token that verifies, has not expired and carries the same nonce. Comparisons
   are constant-time.
4. A non-empty `X-CSRF-Token` header takes precedence. Otherwise validation
   reads `_csrf` from an URL-encoded or multipart form. A `_csrf` key in a JSON
   body is not a form token.

Missing or invalid tokens return a plain-text 403 with body `CSRF token invalid`
before the route handler runs. The early rejection does not issue the freshly
minted cookie, so start by loading a successful protected GET page rather than
expecting an initial failed POST to establish the token.

A valid cookie is reused on subsequent requests, not rotated on every GET.
Ordinary session saves (flash messages, form state) keep the session id, so the
token stays bound to it and a token already rendered into a page, in this tab or
another, stays valid. When a response sets the session cookie, the framework
re-issues the CSRF cookie for that id with the same nonce, which also keeps
rendered tokens working with a custom store that issues new ids.

Sign-in and sign-out change the session id (see [Flash messages](24-flash.md)).
They get a new nonce bound to the new id, and tokens rendered before them stop
working:

- sign-out is a response that deletes the session cookie;
- sign-in is any of these: a request with a method other than GET, HEAD and
  OPTIONS whose new session holds different data from the old one, ignoring
  flash messages and form state; a successful `useOidc` callback; or any request
  whose save Gebweb rotated because the signed-in identity changed (see
  [Session stores](24a-session-stores.md#rotation-when-the-signed-in-user-changes)).

Tokens issued before this binding existed carry no session hash or expiry and
are refused; a safe request replaces such a cookie, so users only need to load
a page again. Rotating the secret invalidates existing tokens the same way.

Over HTTPS (the request scheme the engine resolved, which honours
`trustedProxies`), the cookie is named `__Host-` plus `cookieName` and always
has `Secure`, `Path=/` and no `Domain`; browsers then refuse to let a sibling
subdomain or a plain-HTTP response set it. On plain HTTP, such as local
development, the plain `cookieName` is used. A `Domain` cookie option is
incompatible with the prefix, so with one set, HTTPS uses the plain name with
`Secure`.

The wrapper applies to controller/resource routes, not every arbitrary route
registered directly on a native router. `useCsrf` can be configured before or
after those framework routes are registered because they look up the active
configuration at request time. Configure it before accepting traffic.

## JSON requests and JavaScript

A JSON request sends the token in a header, together with its cookie. A header
with a wrong value is rejected even when the cookie is valid:

<!-- doctest:run -->
```gb
import csrf_test_helpers;
import gebweb;
import io;
import post_forms;

let client = gebweb.TestClient(post_forms.build());
let page = client.get("/posts");
string cookie = csrf_test_helpers.cookiePair(page.headers["Set-Cookie"]);
string token = cookie.substring("geb_csrf=".length());
let valid = client.request("POST", "/posts", {"title": "JSON post"}, {
    "Cookie": cookie,
    "X-CSRF-Token": token,
});
let wrong = client.request("POST", "/posts", {"title": "Wrong token"}, {
    "Cookie": cookie,
    "X-CSRF-Token": "wrong",
});
let noCookie = client.request("POST", "/posts", {"title": "Missing cookie"}, {
    "X-CSRF-Token": token,
});
io.println(valid.status);
io.println(wrong.status);
io.println(noCookie.status);
```

```text
200
403
403
```

The cookie defaults to HttpOnly, so JavaScript should obtain the token from the
rendered page, not `document.cookie`. For example, on a page using the form
above, same-origin code can read its hidden field:

```html
<script nonce="{{ cspNonce }}">
document.querySelector("form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    const token = form.querySelector('input[name="_csrf"]').value;
    try {
        const response = await fetch("/posts", {
            method: "POST",
            credentials: "same-origin",
            headers: {
                "Content-Type": "application/json",
                "X-CSRF-Token": token
            },
            body: JSON.stringify({title: form.elements.namedItem("title").value})
        });
        if (!response.ok) {
            throw new Error(`Publish failed: ${response.status}`);
        }
        const saved = await response.json();
        console.log(saved.title);
    } catch (error) {
        console.error(error);
    }
});
</script>
```

Keep the token out of URLs and logs. The cookie and submitted value must both
reach the same application; changing cookie domains, HTTPS settings or fetch
credentials can prevent that round trip. A browser integration test is still
needed for those deployment settings. TestClient's optional native jar applies
cookie scope, expiry and Secure rules; it does not simulate browser JavaScript,
fetch credentials or cross-site SameSite decisions.

## Multipart upload forms

Use the same hidden `_csrf` field in a form with
`enctype="multipart/form-data"`. It is read alongside the file parts; it does
not have to be moved into a query parameter or exempted from protection.

This example submits the upload route from `post_forms` with binary content:

<!-- doctest:run -->
```gb
import bytes;
import csrf_test_helpers;
import gebweb;
import io;
import post_forms;

let client = gebweb.TestClient(post_forms.build());
string cookie = csrf_test_helpers.cookiePair(client.get("/posts").headers["Set-Cookie"]);
string token = cookie.substring("geb_csrf=".length());
let filePart = {
    "filename": "sample.bin",
    "contentType": "application/octet-stream",
    "content": bytes.fromHex("00ff01"),
};
let missing = client.multipart("/posts/upload", {"document": filePart}, {"Cookie": cookie});
let valid = client.multipart("/posts/upload", {"document": filePart, "_csrf": token}, {
    "Cookie": cookie,
});
io.println(missing.status);
io.println(valid.status);
io.println(valid.json()["size"]);
```

```text
403
200
3
```

CSRF acceptance does not validate the file's content. Apply upload size, format,
authorization and storage-name checks separately; see [File storage](21-storage.md).

## Exempt routes

Place `@CsrfExempt` on a method to exempt that route, or on a controller class
to exempt its routes. Generated `@ApiResource` routes honor the decorator on
the resource class.

Exemption does not authenticate the caller. This small callback example uses a
separate shared-token check; a real provider integration must verify its own
signature or authentication protocol:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import secrets;

@CsrfExempt
@Controller("/callback")
class CallbackController {
    @Post("")
    func accept(@Header("X-Callback-Token") ?string token): dict<string, bool> {
        if (!secrets.constantTimeEqual(token ?? "", "example-callback-token")) {
            throw gebweb.unauthorized("callback token required");
        }
        return {"accepted": true};
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.post("/callback", null).status);
io.println(
    client.request("POST", "/callback", null, {"X-Callback-Token": "example-callback-token"}).status
);
```

```text
401
200
```

Use narrow exemptions for routes protected by an appropriate independent
mechanism. Do not exempt a browser session-authenticated route merely because it
accepts JSON. Exempt routes bypass token handling, so they do not themselves
seed a CSRF cookie for another protected form.

## Configuration

| Option | Default | Effect |
|--------|---------|--------|
| `secret` | Required | JWT signing secret of at least 32 characters, with at least 8 different characters, shared by app instances validating the same cookies. A shorter or more repetitive secret raises `ValueError`. |
| `cookieName` | `"geb_csrf"` | Cookie used for issuance and validation (with the `__Host-` prefix over HTTPS); the form/header names stay unchanged. |
| `cookieOptions` | `{}` | Cookie attributes listed below, with exact case-sensitive keys. |
| `ttlSeconds` | `7200` | Token lifetime in seconds; must be positive. |

| Cookie option | Default | Effect |
|---------------|---------|--------|
| `SameSite` | `"Lax"` | Attribute written to the cookie, such as `Lax`, `Strict` or `None`. |
| `Secure` | `true` over HTTPS, else `false` | Set it to `true` to send `Secure` on plain HTTP too (behind a proxy the app does not trust). |
| `HttpOnly` | `true` | Keep the cookie inaccessible through JavaScript. |
| `MaxAge` | Omitted | Retention in seconds; omitted produces a session cookie. |
| `Domain` | Omitted | Cookie domain; omitted leaves a host-only cookie. |

The cookie path is always `/`; `Path` is not a configurable attribute here.
The options are the keys of the `csrf` section (`cookieOptions` keeps its
case-sensitive keys). This one also forces `Secure` for a deployment whose TLS
ends at a proxy the app does not trust:

```yaml
csrf:
  secret: "%env(CSRF_SECRET)%"
  cookieName: app_csrf
  cookieOptions:
    SameSite: Lax
    Secure: true
    HttpOnly: true
  ttlSeconds: 3600
```

`%env(CSRF_SECRET)%` without a fallback fails startup when the variable is
missing.

Changing `cookieName` does not rename `_csrf` or `X-CSRF-Token`. Keep the signing
secret separate from other token protocols. Avoid widening the cookie domain
across hosts that do not share the same trust boundary.

CSRF tokens complement authentication, authorization and XSS prevention; they do
not replace them. SameSite cookies are an additional browser defense, not a
reason to remove checks from cookie-authenticated writes. For the wider threat
model and alternative token designs, see the
[OWASP CSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html).

In code, `gebweb.useCsrf(app, opts)` takes the same options and replaces the
section; `gebweb doctor` reports the section it overrides. See
[Feature sections](29b-configuration-sections.md#feature-sections).

## OpenAPI and SwaggerUI

When CSRF is enabled, the SwaggerUI page at `/docs` issues the CSRF cookie and
embeds an interceptor that sends `X-CSRF-Token` for "Try it out" requests.
A docs guard that rejects access does not issue that cookie. Protecting the docs
and choosing which routes are exempt remain separate decisions; see
[OpenAPI](13-openapi.md).

## Reference

| Surface | Contract |
|---------|----------|
| `csrf` section | Configure token handling for wrapped framework routes. |
| `gebweb.useCsrf(app, opts)` | The `csrf` section in code; return the app. |
| `{{ csrf }}` | Current request token in view context. |
| `_csrf` | Submitted hidden field for URL-encoded or multipart forms. |
| `X-CSRF-Token` | Submitted header for JSON/Ajax or other writes. |
| `@CsrfExempt` | Exempt one handler, a controller or a resource class. |

Related chapters: [Views and templates](04a-views.md),
[Testing](14-testing.md), [File storage](21-storage.md),
[Forms](25-forms.md), [Security](27-security.md),
[Authentication](40-authentication.md), and [OpenAPI](13-openapi.md).
