# Full-text search

<!-- doctest:strict -->

Mark an entity `@Searchable` and its `SqlRepository` can rank rows by how well
they match a search text. Gebweb uses the database's own full-text engine: an
FTS5 table on SQLite, and a generated `tsvector` column with a GIN index on
PostgreSQL. MySQL is not supported yet; there, search raises an error rather
than returning nothing.

## Declaring a searchable entity

`@Searchable` names the string fields to index, with optional weights:

<!-- doctest:file blog.gb -->
```gb
module blog;
import gebweb;

@Entity("articles")
@Searchable("title", "body", weights: {"title": 3})
export class Article {
    @Id
    ?int id = null;

    string title = "";

    ?string body = null;

    string status = "draft";

    int views = 0;
}

export class ArticleRepository extends gebweb.SqlRepository<Article> {
    func ArticleRepository(gebweb.Database database) {
        parent(database, Article);
    }
}

export func schema(gebweb.Database database): void {
    database.exec(
        "create table articles (id integer primary key autoincrement, title text not null, body text, status text not null, views integer not null)"
    );
    ArticleRepository(database).createSearchIndex();
}

export func add(ArticleRepository articles, string title, ?string body, string status = "published", int views = 0): Article {
    let a = Article();
    a.title = title;
    a.body = body;
    a.status = status;
    a.views = views;
    return articles.save(a);
}
```

| Argument | Default | Effect |
|----------|---------|--------|
| field names | | The `string` or `?string` fields to index, by field name. At least one. |
| `weights: {field: n}` | `1` each | How much a match in each field counts. Positive numbers; at most four distinct values, since PostgreSQL has four weight classes. |
| `language: "name"` | `"simple"` | The PostgreSQL text search configuration. `"simple"` lowercases words without stemming, like SQLite's default; `"english"` also matches `runs` to `running`. |
| `tokenizer: "spec"` | `"unicode61"` | The SQLite FTS5 tokenizer, such as `"porter unicode61"` for English stemming or `"trigram"`. |

A field that is not a persisted string field, an unknown option or an invalid
weight raises `ValueError` when the entity is first used.

## Creating the index

`gebweb migrate diff` writes the index with the table (see
[Database migrations](17-migrations.md#full-text-search-indexes)). On SQLite it
is an external-content FTS5 table named `<table>_fts`, which stores no copy of
the text, plus three triggers that update it on every insert, update and
delete:

```sql
CREATE VIRTUAL TABLE "articles_fts" USING fts5("title", "body", content='articles', content_rowid='rowid', tokenize='unicode61');
CREATE TRIGGER "articles_fts_ai" AFTER INSERT ON "articles" BEGIN
    INSERT INTO "articles_fts" (rowid, "title", "body") VALUES (new.rowid, new."title", new."body");
END;
-- "articles_fts_ad" and "articles_fts_au" remove, and re-add, the old row.
INSERT INTO "articles_fts" ("articles_fts") VALUES ('rebuild');
```

On PostgreSQL it is a stored generated column, `search_vector`, with a GIN
index named `<table>_search_idx`:

```sql
ALTER TABLE "articles" ADD COLUMN "search_vector" tsvector GENERATED ALWAYS AS (setweight(to_tsvector('simple'::regconfig, coalesce("title", '')), 'A') || setweight(to_tsvector('simple'::regconfig, coalesce("body", '')), 'B')) STORED;
CREATE INDEX "articles_search_idx" ON "articles" USING GIN ("search_vector");
```

The database keeps both in step with the table, so writes through
`SqlRepository`, `deleteBy`, your own SQL and other programs are all indexed,
and an index write rolls back with its transaction. Triggers were chosen over
repository hooks for exactly that reason.

For a table created without a migration, as in tests, call
`repository.createSearchIndex()`, which runs the same statements, as the
`schema` function above does. `gebweb.searchIndexStatements(Entity, driver)`
returns them as `{"up": [...], "down": [...]}`.

## Searching

`search(text, opts)` returns the matching entities, best match first, and
`searchCount(text, opts)` how many match. The examples use a throwaway
in-memory database declared in `config/services.yaml`, through the app's
`gebweb.Database`:

<!-- doctest:file config/services.yaml -->
```yaml
database:
  url: "sqlite::memory:"
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import blog;

let database = gebweb.database(gebweb.app([], {"docs": false}));
blog.schema(database);
let articles = blog.ArticleRepository(database);
blog.add(articles, "Cooking with herbs", "A Geblang kitchen story");
blog.add(articles, "Geblang internals", "How the engine works");
blog.add(articles, "Gardening", null);

for (a in articles.search("geblang")) {
    io.println(a.title);
}
io.println(articles.searchCount("engine works"));
io.println(articles.search("gard", {"prefix": true})[0].title);
io.println(articles.search("title:cooking OR (").length());
io.println(articles.search("cooking OR internals", {"mode": "raw"}).length());
```

```text
Geblang internals
Cooking with herbs
1
Gardening
0
2
```

The title match ranks first because the title weighs 3 and the body 1. Ties
are ordered by id.

| Option | Default | Effect |
|--------|---------|--------|
| `limit` | none | At most this many results. |
| `offset` | `0` | Skip this many results. |
| `page` | | A `gebweb.Page` instead of `limit` and `offset`. A `sort` field orders before relevance. |
| `where` | | A criteria dict or query builder condition, as for `findBy`. |
| `prefix` | `false` | Match words that start with each term, so `gard` finds `Gardening`. |
| `mode` | `"plain"` | `"raw"` passes the text to the engine unchanged. |

An unknown option, a negative `limit` or `offset`, or `page` together with
`limit` or `offset` raises `ValueError`. `searchCount` takes `where`, `prefix`
and `mode` and ignores paging.

### User text

In the default plain mode, search text is reduced to its words: runs of
letters, digits and combining marks. Every word must match, and the words are
passed to the engine as quoted strings, so operators and punctuation such as
`OR`, `NEAR(`, `title:`, `*`, `-` or quotes are matched as plain words or
dropped. User text can never cause a query syntax error or reach the FTS
syntax. Text with no words matches nothing without querying, and only the
first `MAX_SEARCH_TERMS` (32) words are used. `gebweb.searchTerms(text)` shows
the words a search keeps.

`{"mode": "raw"}` is for queries your code builds: the text is the FTS5 query
syntax on SQLite and the `to_tsquery` syntax on PostgreSQL. A syntax error
raises the driver's error, so never pass user input in raw mode.

## Paging and filters

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.query as q;
import gebweb.repository as repository;
import io;
import blog;

let database = gebweb.database(gebweb.app([], {"docs": false}));
blog.schema(database);
let articles = blog.ArticleRepository(database);
blog.add(articles, "Geblang one", null, "published", 30);
blog.add(articles, "Geblang two", null, "draft", 10);
blog.add(articles, "Geblang three", null, "published", 20);

let page = repository.makePage(1, 1, "", "asc");
io.println(articles.search("geblang", {"page": page})[0].title);
let byViews = repository.makePage(0, 10, "views", "desc");
io.println(
    articles.search("geblang", {"page": byViews}).map(
        func(blog.Article a): string { return a.title; }
    )
);
io.println(articles.searchCount("geblang", {"where": {"status": "published"}}));
io.println(articles.search("geblang", {"where": q.lt("views", 25)}).length());
```

```text
Geblang two
["Geblang one", "Geblang three", "Geblang two"]
2
2
```

Search pages by offset only; cursor paging over a relevance order is not
offered.

## In an application

A repository subclass is injected like any other, and its searches join the
request transaction:

<!-- doctest:file blog_app.gb -->
```gb
module blog_app;
import gebweb.repository as repository;
import gebweb;
import blog;

@Controller("/articles")
class ArticleController extends gebweb.Controller {
    blog.ArticleRepository articles;

    func ArticleController(blog.ArticleRepository articles) {
        this.articles = articles;
    }

    @Get("/search")
    func find(string q, int offset = 0): dict<string, any> {
        let page = repository.makePage(offset, 10, "", "asc");
        return {
            "total": this.articles.searchCount(q),
            "items": this.articles.search(q, {"page": page}).map(
                func(blog.Article a): string { return a.title; }
            ),
        };
    }
}

export func build(): gebweb.GebwebApp {
    let app = gebweb.app([ArticleController], {"docs": false});
    blog.schema(gebweb.database(app));
    let articles = blog.ArticleRepository(gebweb.database(app));
    blog.add(articles, "Geblang notes", "first");
    blog.add(articles, "Other", "more geblang");
    return app;
}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;
import blog;
import blog_app;

let app = blog_app.build();
let client = gebweb.TestClient(app);
io.println(client.get("/articles/search?q=geblang").text());
io.println(client.get("/articles/search?q=%22%29%28NEAR").text());
io.println(gebweb.search(app, blog.Article, "notes").length());
```

```text
{"total":2,"items":["Geblang notes","Other"]}
{"total":0,"items":[]}
1
```

`gebweb.search(app, Entity, text, opts)` searches through the app's
`SqlRepository<Entity>`.

## Rebuilding an index

Rows written before the index existed are indexed by the migration that
creates it. To rebuild an index later, for example after restoring a backup
without its FTS table contents, run:

```sh
gebweb search reindex            # every @Searchable entity
gebweb search reindex Article    # one entity class
```

The command runs the app entry with `GEBWEB_SEARCH_REINDEX` set, and
`gebweb.cli` or `gebweb.serve` reindexes on the app's database instead of
serving, as `gebweb db seed` does. In code, `repository.reindexSearch()`
rebuilds one entity's index and returns the table's row count, and
`gebweb.reindexSearch(app, target = null)` rebuilds every searchable entity's,
or the one named by `target` (a class or class name), and returns
`{"entity", "table", "rows"}` for each. On SQLite this is the FTS5 `rebuild`
command; on PostgreSQL the generated column is always current, so it reindexes
the GIN index.

## Databases

| | SQLite | PostgreSQL | MySQL |
|-|--------|------------|-------|
| Index | `<table>_fts` FTS5 table and `_ai`, `_ad`, `_au` triggers | `search_vector` generated column and `<table>_search_idx` | Not supported |
| Ranking | `bm25` with the field weights | `ts_rank` with the weights mapped to classes A to D | |
| Word matching | the `tokenizer` | the `language` configuration | |

The FTS5 table joins on the table's `rowid`, so string ids work as well as
integer ones, but the table must not be `WITHOUT ROWID`. On PostgreSQL the
largest weight maps to class A and smaller ones to B, C and D, and the column
name `search_vector` is reserved. On MySQL, `search`, `searchCount`,
`createSearchIndex` and `reindexSearch` raise `RuntimeError`, `gebweb search
reindex` fails, and `gebweb migrate diff` warns that it wrote no search index.

## Reference

- `@Searchable("field", ..., weights: {field: n}, language: "name", tokenizer: "spec")`.
- `SqlRepository<T>`: `search(text, opts = {})`, `searchCount(text, opts = {})`,
  `createSearchIndex()`, `reindexSearch()`.
- `gebweb.search(app, Entity, text, opts = {})`,
  `gebweb.reindexSearch(app, target = null)`,
  `gebweb.searchIndexStatements(Entity, driver)`, `gebweb.searchTerms(text)`.
- `gebweb.entityInfo(Entity).search`: a `gebweb.SearchSpec` (`columns`,
  `weights`, `language`, `tokenizer`), or `null`.
- `gebweb search reindex [Entity] [--entry FILE]`.

Related chapters: [Entities and repositories](06d-entities.md),
[Database migrations](17-migrations.md) and [The gebweb CLI](15-cli.md).
