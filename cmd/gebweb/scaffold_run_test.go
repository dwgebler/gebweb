package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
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

// scaffoldToolchain returns the geblang binary and framework directory to run generated projects against, or skips.
func scaffoldToolchain(t *testing.T) (string, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(wd, "..", "..")
	framework := filepath.Join(root, "gebweb")
	if _, err := os.Stat(filepath.Join(framework, "src", "gebweb.gb")); err != nil {
		framework = root
	}
	if _, err := os.Stat(filepath.Join(framework, "src", "gebweb.gb")); err != nil {
		t.Skip("framework source not found")
	}
	bin := os.Getenv("GEBLANG_BIN")
	if bin == "" {
		bin = filepath.Join(root, "geblang")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("no geblang binary; set GEBLANG_BIN")
	}
	return bin, framework
}

func clearScaffoldEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"DATABASE_URL", "DB_DRIVER", "GEBWEB_ENV", "CSRF_SECRET", "GEBWEB_PORT", "CORS_ENABLED", "CORS_ORIGIN"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

// uncommentExamples turns the commented example sections on; "## " lines stay prose.
func uncommentExamples(yaml string) string {
	lines := strings.Split(yaml, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "# ") {
			lines[i] = strings.TrimPrefix(line, "# ")
		}
	}
	return strings.Join(lines, "\n")
}

func TestScaffoldedProjectsPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	for _, typ := range []string{"app", "api"} {
		for _, database := range []string{"sqlite", "postgres", "pgvector", "mysql"} {
			t.Run(typ+"-"+database, func(t *testing.T) {
				project := scaffoldLocalProject(t, framework, typ, database)
				generateIntoScaffold(t, project)
				checkScaffoldSources(t, bin, project)
				run := func(env []string, args ...string) (string, error) {
					cmd := exec.Command(bin, args...)
					cmd.Dir = project
					cmd.Env = append(os.Environ(), env...)
					out, err := cmd.CombinedOutput()
					return string(out), err
				}
				for _, flag := range []string{"--help", "--version"} {
					out, err := run(nil, "run", "src/main.gb", flag)
					want := map[string]string{"--help": "proj server options", "--version": "proj 0.1.0\n  geblang "}[flag]
					if err != nil || !strings.Contains(out, want) {
						t.Fatalf("main %s: %v\n%s", flag, err, out)
					}
				}
				if out, err := run(nil, "run", "src/main.gb", "--prot", "1"); err == nil || !strings.Contains(out, "proj: unknown option --prot") {
					t.Fatalf("main --prot: want an unknown-option error, got %v\n%s", err, out)
				}
				routes := []string{
					"GET     /healthz                      gebweb.health\n",
					"GET     /readyz                       gebweb.health\n",
					"GET     /invoices                     InvoiceController.list\n",
					"GET     /productlines/{id}            ",
					"POST    /productlines                 ",
				}
				if typ == "app" {
					routes = append(routes, "GET     /                             HomeController.index\n")
				} else {
					routes = append(routes, "POST    /widgets                      WidgetController.create\n")
				}
				printsRoutes := func(out string) bool {
					for _, route := range routes {
						if !strings.Contains(out, route) {
							return false
						}
					}
					return true
				}
				if out, err := run([]string{"GEBWEB_PRINT_ROUTES=1"}, "run", "src/main.gb"); err != nil || !printsRoutes(out) {
					t.Fatalf("route printing: %v\n%s", err, out)
				}
				total := map[string]string{"app": "tests: total=8 failed=0", "api": "tests: total=10 failed=0"}[typ]
				for _, runtime := range []string{"vm", "evaluator"} {
					out, err := run(nil, "test", "--runtime="+runtime, "tests/")
					if err != nil || !strings.Contains(out, total) {
						t.Fatalf("%s tests failed: %v\n%s", runtime, err, out)
					}
					if strings.Contains(out, "shutting down") {
						t.Fatalf("%s test output carries framework info logs:\n%s", runtime, out)
					}
				}
				if _, err := os.Stat(filepath.Join(project, "app.db")); err == nil {
					t.Fatal("--help, route printing or the tests opened the development database")
				}
				freshClone(t, project, func() {
					for _, runtime := range []string{"vm", "evaluator"} {
						out, err := run(nil, "test", "--runtime="+runtime, "tests/")
						if err != nil || !strings.Contains(out, total) {
							t.Fatalf("%s tests without the gitignored .env failed: %v\n%s", runtime, err, out)
						}
					}
				})

				services := filepath.Join(project, "config", "services.yaml")
				original := readFile(t, services)
				if err := os.WriteFile(services, []byte(uncommentExamples(original)), 0o644); err != nil {
					t.Fatal(err)
				}
				if out, err := run([]string{"GEBWEB_PRINT_ROUTES=1"}, "run", "src/main.gb"); err != nil || !printsRoutes(out) {
					t.Fatalf("uncommented examples do not load: %v\n%s", err, out)
				}
				if err := os.WriteFile(services, []byte(original), 0o644); err != nil {
					t.Fatal(err)
				}

				if database == "sqlite" {
					serveScaffold(t, bin, project, typ)
				}
			})
		}
	}
}

// freshClone runs fn with the gitignored .env moved aside, as in a new checkout.
func freshClone(t *testing.T, project string, fn func()) {
	t.Helper()
	env, aside := filepath.Join(project, ".env"), filepath.Join(project, "env.aside")
	if err := os.Rename(env, aside); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(aside, env); err != nil {
			t.Fatal(err)
		}
	}()
	fn()
}

// generateIntoScaffold adds a generated controller, its test and a resource, imported as the generator advises.
func generateIntoScaffold(t *testing.T, project string) {
	t.Helper()
	chdir(t, project)
	for _, target := range [][]string{{"controller", "Invoice"}, {"test", "Invoice"}, {"resource", "ProductLine"}} {
		if code := runGenerate(target); code != 0 {
			t.Fatalf("generate %v exit %d", target, code)
		}
	}
	app := readFile(t, "src/app.gb")
	app = strings.Replace(app, "import gebweb;\n", "import gebweb;\nimport proj.web.invoice_controller;\nimport proj.web.product_line;\n", 1)
	if err := os.WriteFile("src/app.gb", []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scaffoldLocalProject(t *testing.T, framework, typ, database string, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	chdir(t, dir)
	if code := runNew(append([]string{"proj", "--type", typ, "--db", database, "--yes"}, extra...)); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	project := filepath.Join(dir, "proj")
	manifestPath := filepath.Join(project, "geblang.yaml")
	manifest := readFile(t, manifestPath)
	pinned := "    git: https://github.com/dwgebler/gebweb\n    version: v" + version + "\n"
	if !strings.Contains(manifest, pinned) {
		t.Fatalf("manifest does not pin gebweb:\n%s", manifest)
	}
	local := strings.Replace(manifest, pinned, "    path: "+framework+"\n", 1)
	if err := os.WriteFile(manifestPath, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	return project
}

func checkScaffoldSources(t *testing.T, bin, project string) {
	t.Helper()
	var sources []string
	for _, root := range []string{"src", "tests"} {
		err := filepath.WalkDir(filepath.Join(project, root), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".gb") {
				sources = append(sources, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(sources) == 0 {
		t.Fatal("no generated sources")
	}
	for _, src := range sources {
		body := readFile(t, src)
		fmtCmd := exec.Command(bin, "fmt", "--stdin")
		fmtCmd.Stdin = strings.NewReader(body)
		formatted, err := fmtCmd.Output()
		if err != nil || string(formatted) != body {
			t.Errorf("%s is not geblang fmt formatted (%v); want:\n%s", filepath.Base(src), err, formatted)
		}
		check := exec.Command(bin, "check", "--strict", src)
		check.Dir = project
		if out, err := check.CombinedOutput(); err != nil || strings.Contains(string(out), "warning") {
			t.Errorf("check --strict %s: %v\n%s", filepath.Base(src), err, out)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func serveScaffold(t *testing.T, bin, project, typ string) {
	t.Helper()
	chdir(t, project)
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}
	port := strconv.Itoa(freePort(t))
	cmd := exec.Command(bin, "run", "src/main.gb", "--port", port)
	cmd.Dir = project
	cmd.Env = append(os.Environ(), "GEBWEB_LOG_FORMAT=")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ready := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(stdout)
		signalled := false
		for {
			line, err := reader.ReadString('\n')
			out.WriteString(line)
			if !signalled && strings.Contains(line, "serving http://") {
				signalled = true
				close(ready)
			}
			if err != nil {
				if err != io.EOF {
					t.Errorf("read: %v", err)
				}
				return
			}
		}
	}()
	select {
	case <-ready:
	case <-done:
		_ = cmd.Wait()
		t.Fatalf("server exited before serving:\n%s\n%s", out.String(), stderr.String())
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("server never started:\n%s\n%s", out.String(), stderr.String())
	}
	home := "/widgets"
	if typ == "app" {
		home = "/"
	}
	for _, path := range []string{"/healthz", home} {
		response, err := http.Get("http://127.0.0.1:" + port + path)
		if err != nil {
			_ = cmd.Process.Kill()
			t.Fatalf("GET %s: %v", path, err)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			_ = cmd.Process.Kill()
			t.Fatalf("GET %s: status %d\n%s\n%s", path, response.StatusCode, out.String(), stderr.String())
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	// Wait closes the stdout pipe, so the reader must reach EOF first.
	<-done
	waitErr := cmd.Wait()
	if waitErr != nil {
		t.Fatalf("server exit: %v\n%s\n%s", waitErr, out.String(), stderr.String())
	}
	all := out.String() + stderr.String()
	for _, want := range []string{"proj: received SIGTERM", "proj: closed database connection 'default'", "proj: stopped cleanly in "} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in:\n%s", want, all)
		}
	}
}

func TestScaffoldedSecurityProfilesPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	for _, c := range [][2]string{{"app", "strict"}, {"api", "strict"}, {"api", "minimal"}} {
		t.Run(c[0]+"-"+c[1], func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, c[0], "sqlite", "--security", c[1])
			checkScaffoldSources(t, bin, project)
			total := map[string]string{"app": "tests: total=2 failed=0", "api": "tests: total=4 failed=0"}[c[0]]
			for _, runtime := range []string{"vm", "evaluator"} {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil || !strings.Contains(string(out), total) {
					t.Fatalf("%s tests failed: %v\n%s", runtime, err, out)
				}
			}
			serveScaffold(t, bin, project, c[0])
		})
	}
}
