# Form redirects

<!-- doctest:strict -->
<!-- docsite:split-from 25-forms.md -->

A handler that takes an input class directly, such as `ContactInput body`, runs
only for valid input. When a browser posts something else, Gebweb sends the
visitor back to the form without calling the handler: it saves the
submitted fields and the errors in the session, redirects back with a 303, and
gives both to the template. The same route still answers JSON clients with a 422
Problem Details response, without that session write.

To write the form by hand, or to keep a handler that is only called with valid
input, use this page. To have the handler decide what an invalid form does and
the framework draw the fields, take a `gebweb.Form<ContactInput>` instead; see
[Forms](25-forms.md).

| You want to | See |
|---|---|
| Build a form that redisplays input and errors | [A complete form round trip](#a-complete-form-round-trip) |
| Know who gets a redirect and who gets a 422 | [Validation and response selection](#validation-and-response-selection) |
| Show old values in the template | [Old input, errors and templates](#old-input-errors-and-templates) |
| Report a rule your handler checks | [Business-rule errors and flash composition](#business-rule-errors-and-flash-composition) |
| Accept files | [Multipart forms](#multipart-forms) |
| Save input and errors yourself | [Manual helpers and scope](#manual-helpers-and-scope) |
| Write the validation rules | [Validation](05-validation.md) |

## A complete form round trip

Put this template in `templates/contact.html`. Values are HTML-escaped; keep
that escaping when rendering submitted input:

<!-- doctest:file templates/contact.html -->
```html
{% for message in flashes.success %}<p class="success">{{ message }}</p>{% endfor %}
{% for message in flashes.error %}<p class="error">{{ message }}</p>{% endfor %}
<form method="post" action="/contact">
    <label>Name <input name="name" value="{{ old.name | default('') }}"></label>
    {% if errors.name %}<p class="error">{{ errors.name | first }}</p>{% endif %}
    <label>Email <input name="email" type="email" value="{{ old.email | default('') }}"></label>
    {% if errors.email %}<p class="error">{{ errors.email | first }}</p>{% endif %}
    <input type="hidden" name="_csrf" value="{{ csrf }}">
    <button>Submit</button>
</form>
```

Old input and errors need a session store, and the form a CSRF token. Turn on
views, a file session store and CSRF protection in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
session:
  driver: file
  directory: var/sessions
  ttl: 3600
csrf:
  secret: "%env(CSRF_SECRET)%"
```

`CSRF_SECRET` comes from the environment. For these examples a `.env` file
supplies a placeholder; a deployment sets a real value instead:

<!-- doctest:file .env -->
```text
CSRF_SECRET=example-only-contact-csrf-secret
```

The application acknowledges a valid submission. Its reserved-address branch
will demonstrate an explicit business-rule error later. Put it in
`src/contact_app.gb`:

<!-- doctest:file contact_app.gb -->
```gb
import gebweb;
import gebweb.app as appmod;
import gebweb.forms as forms;

class ContactInput {
    @Assert.notBlank
    string name;
    @Assert.email
    string email;
}

@Controller("/contact")
class ContactController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func ContactController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Get("")
    func page(gebweb.Request request): gebweb.Response {
        return this.view(request, "contact.html", {});
    }

    @Post("")
    func submit(gebweb.Request request, ContactInput body): dict<string, any> {
        if (body.email == "reserved@example.test") {
            let sessions = appmod.session(this.app);
            let response = this.redirect("/contact", 303).toDict();
            response = forms.preserveInput(sessions, response, request.toDict());
            response = forms.withErrors(sessions, response, request.toDict(), {
                "email": ["This address is reserved."],
            });
            return this.flash(request, response, "error", "Please choose another address.");
        }
        return this.redirectWithFlash(request, "/contact", "success", "Thanks, " + body.name + "!");
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app();
}
```

In deployment, use an application-owned persistent session directory and set
a real `CSRF_SECRET`; the value in `.env` above is only for these tests. See
[Session stores](24a-session-stores.md#choosing-the-store-in-configuration) for
the session cookie policy and [CSRF](23-csrf.md) for token configuration.

Enable `TestClient`'s browser cookie jar for form tests. It carries CSRF and
session cookies, including updates and deletion, across requests. Redirects
stay explicit here so each response can be inspected; set `followRedirects`
when a test only needs the final page. See [Testing](14-testing.md).

Submitted values are kept only for a visitor who already has a session (with
data in it), such as a signed-in user, so an anonymous request cannot make the
server store an arbitrary body. The test stands in for a sign-in by saving a
session through the app's store (`gebweb.sessionStore(app)`), then loads the
form to obtain its CSRF cookie, submits invalid data and follows the redirect
with the updated cookies:

<!-- doctest:run -->
```gb
import contact_app;
import encoding;
import gebweb;
import io;

let app = contact_app.build();
let client = gebweb.TestClient(app, {"cookieJar": true});
let signedIn = gebweb.sessionStore(app).save({}, {"user": "mara"}, {});
client.cookieJar().receiveCookies("http://localhost/", signedIn["headers"] as dict<string, any>);
client.get("/contact");
let failed = client.request(
    "POST",
    "/contact",
    "name=Mara+Smith&email=invalid-email&_csrf=" + encoding.urlEncode((client.cookie("geb_csrf") as string)),
    {
        "Accept": "text/html",
        "Content-Type": "application/x-www-form-urlencoded",
        "Referer": "/contact",
    }
);
io.println(failed.status);
io.println(failed.headers["Location"]);
let first = client.get("/contact");
io.println(first.text().contains('value="Mara Smith"'));
io.println(first.text().contains('value="invalid-email"'));
io.println(first.text().contains("must be a valid email"));
let second = client.get("/contact");
io.println(second.text().contains("Mara Smith"));
io.println(second.text().contains("must be a valid email"));
```

```text
303
/contact
true
true
true
false
false
```

The handler did not run for that invalid DTO: validation failed before invocation.
The redirect saved input and errors together, and the request-aware view read
and consumed them. A browser's own input validation can improve feedback, but
the server still validates requests from clients that bypass it.

A visitor without a session still gets the redirect and the error messages,
but not the typed values:

<!-- doctest:run -->
```gb
import contact_app;
import encoding;
import gebweb;
import io;

let client = gebweb.TestClient(contact_app.build(), {"cookieJar": true});
client.get("/contact");
let failed = client.request(
    "POST",
    "/contact",
    "name=Mara+Smith&email=invalid-email&_csrf=" + encoding.urlEncode((client.cookie("geb_csrf") as string)),
    {
        "Accept": "text/html",
        "Content-Type": "application/x-www-form-urlencoded",
    }
);
let page = client.get("/contact");
io.println(failed.status);
io.println(page.text().contains('value="Mara Smith"'));
io.println(page.text().contains("must be a valid email"));
```

```text
303
false
true
```

## Validation and response selection

The redirect covers failed rules and, for a form post, values of the wrong type,
such as `abc` for an `int` field: the field gets an error like any other. A
client that is not a browser gets a 400 for a wrong type and a 422 for a failed
rule. A malformed JSON body stays a 400 and a CSRF rejection a 403.

| Request / configuration | Validation response |
|-------------------------|---------------------|
| HTML preferred, session configured, visitor has a session | 303 with input and errors saved in session. |
| HTML preferred, session configured, no session yet | 303 with only the errors saved; a session is started for them. |
| HTML preferred, no session configured | Normal 422 Problem Details. |
| JSON preferred, no Accept header or no HTML media type | Normal 422 Problem Details; no automatic form-state save. |

When the request body is JSON that is malformed or over `maxBodyValues`, the
redirect saves only the errors and clears any earlier old input.

The current Accept check searches for the literal `text/html` and
`application/json` strings. HTML wins when it appears before JSON, or when HTML
is present and JSON is absent. It does not evaluate quality weights (`q=`) as a
full HTTP negotiation algorithm. Set the intended type explicitly:

| Accept value | Selection |
|--------------|-----------|
| `text/html` | HTML redirect, with a configured session. |
| `application/json` | JSON 422. |
| `text/html, application/json` | HTML first. |
| `application/json, text/html` | JSON first. |
| Missing or `*/*` | JSON 422. |

The redirect goes to the path and query of `Referer` when it is a local path or
has the request's own scheme, host and port (behind a proxy, the forwarded
values from a trusted proxy). Any other `Referer`, including `//host` and
`/\host` forms, is ignored, as is a missing one; the redirect then goes to the
submitted request path, with `/` as a final fallback. `Location` is therefore
always a local path. The fallback path needs a GET route that can render the
form.

## JSON callers

Even on the same protected endpoint, a JSON caller requests a 422 response by
setting `Accept: application/json`. It still needs the CSRF header and cookie
because this app enabled CSRF:

<!-- doctest:run -->
```gb
import contact_app;
import gebweb;
import io;

let client = gebweb.TestClient(contact_app.build(), {"cookieJar": true});
client.get("/contact");
let response = client.request("POST", "/contact", {"name": "", "email": "invalid-email"}, {
    "Accept": "application/json",
    "X-CSRF-Token": (client.cookie("geb_csrf") as string),
});
io.println(response.status);
io.println(response.json().contains("errors"));
io.println(response.headers.contains("Set-Cookie"));
```

```text
422
true
false
```

That last result means this validation response did not save form state. It is
not a general promise that all middleware or authentication code avoids cookies.
The request's Content-Type determines body decoding; Accept chooses this
validation response. JSON object bodies can also be preserved when an HTML
response is selected.

## Old input, errors and templates

| View context | Type / meaning |
|--------------|----------------|
| `old` | `dict<string, any>` of submitted fields. |
| `errors` | `dict<string, list<string>>` grouped by field name. |
| `flashes` | Separate categorized notices; see [Flash messages](24-flash.md). |
| `csrf` | Current token when CSRF is configured. |

Supported old-input sources are a request form dictionary, decoded URL-encoded
fields, JSON objects and multipart text fields. Preserved input is the submitted
representation, not a copy of the successfully converted DTO: for example,
`"12"` from a text field can remain a string in `old`.

Preservation, automatic or through `forms.preserveInput`, never stores a field
whose name contains `password`, `passwd`, `secret`, `token`, `csrf`, `cvv` or
`cvc`, or is `pin` / ends in `_pin`, in a nested class or a row too. For a body
bound to an input class, it also leaves out fields that are secret by the name
they have in the class or by `@Field(widget: "password")`. It drops any field over 1 KiB and stops
adding fields once the copy reaches 8 KiB of JSON, so a large or hostile body
does not become a large session record. `forms.oldInputFields(fields)` applies
the same rules to the names alone. Render only the fields intended for redisplay.

Request-aware `this.view(request, ...)`, `gebweb.htmlView` or the request form
of `gebweb.view` runs the injectors. The session response middleware then clears
both maps. Keep the newest session cookie for the next request. A JSON response
or a render without a request does not perform that automatic flow.

A render can consume state even if its template omits the corresponding inputs.
Explicit `old`/`errors` context values override their injectors. This is one-shot
state for a normal redirect flow, not a guarantee that concurrent requests or
replayed old cookies cannot see the same state.

## Business-rule errors and flash composition

A business rule evaluated inside a handler runs only after body binding and
validation pass. The reserved-address branch in `ContactController` explicitly
chooses a redirect, preserves input, adds a field error and appends a banner.
Those helpers compose through the latest session snapshot in the response.

<!-- doctest:run -->
```gb
import contact_app;
import gebweb;
import io;

let client = gebweb.TestClient(contact_app.build(), {"cookieJar": true});
client.get("/contact");
let redirect = client.request(
    "POST",
    "/contact",
    {"name": "Mara", "email": "reserved@example.test"},
    {
        "Accept": "text/html",
        "X-CSRF-Token": (client.cookie("geb_csrf") as string),
    }
);
let page = client.get("/contact");
io.println(redirect.status);
io.println(page.text().contains('value="Mara"'));
io.println(page.text().contains("This address is reserved."));
io.println(page.text().contains("Please choose another address."));
let again = client.get("/contact");
io.println(again.text().contains("This address is reserved."));
io.println(again.text().contains("Please choose another address."));
```

```text
303
true
true
true
false
false
```

This manual branch does not automatically select a JSON response just because
a caller sends an API Accept header. Implement the intended business-error
response for each client explicitly; automatic negotiation above concerns
validation exceptions.

## Multipart forms

Use `enctype="multipart/form-data"` for file inputs and include the same hidden
CSRF field. DTO text fields bind and validate beside the upload map. On an HTML
validation failure, their text values and errors survive the redirect, while
file parts are excluded from old-input state.

This exercises the same endpoint's DTO with a multipart body for a signed-in
visitor, including a file that should never be stored in its form-state snapshot:

<!-- doctest:run -->
```gb
import bytes;
import contact_app;
import gebweb;
import io;

let app = contact_app.build();
let client = gebweb.TestClient(app, {"cookieJar": true});
let signedIn = gebweb.sessionStore(app).save({}, {"user": "upload"}, {});
client.cookieJar().receiveCookies("http://localhost/", signedIn["headers"] as dict<string, any>);
client.get("/contact");
let redirect = client.multipart(
    "/contact",
    {
        "name": "Upload User",
        "email": "invalid-email",
        "_csrf": (client.cookie("geb_csrf") as string),
        "document": {"filename": "sample.bin", "content": bytes.fromHex("00ff01")},
    },
    {"Accept": "text/html", "Referer": "/contact"}
);
let page = client.get("/contact");
io.println(redirect.status);
io.println(page.text().contains('value="Upload User"'));
io.println(page.text().contains("must be a valid email"));
```

```text
303
true
true
```

The handler here does not consume the file map; see [File storage](21-storage.md)
for a typed upload handler. A browser file selection is not restored from the
session: ask the user to select the file again after a failed submission. Text
rehydration is not temporary file persistence or an upload workflow manager.

## Manual helpers and scope

Import `gebweb.forms as forms` and pass raw request/response dictionaries. With
rich objects, use `request.toDict()` and `response.toDict()` at this boundary.

| Helper | Contract |
|--------|----------|
| `forms.preserveInput(store, response, request, options?)` | Save the filtered extracted fields as old input; return the updated response. A JSON body that is malformed or over `maxBodyValues` throws a 400 `BadRequestError`. |
| `forms.withErrors(store, response, request, fieldErrors, options?)` | Save a `dict<string, list<string>>` error map; return the updated response. |
| `forms.currentOldInput(store, request)` | Read saved input without consuming it. |
| `forms.currentErrors(store, request)` | Read saved field errors without consuming them. |
| `forms.consume(store, response, request, options?)` | Remove both maps while preserving other outgoing session data. |
| `forms.oldInputFields(fields)` | The fields that preservation would keep. |
| `forms.sessionCookieOptions(request, overrides?)` | HttpOnly, SameSite=Lax and, over HTTPS, Secure, then `overrides`. |

`options` are session cookie overrides. Each helper writes the session cookie
with `forms.sessionCookieOptions(request, options)` and passes the request to
the store, so the store overwrites the request's session record and keeps its
id; parallel requests with the same cookie keep the session. Only sign-in and
sign-out change the id (see [Flash messages](24-flash.md)).

The configured session store supplies persistence, expiry and cookie behavior.
Set up sessions (the `session` section or `useSession`) before accepting
requests; the route adapter reads the active store when a validation failure
occurs. `useSessionAuth` also installs these view-state hooks; composed session
authentication still needs a session store when using form/flash views.

Old input lasts for one page view. For a form over several pages, use
[multi-step forms](25b-multi-step-forms.md).

## Reference

| Surface | Purpose |
|---------|---------|
| Typed body DTO + `@Assert.*` | Server-side binding and validation. |
| `session` section, `gebweb.useSession(app, store)` | Enable session-backed old input/errors and their view injectors. |
| `old`, `errors` | One-shot context for a request-aware view render. |
| `gebweb.forms` helpers | Explicit preservation, error assignment and consumption. |
| `Controller.redirectWithFlash` | Success or business-error notice through a redirect. |

Related chapters: [Forms](25-forms.md), [Parameter binding](03-parameter-binding.md),
[Views and templates](04a-views.md), [Validation](05-validation.md),
[Testing](14-testing.md), [File storage](21-storage.md), [CSRF](23-csrf.md),
[Flash messages](24-flash.md), and [Authentication](40-authentication.md).
