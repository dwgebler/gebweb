# Feature tour

A small task-manager app that exercises the async, data, and
integration features in one place: API-key auth, per-permission
gating, cursor pagination, query DSL, background jobs, scheduled
tasks, in-process event bus, mailer, file storage, server-side
views, and OpenAPI 3.1.

## Run

HTTP server on port 8080:

```sh
cd examples/feature_tour
geblang -m main
```

Background worker (separate process; runs scheduled cleanup and
any enqueued jobs):

```sh
cd examples/feature_tour
gebweb worker
```

Tests:

```sh
cd examples/feature_tour
geblang test tests/
```

## Build

`gebweb build` bundles the app into one binary and embeds
`templates/` and `config/`, so it runs from any directory:

```sh
cd examples/feature_tour
gebweb build
./build/app
```

## What this exercises

| Feature                       | Where                                                                |
|-------------------------------|----------------------------------------------------------------------|
| API-key auth (`auth` section) | `DemoApiKeys` in `src/app.gb` (X-API-Key header)                     |
| `@RequiresPermission`         | `TaskController.delete` requires `tasks.delete`                      |
| Cursor pagination             | `TaskController.list` returns `nextCursor`                           |
| Query DSL                     | `TaskRepo.listOwned`, `TaskRepo.purgeOldCompleted`                   |
| Background jobs + worker      | `TaskNotificationJob` enqueued from the event subscriber             |
| Scheduled tasks               | `TaskCleanup.nightlyPurge` at `0 3 * * *`                            |
| Event bus                     | `gebweb.publish(app, "task.completed", ...)` + `@On`                 |
| Mailer                        | `TaskCompletedMail` rendered and delivered                           |
| Storage                       | `AttachmentController.upload` calls `gebweb.put` via `saveToStorage` |
| Views templating              | `DashboardController.index` renders `dashboard.html`                 |
| OpenAPI 3.1                   | auto-generated; visit `/docs`                                        |

## Layout

```
feature_tour/
    geblang.yaml
    README.md
    config/services.yaml          # the features: database, auth, views, jobs, ...
    src/
        main.gb                   # entry point (HTTP or worker)
        app.gb                    # controllers, repo, models
        handlers.gb               # event subscriber, job, scheduled task
    templates/
        dashboard.html            # views.gb template
        emails/task-completed.html
    tests/
        tasks_test.gb             # TestClient-driven tests
```

## Try it manually

```sh
# Create a task
curl -X POST localhost:8080/tasks \
     -H 'X-API-Key: ada-key' \
     -H 'Content-Type: application/json' \
     -d '{"title": "Read the manual"}'

# List
curl localhost:8080/tasks -H 'X-API-Key: ada-key'

# Mark complete (fires task.completed event)
curl -X POST localhost:8080/tasks/<id>/complete -H 'X-API-Key: ada-key'

# Dashboard (HTML)
curl localhost:8080/dashboard -H 'X-API-Key: ada-key'

# Attach a file
echo "notes" > /tmp/notes.txt
curl -X POST localhost:8080/tasks/<id>/attachment \
     -H 'X-API-Key: ada-key' \
     -F file=@/tmp/notes.txt
```

## Notes

- `config/services.yaml` turns every feature on; the code holds only
  the application. Run the commands from this directory so the file is
  found.
- The `database` section uses in-memory SQLite; restart wipes state.
  Set `url: "sqlite:app.db"` (or `DATABASE_URL`) for persistence.
- The `storage` section uses the memory driver; use
  `driver: file` with `dir` and `urlPrefix` for disk persistence.
- The `mailer` section uses the log driver; use `driver: smtp` for
  real delivery (see the mailer chapter in `docs/`). The tests swap
  in `gebweb.memoryMailer()` to read what was sent.
- The demo keys are `ada-key` (user, may delete), `carla-key` (admin)
  and `guest-key` (user without the delete permission).
