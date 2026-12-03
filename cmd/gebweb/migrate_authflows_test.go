package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateCreateAuthFlowsAppliesAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	if code := migrateInDir(t, dir, "create", "auth_flows", "--auth-flows"); code != 0 {
		t.Fatalf("create exit code: %d", code)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil || len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), "_auth_flows.sql") {
		t.Fatalf("expected one auth_flows migration, got %v (%v)", entries, err)
	}
	if code := migrateInDir(t, dir, "up"); code != 0 {
		t.Fatalf("up exit code: %d", code)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tables := []string{"gebweb_auth_tokens", "gebweb_auth_state", "gebweb_auth_throttle", "gebweb_auth_totp", "gebweb_auth_recovery_codes"}
	for _, table := range tables {
		if _, err := db.Exec("SELECT * FROM " + table); err != nil {
			t.Fatalf("table %s missing after up: %v", table, err)
		}
	}
	if code := migrateInDir(t, dir, "down"); code != 0 {
		t.Fatalf("down exit code: %d", code)
	}
	for _, table := range tables {
		if _, err := db.Exec("SELECT * FROM " + table); err == nil {
			t.Fatalf("table %s still present after down", table)
		}
	}
}

func TestMigrateCreateRejectsExtraNames(t *testing.T) {
	if code := migrateInDir(t, t.TempDir(), "create", "one", "two", "--auth-flows"); code != 2 {
		t.Fatalf("expected usage error, got %d", code)
	}
}

// The runtime installer and the CLI template must create the same tables.
func TestAuthFlowsStatementsMatchFrameworkSource(t *testing.T) {
	var source []byte
	for _, candidate := range []string{"../../gebweb/src/authflows.gb", "../../src/authflows.gb"} {
		if raw, err := os.ReadFile(candidate); err == nil {
			source = raw
			break
		}
	}
	if source == nil {
		t.Skip("framework source not found")
	}
	if got := strings.Count(string(source), "\"CREATE TABLE IF NOT EXISTS gebweb_auth_"); got != len(authFlowsStatements) {
		t.Fatalf("framework declares %d auth tables, CLI template has %d", got, len(authFlowsStatements))
	}
	for _, stmt := range authFlowsStatements {
		if !strings.Contains(string(source), "\""+stmt+"\"") {
			t.Errorf("CLI statement not found in authflows.gb: %s", stmt)
		}
	}
}
