package main

import (
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyExample copies an example project, skipping build output and caches.
func copyExample(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if rel == "build" || entry.Name() == ".geblang-cache" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func featureTourRequest(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "ada-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func TestFeatureTourExample_GebwebBuildServesDashboardFromAnyDirectory(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	example := filepath.Join(framework, "examples", "feature_tour")
	if _, err := os.Stat(example); err != nil {
		t.Skip("feature_tour example not found")
	}
	project := t.TempDir()
	copyExample(t, example, project)
	manifest := filepath.Join(project, "geblang.yaml")
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(data), "path: ../..", "path: "+filepath.ToSlash(framework), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, project)
	t.Setenv("GEBLANG_BIN", bin)
	built := filepath.Join(t.TempDir(), "feature_tour")
	if code, printed := captureBuildStderr(t, func() int { return runBuild([]string{"--out", built}) }); code != 0 {
		t.Fatalf("gebweb build exit %d\n%s", code, printed)
	}

	base := startBuiltApp(t, built, t.TempDir())
	createStatus, created := featureTourRequest(t, http.MethodPost, base+"/tasks", `{"title": "Bundled task"}`)
	dashStatus, dashboard := featureTourRequest(t, http.MethodGet, base+"/dashboard", "")

	if createStatus != http.StatusOK && createStatus != http.StatusCreated {
		t.Fatalf("POST /tasks = %d %s", createStatus, created)
	}
	if dashStatus != http.StatusOK || !strings.Contains(dashboard, "Tasks dashboard") || !strings.Contains(dashboard, "Bundled task") {
		t.Fatalf("GET /dashboard = %d %q, want the rendered template listing the task", dashStatus, dashboard)
	}
}
