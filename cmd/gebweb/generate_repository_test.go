package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const generatedRepositoryProbe = `import db;
import gebweb;
import io;
import probe.storage.order_line_repository as repo;

let conn = db.Connection("sqlite", ":memory:");
conn.exec("CREATE TABLE order_lines (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)");
let app = gebweb.app([], {"docs": false});
gebweb.useTransactions(app, conn);
let lines = gebweb.resolve(app, repo.OrderLineRepository) as repo.OrderLineRepository;
let line = repo.OrderLine();
line.name = "lamp";
lines.save(line);
io.println(line.id);
io.println((lines.findByName("lamp") as repo.OrderLine).id);
`

func TestRunGenerateRepositoryScaffoldsAWorkingEntityRepository(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	dir := t.TempDir()
	chdir(t, dir)
	if err := os.MkdirAll("src", 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "name: probe\nversion: 0.1.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n"
	if err := os.WriteFile("geblang.yaml", []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runGenerate([]string{"repository", "OrderLine"}); code != 0 {
		t.Fatalf("runGenerate repository exit code: %d", code)
	}
	body := readFile(t, filepath.Join(dir, "src", "storage", "order_line_repository.gb"))
	for _, want := range []string{
		`module probe.storage.order_line_repository;`,
		`@Entity("order_lines")`,
		`export class OrderLineRepository extends gebweb.SqlRepository<OrderLine>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("generated repository missing %q:\n%s", want, body)
		}
	}
	fmtCmd := exec.Command(bin, "fmt", "--stdin")
	fmtCmd.Stdin = strings.NewReader(body)
	if formatted, err := fmtCmd.Output(); err != nil || string(formatted) != body {
		t.Errorf("generated repository is not geblang fmt formatted (%v); want:\n%s", err, formatted)
	}
	if err := os.WriteFile(filepath.Join("src", "probe.gb"), []byte(generatedRepositoryProbe), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"run", "src/probe.gb"}, {"run", "--disable-vm", "src/probe.gb"}} {
		out, err := exec.Command(bin, args...).CombinedOutput()
		if err != nil || string(out) != "1\n1\n" {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if code := runGenerate([]string{"repository", "OrderLine"}); code != 1 {
		t.Errorf("expected exit 1 when the file exists, got %d", code)
	}
}
