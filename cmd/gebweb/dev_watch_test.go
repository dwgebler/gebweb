package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDevWatcherSeesFilesInNewDirectories(t *testing.T) {
	root := t.TempDir()
	watcher, changes, err := watchDevProject(root)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Close()
	awaitChange := func() {
		t.Helper()
		select {
		case _, ok := <-changes:
			if !ok {
				t.Fatal("watcher closed")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("change was not observed")
		}
	}
	file := filepath.Join(root, "src", "new", "controller.gb")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	awaitChange()

	if err := os.WriteFile(file, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}

	awaitChange()
}

func TestDevChangesIncludeConfigurationTemplatesAndAssets(t *testing.T) {
	for _, path := range []string{"src/main.gb", "config/services.yaml", ".env", ".env.local", "templates/page.html", "assets/app.ts", "assets/app.css", "public/logo.svg", "geblang.yaml", "geblang.lock"} {
		if !relevantDevFile(path) {
			t.Errorf("must watch %s", path)
		}
	}
	for _, path := range []string{".geblang-cache/module.json", "build/assets/app.css", "vendor/lib/main.gb", "node_modules/lib/index.js", ".git/config", "app.db", "src/main.gbc", "templates/page.html.swp"} {
		if relevantDevFile(path) {
			t.Errorf("must ignore %s", path)
		}
	}
}

func TestDevWatcherIgnoresTheAssetOutputDirectory(t *testing.T) {
	root := t.TempDir()
	output := filepath.Join(root, "public", "assets")
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	watcher, changes, err := watchDevProject(root, output)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Close()
	if err := os.WriteFile(filepath.Join(output, "app.js"), []byte("built"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(output, "chunks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(output, "chunks", "a.css"), []byte("built"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
		t.Fatal("asset output triggered a rebuild")
	case <-time.After(time.Second):
	}
	if err := os.WriteFile(filepath.Join(root, "public", "logo.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("source change was not observed")
	}
}
