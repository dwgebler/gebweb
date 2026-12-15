package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorChecksARealScaffoldAndReportsMissingConfiguration(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	root := t.TempDir()
	chdir(t, root)
	t.Setenv("GEBLANG_BIN", bin)
	for _, key := range []string{"DATABASE_URL", "DB_DRIVER"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	if code := runNew([]string{"app", "--type", "api", "--yes"}); code != 0 {
		t.Fatalf("new exit %d", code)
	}
	chdir(t, filepath.Join(root, "app"))
	manifest := "name: app\nversion: 1.0.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n"
	if err := os.WriteFile("geblang.yaml", []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}
	var output bytes.Buffer

	code := doctorTo(&output, nil)

	if code != 0 || !strings.Contains(output.String(), "WidgetController.list") {
		t.Fatalf("doctor exit %d:\n%s", code, output.String())
	}
	broken := `module broken_controller;
@Controller("/broken")
export class BrokenController {
    func BrokenController(@Param("required.setting") string setting) {}
    @Get("")
    func index(): string { return "ok"; }
}
`
	if err := os.WriteFile("src/broken_controller.gb", []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	app := readFile(t, "src/app.gb")
	if err := os.WriteFile("src/app.gb", []byte(strings.Replace(app, "import gebweb;", "import gebweb;\nimport broken_controller;", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	output.Reset()

	code = doctorTo(&output, nil)

	if code != 1 || !strings.Contains(output.String(), "required.setting") {
		t.Fatalf("doctor must report the unresolved setting, exit %d:\n%s", code, output.String())
	}
}

func TestDoctorStaticModeDoesNotExecuteTheEntryPoint(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	root := t.TempDir()
	chdir(t, root)
	t.Setenv("GEBLANG_BIN", bin)
	if err := os.Mkdir("src", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("geblang.yaml", []byte("name: static-probe\nsource: src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `module main;
import io;
export func main(list<string> args): int {
    io.writeText("executed", "yes");
    return 0;
}
`
	if err := os.WriteFile("src/main.gb", []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	code := doctorTo(&output, []string{"--static"})

	if code != 0 {
		t.Fatalf("doctor exit %d: %s", code, output.String())
	}
	if _, err := os.Stat("executed"); !os.IsNotExist(err) {
		t.Fatal("static mode executed setup")
	}
}

func TestDoctorWarnsAboutSectionsCodeOverridesAndFailsWithStrict(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	root := t.TempDir()
	chdir(t, root)
	t.Setenv("GEBLANG_BIN", bin)
	t.Setenv("CSRF_SECRET", "doctor-probe-secret-AAAAAAAAAAAAAA")
	files := map[string]string{
		"geblang.yaml":         "name: warn-probe\nversion: 1.0.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"config/services.yaml": "session:\n  driver: memory\ncsrf:\n  secret: \"%env(CSRF_SECRET)%\"\n",
		"src/main.gb": `module main;
import gebweb;
import web.session as wsess;

class Home {
    @Get("/")
    func index(): string {
        return "ok";
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Home()], {"docs": false});
    gebweb.useSession(app, wsess.memorySessionStore(600));
    gebweb.cli(app);
    return 0;
}
`,
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "warning: session section in config/services.yaml is ignored: useSession(app, ...) in code configures session\n"
	var output bytes.Buffer

	code := doctorTo(&output, nil)

	if code != 0 || !strings.Contains(output.String(), want) || strings.Contains(output.String(), "gebweb-doctor-warning") {
		t.Fatalf("doctor exit %d:\n%s", code, output.String())
	}
	if strings.Count(output.String(), "warning: ") != 1 || !strings.Contains(output.String(), "Home.index") {
		t.Fatalf("doctor must report only the session warning and the routes:\n%s", output.String())
	}
	output.Reset()

	code = doctorTo(&output, []string{"--strict"})

	if code != 1 || !strings.Contains(output.String(), want) || !strings.Contains(output.String(), "error: 1 configuration warning(s) with --strict") {
		t.Fatalf("doctor --strict exit %d:\n%s", code, output.String())
	}
	if err := os.WriteFile("config/services.yaml", []byte("csrf:\n  secret: \"%env(CSRF_SECRET)%\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output.Reset()

	code = doctorTo(&output, []string{"--strict"})

	if code != 0 || strings.Contains(output.String(), "warning: ") {
		t.Fatalf("doctor --strict without warnings exit %d:\n%s", code, output.String())
	}
}

func TestSplitDoctorWarningsKeepsOtherOutput(t *testing.T) {
	rest, warnings := splitDoctorWarnings("gebweb-doctor-warning: a b\nMETHOD  PATH\ngebweb-doctor-warning: c\nGET /\n")

	if rest != "METHOD  PATH\nGET /\n" || len(warnings) != 2 || warnings[0] != "a b" || warnings[1] != "c" {
		t.Fatalf("rest %q warnings %q", rest, warnings)
	}
}

func TestDoctorNotesTheAppBlocklistWithoutFailingStrict(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	root := t.TempDir()
	chdir(t, root)
	t.Setenv("GEBLANG_BIN", bin)
	files := map[string]string{
		"geblang.yaml":         "name: note-probe\nversion: 1.0.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"config/services.yaml": "abuseGuard:\n  blocklist: true\n",
		"src/main.gb": `module main;
import gebweb;

class Home {
    @Get("/")
    func index(): string {
        return "ok";
    }
}

export func main(list<string> args): int {
    gebweb.cli(gebweb.app([Home()], {"docs": false}));
    return 0;
}
`,
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "note: connection blocklist: abuseGuard ban into the app blocklist, which serve, listen and cli pass as ipBlocklist unless given one\n"
	var output bytes.Buffer

	code := doctorTo(&output, []string{"--strict"})

	if code != 0 || !strings.Contains(output.String(), want) || strings.Contains(output.String(), "gebweb-doctor-note") {
		t.Fatalf("doctor --strict exit %d:\n%s", code, output.String())
	}
}
