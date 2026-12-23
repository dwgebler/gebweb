package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const embedConfigMain = `module main;
import db;
import gebweb;
import io;
import sys;

@Controller("/")
class Pages extends gebweb.Controller {
    db.Connection conn;
    string title;

    func Pages(db.Connection conn, @Param("title") string title) {
        this.conn = conn;
        this.title = title;
    }

    @Get("")
    func home(gebweb.Request request): gebweb.Response {
        this.conn.exec("CREATE TABLE IF NOT EXISTS visits (n INTEGER)");
        this.conn.exec("INSERT INTO visits (n) VALUES (1)");
        let row = this.conn.queryOne("SELECT count(*) AS n FROM visits") as dict<string, any>;
        return this.view(request, "home.html", {"title": this.title, "visits": row["n"]});
    }

    @Get("escaped")
    func escaped(gebweb.Request request): gebweb.Response {
        return this.view(request, "escaped.html", {"title": this.title});
    }

    @Get("secrets")
    func secrets(): dict<string, bool> {
        string bundle = sys.bundleDir();
        return {"key": io.exists(bundle + "/config/secrets.key"), "vault": io.exists(bundle + "/config/secrets.enc")};
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Pages], {"docs": false});
    gebweb.cli(app, {"name": "cfgapp"});
    return 0;
}
`

func writeEmbedConfigProject(t *testing.T, dir, framework string, manifestResources string) {
	t.Helper()
	writeFile(t, dir, "geblang.yaml", "name: cfgapp\nversion: 1.0.0\nsource: src\ndependencies:\n  gebweb:\n    path: "+framework+"\n"+manifestResources)
	writeFile(t, dir, "src/main.gb", embedConfigMain)
	writeFile(t, dir, "templates/home.html", "<h1>{{ title }}</h1><p>visits {{ visits }}</p>\n")
	writeFile(t, dir, "templates/escaped.html", "<h1>{{ title }}</h1>\n<p>Go writes <code>&#123;&#123;.name&#125;&#125;</code></p>\n")
	writeFile(t, dir, "config/services.yaml", `parameters:
  title: Embedded base
database:
  url: "sqlite:%env(APP_DB)%"
views:
  dir: templates
security:
  frameOptions: DENY
`)
	writeFile(t, dir, "config/services_prod.yaml", "parameters:\n  title: Embedded prod\n")
	writeFile(t, dir, "config/secrets.key", "not-a-real-key\n")
	writeFile(t, dir, "config/secrets.enc", "not-a-real-vault\n")
}

// startBuiltApp serves binary from an otherwise empty run directory and returns its base URL.
func startBuiltApp(t *testing.T, binary, runDir string, env ...string) string {
	t.Helper()
	port := strconv.Itoa(freePort(t))
	cmd := exec.Command(binary, "--port", port)
	cmd.Dir = runDir
	cmd.Env = append(os.Environ(), append([]string{"GEBWEB_LOG_FORMAT=", "GEBWEB_ENV=", "APP_DB=" + filepath.Join(t.TempDir(), "app.db")}, env...)...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})
	base := "http://127.0.0.1:" + port
	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-exited:
			exited <- err
			t.Fatalf("app exited before serving: %v\n%s", err, output.String())
		default:
		}
		if resp, err := http.Get(base + "/secrets"); err == nil {
			resp.Body.Close()
			return base
		}
		if time.Now().After(deadline) {
			t.Fatalf("app never served:\n%s", output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func getBody(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func checkEmbeddedApp(t *testing.T, base, title string, wantKey bool) {
	t.Helper()
	for visit := 1; visit <= 2; visit++ {
		resp, body := getBody(t, base+"/")
		if resp.StatusCode != 200 || !strings.Contains(body, "<h1>"+title+"</h1>") || !strings.Contains(body, "visits "+strconv.Itoa(visit)) {
			t.Fatalf("GET / = %d %q, want title %q and visit %d", resp.StatusCode, body, title, visit)
		}
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Fatalf("X-Frame-Options = %q, want DENY from the security section", got)
		}
	}
	_, secrets := getBody(t, base+"/secrets")
	want := `{"key":false,"vault":false}`
	if wantKey {
		want = `{"key":true,"vault":true}`
	}
	if strings.ReplaceAll(secrets, " ", "") != want {
		t.Fatalf("embedded secrets files = %s, want %s", secrets, want)
	}
}

func TestBuiltBinaryReadsEmbeddedConfigFromAnyDirectory(t *testing.T) {
	bin, framework := scaffoldToolchain(t)

	t.Run("geblang build", func(t *testing.T) {
		project := t.TempDir()
		writeEmbedConfigProject(t, project, framework, "resources:\n  - config\n  - templates\n")
		built := filepath.Join(t.TempDir(), "cfgapp")
		if out, err := exec.Command(bin, "build", "--entry", "main", "--out", built, project).CombinedOutput(); err != nil {
			t.Fatalf("geblang build: %v\n%s", err, out)
		}
		checkEmbeddedApp(t, startBuiltApp(t, built, t.TempDir()), "Embedded prod", true)
	})

	t.Run("gebweb build", func(t *testing.T) {
		project := t.TempDir()
		writeEmbedConfigProject(t, project, framework, "")
		chdir(t, project)
		t.Setenv("GEBLANG_BIN", bin)
		built := filepath.Join(t.TempDir(), "cfgapp")
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = w
		code := runBuild([]string{"--out", built, "--no-swagger"})
		w.Close()
		os.Stdout = stdout
		printed, _ := io.ReadAll(r)
		if code != 0 {
			t.Fatalf("gebweb build exit %d\n%s", code, printed)
		}
		for _, file := range []string{"config/secrets.key", "config/secrets.enc"} {
			if !strings.Contains(string(printed), file+" is not embedded") {
				t.Errorf("build output does not report leaving out %s:\n%s", file, printed)
			}
		}

		empty := t.TempDir()
		base := startBuiltApp(t, built, empty)
		checkEmbeddedApp(t, base, "Embedded prod", false)
		if resp, body := getBody(t, base+"/escaped"); resp.StatusCode != 200 || !strings.Contains(body, "<h1>Embedded prod</h1>") || !strings.Contains(body, "<code>&#123;&#123;.name&#125;&#125;</code>") {
			t.Fatalf("GET /escaped = %d %q, want the escaped braces kept by the minified template", resp.StatusCode, body)
		}

		overridden := t.TempDir()
		writeFile(t, overridden, "config/services_prod.yaml", "parameters:\n  title: Working directory prod\n")
		checkEmbeddedApp(t, startBuiltApp(t, built, overridden), "Working directory prod", false)

		checkEmbeddedApp(t, startBuiltApp(t, built, empty, "GEBWEB_ENV=PROD"), "Embedded prod", false)
	})
}

func TestBuiltBinaryResolvesEmbeddedPerEnvironmentSecrets(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	project := t.TempDir()
	writeEmbedConfigProject(t, project, framework, "")
	for _, legacy := range []string{"config/secrets.key", "config/secrets.enc"} {
		if err := os.Remove(filepath.Join(project, legacy)); err != nil {
			t.Fatal(err)
		}
	}
	key := randKey(t)
	writeKeyFile(t, filepath.Join(project, "config/secrets/prod.key"), key)
	body, err := encryptSecretValue("PAGE_TITLE", "Title from the prod store", key)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, "config/secrets/prod/PAGE_TITLE.enc", body)
	writeFile(t, project, "config/services_prod.yaml", "parameters:\n  title: \"%secret(PAGE_TITLE)%\"\n")
	chdir(t, project)
	t.Setenv("GEBLANG_BIN", bin)
	built := filepath.Join(t.TempDir(), "cfgapp")
	printed := captureStdout(t, func() int { return runBuild([]string{"--out", built, "--no-swagger"}) })
	if !strings.Contains(printed, "config/secrets/prod.key is not embedded") {
		t.Fatalf("build output does not report leaving out the key:\n%s", printed)
	}

	base := startBuiltApp(t, built, t.TempDir(), secretsKeyEnv+"="+base64.StdEncoding.EncodeToString(key))
	if resp, body := getBody(t, base+"/"); resp.StatusCode != 200 || !strings.Contains(body, "<h1>Title from the prod store</h1>") {
		t.Fatalf("GET / = %d %q", resp.StatusCode, body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, built, "--port", strconv.Itoa(freePort(t)))
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "GEBWEB_LOG_FORMAT=", "GEBWEB_ENV=", secretsKeyEnv+"=", "APP_DB="+filepath.Join(t.TempDir(), "app.db"))
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "no key for the prod secrets") || strings.Contains(string(out), "Title from the prod store") {
		t.Fatalf("without the key: %v\n%s", err, out)
	}
}
