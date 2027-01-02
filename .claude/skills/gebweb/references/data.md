# Gebweb data reference

<!-- doctest:strict -->

Databases in a Gebweb 1.15.1 app: connections, SQL, entities, transactions,
migrations, test data and generated CRUD. Data access stays close to SQL; the
language's `db` module (see the `geblang` skill) does the work underneath.

## Connections

The `database` section builds the default connection pool at startup, injects
it into any `db.Connection` constructor parameter, and closes it at shutdown:

```yaml
database:
  url: "sqlite:app.db"
  connections:
    reports:
      url: "postgres://user:pass@db/reports"
```

- `DATABASE_URL` overrides the default URL and `DATABASE_<NAME>_URL` a named
  one (which must still be declared). Drivers: `sqlite` (`sqlite:FILE`,
  `sqlite::memory:`), `postgres`, `mysql`.
- `@Connection("reports") db.Connection conn` injects a named connection.
- `gebweb.connection(app, name = "default")` returns one outside DI;
  `gebweb.app([], {"connections": {"default": "sqlite::memory:"}})` replaces a
  URL, which is how tests get a private database.
- The pool is shared by every request; a repository holds it and no other
  state. Pool and admission options are in the manual.

Manual: [database-connections](https://geblang.com/gebweb/docs/database-connections.html),
[services-yaml](https://geblang.com/gebweb/docs/services-yaml.html#databases).

## SQL and gebweb.Database

Write SQL with `?` placeholders and map rows onto classes. Inject
`gebweb.Database` instead of `db.Connection` when statements should join the
request transaction; it has `exec`, `query`, `queryOne`, `transaction()`,
`inTransaction()` and `connection()`. `gebweb.database(app)` returns the app's
instance.

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Note {
    int id;
    string body;
    bool pinned = false;
}

let database = gebweb.database(gebweb.app([], {"docs": false}));
database.exec(
    "create table notes (id integer primary key, body text not null, pinned integer not null default 0)"
);
database.exec("insert into notes (body, pinned) values (?, ?), (?, ?)", "first", 1, "second", 0);
for (note in database.query("select * from notes order by id").mapTo(Note)) {
    io.println("${note.id} ${note.body} ${note.pinned}");
}
let row = database.queryOne("select count(*) as n from notes where pinned = ?", 1);
io.println(row["n"]);
```

```text
1 first true
2 second false
1
```

`mapTo(Class)` and `conn.queryOne(Class, sql, args...)` fill fields from
columns, converting `snake_case` columns to `camelCase` fields and integer
flags to `bool`.

Manual: [entities](https://geblang.com/gebweb/docs/entities.html).

## Entities and SqlRepository

`@Entity("table")` with one `@Id` field; `gebweb.SqlRepository<T>` writes the
common queries. Subclass it to add your own:

<!-- doctest:file library.gb -->
```gb
module library;
import gebweb;

@Entity("books")
export class Book {
    @Id
    ?int id = null;

    string title = "";

    @Column("published_year")
    ?int year = null;

    @Transient
    string label = "";
}

export class BookRepository extends gebweb.SqlRepository<Book> {
    func BookRepository(gebweb.Database database) {
        parent(database, Book);
    }

    func since(int year): list<Book> {
        return this.query("select * from books where published_year >= ? order by id", year);
    }
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import library;

let app = gebweb.app([], {"docs": false});
gebweb.database(app).exec(
    "create table books (id integer primary key autoincrement, title text not null, published_year integer)"
);
let books = gebweb.resolve(app, library.BookRepository) as library.BookRepository;

let emma = library.Book();
emma.title = "Emma";
emma.year = 1815;
books.save(emma);
let dune = library.Book();
dune.title = "Dune";
dune.year = 1965;
books.save(dune);

io.println("${emma.id} ${books.count()}");
io.println((books.find(2) as library.Book).title);
io.println(books.find("nope"));
io.println(books.findBy({"title": "Emma"}).length());
io.println(books.since(1900)[0].title);
io.println(books.delete(emma));
io.println(books.exists(1));
```

```text
1 2
Dune
null
1
Dune
true
false
```

| Method | Returns |
|---|---|
| `find(id)`, `findOneBy(criteria)` | `T` or `null`; a text id that does not convert finds nothing |
| `findAll(query = null)`, `findBy(criteria)` | `list<T>`, ordered by id |
| `count(criteria = null)`, `exists(idOrCriteria)` | `int`, `bool` |
| `save(entity)` | inserts when the id is unset or names no row, else updates; fills the id |
| `insert`, `update`, `delete(entityOrId)`, `deleteBy(criteria)` | `T`, `T`, `bool`, `int` |
| `list(page)`, `listByCursor(cursor)` | a page, keyset paging |
| `query(sql, args...)`, `queryOne(sql, args...)`, `builder()` | your SQL mapped onto `T`; a query builder |

- Decorators: `@Column("name", insertable: false, updatable: false, length:,
  precision:, scale:, sqlType:)`, `@Transient` (not a column; give it a
  default), `@Searchable(...)` for full-text search.
- `gebweb.useRepository(app, Entity)` / `gebweb.repositoryFor(app, Entity)`
  register and fetch a plain `SqlRepository` for an entity.
- Relations load explicitly with `loadMany(parents, field, Child,
  foreignKey)`; there is no lazy loading.
- Soft delete: `gebweb.markDeleted`, `restore`, `excludeDeleted`,
  `withTrashed`, `onlyTrashed`.

Manual: [entities](https://geblang.com/gebweb/docs/entities.html),
[full-text-search](https://geblang.com/gebweb/docs/full-text-search.html).

## Request transactions

`@Transactional` on a handler or controller (or a `transactions` section with
`all: true`) runs the request in one transaction on the default connection.
A response status below 400 commits after the handler returns; 400 or above,
or any exception, rolls back. Only statements through `gebweb.Database` (and
`SqlRepository`, framework stores and `gebweb.enqueue`) join it.
An `async` action runs in the request and joins the transaction; a task it
starts itself does not. `async.call(fn, ...)` runs an `async` method inside it.
With `all: true`, `@NoTransaction` on a handler or controller opts out; use it for
routes that wait for another service. A method decorator beats the class one.

`@Transactional` also works on `@Job`, `@Scheduled` and `@OnMessage` methods or
their class: each run has its own transaction and a throw rolls it back. On an
`@On` method it has no effect and logs a warning. Anywhere else,
`gebweb.transaction(app, func(): any { ... })` commits on return, rolls back and
rethrows on a throw, and joins an open transaction.

<!-- doctest:run -->
```gb
import gebweb;
import io;

class OrderInput {
    @Assert.notBlank
    string item;

    int quantity;
}

@Controller("/orders")
class OrderController extends gebweb.Controller {
    gebweb.Database database;

    func OrderController(gebweb.Database database) {
        parent();
        this.database = database;
    }

    @Post("")
    @Transactional
    func create(@Body OrderInput body): gebweb.Response {
        this.database.exec("insert into orders (item) values (?)", body.item);
        if (body.quantity <= 0) {
            this.badRequest("quantity must be positive");
        }
        return this.created({"item": body.item}, "/orders");
    }
}

let app = gebweb.app([], {"docs": false});
gebweb.database(app).exec("create table orders (item text not null)");
let client = gebweb.TestClient(app);
io.println(client.post("/orders", {"item": "tea", "quantity": 1}).status);
io.println(client.post("/orders", {"item": "cake", "quantity": 0}).status);
io.println(gebweb.database(app).queryOne("select count(*) as n from orders")["n"]);
```

```text
201
400
1
```

`gebweb.TestClient(app, {"transaction": true})` runs a test's requests in one
transaction that `client.rollback()` discards.

Manual: [transactions](https://geblang.com/gebweb/docs/transactions.html).

## Migrations

Files `migrations/<YYYYMMDDHHMMSS>_<name>.sql` with `-- +gebweb up` and
`-- +gebweb down` blocks:

```sql
-- +gebweb up
CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, text TEXT NOT NULL);

-- +gebweb down
DROP TABLE notes;
```

| Command | Effect |
|---|---|
| `gebweb migrate create NAME` | a new timestamped file |
| `gebweb migrate up [--target VERSION]` | apply pending files in version order |
| `gebweb migrate down [--steps N]` | roll back the latest |
| `gebweb migrate status` | applied / pending per file |
| `gebweb migrate diff [--name N]` | write (not apply) a migration from `@Entity` changes; destructive statements are commented out |
| `--connection NAME` | use a named connection |

The commands read the `database` section and `DATABASE_URL`. Never edit an
applied migration; add a new one. An app that owns its schema can instead
apply an ordered list in process with `conn.migrate([{"id": ..., "sql":
...}])`, which skips recorded ids. To apply the CLI's own files in process
(for example to prepare a test database), call `gebweb.migrateFiles(conn)` or
`gebweb.migrateFiles(app)`; it shares the CLI's ledger.

Manual: [migrations](https://geblang.com/gebweb/docs/migrations.html).

## Factories and seeders

`gebweb.Factory<T>(database, Entity, definition)` builds entities with
defaults; tests state only the fields they care about. `make` builds unsaved,
`create` inserts. Pass `null` as the database for a factory that only builds:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import library;

let books = gebweb.Factory<library.Book>(null, library.Book, func(gebweb.FactoryContext f): dict<string, any> {
    return {"title": "Book ${f.n}", "year": 1900 + f.n};
});
books.defineState("classic", {"year": 1850});
let first = books.make();
let old = books.state("classic").make({"title": "Emma"});
io.println("${first.title} ${first.year} ${first.id}");
io.println("${old.title} ${old.year}");
io.println(books.makeMany(2).length());
```

```text
Book 1 1901 null
Emma 1850
2
```

Other methods: `create`, `createMany`, `raw`, `sequence(field, values)`,
`seed(value)`, `reset()`; `gebweb.factory(app, Entity, definition)` binds one
to the app's database. A `gebweb.Seeder` subclass implements
`run(database)` (and optionally `order()`); `gebweb db seed [--class NAME]`
runs every loaded seeder in one transaction.

Manual: [factories-and-seeders](https://geblang.com/gebweb/docs/factories-and-seeders.html).

## @ApiResource

`@ApiResource("/path", opts)` on an entity class generates LIST, CREATE, READ,
REPLACE, PATCH and DELETE routes with validation, paging, filtering and
OpenAPI. Outside `dev` and `test` the class needs an auth gate (`@Auth`,
`@RequiresRole`, ...) or `@Public`, its own or a parent class's (the nearest
class with either decides), or the app fails to start. The class must declare `static func repositoryClass(): any`;
returning `gebweb.SqlRepository` uses the app's repository for the entity:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Entity("products")
@ApiResource("/products")
@Public
class Product {
    @Groups("read")
    @Id
    ?int id = null;

    @Groups("read", "write")
    @Assert.notBlank
    string name = "";

    @Groups("read", "write")
    int priceCents = 0;

    static func repositoryClass(): any {
        return gebweb.SqlRepository;
    }
}

let app = gebweb.app([Product], {"docs": false});
gebweb.connection(app).exec(
    "create table products (id integer primary key autoincrement, name text not null, price_cents integer not null)"
);
let client = gebweb.TestClient(app);
client.post("/products", {"name": "Kettle", "priceCents": 2999, "id": 50});
client.post("/products", {"name": "Teapot", "priceCents": 1500});
io.println(client.get("/products?sort=priceCents").text());
io.println(client.patch("/products/1", {"priceCents": 2500}).json()["priceCents"]);
io.println("${client.get("/products/9").status} ${client.get("/products?limit=500").status}");
```

```text
{"items":[{"id":2,"name":"Teapot","priceCents":1500},{"id":1,"name":"Kettle","priceCents":2999}],"offset":0,"size":25,"total":2}
2500
404 400
```

- Options: `operations` (a subset such as `["LIST", "READ"]`), `readGroups`
  (default `["read"]`), `writeGroups` (default `["write"]`). Fields the server
  controls, such as `id`, get read groups only, so a client's `id` is ignored.
- List query: `limit` 1..100 (default 25), `offset` >= 0, `sort=field`,
  `filter=field:value`, naming only fields the read groups expose; anything
  else is a 400.
- `@Policy("Entity")` methods `view`, `create`, `update` and `delete` gate the
  generated routes. The list drops items `view` denies and then omits `total`.
  Generated creates call `create(user, entity)`; a one-argument `create(user)`
  is the type-level rule `@Can("create", ...)` runs and is skipped there.
- Only fields tagged with a write group are writable; untagged fields are
  read-only. A writable resource with no such field fails at startup.
  `writeGroups: "all"` also accepts untagged fields (startup warns outside dev).
- A repository with `listCursor(Cursor): CursorPage<T>` switches LIST to
  `?after=` cursor paging.
- A hand-written repository implements
  `gebweb.repository.Repository<T>` (`find`, `list`, `save`, `delete`, plus
  optional `count`, `findBy` and `findPage(criteria, page)`).
- A controller route on the same method and path replaces a generated one.

Manual: [repositories](https://geblang.com/gebweb/docs/repositories.html),
[serialization-groups](https://geblang.com/gebweb/docs/serialization-groups.html).

## Query builder

`import gebweb.query as query;` builds parameterised SQL:

<!-- doctest:run -->
```gb
import gebweb.query as query;
import io;

let stmt = query.Query("users")
    .where(query.eq("status", "active"))
    .where(query.in_("role", ["admin", "owner"]))
    .orderBy(query.desc("created_at"))
    .limit(10)
    .select(["id", "name"]);
io.println(stmt["text"]);
io.println(stmt["params"]);
```

```text
SELECT "id", "name" FROM "users" WHERE ("status" = ? AND "role" IN (?, ?)) ORDER BY "created_at" DESC LIMIT 10
["active", "admin", "owner"]
```

Conditions: `eq`, `neq`, `gt`, `ge`, `lt`, `le`, `like`, `in_`, `isNull`,
`notNull`, `raw(sql, params)`; several `where` calls are ANDed and
`a.or(b)` groups an OR; orders `asc`, `desc`; ends
`select(columns)`, `count()`, `delete()`. Run it with
`conn.query(stmt["text"], stmt["params"])`. Column names must come from your
code, never from the request.

Manual: [repositories](https://geblang.com/gebweb/docs/repositories.html#query-builder).
