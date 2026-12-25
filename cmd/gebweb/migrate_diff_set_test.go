package main

import (
	"strings"
	"testing"
	"time"
)

func TestMigrateDiff_AddedSetColumn_DefaultsToAnEmptyArray(t *testing.T) {
	entities := []entityTable{{Table: "users", Class: "User", Columns: []entityColumn{
		{Field: "id", Column: "id", Type: "int", ID: true, Kind: "scalar"},
		{Field: "tags", Column: "tags", Type: "set<string>", Kind: "json"},
	}}}
	live := liveTables([]introspectRow{{"users", "id", "INTEGER", false}})

	up, _ := splitUpDown(diffSchema(dialectSQLite, entities, live, nil).render(time.Now()))

	want := `ALTER TABLE "users" ADD COLUMN "tags" TEXT NOT NULL DEFAULT '[]';`
	if !strings.Contains(up, want) {
		t.Fatalf("up missing %q:\n%s", want, up)
	}
}
