# Testing

<!-- doctest:strict -->

`gebweb.TestClient` lets a test send requests to your app without starting a
server. Each request goes through the real router in the current process, so it
exercises binding, dependency injection, validation, auth, middleware and
response formatting without opening a socket. Use your real app factory and
controllers in application tests; replace only the external collaborators that
the test is not meant to exercise.

| You want to | See |
|---|---|
| Write a first test | [A first route test](#a-first-route-test) |
| Send bodies, headers or another client address | [Request methods and bodies](#request-methods-and-bodies) |
| Swap a service for a fake | [Replacing collaborators](#replacing-collaborators) |
| Check errors and response fields | [Errors, response shapes and redirects](#errors-response-shapes-and-redirects) |
| Check responses against the API document | [Contract tests against OpenAPI](#contract-tests-against-openapi) |
| Test a form or a signed-in browser | [Browser flows with cookies and redirects](#browser-flows-with-cookies-and-redirects) |
| Test an upload | [Multipart and binary bodies](#multipart-and-binary-bodies) |
| Use a real database | [A database for each test](#a-database-for-each-test) |
| Know what this client cannot test | [What needs a real server](#what-needs-a-real-server) |

## A first route test

This self-contained test module defines a small controller so it can be copied
into a new project. In an existing app, import the controller instead of
copying its implementation into the test:

<!-- doctest:file hello_test.gb -->
```gb
import gebweb;
import test;

class Greeting {
    string message;

    func Greeting(string message) {
        this.message = message;
    }
}

@Controller("/hello")
class HelloController {
    @Get("")
    func greet(string name = "Ada"): Greeting {
        return Greeting("Hello, ${name}");
    }
}

class HelloTest extends test.Test {
    gebweb.TestClient client;

    func setUp(): void {
        this.client = gebweb.TestClient(gebweb.app());
    }

    @test
    func greetsTheRequestedName(): void {
        let response = this.client.get("/hello?name=Lin");

        response.assertStatus(200);
        this.assertEquals("Hello, Lin", response.json()["message"]);
    }
}

export func runGreetingExample(): void {
    let example = HelloTest();
    example.setUp();
    example.greetsTheRequestedName();
}
```

Save the test module as `tests/hello_test.gb` and use the test runner:

```sh
geblang test tests/
geblang test --runtime=evaluator tests/
```

`setUp` prepares a fresh app for each test, and assertion failures fail the
case. A case is also an ordinary method: this small smoke-test driver runs the
same assertions and only prints success if they all pass:

<!-- doctest:run -->
```gb
import hello_test;
import io;

hello_test.runGreetingExample();
io.println("greeting test passed");
```

Output:

```text
greeting test passed
```

Use `tearDown` to close resources a case opened. For tests of repository SQL,
use a real SQLite database, often in memory, or the intended database
service; replacing the database with a mock cannot verify a query. See
[A database for each test](#a-database-for-each-test).

## Request methods and bodies

| Method | What it sends |
|--------|---------------|
| `get(path)` | GET without a body. |
| `post(path, body)` | POST with the supplied body. |
| `put(path, body)` | PUT with the supplied body. |
| `patch(path, body)` | PATCH with the supplied body. |
| `delete(path)` | DELETE without a body. |
| `request(method, path, body, headers)` | Any method, explicit body and headers. |
| `send(method, path, body, headers)` | The same operation as `request`. |
| `multipart(path, parts, extraHeaders)` | POST with a constructed multipart body; see below. |

Query strings belong in `path`, as in `/hello?name=Lin`. A dict, list or other
non-string/non-bytes body is JSON-encoded, with `Content-Type: application/json`
added if `Content-Type` is not supplied. Strings and bytes are sent unchanged;
set their content type explicitly. A null body becomes an empty request body.
Use `request` for headers on GET or for a DELETE body.

### Client address

`TestClient(app, opts = {})` takes these options:

| Option | Type | Default | Effect |
|--------|------|---------|--------|
| `clientIp` | `string` | `127.0.0.1` | Request address, also used to construct `remoteAddr`. |
| `viaTrustedProxy` | `bool` | `false` | Send requests as a trusted proxy would, so the headers in `server.trustedHeaders` are kept; see [Trusted headers](37-deployment.md#trusted-headers). |
| `transaction` | `bool` | `false` | Run requests in a test transaction; see the reference below. |
| `validateSchemas` | `bool` | `false` | Check every response against the OpenAPI contract; see [Contract tests](#contract-tests-against-openapi). |

Use a different client address when testing IP-based policies. This is a
synthetic request address; no connection is made to it:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/address")
class AddressController {
    @Get("")
    func show(gebweb.Request request): dict<string, any> {
        return {"ip": request.clientIp()};
    }
}

let app = gebweb.app();
io.println(gebweb.TestClient(app).get("/address").text());
io.println(gebweb.TestClient(app, {"clientIp": "203.0.113.5"}).get("/address").text());
io.println(gebweb.TestClient(app, {"clientIp": "2001:db8::7"}).get("/address").text());
```

Output:

```text
{"ip":"127.0.0.1"}
{"ip":"203.0.113.5"}
{"ip":"2001:db8::7"}
```

Two clients for one app still share its services and middleware state. Build a
new app when a case needs an empty cache, fresh rate-limit buckets or different
configuration. Do not rely on a previous case's app or execution order.

## Replacing collaborators

Register fakes before constructing `TestClient`: creating the client starts the
app, which runs discovery, builds the controllers, listed or discovered, and
emits `app.ready` and `app.start` if nothing has started the app yet. Register
their listeners before the client too.

For an interface dependency, register its implementation with
`di.registerInterfaceInstance`. Here the fake holds seeded objects and returns
them through the same interface the controller uses:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.di as di;
import io;

class User {
    string id;
    string name;

    func User(string id, string name) {
        this.id = id;
        this.name = name;
    }
}

interface UserRepository {
    func find(string id): ?User;
}

class MemoryUsers implements UserRepository {
    dict<string, User> users = {};

    func add(User user): void {
        this.users[user.id] = user;
    }

    func find(string id): ?User {
        return this.users[id] ?? null;
    }
}

@Controller("/users")
class UserController extends gebweb.Controller {
    UserRepository users;

    func UserController(UserRepository users) {
        parent();
        this.users = users;
    }

    @Get("/{id}")
    func show(string id): User {
        let user = this.users.find(id);
        if (user == null) {
            this.notFound("user not found");
        }
        return user as User;
    }
}

let users = MemoryUsers();
users.add(User("u1", "Ada"));
let app = gebweb.app();
di.registerInterfaceInstance(app.container, "UserRepository", users);
let client = gebweb.TestClient(app);

io.println(client.get("/users/u1").json()["name"]);
io.println(client.get("/users/missing").status);
```

Output:

```text
Ada
404
```

For a class-typed dependency, use
`gebweb.registerInstance(app, DependencyClass, fakeInstance)` instead. Import
and export the actual classes used by the app; a same-named class from another
module is a different type. See
[Dependency injection](06a-dependency-injection.md) for qualified interface
names and scope rules.

Assert on behavior, such as the response or stored record, rather than a
fake's invocation count. A service fake isolates an unavailable external
service; an integration test should still exercise a real or realistic
backend when that backend's behavior is the subject of the test.

## Errors, response shapes and redirects

A test client receives formatted HTTP errors. It does not require a try/catch
around a handler that throws an `HttpException`. Start with the status, then
check the parts of the body and headers that form your API contract:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class NewUser {
    @Assert.email
    string email;
}

@Controller("/users")
class UserController extends gebweb.Controller {
    @Post("")
    func create(NewUser input): gebweb.Response {
        return this.created(input, "/users/u1");
    }

    @Get("/missing")
    func missing(): void {
        this.notFound("user not found");
    }
}

let client = gebweb.TestClient(gebweb.app());
let invalid = client.post("/users", {"email": "not-an-email"});
invalid.assertStatus(422);
io.println(invalid.json()["errors"][0]["field"]);
let missing = client.get("/users/missing");
missing.assertStatus(404);
io.println(missing.json()["detail"]);
let created = client.post("/users", {"email": "ada@example.com"});
created.assertStatus(201);
io.println(created.headers["Location"]);
io.println(created.json()["email"]);
```

Output:

```text
email
user not found
/users/u1
ada@example.com
```

`TestResponse` is a wrapper with these members, not the raw response dict:

| Member | Type | Meaning |
|--------|------|---------|
| `status` | `int` | HTTP response status. |
| `headers` | `dict<string, any>` | Response headers keyed by the names a real client receives (`Etag`, `Www-Authenticate`); some values, such as multiple cookies, can be lists. Use `header(name)` to look one up by any casing. |
| `body` | `any` | Raw body value. |
| `json()` | `any` | Parse a string body as JSON; otherwise return the body unchanged. |
| `text()` | `string` | String body as-is, bytes converted to a string, other values JSON-encoded. |
| `header(name)` | `?string` | A response header by case-insensitive name. |
| `assertStatus(want)` | `void` | Throw `AssertionError` if the status differs. |
| `assertMatchesSchema()` | `void` | Throw `AssertionError` unless the response matches the route's OpenAPI contract; see [Contract tests](#contract-tests-against-openapi). |
| `profile()` | `?dict<string, any>` | The request's stored profile when the [profiler](36-profiler-bar.md#using-it-in-tests) is on; `null` otherwise. |

Prefer assertions on meaningful fields to snapshots of an entire response
whose unrelated fields can change. Avoid depending on JSON object key order.

## Contract tests against OpenAPI

The app's [OpenAPI document](13-openapi.md) is a contract: each route
declares its statuses, content types and body schemas. `assertMatchesSchema()`
checks a response against the document generated from the same app, so a
handler that drifts from its documentation fails a test instead of a client.
The check finds the route that matches the request, then requires:

- the status is declared for that route, exactly or through a `4XX` style range
  or `default`;
- the response's media type is one the status declares, when it declares
  content;
- a JSON body, including `+json` media types such as
  `application/problem+json`, matches the declared schema.

Error responses are part of the contract: declare them with `@ApiResponse` and
a `schema:` such as `errors.Problem`, and the Problem Details body is checked
like any other. A failure names the route template, the status and the JSON
path of the first mismatch:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.errors as errors;
import http;
import io;

class Article {
    int id;
    string title;

    func Article(int id, string title) {
        this.id = id;
        this.title = title;
    }
}

@Controller("/articles")
class ArticleController extends gebweb.Controller {
    @Get("/{id}")
    @ApiResponse(404, "Not found", schema: errors.Problem)
    func show(int id): Article {
        if (id == 0) {
            this.notFound("no article 0");
        }
        return Article(id, "Contracts");
    }

    @Get("/legacy")
    @ApiResponse(200, "An article", schema: Article)
    func legacy(): http.Response {
        return this.json({"id": "7", "title": "Drifted"});
    }
}

let client = gebweb.TestClient(gebweb.app());
client.get("/articles/1").assertMatchesSchema();
client.get("/articles/0").assertMatchesSchema();
try {
    client.get("/articles/legacy").assertMatchesSchema();
} catch (AssertionError e) {
    io.println(e.message);
}
```

Output:

```text
GET /articles/legacy -> 200: $.id: expected integer, got string
```

To check every response a client receives, pass `validateSchemas: true`. The
first nonconforming response throws `AssertionError` from the request call
itself. Requests that match no documented route, such as an unknown path, are
not checked in this mode; `assertMatchesSchema()` on such a response fails:

<!-- doctest:fragment context=app -->
```gb
let strict = gebweb.TestClient(app, {"validateSchemas": true});
strict.get("/health").assertStatus(200);
```

A route documented only as `200` that answers `201` or `404` fails the check:
add `@ApiResponse` entries for every status the route can return, including
validation (`422`) and authentication (`401`) failures you exercise in tests.
The document is rebuilt when routes are added after the client was created.

## Browser flows with cookies and redirects

For a browser flow, opt into a cookie jar and automatic redirects. Existing
clients keep their explicit request/response behavior unless these options are
selected. The jar uses native HTTP cookie parsing, including scope, expiry,
rotation and deletion; it does not simulate a browser DOM or JavaScript.

<!-- doctest:run -->
```gb
import gebweb;
import io;

class PreferenceInput {
    @Assert.notBlank
    @Assert.regex("^(light|dark)$")
    string theme;
}

class Preferences {
    @Post("/preferences")
    func save(@Body PreferenceInput input): dict<string, any> {
        return {
            "status": 303,
            "headers": {
                "Location": "/preferences",
                "Set-Cookie": "theme=" + input.theme + "; Path=/; HttpOnly",
            },
            "body": "",
        };
    }

    @Get("/preferences")
    func show(gebweb.Request request): dict<string, any> {
        return {"theme": request.cookie("theme") ?? "light"};
    }
}

let client = gebweb.TestClient(gebweb.app([Preferences()]), {
    "cookieJar": true,
    "followRedirects": true,
});
let response = client.form("/preferences", {"theme": "dark"});
io.println(response.status);
io.println(response.text());
io.println(client.cookie("theme"));
```

```text
200
{"theme":"dark"}
dark
```

- **`cookieJar`** accepts `true` for a private jar or an existing
  `http.newCookieJar()` to share one.
- **`baseUrl`** defaults to `http://localhost/`; choose HTTPS when testing
  Secure cookies.
- **`client.cookie(name, path = "/")`** reads a cookie matching that URL.
- **`client.cookieJar()`** returns the native jar, creating one when needed.
- **`client.form(path, fields, headers = {})`** sends URL-encoded fields and adds
  no CSRF token. A list sends its name once for each item, also in
  `client.multipart`.
- **`client.submitForm(path, fields, headers = {})`** posts as a browser does; see
  [Posting forms](#posting-forms).

`followRedirects` follows same-origin 301/302/303/307/308 responses, up to
`maxRedirects` (default 10):

- A POST becomes GET for 301/302; 303 becomes GET except for HEAD. 307/308
  preserve method and body.
- External redirects are returned without dispatching another application, and
  direct foreign-origin URLs are rejected. This in-process client never makes
  outbound network calls.
- Schema checking, when enabled, checks intermediate responses too.

## Posting forms

`client.submitForm` posts a page's form as a browser does. It asks for HTML, keeps
cookies and sends the [CSRF](23-csrf.md) token:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Line {
    string sku;
    int quantity;
}

class OrderInput {
    string customer;
    bool gift;
    list<Line> lines;
}

@Controller("/orders")
class OrderController extends gebweb.Controller {
    @Post("")
    func create(gebweb.Form<OrderInput> form): any {
        if (!form.isValid()) {
            return form.errors();
        }
        return "${form.data().customer} ordered ${form.data().lines.length()}, gift: ${form.data().gift}";
    }
}

let client = gebweb.TestClient(gebweb.app([OrderController()]));
let response = client.submitForm("/orders", {
    "customer": "Mara",
    "gift": true,
    "lines": [{"sku": "A1", "quantity": 2}, {"sku": "B7", "quantity": 1}],
});
io.println(response.text());
```

```text
"Mara ordered 2, gift: true"
```

| Value | What is sent |
|-------|--------------|
| a dict | a field for each entry, such as `address.city` |
| a list | its name once for each item |
| a list of dicts | numbered rows, such as `lines[0].sku` |
| `true`, `false` | a ticked box; an unticked one, which sends nothing |
| `null` | a blank field |
| a `gebweb.UploadedFile` | a file; the post becomes multipart |

Give `_csrf` yourself to test a wrong token, and `headers` to replace `Accept` or
add others.

## Cookies and headers by hand

Without browser options, the client neither stores cookies nor follows
redirects. This is useful for asserting each response separately. Copy the cookie's
`name=value` pair into a later `Cookie` header yourself; do not send attributes
such as `Path` or `HttpOnly` back as request cookies:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/preferences")
class PreferenceController extends gebweb.Controller {
    @Post("/dark")
    func chooseDark(): gebweb.Response {
        return this.redirect("/preferences", 303)
            .withHeader("Set-Cookie", "theme=dark; Path=/; HttpOnly; SameSite=Lax");
    }

    @Get("")
    func show(gebweb.Request request): dict<string, any> {
        return {
            "theme": request.cookie("theme") ?? "light",
            "trace": request.header("X-Trace-Id") ?? "none",
        };
    }
}

let client = gebweb.TestClient(gebweb.app());
let redirect = client.post("/preferences/dark", null);
redirect.assertStatus(303);
string cookie = (redirect.headers["Set-Cookie"] as string).split(";")[0];

io.println(redirect.headers["Location"]);
io.println(client.get("/preferences").text());
io.println(
    client.request("GET", "/preferences", null, {"Cookie": cookie, "X-Trace-Id": "test-42"}).text()
);
```

Output:

```text
/preferences
{"theme":"light","trace":"none"}
{"theme":"dark","trace":"test-42"}
```

For multiple `Set-Cookie` values, inspect the list and send the needed
`name=value` pairs joined by `; `. For session authentication, obtain the
cookie from the real session flow rather than inventing a session id. Send
`Authorization` or `X-API-Key` through the same `request` headers for API auth;
see [Auth and permissions](08-auth.md). For a CSRF-protected write, also send
the matching token header or form field; see [CSRF](23-csrf.md).

## Multipart and binary bodies

`multipart(path, parts, extraHeaders)` constructs the boundary and
`Content-Type` header. A string part is a text field; a file part is a dict
with `filename`, `content` and optional `contentType` (default
`application/octet-stream`). File content can be a string or bytes:

<!-- doctest:run -->
```gb
import bytes;
import crypt;
import gebweb;
import io;

class UploadForm {
    string title;
}

class UploadReceipt {
    string title;
    string hash;

    func UploadReceipt(string title, string hash) {
        this.title = title;
        this.hash = hash;
    }
}

@Controller("/uploads")
class UploadController extends gebweb.Controller {
    @Post("")
    func upload(UploadForm form, dict<string, gebweb.UploadedFile> files): UploadReceipt {
        return UploadReceipt(form.title, crypt.sha256(files["file"].bytes()));
    }
}

let client = gebweb.TestClient(gebweb.app());
let content = bytes.fromHex("89504e470d0a1a0aff00");
let response = client.multipart(
    "/uploads",
    {
        "title": "binary fixture",
        "file": {"filename": "image.png", "contentType": "image/png", "content": content},
    },
    {}
);
response.assertStatus(200);
io.println(response.json()["title"]);
io.println(response.json()["hash"] == crypt.sha256(content));
```

Output:

```text
binary fixture
true
```

The hash comparison catches a byte-to-string conversion that could corrupt
non-UTF-8 content. For a raw binary or custom encoded request body, use
`request` with a bytes value and explicit content-type headers. See
[File uploads](12-file-uploads.md) for validation and storage policy.

## A database for each test

An app declares its database in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:notes.db"
```

A test builds the app with the same factory as the entry point and replaces
the connection's URL with the `connections` option of `gebweb.app`, which
wins over `DATABASE_URL` and the file. An in-memory SQLite database is
private to its app, so every case starts empty and no case sees another's
rows. The framework still opens, injects and closes the connection. This is
the shape `gebweb new` generates; put the app in `src/notes.gb`:

<!-- doctest:file notes.gb -->
```gb
module notes;
import db;
import gebweb;

@Controller("/notes")
export class NotesController {
    db.Connection conn;

    func NotesController(db.Connection conn) {
        this.conn = conn;
    }

    @Get("/count")
    func count(): dict<string, any> {
        return this.conn.queryOne("SELECT count(*) AS n FROM notes") as dict<string, any>;
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
```

The test creates the schema on the test connection before the first request:

<!-- doctest:file notes_test.gb -->
```gb
import gebweb;
import notes;
import test;

class NotesTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = notes.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.connection(this.app).exec("CREATE TABLE notes (body TEXT NOT NULL)");
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func startsEmpty(): void {
        this.assertEquals(0, this.client.get("/notes/count").json()["n"]);
    }
}

export func runNotesExample(): void {
    let example = NotesTest();
    example.setUp();
    example.startsEmpty();
}
```

<!-- doctest:run -->
```gb
import io;
import notes_test;

notes_test.runNotesExample();
io.println("notes test passed");
```

```text
notes test passed
```

`gebweb.shutdown` in `tearDown` closes the test connection. When
`GEBWEB_ENV` is `test`, `gebweb.app()` reads `.env.test` instead of
`.env.local`, and a `config/services_test.yaml` overlay can switch other
sections for the tests; see [Configuration](29-services-yaml.md).

## What needs a real server

`TestClient` does not exercise TLS, socket disconnects, HTTP chunking, browser
behavior or the WebSocket handshake. A WebSocket upgrade response is returned
without running the WebSocket handler. A live stream handler is not driven;
a buffered `@Sse` return is joined synchronously and can be checked in-process.
File responses are read into the client's body rather than streamed over a
socket.

Keep fast in-process tests for route behavior, real-backend integration tests
for persistence and services, and a few wire-level tests for critical flows.
A wire-level test must own its server, await readiness and close it explicitly;
do not coordinate with sleeps. See [WebSockets and SSE](11-websockets-and-sse.md)
for connection examples.

## Reference

- `gebweb.TestClient(app, opts = {}): TestClient`, where `opts.clientIp`
  defaults to `127.0.0.1` and `opts.transaction: true` runs the client's
  requests in a test transaction that `client.rollback()` discards (see
  [Transactions](06c-transactions.md#testing-with-rollback)), and
  `opts.validateSchemas: true` checks every response against the app's OpenAPI
  document. Build test rows with factories and seeders; see
  [Factories and seeders](06e-factories-and-seeders.md).
- Requests: `get`, `post`, `put`, `patch`, `delete`, `request`, `send`, `multipart`.
- Results: `TestResponse.status`, `headers`, `body`, `json()`, `text()`,
  `header(name)`, `assertStatus(want)`, `assertMatchesSchema()` and `profile()`.
- Runner: `geblang test tests/`; repeat with `--runtime=evaluator` to run on
  both runtimes.
