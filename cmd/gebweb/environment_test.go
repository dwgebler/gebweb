package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectEnvironmentPreservesProcessAndLocalPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_DRIVER=sqlite\nDATABASE_URL=base.db\nQUOTED=\"hello\\nworld\"\nEMPTY=fallback\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("export DATABASE_URL='local.db' # local\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	values, err := projectEnvironment(dir, []string{"DB_DRIVER=mysql", "EMPTY="})

	if err != nil {
		t.Fatal(err)
	}
	if values["DB_DRIVER"] != "mysql" || values["DATABASE_URL"] != "local.db" || values["EMPTY"] != "" || values["QUOTED"] != "hello\nworld" {
		t.Fatalf("wrong precedence or parsing: %#v", values)
	}
}

func TestMigrationConnectionAcceptsScaffoldDSNsAndExistingURLs(t *testing.T) {
	for _, tc := range []struct{ name, configured, dsn, driver, connection string }{
		{"sqlite scaffold", "sqlite", "./app.db", "sqlite", "./app.db"},
		{"mysql scaffold", "mysql", "app:pass@tcp(localhost:3306)/app", "mysql", "app:pass@tcp(localhost:3306)/app"},
		{"postgres scaffold", "postgres", "postgres://app@localhost/app", "pgx", "postgres://app@localhost/app"},
		{"sqlite URL", "", "sqlite::memory:", "sqlite", ":memory:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver, connection, err := migrationConnection(map[string]string{"DB_DRIVER": tc.configured, "DATABASE_URL": tc.dsn})
			if err != nil || driver != tc.driver || connection != tc.connection {
				t.Fatalf("got %q %q %v", driver, connection, err)
			}
		})
	}
}

func TestMigrationCLIUsesTheGeneratedAppDatabase(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	for _, key := range []string{"DATABASE_URL", "DB_DRIVER"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	if code := runNew([]string{"app", "--type", "api", "--yes"}); code != 0 {
		t.Fatalf("new exit %d", code)
	}
	chdir(t, filepath.Join(dir, "app"))

	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}

	conn, err := sql.Open("sqlite", "./app.db")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var count int
	if err := conn.QueryRow("SELECT count(*) FROM widgets").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("new widget table has %d rows", count)
	}
	if code := runMigrateDown([]string{"--steps", "1"}); code != 0 {
		t.Fatalf("down exit %d", code)
	}
}
