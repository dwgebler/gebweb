# Parameter binding

<!-- doctest:strict -->

A handler declares what it needs as typed parameters, and Gebweb fills them
from the request before calling it: path segments, query values, headers, the
body, the signed-in user, uploaded files, or the request itself. Text values
are converted to the declared types first, so the handler never parses
strings. A value that cannot be converted is answered with a 400 before the
handler runs.

## A complete example

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NewComment {
    @Assert.notBlank
    string author;

    @Assert.maxLength(500)
    string text;
}

@Controller("/posts")
class CommentController extends gebweb.Controller {
    @Get("/{postId}/comments")
    func list(int postId, int page = 1, ?string author, list<string> tag, @Header("Accept-Language") ?string lang): dict<string, any> {
        return {"post": postId, "page": page, "author": author, "tag": tag, "lang": lang};
    }

    @Post("/{postId}/comments")
    func create(int postId, @Body NewComment input): gebweb.Response {
        return this.created({"post": postId, "author": input.author}, "/posts/${postId}/comments/1");
    }
}

let client = gebweb.TestClient(gebweb.app());
io.println(client.get("/posts/7/comments").text());
let query = "/posts/7/comments?page=2&author=ada&tag=go&tag=web";
io.println(client.request("GET", query, null, {"Accept-Language": "en"}).text());

io.println(client.post("/posts/7/comments", {"author": "ada", "text": "Nice"}).status);
let form = client.request("POST", "/posts/7/comments", "author=grace&text=Hi", {
    "Content-Type": "application/x-www-form-urlencoded",
});
io.println("${form.status} ${form.text()}");

let malformed = client.request("POST", "/posts/7/comments", "{not json", {
    "Content-Type": "application/json",
});
io.println("${malformed.status} ${malformed.json()["detail"]}");
let wrongType = client.post("/posts/7/comments", {"author": 5, "text": "x"});
io.println("${wrongType.status} ${wrongType.json()["detail"]}");
let invalid = client.post("/posts/7/comments", {"author": " ", "text": "x"});
io.println("${invalid.status} ${invalid.json()["errors"]}");
```

Output:

```text
{"post":7,"page":1,"author":null,"tag":[],"lang":null}
{"post":7,"page":2,"author":"ada","tag":["go","web"],"lang":"en"}
201
201 {"post":7,"author":"grace"}
400 invalid JSON body: expected string key in object
400 invalid JSON body: cannot assign int to string field author
422 [{"field": "author", "code": "notBlank", "message": "must not be blank"}]
```

- `postId` matches the `{postId}` path segment and is converted to `int`.
- `page`, `author` and `tag` come from the query string. `page` has a
  default, `author` is nullable, and `tag` collects every `tag=` value, so all
  three may be left out.
- `lang` comes from the `Accept-Language` header.
- `input` is the body, bound to a `NewComment` from JSON or a form post and
  then validated. A body that is not valid JSON, or a field of the wrong type,
  is a 400. A body that breaks a validation rule is a 422 listing each failure.

`@Body` is optional on `input`: a parameter typed as one of your classes is
the body anyway. Writing it only makes the intent plain. See
[Request bodies](#request-bodies) for the types that do need it.

## How a parameter's source is chosen

Gebweb looks at each parameter in turn and uses the first rule that applies:

1. A parameter decorated `@PathParam`, `@QueryParam`, `@Header` or `@Body`
   takes its value from that source, whatever its name or type. An `@Body`
   parameter named like a `{name}` path segment, or typed as the
   authenticated user class, still receives the body. `@Body` on a
   `gebweb.Request`, `gebweb.Locale`, `gebweb.Translator`, `gebweb.Tenant` or
   `dict<string, gebweb.UploadedFile>` parameter stops the app when it starts;
   see [Types a body cannot bind](#types-a-body-cannot-bind).
   See [Explicit binding decorators](#explicit-binding-decorators).
2. A parameter whose name matches a `{name}` path segment takes that segment.
3. A parameter whose type is the authenticated user class receives the
   signed-in user; see [Authentication](08-auth.md).
4. A `gebweb.Locale`, `gebweb.Translator` or `gebweb.Tenant` parameter
   receives the request's locale, translator or tenant when that feature is
   set up; see [Internationalisation](30-i18n.md#locale-injection) and
   [Multi-tenancy](31-multi-tenancy.md#tenant-injection).
5. A `gebweb.Request` parameter receives the request object. A parameter named
   `request` and typed `dict<string, any>`, `dict` or `any` receives the raw
   request dictionary. See [The request itself](#the-request-itself).
6. A `dict<string, gebweb.UploadedFile>` parameter receives the uploaded
   files; see [File uploads](12-file-uploads.md).
7. A parameter typed as one of your classes, or a `list` or `set` of one, is
   the request body. A handler can have at most one body parameter.
8. Every other parameter is read from the query string under its own name.

Path, query and header values are text, converted to the parameter's type as
described in [Conversion rules](#conversion-rules).

A handler whose only parameter is typed `dict<string, any>`, `dict` or `any`
receives the raw request dictionary whatever the parameter is called; a lone
`gebweb.Request` parameter receives the request object.

Any other `dict<string, any>` or `dict` parameter, one that is not named
`request`, not marked `@Body` and not the only parameter, stops the app when
it starts, because no path, query or header text can fill it. The error names
the controller, method and parameter:

```text
parameter 'opts' of SearchController.search has type dict<string, any>,
which cannot be read from the path, query or a header; name it 'request' for
the raw request dictionary, declare it as gebweb.Request, or mark it @Body for
the request body
```

The rules are applied when the app starts, not on each request, so a handler
with two body parameters fails at startup.

## Explicit binding decorators

The name-and-type rules cover most handlers. A decorator states the source
outright and wins over every other rule:

| Decorator | Source |
|-----------|--------|
| `@PathParam("name")` | the `{name}` path segment |
| `@QueryParam("name")` | the `name` query value (or values, for a list) |
| `@Header("Name")` | the `Name` request header |
| `@Body` | the request body |

Use one when:

- the public name differs from the parameter's, such as a `{id}` segment
  bound to `widgetId`;
- a parameter would otherwise be read from somewhere else, such as a query
  value named like a path segment;
- the body has a type the rules above would not treat as a body, such as a
  `dict` or a list of scalars (see [Request bodies](#request-bodies)).

The argument defaults to the parameter's own name:

<!-- doctest:fragment context=controller -->
```gb
@Get("/widgets/{id}")
func show(@PathParam("id") int widgetId, @QueryParam("v") ?bool verbose): dict<string, any> {
    return {"id": widgetId, "verbose": verbose};
}
```

A missing value names its source, such as `missing required query parameter
'v'` or `missing required header 'X-Budget'`.

`@Description("...")` on a parameter becomes its description in the OpenAPI
document and has no effect at runtime.

## Path parameters

A `{name}` segment binds to the parameter of the same name, converted to its
type. Path parameters are always required: a route only matches when the
segment is present. See [Routing](02-routing.md#path-parameters). An
`@PathParam` naming a segment the route does not have takes its default, or
`null` when its type is nullable, and is otherwise a 400.

## Query parameters

A parameter that no other rule claims is read from the query string under its
own name:

| Declaration | `?page=2` | `page` absent |
|-------------|-----------|---------------|
| `int page` | `2` | 400 `missing required parameter 'page'` |
| `?int page` | `2` | `null` |
| `int page = 1` | `2` | `1` |
| `?int page = 1` | `2` | `1` |
| `list<int> page` | `[2]`; `?page=2&page=3` gives `[2, 3]` | `[]` |
| `?list<int> page` | `[2]` | `null` |

A `list` query parameter collects every occurrence of its key, converting each
value to the element type; one bad element is a 400 for the whole request.
When a key appears more than once for a parameter that is not a list, the last
value is used.

A key that is present with an empty value (`?page=`) counts as absent when
the parameter has a default, so `int page = 1` gets `1`. Without a default, a
`?T` parameter binds `null`, a `string` binds `""`, and any other type is a
400 such as `query parameter 'page' expects int, got ''`. A `list` parameter
with a default counts as absent when every occurrence is empty (`?page=` or
`?page=&page=`); an empty occurrence beside others is converted like them.

## Headers

`@Header("Name")` reads a request header, matched case-insensitively and
converted like a query value. Make the parameter nullable or give it a default
when clients may leave the header out:

<!-- doctest:fragment context=controller -->
```gb
@Get("/widgets")
func list(@Header("X-Request-Budget") int budgetMs = 500, @Header("If-None-Match") ?string etag): dict<string, any> {
    return {"budget": budgetMs, "etag": etag};
}
```

## Conversion rules

Path, query, header and form values arrive as text. Gebweb converts each one
to the declared type before the handler runs:

| Type | Accepted text | Example |
|------|---------------|---------|
| `string` | anything, including an empty value | `ada` |
| `int` | an optional `+` or `-` followed by the digits `0`-`9`, up to 10000 digits | `-42` |
| `float` | an optional sign, digits with an optional fraction (`2.5`, `.5`, `5.`) and an optional exponent (`e3`, `E-2`) | `2.5e3` |
| `decimal` | the same text as `float`, kept exact | `19.99` |
| `bool` | `true`, `false`, `1`, `0`, `yes`, `no`, `on` or `off`, in any case | `Yes` |
| an enum with `int` or `string` values | one of the enum's values | `price` |
| an enum without values | a case name, matched exactly | `Blue` |
| `?T` | the same as `T`; an empty value binds `null` when there is no default | `?flag=` |
| `list<T>` (query only) | each occurrence converted as `T` | `?id=1&id=2` |

Numbers must be plain decimal text: `0x1f`, `1_000`, `inf`, `NaN` and
`Infinity` are each a 400, as is a `float` too large to hold, such as `1e400`.
An enum with `int` values reads its value the same way.

Each parameter gets the first of these that applies:

1. the request's value, converted to the type, unless the value is empty and
   the parameter declares a default;
2. its default, when it declares one (`int page = 1`, `?int page = 1`);
3. `null`, when the type is nullable (`?T`);
4. `[]` for an absent `list<T>` query parameter;
5. otherwise a 400 `missing required parameter 'name'`.

This example shows the rules on one search route:

<!-- doctest:run -->
```gb
import gebweb;
import io;

enum Sort: string {
    Newest = "newest",
    Price = "price"
}

enum Colour {
    Red,
    Blue
}

@Controller("/search")
class SearchController {
    @Get("")
    func search(?Colour colour, Sort sort = Sort.Newest, ?decimal maxPrice, ?float radius, bool inStock = false, list<int> size): dict<string, any> {
        return {
            "colour": "${colour}",
            "sort": "${sort}",
            "maxPrice": maxPrice,
            "radius": radius,
            "inStock": inStock,
            "size": size,
        };
    }
}

let client = gebweb.TestClient(gebweb.app());
for (query in [
    "",
    "?colour=Blue&sort=price&maxPrice=19.99&radius=2.5e3&inStock=yes&size=8&size=9",
    "?maxPrice=&inStock=",
    "?colour=blue",
    "?size=8&size=large",
    "?radius=inf",
]) {
    let r = client.get("/search" + query);
    string shown = r.status == 200 ? r.text() : r.json()["detail"] as string;
    io.println("${r.status} ${shown}");
}
```

Output:

```text
200 {"colour":"null","sort":"Sort.Newest","maxPrice":null,"radius":null,"inStock":false,"size":[]}
200 {"colour":"Colour.Blue","sort":"Sort.Price","maxPrice":19.99,"radius":2500,"inStock":true,"size":[8,9]}
200 {"colour":"null","sort":"Sort.Newest","maxPrice":null,"radius":null,"inStock":false,"size":[]}
400 query parameter 'colour' expects one of Red, Blue, got 'blue'
400 query parameter 'size' expects int, got 'large'
400 query parameter 'radius' expects float, got 'inf'
```

`?maxPrice=` binds `null` because `maxPrice` is nullable, and `?inStock=`
binds `false` because an empty value takes the default.

A value that does not convert is answered with a 400 Problem Details response
whose detail names the source, the parameter, the expected type and the text
received:

```json
{"type": "about:blank", "title": "Bad Request", "status": 400,
 "detail": "path parameter 'id' expects int, got 'abc'"}
```

The source is `path parameter`, `query parameter`, `header` or `form field`.
For an enum the detail lists the accepted values instead of a type, as in
`expects one of Red, Blue`.

## Request bodies

A parameter typed as one of your classes, a `list` or `set` of one, or a
`dict<string, T>` with `T` anything but `any` is the request body; it needs no
decorator. `@Body` matters for every other type:

| Parameter type | Without `@Body` | With `@Body` |
|----------------|-----------------|--------------|
| a class, such as `NewComment` | the body | the body (the decorator only states the intent) |
| `list<Class>` or `set<Class>` | the body, a JSON array | the same |
| `dict<string, any>` or `dict` | the raw request dictionary when named `request` or the only parameter; otherwise the app does not start | the parsed JSON object, or the submitted form fields |
| `any` | the raw request dictionary when named `request` or the only parameter; otherwise a query value, as text | any JSON value, or the submitted form fields |
| `string`, `int`, `float`, `decimal`, `bool` | a query value | a JSON value of that type |
| `list<int>` and other lists of those | every value of a repeated query key | a JSON array |
| `dict<string, T>` for any `T` but `any`, such as `dict<string, Tag>` or `dict<string, string>` | the body, a JSON object checked value by value | the same |
| `list<dict<string, any>>`, `list<list<Tag>>` and other lists of collections | a query value, so a 400 `missing required parameter` | the JSON value, checked element by element |

### How the body is decoded

Gebweb chooses the decoder from the `Content-Type` header:

- `application/x-www-form-urlencoded`, as an HTML form posts it: form fields
  are matched to class fields by name and each is converted to the field's
  type by the [conversion rules](#conversion-rules). A field sent empty
  keeps the class field's default when it has one (`int age = 18`). A form
  cannot fill a `list` or `set` body; that is a 400.
- `multipart/form-data`: the text fields bind the same way, and the files go
  to a `dict<string, gebweb.UploadedFile>` parameter; see
  [File uploads](12-file-uploads.md).
- Anything else, or no `Content-Type` at all: the body is parsed as JSON,
  including nested class-typed fields. A body in another format, such as XML,
  is therefore a 400 `invalid JSON body`; read it yourself as shown in
  [Other formats](#other-formats-xml-yaml-csv).

An empty body is a 400 `request body is required`. A nullable body parameter
(`?NewComment`) accepts a JSON `null`, not an empty body.

### Input classes

- Fields the client sends that the class does not declare are ignored, so a
  client cannot set a field you did not put on the input class.
- A field that is neither nullable nor given a default is required. Leaving it
  out, in JSON or in a form post, is a 422 validation failure with code
  `required`, reported together with any `@Assert` failures. A field the
  handler fills from somewhere else, such as a path parameter or the signed-in
  user, must therefore be declared `?T` or given a default.
- After binding, the instance is validated against its `@Assert` rules; see
  [Validation](05-validation.md).
- `@SerializedName` and `@NamingStrategy` set the public input names, and an
  explicit `@WriteGroups` context on the handler, controller or input class
  accepts only matching tagged fields. Untagged and protected fields are
  discarded before conversion and validation. See
  [Serialization groups](07-serialization-groups.md).
- The class can come from another module, through an import alias
  (`func create(dto.NewWidget body)`), and inherited fields of a subclass bind
  and validate like its own.

Use separate input and output classes. An input class declares only what a
client may send, and its rules; the output class can carry server-assigned
fields such as `id` and timestamps.

### Custom decoding with `__deserialize`

A class with a static `__deserialize(dict)` builds itself instead. It
receives the request's object as sent, as `json.parseAs` gives it, whether it
is the body or a field, list element or dict value inside it. From a form it
receives the submitted fields as strings. Keys keep the names the client sent,
and keys that are not fields of the class are passed on too, so the hook
decides what to read:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class FullName {
    string first = "";
    string last = "";

    static func __deserialize(dict<string, any> data): FullName {
        let parts = (data["full"] as string).split(" ");
        let name = FullName();
        name.first = parts[0];
        name.last = parts[1];
        return name;
    }
}

class NameController {
    @Post("/names")
    func save(@Body FullName name): string {
        return name.last;
    }
}

let client = gebweb.TestClient(gebweb.app([NameController], {"docs": false}));
let response = client.request(
    "POST",
    "/names",
    "{\"full\": \"Ada Lovelace\"}",
    {"Content-Type": "application/json"}
);
io.println(response.body);
```

Output:

```text
"Lovelace"
```

Write groups still protect a hook class's fields. With a `@WriteGroups`
context active, each field the context cannot write is removed from the input
before the hook sees it, whether the client sent it under its public name or
its field name, and in nested objects too. A hook that copies every key it
receives therefore cannot set a protected field such as `role`.

### Lists of objects

A `list<Class>` parameter binds a JSON array body, element by element:

<!-- doctest:fragment context=controller -->
```gb
@Post("/widgets/bulk")
func bulkCreate(list<WidgetInput> body): dict<string, any> {
    return {"received": body.length()};
}
```

### Dicts, scalars and nested collections

`@Body` on a `dict<string, any>` or `dict` parameter binds the parsed JSON
object, and on `any` any JSON value; a form submission binds its fields as
strings. Such a body is not validated, so check its keys before use.

`@Body` also binds a JSON body to a built-in type: `string`, `int`, `float`,
`decimal`, `bool`, `?T`, `list<T>`, `set<T>` and `dict<string, T>`, nested to
any depth, with `T` one of those, `any` or a class. `@Body string` expects a
JSON string such as `"hello"`; for the raw text of the body, use
[`request.text()`](#reading-the-body).

- Every element is checked against its type. A `float` or `decimal` accepts
  any JSON number.
- A class at any depth, such as `dict<string, Tag>`, `list<list<Tag>>`,
  `dict<string, set<Tag>>` or `list<?Tag>`, is the class the handler's module
  means by that name, so a class from another module, an import alias such as
  `tags.Tag` and a `from` import all bind.
- A set of scalars, such as `set<string>`, drops duplicate values. A set of a
  class keeps every element, even two with equal fields, since each element is
  its own object.

<!-- doctest:fragment context=controller -->
```gb
@Post("/batches")
func batch(@Body list<dict<string, any>> rows): dict<string, any> {
    return {"rows": rows.length()};
}
```

Posting `[{"a": 1}, 2]` to it answers 400 with the detail
`request body must be list<dict<string, any>>: [1] is not a JSON object`.

### Body errors

A body that does not match its type answers 400. The detail names the type
and the first element at fault:

- An element that is not a JSON object, or a field of the wrong type at any
  depth, is named by its path in the public input names:
  `request body must be list<Tag>: [1].name is not a string`, or
  `[0].parts[2].n is not an integer` for a list field of a nested class.
- A path into a dict body starts with the key, such as
  `k.parts[0].n is not an integer` for a `dict<string, Kit>` body.
- A field whose type is neither a built-in type above nor a class, such as an
  enum, is named with the binder's own message after `is invalid:`, such as
  `[0].colour is invalid: field "colour": expects a case name string, got 5`.
- When a constructor or a static `__deserialize` rejects an element by
  throwing, the detail names the deepest element whose class threw, with the
  exception's message, such as `[0].holders[1] is invalid: name is required`.
- A field is named at most eight classes deep, counting the element itself.
  Past that, the detail names the element at that depth, such as
  `[0].child.child.child.child.child.child.child.child is invalid: cannot
  assign int to string field name`.

A body bound to a single class keeps the `invalid JSON body: ...` detail, such
as `invalid JSON body: cannot assign int to string field public_name`, and a
form body the `invalid form body: ...` detail. These messages name fields by
their public input names (the `@SerializedName` or naming-strategy name) and
leave out class and enum names: a field typed with a class or enum is
described without its type, such as
`invalid JSON body: cannot assign int to field address`.

### Types a body cannot bind

An `@Body` type that no request body can fill stops the app when it starts,
rather than answering every request 400. That covers a dict whose keys are not
`string` (`dict<int, string>`), `bytes`, an enum, and any type that holds one
of them, such as `list<bytes>`. The error names the parameter, controller and
method:

```text
@Body parameter 'payload' of ImportController.upload has type
dict<int, string>, which a request body cannot bind
```

`@Body` on a `gebweb.Request`, `gebweb.Locale`, `gebweb.Translator`,
`gebweb.Tenant` or `dict<string, gebweb.UploadedFile>` parameter also stops
the app, since those receive the request object, the request's locale,
translator or tenant, and the uploaded files rather than the body. Drop
`@Body` to receive them:

```text
@Body parameter 'req' of AuditController.audit has type
gebweb.request.Request, which is the request object, not its body; drop @Body
to receive the request object
```

Change the parameter to a bindable type, such as `dict<string, string>` with
the keys converted in the handler. For the raw body, read it from the request
(see [Reading the body](#reading-the-body)), or take files as
[uploads](12-file-uploads.md).

## The request itself

Binding covers the common cases. Take the request itself when a handler needs
something binding does not give it:

- data no parameter rule reads, such as cookies, the client address, the
  scheme or the matched path;
- the body in a format other than JSON or a form, such as XML, YAML or CSV;
- a choice made at run time, such as reading the body differently by
  `Content-Type`.

Declare a `gebweb.Request` parameter. It can sit beside any other parameters:

<!-- doctest:fragment context=controller -->
```gb
@Get("/widgets/{id}/audit")
func audit(int id, gebweb.Request req): dict<string, any> {
    return {"id": id, "ip": req.clientIp(), "agent": req.header("User-Agent")};
}
```

### Reading request data

| Method | Returns |
|--------|---------|
| `method()` | The HTTP method, such as `"GET"`. `isMethod("post")` compares in any case. |
| `path()` | The decoded, cleaned path, without the query string. |
| `rawPath()` | The path as the client sent it, still percent-encoded; for logging and inspection, never routing. |
| `scheme()`, `isSecure()`, `host()` | `"http"` or `"https"`, whether it is `https`, and the host. |
| `clientIp()` | The client address, without a port. |
| `header(name)` | A header value, matched in any case, or `null`. |
| `cookie(name)` | A cookie value from the `Cookie` header, or `null`. |
| `query(name)` | The first value of a query key, or `null`. |
| `queryAll(name)` | Every value of a repeated query key, in order. |
| `queryInt(name)`, `queryBool(name)` | The first value converted by the [conversion rules](#conversion-rules), or `null` when absent; a value that does not convert is a 400. |
| `routeParam(name)`, `routeParams()` | A matched path parameter as text, or all of them. |
| `isJson()` | Whether the `Content-Type` mentions JSON. |
| `text()`, `bytes()`, `json()` | The body as a string, as raw bytes, or parsed as JSON; see [Reading the body](#reading-the-body). |
| `user()`, `locale()`, `tenant()` | The signed-in user, locale and tenant, or `null`. |
| `requestId()` | The request's correlation id; see [Middleware](09-middleware.md#request-ids-and-correlation). |
| `csrfToken()`, `cspNonce()` | The CSRF token and CSP nonce for the response, or `null`. |
| `rejection()` | Why the request was refused, or `null`; see [Middleware](09-middleware.md#finding-out-why-a-request-was-refused). |
| `toDict()` | The raw request dictionary. |

Behind a reverse proxy, `scheme()`, `host()` and `clientIp()` follow the
`X-Forwarded-*` headers only from addresses listed in `trustedProxies`; see
[Deployment](37-deployment.md#options-and-precedence). The htmx helpers, such
as `isHtmx()`, are covered in [Views](04a-views.md#htmx).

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

### Reading the body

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
  request, or bind a class (see [Request bodies](#request-bodies)). Either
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

### Other formats: XML, YAML, CSV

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

### Body size limits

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

### The raw request dictionary

A parameter named `request` and typed `dict<string, any>`, `dict` or `any`,
or the only parameter of a handler with one of those types, receives the raw
request dictionary instead of a `Request`. It holds `method`, `path`,
`query`, `headers`, `body`, `params` and the client address keys, and is
mostly useful when porting code written against it. `request.toDict()` gives
the same dictionary from a `gebweb.Request`.

## OpenAPI

Every bound parameter appears in the generated OpenAPI document with its
location and type. Path parameters are always required; query and header
parameters are required unless they are nullable, have a default, or are
lists. The body appears as the operation's request body, with the input
class's schema. See [OpenAPI and SwaggerUI](13-openapi.md).

## Reference

- Path: `{name}` in the route with a parameter of the same name, or
  `@PathParam("name")`.
- Query: any parameter no other rule claims, or `@QueryParam("name")`;
  `list<T>` collects repeated keys.
- Header: `@Header("Name")`.
- Body: one parameter typed as a class, `list<Class>` or `set<Class>`, or
  marked `@Body` (which also binds `dict`, `any` and built-in types such as
  `list<dict<string, any>>`); JSON, urlencoded or multipart form fields.
- User: a parameter typed as the authenticated user class.
- Locale, translator, tenant: `gebweb.Locale`, `gebweb.Translator` and
  `gebweb.Tenant` parameters.
- Files: a `dict<string, gebweb.UploadedFile>` parameter.
- Request: a `gebweb.Request` parameter; for the raw request dictionary, a
  `dict<string, any>`, `dict` or `any` parameter named `request`, or the only
  parameter.
- Conversion: see [Conversion rules](#conversion-rules).
- Errors: 400 for a missing required value, a value that does not convert or
  a malformed body; 413 for a body over a size limit; 422 for a body that
  fails validation or leaves out a required field.
