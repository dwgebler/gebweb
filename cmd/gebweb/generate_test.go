package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var generatorTargets = [][2]string{
	{"controller", "Invoice"},
	{"form", "ContactSales"},
	{"test", "Invoice"},
	{"dto", "Invoice"},
	{"repository", "OrderLine"},
	{"resource", "ProductLine"},
	{"entity", "Customer"},
	{"factory", "Customer"},
	{"seeder", "Customer"},
	{"migration", "CreateCustomers"},
	{"job", "SendInvoice"},
	{"listener", "InvoicePaid"},
	{"scheduled", "NightlyReport"},
	{"message", "OrderPlaced"},
	{"middleware", "RequestAudit"},
	{"plugin", "Billing"},
	{"mail", "WelcomeCustomer"},
}

// smokeImports are the generated modules the smoke program uses, by concern directory.
var smokeImports = [][2]string{
	{"web", "billing_plugin"}, {"domain", "customer"}, {"storage", "customer_factory"}, {"storage", "customer_seeder"},
	{"web", "invoice_controller"}, {"background", "invoice_paid_listener"}, {"background", "nightly_report_task"},
	{"background", "order_placed_message_handler"}, {"web", "request_audit_middleware"}, {"background", "send_invoice_job"},
	{"background", "welcome_customer_mail"},
}

func smokeProgram(l projectLayout) string {
	var b strings.Builder
	for _, m := range smokeImports {
		b.WriteString("import " + l.module(m[0], m[1]))
		if l.ns != "" {
			b.WriteString(" as " + m[1])
		}
		b.WriteString(";\n")
	}
	return b.String() + generatedSmokeProgram
}

const generatedSmokeProgram = `import bytes;
import db;
import gebweb;
import gebweb.jobs as jobsmod;
import io;
import messaging;

class FixedQueue implements messaging.MessageQueue, messaging.ManagedMessageQueue {
    list<dict<string, any>> ready;
    int acked = 0;

    func FixedQueue(list<dict<string, any>> messages) {
        this.ready = messages.copy();
    }

    func publish(any payload): void {
        throw RuntimeError("fixed queue");
    }

    func receive(int timeoutMs): ?dict<string, any> {
        if (this.ready.isEmpty()) {
            return null;
        }
        let message = this.ready[0];
        this.ready = this.ready.slice(1);
        return message;
    }

    func ack(any receipt): void {
        this.acked += 1;
    }

    func consume(callable handler): void {
        this.consumeUntil(handler, func(): bool { return false; });
    }

    func consumeUntil(callable handler, callable shouldStop): void {
        while (!(shouldStop() as bool)) {
            let message = this.receive(0);
            if (message == null) {
                return;
            }
            handler(message);
            this.ack(message["handle"]);
        }
    }

    func close(): void {
    }
}

let conn = db.Connection("sqlite", ":memory:");
let app = gebweb.app([invoice_controller.InvoiceController()], {"docs": false});
gebweb.useTransactions(app, conn);
gebweb.database(app).exec("CREATE TABLE customers (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)");
let made = customer_factory.CustomerFactory(gebweb.database(app)).create();
io.println("${made.id} ${made.name} ${made instanceof customer.Customer}");
io.println(gebweb.seed(app, [customer_seeder.CustomerSeeder]));

let queue = FixedQueue([
    {"id": "1", "handle": "r-1", "body": '{"orderId":"o-1"}'},
    {"id": "2", "handle": "r-2", "body": bytes.fromString('{"orderId":"o-2"}')},
]);
gebweb.useJobs(app, conn, {"pollIntervalMs": 1});
gebweb.useScheduler(app);
gebweb.plugin(app, billing_plugin.BillingPlugin());
gebweb.useMessageQueue(app, "order_placed", queue);
let report = gebweb.discover(app);
for (tag in ["job.handler", "event.subscriber", "scheduled", "message.handler"]) {
    io.println("${tag} ${report.taggedByTag[tag]}");
}

gebweb.enqueue(app, "send_invoice", {"id": "i-1"});
gebweb.runWorker(app, {"drainOnce": true});
io.println(jobsmod.stats(app.jobConfig as jobsmod.JobConfig)["completed"]);

gebweb.publish(app, "invoice.paid", {"id": "i-1"});
try {
    gebweb.publish(app, "invoice.paid", {"id": 5});
} catch (RuntimeError error) {
    io.println("listener rejected");
}

gebweb.runMessageWorker(app, {"requireManaged": true});
io.println(queue.acked);
nightly_report_task.NightlyReportTask().run();

let client = gebweb.TestClient(app);
io.println(client.get("/invoices/3").text());

let mailApp = gebweb.app([], {"docs": false});
let transport = gebweb.memoryMailer();
gebweb.useViews(mailApp, "templates");
gebweb.useMailer(mailApp, transport);
gebweb.send(mailApp, welcome_customer_mail.WelcomeCustomerMail("ada@example.test", "Ada"));
io.println(transport.sent[0]["subject"]);
io.println((transport.sent[0]["body"] as string).trim());
conn.close();
`

const generatedSmokeOutput = `1 Customer 1 true
["CustomerSeeder"]
job.handler ["SendInvoiceJob"]
event.subscriber ["InvoicePaidListener"]
scheduled ["NightlyReportTask"]
message.handler ["OrderPlacedMessageHandler"]
1
listener rejected
2
{"id":3}
Hello, Ada
<p>Hello Ada</p>
`

func TestGenerateEveryKindChecksAndRunsOnBothRuntimes(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	t.Run("layered", func(t *testing.T) {
		dir := t.TempDir()
		chdir(t, dir)
		if code := runNew([]string{"proj", "--type", "api", "--db", "sqlite", "--yes"}); code != 0 {
			t.Fatalf("runNew exit code: %d", code)
		}
		chdir(t, filepath.Join(dir, "proj"))
		writeGeneratorManifest(t, "proj", framework)
		runEveryGenerator(t, bin, projectLayout{ns: "proj", source: "src", testApp: true})
	})
	t.Run("layered without the test helper", func(t *testing.T) {
		dir := t.TempDir()
		chdir(t, dir)
		if code := runNew([]string{"proj", "--type", "app", "--db", "sqlite", "--yes"}); code != 0 {
			t.Fatalf("runNew exit code: %d", code)
		}
		chdir(t, filepath.Join(dir, "proj"))
		if err := os.Remove(filepath.Join("tests", "support", "test_app.gb")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join("tests", "app_test.gb")); err != nil {
			t.Fatal(err)
		}
		writeGeneratorManifest(t, "proj", framework)
		runEveryGenerator(t, bin, projectLayout{ns: "proj", source: "src"})
	})
	t.Run("flat", func(t *testing.T) {
		chdir(t, t.TempDir())
		writeGeneratorManifest(t, "my-app", framework)
		writeProjectFile(t, ".", "config/services.yaml", "database: {}\n")
		writeProjectFile(t, ".", ".env", "DATABASE_URL=sqlite:./app.db\n")
		writeProjectFile(t, ".", "src/app.gb", "module app;\nimport gebweb;\n\nexport func build(dict<string, any> opts = {}): gebweb.GebwebApp {\n    return gebweb.app([], opts);\n}\n")
		runEveryGenerator(t, bin, projectLayout{source: "src"})
	})
}

func writeGeneratorManifest(t *testing.T, name, framework string) {
	t.Helper()
	manifest := "name: " + name + "\nversion: 0.1.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n"
	if err := os.WriteFile("geblang.yaml", []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runEveryGenerator(t *testing.T, bin string, l projectLayout) {
	t.Helper()
	if got := currentLayout(); got != l {
		t.Fatalf("currentLayout() = %+v, want %+v", got, l)
	}
	for _, target := range generatorTargets {
		if code := runGenerate([]string{target[0], target[1]}); code != 0 {
			t.Fatalf("generate %s %s exit code: %d", target[0], target[1], code)
		}
	}

	expected := []string{l.testPath("invoice_controller"), l.testPath("product_line"), filepath.Join("templates", "emails", "welcome_customer.html"), l.testPath("contact_sales_form"), filepath.Join("templates", "contact_sales_form.html")}
	for _, m := range [][2]string{
		{"web", "invoice_controller"}, {"web", "contact_sales_form"}, {"storage", "order_line_repository"}, {"web", "product_line"}, {"domain", "customer"},
		{"domain", "invoice_dto"}, {"storage", "customer_factory"}, {"storage", "customer_seeder"}, {"background", "send_invoice_job"},
		{"background", "invoice_paid_listener"}, {"background", "nightly_report_task"}, {"background", "order_placed_message_handler"},
		{"web", "request_audit_middleware"}, {"web", "billing_plugin"}, {"background", "welcome_customer_mail"},
	} {
		expected = append(expected, l.path(m[0], m[1]))
		if want := "module " + l.module(m[0], m[1]) + ";\n"; !strings.Contains(readFile(t, l.path(m[0], m[1])), want) {
			t.Errorf("%s does not declare %q", l.path(m[0], m[1]), want)
		}
	}
	for _, rel := range expected {
		if !fileExists(rel) {
			t.Errorf("expected %s", rel)
		}
	}
	migrations, _ := filepath.Glob(filepath.Join("migrations", "*_create_customers.sql"))
	if len(migrations) != 1 || !regexp.MustCompile(`^\d{14}_create_customers\.sql$`).MatchString(filepath.Base(migrations[0])) {
		t.Errorf("expected one timestamped create_customers migration, got %v", migrations)
	}
	var sources []string
	for _, root := range []string{"src", "tests"} {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".gb") {
				sources = append(sources, path)
			}
			return nil
		})
	}
	for _, src := range sources {
		body := readFile(t, src)
		fmtCmd := exec.Command(bin, "fmt", "--stdin")
		fmtCmd.Stdin = strings.NewReader(body)
		if formatted, err := fmtCmd.Output(); err != nil || string(formatted) != body {
			t.Errorf("%s is not geblang fmt formatted (%v); want:\n%s", src, err, formatted)
		}
		if out, err := exec.Command(bin, "check", "--strict", src).CombinedOutput(); err != nil || strings.Contains(string(out), "warning") {
			t.Errorf("check --strict %s: %v\n%s", src, err, out)
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	testDir := filepath.Dir(l.testPath("x")) + "/"
	for _, runtime := range []string{"vm", "evaluator"} {
		out, err := exec.Command(bin, "test", "--runtime="+runtime, testDir).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "failed=0") {
			t.Fatalf("%s generated tests failed: %v\n%s", runtime, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join("src", "smoke.gb"), []byte(smokeProgram(l)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"run", "src/smoke.gb"},
		{"run", "src/smoke.gb"},
		{"run", "--disable-vm", "src/smoke.gb"},
	} {
		cmd := exec.Command(bin, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || string(out) != generatedSmokeOutput {
			t.Fatalf("%v: %v\n%s%s", args, err, out, stderr.String())
		}
		if notice := "gebweb: the prod environment loaded .env; production should use the real environment\n"; strings.ReplaceAll(stderr.String(), notice, "") != "" {
			t.Fatalf("%v: unexpected stderr:\n%s", args, stderr.String())
		}
	}
}

func TestGenerateRefusesExistingFilesWithoutPartialWrites(t *testing.T) {
	chdir(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join("templates", "emails"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("templates", "emails", "welcome.html"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	code := runGenerate([]string{"mail", "Welcome"})

	if code != 1 {
		t.Fatalf("expected exit 1 when the template exists, got %d", code)
	}
	if fileExists(filepath.Join("src", "welcome_mail.gb")) {
		t.Error("mail class written although its template already existed")
	}
	if got := readFile(t, filepath.Join("templates", "emails", "welcome.html")); got != "mine" {
		t.Errorf("existing template overwritten: %q", got)
	}
	if code := runGenerate([]string{"job", "SendInvoice"}); code != 0 {
		t.Fatalf("first job generate exit code: %d", code)
	}
	if code := runGenerate([]string{"job", "SendInvoice"}); code != 1 {
		t.Errorf("expected exit 1 on second job generate, got %d", code)
	}
}

func TestGenerateRejectsNonPascalCaseNames(t *testing.T) {
	chdir(t, t.TempDir())
	for _, name := range []string{"sendInvoice", "Send-Invoice", "Send_Invoice", "1Job", ""} {
		for _, kind := range []string{"job", "controller", "migration"} {
			if code := runGenerate([]string{kind, name}); code != 2 {
				t.Errorf("generate %s %q: expected exit 2, got %d", kind, name, code)
			}
		}
	}
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Errorf("rejected names wrote files: %v", entries)
	}
}

func TestGenerateMigrationWritesTheMigrateCreateFile(t *testing.T) {
	chdir(t, t.TempDir())
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	files, ok := generatedFiles("migration", "AddUserEmails", now, projectLayout{source: "src"})

	if !ok || len(files) != 1 {
		t.Fatalf("generatedFiles migration: %v %v", files, ok)
	}
	wantPath, wantContent := newMigrationFile("add_user_emails", now)
	if files[0].path != wantPath || files[0].content != wantContent {
		t.Errorf("generate migration = %q, migrate create = %q", files[0].path, wantPath)
	}
	if code := runGenerate([]string{"migration", "AddUserEmails"}); code != 0 {
		t.Fatalf("generate migration exit code: %d", code)
	}
	loaded, err := loadMigrationFiles()
	if err != nil || len(loaded) != 1 || loaded[0].name != "add_user_emails" {
		t.Fatalf("migration runner cannot load the generated file: %v %+v", err, loaded)
	}
}

func TestGenerateHelpListsEveryKind(t *testing.T) {
	var output bytes.Buffer

	code := runHelp(&output, []string{"generate"})

	if code != 0 {
		t.Fatalf("help exit code: %d", code)
	}
	for _, kind := range generateKinds {
		if !strings.Contains(output.String(), "  "+kind+" <Name>") {
			t.Errorf("generate help does not describe %q", kind)
		}
	}
}

func TestCLIManualShowsCurrentGeneratorOutput(t *testing.T) {
	_, framework := scaffoldToolchain(t)
	manual := readFile(t, filepath.Join(framework, "docs", "15b-generators.md"))
	l := projectLayout{ns: "myapp", source: "src"}
	for _, block := range []struct {
		lang, kind, name string
		index            int
	}{
		{"gb", "controller", "Invoice", 0},
		{"gb", "test", "Invoice", 0},
		{"gb", "job", "SendInvoice", 0},
		{"gb", "mail", "Welcome", 0},
		{"html", "mail", "Welcome", 1},
	} {
		layout := l
		if block.kind == "test" {
			layout.testApp = true
		}
		files, _ := generatedFiles(block.kind, block.name, time.Now(), layout)
		want := "```" + block.lang + "\n" + files[block.index].content + "```"
		if !strings.Contains(manual, want) {
			t.Errorf("15-cli.md does not show the current generator output:\n%s", want)
		}
	}
}
