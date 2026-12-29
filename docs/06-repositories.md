# Repositories and `@ApiResource`

<!-- doctest:strict -->

A repository is a class that owns the storage for one kind of entity: it runs
the SQL, turns rows into objects, and gives the rest of the app a small typed
API. Controllers and services depend on repositories and never see SQL.

When an entity is plain create-read-update-delete data, `@ApiResource` goes
further: give the entity class the decorator and a repository that implements
`Repository<T>`, and Gebweb generates the REST routes, request binding,
validation, field filtering, paging and OpenAPI documentation for it.

| You want to | See |
|---|---|
| Generate a REST API for an entity | [A resource backed by SQLite](#a-resource-backed-by-sqlite) |
| Skip writing the repository | [Entities and repositories](06d-entities.md#with-apiresource) |
| See, limit or replace the routes | [The generated routes](#the-generated-routes) |
| Require a login or a role | [Who may call the routes](#who-may-call-the-routes) |
| Choose which fields clients read and write | [Options](#options) |
| Write your own repository | [The repository interface](#the-repository-interface) |
| Page, sort and filter a list | [Paging](#paging) |
| Use a repository from a controller | [Repositories without `@ApiResource`](#repositories-without-apiresource) |
| Build SQL without joining strings | [Query builder](#query-builder) |
| Keep deleted rows | [Soft delete](#soft-delete) |

## A resource backed by SQLite

The entity declares its fields, which of them clients may read and write, and
its validation rules. The repository implements `Repository<Product>`, plus
the optional `count` and `findBy`, and maps rows with `mapTo` (the
`price_cents` column fills `priceCents`). For an entity stored in one table,
`gebweb.SqlRepository` provides all of these methods; see
[Entities and repositories](06d-entities.md#with-apiresource). This chapter
writes the repository by hand to show the contract:

<!-- doctest:file product.gb -->
```gb
module product;
import db;
import gebweb.query as query;
import gebweb.repository as repository;

@Public
@ApiResource("/products")
export class Product {
    @Groups("read")
    ?int id;

    @Groups("read", "write")
    @Assert.notBlank
    string name;

    @Groups("read", "write")
    @Assert.range(min: 0)
    int priceCents;

    static func repositoryClass(): any {
        return ProductRepository;
    }
}

let sortColumns = {"name": "name", "priceCents": "price_cents", "": "id"};

export class ProductRepository implements repository.Repository<Product> {
    db.Connection conn;

    func ProductRepository(db.Connection conn) {
        this.conn = conn;
    }

    func find(string id): ?Product {
        if (!id.isInt()) {
            return null;
        }
        return this.conn.queryOne(Product, "SELECT * FROM products WHERE id = ?", id.toInt());
    }

    func list(repository.Page page): list<Product> {
        string column = (sortColumns[page.sort] ?? "id") as string;
        let order = page.direction == "desc" ? query.desc(column) : query.asc(column);
        let stmt = query.Query("products")
            .orderBy(order)
            .limit(page.size)
            .offset(page.offset)
            .select([]);
        return this.conn.query(stmt["text"] as string, stmt["params"]).mapTo(Product);
    }

    func findBy(dict<string, string> criteria): list<Product> {
        let q = query.Query("products").orderBy(query.asc("id"));
        if (criteria.contains("name")) {
            q = q.where(query.like("name", "%" + criteria["name"] + "%"));
        }
        let stmt = q.select([]);
        return this.conn.query(stmt["text"] as string, stmt["params"]).mapTo(Product);
    }

    func count(): int {
        let row = this.conn.queryOne("SELECT count(*) AS n FROM products");
        return (row as dict<string, any>)["n"] as int;
    }

    func save(Product p): Product {
        if (p.id == null) {
            let result = this.conn.exec(
                "INSERT INTO products (name, price_cents) VALUES (?, ?)",
                p.name,
                p.priceCents
            );
            p.id = result["lastInsertId"] as int;
        } else {
            this.conn.exec(
                "UPDATE products SET name = ?, price_cents = ? WHERE id = ?",
                p.name,
                p.priceCents,
                p.id
            );
        }
        return p;
    }

    func delete(string id): void {
        if (id.isInt()) {
            this.conn.exec("DELETE FROM products WHERE id = ?", id.toInt());
        }
    }
}
```

The `database` section supplies the connection the repository takes. These
examples use a throwaway in-memory database:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

Mounting it takes the entity class; the container builds the repository that
`repositoryClass()` names and injects the connection:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import product;

let app = gebweb.app([product.Product]);
gebweb.connection(app).exec(
    "CREATE TABLE products (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, price_cents INTEGER NOT NULL)"
);
let client = gebweb.TestClient(app);

let created = client.post("/products", {"id": 99, "name": "Kettle", "priceCents": 2999});
io.println("${created.status} ${created.text()}");
client.post("/products", {"name": "Toaster", "priceCents": 1999});
client.post("/products", {"name": "Teapot", "priceCents": 1500});

io.println(client.get("/products?sort=priceCents&limit=2").text());
io.println(client.get("/products?filter=name:pot").text());
io.println(client.request("PATCH", "/products/1", {"priceCents": 2499}, {}).text());
io.println(client.post("/products", {"name": "", "priceCents": -1}).status);
io.println("${client.delete("/products/1").status} ${client.get("/products/1").status}");
```

Output:

```text
201 {"id":1,"name":"Kettle","priceCents":2999}
{"items":[{"id":3,"name":"Teapot","priceCents":1500},{"id":2,"name":"Toaster","priceCents":1999}],"offset":0,"size":2,"total":3}
{"items":[{"id":3,"name":"Teapot","priceCents":1500}],"offset":0,"size":25,"total":1}
{"id":1,"name":"Kettle","priceCents":2499}
422
204 404
```

- The client's `"id": 99` was ignored: `id` is only in the `read` group, so
  clients cannot write it.
- `@Assert` rules on the entity are checked on create, replace and update,
  so the invalid product is a 422.
- `sort` is mapped through a whitelist of columns. Gebweb already rejects a
  `sort` or `filter` field the read groups hide, but the repository must
  still never pass the name to SQL unchecked.
- The repository is a shared singleton holding only the connection pool, so
  concurrent requests can use it safely. Nothing registers it: the framework
  opens the configured connection at startup and closes it at shutdown.

### Listing the resource or letting discovery mount it

A resource is mounted in either of two ways, as a controller is. Listing it in
`gebweb.app([product.Product])`, as above, or in `gebweb.addControllers`,
mounts exactly the listed classes. Called with no list, `gebweb.app()`
discovers every loaded `@ApiResource` class along with the `@Controller`
classes, so importing the resource's module from the module that builds the
app is enough:

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import io;
import product;

let app = gebweb.app([], {"docs": false});
gebweb.connection(app).exec(
    "CREATE TABLE products (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, price_cents INTEGER NOT NULL)"
);
io.print(gebweb.formatRouteTable(gebweb.routes(app)));
let client = gebweb.TestClient(app);
io.println(client.post("/products", {"name": "Kettle", "priceCents": 2999}).status);
```

```text
METHOD  PATH                          HANDLER
GET     /products                     Product.listProduct
POST    /products                     Product.createProduct
GET     /products/{id}                Product.getProduct
PUT     /products/{id}                Product.replaceProduct
PATCH   /products/{id}                Product.patchProduct
DELETE  /products/{id}                Product.deleteProduct
201
```

Discovery registers the routes without building anything: the repository is
resolved through the container on the first request, so `gebweb routes`, the
route table and the OpenAPI document list a discovered resource without
opening a database. A resource that is both listed (or added) and discovered
is mounted once. A nonempty list is still the complete set: discovery then
mounts no resource or controller. A subclass of a resource is a separate
resource only when it carries its own `@ApiResource`.

## The generated routes

| Operation | Name in `operations` | Route | Repository call |
|-----------|----------------------|-------|-----------------|
| List | `LIST` (or `GET`) | `GET /products` | `list(page)`, or `findPage(criteria, page)` or `findBy(criteria)` with a filter, or `listCursor(cursor)` |
| Create | `CREATE` (or `POST`) | `POST /products` | `save(entity)`, 201 |
| Read | `READ` (or `GET_ONE`) | `GET /products/{id}` | `find(id)`, 404 when null |
| Replace | `REPLACE` (or `PUT`) | `PUT /products/{id}` | `find(id)` then `save(entity)`; fields not sent are cleared |
| Update | `PATCH` | `PATCH /products/{id}` | `find(id)`, changes only the fields sent, then `save(entity)` |
| Delete | `DELETE` | `DELETE /products/{id}` | `delete(id)`, 204 |

A create, replace or update body that is malformed JSON, or holds more values
than `maxBodyValues`, is answered 400.

To expose fewer operations, list them:
`@ApiResource("/products", {"operations": ["LIST", "READ"]})`. An unknown name
stops the app with the list of valid names. A controller route on the same
method and path replaces the generated one, so you can keep the generated routes
and write one by hand:

<!-- doctest:fragment context=script -->
```gb
@Controller("/products")
class ProductSearch {
    @Get("")
    func list(?string q): dict<string, any> {
        return {"query": q, "items": []};
    }
}
```

## Who may call the routes

Every resource must say who may call it:

- **A gate** (`@Auth`, `@RequiresRole`, `@RequiresPermission`, `@Can` or
  `@RequiresVerified`) applies to every generated route.
- **`@Public`** serves the routes to anyone.

Either may come from a class the resource class extends, and the nearest one
decides. When `GEBWEB_ENV` is not `dev` or `test`, a resource with neither stops
`gebweb.app` with an error naming the class and its path; `dev` and `test` log a
warning at startup. See
[Policies on `@ApiResource` routes](08a-authorization-policies.md#policies-on-apiresource-routes).

### Decorators on the resource class

A decorator that works on a controller class works on an `@ApiResource` class
too, and applies to every generated route: `@Auth`, `@RequiresRole`,
`@RequiresPermission`, `@Can`, `@RequiresVerified`, `@RateLimit`, `@MaxBody`,
`@Cors`, `@Waf`, `@Middleware`, `@CsrfExempt`, `@ValidSignature`,
`@Transactional`, `@NoTransaction`, `@Feature`, `@Cache`, `@Deprecated`,
`@ApiVersion` and `@Tag`. Some details:

- **`@ApiVersion("v2")`** moves the routes under `/v2`.
- **`@Cache`** stores only the GET routes. Creating, replacing, updating or
  deleting a row does not clear it, so give it a short `ttl` or clear its tags
  after writes.
- **`@RateLimit`** on the class gives each generated route its own limit, as it
  does on a controller.
- **Inheritance.** Auth gates also come from the classes the resource class
  extends. `@RateLimit`, `@AuthRateLimit`, `@MaxBody`, `@Cors` and `@Waf` apply
  only from the resource class itself.

## Options

The second argument of `@ApiResource` is an options dict:

| Key | Default | Effect |
|-----|---------|--------|
| `operations` | all six | The operations to generate, by the names in the table above. |
| `readGroups` | `["read"]` | Groups used to serialize responses. |
| `writeGroups` | `["write"]` | Groups a request body may set, or `"all"`; other fields are ignored. |

A request body can set only the fields tagged with one of the write groups;
untagged fields are never written, and are left out of responses when any field
of the class has `@Groups`. A resource that creates or updates entities and has
no field in a write group fails at startup. Tag fields the server controls, such
as `id` or timestamps, with read groups only. See
[Serialization groups](07-serialization-groups.md).

`"writeGroups": "all"` also accepts every untagged field from a request body.
Outside the dev environment, startup logs a warning for each such resource that
tags no field for writing. A `create` policy (see
[Policies on `@ApiResource` routes](08a-authorization-policies.md#policies-on-apiresource-routes))
can also check each new entity.

## Field types

A create, replace or patch converts each value to the field's declared type by
the rules of a [`@Body` class](03-parameter-binding.md#request-bodies):

| Field | JSON value |
|-------|------------|
| an enum with values | one of the values, such as `"live"` |
| an enum without values | a case name, such as `"Blue"` |
| `datetime.Instant` | an ISO 8601 string, such as `"2026-01-31T10:20:30Z"` |
| `money.Money` | `{"amount": "1.50", "currency": "GBP"}`, always the whole value |
| `decimal` | a number or its text |
| `set<T>`, `list<T>`, `dict<string, T>` | an array or object whose members fit `T`; a set drops repeats |
| a class | an object; a class with a static [`__deserialize`](03-parameter-binding.md#request-bodies) gets it as sent |

A `bytes` field cannot be written from JSON; use an
[upload](12-file-uploads.md). A value that does not fit is a 400 that names the
field, such as `field "status": has no case for "gone"`, and nothing is saved.

A patch updates the fields it names inside a nested object and keeps the rest.
When the object's class has a `__deserialize` and the patch names none of the
class's writable fields, as in `{"name": {"full": "Ada Lovelace"}}`,
`__deserialize` builds a new value instead, which replaces every writable
field; have it throw for keys it does not know. When the class uses `@Groups`,
the fields the client cannot write keep their values.

## The repository interface

`gebweb.repository.Repository<T>` has four methods:

| Method | Called for | Notes |
|--------|------------|-------|
| `find(string id): ?T` | read, replace, update | Return null for an unknown id, including one that is not a valid id at all. |
| `list(Page page): list<T>` | list | `page.offset`, `page.size`, `page.sort`, `page.direction`. |
| `save(T entity): T` | create, replace, update | Insert when the entity is new, update otherwise; return it with its id. |
| `delete(string id): void` | delete | Deleting an unknown id is not an error. |

Ids arrive as strings from the path, so a repository with integer keys checks
and converts them, as `ProductRepository` does with `isInt` and `toInt`.

Gebweb also uses these methods when the repository has them:

| Method | Effect |
|--------|--------|
| `count(): int` | Adds `total` to unfiltered list responses. |
| `findBy(dict<string, string> criteria): list<T>` | Handles `?filter=field:value` (repeat for several fields). Gebweb pages the matches by `offset` and `limit` and reports their number as `total`. Only honour fields you expect, as `findBy` above does. |
| `findPage(dict<string, string> criteria, Page page): list<T>` | Handles a filtered list in place of `findBy`, returning only the requested page so the database applies the limit. The repository's `count(criteria)` then gives `total`. `SqlRepository` has both. |
| `listCursor(Cursor cursor): CursorPage<T>` | Switches listing to cursor pagination, below. |

## Paging

A list request takes `offset` (default 0), `limit` (default 25, at most 100),
`sort` and `direction` (`asc` or `desc`). A `limit` outside 1 to 100, a negative
`offset` or a non-number is a 400, so a client cannot ask for an unbounded page.
The response is `{"items": [...], "offset": 0, "size": 25, "total": 3}`, with
`total` present when the repository has `count` or the request was filtered.

`filter` and `sort` (also `-field` with cursor paging) may name only fields
the resource's read groups expose. Any other name, including a field that
exists but is hidden, is a 400 Problem response, so a client cannot probe
hidden values by filtering or ordering on them.

When the entity has a `view` policy, the list leaves out the items the caller
may not view and omits `total`: the repository counts rows the policy hides,
so reporting it would reveal how many there are. A page can then hold fewer
items than `size`; keep paging by `offset` (or `nextCursor`) until a page is
empty. Scoping the query in the repository avoids short pages.

### Cursor pagination

Offset paging slows down on large tables because the database still walks
every skipped row. A repository with `listCursor` gets keyset paging instead:
each response carries an opaque `nextCursor`, and the client sends it back as
`?after=` for the next page.

<!-- doctest:fragment context=script -->
```gb
import gebweb.repository as repository;

class Product {
    int id;
    string name;
}

class ProductRepository {
    db.Connection conn;

    func ProductRepository(db.Connection conn) {
        this.conn = conn;
    }

    func listCursor(repository.Cursor cursor): repository.CursorPage<Product> {
        int after = cursor.after == "" ? 0 : repository.decodeCursor(cursor.after).toInt();
        list<Product> rows = this.conn.query("SELECT id, name FROM products WHERE id > ? ORDER BY id LIMIT ?", after, cursor.size + 1).mapTo(
            Product
        );
        list<Product> items = rows.slice(
            0,
            rows.length() < cursor.size ? rows.length() : cursor.size
        );
        ?string next = rows.length() > cursor.size ? repository.encodeCursor(items[items.length() - 1].id as string) : null;
        return repository.CursorPage<Product>(items, next);
    }
}
```

The response is `{"items": [...], "nextCursor": "..."}`, with `nextCursor` null
on the last page. `limit` sets `cursor.size`; `offset`, `direction` and `count`
are not used. A filtered request still goes to `findPage` or `findBy`. The
repository decodes and validates the cursor, and clients must treat it as
opaque. The [cursor resources example](examples/cursor_resources.html) shows
validation of a malformed cursor.

## Repositories without `@ApiResource`

Most repositories serve ordinary controllers, as in
[Getting started](01-getting-started.md#a-repository). They need not implement
`Repository<T>`: give them the methods your controllers and services need,
register the instance in `build`, and inject it. Use `@ApiResource` when the
generated REST contract is what you want, and controllers when the routes do
more than store and fetch, such as checking ownership, triggering emails or
spanning several entities.

## Query builder

`gebweb.query` builds parameterised SQL without string concatenation. A chain
starts from `Query(table)` and ends with `select(columns)`, `count()` or
`delete()`, which return `{"text": sql, "params": values}`:

<!-- doctest:run -->
```gb
import gebweb.query as query;
import io;

let stmt = query.Query("users")
    .where(query.eq("status", "active"))
    .where(query.gt("score", 10).or(query.in_("role", ["admin", "owner"])))
    .orderBy(query.desc("created_at"))
    .limit(20)
    .select(["id", "name"]);
io.println(stmt["text"]);
io.println(stmt["params"]);
```

Output:

```text
SELECT "id", "name" FROM "users" WHERE ("status" = ? AND ("score" > ? OR "role" IN (?, ?))) ORDER BY "created_at" DESC LIMIT 20
["active", 10, "admin", "owner"]
```

Pass the result to the connection as `conn.query(stmt["text"], stmt["params"])`.
Values always travel as parameters. Column names are quoted, but they still
must come from your code or a whitelist, not straight from a request.

| Builder | SQL |
|---------|-----|
| `eq`, `neq`, `gt`, `ge`, `lt`, `le` | `=`, `<>`, `>`, `>=`, `<`, `<=` |
| `like(field, pattern)` | `LIKE` |
| `in_(field, values)` | `IN (...)`; an empty list matches nothing |
| `isNull(field)`, `notNull(field)` | `IS NULL`, `IS NOT NULL` |
| `raw(sql, params)` | a literal fragment with its own parameters |
| `.and(other)`, `.or(other)`, `.not()` | combine conditions |
| `asc(field)`, `desc(field)`, `.then(order)` | ordering |
| `.limit(n)`, `.offset(n)` | paging |

The builder has no joins or subqueries; write those queries as SQL.

## Soft delete

Soft delete keeps deleted rows for audit or restore, marking them with a
nullable `deleted_at` Unix time. The helpers set and clear the field and scope
queries:

| Helper | Effect |
|--------|--------|
| `gebweb.markDeleted(entity)` | sets `entity.deleted_at` to now |
| `gebweb.restore(entity)` | sets `entity.deleted_at` to null |
| `gebweb.isDeleted(entity)` | whether it is set |
| `gebweb.excludeDeleted(query)` | adds `deleted_at IS NULL` |
| `gebweb.onlyTrashed(query)` | adds `deleted_at IS NOT NULL` |
| `gebweb.withTrashed(query)` | adds nothing; states the intent |

<!-- doctest:fragment context=script -->
```gb
import gebweb.query as query;

class Note {
    int id;
    ?int deleted_at;
}

class NoteRepository {
    db.Connection conn;

    func NoteRepository(db.Connection conn) {
        this.conn = conn;
    }

    func visible(): list<dict<string, any>> {
        let stmt = gebweb.excludeDeleted(query.Query("notes")).orderBy(query.asc("id")).select([]);
        return this.conn.query(stmt["text"] as string, stmt["params"]).all();
    }

    func softDelete(Note note): void {
        gebweb.markDeleted(note);
        this.conn.exec("UPDATE notes SET deleted_at = ? WHERE id = ?", note.deleted_at, note.id);
    }
}
```

Every query that should hide deleted rows must use `excludeDeleted`,
including `find`, so keep them in the repository.

## Testing

Tests build the app with an in-memory database and the real repository, so the
SQL is exercised too: pass `{"connections": {"default": "sqlite::memory:"}}` to
`gebweb.app`, or declare that URL in the test environment's configuration; see
[Testing](14-testing.md). To isolate a controller from storage, register a
hand-written stub with `gebweb.registerInstance(app, ProductRepository, stub)`
before the first request.

## Reference

- `@ApiResource(path, options = {})` on an entity class with
  `static func repositoryClass(): any`.
- `gebweb.repository.Repository<T>`: `find`, `list`, `save`, `delete`;
  optional `count`, `findBy`, `listCursor`.
- `gebweb.SqlRepository<T>`: all of them for an `@Entity`; see
  [Entities and repositories](06d-entities.md).
- `gebweb.repository.Page`, `Cursor`, `CursorPage<T>(items, nextCursor)`,
  `encodeCursor(text)`, `decodeCursor(cursor)`, `MAX_PAGE_SIZE` (100).
- `gebweb.query`: `Query(table)`, condition and order builders above.
- Soft delete: `gebweb.markDeleted`, `restore`, `isDeleted`,
  `excludeDeleted`, `onlyTrashed`, `withTrashed`.
