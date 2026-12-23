//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const serveLifecycleMain = `import gebweb;
import gebweb.events as events;
import gebweb.jobs as jobsmod;
import db;
import io;
import sys;

class Marker {
    @Job("mark")
    func run(jobsmod.Job job): void {
        io.writeText(sys.getenv("MARKER") as string, "done");
    }
}

@Controller("/")
class Enqueue {
    gebweb.GebwebApp app;

    func Enqueue(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Get("enqueue")
    func enqueue(): string {
        gebweb.enqueue(this.app, "mark", {});
        return "queued";
    }
}

let app = gebweb.app([], {"docs": false});
gebweb.useJobs(app, db.connect("sqlite", sys.getenv("JOBS_DB") as string), {"pollIntervalMs": 20, "inProcessWorker": {"queues": ["default"]}});
gebweb.registerJobHandlers(app, [Marker()]);
gebweb.addControllers(app, [Enqueue(app)]);
if (sys.getenv("FAIL_START") == "1") {
    gebweb.on(app, "app.start", func(events.Event event): void {
        throw RuntimeError("start refused");
    });
}

export let handle = gebweb.serveHandler(app);

export func shutdown(): void {
    gebweb.stopServing(app);
}
`

func writeServeLifecycleApp(t *testing.T, framework string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: lifecycleapp\nversion: 1.0.0\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"main.gb":      serveLifecycleMain,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func buildServeLifecycleApp(t *testing.T, bin, dir string) {
	t.Helper()
	build := exec.Command(bin, "build", "--serve", "--entry", "main", "--out", "out/app")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
}

func serveLifecycleCommand(bin, dir, lane, port string, env ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch lane {
	case "built":
		cmd = exec.Command(filepath.Join(dir, "out", "app"), "--port", port)
	case "evaluator":
		cmd = exec.Command(bin, "serve", "--port", port, "--disable-vm", "main.gb")
	default:
		cmd = exec.Command(bin, "serve", "--port", port, "main.gb")
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GEBWEB_ENV=", "GEBWEB_PORT=", "JOBS_DB=" + filepath.Join(dir, "jobs.sqlite"), "MARKER=" + filepath.Join(dir, "marker")}, env...)...)
	return cmd
}

func TestServeHandlerRunsTheInProcessWorkerUnderGeblangServe(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	skipWithoutServeMode(t, bin)
	for _, lane := range []string{"vm", "evaluator", "built"} {
		t.Run(lane, func(t *testing.T) {
			dir := writeServeLifecycleApp(t, framework)
			if lane == "built" {
				buildServeLifecycleApp(t, bin, dir)
			}
			port := strconv.Itoa(freePort(t))
			server := serveLifecycleCommand(bin, dir, lane, port)
			var output lockedBuffer
			server.Stdout = &output
			server.Stderr = &output
			if err := server.Start(); err != nil {
				t.Fatal(err)
			}

			body := awaitServeBody(t, "http://127.0.0.1:"+port+"/enqueue")
			marker := ""
			for deadline := time.Now().Add(10 * time.Second); marker == "" && time.Now().Before(deadline); {
				marker = readIfExists(filepath.Join(dir, "marker"))
				time.Sleep(50 * time.Millisecond)
			}
			_ = server.Process.Signal(syscall.SIGTERM)
			waitErr := server.Wait()

			if body != `"queued"` {
				t.Fatalf("body %q\n%s", body, output.String())
			}
			if marker != "done" {
				t.Fatalf("the in-process worker did not run the job\n%s", output.String())
			}
			if waitErr != nil || !strings.Contains(output.String(), "job worker stopped") {
				t.Fatalf("shutdown: %v\n%s", waitErr, output.String())
			}
		})
	}
}

func TestServeHandlerStartFailureStopsGeblangServe(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	skipWithoutServeMode(t, bin)
	for _, lane := range []string{"vm", "evaluator", "built"} {
		t.Run(lane, func(t *testing.T) {
			dir := writeServeLifecycleApp(t, framework)
			if lane == "built" {
				buildServeLifecycleApp(t, bin, dir)
			}
			server := serveLifecycleCommand(bin, dir, lane, strconv.Itoa(freePort(t)), "FAIL_START=1")

			done := make(chan struct{})
			var out []byte
			var err error
			go func() {
				out, err = server.CombinedOutput()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(60 * time.Second):
				_ = server.Process.Kill()
				<-done
				t.Fatalf("geblang serve kept running after app.start failed\n%s", out)
			}

			if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() == 0 {
				t.Fatalf("exit: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "start refused") || strings.Contains(string(out), "listening on") {
				t.Fatalf("unexpected output\n%s", out)
			}
		})
	}
}
