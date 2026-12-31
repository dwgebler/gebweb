# Tutorial: a team task board

<!-- doctest:strict -->
<!-- doctest:package board -->

This tutorial builds a JSON API for a team task board and a small TypeScript
page that uses it. People create accounts, sign in for an access token,
create teams and add members, and keep tasks in three columns. A task with a
due date sends its creator a reminder the day before. As in the
[event-booking tutorial](38-tutorial-event-booking.md), configuration does the
wiring and the code is controllers, entities, repositories and one policy.

The API covers:

- accounts and sign-in that issues a signed token (JWT);
- teams and members, with a policy that keeps each team's tasks to its members;
- task create, read, update and delete with validation;
- cursor pagination over a team's tasks;
- an OpenAPI document generated from the handlers;
- a background job that emails due-date reminders;
- a TypeScript page, built by the asset pipeline, that lists, adds and moves
  tasks with `fetch`.

It targets Geblang 1.57.0 or later and Gebweb 1.20.0. Read
[Getting started](01-getting-started.md) and [Configuration](29-services-yaml.md)
first.

## Start from the API template

```sh
gebweb new board --type api
cd board
```

The template gives a JSON API with a database, request ids, security headers,
health endpoints and a test suite. Its modules sit under the `board`
namespace, grouped by concern in `src/domain/`, `src/storage/` and
`src/web/`, with tests in `tests/`; see [Project layout](01a-project-layout.md).
Delete its example code (`src/domain/widget.gb`,
`src/storage/widget_repository.gb`, `src/web/widget_controller.gb`,
`src/web/audit_middleware.gb` and `migrations/001_create_widgets.sql`); this tutorial writes its own.

The page at the end is TypeScript, so add an `assets` block to `geblang.yaml`.
`gebweb build` and `gebweb dev` compile `assets/app.ts` into
`build/assets/app.js`; see [Asset pipeline](26-assets.md#build-pipeline-and-bundling):

```yaml
assets:
  sourceDir: assets
  outDir: build/assets
  entryPoints:
    - app.ts
```

## Choose the credential

[Authentication](08-auth.md) matches the credential to the client: sessions
for a server-rendered browser app, signed bearer tokens for an API, API keys
for service accounts. This API's clients are people using the page or a script
on their behalf, so it uses bearer tokens, as
[Building authentication](40-authentication.md) does: `POST /auth/token`
checks an email and password and returns a short-lived JWT, and every other
request sends it in the `Authorization` header.

The app both issues and checks its tokens, so a shared secret (HS256) is
enough; an RSA key pair is for when another service verifies them. The page
keeps the token in memory, not in `localStorage`, and because no cookie
carries it, the API needs no CSRF protection.

## Configure the services

<!-- doctest:file config/services.yaml -->
```yaml
database:
  txLock: immediate
requestContext: {}
security: {}
health: {}
views:
  dir: templates
staticAssets:
  dir: build/assets
mailer:
  url: "log:"
  from: "Board <board@example.test>"
jobs:
  inProcessWorker: true
parameters:
  jwt.secret: "%env(JWT_SECRET)%"
auth:
  user: Member
  jwt:
    key: "%jwt.secret%"
    alg: HS256
    issuer: board
    resolver: MemberClaims
```

- `database` opens the default connection from `DATABASE_URL`. `txLock:
  immediate` makes SQLite transactions take the write lock when they start,
  which the job queue needs when it shares the file with requests.
- `views` and `staticAssets` serve the board page and its compiled script.
- `mailer` prints messages to the console in development; set `MAILER_URL` in
  production.
- `jobs` turns on the database-backed job queue. `inProcessWorker` runs the
  worker inside the server process once it listens, which suits a single
  instance; see [Background jobs](18-background-jobs.md#in-process-worker).
- `parameters` names the signing secret once, so the token endpoint and the
  authenticator read the same value.
- `auth` names the user class handlers receive, and `jwt` configures the
  authenticator: the key, the one accepted algorithm, the expected issuer and
  `MemberClaims`, the class that turns verified claims into a member. See
  [Building authentication](40-authentication.md#configuration).

The secret comes from `.env`, which real environment variables override. Use
a long random value, and keep the file out of version control:

<!-- doctest:file .env -->
```sh
GEBWEB_PORT=8080
DATABASE_URL=sqlite:./app.db
JWT_SECRET=replace-with-a-long-random-value-0123456789abcdef
```

## Create the schema

<!-- doctest:file migrations/001_create_board_schema.sql -->
```sql
-- +gebweb up
CREATE TABLE members (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    email VARCHAR(255) NOT NULL UNIQUE,
    name VARCHAR(100) NOT NULL,
    password_hash VARCHAR(255) NOT NULL
);
CREATE TABLE teams (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name VARCHAR(100) NOT NULL
);
CREATE TABLE memberships (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    team_id INTEGER NOT NULL REFERENCES teams (id),
    member_id INTEGER NOT NULL REFERENCES members (id),
    role VARCHAR(10) NOT NULL,
    UNIQUE (team_id, member_id)
);
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    team_id INTEGER NOT NULL REFERENCES teams (id),
    title VARCHAR(200) NOT NULL,
    status VARCHAR(10) NOT NULL DEFAULT 'todo',
    due_on VARCHAR(10),
    created_by INTEGER NOT NULL REFERENCES members (id)
);

-- +gebweb down
DROP TABLE tasks;
DROP TABLE memberships;
DROP TABLE teams;
DROP TABLE members;
```

Apply it with `gebweb migrate up`. The job queue creates its own tables when
the app starts.

## Members and tokens

<!-- doctest:file domain/members.gb -->
```gb
module board.domain.members;
import crypt;
import gebweb;

@Entity("members")
export class Member {
    @Id
    ?int id = null;

    string email = "";

    string name = "";

    string passwordHash = "";
}

export class Profile {
    int id;
    string email;
    string name;

    func Profile(Member member) {
        this.id = member.id as int;
        this.email = member.email;
        this.name = member.name;
    }
}

export class NewMember {
    @Assert.email
    string email;

    @Assert.notBlank
    @Assert.maxLength(100)
    string name;

    @Assert.minLength(10)
    string password;
}

export class Credentials {
    string email;
    string password;
}

export class MemberRepository extends gebweb.SqlRepository<Member> {
    func MemberRepository(gebweb.Database database) {
        parent(database, Member);
    }

    func findByEmail(string email): ?Member {
        return this.findOneBy({"email": email.trim().lower()});
    }

    func register(NewMember input): Member {
        let member = Member();
        member.email = input.email.trim().lower();
        member.name = input.name.trim();
        member.passwordHash = crypt.passwordHash(input.password);
        return this.insert(member);
    }
}

export class MemberClaims implements gebweb.JwtUserResolver {
    MemberRepository members;

    func MemberClaims(MemberRepository members) {
        this.members = members;
    }

    func fromClaims(dict<string, any> claims): ?any {
        return this.members.find(claims["sub"]);
    }
}
```

`Member` maps the table, and `Profile` is what the API returns for a member,
so the password hash never leaves the server. `MemberClaims` implements
`gebweb.JwtUserResolver`: the authenticator verifies the token's signature,
expiry and issuer, then calls `fromClaims` to load the member named by `sub`.
A deleted member's token stops working at once.

<!-- doctest:file web/auth_controller.gb -->
```gb
module board.web.auth_controller;
import board.domain.members as members;
import crypt;
import gebweb;
import gebweb.errors as errors;
import http;

@Controller("")
export class AuthController extends gebweb.Controller {
    members.MemberRepository members;
    string secret;

    func AuthController(members.MemberRepository members, @Param("jwt.secret") string secret) {
        parent();
        this.members = members;
        this.secret = secret;
    }

    @Post("/members")
    @Summary("Create an account")
    @ApiResponse(201, "Created", schema: members.Profile)
    func register(@Body members.NewMember input): gebweb.Response {
        if (this.members.findByEmail(input.email) != null) {
            throw errors.ConflictError("that address already has an account");
        }
        let member = this.members.register(input);
        return this.created(members.Profile(member), "/me");
    }

    @Post("/auth/token")
    @Summary("Exchange an email and password for an access token")
    func token(@Body members.Credentials input): http.Response {
        let member = this.members.findByEmail(input.email);
        if (member == null || !crypt.passwordVerify(input.password, (member as members.Member).passwordHash)) {
            throw errors.UnauthorizedError("invalid email or password");
        }
        string token = gebweb.jwtIssue(
            this.secret,
            {"sub": (member as members.Member).id as string, "iss": "board"},
            3600
        );
        return http.response({
            "status": 200,
            "headers": {"Cache-Control": "no-store"},
            "body": {"access_token": token, "token_type": "Bearer", "expires_in": 3600},
        });
    }

    @Get("/me")
    @Auth
    @Summary("The signed-in member")
    func me(members.Member member): members.Profile {
        return members.Profile(member);
    }
}
```

- `@Param("jwt.secret")` injects the parameter from the configuration.
- `gebweb.jwtIssue` signs the claims with an expiry an hour ahead. The token
  says only who the member is; what they may do is decided on each request.
- `Cache-Control: no-store` keeps the token out of caches.
- A wrong email and a wrong password get the same 401, so the endpoint does
  not reveal which addresses have accounts.

## Teams and the membership policy

<!-- doctest:file domain/teams.gb -->
```gb
module board.domain.teams;
import board.domain.members as members;
import gebweb;

@Entity("teams")
export class Team {
    @Id
    ?int id = null;

    string name = "";
}

export class NewTeam {
    @Assert.notBlank
    @Assert.maxLength(100)
    string name;
}

export class Invitation {
    @Assert.email
    string email;
}

export class TeamRepository extends gebweb.SqlRepository<Team> {
    func TeamRepository(gebweb.Database database) {
        parent(database, Team);
    }

    func forMember(int memberId): list<Team> {
        return this.query(
            "SELECT t.* FROM teams t JOIN memberships m ON m.team_id = t.id WHERE m.member_id = ? ORDER BY t.name, t.id",
            memberId
        );
    }

    func roleOf(int teamId, int memberId): ?string {
        let row = this.database.queryOne(
            "SELECT role FROM memberships WHERE team_id = ? AND member_id = ?",
            teamId,
            memberId
        );
        return row == null ? null : (row as dict<string, any>)["role"] as string;
    }

    func addMember(int teamId, int memberId, string role): void {
        this.database.exec(
            "INSERT INTO memberships (team_id, member_id, role) VALUES (?, ?, ?)",
            teamId,
            memberId,
            role
        );
    }

    func create(NewTeam input, int ownerId): Team {
        let team = Team();
        team.name = input.name.trim();
        let saved = this.insert(team);
        this.addMember(saved.id as int, ownerId, "owner");
        return saved;
    }
}

export class TeamPolicy {
    TeamRepository teams;

    func TeamPolicy(TeamRepository teams) {
        this.teams = teams;
    }

    @Policy("Team")
    func view(members.Member member, Team team): bool {
        return this.teams.roleOf(team.id as int, member.id as int) != null;
    }

    @Policy("Team")
    func manage(members.Member member, Team team): bool {
        return this.teams.roleOf(team.id as int, member.id as int) == "owner";
    }
}
```

`TeamPolicy` holds the authorization rules. Each `@Policy("Team")` method
answers one question about a member and a team, and the framework finds the
class when its module is loaded; see
[Authorization policies](08a-authorization-policies.md#authorization-policies). Every member of
a team may `view` it; only its owner may `manage` it.

<!-- doctest:file web/team_controller.gb -->
```gb
module board.web.team_controller;
import board.domain.members as members;
import board.domain.teams as teams;
import gebweb;
import gebweb.errors as errors;

@Controller("/teams")
@Auth
export class TeamController extends gebweb.Controller {
    gebweb.GebwebApp app;
    teams.TeamRepository teams;
    members.MemberRepository members;

    func TeamController(gebweb.GebwebApp app, teams.TeamRepository teams, members.MemberRepository members) {
        parent();
        this.app = app;
        this.teams = teams;
        this.members = members;
    }

    @Get("")
    @Summary("Teams the signed-in member belongs to")
    func list(members.Member member): list<teams.Team> {
        return this.teams.forMember(member.id as int);
    }

    @Post("")
    @Transactional
    @Summary("Create a team owned by the signed-in member")
    @ApiResponse(201, "Created", schema: teams.Team)
    func create(members.Member member, @Body teams.NewTeam input): gebweb.Response {
        let team = this.teams.create(input, member.id as int);
        return this.created(team, "/teams/${team.id}");
    }

    @Post("/{id}/members")
    @Summary("Add a member to a team; owners only")
    @ApiResponse(201, "Added", schema: members.Profile)
    func invite(gebweb.Request request, int id, @Body teams.Invitation input): gebweb.Response {
        let team = this.teams.find(id);
        if (team == null) {
            this.notFound("no team ${id}");
        }
        gebweb.authorize(this.app, request, "manage", team);
        let invitee = this.members.findByEmail(input.email);
        if (invitee == null) {
            this.notFound("no member with that address");
        }
        let added = invitee as members.Member;
        if (this.teams.roleOf(id, added.id as int) != null) {
            throw errors.ConflictError("already a member of this team");
        }
        this.teams.addMember(id, added.id as int, "member");
        return this.created(members.Profile(added), "/teams/${id}");
    }
}
```

`@Auth` on the class protects every route in it. `create` is
`@Transactional`, so the team and its owner's membership are written
together or not at all. `invite` loads the team first, so an unknown id is a
404, then calls `gebweb.authorize`, which answers 403 when the policy says no.

## Tasks

<!-- doctest:file domain/tasks.gb -->
```gb
module board.domain.tasks;
import gebweb;
import gebweb.errors as errors;
import gebweb.repository as repository;
import re;

export enum Status: string {
    Todo = "todo",
    Doing = "doing",
    Done = "done"
}

@Entity("tasks")
export class Task {
    @Id
    ?int id = null;

    int teamId = 0;

    string title = "";

    Status status = Status.Todo;

    ?string dueOn = null;

    int createdBy = 0;
}

export class NewTask {
    @Assert.notBlank
    @Assert.maxLength(200)
    string title;

    @Assert.date
    ?string dueOn = null;
}

export class TaskChange {
    @Assert.length(min: 1, max: 200)
    ?string title = null;

    ?Status status = null;
}

export class TaskRepository extends gebweb.SqlRepository<Task> {
    func TaskRepository(gebweb.Database database) {
        parent(database, Task);
    }

    func add(int teamId, int memberId, NewTask input): Task {
        let task = Task();
        task.teamId = teamId;
        task.title = input.title.trim();
        task.dueOn = input.dueOn;
        task.createdBy = memberId;
        return this.insert(task);
    }

    /* Keyset paging: the cursor is the last id the client saw, so pages stay stable while tasks are added. */
    func page(int teamId, repository.Cursor cursor): repository.CursorPage<Task> {
        string after = "";
        try {
            after = repository.decodeCursor(cursor.after);
        } catch (Error e) {
            throw errors.BadRequestError("malformed cursor");
        }
        if (after != "" && !re.test("^[0-9]+$", after)) {
            throw errors.BadRequestError("malformed cursor");
        }
        list<Task> rows = this.query(
            "SELECT * FROM tasks WHERE team_id = ? AND id > ? ORDER BY id LIMIT ?",
            teamId,
            after == "" ? 0 : after.toInt(),
            cursor.size + 1
        );
        if (rows.length() <= cursor.size) {
            return repository.CursorPage<Task>(rows, null);
        }
        list<Task> items = rows.slice(0, cursor.size);
        return repository.CursorPage<Task>(
            items,
            repository.encodeCursor((items[cursor.size - 1].id as int).toString())
        );
    }
}
```

- `Status` is a string-backed enum. JSON carries its value (`"todo"`), the
  database column stores the same value, and a request with any other value
  is a 400.
- `NewTask` and `TaskChange` are the request bodies. `@Assert` rules run
  before the handler, and a body that breaks them gets a 422 listing every
  failing field; see [Validation](05-validation.md). `TaskChange` fields are
  optional, so a client sends only what it changes.
- `page` is keyset pagination. The cursor is the last id of the page, encoded
  so clients treat it as opaque; the next page starts after it, so tasks added
  meanwhile do not shift the pages. Asking for one row more than the page
  shows whether another page follows. See
  [Cursor pagination](06-repositories.md#cursor-pagination).

## Due-date reminders

<!-- doctest:file background/reminders.gb -->
```gb
module board.background.reminders;
import board.domain.members as members;
import board.domain.tasks as tasks;
import datetime;
import gebweb;

export class TaskDue extends gebweb.Mailable {
    tasks.Task task;

    func TaskDue(string to, tasks.Task task) {
        parent();
        this.to = to;
        this.task = task;
    }

    func subject(): string {
        return "Due tomorrow: " + this.task.title;
    }

    func template(): string {
        return "emails/task_due.html";
    }

    func context(): dict<string, any> {
        return {"task": this.task};
    }
}

/** Queues the reminder for the day before the task is due. */
export func schedule(gebweb.GebwebApp app, tasks.Task task): void {
    int dueAt = datetime.parse(task.dueOn as string, "date");
    gebweb.enqueue(app, "taskDue", {"taskId": task.id}, {"runAt": dueAt - 86400});
}

@Tag("job.handler")
export class DueReminders {
    gebweb.GebwebApp app;
    tasks.TaskRepository tasks;
    members.MemberRepository members;

    func DueReminders(gebweb.GebwebApp app, tasks.TaskRepository tasks, members.MemberRepository members) {
        this.app = app;
        this.tasks = tasks;
        this.members = members;
    }

    @Job("taskDue", unique: "$payload.taskId")
    func remind(gebweb.Job job): void {
        let task = this.tasks.find(job.payload["taskId"]);
        if (task == null || (task as tasks.Task).status == tasks.Status.Done) {
            return;
        }
        let due = task as tasks.Task;
        let creator = this.members.find(due.createdBy) as members.Member;
        gebweb.send(this.app, TaskDue(creator.email, due));
    }
}
```

<!-- doctest:file templates/emails/task_due.html -->
```html
<p>{{ task.title }} is due on {{ task.dueOn }}.</p>
```

`schedule`, which the task routes call when a task has a due date, queues a `taskDue` job to run at the start of the day before the
due date. The `@Tag("job.handler")` class is found by discovery and built
through DI. Its `@Job` method runs in the worker: it reloads the task, skips
one that was deleted or finished in the meantime, and mails the creator.
`unique` keeps one pending reminder per task. See
[Background jobs](18-background-jobs.md#enqueuing-and-handlers) and
[Mail](20-mailer.md).

## Task routes

<!-- doctest:file web/task_controller.gb -->
```gb
module board.web.task_controller;
import board.background.reminders as reminders;
import board.domain.members as members;
import board.domain.tasks as tasks;
import board.domain.teams as teams;
import gebweb;
import gebweb.errors as errors;
import gebweb.repository as repository;

@Controller("")
@Auth
export class TaskController extends gebweb.Controller {
    gebweb.GebwebApp app;
    teams.TeamRepository teams;
    tasks.TaskRepository tasks;

    func TaskController(gebweb.GebwebApp app, teams.TeamRepository teams, tasks.TaskRepository tasks) {
        parent();
        this.app = app;
        this.teams = teams;
        this.tasks = tasks;
    }

    /* Load, then authorize: a missing team is a 404 and someone else's team a 403. */
    func team(gebweb.Request request, int id): teams.Team {
        let team = this.teams.find(id);
        if (team == null) {
            this.notFound("no team ${id}");
        }
        gebweb.authorize(this.app, request, "view", team);
        return team as teams.Team;
    }

    func task(gebweb.Request request, int id): tasks.Task {
        let task = this.tasks.find(id);
        if (task == null) {
            this.notFound("no task ${id}");
        }
        this.team(request, (task as tasks.Task).teamId);
        return task as tasks.Task;
    }

    @Get("/teams/{teamId}/tasks")
    @Summary("A page of the team's tasks, oldest first")
    func list(gebweb.Request request, int teamId, @QueryParam string after = "", @QueryParam int limit = 20): repository.CursorPage<tasks.Task> {
        this.team(request, teamId);
        if (limit < 1 || limit > 100) {
            throw errors.BadRequestError("limit must be between 1 and 100");
        }
        return this.tasks.page(teamId, repository.makeCursor(after, limit, ""));
    }

    @Post("/teams/{teamId}/tasks")
    @Transactional
    @Summary("Add a task to the team")
    @ApiResponse(201, "Created", schema: tasks.Task)
    func create(gebweb.Request request, members.Member member, int teamId, @Body tasks.NewTask input): gebweb.Response {
        this.team(request, teamId);
        let task = this.tasks.add(teamId, member.id as int, input);
        if (task.dueOn != null) {
            reminders.schedule(this.app, task);
        }
        return this.created(task, "/tasks/${task.id}");
    }

    @Get("/tasks/{id}")
    @Summary("One task")
    func show(gebweb.Request request, int id): tasks.Task {
        return this.task(request, id);
    }

    @Patch("/tasks/{id}")
    @Summary("Rename a task or move it to another column")
    func update(gebweb.Request request, int id, @Body tasks.TaskChange change): tasks.Task {
        let task = this.task(request, id);
        if (change.title != null) {
            task.title = (change.title as string).trim();
        }
        if (change.status != null) {
            task.status = change.status as tasks.Status;
        }
        return this.tasks.save(task);
    }

    @Delete("/tasks/{id}")
    @Summary("Delete a task")
    @ApiResponse(204, "Deleted")
    func remove(gebweb.Request request, int id): gebweb.Response {
        this.tasks.delete(this.task(request, id));
        return this.noContent();
    }
}
```

Every task route checks the task's team with the same `view` policy, so a
member of one team cannot read, move or delete another team's tasks.
`@QueryParam` parameters with defaults make `after` and `limit` optional and
appear in the OpenAPI document. `create` queues the reminder in the same
transaction as the task: if the insert fails, no reminder is left behind.

## The board page

The page is one template and one script. The controller only renders the
template:

<!-- doctest:file web/page_controller.gb -->
```gb
module board.web.page_controller;
import gebweb;

@Controller("")
export class PageController extends gebweb.Controller {
    @Get("/")
    @Summary("The board page")
    func board(gebweb.Request request): gebweb.Response {
        return this.view(request, "board.html", {});
    }
}
```

<!-- doctest:file templates/board.html -->
```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Board</title>
</head>
<body>
  <form id="sign-in">
    <input name="email" type="email" placeholder="Email" required>
    <input name="password" type="password" placeholder="Password" required>
    <button>Sign in</button>
  </form>
  <main id="board" hidden>
    <select id="team"></select>
    <form id="new-task">
      <input name="title" placeholder="New task" maxlength="200" required>
      <input name="dueOn" type="date">
      <button>Add</button>
    </form>
    <section data-status="todo"><h2>To do</h2><ul></ul></section>
    <section data-status="doing"><h2>Doing</h2><ul></ul></section>
    <section data-status="done"><h2>Done</h2><ul></ul></section>
  </main>
  <p id="error" role="alert"></p>
  <script src="{{ 'app.js' | asset }}"></script>
</body>
</html>
```

The `asset` filter turns `app.js` into its fingerprinted URL. The script
signs in, lists the member's teams, and draws the selected team's tasks into
the three columns, following `nextCursor` until the last page. The arrow
buttons move a task with `PATCH`, and the form adds one with `POST`. Text goes
into the page with `textContent`, never as HTML:

<!-- doctest:file assets/app.ts -->
```ts
type Status = "todo" | "doing" | "done";
type Team = { id: number; name: string };
type Task = { id: number; teamId: number; title: string; status: Status; dueOn: string | null };
type Page<T> = { items: T[]; nextCursor: string | null };

const columns: Status[] = ["todo", "doing", "done"];
let token = "";

async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (token !== "") {
    headers["Authorization"] = `Bearer ${token}`;
  }
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  const response = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    const problem = await response.json().catch(() => ({}));
    const first = problem.errors?.[0];
    throw new Error(first ? `${first.field} ${first.message}` : problem.detail ?? response.statusText);
  }
  return (response.status === 204 ? undefined : await response.json()) as T;
}

async function allTasks(teamId: number): Promise<Task[]> {
  const tasks: Task[] = [];
  let after = "";
  do {
    const page = await api<Page<Task>>("GET", `/teams/${teamId}/tasks?limit=100&after=${encodeURIComponent(after)}`);
    tasks.push(...page.items);
    after = page.nextCursor ?? "";
  } while (after !== "");
  return tasks;
}

function element<T extends HTMLElement>(selector: string): T {
  return document.querySelector(selector) as T;
}

function moveButton(task: Task, label: string, to: Status): HTMLButtonElement {
  const button = document.createElement("button");
  button.textContent = label;
  button.addEventListener("click", () => run(async () => {
    await api<Task>("PATCH", `/tasks/${task.id}`, { status: to });
    await render();
  }));
  return button;
}

async function render(): Promise<void> {
  const teamId = Number(element<HTMLSelectElement>("#team").value);
  for (const status of columns) {
    element<HTMLUListElement>(`section[data-status="${status}"] ul`).replaceChildren();
  }
  for (const task of await allTasks(teamId)) {
    const item = document.createElement("li");
    item.textContent = task.dueOn === null ? task.title : `${task.title} (due ${task.dueOn})`;
    const index = columns.indexOf(task.status);
    if (index > 0) {
      item.append(moveButton(task, "<", columns[index - 1]));
    }
    if (index < columns.length - 1) {
      item.append(moveButton(task, ">", columns[index + 1]));
    }
    element<HTMLUListElement>(`section[data-status="${task.status}"] ul`).append(item);
  }
}

async function run(work: () => Promise<void>): Promise<void> {
  const error = element<HTMLParagraphElement>("#error");
  error.textContent = "";
  try {
    await work();
  } catch (failure) {
    error.textContent = (failure as Error).message;
  }
}

element<HTMLFormElement>("#sign-in").addEventListener("submit", (event) => {
  event.preventDefault();
  const form = new FormData(event.target as HTMLFormElement);
  run(async () => {
    const issued = await api<{ access_token: string }>("POST", "/auth/token", {
      email: form.get("email"),
      password: form.get("password"),
    });
    token = issued.access_token;
    const select = element<HTMLSelectElement>("#team");
    for (const team of await api<Team[]>("GET", "/teams")) {
      select.append(new Option(team.name, String(team.id)));
    }
    element<HTMLFormElement>("#sign-in").hidden = true;
    element<HTMLElement>("#board").hidden = false;
    await render();
  });
});

element<HTMLSelectElement>("#team").addEventListener("change", () => run(render));

element<HTMLFormElement>("#new-task").addEventListener("submit", (event) => {
  event.preventDefault();
  const formElement = event.target as HTMLFormElement;
  const form = new FormData(formElement);
  const dueOn = String(form.get("dueOn") ?? "");
  run(async () => {
    await api<Task>("POST", `/teams/${element<HTMLSelectElement>("#team").value}/tasks`, {
      title: form.get("title"),
      dueOn: dueOn === "" ? null : dueOn,
    });
    formElement.reset();
    await render();
  });
});
```

## Build the app

<!-- doctest:file app.gb -->
```gb
/**
 * Builds the app; configuration comes from config/services.yaml and the environment.
 * @allowUnusedImports
 */
module board.app;
import board.background.reminders;
import board.domain.teams;
import board.web.auth_controller;
import board.web.page_controller;
import board.web.task_controller;
import board.web.team_controller;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let application = gebweb.app([], {"openapi": true, ...opts});
    gebweb.setInfo(application, {"title": "Board API", "version": "1.0.0"});
    return application;
}
```

Importing the controller, policy and job modules is what lets `gebweb.app`
discover them. `openapi: true` publishes `/openapi.json` in every environment,
since API clients generate code from it; SwaggerUI at `/docs` stays on only in
development and tests, as [OpenAPI](13-openapi.md#choosing-which-routes-to-mount)
describes.

## Try it

The checks below drive the API through `gebweb.TestClient` on a fresh
in-memory database, with two helpers in `tests/`. They are test code, so they
are named under `board.tests` and only code under `tests/` can import them; see
[Project layout](01a-project-layout.md#tests). `test_schema.apply` runs the migrations' `up` blocks, the
SQL `gebweb migrate up` applies:

<!-- doctest:file tests/test_schema.gb -->
```gb
module board.tests.test_schema;
import db;
import io;
import path;

/* Runs the up block of every migration in name order, as gebweb migrate up does, on a test database. */
export func apply(db.Connection conn): void {
    for (name in io.listDir("migrations").sorted()) {
        string sql = io.readText(path.join("migrations", name as string));
        int start = sql.indexOf("-- +gebweb up") + "-- +gebweb up".length();
        conn.exec(sql.substring(start, sql.indexOf("-- +gebweb down")));
    }
}
```

`client.board()` builds the app with that database. It is the one place the
tutorial configures in code: a test swaps the mail transport for one that
keeps messages in memory, and quiets the log. An `ApiUser` creates an
account, signs in, and sends its token with every request:

<!-- doctest:code-config tests keep mail in memory and quiet the log -->
<!-- doctest:file tests/client.gb -->
```gb
module board.tests.client;
import board.app as application;
import board.tests.test_schema as test_schema;
import gebweb.testclient as testclient;
import gebweb;
import log;

/** The app on a fresh in-memory database, with mail kept in memory. */
export func board(): gebweb.GebwebApp {
    let app = application.build({"connections": {"default": "sqlite::memory:"}});
    gebweb.useLogger(app, log.stdout({"level": "warn"}));
    gebweb.useMailer(app, gebweb.memoryMailer());
    test_schema.apply(gebweb.connection(app));
    return app;
}

/** One API user: registers, signs in, and sends its bearer token with every request. */
export class ApiUser {
    gebweb.TestClient client;
    dict<string, any> headers = {};

    func ApiUser(gebweb.GebwebApp app, string email) {
        this.client = gebweb.TestClient(app);
        this.client.post("/members", {
            "email": email,
            "name": email.split("@")[0],
            "password": "correct horse battery",
        });
        let issued = this.client.post("/auth/token", {
            "email": email,
            "password": "correct horse battery",
        });
        this.headers = {"Authorization": "Bearer " + (issued.json()["access_token"] as string)};
    }

    func send(string method, string path, any body = null): testclient.TestResponse {
        return this.client.request(method, path, body, this.headers);
    }
}
```

Save each program below as `tests/try.gb` and run it from the project
directory with `geblang run tests/try.gb`. Create a team and a task, see the
validation errors, and move the task:

<!-- doctest:run file=tests/try.gb -->
```gb
import board.tests.client as client;
import io;

let app = client.board();
let ada = client.ApiUser(app, "ada@example.test");
io.println(ada.send("GET", "/me").text());
let team = ada.send("POST", "/teams", {"name": "Launch"});
io.println("${team.status} ${team.header("Location")}");
let task = ada.send("POST", "/teams/1/tasks", {
    "title": "Write the release notes",
    "dueOn": "2027-03-04",
});
io.println("${task.status} ${task.text()}");
let invalid = ada.send("POST", "/teams/1/tasks", {"title": "", "dueOn": "March"});
io.println(invalid.status);
for (error in invalid.json()["errors"] as list<any>) {
    io.println("  ${error["field"]}: ${error["message"]}");
}
io.println(ada.send("PATCH", "/tasks/1", {"status": "doing"}).json()["status"]);
io.println(ada.send("PATCH", "/tasks/1", {"status": "later"}).status);
```

Output:

```text
{"email":"ada@example.test","id":1,"name":"ada"}
201 /teams/1
201 {"createdBy":1,"dueOn":"2027-03-04","id":1,"status":"todo","teamId":1,"title":"Write the release notes"}
422
  dueOn: must be a valid date (YYYY-MM-DD)
  title: must not be blank
doing
400
```

Page through a team's tasks, and see the membership rules: Bea cannot see the
team, cannot add herself, and once Ada adds her she can read and delete its
tasks:

<!-- doctest:run file=tests/try.gb -->
```gb
import board.tests.client as client;
import io;

let app = client.board();
let ada = client.ApiUser(app, "ada@example.test");
ada.send("POST", "/teams", {"name": "Launch"});
for (title in ["Book the venue", "Order badges", "Invite speakers"]) {
    ada.send("POST", "/teams/1/tasks", {"title": title});
}
let first = ada.send("GET", "/teams/1/tasks?limit=2").json();
for (task in first["items"] as list<any>) {
    io.println(task["title"]);
}
io.println(first["nextCursor"]);
let rest = ada.send("GET", "/teams/1/tasks?limit=2&after=" + (first["nextCursor"] as string)).json();
io.println(rest["items"][0]["title"]);
io.println(rest["nextCursor"]);

let bea = client.ApiUser(app, "bea@example.test");
io.println(bea.send("GET", "/teams/1/tasks").status);
io.println(bea.send("POST", "/teams/1/members", {"email": "bea@example.test"}).status);
io.println(ada.send("POST", "/teams/1/members", {"email": "bea@example.test"}).status);
io.println(bea.send("GET", "/teams/1/tasks?limit=1").json()["items"][0]["title"]);
io.println(bea.send("DELETE", "/tasks/3").status);
```

Output:

```text
Book the venue
Order badges
Mg==
Invite speakers
null
403
403
201
Book the venue
204
```

Run the queued reminders once and look at the published API description. The
finished task gets no reminder, and the one due in 2099 is not due yet:

<!-- doctest:run file=tests/try.gb -->
```gb
import board.tests.client as client;
import datetime;
import gebweb;
import io;

let app = client.board();
let ada = client.ApiUser(app, "ada@example.test");
ada.send("POST", "/teams", {"name": "Launch"});
string tomorrow = datetime.formatDate(datetime.nowUnix() + 86400);
ada.send("POST", "/teams/1/tasks", {"title": "Book the venue", "dueOn": tomorrow});
ada.send("POST", "/teams/1/tasks", {"title": "Print badges", "dueOn": tomorrow});
ada.send("POST", "/teams/1/tasks", {"title": "Plan the next one", "dueOn": "2099-01-01"});
ada.send("PATCH", "/tasks/2", {"status": "done"});

gebweb.runWorker(app, {"drainOnce": true});
for (message in (gebweb.mailer(app) as gebweb.MemoryMailer).sent) {
    io.println("${message["to"]}: ${message["subject"]}");
}

let spec = ada.client.get("/openapi.json").json();
io.println(spec["info"]["title"]);
let list = spec["paths"]["/teams/{teamId}/tasks"]["get"];
io.println(list["responses"]["200"]["content"]["application/json"]["schema"]["$ref"]);
io.println(list["security"][0].keys());
io.println(spec["components"]["schemas"]["Task"]["properties"]["status"]["enum"]);
```

Output:

```text
ada@example.test: Due tomorrow: Book the venue
Board API
#/components/schemas/CursorPage_Task
["bearerAuth"]
["todo", "doing", "done"]
```

The list operation returns a `CursorPage_Task`: generic classes get one schema
for each type argument, with the item type filled in.

## Test it

The template's `tests/app_test.gb` becomes:

<!-- doctest:file tests/app_test.gb -->
```gb
import board.tests.client as client;
import datetime;
import gebweb;
import test;

class BoardTest extends test.Test {
    gebweb.GebwebApp app;
    client.ApiUser ada;

    func setUp(): void {
        this.app = client.board();
        this.ada = client.ApiUser(this.app, "ada@example.test");
        this.ada.send("POST", "/teams", {"name": "Launch"});
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func requestsNeedAValidToken(): void {
        let anonymous = gebweb.TestClient(this.app);
        this.assertEquals(401, anonymous.get("/teams").status);
        this.assertEquals(
            401,
            anonymous.post("/auth/token", {"email": "ada@example.test", "password": "wrong password"}).status
        );
        this.assertEquals(
            401,
            anonymous.request("GET", "/teams", null, {"Authorization": "Bearer forged"}).status
        );
    }

    @test
    func onlyMembersSeeATeamAndOnlyOwnersAddMembers(): void {
        let bea = client.ApiUser(this.app, "bea@example.test");
        this.assertEquals(403, bea.send("GET", "/teams/1/tasks").status);
        this.assertEquals(
            201,
            this.ada.send("POST", "/teams/1/members", {"email": "bea@example.test"}).status
        );
        this.assertEquals(200, bea.send("GET", "/teams/1/tasks").status);
        this.assertEquals(
            403,
            bea.send("POST", "/teams/1/members", {"email": "ada@example.test"}).status
        );
        this.assertEquals(404, this.ada.send("GET", "/teams/9/tasks").status);
    }

    @test
    func tasksAreValidatedAndMoveBetweenColumns(): void {
        this.assertEquals(422, this.ada.send("POST", "/teams/1/tasks", {"title": " "}).status);
        this.assertEquals(
            201,
            this.ada.send("POST", "/teams/1/tasks", {"title": "Write the notes"}).status
        );
        this.assertEquals(400, this.ada.send("PATCH", "/tasks/1", {"status": "later"}).status);
        this.assertEquals(
            "done",
            this.ada.send("PATCH", "/tasks/1", {"status": "done"}).json()["status"]
        );
        this.assertEquals(204, this.ada.send("DELETE", "/tasks/1").status);
        this.assertEquals(404, this.ada.send("GET", "/tasks/1").status);
    }

    @test
    func pagesFollowTheCursor(): void {
        for (title in ["One", "Two", "Three"]) {
            this.ada.send("POST", "/teams/1/tasks", {"title": title});
        }
        let first = this.ada.send("GET", "/teams/1/tasks?limit=2").json();
        this.assertEquals(2, (first["items"] as list<any>).length());
        let last = this.ada.send("GET", "/teams/1/tasks?limit=2&after=" + (first["nextCursor"] as string)).json();
        this.assertEquals("Three", last["items"][0]["title"]);
        this.assertEquals(null, last["nextCursor"]);
        this.assertEquals(400, this.ada.send("GET", "/teams/1/tasks?after=bad").status);
    }

    @test
    func aReminderGoesOutTheDayBeforeATaskIsDue(): void {
        string tomorrow = datetime.formatDate(datetime.nowUnix() + 86400);
        this.ada.send("POST", "/teams/1/tasks", {"title": "Book the venue", "dueOn": tomorrow});
        this.ada.send("POST", "/teams/1/tasks", {"title": "Print badges", "dueOn": tomorrow});
        this.ada.send("POST", "/teams/1/tasks", {
            "title": "Plan the next one",
            "dueOn": "2099-01-01",
        });
        this.ada.send("PATCH", "/tasks/2", {"status": "done"});
        gebweb.runWorker(this.app, {"drainOnce": true});
        let mail = gebweb.mailer(this.app) as gebweb.MemoryMailer;
        this.assertEquals(1, mail.sent.length());
        this.assertEquals("Due tomorrow: Book the venue", mail.sent[0]["subject"]);
    }
}
```

Run it from the project directory, since the schema helper reads
`migrations/`:

```sh
geblang test tests/
geblang test --runtime=evaluator tests/
```

## Run it

The entry point is the template's own:

<!-- doctest:file main.gb -->
```gb
module main;
import board.app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    let defaults = {"name": "board", "port": 8080};
    cli.checkArgs(args, defaults);
    gebweb.cli(application.build(), defaults);
    return 0;
}
```

Apply the migration, then start the development server:

```sh
gebweb migrate up
gebweb dev
```

Create an account and a team with any HTTP client, then open
`http://localhost:8080/` and sign in:

```sh
curl -s localhost:8080/members -H 'Content-Type: application/json' \
  -d '{"email": "ada@example.test", "name": "Ada", "password": "correct horse battery"}'
TOKEN=$(curl -s localhost:8080/auth/token -H 'Content-Type: application/json' \
  -d '{"email": "ada@example.test", "password": "correct horse battery"}' | jq -r .access_token)
curl -s localhost:8080/teams -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"name": "Launch"}'
```

`gebweb build` compiles `assets/app.ts`, embeds the templates and assets, and
produces a standalone binary; [Deployment](37-deployment.md) covers running
it. With more than one instance, run the job worker as its own process
instead of `inProcessWorker`; see
[Running a worker](18-background-jobs.md#running-a-worker).

## Where next

- [Building authentication](40-authentication.md): asymmetric keys, key
  rotation and why a bearer token cannot be revoked before it expires.
- [Rate limiting](09a-built-in-middleware.md#rate-limiting) on `/auth/token` to slow password
  guessing.
- [Serialization groups](07-serialization-groups.md) to return different
  fields to owners and members.
