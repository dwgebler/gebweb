package main

import (
	"database/sql"
	"os/exec"
	"strings"
	"testing"
)

const migrateFilesMain = `import gebweb;
import io;

let app = gebweb.app([]);
gebweb.loadConfig(app, "config/services.yaml");
io.println(gebweb.migrateFiles(app).join(","));
gebweb.shutdown(app);
`

// The framework runner and the CLI share one ledger, so each skips what the other applied.
func TestMigrateFilesSharesTheCLILedger(t *testing.T) {
	dbPath := entityProject(t, migrateFilesMain)
	writeProjectFile(t, ".", "config/services.yaml", "database:\n  url: \"%env(DATABASE_URL)%\"\n")
	writeMigration(t, ".", "20260101000000", "users",
		"CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL);\nCREATE INDEX users_name ON users (name);",
		"DROP TABLE users;")
	if code := runMigrate([]string{"up"}); code != 0 {
		t.Fatalf("cli up exit code: %d", code)
	}
	writeMigration(t, ".", "20260102000000", "notes",
		"CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT);",
		"DROP TABLE notes;")
	writeMigration(t, ".", "20260103000000", "tags",
		"CREATE TABLE tags (id INTEGER PRIMARY KEY);",
		"DROP TABLE tags;")

	for _, runtime := range []string{"vm", "evaluator"} {
		args := []string{"run", "src/main.gb"}
		if runtime == "evaluator" {
			args = []string{"run", "--disable-vm", "src/main.gb"}
		}
		out, err := exec.Command("geblang", args...).Output()
		if err != nil {
			t.Fatalf("%s run: %v", runtime, err)
		}
		want := "20260102000000_notes,20260103000000_tags"
		if runtime == "evaluator" {
			want = ""
		}
		if got := strings.SplitN(string(out), "\n", 2)[0]; got != want {
			t.Fatalf("%s applied %q, want %q", runtime, got, want)
		}
	}

	status := captureStdout(t, func() int { return runMigrate([]string{"status"}) })
	if strings.Contains(status, "pending") {
		t.Fatalf("cli sees pending migrations after the runner:\n%s", status)
	}
	if code := runMigrate([]string{"down", "--steps", "3"}); code != 0 {
		t.Fatalf("cli down exit code: %d", code)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var remaining int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('users', 'notes', 'tags', 'users_name')").Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("%d migrated objects left after rolling back every version", remaining)
	}
}
