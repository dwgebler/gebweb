package main

import (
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

func TestScaffoldedWorkersPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	cases := []struct {
		name  string
		args  []string
		total string
	}{
		{"jobs-token", []string{"--auth", "token", "--with", "jobs,scheduler,logging"}, "tests: total=5 failed=0"},
		{"broker-only", []string{"--with", "broker=kafka"}, "tests: total=3 failed=0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, "worker", "sqlite", c.args...)
			checkScaffoldSources(t, bin, project)

			for _, runtime := range []string{"vm", "evaluator"} {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil || !strings.Contains(string(out), c.total) {
					t.Fatalf("%s tests: %v\n%s", runtime, err, out)
				}
			}
		})
	}
}

func TestScaffoldedWorkerServesOpsWhileRunning(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	project := scaffoldLocalProject(t, framework, "worker", "sqlite", "--auth", "token")
	t.Setenv("GEBWEB_ENV", "test")
	chdir(t, project)
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}
	address := "127.0.0.1:" + strconv.Itoa(freePort(t))
	cmd := exec.Command(bin, "worker", "--entry", "proj.worker")
	cmd.Dir = project
	cmd.Env = append(os.Environ(), "OPS_ADDRESS="+address)
	logPath := filepath.Join(t.TempDir(), "worker.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Kill()
	}()
	status := func(path, token string) int {
		t.Helper()
		request, err := http.NewRequest("GET", "http://"+address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return 0
		}
		response.Body.Close()
		return response.StatusCode
	}
	deadline := time.Now().Add(60 * time.Second)
	for status("/healthz", "") != 200 {
		select {
		case err := <-exited:
			t.Fatalf("worker exited before serving: %v\n%s", err, readFile(t, logPath))
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("ops listener never answered:\n%s", readFile(t, logPath))
		}
		time.Sleep(200 * time.Millisecond)
	}

	readyz := status("/readyz", "")
	anonymous := status("/metrics", "")
	authorised := status("/metrics", "test-only-ops-token-do-not-use-in-production")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if readyz != 200 || anonymous != 401 || authorised != 200 {
		t.Errorf("readyz %d, anonymous metrics %d, token metrics %d; want 200, 401, 200", readyz, anonymous, authorised)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Errorf("worker exit: %v\n%s", err, readFile(t, logPath))
		}
	case <-time.After(40 * time.Second):
		t.Fatalf("worker did not stop on SIGTERM:\n%s", readFile(t, logPath))
	}
}
