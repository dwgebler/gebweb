package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProjectFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func clearDatabaseEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"DATABASE_URL", "DATABASE_REPORTING_URL", "DB_DRIVER", "GEBWEB_ENV"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveDatabaseReadsSectionImportsAndOverlay(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", "imports:\n  - db.yaml\n  - { resource: missing.yaml, optional: true }\nparameters: {}\n")
	writeProjectFile(t, root, "config/db.yaml", "database:\n  url: \"sqlite:base.db\"\n  connections:\n    reporting:\n      url: \"sqlite:reports.db\"\n")
	writeProjectFile(t, root, "config/services_staging.yaml", "database:\n  url: \"sqlite:staging.db\"\n")

	driver, dsn, err := resolveDatabase(root, map[string]string{}, "")
	if err != nil || driver != "sqlite" || !strings.Contains(dsn, "base.db") {
		t.Fatalf("base: %q %q %v", driver, dsn, err)
	}
	_, dsn, err = resolveDatabase(root, map[string]string{"GEBWEB_ENV": "staging"}, "")
	if err != nil || !strings.Contains(dsn, "staging.db") {
		t.Fatalf("overlay: %q %v", dsn, err)
	}
	_, dsn, err = resolveDatabase(root, map[string]string{"GEBWEB_ENV": "staging"}, "reporting")
	if err != nil || !strings.Contains(dsn, "reports.db") {
		t.Fatalf("named from import: %q %v", dsn, err)
	}
}

func TestResolveDatabaseOverlayIgnoresEnvCase(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \"sqlite:base.db\"\n")
	writeProjectFile(t, root, "config/services_dev.yaml", "database:\n  url: \"sqlite:dev.db\"\n")
	writeProjectFile(t, root, "config/services_development.yaml", "database:\n  url: \"sqlite:development.db\"\n")
	cases := map[string]string{"dev": "dev.db", "DEV": "dev.db", " Dev ": "dev.db", "development": "development.db", "DEVELOPMENT": "development.db"}
	for env, want := range cases {
		_, dsn, err := resolveDatabase(root, map[string]string{"GEBWEB_ENV": env}, "")
		if err != nil || !strings.HasPrefix(dsn, "file:"+want+"?") {
			t.Errorf("GEBWEB_ENV=%q: %q %v, want %s", env, dsn, err, want)
		}
	}
}

func TestResolveDatabaseEnvironmentWinsOverSection(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \"sqlite:yaml.db\"\n  connections:\n    reports-db:\n      url: \"sqlite:yaml-reports.db\"\n    empty: {}\n")
	values := map[string]string{"DATABASE_URL": "sqlite:env.db", "DATABASE_REPORTS_DB_URL": "sqlite:env-reports.db"}

	_, dsn, err := resolveDatabase(root, values, "")
	if err != nil || !strings.Contains(dsn, "env.db") {
		t.Fatalf("default: %q %v", dsn, err)
	}
	_, dsn, err = resolveDatabase(root, values, "reports-db")
	if err != nil || !strings.Contains(dsn, "env-reports.db") {
		t.Fatalf("named: %q %v", dsn, err)
	}
	_, _, err = resolveDatabase(root, values, "empty")
	if err == nil || err.Error() != `database connection "empty" has no URL; set DATABASE_EMPTY_URL or database.connections.empty.url` {
		t.Fatalf("missing url: %v", err)
	}
	_, _, err = resolveDatabase(root, values, "nope")
	if err == nil || !strings.Contains(err.Error(), `unknown database connection "nope" (declared in config/services.yaml: default, empty, reports-db)`) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestResolveDatabaseMarkersAndOptions(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \"sqlite:%env(DB_FILE:-fallback.db)%\"\n  foreignKeys: \"%env(bool:DB_FK)%\"\n  maxOpenConns: \"%env(int:DB_POOL:-4)%\"\n  busyTimeoutMs: 250\n")

	_, dsn, err := resolveDatabase(root, map[string]string{"DB_FK": "true"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fallback.db", "foreign_keys(ON)", "busy_timeout(250)"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("dsn %q lacks %q", dsn, want)
		}
	}
	_, dsn, err = resolveDatabase(root, map[string]string{"DB_FK": "0", "DB_FILE": "chosen.db"}, "")
	if err != nil || !strings.Contains(dsn, "chosen.db") || strings.Contains(dsn, "foreign_keys(ON)") {
		t.Fatalf("explicit values: %q %v", dsn, err)
	}
	for _, tc := range []struct {
		values map[string]string
		want   string
	}{
		{map[string]string{}, "gebweb config: env var 'DB_FK' is not set"},
		{map[string]string{"DB_FK": "yes"}, "gebweb config: env var 'DB_FK' must be a bool (true, false, 1 or 0)"},
		{map[string]string{"DB_FK": "1", "DB_POOL": "many"}, "gebweb config: env var 'DB_POOL' must be an int"},
	} {
		if _, _, err := resolveDatabase(root, tc.values, ""); err == nil || err.Error() != tc.want {
			t.Fatalf("%v: got %v, want %q", tc.values, err, tc.want)
		}
	}
}

func TestResolveDatabaseRejectsSecretAndParameterMarkers(t *testing.T) {
	for _, url := range []string{"%secret(DB_URL)%", "postgres://app:%secret(DB_PASS)%@db/app", "%database_url%"} {
		root := t.TempDir()
		writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \""+url+"\"\n")
		_, _, err := resolveDatabase(root, map[string]string{}, "")
		if err == nil || !strings.Contains(err.Error(), "gebweb config: database.url uses %") || !strings.Contains(err.Error(), "set it with an environment variable") {
			t.Fatalf("%s: %v", url, err)
		}
	}
}

func TestResolveDatabaseValidatesKeys(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \"sqlite::memory:\"\n  connections:\n    reporting:\n      pool: 3\n")
	_, _, err := resolveDatabase(root, map[string]string{}, "")
	if err == nil || !strings.HasPrefix(err.Error(), "gebweb config: unknown key 'pool' in section database.connections.reporting of ") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveDatabaseMasksPasswordsInURLErrors(t *testing.T) {
	_, _, err := resolveDatabase(t.TempDir(), map[string]string{"DATABASE_URL": "postgres://app:s3cret@[bad/app"}, "")
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("got %v", err)
	}
}

func TestRawDSNAcceptsPostgresqlDriver(t *testing.T) {
	for _, configured := range []string{"postgres", "postgresql", "pgvector"} {
		driver, dsn, err := migrationConnection(map[string]string{"DB_DRIVER": configured, "DATABASE_URL": "host=localhost dbname=app"})
		if err != nil || driver != "pgx" || dsn != "host=localhost dbname=app" {
			t.Fatalf("%s: %q %q %v", configured, driver, dsn, err)
		}
	}
}

func TestProjectEnvironmentIsStrict(t *testing.T) {
	for _, tc := range []struct{ content, want string }{
		{"OK=1\n# note\nSECRET_VALUE\n", "dotenv: .env: line 3: expected KEY=VALUE"},
		{"export SECRET_VALUE\n", "dotenv: .env: line 1: expected KEY=VALUE"},
		{"=hunter2\n", "dotenv: .env: line 1: empty key"},
		{"MY KEY=hunter2\n", "dotenv: .env: line 1: invalid key"},
	} {
		root := t.TempDir()
		writeProjectFile(t, root, ".env", tc.content)
		_, err := projectEnvironment(root, nil)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%q: got %v, want %q", tc.content, err, tc.want)
		}
	}
}

func TestProjectEnvironmentUsesEnvTestInTheTestEnvironment(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, ".env.local", "PICKED=local\n")
	writeProjectFile(t, root, ".env.test", "PICKED=test\n")
	writeProjectFile(t, root, ".env", "PICKED=shared\nSHARED=yes\n")

	values, err := projectEnvironment(root, []string{"GEBWEB_ENV=Test"})
	if err != nil || values["PICKED"] != "test" || values["SHARED"] != "yes" {
		t.Fatalf("test env: %v %v", values, err)
	}
	values, err = projectEnvironment(root, nil)
	if err != nil || values["PICKED"] != "local" {
		t.Fatalf("default env: %v %v", values, err)
	}
}

func migrationsProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeProjectFile(t, root, "migrations/20260101000000_widgets.sql", "-- +gebweb up\nCREATE TABLE widgets (id TEXT);\n\n-- +gebweb down\nDROP TABLE widgets;\n")
	return root
}

func tableExists(t *testing.T, path, table string) bool {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = ?", table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestMigrateConnectionFlagSelectsANamedConnection(t *testing.T) {
	clearDatabaseEnv(t)
	root := migrationsProject(t)
	chdir(t, root)
	writeProjectFile(t, root, "config/services.yaml", "database:\n  url: \"sqlite:main.db\"\n  connections:\n    reporting: {}\n")
	writeProjectFile(t, root, ".env", "DATABASE_REPORTING_URL=sqlite:reports.db\n")

	if code := runMigrateUp([]string{"--connection", "reporting"}); code != 0 {
		t.Fatalf("up exit %d", code)
	}
	if !tableExists(t, "reports.db", "widgets") || tableExists(t, "main.db", "widgets") {
		t.Fatal("migration did not land on the reporting connection only")
	}
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("default up exit %d", code)
	}
	if !tableExists(t, "main.db", "widgets") {
		t.Fatal("default connection not migrated")
	}
	if code := runMigrateDown([]string{"--connection=reporting"}); code != 0 {
		t.Fatalf("down exit %d", code)
	}
	if tableExists(t, "reports.db", "widgets") {
		t.Fatal("rollback did not use the reporting connection")
	}
	if code := runMigrateStatus([]string{"--connection", "missing"}); code != 1 {
		t.Fatalf("unknown connection exit %d", code)
	}
	if code := runMigrateUp([]string{"--connection"}); code != 2 {
		t.Fatalf("missing name exit %d", code)
	}
}

func TestDlqLegacyModeUsesRawDSNWithDBDriver(t *testing.T) {
	clearDatabaseEnv(t)
	_, path := dlqTestDB(t)
	chdir(t, t.TempDir())
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DATABASE_URL", path)

	if code := runWorker([]string{"dlq", "purge", "j1"}); code != 0 {
		t.Fatalf("dlq purge exit %d", code)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if countByStatus(t, conn, "failed") != 1 {
		t.Fatal("dlq purge j1 did not run against the raw DSN")
	}
}

func TestResolveDatabaseTreatsEmptyConfigFilesAsEmptyMappings(t *testing.T) {
	values := map[string]string{"DATABASE_URL": "sqlite:env.db", "GEBWEB_ENV": "staging"}
	for _, body := range []string{"", "# only a comment\n", "  \n\n"} {
		root := t.TempDir()
		writeProjectFile(t, root, "config/services.yaml", body)
		writeProjectFile(t, root, "config/services_staging.yaml", body)
		_, dsn, err := resolveDatabase(root, values, "")
		if err != nil || !strings.Contains(dsn, "env.db") {
			t.Fatalf("body %q: %q %v", body, dsn, err)
		}
		writeProjectFile(t, root, "config/services.yaml", "imports:\n  - extra.yaml\n")
		writeProjectFile(t, root, "config/extra.yaml", body)
		if _, _, err := resolveDatabase(root, values, ""); err != nil {
			t.Fatalf("import %q: %v", body, err)
		}
	}
}

func TestResolveDatabaseRejectsANonMappingConfigFile(t *testing.T) {
	cases := map[string]string{"- a\n- b\n": "list", "hello\n": "string", "42\n": "int"}
	for body, kind := range cases {
		for _, file := range []string{"config/services.yaml", "config/services_staging.yaml", "config/extra.yaml"} {
			root := t.TempDir()
			writeProjectFile(t, root, "config/services.yaml", "imports:\n  - { resource: extra.yaml, optional: true }\n")
			writeProjectFile(t, root, file, body)
			_, _, err := resolveDatabase(root, map[string]string{"GEBWEB_ENV": "staging"}, "")
			want := "must be a mapping of sections at the top level (got " + kind + ")"
			if err == nil || !strings.Contains(err.Error(), filepath.Base(file)) || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s %q: got %v", file, body, err)
			}
		}
	}
}
