//go:build !windows

package main

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestScaffoldedServeAppPassesItsTestsAndServesWhenBuilt(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	skipWithoutServeMode(t, bin)
	clearScaffoldEnv(t)
	dir := t.TempDir()
	chdir(t, dir)
	if code := runNew([]string{"proj", "--type", "serve", "--docker", "--yes"}); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	project := filepath.Join(dir, "proj")
	manifestPath := filepath.Join(project, "geblang.yaml")
	pinned := "    git: https://github.com/dwgebler/gebweb\n    version: v" + version + "\n"
	local := strings.Replace(readFile(t, manifestPath), pinned, "    path: "+framework+"\n", 1)
	if err := os.WriteFile(manifestPath, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	checkScaffoldSources(t, bin, project)
	for _, runtime := range []string{"vm", "evaluator"} {
		cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "tests: total=2 failed=0") {
			t.Fatalf("%s tests: %v\n%s", runtime, err, out)
		}
	}
	build := exec.Command(bin, "build", "--serve", "--entry", "proj.main", "--out", "build/app")
	build.Dir = project
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	port := strconv.Itoa(freePort(t))
	server := exec.Command(filepath.Join(project, "build", "app"), "--port", port)
	var stdout strings.Builder
	server.Stdout = &stdout
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	body := awaitServeBody(t, "http://127.0.0.1:"+port+"/hello/Ada")
	_ = server.Process.Signal(syscall.SIGTERM)
	waitErr := server.Wait()

	if body != `{"greeting":"Hello, Ada"}` {
		t.Fatalf("body %q", body)
	}
	if waitErr != nil || !strings.Contains(stdout.String(), "stopped cleanly") {
		t.Fatalf("shutdown: %v\n%s", waitErr, stdout.String())
	}
}

func TestRunNew_ServeIsAMinimalGebwebApp(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "serve", "--docker", "--yes"})
	refused := runNew([]string{"other", "--type", "serve", "--db", "sqlite", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if refused != 2 {
		t.Errorf("--db with --type serve exited %d, want 2", refused)
	}
	if manifest := readFile(t, "proj/geblang.yaml"); !strings.Contains(manifest, "gebweb") {
		t.Errorf("the manifest lacks the gebweb dependency:\n%s", manifest)
	}
	if main := readFile(t, "proj/src/main.gb"); !strings.Contains(main, "export let handle = gebweb.serveHandler(app);") {
		t.Errorf("unexpected entry:\n%s", main)
	}
	if dockerfile := readFile(t, "proj/Dockerfile"); !strings.Contains(dockerfile, `CMD ["--host", "0.0.0.0", "--port", "8080"]`) {
		t.Errorf("unexpected Dockerfile:\n%s", dockerfile)
	}
	for _, absent := range []string{"proj/compose.yaml", "proj/config", "proj/migrations", "proj/.env.example", "proj/templates"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated for a serve app", absent)
		}
	}
}

// skipWithoutServeMode skips on a geblang older than 1.54.0, whose build rejects --serve.
func skipWithoutServeMode(t *testing.T, bin string) {
	t.Helper()
	cmd := exec.Command(bin, "build", "--serve")
	cmd.Dir = t.TempDir()
	out, _ := cmd.CombinedOutput()
	if strings.Contains(string(out), "unknown flag --serve") {
		t.Skipf("%s has no serve mode (needs Geblang 1.54.0 or later)", bin)
	}
}

func awaitServeBody(t *testing.T, url string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			data, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return string(data)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never answered", url)
	return ""
}
