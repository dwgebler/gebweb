# Tutorial: an event-booking site

<!-- doctest:strict -->
<!-- doctest:package booking -->
<!-- docsite:redirect-from 38-building-bookmarks.md -->

This tutorial builds a small server-rendered site where people sign up, book
seats at events and get a confirmation email, and organisers add events and
see who is coming. Along the way it shows how a Gebweb app is put together
when the configuration file does the wiring: the code is only controllers,
entities, repositories and templates.

The site covers:

- an events list and an event page;
- sign-up, sign-in and sign-out through the built-in account flows;
- a booking form with validation, CSRF protection and flash messages;
- a capacity rule enforced inside a database transaction;
- a confirmation email through the mailer;
- an organiser page that only the organiser role can open.

It targets Geblang 1.55.2 or later and Gebweb 1.19.4. Read
[Getting started](01-getting-started.md) and [Configuration](29-services-yaml.md)
first; this chapter links to the reference chapters instead of repeating them.

## Start from the app template

```sh
gebweb new booking --type app
cd booking
```

The template gives a working app with a database, sessions, CSRF protection,
views and a test suite. Its modules sit under the `booking` namespace, grouped
by concern: entities in `src/domain/`, repositories in `src/storage/`,
controllers and middleware in `src/web/`, and tests in `tests/`; see
[Project layout](01a-project-layout.md). This tutorial replaces its example
`widget` code, so delete `src/domain/widget.gb`,
`src/storage/widget_repository.gb`, `src/web/home_controller.gb`,
`src/web/audit_middleware.gb`, `templates/page.html`,
`migrations/001_create_widgets.sql` and `migrations/002_create_sessions.sql`
(its table is part of the schema below). It also leaves
styling out: remove the `staticAssets` section from `config/services.yaml`,
the `assets` block from `geblang.yaml` and the `assets/` directory, or keep
them and link `app.css` from the layout later.

The entry point, `src/main.gb`, stays as the template wrote it; the last
section comes back to it.

## Configure the services

Everything the app uses is declared in `config/services.yaml`. A section that
is present turns its feature on, and its keys are the options of the matching
`gebweb.use*` call:

<!-- doctest:file config/services.yaml -->
```yaml
database: {}
requestContext: {}
security: {}
health: {}
session:
  driver: database
csrf:
  secret: "%env(CSRF_SECRET)%"
views:
  dir: templates
mailer:
  url: "log:"
  from: "Bookings <bookings@example.test>"
auth:
  user: Account
auth_flows:
  provider: Accounts
  passwordMinLength: 10
  routes:
    views:
      login: login.html
roleExtractor:
  extractor: AccountRoles
```

- `database: {}` opens the default connection from `DATABASE_URL`.
- `session` keeps sessions in a `sessions` table on that database, and `csrf`
  protects every form post with a token tied to it.
- `views` renders the templates in `templates/`.
- `mailer` prints each message to the console in development (`log:`); point
  `MAILER_URL` at an `smtp://` URL in production. `from` is the default sender.
- `auth_flows` adds sign-in, sign-out and password reset, with accounts read
  through the `Accounts` class written below. `routes.views.login` renders the
  sign-in page with this site's own template.
- `auth` names the user class, so a handler can take the signed-in
  `Account` as a parameter. The account flows' authenticator joins the app's
  authentication on its own; see [Account flows](40a-account-flows.md#configuration).
- `roleExtractor` tells `@RequiresRole` which roles an account has.

Class names in the file, such as `Account` and `Accounts`, refer to classes in
the app's modules; the container builds them at startup. `%env(CSRF_SECRET)%`
reads the environment. The values come from `.env`, which `gebweb new` wrote
with a random secret; real environment variables win over it:

<!-- doctest:file .env -->
```sh
GEBWEB_PORT=8080
DATABASE_URL=sqlite:./app.db
CSRF_SECRET=replace-with-the-random-value-gebweb-new-wrote-0123456789
```

Keep `.env` out of version control; the template's `.gitignore` already does.
See [Configuration](29-services-yaml.md) for every section and the
[secrets](29-services-yaml.md#secrets) options.

## Create the schema

The database has three tables of its own, plus the session table the
`session` section reads. Put them in one migration:

<!-- doctest:file migrations/001_create_booking_schema.sql -->
```sql
-- +gebweb up
CREATE TABLE accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    verified BOOLEAN NOT NULL DEFAULT FALSE,
    role VARCHAR(20) NOT NULL DEFAULT 'member'
);
CREATE TABLE events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title VARCHAR(200) NOT NULL,
    starts_at VARCHAR(16) NOT NULL,
    capacity INTEGER NOT NULL,
    seats_taken INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE bookings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id INTEGER NOT NULL REFERENCES events (id),
    account_id INTEGER NOT NULL REFERENCES accounts (id),
    seats INTEGER NOT NULL,
    UNIQUE (event_id, account_id)
);
CREATE TABLE sessions (
    id VARCHAR(64) PRIMARY KEY,
    data TEXT NOT NULL,
    expires_at BIGINT NOT NULL
);

-- +gebweb down
DROP TABLE sessions;
DROP TABLE bookings;
DROP TABLE events;
DROP TABLE accounts;
```

Apply it with `gebweb migrate up`; see [Database migrations](17-migrations.md).
`seats_taken` keeps a running total next to `capacity`, which is what makes the
capacity rule a single statement later. The account flows create their own
tables at startup; `gebweb migrate create auth_flows --auth-flows` writes them
as a migration instead, if you prefer every table in `migrations/`.

## Accounts

An entity class maps a table, and a repository built on
`gebweb.SqlRepository` gives it `find`, `insert`, `save` and the rest; see
[Entities and repositories](06d-entities.md). The repository takes
`gebweb.Database`, so its statements run inside a request transaction when one
is open. `Accounts` connects the account flows to the table, and
`AccountRoles` gives `@RequiresRole` the account's role:

<!-- doctest:file domain/accounts.gb -->
```gb
module booking.domain.accounts;
import crypt;
import gebweb;

@Entity("accounts")
export class Account {
    @Id
    ?int id = null;

    string email = "";

    string passwordHash = "";

    bool verified = false;

    string role = "member";
}

export class SignupForm {
    @Assert.email
    string email;

    @Assert.minLength(10)
    string password;
}

export class AccountRepository extends gebweb.SqlRepository<Account> {
    func AccountRepository(gebweb.Database database) {
        parent(database, Account);
    }

    func findByEmail(string email): ?Account {
        return this.findOneBy({"email": email.trim().lower()});
    }

    func register(SignupForm form): Account {
        let account = Account();
        account.email = form.email.trim().lower();
        account.passwordHash = crypt.passwordHash(form.password);
        return this.insert(account);
    }
}

export class Accounts implements gebweb.UserProvider {
    AccountRepository accounts;

    func Accounts(AccountRepository accounts) {
        this.accounts = accounts;
    }

    func findByEmail(string email): ?any {
        return this.accounts.findByEmail(email);
    }

    func findById(string id): ?any {
        return this.accounts.find(id);
    }

    func idOf(any user): string {
        return (user as Account).id as string;
    }

    func emailOf(any user): string {
        return (user as Account).email;
    }

    func passwordHashOf(any user): string {
        return (user as Account).passwordHash;
    }

    func setPasswordHash(any user, string hash): void {
        let account = user as Account;
        account.passwordHash = hash;
        this.accounts.save(account);
    }

    func isVerified(any user): bool {
        return (user as Account).verified;
    }

    func markVerified(any user): void {
        let account = user as Account;
        account.verified = true;
        this.accounts.save(account);
    }
}

export class AccountRoles implements gebweb.RoleExtractor {
    func roles(any user): list<string> {
        return [(user as Account).role];
    }
}
```

`SignupForm` is the sign-up form's input. Its `@Assert` rules run before the
handler, and a browser that posts an invalid form is sent back to the page with
the errors and what it typed; see [Forms](25-forms.md). The 10-character
minimum matches `passwordMinLength`, which the account flows apply when a
password is reset or changed.

The account flows own sign-in, so the only account page the site writes is
sign-up. An address that already has an account goes back to the form with an
error on that field, the same way a failed `@Assert` rule does:

<!-- doctest:file web/account_controller.gb -->
```gb
module booking.web.account_controller;
import booking.domain.accounts as accounts;
import gebweb;
import gebweb.forms as forms;

@Controller("/signup")
export class AccountController extends gebweb.Controller {
    gebweb.GebwebApp app;
    accounts.AccountRepository accounts;

    func AccountController(gebweb.GebwebApp app, accounts.AccountRepository accounts) {
        parent();
        this.app = app;
        this.accounts = accounts;
    }

    @Get("")
    func form(gebweb.Request request): gebweb.Response {
        return this.view(request, "signup.html", {});
    }

    @Post("")
    func signup(gebweb.Request request, accounts.SignupForm form): dict<string, any> {
        if (this.accounts.findByEmail(form.email) != null) {
            let sessions = gebweb.sessionStore(this.app);
            let response = this.redirect("/signup", 303).toDict();
            response = forms.preserveInput(sessions, response, request.toDict());
            return forms.withErrors(sessions, response, request.toDict(), {
                "email": ["That address already has an account. Sign in instead."],
            });
        }
        this.accounts.register(form);
        return this.redirectWithFlash(
            request,
            "/auth/login",
            "success",
            "Your account is ready. Sign in to book."
        );
    }
}
```

`gebweb.sessionStore(this.app)` is the store the `session` section configured.
A new account goes to the sign-in page with a flash message, which the next
page shows once.

## Events and bookings

<!-- doctest:file domain/events.gb -->
```gb
module booking.domain.events;
import gebweb;

@Entity("events")
export class Event {
    @Id
    ?int id = null;

    string title = "";

    string startsAt = "";

    int capacity = 0;

    int seatsTaken = 0;
}

@Entity("bookings")
export class Booking {
    @Id
    ?int id = null;

    int eventId = 0;

    int accountId = 0;

    int seats = 0;
}

export class Attendee {
    string email;
    int seats;
}

export class BookingForm {
    @Assert.range(min: 1, max: 4)
    int seats;
}

export class NewEventForm {
    @Assert.notBlank
    @Assert.maxLength(200)
    string title;

    @Assert.regex("^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}$")
    string startsAt;

    @Assert.range(min: 1, max: 10000)
    int capacity;
}

export class EventRepository extends gebweb.SqlRepository<Event> {
    func EventRepository(gebweb.Database database) {
        parent(database, Event);
    }

    func upcoming(): list<Event> {
        return this.query("SELECT * FROM events ORDER BY starts_at, id");
    }

    func add(NewEventForm form): Event {
        let event = Event();
        event.title = form.title;
        event.startsAt = form.startsAt;
        event.capacity = form.capacity;
        return this.insert(event);
    }

    /* One statement checks and takes the seats, so two requests cannot both take the last ones. */
    func reserveSeats(int eventId, int seats): bool {
        let result = this.database.exec(
            "UPDATE events SET seats_taken = seats_taken + ? WHERE id = ? AND seats_taken + ? <= capacity",
            seats,
            eventId,
            seats
        );
        return (result["rowsAffected"] as int) == 1;
    }
}

export class BookingRepository extends gebweb.SqlRepository<Booking> {
    func BookingRepository(gebweb.Database database) {
        parent(database, Booking);
    }

    func hasBooked(int eventId, int accountId): bool {
        return this.exists({"eventId": eventId, "accountId": accountId});
    }

    func add(int eventId, int accountId, int seats): Booking {
        let booking = Booking();
        booking.eventId = eventId;
        booking.accountId = accountId;
        booking.seats = seats;
        return this.insert(booking);
    }

    func attendees(int eventId): list<Attendee> {
        return this.database.query("SELECT a.email, b.seats FROM bookings b JOIN accounts a ON a.id = b.account_id WHERE b.event_id = ? ORDER BY b.id", eventId).mapTo(
            Attendee
        );
    }
}
```

The capacity rule lives in `reserveSeats`. Reading the seat count and then
writing it would let two people take the last seat at the same time; one
`UPDATE` that only matches while the seats fit checks and takes them in a
single step, and the number of rows it changed says whether it worked.

The booking email is a `Mailable` with a template:

<!-- doctest:file background/booking_mail.gb -->
```gb
module booking.background.booking_mail;
import booking.domain.events as events;
import gebweb;

export class BookingConfirmed extends gebweb.Mailable {
    events.Event event;
    int seats;

    func BookingConfirmed(string to, events.Event event, int seats) {
        parent();
        this.to = to;
        this.event = event;
        this.seats = seats;
    }

    func subject(): string {
        return "Booked: " + this.event.title;
    }

    func template(): string {
        return "emails/booking_confirmed.html";
    }

    func context(): dict<string, any> {
        return {"event": this.event, "seats": this.seats};
    }
}
```

<!-- doctest:file templates/emails/booking_confirmed.html -->
```html
<p>You have {{ seats }} seat(s) at {{ event.title }}, starting {{ event.startsAt }}.</p>
```

The event controller shows the list and the event page, and takes bookings:

<!-- doctest:file web/event_controller.gb -->
```gb
module booking.web.event_controller;
import booking.background.booking_mail as booking_mail;
import booking.domain.accounts as accounts;
import booking.domain.events as events;
import gebweb;

@Controller("")
export class EventController extends gebweb.Controller {
    gebweb.GebwebApp app;
    events.EventRepository events;
    events.BookingRepository bookings;

    func EventController(gebweb.GebwebApp app, events.EventRepository events, events.BookingRepository bookings) {
        parent();
        this.app = app;
        this.events = events;
        this.bookings = bookings;
    }

    @Get("/")
    func index(gebweb.Request request): gebweb.Response {
        return this.view(request, "events.html", {"events": this.events.upcoming()});
    }

    @Get("/events/{id}")
    func show(gebweb.Request request, int id): gebweb.Response {
        let event = this.events.find(id);
        if (event == null) {
            this.notFound("no event ${id}");
        }
        return this.view(request, "event.html", {"event": event});
    }

    @Post("/events/{id}/bookings")
    @Auth
    @Transactional
    func book(gebweb.Request request, int id, accounts.Account account, @Body events.BookingForm form): dict<string, any> {
        let event = this.events.find(id);
        if (event == null) {
            this.notFound("no event ${id}");
        }
        string page = "/events/${id}";
        int accountId = account.id as int;
        if (this.bookings.hasBooked(id, accountId)) {
            return this.redirectWithFlash(
                request,
                page,
                "error",
                "You have already booked this event."
            );
        }
        if (!this.events.reserveSeats(id, form.seats)) {
            return this.redirectWithFlash(
                request,
                page,
                "error",
                "Sorry, there are not enough seats left."
            );
        }
        this.bookings.add(id, accountId, form.seats);
        gebweb.send(
            this.app,
            booking_mail.BookingConfirmed(account.email, event as events.Event, form.seats)
        );
        return this.redirectWithFlash(
            request,
            page,
            "success",
            "You are booked. A confirmation is on its way."
        );
    }
}
```

`book` puts the rules together:

- `@Auth` sends a signed-out visitor away with 401, and the `Account`
  parameter receives the signed-in account.
- `@Body events.BookingForm form` is the validated form; a seat count outside
  1 to 4 never reaches the handler.
- `@Transactional` runs the handler in one transaction. The seat update and
  the booking row commit together when the handler redirects, and roll back if
  it throws, so a failed booking never keeps the seats. The session that holds
  the flash message joins the same transaction; see
  [Transactions](06c-transactions.md#framework-stores).
- The `UNIQUE (event_id, account_id)` constraint backs up `hasBooked`: if two
  requests from the same account race past the check, the second insert fails
  and its transaction rolls back.
- `gebweb.send` renders the email and hands it to the configured transport.
  With a `jobs` section it would be queued instead, and written in the same
  transaction; see [Mail](20-mailer.md).

## The organiser page

<!-- doctest:file web/organiser_controller.gb -->
```gb
module booking.web.organiser_controller;
import booking.domain.events as events;
import gebweb;

@Controller("/organiser")
@RequiresRole("organiser")
export class OrganiserController extends gebweb.Controller {
    events.EventRepository events;
    events.BookingRepository bookings;

    func OrganiserController(events.EventRepository events, events.BookingRepository bookings) {
        parent();
        this.events = events;
        this.bookings = bookings;
    }

    @Get("")
    func dashboard(gebweb.Request request): gebweb.Response {
        list<dict<string, any>> rows = [];
        for (event in this.events.upcoming()) {
            rows.push({"event": event, "attendees": this.bookings.attendees(event.id as int)});
        }
        return this.view(request, "organiser.html", {"rows": rows});
    }

    @Post("/events")
    func create(gebweb.Request request, @Body events.NewEventForm form): dict<string, any> {
        let event = this.events.add(form);
        return this.redirectWithFlash(request, "/organiser", "success", "Added ${event.title}.");
    }
}
```

`@RequiresRole("organiser")` on the class covers both routes: a signed-out
visitor gets 401 and a member gets 403. Accounts start as members; promote one
with SQL:

```sh
sqlite3 app.db "UPDATE accounts SET role = 'organiser' WHERE email = 'you@example.com'"
```

## Templates

Every page extends one layout. The layout reads `account`, the signed-in
account or nothing, to choose between the sign-in links and the sign-out
button, and shows the flash messages:

<!-- doctest:file templates/layout.html -->
```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>{% block title %}Events{% endblock %} | Booking</title>
</head>
<body>
<nav>
  <a href="/">Events</a>
  {% if account %}
  {% if account.role == "organiser" %}<a href="/organiser">Organiser</a>{% endif %}
  <form method="post" action="/auth/logout">
    <input type="hidden" name="_csrf" value="{{ csrf }}">
    <button>Sign out {{ account.email }}</button>
  </form>
  {% else %}
  <a href="/auth/login">Sign in</a>
  <a href="/signup">Create an account</a>
  {% endif %}
</nav>
{% for message in flashes.success %}<p class="notice">{{ message }}</p>{% endfor %}
{% for message in flashes.error %}<p class="error">{{ message }}</p>{% endfor %}
{% block content %}{% endblock %}
</body>
</html>
```

`csrf`, `flashes`, `old` and `errors` are always in a template's context while
the `csrf` and `session` sections are on; see [Views](04a-views.md). The
pages:

<!-- doctest:file templates/events.html -->
```html
{% extends "layout.html" %}
{% block content %}
<h1>Upcoming events</h1>
{% if events is empty %}<p>Nothing is scheduled yet.</p>{% endif %}
<ul>
{% for event in events %}
  <li><a href="/events/{{ event.id }}">{{ event.title }}</a>, {{ event.startsAt }}</li>
{% endfor %}
</ul>
{% endblock %}
```

<!-- doctest:file templates/event.html -->
```html
{% extends "layout.html" %}
{% block title %}{{ event.title }}{% endblock %}
{% block content %}
<h1>{{ event.title }}</h1>
<p>Starts {{ event.startsAt }}. {{ event.seatsTaken }} of {{ event.capacity }} seats taken.</p>
{% if account %}
<form method="post" action="/events/{{ event.id }}/bookings">
  <input type="hidden" name="_csrf" value="{{ csrf }}">
  <label>Seats <input name="seats" type="number" min="1" max="4" value="{{ old.seats | default('1') }}"></label>
  {% if errors.seats %}<p class="error">{{ errors.seats | first }}</p>{% endif %}
  <button>Book</button>
</form>
{% else %}
<p><a href="/auth/login">Sign in</a> to book.</p>
{% endif %}
{% endblock %}
```

<!-- doctest:file templates/signup.html -->
```html
{% extends "layout.html" %}
{% block title %}Create an account{% endblock %}
{% block content %}
<h1>Create an account</h1>
<form method="post" action="/signup">
  <input type="hidden" name="_csrf" value="{{ csrf }}">
  <label>Email <input name="email" type="email" value="{{ old.email | default('') }}"></label>
  {% if errors.email %}<p class="error">{{ errors.email | first }}</p>{% endif %}
  <label>Password <input name="password" type="password"></label>
  {% if errors.password %}<p class="error">{{ errors.password | first }}</p>{% endif %}
  <button>Create account</button>
</form>
{% endblock %}
```

<!-- doctest:file templates/organiser.html -->
```html
{% extends "layout.html" %}
{% block title %}Organiser{% endblock %}
{% block content %}
<h1>Organiser</h1>
{% for row in rows %}
<h2>{{ row.event.title }} ({{ row.event.seatsTaken }}/{{ row.event.capacity }})</h2>
<ul>
{% for attendee in row.attendees %}
  <li>{{ attendee.email }}: {{ attendee.seats }}</li>
{% endfor %}
</ul>
{% endfor %}
<h2>Add an event</h2>
<form method="post" action="/organiser/events">
  <input type="hidden" name="_csrf" value="{{ csrf }}">
  <label>Title <input name="title" value="{{ old.title | default('') }}"></label>
  {% if errors.title %}<p class="error">{{ errors.title | first }}</p>{% endif %}
  <label>Starts <input name="startsAt" placeholder="2027-03-01 19:00" value="{{ old.startsAt | default('') }}"></label>
  {% if errors.startsAt %}<p class="error">{{ errors.startsAt | first }}</p>{% endif %}
  <label>Seats <input name="capacity" type="number" min="1" value="{{ old.capacity | default('') }}"></label>
  {% if errors.capacity %}<p class="error">{{ errors.capacity | first }}</p>{% endif %}
  <button>Add event</button>
</form>
{% endblock %}
```

The sign-in page replaces the account flows' plain one. It receives `error`
and `email` from the flows, and posts to the flows' own route:

<!-- doctest:file templates/login.html -->
```html
{% extends "layout.html" %}
{% block title %}Sign in{% endblock %}
{% block content %}
<h1>Sign in</h1>
{% if error %}<p class="error">{{ error }}</p>{% endif %}
<form method="post" action="/auth/login">
  <input type="hidden" name="_csrf" value="{{ csrf }}">
  <label>Email <input name="email" type="email" value="{{ email | default('') }}"></label>
  <label>Password <input name="password" type="password"></label>
  <label><input name="remember" type="checkbox" value="1"> Keep me signed in</label>
  <button>Sign in</button>
</form>
<p><a href="/auth/password/forgot">Forgotten your password?</a></p>
{% endblock %}
```

`account` is the one value the app adds to every template. `app.gb` registers
it, and importing the controller modules is what lets `gebweb.app` discover
them:

<!-- doctest:file app.gb -->
```gb
/**
 * Builds the app; configuration comes from config/services.yaml and the environment.
 * @allowUnusedImports
 */
module booking.app;
import booking.web.account_controller;
import booking.web.event_controller;
import booking.web.organiser_controller;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let application = gebweb.app([], opts);
    gebweb.registerViewContext(
        application,
        "account",
        func(gebweb.Request request): any { return gebweb.authenticate(application, request).user; }
    );
    return application;
}
```

## Try it

The checks below drive the site the way a browser does, through
`gebweb.TestClient`, on a fresh in-memory database. Two small helpers in
`tests/` do the setup. They are test code, so they are named under
`booking.tests` and only code under `tests/` can import them; see
[Project layout](01a-project-layout.md#tests). `test_schema.apply` runs the migrations' `up` blocks, the same SQL
`gebweb migrate up` applies:

<!-- doctest:file tests/test_schema.gb -->
```gb
module booking.tests.test_schema;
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

`visitor.site()` builds the app with the in-memory database. It is the one
place the tutorial configures in code: a test swaps the mail transport for one
that keeps messages in memory, and quiets the log. A `Visitor` keeps cookies
like a browser and sends the CSRF token with every form:

<!-- doctest:code-config tests keep mail in memory and quiet the log -->
<!-- doctest:file tests/visitor.gb -->
```gb
module booking.tests.visitor;
import booking.app as application;
import booking.tests.test_schema as test_schema;
import gebweb;
import log;

/** The app on a fresh in-memory database, with mail kept in memory. */
export func site(): gebweb.GebwebApp {
    let app = application.build({"connections": {"default": "sqlite::memory:"}});
    gebweb.useLogger(app, log.stdout({"level": "warn"}));
    gebweb.useMailer(app, gebweb.memoryMailer());
    test_schema.apply(gebweb.connection(app));
    return app;
}

/** One browser: a cookie jar, and forms posted with the CSRF token it holds. */
export class Visitor {
    gebweb.TestClient client;

    func Visitor(gebweb.GebwebApp app) {
        this.client = gebweb.TestClient(app, {"cookieJar": true});
        this.client.get("/");
    }

    func page(string path): string {
        return this.client.get(path).text();
    }

    func submit(string path, dict<string, any> fields): int {
        let body = fields.copy();
        body["_csrf"] = this.client.cookie("geb_csrf") as string;
        return this.client.form(path, body, {"Accept": "text/html"}).status;
    }

    func join(string email): void {
        this.submit("/signup", {"email": email, "password": "correct horse battery"});
        this.submit("/auth/login", {"email": email, "password": "correct horse battery"});
    }
}
```

Save each program below as `tests/try.gb` and run it from the project
directory with `geblang run tests/try.gb`. Sign up, sign in, and see the
validation and the wrong-password response:

<!-- doctest:run file=tests/try.gb -->
```gb
import booking.tests.visitor as visitor;
import io;

let ada = visitor.Visitor(visitor.site());
io.println(ada.submit("/signup", {"email": "ada@example.test", "password": "short"}));
io.println(ada.page("/signup").contains("at least 10"));
io.println(
    ada.submit("/signup", {"email": "ada@example.test", "password": "correct horse battery"})
);
io.println(ada.page("/auth/login").contains("Your account is ready"));
io.println(ada.submit("/auth/login", {"email": "ada@example.test", "password": "wrong password"}));
io.println(
    ada.submit("/auth/login", {"email": "ada@example.test", "password": "correct horse battery"})
);
io.println(ada.page("/").contains("Sign out ada@example.test"));
```

Output:

```text
303
true
303
true
401
303
true
```

Book seats. Ada books two of three, Bea cannot take two more but can take the
last one, and nobody books twice. Each booking sent one email:

<!-- doctest:run file=tests/try.gb -->
```gb
import booking.tests.visitor as visitor;
import gebweb;
import io;

let app = visitor.site();
gebweb.connection(app).exec(
    "INSERT INTO events (title, starts_at, capacity) VALUES ('Geblang meetup', '2027-03-04 19:00', 3)"
);
let ada = visitor.Visitor(app);
io.println(ada.submit("/events/1/bookings", {"seats": "1"}));
ada.join("ada@example.test");
io.println(ada.submit("/events/1/bookings", {"seats": "5"}));
io.println(ada.page("/events/1").contains("must be between 1 and 4"));
io.println(ada.submit("/events/1/bookings", {"seats": "2"}));
io.println(ada.page("/events/1").contains("2 of 3 seats taken"));

let bea = visitor.Visitor(app);
bea.join("bea@example.test");
io.println(bea.submit("/events/1/bookings", {"seats": "2"}));
io.println(bea.page("/events/1").contains("not enough seats left"));
io.println(bea.submit("/events/1/bookings", {"seats": "1"}));
io.println(bea.page("/events/1").contains("3 of 3 seats taken"));
io.println(ada.submit("/events/1/bookings", {"seats": "1"}));
io.println(ada.page("/events/1").contains("already booked"));

let mail = gebweb.mailer(app) as gebweb.MemoryMailer;
for (message in mail.sent) {
    io.println("${message["to"]}: ${message["subject"]}");
}
io.println((mail.sent[0]["body"] as string).trim());
```

Output:

```text
401
303
true
303
true
303
true
303
true
303
true
ada@example.test: Booked: Geblang meetup
bea@example.test: Booked: Geblang meetup
<p>You have 2 seat(s) at Geblang meetup, starting 2027-03-04 19:00.</p>
```

A member cannot open the organiser page; once promoted, the organiser adds an
event, and a form with mistakes comes back with its errors and values:

<!-- doctest:run file=tests/try.gb -->
```gb
import booking.tests.visitor as visitor;
import gebweb;
import io;

let app = visitor.site();
let org = visitor.Visitor(app);
org.join("org@example.test");
io.println(org.client.get("/organiser").status);
gebweb.connection(app).exec(
    "UPDATE accounts SET role = 'organiser' WHERE email = 'org@example.test'"
);
io.println(org.page("/").contains("href=\"/organiser\""));
io.println(org.submit("/organiser/events", {"title": "", "startsAt": "soon", "capacity": "20"}));
let form = org.page("/organiser");
io.println(form.contains("must not be blank"));
io.println(form.contains("value=\"20\""));
io.println(
    org.submit("/organiser/events", {
        "title": "Code review clinic",
        "startsAt": "2027-03-11 18:30",
        "capacity": "20",
    })
);
io.println(org.page("/").contains("Code review clinic</a>, 2027-03-11 18:30"));
```

Output:

```text
403
true
303
true
true
303
true
```

## Test it

The template's `tests/app_test.gb` becomes a suite built on the same helpers:

<!-- doctest:file tests/app_test.gb -->
```gb
import booking.tests.visitor as visitor;
import gebweb;
import test;

class BookingTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = visitor.site();
        gebweb.connection(this.app).exec(
            "INSERT INTO events (title, starts_at, capacity) VALUES ('Geblang meetup', '2027-03-04 19:00', 3)"
        );
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    func member(string email): visitor.Visitor {
        let browser = visitor.Visitor(this.app);
        browser.join(email);
        return browser;
    }

    @test
    func bookingNeedsAnAccount(): void {
        this.assertEquals(
            401,
            visitor.Visitor(this.app).submit("/events/1/bookings", {"seats": "1"})
        );
    }

    @test
    func aBookingTakesSeatsAndSendsAConfirmation(): void {
        let ada = this.member("ada@example.test");
        this.assertEquals(303, ada.submit("/events/1/bookings", {"seats": "2"}));
        this.assertTrue(ada.page("/events/1").contains("2 of 3 seats taken"));
        let mail = gebweb.mailer(this.app) as gebweb.MemoryMailer;
        this.assertEquals(1, mail.sent.length());
        this.assertEquals("Booked: Geblang meetup", mail.sent[0]["subject"]);
    }

    @test
    func anEventNeverTakesMoreThanItsCapacity(): void {
        this.member("ada@example.test").submit("/events/1/bookings", {"seats": "2"});
        let bea = this.member("bea@example.test");
        bea.submit("/events/1/bookings", {"seats": "2"});
        this.assertTrue(bea.page("/events/1").contains("not enough seats left"));
        let row = gebweb.connection(this.app).queryOne(
            "SELECT seats_taken FROM events WHERE id = 1"
        );
        this.assertEquals(2, (row as dict<string, any>)["seats_taken"]);
        this.assertEquals(1, (gebweb.mailer(this.app) as gebweb.MemoryMailer).sent.length());
    }

    @test
    func onlyOrganisersSeeTheOrganiserPage(): void {
        let org = this.member("org@example.test");
        this.assertEquals(403, org.client.get("/organiser").status);
        gebweb.connection(this.app).exec(
            "UPDATE accounts SET role = 'organiser' WHERE email = 'org@example.test'"
        );
        this.assertEquals(200, org.client.get("/organiser").status);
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

The entry point checks the arguments, then hands the app to `gebweb.cli`,
which serves it, runs the startup and shutdown steps and answers the `routes`
and `doctor` commands:

<!-- doctest:file main.gb -->
```gb
module main;
import booking.app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    let defaults = {"name": "booking", "port": 8080};
    cli.checkArgs(args, defaults);
    gebweb.cli(application.build(), defaults);
    return 0;
}
```

Apply the migration and start the development server:

```sh
gebweb migrate up
gebweb dev
```

`gebweb dev` serves on port 8080 and restarts when a source file changes.
Create an account at `/signup`, promote it with the SQL above, add an event at
`/organiser` and book it from the events list; the confirmation email appears
in the console. `gebweb build` produces a standalone binary, and
[Deployment](37-deployment.md) covers running it.

## Where next

- [Tutorial: a team task board](38a-tutorial-task-board.md): the same
  configuration-first approach for a JSON API with a TypeScript front end.
- [Authentication](08-auth.md) and [Account flows](40a-account-flows.md):
  email verification with `@RequiresVerified`, password reset pages and
  two-factor sign-in.
- [Background jobs](18-background-jobs.md): queue the confirmation email so a
  slow mail server never delays a booking.
