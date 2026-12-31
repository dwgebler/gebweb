package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gebwebIn(t *testing.T, bin, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GEBWEB_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func buildGebweb(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gebweb")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return bin
}

func TestAppCommands_PrintTheEnvironmentNoticeOnce(t *testing.T) {
	geblang, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	t.Setenv("PATH", filepath.Dir(geblang)+string(os.PathListSeparator)+os.Getenv("PATH"))
	bin := buildGebweb(t)
	dir := scaffoldLocalProject(t, framework, "app", "sqlite")
	const notice, advice = "gebweb: the prod environment loaded .env;", "for local work set GEBWEB_ENV=dev"
	for _, args := range [][]string{{"doctor"}, {"routes"}, {"config"}, {"migrate", "up"}} {
		out, code := gebwebIn(t, bin, dir, nil, args...)
		if code != 0 || strings.Count(out, notice) != 1 || strings.Count(out, advice) != 1 {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
	}
	if out, _ := gebwebIn(t, bin, dir, []string{"GEBWEB_ENV=prod"}, "routes"); strings.Count(out, notice) != 1 || strings.Contains(out, advice) {
		t.Errorf("explicit prod:\n%s", out)
	}
	if out, _ := gebwebIn(t, bin, dir, []string{"GEBWEB_ENV=dev"}, "routes"); strings.Contains(out, "prod") {
		t.Errorf("dev:\n%s", out)
	}
}

func TestAppCommands_ReportAConfigurationMistakeOnOneLine(t *testing.T) {
	geblang, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	t.Setenv("PATH", filepath.Dir(geblang)+string(os.PathListSeparator)+os.Getenv("PATH"))
	bin := buildGebweb(t)
	dir := scaffoldLocalProject(t, framework, "app", "sqlite")
	path := filepath.Join(dir, "config", "services.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "\nviews:", "\nveiws:", 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"routes"}, {"config"}, {"config", "--env", "dev"}, {"migrate", "diff", "--name", "x"}} {
		assertOneLineMistake(t, bin, dir, args)
	}
}

func assertOneLineMistake(t *testing.T, bin, dir string, args []string) {
	t.Helper()
	out, code := gebwebIn(t, bin, dir, []string{"GEBWEB_ENV=dev"}, args...)
	if code != 2 || !strings.HasPrefix(out, "gebweb config: unknown section 'veiws' in config/services.yaml; did you mean 'views'?") || strings.Count(out, "\n") != 1 {
		t.Errorf("%v: exit %d\n%s", args, code, out)
	}
}

func TestGenerateForm_ExtendsTheProjectsLayout(t *testing.T) {
	chdir(t, t.TempDir())
	if code := runNew([]string{"shop", "--yes"}); code != 0 {
		t.Fatalf("new exit %d", code)
	}
	chdir(t, "shop")

	if code := runGenerate([]string{"form", "Contact"}); code != 0 {
		t.Fatalf("generate exit %d", code)
	}

	page := readFile(t, filepath.Join("templates", "contact_form.html"))
	if !strings.HasPrefix(page, `{% extends "layout.html" %}`) || strings.Contains(page, "<html") {
		t.Fatalf("page:\n%s", page)
	}
	if css := readFile(t, filepath.Join("assets", "app.css")); !strings.Contains(css, ".form-errors") {
		t.Fatalf("css:\n%s", css)
	}
}
