package main

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestScaffoldedServicesPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	totals := map[string]string{"app": "tests: total=16 failed=0", "api": "tests: total=19 failed=0"}
	for _, typ := range []string{"app", "api"} {
		t.Run(typ, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, typ, "sqlite", "--with", "all")
			checkScaffoldSources(t, bin, project)

			for _, runtime := range []string{"vm", "evaluator"} {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil || !strings.Contains(string(out), totals[typ]) {
					t.Fatalf("%s tests: %v\n%s", runtime, err, out)
				}
			}

			t.Setenv("GEBWEB_ENV", "test")
			chdir(t, project)
			if code := runMigrateUp(nil); code != 0 {
				t.Fatalf("migrate exit %d", code)
			}
			base, stop := startScaffold(t, bin, project)
			get := func(path string, header ...string) (int, string) {
				t.Helper()
				request, err := http.NewRequest("GET", base+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				if len(header) == 2 {
					request.Header.Set(header[0], header[1])
				}
				return send(t, request)
			}
			post := func(path, body string) (int, string) {
				t.Helper()
				request, err := http.NewRequest("POST", base+path, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				request.Header.Set("Content-Type", "application/json")
				return send(t, request)
			}
			expect := func(what string, status int, body string, wantStatus int, wantBody string) {
				t.Helper()
				if status != wantStatus || !strings.Contains(body, wantBody) {
					t.Errorf("%s: %d %s, want %d containing %q", what, status, body, wantStatus, wantBody)
				}
			}

			// /events and /summary are left out: the test overlay turns the broker off and the LLM has no real key.
			status, body := get("/healthz")
			expect("healthz", status, body, 200, `"status":"ok"`)
			status, body = get("/status/connections")
			expect("connections", status, body, 200, `{"default":true,"reporting":true}`)
			_, first := get("/token")
			_, second := get("/token")
			if first == "" || first != second {
				t.Errorf("the cached token changed: %q then %q", first, second)
			}
			status, body = get("/greeting", "Accept-Language", "fr")
			expect("greeting", status, body, 200, "Bonjour")
			status, body = get("/greeting")
			expect("metrics source", status, body, 200, "Hello")
			status, body = get("/metrics")
			expect("metrics", status, body, 200, `gebweb_http_requests_total{method="GET",route="/greeting",status="200"} 2`)
			if typ == "app" {
				status, body = get("/signup")
				expect("signup page", status, body, 200, "<form")
				status, body = get("/account")
				expect("account without a session", status, body, 401, "authentication required")
				status, body = get("/account", "Accept", "text/html")
				expect("account redirects a browser to sign in", status, body, 200, `action="/auth/login"`)
			} else {
				status, body = post("/welcome", `{"email":"ada@example.com"}`)
				expect("welcome", status, body, 202, `"id"`)
				status, body = post("/contact", `{"email":"ada@example.com","message":"Hello"}`)
				expect("contact", status, body, 202, "")
				status, body = post("/auth/register", `{"email":"ada@example.com","password":"correct horse battery"}`)
				expect("register", status, body, 201, `"email":"ada@example.com"`)
				status, body = post("/auth/token", `{"email":"ada@example.com","password":"correct horse battery"}`)
				expect("token", status, body, 200, `"access_token"`)
			}
			if out := stop(); !strings.Contains(out, "stopped cleanly") {
				t.Errorf("server did not stop cleanly:\n%s", out)
			}
			if typ == "api" {
				for _, args := range [][]string{{"--once"}, {"stats", "--format", "json"}} {
					cmd := exec.Command(bin, append([]string{"worker", "--entry", "proj.worker"}, args...)...)
					cmd.Dir = project
					out, err := cmd.Output()
					if err != nil {
						t.Fatalf("worker %v: %v\n%s", args, err, out)
					}
					if args[0] == "stats" && !strings.Contains(string(out), `"completed":2,"failed":0`) {
						t.Errorf("worker did not run the welcome and mail jobs: %s", out)
					}
				}
			}
		})
	}
}

func send(t *testing.T, request *http.Request) (int, string) {
	t.Helper()
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", request.Method, request.URL.Path, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func startScaffold(t *testing.T, bin, project string) (string, func() string) {
	t.Helper()
	port := strconv.Itoa(freePort(t))
	cmd := exec.Command(bin, "run", "src/main.gb", "--port", port)
	cmd.Dir = project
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
		<-done
		t.Fatalf("server never started:\n%s\n%s", out.String(), stderr.String())
	}
	stopped := false
	stop := func() string {
		if stopped {
			return ""
		}
		stopped = true
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Error(err)
		}
		<-done
		if err := cmd.Wait(); err != nil {
			t.Errorf("server exit: %v", err)
		}
		return out.String() + stderr.String()
	}
	t.Cleanup(func() {
		if !stopped {
			_ = cmd.Process.Signal(os.Kill)
			<-done
			_ = cmd.Wait()
		}
	})
	return "http://127.0.0.1:" + port, stop
}
