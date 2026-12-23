package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envSecretsProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	chdir(t, dir)
	t.Setenv(secretsKeyEnv, "")
	t.Setenv(gebwebEnvVar, "")
	return dir
}

func TestEnvSecretsInitSetGetListRm(t *testing.T) {
	envSecretsProject(t)
	writeProjectFile(t, ".", ".gitignore", "/build/\n*.db")

	out := captureStdout(t, func() int { return runSecrets([]string{"init", "--env", "Staging"}) })
	if !strings.Contains(out, "Wrote config/secrets/staging.key (mode 0600)") || !strings.Contains(out, "Added config/secrets/staging.key to .gitignore") {
		t.Fatalf("init output:\n%s", out)
	}
	info, err := os.Stat("config/secrets/staging.key")
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", info, err)
	}
	if got := readFile(t, ".gitignore"); got != "/build/\n*.db\nconfig/secrets/staging.key\n" {
		t.Fatalf(".gitignore = %q", got)
	}
	if rc := runSecrets([]string{"init", "--env", "staging"}); rc == 0 {
		t.Fatal("init overwrote the key without --force")
	}
	if rc := runSecrets([]string{"set", "API_KEY", "value-one", "--env", "staging"}); rc != 0 {
		t.Fatalf("set exit %d", rc)
	}
	secretsStdin = strings.NewReader("multi\nline\n")
	defer func() { secretsStdin = os.Stdin }()
	if rc := runSecrets([]string{"set", "db.password", "--stdin", "--env", "staging"}); rc != 0 {
		t.Fatalf("set --stdin exit %d", rc)
	}
	body := readFile(t, "config/secrets/staging/API_KEY.enc")
	if strings.Contains(body, "value-one") || strings.Count(body, "\n") != 1 || !strings.HasSuffix(body, "\n") {
		t.Fatalf("file body %q", body)
	}
	if got := captureStdout(t, func() int { return runSecrets([]string{"get", "db.password", "--env", "staging"}) }); got != "multi\nline\n" {
		t.Fatalf("get --stdin value = %q", got)
	}
	if got := captureStdout(t, func() int { return runSecrets([]string{"list", "--env", "staging"}) }); got != "API_KEY\ndb.password\n" {
		t.Fatalf("list = %q", got)
	}
	if rc := runSecrets([]string{"rm", "API_KEY", "--env", "staging"}); rc != 0 {
		t.Fatalf("rm exit %d", rc)
	}
	if rc := runSecrets([]string{"rm", "API_KEY", "--env", "staging"}); rc != 1 {
		t.Fatalf("second rm exit %d", rc)
	}
	if got := captureStdout(t, func() int { return runSecrets([]string{"list", "--env", "staging"}) }); got != "db.password\n" {
		t.Fatalf("list after rm = %q", got)
	}
	if out := captureStdout(t, func() int { return runSecrets([]string{"init", "--env", "staging", "--force"}) }); strings.Contains(out, "Added") {
		t.Fatalf("re-init appended again:\n%s", out)
	}
	if strings.Count(readFile(t, ".gitignore"), "staging.key") != 1 {
		t.Fatal(".gitignore entry duplicated")
	}
	if rc := runSecrets([]string{"get", "db.password", "--env", "staging"}); rc != 1 {
		t.Fatalf("get with the replaced key exit %d", rc)
	}
}

func TestEnvSecretsDefaultEnvironmentAndSelection(t *testing.T) {
	envSecretsProject(t)
	captureStdout(t, func() int { return runSecrets([]string{"init", "--env", "prod"}) })
	if rc := runSecrets([]string{"set", "TOKEN", "prod-token"}); rc != 0 {
		t.Fatalf("set exit %d", rc)
	}
	if !fileExists("config/secrets/prod/TOKEN.enc") {
		t.Fatal("config/secrets/ present: want the per-env store for the current environment")
	}
	t.Setenv(gebwebEnvVar, "Dev")
	if rc := runSecrets([]string{"set", "TOKEN", "dev-token"}); rc != 1 {
		t.Fatalf("set without a dev key exit %d", rc)
	}
	if rc := runSecrets([]string{"set", "TOKEN", "x", "--env", "prod", "--file", "v.enc"}); rc != 2 {
		t.Fatalf("--env with --file exit %d", rc)
	}
	if rc := runSecrets([]string{"edit", "--env", "prod"}); rc != 1 {
		t.Fatalf("edit on the per-env store exit %d", rc)
	}
}

func TestEnvSecretsKeyFromEnvironmentAndBadNames(t *testing.T) {
	envSecretsProject(t)
	key := randKey(t)
	t.Setenv(secretsKeyEnv, base64.StdEncoding.EncodeToString(key))
	if rc := runSecrets([]string{"set", "A", "from-env-key", "--env", "ci"}); rc != 0 {
		t.Fatalf("set exit %d", rc)
	}
	value, err := decryptSecretValue("A", readFile(t, "config/secrets/ci/A.enc"), key)
	if err != nil || value != "from-env-key" {
		t.Fatalf("decrypt %q %v", value, err)
	}
	for _, name := range []string{"../escape", "a/b", "..", "a b"} {
		if rc := runSecrets([]string{"set", name, "v", "--env", "ci"}); rc != 1 {
			t.Errorf("set %q exit %d", name, rc)
		}
		if rc := runSecrets([]string{"get", name, "--env", "ci"}); rc != 1 {
			t.Errorf("get %q exit %d", name, rc)
		}
	}
	if fileExists("config/secrets/escape.enc") || fileExists("config/escape.enc") {
		t.Fatal("a bad name escaped the environment directory")
	}
	if rc := runSecrets([]string{"set", "A", "--env", "../x"}); rc != 2 {
		t.Fatalf("bad --env exit %d", rc)
	}
}

func TestSecretValueFormatMatchesTheRuntime(t *testing.T) {
	key := randKey(t)
	body, err := encryptSecretValue("NAME", "value", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptSecretValue("OTHER", body, key); err == nil || strings.Contains(err.Error(), "value") {
		t.Fatalf("renamed file: %v", err)
	}
	if _, err := decryptSecretValue("NAME", body, randKey(t)); err == nil {
		t.Fatal("wrong key decrypted")
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(body))
	raw[len(raw)-1] ^= 1
	if _, err := decryptSecretValue("NAME", base64.StdEncoding.EncodeToString(raw), key); err == nil {
		t.Fatal("tampered file decrypted")
	}
}

func TestLegacySecretsStdinRmAndGitignore(t *testing.T) {
	envSecretsProject(t)
	writeProjectFile(t, ".", ".gitignore", "config/*.key\n")
	out := captureStdout(t, func() int { return runSecrets([]string{"init"}) })
	if strings.Contains(out, "Added") || readFile(t, ".gitignore") != "config/*.key\n" {
		t.Fatalf("covered key appended:\n%s", out)
	}
	secretsStdin = strings.NewReader("vault-value\r\n")
	defer func() { secretsStdin = os.Stdin }()
	if rc := runSecrets([]string{"set", "name", "--stdin"}); rc != 0 {
		t.Fatalf("set --stdin exit %d", rc)
	}
	if got := captureStdout(t, func() int { return runSecrets([]string{"get", "name"}) }); got != "vault-value\n" {
		t.Fatalf("get = %q", got)
	}
	if rc := runSecrets([]string{"rm", "name"}); rc != 0 {
		t.Fatalf("rm exit %d", rc)
	}
	if rc := runSecrets([]string{"get", "name"}); rc != 1 {
		t.Fatalf("get after rm exit %d", rc)
	}
	if dirExists(secretsStoreRoot) {
		t.Fatal("legacy commands created the per-env store")
	}
}

func TestGitignoreKeyAppendsOnlyWhenUncovered(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if added, err := gitignoreKey(path, "config/secrets.key"); !added || err != nil || readFile(t, path) != "config/secrets.key\n" {
		t.Fatalf("no .gitignore: %v %v", added, err)
	}
	for _, tc := range []struct{ content, key string }{
		{"config/secrets.key\n", "config/secrets.key"},
		{"/config/secrets/*.key\n", "config/secrets/prod.key"},
		{"*.key\n", "config/secrets/prod.key"},
	} {
		if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		if added, err := gitignoreKey(path, tc.key); added || err != nil {
			t.Errorf("%q covers %s: added=%v %v", tc.content, tc.key, added, err)
		}
	}
	if err := os.WriteFile(path, []byte("# config/secrets.key\n!config/secrets.key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if added, err := gitignoreKey(path, "config/secrets.key"); !added || err != nil {
		t.Fatalf("comment and negation do not cover: %v %v", added, err)
	}
}
