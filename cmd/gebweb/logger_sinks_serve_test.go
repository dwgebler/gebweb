package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const loggerSinksMain = `module main;
import log;
import gebweb;

@Controller("/")
class Work {
    @Get("work/{n}")
    func work(int n): dict<string, any> {
        return {"n": n};
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Work], {"docs": false});
    gebweb.use(app, gebweb.requestLog({"logger": gebweb.logger(app)}));
    gebweb.cli(app, {"name": "sinkapp"});
    return 0;
}
`

const loggerSinksCount = `module main;
import db;
import io;

export func main(list<string> args): int {
    let conn = db.connect("sqlite", args[0]);
    let row = conn.queryOne("SELECT count(*) AS n FROM gebweb_logs WHERE context LIKE '%/work/%' AND app = 'sinkapp'") as dict<string, any>;
    io.println(row["n"]);
    conn.close();
    return 0;
}
`

func TestServedAppLogsToFileAndDatabaseUnderLoad(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: sinkapp\nversion: 1.0.0\ndependencies:\n  gebweb:\n    path: "+framework+"\n")
	write("main.gb", loggerSinksMain)
	write("count.gb", loggerSinksCount)
	write("config/services.yaml", `database:
  url: "sqlite:%env(LOG_DB)%"
logger:
  level: info
  sinks:
    - driver: file
      path: "%env(LOG_FILE)%"
      format: json
    - driver: database
      batchSize: 25
      flushMs: 50
`)
	built := filepath.Join(dir, "out", "sinkapp")
	if out, err := exec.Command(bin, "build", "--entry", "main", "--out", built, dir).CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, out)
	}
	lanes := map[string][]string{
		"vm":    {bin, "run", "main.gb"},
		"built": {built},
	}
	for name, lane := range lanes {
		t.Run(name, func(t *testing.T) {
			logFile := filepath.Join(dir, name+".log")
			logDB := filepath.Join(dir, name+".db")
			output := serveUnderLoad(t, dir, lane, logFile, logDB, 120)
			lines := 0
			for _, line := range strings.Split(readFile(t, logFile), "\n") {
				if strings.Contains(line, `"path":"/work/`) {
					lines++
				}
			}
			if lines != 120 {
				t.Fatalf("file sink has %d request lines, want 120\n%s", lines, output)
			}
			count, err := exec.Command(bin, "run", filepath.Join(dir, "count.gb"), logDB).CombinedOutput()
			if err != nil || strings.TrimSpace(string(count)) != "120" {
				t.Fatalf("database sink rows: %v %s\n%s", err, count, output)
			}
		})
	}
}

func serveUnderLoad(t *testing.T, dir string, lane []string, logFile, logDB string, requests int) string {
	t.Helper()
	port := strconv.Itoa(freePort(t))
	cmd := exec.Command(lane[0], append(lane[1:], "--port", port)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GEBWEB_LOG_FORMAT=", "LOG_FILE="+logFile, "LOG_DB="+logDB)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	// The banner goes to the configured sinks, not stdout, so readiness is polled.
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(readIfExists(logFile), "serving http://") {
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
	var wg sync.WaitGroup
	failures := make(chan string, requests)
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%s/work/%d", port, n))
			if err != nil {
				failures <- err.Error()
				return
			}
			response.Body.Close()
			if response.StatusCode != 200 {
				failures <- fmt.Sprintf("status %d", response.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		_ = cmd.Process.Kill()
		t.Fatalf("request failed: %s\n%s", failure, output.String())
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitErr := <-exited
	all := output.String() + readIfExists(logFile)
	if waitErr != nil || !strings.Contains(all, `"message":"stopped cleanly in `) {
		t.Fatalf("server exit: %v\n%s", waitErr, all)
	}
	return all
}

func readIfExists(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}
