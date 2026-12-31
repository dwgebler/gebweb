# Reading the request

<!-- doctest:strict -->
<!-- docsite:split-from 03-parameter-binding.md -->

<a id="the-request-itself"></a>

[Parameter binding](03-parameter-binding.md) covers the common cases. Take the
request itself, a `gebweb.Request`, when a handler needs something binding does
not give it:

- data no parameter rule reads, such as cookies, the client address, the
  scheme or the matched path;
- the body in a format other than JSON or a form, such as XML, YAML or CSV;
- a choice made at run time, such as reading the body differently by
  `Content-Type`.

| You want to | See |
|---|---|
| Read headers, cookies, the query or the client address | [Reading request data](#reading-request-data) |
| Read the body as text, bytes or JSON | [Reading the body](#reading-the-body) |
| Accept XML, YAML, TOML or CSV | [Other formats](#other-formats-xml-yaml-csv) |
| Know how large a body may be | [Body size limits](#body-size-limits) |
| Work with the request as a dictionary | [The raw request dictionary](#the-raw-request-dictionary) |
| Receive JSON or a form as an object | [Request bodies](03-parameter-binding.md#request-bodies) |

## Reading request data

Declare a `gebweb.Request` parameter. It can sit beside any other parameters:

<!-- doctest:fragment context=controller -->
```gb
@Get("/widgets/{id}/audit")
func audit(int id, gebweb.Request req): dict<string, any> {
    return {"id": id, "ip": req.clientIp(), "agent": req.header("User-Agent")};
}
```

This route returns what it reads:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/inspect")
class InspectController {
    @Get("/{id}")
    func show(gebweb.Request req): dict<string, any> {
        return {
            "method": req.method(),
            "path": req.path(),
            "id": req.routeParam("id"),
            "agent": req.header("User-Agent"),
            "session": req.cookie("sid"),
            "q": req.query("q"),
            "page": req.queryInt("page"),
            "tags": req.queryAll("tag"),
            "ip": req.clientIp(),
        };
    }
}

let client = gebweb.TestClient(gebweb.app());
let response = client.request("GET", "/inspect/42?q=lamp&page=2&tag=a&tag=b", null, {
    "User-Agent": "docs-client",
    "Cookie": "sid=abc123; theme=dark",
});
io.println(response.text());
io.println(client.get("/inspect/42?page=two").json()["detail"]);
```

Output:

```text
{"method":"GET","path":"/inspect/42","id":"42","agent":"docs-client","session":"abc123","q":"lamp","page":2,"tags":["a","b"],"ip":"127.0.0.1"}
query parameter 'page' expects int, got 'two'
```

These are the methods of a `gebweb.Request`:

| Method | Returns |
|--------|---------|
| `method()` | The HTTP method, such as `"GET"`. `isMethod("post")` compares in any case. |
| `path()` | The decoded, cleaned path, without the query string. |
| `rawPath()` | The path as the client sent it, still percent-encoded; for logging and inspection, never routing. |
| `scheme()`, `isSecure()`, `host()` | `"http"` or `"https"`, whether it is `https`, and the host. |
| `clientIp()` | The client address, without a port. |
| `viaTrustedProxy()` | Whether the connection came from an address in `trustedProxies`. |
| `header(name)` | A header value, matched in any case, or `null`. |
| `cookie(name)` | A cookie value from the `Cookie` header, or `null`. |
| `query(name)` | The first value of a query key, or `null`. |
| `queryAll(name)` | Every value of a repeated query key, in order. |
| `queryInt(name)`, `queryBool(name)` | The first value converted by the [conversion rules](03-parameter-binding.md#conversion-rules), or `null` when absent; a value that does not convert is a 400. |
| `routeParam(name)`, `routeParams()` | A matched path parameter as text, or all of them. |
| `isJson()` | Whether the `Content-Type` mentions JSON. |
| `text()`, `bytes()`, `json()` | The body as a string, as raw bytes, or parsed as JSON; see [Reading the body](#reading-the-body). |
| `user()`, `locale()`, `tenant()` | The signed-in user, locale and tenant, or `null`. |
| `requestId()` | The request's correlation id; see [Middleware](09a-built-in-middleware.md#request-ids-and-correlation). |
| `csrfToken()`, `cspNonce()` | The CSRF token and CSP nonce for the response, or `null`. |
| `rejection()` | Why the request was refused, or `null`; see [Middleware](09-middleware.md#finding-out-why-a-request-was-refused). |
| `toDict()` | The raw request dictionary. |

Behind a reverse proxy, `scheme()`, `host()` and `clientIp()` follow the
`X-Forwarded-*` headers only from addresses listed in `trustedProxies`; see
[Deployment](37-deployment.md#options-and-precedence). A client can send any
other header a proxy adds, unless it is one of the
[trusted headers](37-deployment.md#trusted-headers). The htmx helpers, such
as `isHtmx()`, are covered in [Views](04a-views.md#htmx).

## Reading the body

- `request.text()` is the body as a string, exactly as sent. A body that is
  not valid UTF-8 still reads: the string holds the bytes as received.
- `request.bytes()` is the body's raw bytes, for a signature check or a
  binary format.
- `request.json()` parses the body as JSON and returns a dict, list or scalar.
  Malformed JSON, or JSON with more values than `maxBodyValues` allows, throws
  a 400 `BadRequestError` with the detail `invalid JSON body: ...`, answered
  like a malformed `@Body`. It parses whatever the `Content-Type` says; check
  `request.isJson()` first if the type matters.
- Form fields: declare an `@Body dict<string, any>` parameter beside the
  request, or bind a class (see [Request bodies](03-parameter-binding.md#request-bodies)). Either
  reads a urlencoded or a multipart form.
- Uploaded files: declare a `dict<string, gebweb.UploadedFile>` parameter; see
  [File uploads](12-file-uploads.md).

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/echo")
class EchoController {
    @Post("/text")
    func text(gebweb.Request req): dict<string, any> {
        return {"chars": req.text().length(), "bytes": req.bytes().length()};
    }

    @Post("/json")
    func json(gebweb.Request req): dict<string, any> {
        if (!req.isJson()) {
            return {"error": "expected JSON"};
        }
        let data = req.json() as dict<string, any>;
        return {"keys": data.keys()};
    }

    @Post("/form")
    func form(@Body dict<string, any> fields): dict<string, any> {
        return {"fields": fields};
    }
}

let client = gebweb.TestClient(gebweb.app());
let accented = "h\u{e9}llo";
io.println(client.request("POST", "/echo/text", accented, {"Content-Type": "text/plain"}).text());
io.println(client.post("/echo/json", {"a": 1, "b": 2}).text());
let bad = client.request("POST", "/echo/json", "{oops", {"Content-Type": "application/json"});
io.println("${bad.status} ${bad.json()["detail"]}");
io.println(client.form("/echo/form", {"name": "ada", "age": "36"}).text());
```

Output:

```text
{"chars":5,"bytes":6}
{"keys":["a","b"]}
400 invalid JSON body: expected string key in object
{"fields":{"name":"ada","age":"36"}}
```

## Other formats: XML, YAML, CSV

Gebweb decodes JSON and forms itself. For any other format, read
`request.text()` and parse it with the matching Geblang module:

| Format | Parse with | Gives |
|--------|-----------|-------|
| XML | `xml.parseAs(text, Class)`, or `xml.parse(text)` | an instance, or an element dict (`name`, `attributes`, `children`, `text`) |
| YAML | `yaml.parseAs(text, Class)`, or `yaml.parse(text)` | an instance, or dicts and lists |
| TOML | `toml.parseAs(text, Class)`, or `toml.parse(text)` | an instance, or dicts and lists |
| CSV | `csv.parseDict(text)`, or `csv.parse(text)` | a dict per row keyed by the header row, or a list of cells per row |

`parseAs` fills a class from the document, converting values to the field
types, and throws when a value does not fit. The bound instance is not
validated against its `@Assert` rules the way an `@Body` class is, so check
the values before use. The modules are described in the Geblang manual's data
formats chapter.

Check the `Content-Type` to decide how to read the body, and answer a type
you do not accept with `415 Unsupported Media Type`. Catch parse errors and
answer them with a 400, or they become a 500:

<!-- doctest:run -->
```gb
import csv;
import gebweb;
import gebweb.errors as errors;
import io;
import xml;
import yaml;

class Part {
    string sku;
    int qty;
}

class PartList {
    list<Part> part = [];
}

@Controller("/parts")
class PartController extends gebweb.Controller {
    @Post("/upload")
    func upload(gebweb.Request req): dict<string, any> {
        string contentType = (req.header("Content-Type") ?? "").lower();
        list<Part> parts = [];
        try {
            parts = this.decode(contentType, req.text());
        } catch (errors.HttpException e) {
            throw e;
        } catch (Error e) {
            this.badRequest("invalid body: ${e.message}");
        }
        int total = 0;
        for (p in parts) {
            total += p.qty;
        }
        return {"parts": parts.length(), "total": total};
    }

    func decode(string contentType, string text): list<Part> {
        if (contentType.startsWith("application/xml")) {
            return (xml.parseAs(text, PartList) as PartList).part;
        }
        list<Part> parts = [];
        if (contentType.startsWith("text/csv")) {
            for (row in csv.parseDict(text)) {
                parts.push(this.part(row["sku"], row["qty"].toInt()));
            }
            return parts;
        }
        if (contentType.startsWith("application/yaml")) {
            for (item in yaml.parse(text) as list<any>) {
                let entry = item as dict<string, any>;
                parts.push(this.part(entry["sku"] as string, entry["qty"] as int));
            }
            return parts;
        }
        throw errors.HttpException(415, "send XML, CSV or YAML", "Unsupported Media Type");
    }

    func part(string sku, int qty): Part {
        let p = Part();
        p.sku = sku;
        p.qty = qty;
        return p;
    }
}

let client = gebweb.TestClient(gebweb.app());
for (sample in [
    [
        "application/xml",
        "<parts><part><sku>A1</sku><qty>2</qty></part><part sku=\"B2\"><qty>3</qty></part></parts>",
    ],
    ["text/csv", "sku,qty\nA1,2\nB2,5\n"],
    ["application/yaml", "- {sku: A1, qty: 4}\n"],
    ["application/xml", "<parts><part><sku>A1</sku><qty>two</qty></part></parts>"],
    ["text/plain", "A1 2"],
]) {
    let r = client.request("POST", "/parts/upload", sample[1], {"Content-Type": sample[0]});
    string shown = r.status == 200 ? r.text() : r.json()["detail"] as string;
    io.println("${r.status} ${shown}");
}
```

Output:

```text
200 {"parts":2,"total":5}
200 {"parts":2,"total":7}
200 {"parts":1,"total":4}
400 invalid body: xml.parseAs: field qty expects int, got "two"
415 send XML, CSV or YAML
```

In the XML document, repeated `<part>` elements fill the `list<Part>` field
named `part`, and an attribute (`sku="B2"`) fills a field like a child element
does.

## Body size limits

Every body is held to the app's limits before your code reads it:

- A body over `maxBodyBytes` (10 MiB by default) is answered 413.
- A JSON or urlencoded body that Gebweb parses, through `@Body`, a bound class
  or `request.json()`, has a lower limit, `maxJsonBytes` (1 MiB by default),
  and is answered 413 above it.
- JSON with more than `maxBodyValues` values (1000000 by default) is a 400.

`request.text()` is held only to `maxBodyBytes`, so an XML, YAML or CSV body
you parse yourself can be up to 10 MiB unless you lower the limit. `@MaxBody`
sets a lower limit for one route. See
[Request body limits](27-security.md#request-body-limits) and
[Per-route overrides](09-middleware.md#per-route-overrides).

## The raw request dictionary

A parameter named `request` and typed `dict<string, any>`, `dict` or `any`,
or the only parameter of a handler with one of those types, receives the raw
request dictionary instead of a `Request`. It holds `method`, `path`,
`query`, `headers`, `body`, `params` and the client address keys, and is
mostly useful when porting code written against it. `request.toDict()` gives
the same dictionary from a `gebweb.Request`.
