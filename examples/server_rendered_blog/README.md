# Server-rendered blog

Tiny SQLite-backed blog that exercises every server-rendered UX feature
in Gebweb: CSRF, flash messages, form-state rehydration,
fingerprinted static assets, and CSP with a per-request nonce.

Each feature has its own dedicated test in the framework's `tests/`
suite; this sample is a readable reference showing how the pieces
wire together in one place.

## Run

From this directory, so `config/services.yaml` is found:

```sh
geblang -m main
```

`CSRF_SECRET` has no fallback, so startup fails without it. Copy
`.env.example` to `.env` and set it to a random value, for example the output
of `openssl rand -hex 32`; `.env` is ignored by git. In production, set it in
the real environment instead. Posts are stored in `blog.db` (override with
`DATABASE_URL`); startup applies the migration automatically.

Open http://127.0.0.1:8080 in a browser. Use `GEBWEB_PORT` or `--port` to
choose another port.

## How the pieces fit

`config/services.yaml` turns the features on: the SQLite database, the view
engine, an in-memory session store, CSRF protection, the static-asset
pipeline, and the security-headers + CSP-with-nonce policy. In `src/`:

1. `blog.gb` holds the `Post` model, the validated `PostForm` DTO, and
   `PostRepository`, which reads and writes the `posts` table through the
   injected database connection.
2. `BlogController` exposes a `GET /` list page and a
   `POST /posts` create handler. The create handler accepts a
   `PostForm`; `@Assert.*` on its fields drives the validation. The page at
   `/posts/{id}/edit` uses the same class through `gebweb.Form<PostForm>`: the
   template draws the form with `renderForm`, and an invalid post shows the
   page again without a redirect.
3. `this.view(request, ...)` threads the request
   into the template, which is what makes `{{ csrf }}`,
   `{{ flashes }}`, `{{ old }}`, `{{ errors }}`, and
   `{{ cspNonce }}` available without per-handler boilerplate.
4. `build(opts)` creates the app and applies `migrations.gb`; `main.gb`
   serves it.

Requests run concurrently and the controller is shared, so the posts live in
the database rather than in a list on the controller. See the
[concurrency chapter](../../docs/35-concurrency.md).

## What to try

- Submit the form with the title field empty. The page redirects
  back and shows the title error once. The typed text comes back too
  when the visitor's session already holds data, such as a signed-in
  user's; an anonymous visitor gets empty fields, so a request cannot make
  the server store an arbitrary body. See the
  [form redirects chapter](../../docs/25c-form-redirects.md).
- Edit a post and clear its title. The page comes back with the error and what
  you typed, without a session. See the [forms chapter](../../docs/25-forms.md).
- Submit a valid post. A green flash banner confirms success on
  the next page.
- View page source: the stylesheet `<link>` points at a content
  -hashed URL like `/assets/app-XXXXXXXX.css`. The inline
  `<script>` carries a fresh `nonce` matched by the CSP header.
- Run `curl -i http://127.0.0.1:8080/` to see the security
  headers + the CSP nonce string per request.

## Test

```sh
geblang check --strict src/
geblang test src/
geblang test --runtime=evaluator src/
```

The tests build the app on an in-memory database. They cover the form flow,
CSRF rejection, kept input for a visitor with session data, persistence across
a restart, and many concurrent publishes, after which every post is listed
exactly once.

## Try with curl

```sh
# CSRF token round-trip: GET to mint, POST to consume
curl -c cookies.txt -s http://127.0.0.1:8080/ > /dev/null
TOKEN=$(curl -b cookies.txt -s http://127.0.0.1:8080/ | grep -oP 'name="_csrf" value="\K[^"]+')
curl -b cookies.txt -c cookies.txt -i \
  -d "_csrf=${TOKEN}&title=hello&body=world" \
  http://127.0.0.1:8080/posts
```

The first POST returns 303 (HTML client redirect). Follow the
Location to see the flash + the newly created post in the list.
