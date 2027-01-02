# Gebweb Manual

<!-- doctest:strict -->

Gebweb is a typed, decorator-driven web framework written in Geblang. It
combines routing, constructor injection, validation, OpenAPI, HTML views,
authentication and background work. This manual provides runnable applications
and focused API references.

## Status

This manual documents Gebweb 1.22.0 with Geblang 1.58.0 or later. Consult the
framework's `CHANGELOG.md` for release changes. The framework CLI and the package
imported by an application are separate installations.

## Learn to build an application

Follow this path in order. Each stage adds a useful capability to a running app:

1. [Install and run](01-getting-started.md#install-gebweb): create an API or a
   server-rendered app, install dependencies, apply its first migration and
   inspect a real response.
2. [Configure it](29-services-yaml.md): turn framework features on in
   `config/services.yaml` and supply database URLs and secrets through the
   environment and `.env` files.
3. [Add a typed route](01-getting-started.md#a-first-route): declare input,
   validate it and return typed data. Learn [binding](03-parameter-binding.md),
   [validation](05-validation.md) and [responses](04-responses.md) at that boundary.
4. [Construct the app once](06a-dependency-injection.md): keep the entry point
   small, let configuration supply shared infrastructure, import controllers
   and reuse the app factory from tests. Read [best practices](39-best-practices.md) alongside it.
5. [Persist data](06d-entities.md): use typed entities/repositories on the
   configured connection, make schema changes with [migrations](17-migrations.md) and
   choose [transaction boundaries](06c-transactions.md).
6. Choose your next flow: an [HTML application](38-tutorial-event-booking.md) with
   accounts, forms and CSRF, or a [JSON API](38a-tutorial-task-board.md) with
   token sign-in and a TypeScript client; [authentication](40-authentication.md)
   and [serialization contracts](07-serialization-groups.md) go deeper.
7. [Test behavior](14-testing.md), including failures and browser flows. Use
   `gebweb doctor` to check setup, DI and the route table before deployment.
8. [Deploy](37-deployment.md): understand arguments, configuration, ownership,
   readiness, logging and shutdown. Add [jobs](18-background-jobs.md) or
   [broker workers](22-messaging.md) when the application needs background work.

The [event-booking](38-tutorial-event-booking.md) and
[task-board](38a-tutorial-task-board.md) tutorials build a complete site and
a complete API from configuration. The [authentication](40-authentication.md) tutorial
and the [bookmarks application](examples/bookmarks/index.html) have
checked-out source under `examples/`. Use them to see complete applications
after learning the core request and construction model. [Account flows](40a-account-flows.md) extends
a user store with verification, password reset, remember-me and two-factor sign-in.

The framework CLI and imported package install separately. Examples use modern
Geblang types and framework-owned HTTP plumbing; consult the language manual for
syntax. Read the [Security overview](27-security-overview.md) before exposing an app publicly.

## For AI agents

[AGENTS.md](AGENTS.md) is a compact framework guide with checked examples,
startup conventions, API links and common pitfalls. Pair it with the Geblang
language guide when asking an agent to edit an application. Framework APIs
belong to this manual; language syntax and runtime primitives belong to the
Geblang manual.

## Topic reference

Chapter filenames are stable URLs. Use the learning path above for a first
application and the grouped reference below when adding a specific capability.
Each chapter starts with a concrete flow, followed by its contract and API details.

<!-- docsite:nav-groups -->

### Core application model

| Chapter | Covers |
|---------|--------|
| [Getting started](01-getting-started.md) | Installation, a first API and application construction. |
| [Project layout](01a-project-layout.md) | One file, flat modules, namespaced modules by concern, discovery and tests. |
| [Configuration](29-services-yaml.md) | How `config/services.yaml` works: parameters, environment files, services, bindings, overlays and typed settings. |
| [Secrets](29a-secrets.md) | Encrypted secrets for each environment and the `gebweb secrets` command. |
| [Configuration sections](29b-configuration-sections.md) | Every section you can write, by what it sets up. |
| [Backend configuration](29c-backend-sections.md) | Logging, mail, storage, caching, Redis and message brokers. |
| [Routing and decorators](02-routing.md) | HTTP methods, prefixes, path parameters and route metadata. |
| [Parameter binding](03-parameter-binding.md) | Typed path, query, body and header inputs. |
| [Reading the request](03a-reading-requests.md) | The request object, raw bodies, XML, YAML and CSV input, and body limits. |
| [Responses](04-responses.md) | Typed JSON output, response builders, HTML, files and streams. |
| [Validation](05-validation.md) | Field assertions, custom validators and failure responses. |
| [Dependency injection](06a-dependency-injection.md) | Constructor wiring, lifetimes, interfaces, parameters and test dependencies. |
| [Serialization groups](07-serialization-groups.md) | Read/write field filtering and resource defaults. |
| [Application best practices](39-best-practices.md) | Typed boundaries, dependency lifetimes, ownership and verification. |

### Persistence and data

| Chapter | Covers |
|---------|--------|
| [Repositories and `@ApiResource`](06-repositories.md) | Repository contracts, generated CRUD routes and pagination. |
| [Database connections and concurrency](06b-database-connections.md) | Pool ownership, sizing, admission limits, workers, multiple databases and shutdown. |
| [Transactions](06c-transactions.md) | `@Transactional` on routes and background handlers, `gebweb.transaction`, commit and rollback rules, test rollback. |
| [Entities and repositories](06d-entities.md) | Raw SQL mapped to classes, `@Entity`, `SqlRepository<T>`, criteria, paging, relations, transactions and `@ApiResource`. |
| [Factories and seeders](06e-factories-and-seeders.md) | `Factory<T>` definitions, states, sequences and related rows, seeders, `gebweb db seed` and test rollback. |
| [Full-text search](06f-full-text-search.md) | `@Searchable` entities, ranked `search`, SQLite FTS5 and PostgreSQL indexes, `gebweb search reindex`. |
| [Database migrations](17-migrations.md) | Versioned SQL with SQLite, PostgreSQL and MySQL, and migrations generated from entities. |

### Browser applications

| Chapter | Covers |
|---------|--------|
| [Views and templates](04a-views.md) | Templates, inheritance, filters, escaping, context injection and HTMX. |
| [CSRF protection](23-csrf.md) | Token cookies, form fields, request headers and route exemptions. |
| [Flash messages](24-flash.md) | Session-backed messages, response-aware updates and one-shot rendering. |
| [Session stores](24a-session-stores.md) | Built-in stores, the memory and encrypted cookie stores, configuration and custom stores. |
| [Forms](25-forms.md) | `Form<T>`: a form drawn, checked and shown again from one input class, with lists, rows, choices and files. |
| [Drawing forms](25a-drawing-forms.md) | Template helpers, field options, adding rows and replacing the markup. |
| [Multi-step forms](25b-multi-step-forms.md) | `Wizard<T>`: one input class for each step, where steps are kept and what is checked. |
| [Form redirects](25c-form-redirects.md) | Validation redirects for hand-written forms, field errors, old input and multipart text fields. |
| [Asset pipeline](26-assets.md) | Fingerprints, manifests, templates, reload modes and root containment. |
| [Internationalisation](30-i18n.md) | Locale negotiation, catalogs, translation helpers, formatting and caching. |
| [Tutorial: an event-booking site](38-tutorial-event-booking.md) | A configured server-rendered site: accounts, forms, a transactional capacity rule, email and tests. |
| [Tutorial: a team task board](38a-tutorial-task-board.md) | A configured JSON API: JWT sign-in, per-team policies, validation, cursor pagination, OpenAPI, a reminder job and a TypeScript page. |

### Identity and security

| Chapter | Covers |
|---------|--------|
| [Security overview](27-security-overview.md) | What is protected by default, by attack, with the options, the limits and a production checklist. |
| [Authentication, JWTs and authorization](08-auth.md) | Authenticators, user injection, signed tokens and roles. |
| [Authorization policies](08a-authorization-policies.md) | Rules that decide who may act on which record. |
| [Security](27-security.md) | Browser headers, CSP, HSTS, request limits and related security guides. |
| [Web application firewall and abuse guard](27a-waf.md) | What the request guards check, rolling them out and every WAF option. |
| [Tuning the WAF](27e-waf-tuning.md) | Letting legitimate requests through: exclusions, scopes, route policies and large bodies. |
| [Custom WAF rules](27c-waf-custom-rules.md) | Your own signatures and checks, and the built-in lists. |
| [Bans and the abuse guard](27d-bans-abuse-guard.md) | Refusing repeat offenders and scanners, managing bans and sharing them between instances. |
| [Signed URLs](27b-signed-urls.md) | Expiring HMAC-signed links, `@ValidSignature`, key rotation and absolute links. |
| [Multi-tenancy](31-multi-tenancy.md) | Trusted tenant resolution, injection and repository scoping. |
| [Feature flags](31a-feature-flags.md) | `@Feature` gating, rollout percentages, allow-lists, environment overrides, stores and the view helper. |
| [OIDC and OAuth2 sign-in](33-oidc.md) | Provider configuration, PKCE callbacks, claim resolution and sessions. |
| [Building authentication](40-authentication.md) | Password login, JWT verification, account lookup and key management boundaries. |
| [Account flows](40a-account-flows.md) | Email verification, password reset, remember-me, TOTP two-factor sign-in, lockout and `@RequiresVerified`. |

### Application integrations

| Chapter | Covers |
|---------|--------|
| [Middleware](09-middleware.md) | Writing middleware, ordering, per-route overrides and finding out why a request was refused. |
| [Built-in middleware](09a-built-in-middleware.md) | CORS, request ids, compression, ETags, timing, rate limits and admission control. |
| [Caching and idempotency](10-caching.md) | Response stores, locale-aware keys, tags, invalidation and idempotent writes. |
| [WebSockets and SSE](11-websockets-and-sse.md) | Upgrades, broadcasts, streaming and connection ownership. |
| [File uploads](12-file-uploads.md) | Multipart inputs, typed uploads and storage boundaries. |
| [OpenAPI and SwaggerUI](13-openapi.md) | Generated schemas, metadata, protected docs and interactive requests. |
| [Plugins](16-plugins.md) | Typed plugins, setup order and application extension points. |
| [Background jobs](18-background-jobs.md) | Durable jobs, retry policy, workers, schedules and ownership. |
| [Scheduled tasks](18b-scheduled-tasks.md) | Cron expressions, direct and queued runs, and runs that must not overlap. |
| [Distributed locks](18a-distributed-locks.md) | Owner-token leases, `withLock`, database, Redis and memory stores, and non-overlapping scheduled tasks. |
| [Events](19-events.md) | Synchronous subscribers, lifecycle hooks and error handling. |
| [Mailer](20-mailer.md) | Typed mail, test transports, provider setup and queued delivery. |
| [File storage](21-storage.md) | Memory, disk and S3 backends, uploads and streaming reads. |
| [Message brokers](22-messaging.md) | Queue/topic configuration, handlers, workers and delivery semantics. |
| [LLM integration](28-llm.md) | Provider configuration, typed results, test backends and request ownership. |
| [MCP servers](28a-mcp.md) | Serve MCP tools, resources and prompts over HTTP with the app's services and authentication. |
| [Outbound webhooks](34-webhooks.md) | Subscriptions, signed jobs, retry thresholds and receiver verification. |
| [Outbound HTTP clients](34a-http-client.md) | Named clients, retry and backoff, circuit breaker, bulkhead, events and metrics. |

### Development and operations

| Chapter | Covers |
|---------|--------|
| [Testing](14-testing.md) | TestClient, OpenAPI contract tests, cookies, multipart bodies, client identity and both runtimes. |
| [The `gebweb` CLI](15-cli.md) | Every command, with dev, doctor, build, Docker, routes, migrations, seeding, workers and secrets. |
| [Creating a project](15a-new-projects.md) | `gebweb new`, its project types and the services it can set up. |
| [Generators](15b-generators.md) | Controllers, entities, jobs and tests from `gebweb generate`, and typed clients from an OpenAPI document. |
| [Health checks](32-health-checks.md) | Liveness/readiness, the ops bundle, metrics and graceful drain. |
| [Concurrency and shared state](35-concurrency.md) | Shared lifetimes, Store operations, snapshots and transaction limits. |
| [Profiler](36-profiler-bar.md) | Per-request profiles of queries, HTTP calls, templates, logs and more; the bar, the `/_profiler` pages and their access rules, and `response.profile()` in tests. |
| [Deployment: the standard server entrypoint](37-deployment.md) | CLI options, HTTPS, trusted proxies, logging and shutdown. |
| [Logging](37a-logging.md) | Levels, JSON output, several destinations, file rotation and request lines. |
| [Serving with `geblang serve`](37b-geblang-serve.md) | Running an app under the language's own server command. |

## Conventions

- Complete examples declare their imports. Named files belong at the paths
  shown; runnable checks use the earlier files from that chapter.
- Public handlers use typed DTOs and output classes. HTML/file helpers return
  shaped dictionaries; native HTTP builders return `http.Response`.
- Use constructor injection and register infrastructure before discovery.
  The standard entry point checks CLI arguments before opening resources.
- Run application tests on both runtimes. Use real HTTP checks for server,
  proxy, cache and standalone-build behavior that in-process tests cannot prove.
