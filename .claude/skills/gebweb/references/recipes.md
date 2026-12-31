# Gebweb recipes

<!-- doctest:strict -->

Complete patterns for Gebweb 1.15.1, each tested on both Geblang backends.
They follow the manual's
[best practices](https://geblang.com/gebweb/docs/best-practices.html): typed
input at the boundary, decisions in services, SQL in repositories,
infrastructure in configuration, and one `build` function shared by the entry
point and the tests.

## A database-backed JSON API

An entity, a repository, a service with a business rule, and a transactional
controller. The configuration declares the database; tests swap in an
in-memory one.

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:tasks.db"
logger:
  level: warn
```

<!-- doctest:file tasks.gb -->
```gb
module tasks;
import gebweb;

@Entity("tasks")
export class Task {
    @Id
    ?int id = null;

    string title = "";

    int priority = 3;

    bool done = false;
}

export class NewTask {
    @Assert.notBlank
    @Assert.maxLength(200)
    string title;

    @Assert.range(min: 1, max: 5)
    int priority = 3;
}

export class TaskRepository extends gebweb.SqlRepository<Task> {
    func TaskRepository(gebweb.Database database) {
        parent(database, Task);
    }

    func open(): list<Task> {
        return this.query("select * from tasks where done = 0 order by priority, id");
    }
}

export class TaskService {
    TaskRepository repo;

    func TaskService(TaskRepository repo) {
        this.repo = repo;
    }

    func create(NewTask input): Task {
        if (this.repo.count({"done": false}) >= 3) {
            throw gebweb.conflict("too many open tasks");
        }
        let task = Task();
        task.title = input.title;
        task.priority = input.priority;
        return this.repo.save(task);
    }

    func complete(int id): Task {
        let task = this.repo.find(id);
        if (task == null) {
            throw gebweb.notFound("no task ${id}");
        }
        let found = task as Task;
        found.done = true;
        return this.repo.save(found);
    }
}

@Controller("/tasks")
export class TaskController extends gebweb.Controller {
    TaskService tasks;
    TaskRepository repo;

    func TaskController(TaskService tasks, TaskRepository repo) {
        parent();
        this.tasks = tasks;
        this.repo = repo;
    }

    @Get("")
    func list(): list<Task> {
        return this.repo.open();
    }

    @Post("")
    @Transactional
    func create(@Body NewTask input): gebweb.Response {
        let task = this.tasks.create(input);
        return this.created(task, "/tasks/${task.id}");
    }

    @Post("/{id}/done")
    @Transactional
    func complete(int id): Task {
        return this.tasks.complete(id);
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let app = gebweb.app([], opts);
    gebweb.connection(app).migrate([
        {
            "id": "001_tasks",
            "sql": "CREATE TABLE tasks (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, priority INTEGER NOT NULL, done INTEGER NOT NULL)",
        },
    ]);
    return app;
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import tasks;

let app = tasks.build({"connections": {"default": "sqlite::memory:"}});
let client = gebweb.TestClient(app);
client.post("/tasks", {"title": "Write docs", "priority": 2});
client.post("/tasks", {"title": "Ship", "priority": 1});
io.println(client.get("/tasks").text());
io.println(client.post("/tasks/2/done", {}).json()["done"]);
client.post("/tasks", {"title": "Review"});
client.post("/tasks", {"title": "Plan"});
let full = client.post("/tasks", {"title": "One more"});
io.println("${full.status} ${full.json()["detail"]}");
io.println(client.post("/tasks/9/done", {}).status);
io.println(client.post("/tasks", {"title": "", "priority": 7}).json()["errors"].length());
gebweb.shutdown(app);
```

```text
[{"done":false,"id":2,"priority":1,"title":"Ship"},{"done":false,"id":1,"priority":2,"title":"Write docs"}]
true
409 too many open tasks
404
2
```

In the project, `src/app.gb` would import `tasks` and `src/main.gb` would
call `gebweb.cli(app.build(), {...})`; the schema would usually live in
`migrations/` and be applied with `gebweb migrate up`.

## A server-rendered form with CSRF and flash

A form drawn from its input class, shown again with its errors when the post is
invalid, and a redirect with a flash message when it is valid. The CSRF secret comes from the environment (a `.env` file here; real
environment variables in production).

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
session:
  driver: memory
csrf:
  secret: "%env(CSRF_SECRET)%"
logger:
  level: warn
```

<!-- doctest:file .env -->
```text
CSRF_SECRET=example-only-csrf-secret-for-tests
```

<!-- doctest:file templates/signup.html -->
```html
{% for message in flashes.success %}<p>{{ message }}</p>{% endfor %}
{{ renderForm(form, "Sign up") }}
```

<!-- doctest:file signup.gb -->
```gb
module signup;
import gebweb;

class SignupInput {
    @Assert.notBlank
    @Assert.email
    string email;
}

@Controller("/signup")
export class SignupController extends gebweb.Controller {
    @Get("")
    func page(gebweb.Request request, gebweb.Form<SignupInput> form): any {
        return this.view(request, "signup.html", {"form": form});
    }

    @Post("")
    func submit(gebweb.Request request, gebweb.Form<SignupInput> form): any {
        if (!form.isValid()) {
            return this.page(request, form);
        }
        return this.redirectWithFlash(
            request,
            "/signup",
            "success",
            "Welcome, ${form.data().email}!"
        );
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app();
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import signup;

let client = gebweb.TestClient(signup.build(), {"cookieJar": true});

let forged = client.form("/signup", {"email": "ada@example.com"});
io.println("${forged.status} ${forged.text()}");

let invalid = client.submitForm("/signup", {"email": "nope"});
io.println("${invalid.status} ${invalid.text().contains("must be a valid email")}");

let done = client.submitForm("/signup", {"email": "ada@example.com"});
io.println("${done.status} ${done.headers["Location"]}");
io.println(client.get("/signup").text().split("\n")[0]);
```

```text
403 CSRF token invalid
422 true
303 /signup
<p>Welcome, ada@example.com!</p>
```

The handler sees an invalid form only when a browser posts it (`Accept` prefers
`text/html`); JSON clients get a 422. A handler that takes `SignupInput` directly
is not called for an invalid form: a browser with a session is redirected back
(303) and the next view has `old.<field>` and `errors.<field>`. See
[forms](https://geblang.com/gebweb/docs/forms.html),
[drawing forms](https://geblang.com/gebweb/docs/drawing-forms.html) and
[form redirects](https://geblang.com/gebweb/docs/form-redirects.html).

## A background job

The request enqueues durable work and returns 202; a worker runs it later.
The handler's effect is idempotent, because a job can run more than once.

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite:jobs.db"
jobs:
  pollIntervalMs: 1
logger:
  level: warn
```

<!-- doctest:file reports.gb -->
```gb
module reports;
import db;
import gebweb;

class ReportRequest {
    @Assert.notBlank
    string month;
}

@Tag("job.handler")
export class ReportJobs {
    db.Connection conn;

    func ReportJobs(db.Connection conn) {
        this.conn = conn;
    }

    @Job("report.build", unique: "$payload.month")
    func build(gebweb.Job job): void {
        string month = job.payload["month"] as string;
        this.conn.exec("INSERT OR IGNORE INTO reports (month, status) VALUES (?, 'ready')", month);
    }
}

@Controller("/reports")
export class ReportController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func ReportController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Post("")
    func request(@Body ReportRequest body): gebweb.Response {
        string id = gebweb.enqueue(this.app, "report.build", {"month": body.month});
        return this.accepted({"job": id});
    }
}

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let app = gebweb.app([], opts);
    gebweb.connection(app).migrate([
        {
            "id": "001_reports",
            "sql": "CREATE TABLE reports (month TEXT PRIMARY KEY, status TEXT NOT NULL)",
        },
    ]);
    return app;
}

export func main(list<string> args): int {
    return gebweb.workerCli(build(), args);
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import reports;

let app = reports.build({"connections": {"default": "sqlite::memory:"}});
let client = gebweb.TestClient(app);
let first = client.post("/reports", {"month": "2026-11"});
let again = client.post("/reports", {"month": "2026-11"});
io.println("${first.status} ${first.json()["job"] == again.json()["job"]}");
let count = func(): any { return gebweb.connection(app).queryOne("SELECT count(*) AS n FROM reports")["n"]; };
io.println(count());
gebweb.runWorker(app, {"drainOnce": true});
io.println(count());
gebweb.shutdown(app);
```

```text
202 true
0
1
```

- `unique:` deduplicates while a job with the same key is active, so the
  second request returns the same job id.
- In production the HTTP process and the worker build the same app: run
  `gebweb worker --entry reports` (the module's exported `main` hands its
  arguments to `gebweb.workerCli`). `gebweb worker --entry reports dlq list`
  shows dead letters.
- Inside a `@Transactional` request on the queue's connection, `enqueue`
  commits or rolls back with the request's writes.

Manual: [background-jobs](https://geblang.com/gebweb/docs/background-jobs.html).

## JWT login and protected routes

A login route verifies a password hash and issues a short-lived token; `@Auth`
routes receive the account. The signing key and the hash are parameters that
production fills from secrets (`%secret(JWT_SECRET)%`) or the environment.

<!-- doctest:file config/services.yaml -->
```yaml
logger:
  level: warn
```

<!-- doctest:file accounts.gb -->
```gb
module accounts;
import crypt;
import gebweb;

export class Account {
    string username;
    string role;

    func Account(string username, string role) {
        this.username = username;
        this.role = role;
    }
}

class Login {
    @Assert.notBlank
    string username;

    @Assert.notBlank
    string password;
}

@Controller("/auth")
export class AuthController extends gebweb.Controller {
    string key;
    string hash;

    func AuthController(@Param("auth.key") string key, @Param("auth.hash") string hash) {
        parent();
        this.key = key;
        this.hash = hash;
    }

    @Post("/login")
    func login(@Body Login body): dict<string, any> {
        if (body.username != "ada" || !crypt.passwordVerify(body.password, this.hash)) {
            this.unauthorized("invalid credentials");
        }
        let claims = {"sub": body.username, "role": "admin", "iss": "accounts"};
        return {"token": gebweb.jwtIssue(this.key, claims, 900)};
    }
}

@Controller("/me")
export class MeController extends gebweb.Controller {
    @Get("")
    @Auth
    func show(Account account): Account {
        return account;
    }

    @Get("/admin")
    @RequiresRole("admin")
    func admin(Account account): dict<string, any> {
        return {"admin": account.username};
    }
}

export func build(string key, string hash): gebweb.GebwebApp {
    let app = gebweb.app([], {"docs": false});
    gebweb.parameter(app, "auth.key", key);
    gebweb.parameter(app, "auth.hash", hash);
    let fromClaims = func(dict<string, any> claims): ?any {
        return Account(claims["sub"] as string, claims["role"] as string);
    };
    gebweb.useAuth(app, Account, [
        gebweb.jwtAuthenticator(key, fromClaims, {"allowedAlgs": ["HS256"], "issuer": "accounts"}),
    ]);
    gebweb.useRoleExtractor(app, func(any user): list<string> { return [(user as Account).role]; });
    return app;
}
```

<!-- doctest:run -->
```gb
import accounts;
import crypt;
import gebweb;
import io;
import secrets;

let app = accounts.build(secrets.randomBase64(48), crypt.passwordHash("correct horse"));
let client = gebweb.TestClient(app);
io.println(client.get("/me").status);
io.println(client.post("/auth/login", {"username": "ada", "password": "wrong"}).status);
let token = client.post("/auth/login", {"username": "ada", "password": "correct horse"}).json()["token"];
let auth = {"Authorization": "Bearer ${token}"};
io.println(client.request("GET", "/me", null, auth).text());
io.println(client.request("GET", "/me/admin", null, auth).text());
io.println(client.request("GET", "/me", null, {"Authorization": "Bearer nonsense"}).status);
```

```text
401
401
{"role":"admin","username":"ada"}
{"admin":"ada"}
401
```

- `allowedAlgs` is required. For RS256/ES256 tokens sign with a private PEM
  and `{"alg": "RS256", "kid": ...}`, verify with the public key, and publish
  it with a `jwks` section.
- A real resolver loads the account and returns `null` for a disabled or
  deleted one, so a valid token for a removed account is rejected.
- The same chain can be configured with an `auth` section naming the user
  class and a `JwtUserResolver` class; see
  [authentication](https://geblang.com/gebweb/docs/authentication.html).
