package main

import (
	"database/sql"
	"strings"
	"testing"
)

const seedAppMain = `import db;
import gebweb;
import sys;

@Entity("colors")
class Color {
    @Id
    ?int id = null;

    string name = "";
}

class PrimarySeeder extends gebweb.Seeder {
    func order(): int {
        return 1;
    }

    func run(gebweb.Database database): void {
        let colors = gebweb.Factory<Color>(database, Color);
        colors.sequence("name", ["red", "green", "blue"]);
        colors.createMany(3);
    }
}

class ExtraSeeder extends gebweb.Seeder {
    func order(): int {
        return 2;
    }

    func run(gebweb.Database database): void {
        database.exec("insert into colors (name) values ('black')");
        if (sys.getenv("SEED_FAIL") == "1") {
            throw RuntimeError("extra seeder failed");
        }
    }
}

let app = gebweb.app([], {"docs": false});
gebweb.useTransactions(app, db.Connection("sqlite", sys.getenv("APP_DB") as string));
gebweb.cli(app);
`

func colorNames(t *testing.T, conn *sql.DB) string {
	t.Helper()
	rows, err := conn.Query("SELECT name FROM colors ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

func seedProject(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := entityProject(t, seedAppMain)
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if _, err := conn.Exec("CREATE TABLE colors (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestDBSeedRunsSeedersInOrder(t *testing.T) {
	conn := seedProject(t)
	if code := runDB([]string{"seed"}); code != 0 {
		t.Fatalf("seed exit code %d", code)
	}
	if got := colorNames(t, conn); got != "red,green,blue,black" {
		t.Fatalf("colors = %s", got)
	}
	if code := runDB([]string{"seed", "--class", "ExtraSeeder"}); code != 0 {
		t.Fatalf("seed --class exit code %d", code)
	}
	if got := colorNames(t, conn); got != "red,green,blue,black,black" {
		t.Fatalf("colors after --class = %s", got)
	}
}

func TestDBSeedRollsBackAFailedRun(t *testing.T) {
	conn := seedProject(t)
	t.Setenv("SEED_FAIL", "1")
	if code := runDB([]string{"seed"}); code != 1 {
		t.Fatalf("seed exit code %d, want 1", code)
	}
	if got := colorNames(t, conn); got != "" {
		t.Fatalf("failed run kept rows: %s", got)
	}
	if code := runDB([]string{"seed", "--class", "Missing"}); code != 1 {
		t.Fatalf("unknown class exit code %d, want 1", code)
	}
}

func TestDBSeedArguments(t *testing.T) {
	entityProject(t, "import io;\nio.println(\"no app\");\n")
	if code := runDB([]string{"seed"}); code != 1 {
		t.Fatalf("entry without cli exit code %d, want 1", code)
	}
	if code := runDB([]string{"seed", "--class"}); code != 2 {
		t.Fatalf("missing value exit code %d, want 2", code)
	}
	if code := runDB([]string{"plant"}); code != 2 {
		t.Fatalf("unknown subcommand exit code %d, want 2", code)
	}
	if code := runDB([]string{"seed", "--help"}); code != 0 {
		t.Fatalf("help exit code %d", code)
	}
}
