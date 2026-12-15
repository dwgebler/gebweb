package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestGenerateDockerPerDB checks that each DB choice produces a valid Dockerfile
// and compose.yaml with the right service shape.
func TestGenerateDockerPerDB(t *testing.T) {
	cases := []struct {
		db         string
		wantImage  string // expected db image, "" for sqlite (no db service)
		wantVolume string
		wantHealth bool
		wantPort   string
	}{
		{"sqlite", "", "      - ./var/data:/data\n", false, ""},
		{"postgres", "image: postgres:16", "dbdata:", true, "\"5432:5432\""},
		{"pgvector", "image: pgvector/pgvector:pg16", "dbdata:", true, "\"5432:5432\""},
		{"mysql", "image: mysql:8", "dbdata:", true, "\"3306:3306\""},
	}
	for _, tc := range cases {
		t.Run(tc.db, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)
			if err := generateDocker(dockerOptions{db: tc.db, port: 9000, binary: "build/app"}); err != nil {
				t.Fatalf("generateDocker: %v", err)
			}

			df := readFile(t, filepath.Join(dir, "Dockerfile"))
			if !strings.Contains(df, "FROM gcr.io/distroless/base-debian12") {
				t.Errorf("Dockerfile missing distroless base:\n%s", df)
			}
			if !strings.Contains(df, "COPY build/app /app") {
				t.Errorf("Dockerfile missing binary COPY:\n%s", df)
			}
			if !strings.Contains(df, "EXPOSE 9000") || !strings.Contains(df, "ENV GEBWEB_PORT=9000") {
				t.Errorf("Dockerfile missing port wiring:\n%s", df)
			}

			cm := readFile(t, filepath.Join(dir, "compose.yaml"))
			if tc.db == "sqlite" && !fileExists(filepath.Join(dir, "var", "data")) {
				t.Error("sqlite needs var/data created for the bind mount")
			}
			if !strings.Contains(cm, "      - \"${GEBWEB_PORT:-9000}:9000\"\n") || !strings.Contains(cm, "    environment:\n      GEBWEB_PORT: \"9000\"\n") {
				t.Errorf("compose must publish ${GEBWEB_PORT} onto the fixed container port 9000:\n%s", cm)
			}
			if !strings.Contains(cm, "- .env") {
				t.Errorf("compose missing env_file:\n%s", cm)
			}
			if !strings.Contains(cm, tc.wantVolume) {
				t.Errorf("compose missing volume %q:\n%s", tc.wantVolume, cm)
			}
			if tc.wantImage == "" {
				if strings.Contains(cm, "  db:") {
					t.Errorf("sqlite should have no db service:\n%s", cm)
				}
			} else {
				if !strings.Contains(cm, tc.wantImage) {
					t.Errorf("compose missing %q:\n%s", tc.wantImage, cm)
				}
				if !strings.Contains(cm, "condition: service_healthy") {
					t.Errorf("compose missing depends_on healthcheck gate:\n%s", cm)
				}
				if !strings.Contains(cm, "    ports:\n      - "+tc.wantPort+"\n") {
					t.Errorf("compose does not publish the db port %s for host migrations:\n%s", tc.wantPort, cm)
				}
			}
			if tc.wantHealth && !strings.Contains(cm, "healthcheck:") {
				t.Errorf("compose missing healthcheck:\n%s", cm)
			}
		})
	}
}

// TestGenerateDockerIdempotent confirms existing files are preserved without
// --force and overwritten with it.
func TestGenerateDockerIdempotent(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("USER EDIT"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := generateDocker(dockerOptions{db: "sqlite", port: 8080, binary: "build/app"}); err != nil {
		t.Fatalf("generateDocker: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "Dockerfile")); got != "USER EDIT" {
		t.Errorf("Dockerfile clobbered without --force: %q", got)
	}

	if err := generateDocker(dockerOptions{db: "sqlite", port: 8080, binary: "build/app", force: true}); err != nil {
		t.Fatalf("generateDocker --force: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "Dockerfile")); got == "USER EDIT" {
		t.Error("Dockerfile not overwritten with --force")
	}
}

func TestGenerateDockerRejectsUnknownDB(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	if err := generateDocker(dockerOptions{db: "mongo", port: 8080, binary: "build/app"}); err == nil {
		t.Error("expected error for unknown --db")
	}
}

func TestGenerateDockerWiresConfigurationWhenPresent(t *testing.T) {
	cases := map[string]string{
		"sqlite":   `DATABASE_URL: "sqlite:///data/app.db"`,
		"mysql":    `DATABASE_URL: "mysql://${MYSQL_USER:-app}:${MYSQL_PASSWORD:-app}@db:3306/${MYSQL_DATABASE:-app}"`,
		"pgvector": `DATABASE_URL: "postgres://${POSTGRES_USER:-app}:${POSTGRES_PASSWORD:-app}@db:5432/${POSTGRES_DB:-app}?sslmode=disable"`,
	}
	for db, wantURL := range cases {
		t.Run(db, func(t *testing.T) {
			chdir(t, t.TempDir())
			if err := generateDocker(dockerOptions{db: db, port: 8080, binary: "build/app"}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(readFile(t, "Dockerfile"), "COPY config") || strings.Contains(readFile(t, "compose.yaml"), "DATABASE_URL") {
				t.Fatal("a project without config/services.yaml gets configuration wiring")
			}
			if err := os.MkdirAll("config", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(servicesConfigPath, []byte("database: {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := generateDocker(dockerOptions{db: db, port: 8080, binary: "build/app", force: true}); err != nil {
				t.Fatal(err)
			}
			if df := readFile(t, "Dockerfile"); strings.Contains(df, "COPY config") || !strings.Contains(df, "embeds\n# config/ (never key files)") {
				t.Errorf("Dockerfile must rely on the embedded config:\n%s", df)
			}
			if cm := readFile(t, "compose.yaml"); !strings.Contains(cm, "    environment:\n      "+wantURL+"\n") {
				t.Errorf("compose.yaml:\n%s", cm)
			}
		})
	}
}

func TestGenerateDockerIgnoresSecretsAndDatabases(t *testing.T) {
	chdir(t, t.TempDir())
	if err := generateDocker(dockerOptions{db: "sqlite", port: 8080, binary: "build/app"}); err != nil {
		t.Fatal(err)
	}
	ignore := readFile(t, ".dockerignore")
	for _, line := range []string{".env", ".env.*", "!.env.example", "config/secrets.key", "config/secrets/*.key", "*.key", "*.db", "var/"} {
		if !strings.Contains("\n"+ignore, "\n"+line+"\n") {
			t.Errorf(".dockerignore lacks %q:\n%s", line, ignore)
		}
	}
	if strings.Index(ignore, "!.env.example") < strings.Index(ignore, ".env.*") {
		t.Error("the .env.example exception must follow the .env.* rule")
	}
	if strings.Contains(ignore, "build") || strings.Contains(ignore, "config/\n") {
		t.Errorf(".dockerignore excludes what the image copies:\n%s", ignore)
	}
	compose := readFile(t, "compose.yaml")
	if !strings.Contains(compose, "# env_file is for local runs;") {
		t.Errorf("compose.yaml lacks the local-only note:\n%s", compose)
	}
	if err := os.WriteFile(".dockerignore", []byte("custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateDocker(dockerOptions{db: "sqlite", port: 8080, binary: "build/app"}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, ".dockerignore") != "custom\n" {
		t.Error(".dockerignore overwritten without --force")
	}
}
