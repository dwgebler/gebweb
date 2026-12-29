# Database migrations

<!-- doctest:strict -->

A migration is a small, ordered change to a database schema, such as creating a
table. Each one is recorded once applied, so every database can be brought up to
the version the application needs. Gebweb applications can apply migrations in
process through the connection of their `database` section, or use the
`gebweb migrate` CLI to operate on versioned SQL files, as a generated project
does. Choose one owner for each schema change: the two runners have different
file formats and independent migration ledgers.

| You want to | See |
|---|---|
| Work with SQL files from the command line | [CLI quickstart](#cli-quickstart) |
| Write a migration file | [SQL file format](#sql-file-format) |
| Look up a command or option | [CLI commands and options](#cli-commands-and-options) |
| Generate a migration from `@Entity` classes | [Generating a migration from entities](#generating-a-migration-from-entities) |
| Keep migrations in application code | [Applying application migrations in process](#applying-application-migrations-in-process) |
| Apply the SQL files from a test or at startup | [Applying the files from code](#applying-the-files-from-code) |
| Tell the CLI which database to use | [Database configuration](#database-configuration) |
| Migrate a live system safely | [Deployment and recovery](#deployment-and-recovery) |

## Applying application migrations in process

For an app that owns its schema, keep the ordered migrations in a module and
apply them to the configured connection in `build`, before the app handles
requests. This also lets tests build the same schema on an in-memory database
without starting another process.

Put this in `src/app_schema.gb`:

<!-- doctest:file app_schema.gb -->
```gb
export func all(): list<dict<string, any>> {
    return [
        {
            "id": "001_create_widgets",
            "sql": "CREATE TABLE widgets (id INTEGER PRIMARY KEY, name TEXT NOT NULL)",
        },
        {
            "id": "002_unique_widget_names",
            "sql": "CREATE UNIQUE INDEX widgets_name ON widgets(name)",
        },
    ];
}
```

The examples use a throwaway in-memory database declared in
`config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

This example applies both migrations to the app's connection, inserts data,
then runs setup again. The second call skips the recorded migrations and keeps
the data:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import app_schema;

let conn = gebweb.connection(gebweb.app([], {"docs": false}));
let first = conn.migrate(app_schema.all());
io.println(first["applied"].length());
io.println(first["skipped"].length());
conn.exec("INSERT INTO widgets (id, name) VALUES (?, ?)", [1, "Notebook"]);

let second = conn.migrate(app_schema.all());
io.println(second["applied"].length());
io.println(second["skipped"].length());
io.println(conn.queryOne("SELECT COUNT(*) AS total FROM widgets")["total"]);
```

```text
2
0
0
2
1
```

| In-process entry / result | Meaning |
|---------------------------|---------|
| `id` | Required non-empty string; identifies the change in `geblang_migrations`. |
| `sql` | Required non-empty SQL string to execute for that change. |
| Result `applied` | List of IDs applied by this call, in supplied order. |
| Result `skipped` | List of IDs already recorded, in supplied order. |

`conn.migrate` uses the supplied list order, not a filename sort. On SQLite,
it applies the batch and updates its ledger in one transaction. If any change
fails, the batch rolls back. There is no `down` block or automatic rollback
command for this API; deploy a new forward migration or use your recovery plan.

For example, this failed batch rolls back both the schema and its version
records. Retrying the valid migrations then applies both from scratch:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import app_schema;

let conn = gebweb.connection(gebweb.app([], {"docs": false}));
let broken = app_schema.all();
broken.push({"id": "003_bad_insert", "sql": "INSERT INTO missing_table VALUES (1)"});
try {
    conn.migrate(broken);
} catch (Error error) {
    io.println("migration failed");
}
let retry = conn.migrate(app_schema.all());
io.println(retry["applied"].length());
io.println(retry["skipped"].length());
```

```text
migration failed
2
0
```

In an application, apply them in the `build` function that the entry point
and the tests share. Repositories receive the same connection by injection,
and the framework closes it at shutdown:

<!-- doctest:file schema_app.gb -->
```gb
module schema_app;
import app_schema;
import gebweb;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    let app = gebweb.app([], opts);
    gebweb.connection(app).migrate(app_schema.all());
    return app;
}
```

See [Getting started](01-getting-started.md) for the complete
`main(args)` -> `cli.checkArgs` -> `build()` -> `gebweb.cli` pattern. Do not
shell out to the CLI to prepare a private in-memory test database: a separate
process opens a different database. To apply the CLI's SQL files in process,
use [`gebweb.migrateFiles`](#applying-the-files-from-code).

## CLI quickstart

The CLI runner reads SQL files from `./migrations/` and records their versions
in `gebweb_schema_migrations`. Run it from the project directory. It connects
to the app's database: `DATABASE_URL`, or the `database` section of
`config/services.yaml` (see [Database configuration](#database-configuration)):

```sh
export DATABASE_URL='sqlite:./app.db'
gebweb migrate create add_users
```

`create` writes `migrations/<UTC timestamp>_add_users.sql`. Edit that file
before running `up`. For example, a file named
`migrations/20260101120000_add_users.sql` could contain:

<!-- doctest:file migrations/20260101120000_add_users.sql -->
```sql
-- +gebweb up
CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL
);

-- +gebweb down
DROP TABLE users;
```

Then:

```sh
gebweb migrate up
gebweb migrate status
gebweb migrate down --steps 1
```

For that single file, the output is:

```text
applied 20260101120000_add_users
applied   20260101120000_add_users
rolled back 20260101120000_add_users
```

The last command drops the users table, including its data. Run it only when
that rollback is intended. Use a temporary database to practise the workflow.

## SQL file format

Use `<version>_<name>.sql` under `migrations/`. The generator uses a 14-digit
UTC timestamp, `YYYYMMDDHHMMSS`, for the version. The runner orders version
strings lexically; keep the same fixed-width format across a project and give
each migration a unique version. The MySQL CLI ledger accepts version strings
up to 255 characters; generated timestamps fit comfortably within that limit.

- `-- +gebweb up` begins the forward SQL.
- `-- +gebweb down` begins the rollback SQL.
- Lines before the first marker are ignored, so the file may have a header.
- A non-empty `up` block is required when applying that file; a non-empty
  `down` block is required when rolling it back.

The version prefix, rather than the whole filename or its contents, identifies
a migration in the CLI ledger. Once a version is applied, changing its SQL does
not run it again. Keep shipped migrations unchanged and add a new one instead.
Do not give two files the same timestamp prefix, even if their names differ.

Each CLI migration runs in its own transaction with its ledger update. On
SQLite and PostgreSQL, transactional DDL lets a failed step roll back the schema
change and the ledger entry together. A later failure does not roll back earlier
successful steps from the same `up` command. Database-specific DDL transaction
rules still apply; do not assume every driver can undo schema changes.

## CLI commands and options

| Command / option | Default | Effect |
|------------------|---------|--------|
| `gebweb migrate create NAME` | No default name | Create a timestamped file with `up` and `down` markers; no database needed. With `--auth-flows`, the file creates the [account flow](40a-account-flows.md#storage) tables instead of an empty template. |
| `gebweb migrate up` | All pending files | Apply unrecorded versions in ascending version order. |
| `up --target VERSION` | No upper bound | Apply pending versions up to and including this version string. |
| `gebweb migrate down` | One applied file | Roll back applied files in descending version order. |
| `down --steps N` | `1` | Roll back up to `N` applied files; `N` must be a positive integer. |
| `gebweb migrate status` | All local migration files | Print each file as `applied` or `pending`. |
| `gebweb migrate diff` | Name `schema_diff`, entry `src/main.gb` | Write a migration from `@Entity` changes; see below. Takes `--name NAME`, `--entry PATH` and repeatable `--ignore-table GLOB`. |
| `--connection NAME` | The default connection | For `up`, `down`, `status` and `diff`: use the connection `NAME` declared under `database.connections`. |
| `DATABASE_URL` | Required for the default connection unless the `database` section sets `url` | Select the database connection. |

`create` lowercases the name, changes spaces and hyphens to underscores and
drops other characters outside ASCII letters, digits and underscores. For
example, `"Add Users Table"` becomes `add_users_table`.

Pass only the version prefix to `--target`, not the name or `.sql` suffix:

```sh
gebweb migrate up --target 20260101120000
```

This is an inclusive upper bound, not a requirement that a file with that exact
version exist. `status` lists local files; it does not report ledger entries
whose files have been removed. `down` likewise needs the applied migration's
file and its rollback SQL. Preserve those files in the deployed migration set.

### Applying the files from code

`gebweb.migrateFiles(conn)` applies the same files in process: each
unrecorded `up` block in version order, in its own transaction, recorded in
`gebweb_schema_migrations`. It returns the `<version>_<name>` of each file it
applied. Use it to prepare a test database, including a private in-memory one,
from the migrations the project deploys:

<!-- doctest:code-config a private test database the example opens and closes itself -->
<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

let conn = db.connect("sqlite::memory:");
io.println(gebweb.migrateFiles(conn));
io.println(gebweb.migrateFiles(conn));
conn.exec("INSERT INTO users (name) VALUES ('Ada')");
io.println(conn.queryOne("SELECT name FROM users")["name"]);
conn.close();
```

Output:

```text
["20260101120000_add_users"]
[]
Ada
```

The directory defaults to `migrations`, relative to the working directory;
pass another as the second argument. `gebweb.migrateFiles(app, dir,
connection)` uses the app's default connection, or the named one. Both runners
share the ledger, so `gebweb migrate status` reports files applied in process
and `gebweb migrate down` can roll them back. `migrateFiles` has no rollback
or `--target`; a failing file stops the run with a `RuntimeError` naming its
version, after the earlier files have been applied.

## Generating a migration from entities

`gebweb migrate diff` compares the app's `@Entity` classes (see
[Entities and repositories](06d-entities.md)) with the live schema of the
database (the default connection, or `--connection NAME`) and writes a new
migration in the format above. It never applies it: read the file, then run
`gebweb migrate up` yourself.

```sh
gebweb migrate diff --name add_orders
```

To find the entities, the command runs the app entry (`src/main.gb`, or
`--entry PATH`) with `GEBWEB_ENTITY_SCHEMA` set. When the entry reaches
`gebweb.cli` or `gebweb.serve`, Gebweb writes the metadata of every loaded
`@Entity` class and returns instead of serving, as `gebweb routes` does for the
route table. An entity counts when the entry's imports load its module, so
import every entity module from the app. An entry that never reaches
`gebweb.cli` or `gebweb.serve` is an error.

Given these entities and a database that already has a `customers` table with
only `id` and `name`:

<!-- doctest:file shop.gb -->
```gb
module shop;
import datetime;

@Entity("customers")
export class Customer {
    @Id
    ?int id = null;

    string name = "";

    ?string email = null;
}

@Entity("orders")
export class Order {
    @Id
    ?int id = null;

    int customerId = 0;

    @Column(precision: 10, scale: 2)
    decimal total = 0;

    bool paid = false;

    ?datetime.Instant placedAt = null;
}
```

the generated SQLite migration is:

```sql
-- Generated by gebweb migrate diff at 2026-11-30T10:00:00Z for sqlite.
-- Statements under "review before enabling" are destructive or change
-- existing columns; they stay commented out until you enable them.

-- +gebweb up
CREATE TABLE "orders" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "customer_id" INTEGER NOT NULL,
    "paid" BOOLEAN NOT NULL,
    "placed_at" DATETIME,
    "total" NUMERIC(10, 2) NOT NULL
);
ALTER TABLE "customers" ADD COLUMN "email" TEXT;

-- +gebweb down
ALTER TABLE "customers" DROP COLUMN "email";
DROP TABLE "orders";
```

The command prints the file path and one line per change. When the schema
already matches, it prints `no changes`, writes nothing and exits with 0.

| Difference | In the migration |
|------------|------------------|
| A table with no entity's table name | `CREATE TABLE`, with `DROP TABLE` in `down`. |
| An entity field with no column | `ADD COLUMN`, with `DROP COLUMN` in `down`. A `NOT NULL` column gets a zero `DEFAULT` (`0`, `''`, false, `'[]'` or `'{}'`) so existing rows have a value. |
| A `NOT NULL` column whose type has no zero value (an enum, `bytes`, `datetime.Instant`) | Commented out for review: give it a default, backfill, or make the field nullable. MySQL fills such columns itself, so there it is active. |
| A column with no entity field | `DROP COLUMN`, commented out for review. |
| A table with no entity | `DROP TABLE`, commented out for review. Tables named `gebweb_*` and `geblang_*` (the framework's own) are never listed; add `--ignore-table GLOB` for others. |
| A column type the field cannot read | A type change, commented out for review. |
| Nullability that differs from the field | A `NOT NULL` change, commented out for review. |

A review item is a `-- review before enabling: ...` line followed by the
statement, and its reverse in `down`, as SQL comments. Uncomment both halves
once you have checked the data. SQLite cannot alter a column in place, so its
type and nullability items describe the table rebuild instead of giving SQL.

Indexes and unique constraints are not compared, because entities do not
declare them; add them with `gebweb migrate create`. The full-text index of a
`@Searchable` entity is the exception, below. Column order follows the
id and then the field names in alphabetical order, which is how reflection
reports them.

### Column types

The column type comes from the field type:

| Field type | SQLite | PostgreSQL | MySQL |
|------------|--------|------------|-------|
| `int` | `INTEGER` | `BIGINT` | `BIGINT` |
| `float` | `REAL` | `DOUBLE PRECISION` | `DOUBLE` |
| `decimal` | `NUMERIC` | `NUMERIC` | `DECIMAL(38, 10)` |
| `decimal` with `@Column(precision: P, scale: S)` | `NUMERIC(P, S)` | `NUMERIC(P, S)` | `DECIMAL(P, S)` |
| `string` | `TEXT` | `TEXT` | `TEXT` |
| `string` with `@Column(length: N)` | `VARCHAR(N)` | `VARCHAR(N)` | `VARCHAR(N)` |
| `bool` | `BOOLEAN` | `BOOLEAN` | `BOOLEAN` |
| `bytes` | `BLOB` | `BYTEA` | `LONGBLOB` |
| `datetime.Instant` | `DATETIME` | `TIMESTAMPTZ` | `DATETIME(6)` |
| A string-backed or plain enum | `TEXT` | `TEXT` | `VARCHAR(255)` |
| An int-backed enum | `INTEGER` | `BIGINT` | `BIGINT` |
| A class, `list<T>`, `dict<K, V>` or `T[]` (stored as JSON) | `TEXT` | `TEXT` | `TEXT` |

- A nullable field (`?T`) makes a nullable column; any other field is
  `NOT NULL`.
- An `int` `@Id` is the auto-increment primary key: `INTEGER PRIMARY KEY
  AUTOINCREMENT` on SQLite, `BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY
  KEY` on PostgreSQL and `BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY` on MySQL,
  which is what `SqlRepository` needs to fill generated ids. Any other `@Id` is
  a `NOT NULL PRIMARY KEY` of its type; a string id is `VARCHAR(255)` on MySQL,
  which cannot index `TEXT`.
- An enum's backing type is read from the field's default value, so give an
  int-backed enum field a default, or set the type yourself.
- `@Column(sqlType: "...")` sets the column type verbatim and overrides the
  table.
- SQLite returns a `NUMERIC` column as a float. To keep every digit of a
  decimal there, use `@Column(sqlType: "TEXT")`.

When comparing with an existing column, the diff accepts any type the row
mapper reads for that field rather than the exact name above. An `int` field
accepts any integer column, a `bool` field a boolean or integer column, a
`string` field any character type, a `datetime.Instant` field a date, time,
text or integer column, and a JSON field a JSON or text column.

### Full-text search indexes

For an entity marked `@Searchable` (see
[Full-text search](06f-full-text-search.md)), the diff also writes its search
index after the table, with the reverse in `down`:

| Database | `up` | `down` |
|----------|------|--------|
| SQLite | The `<table>_fts` FTS5 table, its `_ai`, `_ad` and `_au` triggers, and a `rebuild` that indexes the existing rows. | Drops the triggers and the FTS5 table. |
| PostgreSQL | The generated `search_vector` column, the `<table>_search_idx` GIN index, and a column comment that records the definition. | Drops the index and the column. |
| MySQL | Nothing; the command prints a warning that full-text search is not supported. | |

When the index already matches the entity there is no change. When the fields,
weights, language or tokenizer differ, or when the entity is no longer
`@Searchable`, the rebuild or drop is a review item, with the old definition
recreated in `down`. SQLite virtual tables and their shadow tables are never
proposed for `DROP TABLE`, and the `search_vector` column is never proposed for
`DROP COLUMN`.

## Database configuration

The CLI finds the database the way the app does:

- **Environment.** Existing process values win, followed by `.env.local`
  (`.env.test` when `GEBWEB_ENV` is `test`), then `.env`. File values never
  overwrite an existing process variable, including an empty one, and a
  malformed line is an error naming the file and line. As in the app, a file
  cannot set `GEBWEB_ENV`.
- **Configuration.** The CLI does not run the app factory to obtain its
  connection. It reads only the `database` section of `config/services.yaml`,
  with that file's imports and the `services_<GEBWEB_ENV>.yaml` overlay
  (lower-cased).
- **No section.** Unlike the app, which creates connections only when the
  section exists, the CLI also works without it: `DATABASE_URL` alone is enough
  for `gebweb migrate`.

| Source | Used for |
|--------|----------|
| `DATABASE_URL` | The default connection; wins over the section's `url`. `DATABASE_URL_FILE` names a file to read it from when it is unset. |
| `DATABASE_<NAME>_URL` | The named connection (`--connection NAME`); wins over its `url`. A `_FILE` variable works the same way. |
| `database.url`, `database.connections.NAME.url` | The URL when the variable is not set. |
| Pool and SQLite keys of the section | Applied like the same URL options below. |
| `DB_DRIVER` | The driver for a URL without a scheme: `sqlite`, `postgres` (or `postgresql`), `mysql`. |

Markers in the section resolve as follows:

- **`%env(...)%`** works as in the app, including typed markers, defaults and
  `NAME_FILE`, against the same environment.
- **`%secret()%`** uses the same order as the app's default store: the `NAME`
  variable or `NAME_FILE`, then `config/secrets/<env>/NAME.enc` with
  `GEBWEB_SECRETS_KEY` or `config/secrets/<env>.key`, then the legacy
  `config/secrets.enc`. The CLI does not see a provider registered in code or a
  `secrets` section that moves the vault; give such a database URL an `%env()%`
  marker instead.
- **`%parameter%`** needs the running app, so the CLI rejects it.

`gebweb worker dlq` (without `--entry`) uses the same connection, and takes
`--connection NAME` too.

| URL form | CLI driver / interpretation |
|----------|-----------------------------|
| `sqlite:./app.db` or `sqlite://./app.db` | SQLite, relative to the CLI working directory. |
| `sqlite:///var/db/app.db` | SQLite, absolute file path. |
| `sqlite::memory:` | Private SQLite database for this process only. |
| `postgres://user:pass@host:5432/dbname` | PostgreSQL through pgx. |
| `postgresql://user:pass@host:5432/dbname` | Same PostgreSQL driver. |
| `mysql://user:pass@host:3306/dbname` | MySQL URL translated into the driver's connection string; percent-encoded user names and passwords are decoded and `parseTime=true` is added unless set. |

The URL rules are the same as Geblang's `db.connect(url)`:

- **Paths.** A path after `sqlite:` names the file literally, and
  `sqlite:////var/db/app.db` is the same absolute path.
- **Query parameters** are checked the same way: the pool options
  (`maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs`, `connMaxIdleTimeMs`) and
  the SQLite tuning options (`busyTimeoutMs`, `wal`, `synchronous`,
  `foreignKeys`, `cacheSizeKb`, `mmapSizeMb`, `tempStoreMemory`, `txLock`) must
  have valid values, and any other parameter on a `sqlite:` URL is an error.
  PostgreSQL and other MySQL parameters reach the driver unchanged.
- **SQLite options** apply to the CLI's own connection the same way the app
  applies them, so `foreignKeys=true` is enforced while migrations run, and a
  file database gets WAL, `synchronous(NORMAL)` and a five-second busy timeout
  unless the URL changes them.
- **Pool options** are validated but not applied, since the CLI makes a
  short-lived connection; one `DATABASE_URL` serves both the app and its
  migrations.
- **Error messages** mask the URL password.

A generated project keeps a scheme-prefixed URL in `DATABASE_URL`, such as
`sqlite:./app.db`, so the app and the CLI read one value. A connection string
without a scheme takes its driver from `DB_DRIVER`: for example
`DB_DRIVER=sqlite` with `DATABASE_URL=./app.db`, or a MySQL driver DSN with
`DB_DRIVER=mysql`.

Use SQL for the chosen database. The runner does not translate SQLite
`AUTOINCREMENT`, PostgreSQL types, MySQL DDL or SQL dialect differences.
`gebweb migrate diff` writes its SQL for the database it connects to.

## Deployment and recovery

- Commit migrations with the code that requires them. Test the complete set
  against a fresh database and an upgrade from the previous application version.
- Have one deployment step own migration execution. Neither runner provides a
  deployment-wide migration lock; do not start competing migration processes.
- For rolling deployments, make the first schema change compatible with both
  old and new application versions. Remove old columns only after old processes
  have stopped using them.
- Keep transactions small, and plan for locks and large data backfills. Moving
  a large table's data during every web-process startup can delay availability.
- Test rollback SQL with representative data, and take backups where data loss
  matters. A `down` block is code, not a backup or a guarantee of reversibility.
- Use one migration ledger for each change. Running the CLI and then applying
  the same `CREATE TABLE` through `conn.migrate` does not make either runner
  aware of the other's version history.

The durable job engine has a separate maintenance migration API,
`gebweb.migrateJobs(conn, opts)`. It is not a general application-schema runner;
see [Background jobs](18-background-jobs.md) before changing an existing job
queue's schema.

## Reference

| Surface | Source of changes | Ledger | Rollback support |
|---------|-------------------|--------|------------------|
| `conn.migrate(migrations)` | Ordered `{id, sql}` values in application code | `geblang_migrations` | No automatic down migration. |
| `gebweb migrate up/down/status` | Versioned SQL files in `./migrations/` | `gebweb_schema_migrations` | Explicit SQL `down` blocks. |
| `gebweb.migrateFiles(conn, dir)` | The same SQL files, applied in process | `gebweb_schema_migrations` | Through `gebweb migrate down`. |
| `gebweb migrate diff` | `@Entity` classes against the live schema | Writes a file for `up` | Generated `down` block. |

Related chapters: [Getting started](01-getting-started.md),
[Repositories](06-repositories.md),
[Entities and repositories](06d-entities.md),
[Factories and seeders](06e-factories-and-seeders.md),
[Database connections](06b-database-connections.md), [The CLI](15-cli.md),
[Background jobs](18-background-jobs.md), and [Deployment](37-deployment.md).
