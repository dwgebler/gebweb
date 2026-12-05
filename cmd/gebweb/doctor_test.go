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
