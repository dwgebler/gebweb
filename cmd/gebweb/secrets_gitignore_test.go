package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretsInit_WithoutGitignore_CreatesOneListingTheKey(t *testing.T) {
	envSecretsProject(t)

	out := captureStdout(t, func() int { return runSecrets([]string{"init", "--env", "prod"}) })
	again := captureStdout(t, func() int { return runSecrets([]string{"init", "--env", "prod", "--force"}) })

	if !strings.Contains(out, "Added config/secrets/prod.key to .gitignore") {
		t.Fatalf("init output:\n%s", out)
	}
	if strings.Contains(again, "Added") {
		t.Fatalf("re-init added again:\n%s", again)
	}
	if got := readFile(t, ".gitignore"); got != "config/secrets/prod.key\n" {
		t.Fatalf(".gitignore = %q", got)
	}
}

func TestSecretsInit_LegacyVaultWithoutGitignore_CreatesOneListingTheKey(t *testing.T) {
	envSecretsProject(t)

	rc := runSecrets([]string{"init", "--key-file", "config/secrets.key"})

	if rc != 0 {
		t.Fatalf("init exit %d", rc)
	}
	if got := readFile(t, ".gitignore"); got != "config/secrets.key\n" {
		t.Fatalf(".gitignore = %q", got)
	}
}

func TestSecretsInit_KeyOutsideTheProject_DoesNotCreateGitignore(t *testing.T) {
	envSecretsProject(t)
	outside := filepath.Join(t.TempDir(), "outside.key")

	out := captureStdout(t, func() int { return runSecrets([]string{"init", "--key-file", outside, "--file", "config/secrets.enc"}) })

	if fileExists(".gitignore") {
		t.Fatal("created a .gitignore for a key outside the project")
	}
	if !strings.Contains(out, "No .gitignore found") {
		t.Fatalf("init output:\n%s", out)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal(err)
	}
}
