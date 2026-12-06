package main

import (
	"strings"
	"testing"
)

func TestSplitDSNErrorsNeverQuoteThePassword(t *testing.T) {
	for _, raw := range []string{
		"postgres://app:hun?ter2@db/shop",
		"postgres://app:123?hunter2@db/shop",
		"postgres://app:hun/ter2@db/shop",
		"postgres://app:hun#ter2@db/shop",
		"postgres://app:hunter2@db:port/shop",
		"mysql://app:hun?ter2@db/shop",
		"mysql://app:hun/ter2@db/shop",
		"mysql://app:hun%zzter2@db/shop",
	} {
		_, _, err := splitDSN(raw)
		if err == nil || !strings.Contains(err.Error(), "malformed database URL") || strings.Contains(err.Error(), "ter2") {
			t.Fatalf("splitDSN(%q) error = %v", raw, err)
		}
	}
	for raw, want := range map[string]string{
		"postgres://app:hun@ter2@db/shop": "postgres://app:hun@ter2@db/shop",
		"mysql://app:hun:ter2@db/shop":    "app:hun:ter2@tcp(db)/shop?parseTime=true",
	} {
		if _, dsn, err := splitDSN(raw); err != nil || dsn != want {
			t.Fatalf("splitDSN(%q) = %q, %v; want %q", raw, dsn, err, want)
		}
	}
}

func TestOpenMigrationDBErrorsNeverQuoteThePassword(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, raw := range []string{
		"postgres://127.0.0.1:1/db?password=hunter2&sslmode=bogus",
		"postgres://app:hun?ter2@127.0.0.1:1/db",
		"mysql://app:hunter2@127.0.0.1:1/db?timeout=1s",
	} {
		t.Setenv("DATABASE_URL", raw)
		_, _, err := openMigrationDB("")
		if err == nil || strings.Contains(err.Error(), "ter2") {
			t.Fatalf("openMigrationDB with %q: %v", raw, err)
		}
	}
	t.Setenv("DB_DRIVER", "postgres")
	t.Setenv("DATABASE_URL", "host=127.0.0.1 port=1 password=hunter2 sslmode=bogus")
	if _, _, err := openMigrationDB(""); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("openMigrationDB with a keyword DSN: %v", err)
	}
}
