package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Host ports are remapped so local services cannot clash with the stack.
func TestScaffoldedServicesRunOnTheComposeStack(t *testing.T) {
	if os.Getenv("GEBWEB_COMPOSE_TEST") == "" {
		t.Skip("set GEBWEB_COMPOSE_TEST=1 to run the generated compose stack (needs docker)")
	}
	_, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	project := scaffoldLocalProject(t, framework, "api", "postgres", "--docker",
		"--with", "connections,redis,jobs,broker=rabbitmq,mailer=smtp,storage=s3")
	chdir(t, project)
	appPort, dbPort, mailPort := freePort(t), freePort(t), freePort(t)
	override := fmt.Sprintf(`services:
  app:
    ports: !override
      - "%d:8080"
  db:
    ports: !override
      - "%d:5432"
  redis:
    ports: !reset []
  rabbitmq:
    ports: !reset []
  mailpit:
    ports: !override
      - "%d:8025"
  minio:
    ports: !reset []
`, appPort, dbPort, mailPort)
	if err := os.WriteFile("compose.override.yaml", []byte(override), 0o644); err != nil {
		t.Fatal(err)
	}
	compose := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose"}, args...)...)
		cmd.Env = append(os.Environ(), "COMPOSE_PROJECT_NAME=gebwebstack"+strconv.Itoa(appPort))
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			t.Fatalf("docker compose %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	t.Cleanup(func() {
		cmd := exec.Command("docker", "compose", "down", "-v", "--remove-orphans")
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "COMPOSE_PROJECT_NAME=gebwebstack"+strconv.Itoa(appPort))
		_ = cmd.Run()
	})

	if code := runBuild(nil); code != 0 {
		t.Fatalf("build app exit %d", code)
	}
	if code := runBuild([]string{"--entry", "src/worker.gb", "--out", "build/worker"}); code != 0 {
		t.Fatalf("build worker exit %d", code)
	}
	compose("up", "-d", "--wait", "db")
	t.Setenv("DATABASE_URL", fmt.Sprintf("postgres://app:app@127.0.0.1:%d/app?sslmode=disable", dbPort))
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}
	compose("up", "-d", "--build")

	base := "http://127.0.0.1:" + strconv.Itoa(appPort)
	eventually(t, "the app to answer /healthz", func() bool {
		response, err := http.Get(base + "/healthz")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == 200
	}, func() string { return compose("logs", "app") })
	request := func(method, path, contentType, body string) (int, string) {
		t.Helper()
		r, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		return send(t, r)
	}
	expect := func(what string, status int, body string, wantStatus int, wantBody string) {
		t.Helper()
		if status != wantStatus || !strings.Contains(body, wantBody) {
			t.Errorf("%s: %d %s, want %d containing %q\n%s", what, status, body, wantStatus, wantBody, compose("logs", "app"))
		}
	}

	status, body := request("GET", "/status/connections", "", "")
	expect("connections", status, body, 200, `{"default":true,"reporting":true}`)
	_, first := request("GET", "/token", "", "")
	_, second := request("GET", "/token", "", "")
	if first == "" || first != second {
		t.Errorf("the Redis-cached token changed: %q then %q", first, second)
	}
	multipart := "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"notes.txt\"\r\nContent-Type: text/plain\r\n\r\nhello\r\n--b--\r\n"
	status, body = request("POST", "/uploads", "multipart/form-data; boundary=b", multipart)
	expect("upload to S3", status, body, 201, `"size":5`)
	status, body = request("POST", "/welcome", "application/json", `{"email":"ada@example.com"}`)
	expect("welcome", status, body, 202, `"id"`)
	status, body = request("POST", "/contact", "application/json", `{"email":"ada@example.com","message":"Hello"}`)
	expect("contact", status, body, 202, "")
	status, body = request("POST", "/events", "application/json", `{"name":"signup"}`)
	expect("event", status, body, 202, "")

	eventually(t, "the worker to deliver the contact mail through SMTP", func() bool {
		response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/messages", mailPort))
		if err != nil {
			return false
		}
		defer response.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(response.Body)
		return strings.Contains(buf.String(), "ada@example.com")
	}, func() string { return compose("logs", "worker") })
	eventually(t, "the worker to run the welcome job", func() bool {
		return strings.Contains(compose("logs", "worker"), `"message":"welcomed"`)
	}, func() string { return compose("logs", "worker") })
	eventually(t, "the messaging worker to consume the event", func() bool {
		return strings.Contains(compose("logs", "messaging-worker"), `"message":"event received"`)
	}, func() string { return compose("logs", "messaging-worker") })
}

func eventually(t *testing.T, what string, ok func() bool, diagnostics func() string) {
	t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s\n%s", what, diagnostics())
		}
		time.Sleep(time.Second)
	}
}
