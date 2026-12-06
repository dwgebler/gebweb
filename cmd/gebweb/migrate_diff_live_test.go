package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

// liveDiffRoundTrip applies a generated diff statement by statement, then expects the schema to match and down to undo it.
func liveDiffRoundTrip(t *testing.T, conn *sql.DB, dialect sqlDialect) int {
	t.Helper()
	if _, err := conn.Exec("CREATE TABLE users (id BIGINT PRIMARY KEY, name VARCHAR(100) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]liveTable {
		rows, err := introspect(conn, dialect)
		if err != nil {
			t.Fatal(err)
		}
		return liveTables(rows)
	}
	d := diffSchema(dialect, liveFixtureEntities(), read(), nil)
	for _, c := range d.changes {
		if c.review != "" {
			t.Fatalf("unexpected review item %q", c.summary)
		}
		for _, stmt := range c.up {
			if _, err := conn.Exec(stmt); err != nil {
				t.Fatalf("up %q: %v", stmt, err)
			}
		}
	}
	if again := diffSchema(dialect, liveFixtureEntities(), read(), nil); !again.empty() {
		t.Fatalf("schema still differs: %+v", again.changes)
	}
	for i := len(d.changes) - 1; i >= 0; i-- {
		for _, stmt := range d.changes[i].down {
			if _, err := conn.Exec(stmt); err != nil {
				t.Fatalf("down %q: %v", stmt, err)
			}
		}
	}
	live := read()
	if _, ok := live["orders"]; ok || len(live["users"].Columns) != 2 {
		t.Fatalf("down left %+v", live)
	}
	return len(d.changes)
}

func TestMigrateDiffPostgresLive(t *testing.T) {
	conn := postgresMigrationProject(t)
	if n := liveDiffRoundTrip(t, conn, dialectPostgres); n != 2 {
		t.Fatalf("applied %d changes, want 2", n)
	}
}

func TestMigrateDiffMySQLLive(t *testing.T) {
	dsn := os.Getenv("GEBWEB_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set GEBWEB_TEST_MYSQL_DSN to test MySQL schema diffs")
	}
	driver, connection, err := splitDSN(dsn)
	if err != nil || driver != "mysql" {
		t.Fatalf("GEBWEB_TEST_MYSQL_DSN must use mysql:// (%v)", err)
	}
	admin, err := sql.Open(driver, connection)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("gebweb_diff_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP DATABASE " + schema) })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + schema
	t.Setenv("DATABASE_URL", u.String())
	conn, _, err := openMigrationDB("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if dialectOf(conn) != dialectMySQL {
		t.Fatal("expected the MySQL driver")
	}
	if n := liveDiffRoundTrip(t, conn, dialectMySQL); n != 2 {
		t.Fatalf("applied %d changes, want 2", n)
	}
}

func TestMigrateDiffSQLiteLiveIntrospection(t *testing.T) {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	if n := liveDiffRoundTrip(t, conn, dialectSQLite); n != 2 {
		t.Fatalf("applied %d changes, want 2", n)
	}
}

// liveFixtureEntities swaps the fixture's CLOB override, which neither server accepts, for a portable explicit type.
func liveFixtureEntities() []entityTable {
	tables := diffFixtureEntities()
	for ti := range tables {
		for ci := range tables[ti].Columns {
			if c := &tables[ti].Columns[ci]; c.SQLType != nil && *c.SQLType == "CLOB" {
				c.SQLType = strPtr("VARCHAR(500)")
			}
		}
	}
	return tables
}
