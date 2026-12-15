# Bookmarks

A small SQLite-backed app with a server-rendered form and a JSON API. It uses
Geblang 1.49.0 or later and Gebweb 1.13.0 or later. The manifest resolves the
framework from this checkout using `path: ../..`.

`config/services.yaml` declares the database, views, file sessions and CSRF
protection; the code holds only the application and its migration. Modules
live under the `bookmarks` namespace by concern: the entity in `src/domain/`,
the repository and migration in `src/storage/`, the controllers in `src/web/`,
and the tests in `tests/`. See the [Project layout](../../docs/01a-project-layout.md)
chapter.

Run the commands below from this directory, with `geblang` and `gebweb` on PATH.
From the monorepo, `make build` builds `geblang` and `build/gebweb`.

## Start the app

Copy `.env.example` to `.env`. Set `CSRF_SECRET` to a random value, for example
the output of `openssl rand -hex 32`. The app rejects empty or whitespace-only
CSRF secrets. Keep the SQLite database and session
directory outside version control; the included `.gitignore` excludes them.

```sh
cp .env.example .env
# Edit .env and fill in CSRF_SECRET.
geblang -m main
```

Open <http://127.0.0.1:8080/>. Startup applies the migration automatically.
`DATABASE_URL` (default `sqlite:bookmarks.db`) is the database URL;
`SESSION_DIR` (default `sessions`) holds expiring file sessions. The app reads
`.env` when present; a variable already set in the process environment wins.
The framework opens the database at startup and closes it on shutdown.
Use `GEBWEB_PORT` or `--port` to choose another port.

## Behavior

| Route | Behavior |
| --- | --- |
| `GET /` | Render bookmarks, a CSRF-protected form and one-shot form/flash state. |
| `POST /bookmarks` | Validate, save and redirect with a flash; invalid HTML input redirects with field errors for one render. |
| `GET /api/bookmarks/` | List bookmarks as JSON. |
| `POST /api/bookmarks/` | Create a bookmark; return 201 and a Location header. |
| `GET /api/bookmarks/{id}` | Return a bookmark, or 404. |
| `DELETE /api/bookmarks/{id}` | Delete a bookmark; return 204, or 404 when missing. |

All writes require CSRF validation. A browser sends the hidden form token and
cookie. An API caller first fetches `/` with a cookie jar, then sends that
cookie and its token in `X-CSRF-Token`. JSON clients receive 422 on validation
failure. This example has no authentication or per-user ownership.

The submitted values are kept for that one render only when the visitor's
session already holds data, such as a signed-in user's. An anonymous visitor
sees the errors with empty fields, so a request cannot make the server store an
arbitrary body. See the [forms chapter](../../docs/25-forms.md).

## Test

```sh
geblang check --strict src/
geblang check --strict tests/
geblang test tests/
geblang test --runtime=evaluator tests/
```

The tests build the app with `app.build({"connections": {"default":
"sqlite::memory:"}})`, set `SESSION_DIR` to a temporary directory and
`CSRF_SECRET` to a test value, and shut the app down and remove the directory
after each test. Run them from this directory, where `config/services.yaml` is
found. The test client explicitly carries cookies
between requests, as a browser does. The kept-input test first saves session
data through `gebweb.sessionStore(app)`, standing in for a sign-in.

`bash verify.sh` also checks real HTTP on both runtimes, a second VM launch
using its cache, persistence across restarts, and an isolated standalone binary.
It also checks that CLI help works without configuration and before discovered
controllers are constructed. It requires Bash, curl and GNU find, copies the app to a temporary directory,
uses temporary data, and defaults to port 18092. Local `.env` files are excluded.
Override paths with `GEBLANG_BIN` and `GEBWEB_BIN`, and the test port with
`BOOKMARKS_TEST_PORT`. It refuses to reuse an active HTTP port.

## Build

```sh
gebweb build --no-swagger
./build/app
```

The binary embeds the application, framework and templates. SwaggerUI is unused,
so `--no-swagger` avoids downloading it. Configuration is read at startup, not
compiled in: run the binary from a directory holding `config/services.yaml`,
with `CSRF_SECRET` set in the environment or a `.env` there. Database files and
sessions remain external to the binary.

## Code layout

- `config/services.yaml`: the database, views, session and CSRF sections.
- `src/app.gb`: `build(opts)`, the app factory; checks the CSRF secret and applies the migration.
- `src/domain/bookmark.gb`: output model and validated input type.
- `src/storage/bookmark_repository.gb`: parameterized SQL and row-to-model conversion.
- `src/storage/migrations.gb`: the initial schema migration.
- `src/web/pages_controller.gb` and `templates/bookmarks.html`: HTML form flow.
- `src/web/api_controller.gb`: JSON routes over the same repository.
- `src/main.gb`: checks the arguments, then serves `app.build()`.
- `tests/app_test.gb`: API and browser-flow tests.

See the [forms chapter](../../docs/25-forms.md) and
[testing chapter](../../docs/14-testing.md) for the framework contracts.
