package main

import (
	"bytes"
	"crypto/tls"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const frameworkKeysMain = `module main;
import gebweb;

@Controller("/")
class Ping {
    @Get("ping")
    func ping(): string {
        return "pong";
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Ping], {"docs": false});
    gebweb.cli(app, {"name": "keysapp", "server": {"autoOptions": false, "idleTimeoutMs": 5000}});
    return 0;
}
`

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCliServesWithFrameworkOnlyServerKeys(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml":         "name: keysapp\nversion: 1.0.0\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"main.gb":              frameworkKeysMain,
		"config/services.yaml": "server:\n  autoOptions: false\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}

	t.Run("plain http", func(t *testing.T) {
		port := strconv.Itoa(freePort(t))
		stop := startCli(t, bin, dir, []string{"--port", port}, nil)
		defer stop()

		get := status(t, client, "GET", "http://127.0.0.1:"+port+"/ping")
		options := status(t, client, "OPTIONS", "http://127.0.0.1:"+port+"/ping")

		if get != 200 || options != 405 {
			t.Fatalf("GET %d OPTIONS %d, want 200 405", get, options)
		}
	})

	t.Run("self-signed with redirect", func(t *testing.T) {
		httpPort := strconv.Itoa(freePort(t))
		tlsPort := strconv.Itoa(freePort(t))
		env := []string{"GEBWEB_SELF_SIGNED=1", "GEBWEB_TLS_PORT=" + tlsPort, "GEBWEB_HTTP=redirect"}
		stop := startCli(t, bin, dir, []string{"--port", httpPort}, env)
		defer stop()

		secure := status(t, client, "GET", "https://127.0.0.1:"+tlsPort+"/ping")
		redirect := status(t, client, "GET", "http://127.0.0.1:"+httpPort+"/ping")

		if secure != 200 || redirect < 300 || redirect > 399 {
			t.Fatalf("https %d, http %d, want 200 and a redirect", secure, redirect)
		}
	})
}

const codeAutoOptionsMain = `module main;
import gebweb;

@Controller("/")
class Ping {
    @Get("ping")
    func ping(): string {
        return "pong";
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Ping], {"docs": false});
    gebweb.cli(app, {"name": "keysapp", "server": {"autoOptions": true}});
    return 0;
}
`

func TestCliCodeAutoOptionsWinsOverTheServerSection(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml":         "name: keysapp\nversion: 1.0.0\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"main.gb":              codeAutoOptionsMain,
		"config/services.yaml": "server:\n  autoOptions: false\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := &http.Client{Timeout: 5 * time.Second}
	port := strconv.Itoa(freePort(t))
	stop := startCli(t, bin, dir, []string{"--port", port}, nil)
	defer stop()

	options := status(t, client, "OPTIONS", "http://127.0.0.1:"+port+"/ping")

	if options != 204 {
		t.Fatalf("OPTIONS %d, want 204", options)
	}
}

const codeAutoOptionsOverUseMain = `module main;
import gebweb;

@Controller("/")
class Ping {
    @Get("ping")
    func ping(): string {
        return "pong";
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Ping], {"docs": false});
    gebweb.useAutoOptions(app, true);
    gebweb.cli(app, {"name": "keysapp", "server": {"autoOptions": false}});
    return 0;
}
`

func TestCliCodeAutoOptionsWinsOverUseAutoOptions(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: keysapp\nversion: 1.0.0\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"main.gb":      codeAutoOptionsOverUseMain,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := &http.Client{Timeout: 5 * time.Second}
	port := strconv.Itoa(freePort(t))
	stop := startCli(t, bin, dir, []string{"--port", port}, nil)
	defer stop()

	options := status(t, client, "OPTIONS", "http://127.0.0.1:"+port+"/ping")

	if options != 405 {
		t.Fatalf("OPTIONS %d, want 405", options)
	}
}

func startCli(t *testing.T, bin, dir string, args, env []string) func() {
	t.Helper()
	cmd := exec.Command(bin, append([]string{"run", "main.gb"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GEBWEB_LOG_FORMAT="), env...)
	output := &lockedBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(output.String(), "serving http") {
		select {
		case err := <-exited:
			t.Fatalf("server exited before serving: %v\n%s", err, output.String())
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("server never started:\n%s", output.String())
		}
	}
	return func() {
		_ = cmd.Process.Kill()
		<-exited
	}
}

func status(t *testing.T, client *http.Client, method, url string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}
