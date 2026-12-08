package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestStageConfigLeavesOutSecretsFiles(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", "secrets:\n  file: config/vault/app.enc\n  keyFile: config/app.key\n")
	writeFile(t, root, "config/services_prod.yaml", "secrets:\n  keyFile: \"%env(KEY_PATH)%\"\n")
	writeFile(t, root, "config/vault/app.enc", "vault")
	writeFile(t, root, "config/app.key", "key")
	writeFile(t, root, "config/secrets.key", "default key")
	writeFile(t, root, "config/shared/db.yaml", "database: {}\n")

	spec, skipped, err := stageConfig(filepath.Join(stageDir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	if spec != filepath.Join(stageDir, "config")+"=config" {
		t.Fatalf("spec = %q", spec)
	}
	sort.Strings(skipped)
	if want := []string{"config/app.key", "config/secrets.key", "config/vault/app.enc"}; !reflect.DeepEqual(skipped, want) {
		t.Fatalf("skipped = %v, want %v", skipped, want)
	}
	for _, kept := range []string{"services.yaml", "services_prod.yaml", "shared/db.yaml"} {
		if _, err := os.Stat(filepath.Join(stageDir, "config", kept)); err != nil {
			t.Errorf("%s not staged: %v", kept, err)
		}
	}
	for _, left := range []string{"app.key", "secrets.key", "vault/app.enc"} {
		if _, err := os.Stat(filepath.Join(stageDir, "config", left)); err == nil {
			t.Errorf("%s was staged", left)
		}
	}
}

func TestStageConfigWithoutConfigDirectory(t *testing.T) {
	chdir(t, t.TempDir())
	spec, skipped, err := stageConfig(filepath.Join(stageDir, "config"))
	if err != nil || spec != "" || skipped != nil {
		t.Fatalf("stageConfig = %q %v %v, want nothing", spec, skipped, err)
	}
}

func TestManifestSecretWarningsNameEmbeddedSecrets(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", "parameters: {}\n")
	writeFile(t, root, "config/secrets.key", "key")
	cases := map[string]int{
		"resources:\n  - config\n":        1,
		"resources:\n  - config/\n":       1,
		"resources:\n  - config/*.key\n":  1,
		"resources:\n  - config/*.yaml\n": 0,
		"resources:\n  - templates\n":     0,
		"name: x\n":                       0,
	}
	for manifest, want := range cases {
		writeFile(t, root, "geblang.yaml", manifest)
		got, err := manifestSecretWarnings("geblang.yaml")
		if err != nil || len(got) != want {
			t.Errorf("%q: warnings %v (%v), want %d", manifest, got, err, want)
		}
	}
}
