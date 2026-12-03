package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const searchAppMain = `import db;
import gebweb;
import sys;

@Entity("articles")
@Searchable(SEARCHABLE)
class Article {
    @Id
    ?int id = null;

    string title = "";

    ?string body = null;
}

@Entity("tags")
class Tag {
    @Id
    ?int id = null;

    string name = "";
}

let app = gebweb.app([], {"docs": false});
gebweb.useTransactions(app, db.Connection("sqlite", sys.getenv("APP_DB") as string));
gebweb.cli(app);
`

func searchApp(searchable string) string {
	return strings.Replace(searchAppMain, "SEARCHABLE", searchable, 1)
}

func searchFixture() []entityTable {
	return []entityTable{{Class: "Article", Table: "articles", Columns: []entityColumn{
		{Field: "id", Column: "id", Type: "int", Nullable: true, Kind: "scalar", ID: true},
		{Field: "title", Column: "title", Type: "string", Kind: "scalar"},
	}, Search: &entitySearch{
		Columns:  []string{"title"},
		SQLite:   &searchDDL{Up: []string{"CREATE VIRTUAL TABLE fts;", "CREATE TRIGGER ai;"}, Down: []string{"DROP TRIGGER ai;", "DROP TABLE fts;"}, Signature: "CREATE VIRTUAL TABLE fts"},
		Postgres: &searchDDL{Up: []string{"ALTER TABLE add;"}, Down: []string{"ALTER TABLE drop;"}, Signature: "gebweb search: simple; title=A"},
	}}}
}

func TestSearchDiffCreatesIndexAfterTheTable(t *testing.T) {
	d := diffSchema(dialectSQLite, searchFixture(), map[string]liveTable{}, nil)
	up, down := splitUpDown(d.render(time.Now()))
	if !strings.Contains(up, "CREATE TABLE \"articles\"") || strings.Index(up, "CREATE TABLE") > strings.Index(up, "CREATE VIRTUAL TABLE fts;") {
		t.Fatalf("index must follow the table:\n%s", up)
	}
	if want := "DROP TRIGGER ai;\nDROP TABLE fts;\nDROP TABLE \"articles\";"; down != want {
		t.Fatalf("down = %q, want %q", down, want)
	}
}

func TestSearchDiffPostgresKeepsTheSearchColumn(t *testing.T) {
	live := liveTables([]introspectRow{{"articles", "id", "bigint", false}, {"articles", "title", "text", false}})
	current := postgresLiveSearch("articles", "setweight(...)", "gebweb search: simple; title=A", "CREATE INDEX articles_search_idx ON public.articles USING gin (search_vector)")
	t2 := live["articles"]
	t2.Search = current
	live["articles"] = t2
	if d := diffSchema(dialectPostgres, searchFixture(), live, nil); !d.empty() {
		t.Fatalf("current index proposed changes: %+v", d.changes)
	}

	t2.Search = postgresLiveSearch("articles", "setweight(old)", "gebweb search: english; title=A", "CREATE INDEX articles_search_idx ON public.articles USING gin (search_vector)")
	live["articles"] = t2
	d := diffSchema(dialectPostgres, searchFixture(), live, nil)
	if len(d.changes) != 1 || d.changes[0].review == "" {
		t.Fatalf("changed definition must be one review item: %+v", d.changes)
	}
	up, down := splitUpDown(d.render(time.Now()))
	for _, want := range []string{`-- DROP INDEX "articles_search_idx";`, `-- ALTER TABLE "articles" DROP COLUMN "search_vector";`, "-- ALTER TABLE add;"} {
		if !strings.Contains(up, want) {
			t.Errorf("up missing %q:\n%s", want, up)
		}
	}
	for _, want := range []string{"-- ALTER TABLE drop;", `GENERATED ALWAYS AS (setweight(old)) STORED;`, "-- CREATE INDEX articles_search_idx ON public.articles USING gin (search_vector);", "IS 'gebweb search: english; title=A';"} {
		if !strings.Contains(down, want) {
			t.Errorf("down missing %q:\n%s", want, down)
		}
	}

	plain := searchFixture()
	plain[0].Search = nil
	d = diffSchema(dialectPostgres, plain, live, nil)
	if len(d.changes) != 1 || !strings.HasPrefix(d.changes[0].summary, "drop search index") || d.changes[0].review == "" {
		t.Fatalf("an index without @Searchable must be a review drop: %+v", d.changes)
	}
}

func TestSearchDiffMySQLWarnsInsteadOfIndexing(t *testing.T) {
	d := diffSchema(dialectMySQL, searchFixture(), map[string]liveTable{}, nil)
	if len(d.changes) != 1 || !strings.HasPrefix(d.changes[0].summary, "create table") {
		t.Fatalf("mysql changes = %+v", d.changes)
	}
	warnings := searchWarnings(dialectMySQL, searchFixture())
	if len(warnings) != 1 || !strings.Contains(warnings[0], "not supported on mysql") || !strings.Contains(warnings[0], "Article") {
		t.Fatalf("warnings = %v", warnings)
	}
	if got := searchWarnings(dialectSQLite, searchFixture()); len(got) != 0 {
		t.Fatalf("sqlite warnings = %v", got)
	}
}

func ftsHits(t *testing.T, conn *sql.DB, term string) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM articles_fts WHERE articles_fts MATCH ?`, term).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSearchMigrateDiffSQLiteRoundTrip(t *testing.T) {
	dbPath := entityProject(t, searchApp(`"title", "body", weights: {"title": 2}`))
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`CREATE TABLE articles (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, body TEXT);
INSERT INTO articles (title, body) VALUES ('Existing geblang row', NULL);`); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"diff", "--name", "search"}); code != 0 {
		t.Fatalf("diff exit code %d", code)
	}
	files := migrationFiles(t)
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	body := readFile(t, files[0])
	for _, want := range []string{
		`CREATE VIRTUAL TABLE "articles_fts" USING fts5("title", "body", content='articles', content_rowid='rowid', tokenize='unicode61');`,
		`CREATE TRIGGER "articles_fts_ai" AFTER INSERT ON "articles" BEGIN`,
		`INSERT INTO "articles_fts" ("articles_fts") VALUES ('rebuild');`,
		`DROP TABLE "articles_fts";`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("migration missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "review before enabling:") {
		t.Errorf("unexpected review items:\n%s", body)
	}
	if code := runMigrate([]string{"up"}); code != 0 {
		t.Fatalf("up exit code %d", code)
	}
	if got := ftsHits(t, conn, "geblang"); got != 1 {
		t.Fatalf("existing row indexed %d times, want 1", got)
	}
	if _, err := conn.Exec(`INSERT INTO articles (title, body) VALUES ('Other', 'geblang body'); UPDATE articles SET title = 'Renamed' WHERE id = 1;`); err != nil {
		t.Fatal(err)
	}
	if got := ftsHits(t, conn, "geblang"); got != 1 {
		t.Fatalf("triggers left %d hits, want 1", got)
	}

	if code := runMigrate([]string{"diff"}); code != 0 {
		t.Fatalf("second diff exit code %d", code)
	}
	if got := migrationFiles(t); len(got) != 1 {
		t.Fatalf("an up-to-date index wrote a migration: %v", got)
	}

	if err := os.WriteFile(filepath.Join("src", "main.gb"), []byte(searchApp(`"title"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"diff", "--name", "narrow"}); code != 0 {
		t.Fatalf("changed diff exit code %d", code)
	}
	files = migrationFiles(t)
	if len(files) != 2 {
		t.Fatalf("files = %v", files)
	}
	changed := readFile(t, files[1])
	if !strings.Contains(changed, "-- review before enabling: the search index of articles does not match @Searchable on Article") ||
		!strings.Contains(changed, `-- CREATE VIRTUAL TABLE "articles_fts" USING fts5("title", content=`) {
		t.Fatalf("changed definition:\n%s", changed)
	}
	if err := os.Remove(files[1]); err != nil {
		t.Fatal(err)
	}

	if code := runMigrate([]string{"down"}); code != 0 {
		t.Fatalf("down exit code %d", code)
	}
	var left int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'articles_fts%'`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("down left %d search objects (%v)", left, err)
	}
}

func TestSearchReindexCommand(t *testing.T) {
	dbPath := entityProject(t, searchApp(`"title", "body"`))
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`CREATE TABLE articles (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, body TEXT);
CREATE TABLE tags (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"diff"}); code != 0 {
		t.Fatalf("diff exit code %d", code)
	}
	if code := runMigrate([]string{"up"}); code != 0 {
		t.Fatalf("up exit code %d", code)
	}
	if _, err := conn.Exec(`INSERT INTO articles (title) VALUES ('alpha'), ('alpha beta'); INSERT INTO articles_fts (articles_fts) VALUES ('delete-all');`); err != nil {
		t.Fatal(err)
	}
	if got := ftsHits(t, conn, "alpha"); got != 0 {
		t.Fatalf("emptied index has %d hits", got)
	}
	out := captureStdout(t, func() int { return runSearch([]string{"reindex", "Article"}) })
	if !strings.Contains(out, "reindexed Article (articles): 2 rows") {
		t.Fatalf("reindex output %q", out)
	}
	if got := ftsHits(t, conn, "alpha"); got != 2 {
		t.Fatalf("reindexed hits = %d, want 2", got)
	}
	if code := runSearch([]string{"reindex"}); code != 0 {
		t.Fatalf("reindex all exit code %d", code)
	}
	if code := runSearch([]string{"reindex", "Tag"}); code != 1 {
		t.Fatalf("non-searchable entity exit code %d, want 1", code)
	}
	if code := runSearch([]string{"reindex", "Missing"}); code != 1 {
		t.Fatalf("unknown entity exit code %d, want 1", code)
	}
}

func TestSearchCommandArguments(t *testing.T) {
	entityProject(t, "import io;\nio.println(\"no app\");\n")
	cases := []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"--help"}, 0},
		{[]string{"rebuild"}, 2},
		{[]string{"reindex", "--entry"}, 2},
		{[]string{"reindex", "--bogus"}, 2},
		{[]string{"reindex", "A", "B"}, 2},
		{[]string{"reindex", "--entry", "src/missing.gb"}, 1},
		{[]string{"reindex"}, 1},
		{[]string{"reindex", "--help"}, 0},
	}
	for _, c := range cases {
		if code := runSearch(c.args); code != c.want {
			t.Errorf("runSearch(%v) = %d, want %d", c.args, code, c.want)
		}
	}
	var help bytes.Buffer
	if code := runHelp(&help, []string{"search"}); code != 0 || !strings.Contains(help.String(), "gebweb search reindex [<Entity>]") {
		t.Fatalf("help %d %q", code, help.String())
	}
}

func TestSearchMigrateDiffPostgresLive(t *testing.T) {
	dbPath := entityProject(t, searchApp(`"title", "body", weights: {"title": 3, "body": 1}`))
	project := filepath.Dir(dbPath)
	conn := postgresMigrationProject(t)
	chdir(t, project)
	if _, err := conn.Exec(`CREATE TABLE articles (id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, title TEXT NOT NULL, body TEXT);
CREATE TABLE tags (id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO articles (title, body) VALUES ('Cooking', 'a geblang recipe'), ('Geblang engines', NULL);`); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"diff", "--name", "search"}); code != 0 {
		t.Fatalf("diff exit code %d", code)
	}
	if code := runMigrate([]string{"up"}); code != 0 {
		t.Fatalf("up exit code %d", code)
	}
	var first string
	if err := conn.QueryRow(`SELECT title FROM articles WHERE search_vector @@ to_tsquery('simple', 'geblang')
ORDER BY ts_rank('{0, 0, 0.3333333333333333, 1}', search_vector, to_tsquery('simple', 'geblang')) DESC LIMIT 1`).Scan(&first); err != nil || first != "Geblang engines" {
		t.Fatalf("top hit %q (%v)", first, err)
	}
	if code := runMigrate([]string{"diff"}); code != 0 {
		t.Fatalf("second diff exit code %d", code)
	}
	if got := migrationFiles(t); len(got) != 1 {
		t.Fatalf("an up-to-date index wrote a migration: %v", got)
	}
	if err := os.WriteFile(filepath.Join("src", "main.gb"), []byte(searchApp(`"title"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"diff", "--name", "narrow"}); code != 0 {
		t.Fatalf("changed diff exit code %d", code)
	}
	files := migrationFiles(t)
	if len(files) != 2 || !strings.Contains(readFile(t, files[1]), "-- review before enabling: the search index of articles does not match") {
		t.Fatalf("changed definition not flagged: %v", files)
	}
	if err := os.Remove(files[1]); err != nil {
		t.Fatal(err)
	}
	if code := runMigrate([]string{"down"}); code != 0 {
		t.Fatalf("down exit code %d", code)
	}
	var left int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'search_vector'`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("down left the search column (%d, %v)", left, err)
	}
}
