package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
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

func TestManifestSecretsConflictsNameEmbeddedSecrets(t *testing.T) {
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
		got, err := manifestSecretsConflicts("geblang.yaml")
		if err != nil || len(got) != want {
			t.Errorf("%q: conflicts %v (%v), want %d", manifest, got, err, want)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestManifestSecretsConflictsResolveLinksAndAliases(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", "parameters: {}\n")
	writeFile(t, root, "config/secrets/prod.key", "key")
	writeFile(t, root, "assets/app.css", "body {}\n")
	symlink(t, "config/secrets/prod.key", filepath.Join(root, "keylink.txt"))
	symlink(t, "config", filepath.Join(root, "cfglink"))
	writeFile(t, root, "public/robots.txt", "")
	symlink(t, "../config/secrets/prod.key", filepath.Join(root, "public", "k.txt"))
	outside := t.TempDir()
	writeFile(t, outside, "other.txt", "x")
	base := filepath.Base(root)
	cases := map[string]int{
		"resources:\n  - keylink.txt\n":                                 1,
		"resources:\n  - cfglink\n":                                     1,
		"resources:\n  - ../" + base + "/config\n":                      1,
		"resources:\n  - ../" + base + "/config/secrets/prod.key\n":     1,
		"resources:\n  - " + filepath.Join(root, "config") + "\n":       1,
		"resources:\n  - public\n":                                      1,
		"resources:\n  - " + filepath.Join(outside, "other.txt") + "\n": 1,
		"resources:\n  - assets\n":                                      0,
	}
	for manifest, want := range cases {
		writeFile(t, root, "geblang.yaml", manifest)

		got, err := manifestSecretsConflicts("geblang.yaml")

		if err != nil || len(got) != want {
			t.Errorf("%q: conflicts %v (%v), want %d", manifest, got, err, want)
		}
	}
}

func TestManifestSecretsConflictsRefuseEntriesOutsideTheProject(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	outside := t.TempDir()
	writeFile(t, outside, "data.txt", "x")
	writeFile(t, root, "geblang.yaml", "resources:\n  - "+filepath.Join(outside, "data.txt")+"\n")

	got, err := manifestSecretsConflicts("geblang.yaml")

	if err != nil || len(got) != 1 || !strings.Contains(got[0], "resolves outside the project") {
		t.Fatalf("conflicts %v (%v), want one outside-the-project refusal", got, err)
	}
}

func TestResourceSecretsConflictsCheckStagedCopiesAtTheirSource(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/secrets/prod.key", "key")
	writeFile(t, root, "templates/home.html", "<p>hi</p>")
	symlink(t, "../config/secrets/prod.key", filepath.Join(root, "templates", "key.html"))
	writeFile(t, root, filepath.Join(stageDir, "templates", "home.html"), "<p>hi</p>")

	got, err := resourceSecretsConflicts([]string{filepath.Join(stageDir, "templates") + "=templates"})

	if err != nil || len(got) != 1 || !strings.Contains(got[0], "config/secrets/prod.key") {
		t.Fatalf("conflicts %v (%v), want the linked key", got, err)
	}
}

func TestStageConfigLeavesOutALinkToASecretsFile(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/secrets/prod.key", "key")
	writeFile(t, root, "config/services.yaml", "parameters: {}\n")
	symlink(t, "secrets/prod.key", filepath.Join(root, "config", "copy.txt"))

	_, skipped, err := stageConfig(filepath.Join(stageDir, "config"))

	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(skipped)
	if want := []string{"config/copy.txt", "config/secrets/prod.key"}; !reflect.DeepEqual(skipped, want) {
		t.Fatalf("skipped = %v, want %v", skipped, want)
	}
	if _, err := os.Stat(filepath.Join(stageDir, "config", "copy.txt")); err == nil {
		t.Fatal("the link to the key was staged")
	}
}
