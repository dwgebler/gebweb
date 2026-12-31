# Views and templates

<!-- doctest:strict -->

Gebweb renders HTML from Twig-style templates: `{{ }}` prints a value,
`{% %}` runs a tag such as `if`, `for`, `extends` or `include`, and `{# #}` is
a comment. Values are HTML-escaped unless you say otherwise. A controller
renders a page with `this.view(request, name, context)`, which also adds the
per-request values every page needs, such as the CSRF token and flash
messages.

| You want to | See |
|---|---|
| Render your first page | [A page with a layout](#a-page-with-a-layout) |
| Look up the template syntax | [Template syntax](#template-syntax) |
| Print HTML or JSON safely | [Escaping](#escaping) |
| Format a value, or add your own filter | [Filters](#filters) |
| Give every page the same value | [Values for every template](#values-for-every-template) |
| Render outside a controller, such as an email | [Rendering functions](#rendering-functions) |
| Answer htmx requests with fragments | [HTMX](#htmx) |
| Find broken templates at startup | [Compilation, caching and reloading](#compilation-caching-and-reloading) |

## A page with a layout

A typical app has one layout and a template per page. These two templates sit
in the `templates/` directory of the project:

<!-- doctest:file templates/layout.html -->
```html
<!doctype html>
<html>
<head><title>{% block title %}Library{% endblock %}</title></head>
<body>
{% block content %}{% endblock %}
</body>
</html>
```

<!-- doctest:file templates/books/index.html -->
```html
{% extends "layout.html" %}
{% block title %}Books ({{ books | length }}){% endblock %}
{% block content %}
<h1>Books</h1>
{% if books is empty %}
<p>No books yet.</p>
{% endif %}
{% for book in books %}
<p>{{ loop.index }}. {{ book.title }}{% if book.year < 1900 %} (classic){% endif %}</p>
{% endfor %}
{% endblock %}
```

A `views` section in `config/services.yaml` attaches the template engine when
the app starts:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
```

The controller passes the data, and the request so the framework can add
its per-request values:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Book {
    string title;
    int year;

    func Book(string title, int year) {
        this.title = title;
        this.year = year;
    }
}

@Controller("/books")
class BookPages extends gebweb.Controller {
    @Get("")
    func index(gebweb.Request request): gebweb.Response {
        let books = [Book("Emma", 1815), Book("Dune", 1965)];
        return this.view(request, "books/index.html", {"books": books});
    }
}

let app = gebweb.app();
let page = gebweb.TestClient(app).get("/books");
io.println(page.headers["Content-Type"]);
io.println(page.text().trim());
```

Output:

```text
text/html; charset=utf-8
<!doctype html>
<html>
<head><title>Books (2)</title></head>
<body>

<h1>Books</h1>


<p>1. Emma (classic)</p>

<p>2. Dune</p>


</body>
</html>
```

The `dir` is relative to the working directory, so start the app from the
project root. A child template's blocks replace the layout's blocks of the
same name, and blocks it leaves out keep the layout's content.

The section stays in place for the rest of this chapter. `gebweb.view`,
`viewsFilter` and `preloadViews` apply it on first use, so the later examples
render without starting the app.

## Template syntax

| Construct | Form |
|-----------|------|
| Print a value | `{{ user.name }}` (dots read dict keys and object fields) |
| Apply filters | `{{ user.bio \| default("") \| trim }}` |
| Comment | `{# not rendered #}` |
| Condition | `{% if x %} ... {% elseif y %} ... {% else %} ... {% endif %}` |
| Loop | `{% for item in items %} ... {% endfor %}`; test `items is empty` for the empty case |
| Loop state | `{{ loop.index }}` (from 1), `{{ loop.first }}`, `{{ loop.last }}` |
| Variable | `{% set total = items \| length %}` |
| Include | `{% include "partials/nav.html" %}` |
| Inheritance | `{% extends "layout.html" %}` with `{% block name %} ... {% endblock %}` |
| Inline condition | `{{ verbose ? long : short }}` |
| List literal | `{% for size in ['s', 'm', 'l'] %}` |
| Tests | `{% if name is defined %}`, `{% if x is not null %}`, `{% if items is empty %}` |
| Literal text | `{% raw %} {{ not interpreted }} {% endraw %}` |

A name missing from the context prints as an empty string. The context you
pass is never changed. Loop variables and a `set` inside a loop last for one
iteration; a `set` outside a loop is visible to everything after it.
Includes and blocks see the variables in scope where they appear.

## Escaping

Every printed value is HTML-escaped, so stored text can never become markup.
Two filters change that:

- **`raw` (or `safe`)** prints a value as it is. Use it when the value is HTML
  you produced and trust.
- **`json`** writes a value as JSON for a script. It writes `<`, `>`, `&`, `'`,
  U+2028, U+2029 and the double quotes inside strings as `\u` escapes, so the
  data cannot end the `<script>` element. Its output is not escaped again.

In an HTML attribute, write `data-config="{{ config | json | e }}"`. JSON needs
its structural quotes, so a bare `{{ value | json }}` inside an attribute lets a
string value add attributes of its own. `e` (`escape`) turns every quote into
`&#34;`, which the browser decodes back to the JSON text. For example:

<!-- doctest:file templates/comment.html -->
```html
<p>{{ comment.text }}</p>
<div>{{ comment.html | raw }}</div>
<script>const comment = {{ comment | json }};</script>
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([]);
let comment = {"text": "<b>hi</b>", "html": "<em>trusted</em>"};
io.println(gebweb.view(app, "comment.html", {"comment": comment}).trim());
```

Output:

```text
<p>&lt;b&gt;hi&lt;/b&gt;</p>
<div><em>trusted</em></div>
<script>const comment = {"text":"\u003cb\u003ehi\u003c/b\u003e","html":"\u003cem\u003etrusted\u003c/em\u003e"};</script>
```

Use `raw` only for HTML your application generated, such as rendered
Markdown that was sanitised on the way in, never for text a user typed.

In a response, the default Content-Security-Policy runs an inline script only
when it carries `nonce="{{ cspNonce }}"`; see [Security](27-security.md#defaults).

## Filters

| Filter | Arguments | Result |
|--------|-----------|--------|
| `escape`, `e` | | HTML-escaped text, not escaped again (the default for printed values) |
| `raw`, `safe` | | the value, marked as trusted HTML |
| `upper`, `lower` | | upper- or lower-case text |
| `capitalize` | | first letter upper case, the rest lower |
| `title` | | each word capitalised |
| `trim` | | text without surrounding whitespace |
| `length` | | length of a string, list or dict; 0 for null |
| `default` | `fallback` | `fallback` when the value is null or an empty string |
| `json` | | the value as script-safe JSON, marked as trusted |
| `date` | `format` | a Unix time or RFC 3339 string formatted with `datetime.format` |
| `replace` | `from`, `to` | text with every `from` replaced |
| `join` | `separator` | list items joined into text |
| `split` | `separator` | text split into a list |
| `first`, `last` | | first or last element or character; null when empty |
| `abs` | | absolute value |
| `round` | | number rounded half away from zero |

Register your own with `gebweb.viewsFilter(app, name, fn)`. The function
receives the value and then up to three arguments from the template. Its
result is escaped like any other value; when it returns HTML you trust, chain
`| raw` after it in the template.

<!-- doctest:file templates/price.html -->
```html
{{ price | money("EUR") }} {{ price | money("GBP", 0) }}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([]);
gebweb.viewsFilter(app, "money", func(any value, any currency, any places = 2): any {
    return "${currency} ${(value as decimal).format(places as int)}";
});
io.println(gebweb.view(app, "price.html", {"price": 1234.5}).trim());
```

Output:

```text
EUR 1234.50 GBP 1235
```

Registering a filter under a built-in name replaces the built-in filter.

## Values for every template

Some values belong in every page: the signed-in user, the site name, the
current locale. Register a context injector once and every render that has the
request gets the value. The injector receives the request:

<!-- doctest:file templates/greeting.html -->
```html
{{ siteName }}: {% if visitor %}signed in as {{ visitor }}{% else %}guest{% endif %}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/")
class HomePage extends gebweb.Controller {
    @Get("")
    func home(gebweb.Request request): gebweb.Response {
        return this.view(request, "greeting.html", {});
    }
}

let app = gebweb.app();

func siteName(gebweb.Request request): any {
    return "Library";
}

func visitor(gebweb.Request request): any {
    return request.header("X-Visitor");
}

gebweb.registerViewContext(app, "siteName", siteName);
gebweb.registerViewContext(app, "visitor", visitor);
let client = gebweb.TestClient(app);
io.println(client.get("/").text().trim());
io.println(client.request("GET", "/", null, {"X-Visitor": "ada"}).text().trim());
```

Output:

```text
Library: guest
Library: signed in as ada
```

A key passed in the context wins over an injector of the same name. The
framework registers injectors itself when you turn features on: `csrf` with the
`csrf` section, `flashes` with sessions, `errors` and `old` for
[form rehydration](25c-form-redirects.md), `cspNonce` with
[security headers](27-security.md), and `asset` with the
[asset pipeline](26-assets.md). Injectors run only when the render has the
request, which is why handlers pass it to `this.view`.

## Context helpers

A function in the view context can be called from a template as
`helper(value)`, including inside loops, includes and layouts. The
request-bound [`t(key, args)` translation helper](30-i18n.md) works this way.
Returned strings are HTML-escaped as usual unless the helper explicitly returns
a safe value.

`safe(...)` is reserved. A call whose name is a filter, built in or registered
with `addFilter`, always runs the filter, so a context value named `upper` or
`date` cannot replace it; pick a helper name that is not a filter. Other call
names use the function in the context. Pipe filters such as `value | upper`
always use the registered filter.

## Rendering functions

| Function | Returns | Use |
|----------|---------|-----|
| `this.view(request, name, ctx = {}, status = null)` | response | A page from a controller. The status is 422 when the page shows a [form](25-forms.md) with errors and 200 otherwise, unless you give one. |
| `this.partial(request, name, ctx = {}, oob = [])` | response | A fragment with `Vary: HX-Request`; see [HTMX](#htmx). |
| `gebweb.htmlView(app, request, name, ctx = {}, status = null, headers = null)` | response dict | A page outside a controller, with the same status. |
| `gebweb.view(app, name, ctx = {}, request = null)` | `string` | Rendered text, such as an email body; pass the request to run injectors. |

## HTMX

An htmx request carries `HX-*` headers that describe what the browser is
doing. One route can answer both a full page load and an htmx swap by checking
`request.isHtmx()` and returning `this.partial(...)` for the swap. These
templates render one book row and a counter that is swapped out of band:

<!-- doctest:file templates/books/row.html -->
```html
<li id="book-{{ book.id }}">{{ book.title }}</li>
```

<!-- doctest:file templates/books/count.html -->
```html
<span id="book-count" hx-swap-oob="true">{{ total }} books</span>
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Row {
    int id;
    string title;

    func Row(int id, string title) {
        this.id = id;
        this.title = title;
    }
}

@Controller("/shelf")
class ShelfPages extends gebweb.Controller {
    @Post("")
    func add(gebweb.Request request): any {
        let row = Row(3, "Dune");
        if (!request.isHtmx()) {
            return this.redirect("/shelf", 303);
        }
        let response = this.partial(request, "books/row.html", {"book": row, "total": 3}, oob: [
            "books/count.html",
        ]);
        return this.htmxTrigger(response, "bookAdded", {"id": row.id});
    }
}

let app = gebweb.app();
let client = gebweb.TestClient(app);
let swap = client.request("POST", "/shelf", "", {"HX-Request": "true"});
io.println(swap.text().trim());
io.println("HX-Trigger: ${swap.header("HX-Trigger")}");
io.println("Vary: ${swap.header("Vary")}");
let plain = client.post("/shelf", "");
io.println("${plain.status} Vary: ${plain.header("Vary")}");
```

Output:

```text
<li id="book-3">Dune</li>
<span id="book-count" hx-swap-oob="true">3 books</span>
HX-Trigger: {"bookAdded":{"id":3}}
Vary: HX-Request
303 Vary: HX-Request
```

### Request predicates

| Method on `gebweb.Request` | Header | Returns |
|----------------------------|--------|---------|
| `isHtmx()` | `HX-Request` | `true` when the value is `true`. |
| `isBoosted()` | `HX-Boosted` | `true` for an `hx-boost` link or form. |
| `isHistoryRestore()` | `HX-History-Restore-Request` | `true` when htmx asks for the full page after a history cache miss. |
| `htmxTarget()` | `HX-Target` | The target element id, or null. |
| `htmxTrigger()` | `HX-Trigger` | The triggering element id, or null. |
| `htmxTriggerName()` | `HX-Trigger-Name` | The triggering element name, or null. |
| `htmxCurrentUrl()` | `HX-Current-URL` | The browser URL, or null. |

A response whose content depends on these headers must say so, or a shared
cache may serve the fragment to a full page load. Each predicate records the
header it read, and the route adds every recorded header to the response's
`Vary` header, keeping any values already there. Plain `request.header(...)`
reads are not tracked. `this.partial` always sends `Vary: HX-Request`. The
response cache keys only on the headers listed in `@Cache(vary: [...])`, so a
cached route that branches on htmx lists them: `@Cache(ttl: 60, vary:
["HX-Request"])`.

### Out-of-band swaps

`this.partial(request, name, ctx = {}, oob = [])` appends one rendered
template per `oob` entry after the main fragment. An entry is a template name,
rendered with the same context, or a dict `{"template": name, "context":
{...}}` whose context is merged over the main one. Each out-of-band template
carries its own `hx-swap-oob` attribute and element id. Any other entry is a
`ValueError`.

### Response headers

Each helper takes a response and returns the same kind with the header set:
an `http.Response` from the controller builders, a response dict from
`gebweb.html` or `gebweb.htmlView`, or null for an empty 200 response. The
helpers are methods on `gebweb.Controller` and facade functions with the same
names, such as `gebweb.htmxRedirect(null, "/login")`.

| Helper | Header | Value |
|--------|--------|-------|
| `htmxTrigger(response, event, detail = null)` | `HX-Trigger` | Adds `event`; see below. |
| `htmxTriggerAfterSettle(response, event, detail = null)` | `HX-Trigger-After-Settle` | As `htmxTrigger`. |
| `htmxTriggerAfterSwap(response, event, detail = null)` | `HX-Trigger-After-Swap` | As `htmxTrigger`. |
| `htmxRedirect(response, url)` | `HX-Redirect` | A full page redirect to `url` as given; check a URL taken from the request is a local path first, or it is an open redirect. |
| `htmxLocation(response, target)` | `HX-Location` | A path, or a dict with `path` and other htmx keys such as `target`; a dict without `path` is a `ValueError`. |
| `htmxRefresh(response)` | `HX-Refresh` | `true`: reload the page. |
| `htmxRetarget(response, selector)` | `HX-Retarget` | A CSS selector for the swap target. |
| `htmxReswap(response, spec)` | `HX-Reswap` | A swap such as `outerHTML`. |
| `htmxReselect(response, selector)` | `HX-Reselect` | The part of the response to swap. |
| `htmxPushUrl(response, url)` | `HX-Push-Url` | A URL, or `false` to prevent a history push. |
| `htmxReplaceUrl(response, url)` | `HX-Replace-Url` | A URL, or `false`. |

Trigger helpers merge with events already on the response. When no event has
a detail, the header is a comma-separated list of names. Once any event has a
detail, which can be any JSON value, the header is a JSON object from event
name to detail, with null for events without one. Adding an event again
replaces its detail.

## Compilation, caching and reloading

The engine compiles each template on first use and keeps the compiled form.
When running from source, it checks the file's modification time on each
render and recompiles a changed template, so edits show up without a restart.
A built binary keeps compiled templates for the life of the process. Set
`reload: false` or `reload: true` in the `views` section to choose
explicitly; any other value is a `ValueError`. This cache is separate
from HTTP response caching: every request still renders with its own context.

To find a broken template at startup instead of on its first request, set
`reload: false` and preload the templates production uses. List layouts and
includes too, because preload compiles only the names given:

```yaml
views:
  dir: templates
  reload: false
```

<!-- doctest:fragment context=app -->
```gb
gebweb.preloadViews(app, ["layout.html", "books/index.html", "partials/nav.html"]);
```

Preloading compiles templates; it does not render them or run injectors. With
reloading on, preload is skipped and templates still compile on first use.
Inheritance and include chains are limited to 128 templates and may not form
a cycle; a template that breaks a rule fails its own render without affecting
others.

A template error is a `RuntimeError` whose message names the template that
failed and, for syntax errors, the line: `views: page.html line 12:
unexpected token ...`, or `views: page.html: unknown filter ...` when the
error happens while rendering. An error in an included template or in a block
a child template overrides names that template.

Template names, including names given to `include` and `extends`, are paths
inside the views directory. A name that is absolute, contains a `..` segment,
or resolves through a symlink to a file outside the directory fails with a
`RuntimeError`, so a name built from request data cannot read other files.

## Configuration

The `views` section in `config/services.yaml` attaches the view engine at
startup, with `dir` (default `templates`) and `reload`. The code alternative,
`gebweb.useViews(app, dir, options)`, replaces the section, and
`gebweb doctor` reports the section it overrides; with no arguments it reads
the section. See [Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

| API | Purpose |
|-----|---------|
| `gebweb.useViews(app, dir = "templates", options = {})` | Register the template engine; `options.reload` is a bool. |
| `gebweb.preloadViews(app, names)` | Compile the named templates now. |
| `gebweb.viewsFilter(app, name, fn)` | Register a filter: `fn(value, args...)`, up to three arguments. |
| `gebweb.registerViewContext(app, name, fn)` | Register a value for every render with a request: `fn(gebweb.Request)`. |
| `gebweb.view(app, name, ctx = {}, request = null)` | Render to a string. |
| `gebweb.htmlView(app, request, name, ctx = {}, status = null, headers = null)` | Render to an HTML response dict. |
| `this.view` / `this.partial` | Render from a controller. |
| `this.htmx*` / `gebweb.htmx*` | Set htmx response headers; see [HTMX](#htmx). |
