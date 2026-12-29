# Entities and repositories

<!-- doctest:strict -->

Gebweb's data access stays close to SQL. You can always write the query
yourself and let the `db` row mapper turn rows into objects. For the common
cases, an `@Entity` class and a `SqlRepository<T>` write the inserts, updates,
lookups and paging for you, using the same mapper. Every query runs when you
call a method, and related rows load only when you ask for them: there is no
lazy loading, identity map or unit of work.

| You want to | See |
|---|---|
| Map your own SQL to objects | [Raw SQL mapped to classes](#raw-sql-mapped-to-classes) |
| Describe a table as a class | [Declaring an entity](#declaring-an-entity) |
| Find, save, delete and page rows | [SqlRepository](#sqlrepository) |
| Filter rows | [Criteria](#criteria) |
| Load related rows | [Relations](#relations) |
| Use a repository in handlers | [In an application](#in-an-application) |
| Serve an entity as a REST API | [With `@ApiResource`](#with-apiresource) |
| Create the tables | [Generating a migration from entities](17-migrations.md#generating-a-migration-from-entities) |

## Raw SQL mapped to classes

`rows.mapTo(Class)` and `rows.as(Class)` build objects from a result. A field
takes the column with its exact name, its snake_case name (`createdAt` reads
`created_at`), or the name given by `@Column("name")`, and values are
converted to the field types. The Geblang manual's database reference
describes the rules in full. This example builds a `gebweb.Database` by hand
around its own connection to show the mapper alone:

<!-- doctest:code-config shows the row mapper on a hand-built gebweb.Database -->
<!-- doctest:run -->
```gb
import db;
import gebweb;
import io;

class Note {
    int id;
    string body;
    bool pinned = false;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec(
    "create table notes (id integer primary key, body text not null, pinned integer not null default 0)"
);
conn.exec("insert into notes (body, pinned) values ('first', 1), ('second', 0)");

let database = gebweb.Database(conn);
for (note in database.query("select * from notes order by id").mapTo(Note)) {
    io.println("${note.id} ${note.body} ${note.pinned}");
}
let pinned = database.query("select * from notes where pinned = ?", 1).as(Note).first() as Note;
io.println(pinned.body);
```

```text
1 first true
2 second false
first
```

In an application, inject `gebweb.Database` rather than building one, so the
queries use the configured connection and join the request's transaction; see
[Request transactions](06c-transactions.md). The rest of this chapter does
that, with a throwaway in-memory database declared in
`config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

## Declaring an entity

An entity is a class with `@Entity("table")` and one `@Id` field:

<!-- doctest:file library.gb -->
```gb
module library;
import gebweb;

@Entity("authors")
export class Author {
    @Id
    ?int id = null;

    string name = "";

    @Transient
    list<Book> books = [];
}

@Entity("books")
export class Book {
    @Id
    ?int id = null;

    int authorId = 0;

    string title = "";

    @Column("published_year")
    ?int year = null;

    @Transient
    ?Author author = null;
}

export class BookRepository extends gebweb.SqlRepository<Book> {
    func BookRepository(gebweb.Database database) {
        parent(database, Book);
    }

    func byAuthor(int authorId): list<Book> {
        return this.findBy({"authorId": authorId});
    }
}

export func schema(gebweb.Database database): void {
    database.exec("create table authors (id integer primary key autoincrement, name text not null)");
    database.exec(
        "create table books (id integer primary key autoincrement, author_id integer not null, title text not null, published_year integer)"
    );
}
```

| Decorator | Where | Effect |
|-----------|-------|--------|
| `@Entity("table")` | class | Marks an entity. Without an argument the table is the class name in snake_case. |
| `@Id` | field | The single-column primary key. An entity has exactly one. |
| `@Column("name")` | field | The column, when it is not the field name in snake_case. |
| `@Column(insertable: false)` | field | Never written by an insert, for a column the database fills, such as a default timestamp. |
| `@Column(updatable: false)` | field | Written by the insert only. |
| `@Column(length: N)`, `@Column(precision: P, scale: S)`, `@Column(sqlType: "...")` | field | The column type `gebweb migrate diff` writes; see [Database migrations](17-migrations.md#column-types). Reads and writes ignore them. |
| `@Transient` | field | Not a column. Give it a default or a nullable type, since rows do not fill it. |
| `@Searchable("field", ...)` | class | Indexes string fields for `search`; see [Full-text search](06f-full-text-search.md). |

Writes use the `@Column` name or the field name in snake_case. Reads use the
row mapper, so the class also maps rows from your own SQL. Write `@Column`
bare, not as `@gebweb.Column`, because the mapper looks for that name.

Fields hold the same types the mapper reads. A nested class, list, set or dict
is stored as JSON text, a backed enum as its value, and a plain enum as its
variant name.

## SqlRepository

`gebweb.SqlRepository<T>(database, EntityClass)` takes a `gebweb.Database`
(or a plain `db.Connection`, which never joins a request transaction). Use it
directly, or subclass it to add your own queries, as `BookRepository` does.
`gebweb.database(app)` returns the app's `gebweb.Database` over the default
connection:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import library;

let database = gebweb.database(gebweb.app([], {"docs": false}));
library.schema(database);
let books = library.BookRepository(database);

let book = library.Book();
book.authorId = 1;
book.title = "Notes";
books.save(book);
io.println(book.id);

book.year = 1843;
books.save(book);
io.println((books.find(1) as library.Book).year);
io.println(books.find("1") != null);
io.println(books.find("one"));

let second = library.Book();
second.authorId = 1;
second.title = "Engines";
books.save(second);
io.println(books.count());
io.println(books.byAuthor(1).length());
io.println(books.delete(book));
io.println(books.exists(1));
```

```text
1
1843
true
null
2
2
true
false
```

`save` inserts when the id is unset (`null`, `0` or `""`) or names no row, and
updates otherwise. After an insert of an unset id, the id the database
generated is set on the entity: PostgreSQL returns it with `RETURNING`, and
SQLite and MySQL report the last insert id. Generated ids therefore need an
auto-increment, serial or identity column. For an id you assign yourself, such
as a UUID string, set it before `save`.

| Method | Returns | Effect |
|--------|---------|--------|
| `find(id)` | `T` or `null` | The row with this id. A text id is converted to the id field's type, and one that does not convert finds nothing. |
| `findAll(query = null)` | `list<T>` | Every row by id, or the rows a query builder selects. |
| `findBy(criteria)` | `list<T>` | Rows matching the criteria, by id. |
| `findOneBy(criteria)` | `T` or `null` | The first match by id. |
| `count(criteria = null)` | `int` | The number of rows, or of matches. |
| `exists(idOrCriteria)` | `bool` | Whether the id or the criteria match a row. |
| `save(entity)` | `T` | Insert or update, as above. Returns the entity. |
| `insert(entity)`, `update(entity)` | `T` | One of the two, when you know which. |
| `delete(entityOrId)` | `bool` | Deletes one row; `false` when nothing matched. |
| `deleteBy(criteria)` | `int` | Deletes the matches; returns how many. |
| `list(page)` | `list<T>` | One `gebweb.Page`, ordered by `page.sort` (a field name) and then id. |
| `findPage(criteria, page)` | `list<T>` | One page of the matches, ordered like `list`, with the limit and offset in the query. |
| `listByCursor(cursor)` | `CursorPage<T>` | Keyset paging, below. |
| `query(sql, args...)` | `list<T>` | Your SQL, each row mapped onto `T`. |
| `queryOne(sql, args...)` | `T` or `null` | Your SQL, the first row mapped onto `T`. |
| `builder()` | `gebweb.Query` | A query builder over the entity's table. |

### Criteria

Criteria are a dict from field names to values, or a query builder condition:

<!-- doctest:fragment context=script -->
```gb
import gebweb.query as query;

@Entity("people")
class Person {
    @Id
    int id = 0;

    string name = "";

    ?string email = null;
}

let people = gebweb.SqlRepository<Person>(db.Connection("sqlite", ":memory:"), Person);
people.findBy({"name": "Ada"});
people.findBy({"email": null});
people.findBy({"id": [1, 2, 3]});
people.findBy(query.like("name", "A%"));
people.findAll(people.builder().where(query.gt("id", 10)).orderBy(query.desc("name")).limit(5));
```

A value compares with `=`, `null` with `IS NULL`, and a list with `IN`. Text
values are converted to the field's type, so a filter read from a query string
works for an `int` field. Dict keys are field names, while query builder
conditions name columns. An unknown field or a value that does not convert
raises `gebweb.errors.BadRequestError`, which becomes a 400 in a handler.

## Relations

Related rows load explicitly, one query per relation for a whole list, so
listing authors with their books never runs a query per author:

- `loadMany(parents, field, ChildClass, foreignKey)` loads the children whose
  `foreignKey` field holds a parent's id and sets each parent's `field` to its
  list.
- `loadOne(items, field, RelatedClass, foreignKey)` loads the entity that each
  item's `foreignKey` field refers to and sets `field`, or `null` when there is
  none.

<!-- doctest:run -->
```gb
import gebweb;
import io;
import library;

let database = gebweb.database(gebweb.app([], {"docs": false}));
library.schema(database);
database.exec("insert into authors (name) values ('Ada'), ('Grace')");
database.exec(
    "insert into books (author_id, title) values (1, 'Notes'), (2, 'Compilers'), (1, 'Engines')"
);

let authors = gebweb.SqlRepository<library.Author>(database, library.Author);
let books = gebweb.SqlRepository<library.Book>(database, library.Book);

let everyone = authors.loadMany(authors.findAll(), "books", library.Book, "authorId");
for (author in everyone) {
    io.println("${author.name}: ${author.books.length()}");
}
for (book in books.loadOne(books.findAll(), "author", library.Author, "authorId")) {
    io.println("${book.title} by ${(book.author as library.Author).name}");
}
```

```text
Ada: 2
Grace: 1
Notes by Ada
Compilers by Grace
Engines by Ada
```

The related field is `@Transient`, so saving the parent never writes it. Keys
are sent in chunks of `RELATION_CHUNK_SIZE` (500), so a very long list runs a
few queries rather than one.

## In an application

A constructor can ask for `gebweb.SqlRepository<Author>` for any `@Entity`
class, with no registration: the app builds the repository the first time it is
needed and shares it after that.

- **Subclasses.** `BookRepository` also needs no registration: it is built like
  any other class and gets `gebweb.Database` injected.
- **Errors.** Asking for a repository fails with a clear error when no `@Entity`
  class has that name, or when entities in two modules share it. Call
  `gebweb.useRepository(app, Entity)` to register the one you mean.
- **From code.** `gebweb.repositoryFor(app, Entity)` returns the app's
  repository for an entity.
- **Connection.** Repositories use the app's `gebweb.Database`, so the app needs
  a default connection from its `database` section.

Repositories run every statement through `gebweb.Database`, so their writes
join a `@Transactional` request and roll back with it:

<!-- doctest:file library_app.gb -->
```gb
module library_app;
import gebweb;
import library;

class NewBook {
    ?int authorId;

    @Assert.notBlank
    string title;
}

@Controller("/authors")
class AuthorController extends gebweb.Controller {
    gebweb.SqlRepository<library.Author> authors;
    library.BookRepository books;

    func AuthorController(gebweb.SqlRepository<library.Author> authors, library.BookRepository books) {
        this.authors = authors;
        this.books = books;
    }

    @Get("")
    func index(): list<dict<string, any>> {
        list<dict<string, any>> out = [];
        for (author in this.authors.loadMany(this.authors.findAll(), "books", library.Book, "authorId")) {
            out.push({"name": author.name, "books": author.books.length()});
        }
        return out;
    }

    @Post("/{id}/books")
    @Transactional
    func addBook(int id, NewBook body): gebweb.Response {
        let book = library.Book();
        book.authorId = id;
        book.title = body.title;
        this.books.save(book);
        if (!this.authors.exists(id)) {
            return this.json({"error": "no such author"}, 404);
        }
        return this.json({"id": book.id}, 201);
    }
}

export func build(): gebweb.GebwebApp {
    let app = gebweb.app([AuthorController], {"docs": false});
    library.schema(gebweb.database(app));
    gebweb.database(app).exec("insert into authors (name) values ('Ada')");
    return app;
}
```

`NewBook.authorId` is nullable because the handler takes the author from the
path; a body field filled from elsewhere must be nullable or defaulted, or a
body that leaves it out fails validation.

The book for a missing author is written and then rolled back with the 404:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import library_app;

let client = gebweb.TestClient(library_app.build());
io.println(client.post("/authors/1/books", {"title": "Notes"}).status);
io.println(client.post("/authors/7/books", {"title": "Lost"}).status);
io.println(client.get("/authors").text());
```

```text
201
404
[{"name":"Ada","books":1}]
```

`gebweb.TestClient(app, {"transaction": true})` and `client.rollback()`
discard a test's repository writes the same way.

## With `@ApiResource`

A resource whose `repositoryClass()` returns `gebweb.SqlRepository` gets the
app's `SqlRepository` for the entity, with nothing else to write:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Entity("products")
@Public
@ApiResource("/products")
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
client.post("/products", {"name": "Kettle", "priceCents": 2999});
client.post("/products", {"name": "Teapot", "priceCents": 1500});
io.println(client.get("/products?sort=priceCents").text());
io.println(client.get("/products?filter=name:Kettle").json()["total"]);
io.println(client.get("/products?sort=secret").status);
```

```text
{"items":[{"id":2,"name":"Teapot","priceCents":1500},{"id":1,"name":"Kettle","priceCents":2999}],"offset":0,"size":25,"total":2}
1
400
```

`sort` and `filter` name entity fields that the read groups expose, and any
other name is a 400. A filtered list runs `findPage` and `count(criteria)`, so
the database returns only the requested page. The generated routes use the
entity's `id` field for the path id, so name the `@Id` field `id` on a resource.

For cursor pagination, return a subclass that adds `listCursor`, which switches
the list route to `?after=` paging (see
[Cursor pagination](06-repositories.md#cursor-pagination)):

<!-- doctest:fragment context=script -->
```gb
import gebweb.repository as repository;

@Entity("events")
class Event {
    @Id
    ?int id = null;

    string name = "";
}

class EventRepository extends gebweb.SqlRepository<Event> {
    func EventRepository(gebweb.Database database) {
        parent(database, Event);
    }

    func listCursor(repository.Cursor cursor): repository.CursorPage<Event> {
        return this.listByCursor(cursor);
    }
}
```

`listByCursor` pages by `cursor.sort`, a field name (`-name` for descending),
or by id when it is empty, and orders ties by id. The sort field must be an
`int`, `float`, `decimal` or `string` field whose column holds no `NULL`s. The
cursor is opaque to clients, and a malformed one is a 400.

## Databases

SQLite, PostgreSQL and MySQL are supported. Identifiers are quoted with double
quotes, or with backticks on MySQL, where query builder conditions are
rewritten to match. Placeholders are always `?`. Generated ids use
`RETURNING` on PostgreSQL and the driver's last insert id elsewhere.

## Reference

- `@Entity("table")`, `@Id`,
  `@Column("name", insertable: bool, updatable: bool, length: int, precision: int, scale: int, sqlType: string)`,
  `@Transient`.
- `gebweb.SqlRepository<T>(database, EntityClass)` and the methods above;
  `entityClass()`, `table()`.
- `gebweb.repositoryFor(app, Entity)`; `gebweb.useRepository(app, Entity)`
  (optional, to choose between same-named entities).
- `gebweb.entityInfo(Entity)`: `table`, `id`, `fields` (each with `name`,
  `column`, `fieldType`, `insertable`, `updatable`) and `field(name)`.
- `gebweb.Database(conn)` for a database outside an application; it joins no
  transaction.
- `gebweb.entityClasses()`: every loaded `@Entity` class, by table name.
  `gebweb.entitySchema(classes = null)`: their table and column metadata as
  dicts, which `gebweb migrate diff` reads.

To create the tables from the entities, see `gebweb migrate diff` in
[Database migrations](17-migrations.md#generating-a-migration-from-entities). To
fill them with test or demo rows, see
[Factories and seeders](06e-factories-and-seeders.md). To rank rows by a search
text, see [Full-text search](06f-full-text-search.md).
