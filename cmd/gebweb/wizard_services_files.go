package main

import (
	"fmt"
	"strings"
)

// nsSource fills a Geblang template: @NS@ is the project namespace.
func nsSource(ns, src string) string {
	return strings.ReplaceAll(src, "@NS@", ns)
}

// serviceModules lists the src modules a chosen service adds; app.gb imports them for discovery.
func serviceModules(opts newOptions) []string {
	s := opts.services
	var mods []string
	if s.on("connections") {
		mods = append(mods, "web.status_controller")
	}
	worker := opts.typ == "worker"
	if s.on("redis") && !worker {
		mods = append(mods, "web.token_controller")
	}
	if s.on("jobs") {
		if worker {
			mods = append(mods, "background.widget_job")
		} else {
			mods = append(mods, "background.welcome_job", "web.welcome_controller")
		}
	}
	if s.on("scheduler") {
		mods = append(mods, "background.widget_report_task")
	}
	if s.on("broker") {
		mods = append(mods, "background.event_handler")
		if !worker {
			mods = append(mods, "web.event_controller")
		}
	}
	if worker && opts.auth == "token" {
		mods = append(mods, "ops.metrics_token")
	}
	if opts.typ == "realtime" {
		mods = append(mods, realtimeModules(opts)...)
	}
	if opts.typ == "mcp" {
		mods = append(mods, mcpModules(opts)...)
	}
	if usesAPIKey(opts) {
		mods = append(mods, "web.api_keys")
	}
	if s.on("mailer") {
		mods = append(mods, "web.contact_controller")
	}
	if s.on("storage") {
		mods = append(mods, "web.upload_controller")
	}
	if s.on("llm") && opts.typ != "agent" {
		mods = append(mods, "web.summary_controller")
	}
	if opts.typ == "agent" {
		mods = append(mods, "web.chat_controller")
	}
	if s.on("i18n") {
		mods = append(mods, "web.greeting_controller")
	}
	if s.on("auth") {
		mods = append(mods, "storage.user_accounts")
		if opts.pages() {
			mods = append(mods, "web.signup_controller")
		} else {
			mods = append(mods, "web.auth_controller")
		}
	}
	for i, m := range mods {
		mods[i] = opts.namespace + "." + m
	}
	return mods
}

func serviceFiles(opts newOptions) map[string]string {
	s := opts.services
	ns := opts.namespace
	files := map[string]string{}
	add := func(path, src string) {
		files[path] = nsSource(ns, src)
	}
	if s.on("connections") {
		names := s.connections()
		for _, name := range names {
			src := strings.ReplaceAll(strings.ReplaceAll(connectionRepositorySource, "@NAME@", name), "@CLASS@", pascal(name))
			add("src/storage/"+name+"_repository.gb", src)
		}
		add("src/web/status_controller.gb", statusControllerSource(names))
		add("tests/connections_test.gb", connectionsTestSource(names))
	}
	worker := opts.typ == "worker"
	if s.on("redis") && !worker {
		add("src/web/token_controller.gb", tokenControllerSource)
		add("tests/cache_test.gb", cacheTestSource)
	}
	if s.on("jobs") && worker {
		add("src/background/widget_job.gb", widgetJobSource)
		add("tests/jobs_test.gb", widgetJobTestSource)
	} else if s.on("jobs") {
		add("src/domain/welcome.gb", welcomeDomainSource)
		add("src/background/welcome_job.gb", welcomeJobSource)
		add("src/web/welcome_controller.gb", welcomeControllerSource)
		add("tests/jobs_test.gb", jobsTestSource)
	}
	if worker {
		add("src/worker.gb", workerTypeSource(opts))
	} else if s.worker() {
		add("src/worker.gb", workerSource(s.on("logging")))
	}
	if s.on("scheduler") {
		add("src/background/widget_report_task.gb", widgetReportTaskSource)
		add("tests/scheduler_test.gb", schedulerTestSource)
	}
	if s.on("broker") && worker {
		add("src/background/event_handler.gb", eventHandlerSource)
		add("tests/events_test.gb", workerEventsTestSource)
	} else if s.on("broker") {
		add("src/domain/event.gb", eventDomainSource)
		add("src/background/event_handler.gb", eventHandlerSource)
		add("src/web/event_controller.gb", eventControllerSource)
		add("tests/events_test.gb", eventsTestSource)
	}
	if s.on("mailer") {
		add("src/domain/contact.gb", contactDomainSource)
		add("src/background/contact_mail.gb", contactMailSource)
		add("src/web/contact_controller.gb", contactControllerSource)
		files["templates/emails/contact_received.html"] = "<p>Thanks for getting in touch. We received your message and will reply to {{ email }} soon.</p>\n"
		drain := ""
		if s.on("jobs") {
			drain = "        gebweb.runWorker(this.app, {\"drainOnce\": true});\n"
		}
		add("tests/contact_test.gb", strings.Replace(contactTestSource, "@DRAIN@", drain, 1))
	}
	if s.on("storage") {
		add("src/web/upload_controller.gb", uploadControllerSource)
		add("tests/upload_test.gb", uploadTestSource)
	}
	if s.on("llm") && opts.typ != "agent" {
		add("src/domain/summary.gb", summaryDomainSource)
		add("src/clients/summariser.gb", summariserSource)
		add("src/web/summary_controller.gb", summaryControllerSource)
		add("tests/support/llm_stub.gb", llmStubSource)
		add("tests/summary_test.gb", summaryTestSource)
	}
	if s.on("metrics") {
		add("tests/metrics_test.gb", metricsTestSource)
	}
	if s.on("i18n") {
		files["messages/en.yaml"] = "greeting: \"Hello, {name}!\"\n"
		files["messages/fr.yaml"] = "greeting: \"Bonjour, {name} !\"\n"
		add("src/web/greeting_controller.gb", greetingControllerSource)
		add("tests/greeting_test.gb", greetingTestSource)
	}
	if s.on("auth") {
		add("src/domain/user.gb", userDomainSource)
		files["migrations/003_create_users.sql"] = usersMigration(opts.db)
		if opts.pages() {
			add("src/storage/user_accounts.gb", userAccountsSource)
			add("src/web/signup_controller.gb", signupControllerSource)
			files["templates/signup.html"] = signupTemplate
			files["templates/account.html"] = accountTemplate
			add("tests/accounts_test.gb", accountsTestSource)
		} else {
			add("src/storage/user_accounts.gb", userClaimsSource)
			add("src/web/auth_controller.gb", authControllerSource)
			add("tests/auth_test.gb", authTestSource)
		}
	}
	if s.on("secrets") {
		files["config/services_prod.yaml"] = servicesProdContent(opts)
	}
	if overlay := servicesTestContent(opts); overlay != "" {
		files["config/services_test.yaml"] = overlay
	}
	if waf := wafLogOverlay(opts.security); waf != "" {
		files["config/services_dev.yaml"] = "## Merged over services.yaml when GEBWEB_ENV=dev.\n" + waf
	}
	return files
}

func testAppSource(opts newOptions) string {
	conns := ""
	for _, name := range opts.services.connections() {
		conns += fmt.Sprintf("    connections[\"%s\"] = \"sqlite::memory:\";\n", name)
	}
	tables := "    conn.exec(\n        \"CREATE TABLE widgets (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)\"\n    );\n"
	if opts.pages() {
		tables += "    conn.exec(\n        \"CREATE TABLE sessions (id TEXT PRIMARY KEY, data TEXT NOT NULL, expires_at INTEGER NOT NULL)\"\n    );\n"
	}
	if opts.services.on("auth") {
		tables += "    conn.exec(\n        \"CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email VARCHAR(255) NOT NULL UNIQUE, password_hash VARCHAR(255) NOT NULL, verified BOOLEAN NOT NULL DEFAULT FALSE)\"\n    );\n"
	}
	testKeys, cryptImport := "", ""
	if opts.typ == "mcp" && opts.auth == "oauth" {
		cryptImport = "import crypt;\n"
		testKeys = "    string signing = crypt.generateRsaKey(2048);\n    sys.setenv(\"OAUTH_TEST_PRIVATE_KEY\", signing);\n    sys.setenv(\"OAUTH_PUBLIC_KEY\", crypt.publicKey(signing));\n"
	}
	visitor := apiVisitorSource
	if opts.pages() {
		visitor = appVisitorSource
	}
	return nsSource(opts.namespace, `module @NS@.tests.support.test_app;
import @NS@.app as application;
`+cryptImport+`import gebweb;
import gebweb.testclient as testclient;
import log;
import sys;

/** The app on fresh in-memory SQLite databases; GEBWEB_ENV=test selects config/services_test.yaml and .env.test. */
export func build(): gebweb.GebwebApp {
    sys.setenv("GEBWEB_ENV", "test");
`+testKeys+`    dict<string, string> connections = {"default": "sqlite::memory:"};
`+conns+`    let app = application.build({"connections": connections});
    gebweb.useLogger(app, log.stdout({"level": "warn"}));
    let conn = gebweb.connection(app);
`+tables+`    return app;
}
`+visitor)
}

const appVisitorSource = `
/** One browser: keeps cookies and sends the CSRF token with every post. */
export class Visitor {
    gebweb.TestClient client;

    func Visitor(gebweb.GebwebApp app) {
        this.client = gebweb.TestClient(app, {"cookieJar": true});
        this.client.get("/");
    }

    func token(): dict<string, any> {
        return {"X-CSRF-Token": this.client.cookie("geb_csrf") as string};
    }

    func request(string method, string path, any body): testclient.TestResponse {
        return this.client.request(method, path, body, this.token());
    }

    func post(string path, any body): testclient.TestResponse {
        return this.request("POST", path, body);
    }

    func multipart(string path, dict<string, any> parts): testclient.TestResponse {
        return this.client.multipart(path, parts, this.token());
    }
}
`

const apiVisitorSource = `
/** An API client; the app has no CSRF protection, so posts go as they are. */
export class Visitor {
    gebweb.TestClient client;

    func Visitor(gebweb.GebwebApp app) {
        this.client = gebweb.TestClient(app);
    }

    func request(string method, string path, any body): testclient.TestResponse {
        return this.client.request(method, path, body, {});
    }

    func post(string path, any body): testclient.TestResponse {
        return this.request("POST", path, body);
    }

    func multipart(string path, dict<string, any> parts): testclient.TestResponse {
        return this.client.multipart(path, parts, {});
    }
}
`

func usersMigration(driver string) string {
	id := "INTEGER PRIMARY KEY AUTOINCREMENT"
	if driver == "postgres" || driver == "pgvector" {
		id = "BIGSERIAL PRIMARY KEY"
	} else if driver == "mysql" {
		id = "BIGINT PRIMARY KEY AUTO_INCREMENT"
	}
	return "-- +gebweb up\nCREATE TABLE users (id " + id + ", email VARCHAR(255) NOT NULL UNIQUE, password_hash VARCHAR(255) NOT NULL, verified BOOLEAN NOT NULL DEFAULT FALSE);\n\n-- +gebweb down\nDROP TABLE users;\n"
}

const connectionRepositorySource = `module @NS@.storage.@NAME@_repository;
import db;

/** The @NAME@ database, declared under database.connections. */
export class @CLASS@Repository {
    db.Connection conn;

    func @CLASS@Repository(@Connection("@NAME@") db.Connection conn) {
        this.conn = conn;
    }

    func ping(): bool {
        return this.conn.queryOne("SELECT 1 AS ok") != null;
    }
}
`

func statusControllerSource(names []string) string {
	var imports, fields, params, assigns, checks strings.Builder
	for _, name := range names {
		fmt.Fprintf(&imports, "import @NS@.storage.%s_repository as %s_repository;\n", name, name)
		fmt.Fprintf(&fields, "    %s_repository.%sRepository %s;\n", name, pascal(name), name)
		fmt.Fprintf(&params, ", %s_repository.%sRepository %s", name, pascal(name), name)
		fmt.Fprintf(&assigns, "        this.%s = %s;\n", name, name)
		fmt.Fprintf(&checks, "        checks[\"%s\"] = this.%s.ping();\n", name, name)
	}
	return imports.String() + `import db;
import gebweb;

@Controller("/status")
export class StatusController extends gebweb.Controller {
    db.Connection conn;
` + fields.String() + `
    func StatusController(db.Connection conn` + params.String() + `) {
        parent();
        this.conn = conn;
` + assigns.String() + `    }

    @Get("/connections")
    @Summary("Whether each database connection answers")
    func connections(): dict<string, bool> {
        dict<string, bool> checks = {"default": this.conn.queryOne("SELECT 1 AS ok") != null};
` + checks.String() + `        return checks;
    }
}
`
}

func connectionsTestSource(names []string) string {
	want := `"default": true`
	for _, name := range names {
		want += fmt.Sprintf(`, "%s": true`, name)
	}
	return `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class ConnectionsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func everyConnectionAnswers(): void {
        let response = gebweb.TestClient(this.app).get("/status/connections");

        response.assertStatus(200);
        this.assertEquals({` + want + `}, response.json());
    }
}
`
}

const tokenControllerSource = `module @NS@.web.token_controller;
import bytes;
import gebweb;
import secrets;

@Controller("/token")
export class TokenController extends gebweb.Controller {
    @Get("")
    @Summary("A random token, cached for a minute in the cache section's store")
    @Cache(ttl: 60)
    func token(): dict<string, string> {
        return {"token": bytes.toHex(secrets.randomBytes(8))};
    }
}
`

const cacheTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class CacheTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func aCachedResponseRepeats(): void {
        let client = gebweb.TestClient(this.app);

        let first = client.get("/token");
        let second = client.get("/token");

        first.assertStatus(200);
        this.assertEquals(first.json()["token"], second.json()["token"]);
    }
}
`

const welcomeDomainSource = `module @NS@.domain.welcome;

export class WelcomeRequest {
    @Assert.email
    string email;
}
`

const welcomeJobSource = `module @NS@.background.welcome_job;
import gebweb;
import log;

@Tag("job.handler")
export class WelcomeJob {
    gebweb.GebwebApp app;

    func WelcomeJob(gebweb.GebwebApp app) {
        this.app = app;
    }

    @Job("welcome", unique: "$payload.email")
    func handle(gebweb.Job job): void {
        any email = job.payload["email"];
        if (!(email instanceof string) || (email as string).isEmpty()) {
            throw ValueError("welcome needs an email");
        }
        log.info(gebweb.logger(this.app), "welcomed", {"email": email});
    }
}
`

const welcomeControllerSource = `module @NS@.web.welcome_controller;
import @NS@.domain.welcome as welcome;
import gebweb;

@Controller("/welcome")
export class WelcomeController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func WelcomeController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Post("")
    @Summary("Queue a welcome job")
    func create(welcome.WelcomeRequest input): gebweb.Response {
        return this.accepted({"id": gebweb.enqueue(this.app, "welcome", {"email": input.email})});
    }
}
`

const jobsTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import gebweb.jobs as jobs;
import test;

class JobsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func aQueuedWelcomeRunsInTheWorker(): void {
        let response = test_app.Visitor(this.app).post("/welcome", {"email": "ada@example.com"});
        gebweb.runWorker(this.app, {"drainOnce": true});

        response.assertStatus(202);
        this.assertEquals(1, jobs.stats(this.app.jobConfig as jobs.JobConfig)["completed"]);
    }
}
`

func workerSource(logging bool) string {
	logger := "    gebweb.useLogger(app, log.stderr());\n"
	imports := "import gebweb;\nimport log;\n"
	if logging {
		logger = ""
		imports = "import gebweb;\n"
	}
	return `/** The worker: jobs and scheduled tasks by default; broker consumers with --messaging-only. */
module @NS@.worker;
import @NS@.app as application;
` + imports + `
export func main(list<string> args): int {
    let app = application.build();
` + logger + `    try {
        return gebweb.workerCli(app, args);
    } finally {
        gebweb.shutdown(app);
    }
}
`
}

const widgetReportTaskSource = `module @NS@.background.widget_report_task;
import @NS@.storage.widget_repository as widget_repository;
import gebweb;
import log;

@Tag("scheduled")
export class WidgetReportTask {
    gebweb.GebwebApp app;
    widget_repository.WidgetRepository widgets;

    func WidgetReportTask(gebweb.GebwebApp app, widget_repository.WidgetRepository widgets) {
        this.app = app;
        this.widgets = widgets;
    }

    @Scheduled("0 * * * *", id: "widget_report")
    func run(): void {
        log.info(gebweb.logger(this.app), "widget report", {"widgets": this.count()});
    }

    func count(): int {
        return this.widgets.findAll().length();
    }
}
`

const schedulerTestSource = `import @NS@.background.widget_report_task as widget_report_task;
import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class SchedulerTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func theReportCountsWidgets(): void {
        gebweb.connection(this.app).exec("INSERT INTO widgets (name) VALUES ('first'), ('second')");
        let task = gebweb.resolve(this.app, widget_report_task.WidgetReportTask) as widget_report_task.WidgetReportTask;

        task.run();

        this.assertEquals(2, task.count());
    }
}
`

const eventDomainSource = `module @NS@.domain.event;

export class NewEvent {
    @Assert.notBlank
    @Assert.maxLength(100)
    string name;
}
`

const eventHandlerSource = `module @NS@.background.event_handler;
import bytes;
import gebweb;
import json;
import log;

@Tag("message.handler")
export class EventHandler {
    gebweb.GebwebApp app;

    func EventHandler(gebweb.GebwebApp app) {
        this.app = app;
    }

    @OnMessage("events")
    func handle(dict<string, any> message): void {
        any raw = message["body"];
        string body = raw instanceof bytes ? bytes.toString(raw as bytes) : raw as string;
        let data = json.parse(body);
        if (!(data instanceof dict) || !((data as dict<string, any>).get("name") instanceof string)) {
            throw ValueError("events messages must be JSON objects with a string name");
        }
        log.info(gebweb.logger(this.app), "event received", {
            "name": (data as dict<string, any>)["name"],
        });
    }
}
`

const eventControllerSource = `module @NS@.web.event_controller;
import @NS@.domain.event as event;
import gebweb;
import json;

@Controller("/events")
export class EventController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func EventController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Post("")
    @Summary("Publish an event to the broker")
    func publish(event.NewEvent input): gebweb.Response {
        gebweb.publishMessage(this.app, "events", json.stringify({"name": input.name}));
        return this.accepted();
    }
}
`

const eventsTestSource = `import @NS@.background.event_handler as event_handler;
import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class RecordingQueue {
    list<string> sent = [];

    func publish(any payload): void {
        this.sent.push(payload as string);
    }

    func consume(callable handler): void {}

    func close(): void {}
}

class EventsTest extends test.Test {
    gebweb.GebwebApp app;
    RecordingQueue queue;

    func setUp(): void {
        this.app = test_app.build();
        this.queue = RecordingQueue();
        gebweb.useMessageQueue(this.app, "events", this.queue);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func postingAnEventPublishesIt(): void {
        let response = test_app.Visitor(this.app).post("/events", {"name": "signup"});

        response.assertStatus(202);
        this.assertEquals(['{"name":"signup"}'], this.queue.sent);
    }

    @test
    func theHandlerRejectsAMessageWithoutAName(): void {
        let handler = gebweb.resolve(this.app, event_handler.EventHandler) as event_handler.EventHandler;

        handler.handle({"body": '{"name":"signup"}'});
        this.assertThrows(func(): void {
            handler.handle({"body": "[]"});
        }, "events messages must be JSON objects");
    }
}
`

const contactDomainSource = `module @NS@.domain.contact;

export class ContactMessage {
    @Assert.email
    string email;

    @Assert.notBlank
    @Assert.maxLength(2000)
    string message;
}
`

const contactMailSource = `module @NS@.background.contact_mail;
import gebweb;

export class ContactReceivedMail extends gebweb.Mailable {
    func ContactReceivedMail(string to) {
        parent();
        this.to = to;
    }

    func subject(): string {
        return "We received your message";
    }

    func template(): string {
        return "emails/contact_received.html";
    }

    func context(): dict<string, any> {
        return {"email": this.to};
    }
}
`

const contactControllerSource = `module @NS@.web.contact_controller;
import @NS@.background.contact_mail as contact_mail;
import @NS@.domain.contact as contact;
import gebweb;

@Controller("/contact")
export class ContactController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func ContactController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Post("")
    @Summary("Take a message and confirm it by mail")
    func create(contact.ContactMessage input): gebweb.Response {
        gebweb.send(this.app, contact_mail.ContactReceivedMail(input.email));
        return this.accepted();
    }
}
`

const contactTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class ContactTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func aMessageIsConfirmedByMail(): void {
        let response = test_app.Visitor(this.app).post(
            "/contact",
            {"email": "ada@example.com", "message": "Hello"}
        );
@DRAIN@        let mailer = gebweb.mailer(this.app) as gebweb.MemoryMailer;

        response.assertStatus(202);
        this.assertEquals(1, mailer.sent.length());
        this.assertEquals("ada@example.com", mailer.sent[0]["to"]);
    }
}
`

const uploadControllerSource = `module @NS@.web.upload_controller;
import bytes;
import gebweb;
import secrets;

@Controller("/uploads")
export class UploadController extends gebweb.Controller {
    gebweb.GebwebApp app;

    func UploadController(gebweb.GebwebApp app) {
        parent();
        this.app = app;
    }

    @Post("")
    @Summary("Store an uploaded file under a server-chosen name")
    @MaxBody(5242880)
    func upload(dict<string, gebweb.UploadedFile> files): gebweb.Response {
        if (!files.contains("file")) {
            throw gebweb.badRequest("a file part is required");
        }
        let file = files["file"];
        string name = "uploads/" + bytes.toHex(secrets.randomBytes(16));
        file.saveToStorage(this.app, name);
        return this.created({"name": name, "size": file.size()}, "/uploads");
    }
}
`

const uploadTestSource = `import @NS@.tests.support.test_app as test_app;
import bytes;
import gebweb;
import test;

class UploadTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func anUploadIsStored(): void {
        let response = test_app.Visitor(this.app).multipart(
            "/uploads",
            {"file": {"filename": "notes.txt", "contentType": "text/plain", "content": "hello"}}
        );

        response.assertStatus(201);
        let stored = gebweb.get(this.app, response.json()["name"] as string);
        this.assertEquals("hello", bytes.toString(stored as bytes));
    }
}
`

const summaryDomainSource = `module @NS@.domain.summary;

export class SummaryRequest {
    @Assert.notBlank
    @Assert.maxLength(4000)
    string text;
}
`

const summariserSource = `module @NS@.clients.summariser;
import gebweb.errors as errors;
import llm;

/** Summarises text with the client the llm section builds. */
export class Summariser {
    llm.Client client;

    func Summariser(llm.Client client) {
        this.client = client;
    }

    func run(string text, string model): string {
        try {
            let response = this.client.chat([{"role": "user", "content": text}], {
                "model": model,
                "system": "Summarise the supplied text in one sentence.",
                "maxTokens": 256,
            });
            return response["content"] as string;
        } catch (IOError error) {
            throw errors.HttpException(503, "Summary service unavailable", "Service Unavailable");
        } catch (RuntimeError error) {
            throw errors.HttpException(503, "Summary service unavailable", "Service Unavailable");
        }
    }
}
`

const summaryControllerSource = `module @NS@.web.summary_controller;
import @NS@.clients.summariser as summariser;
import @NS@.domain.summary as summary;
import gebweb;

@Controller("/summary")
export class SummaryController extends gebweb.Controller {
    summariser.Summariser summariser;
    string model;

    func SummaryController(summariser.Summariser summariser, @Param("llm.model") string model) {
        parent();
        this.summariser = summariser;
        this.model = model;
    }

    @Post("")
    @Summary("Summarise text in one sentence")
    func create(summary.SummaryRequest input): dict<string, string> {
        return {"summary": this.summariser.run(input.text, this.model)};
    }
}
`

const llmStubSource = `module @NS@.tests.support.llm_stub;
import llm;

/** A fixed-response client, so the tests make no provider calls. */
export class LlmStub implements llm.Client {
    func chat(list<dict<string, any>> messages, dict<string, any> opts): dict<string, any> {
        return {
            "content": "A fixed test summary.",
            "model": opts["model"],
            "stopReason": "stop",
            "usage": {"inputTokens": 0, "outputTokens": 0, "totalTokens": 0},
        };
    }

    func embed(string text, dict<string, any> opts): dict<string, any> {
        throw RuntimeError("the stub does not embed");
    }

    func analyzeImage(bytes image, string prompt, dict<string, any> opts): dict<string, any> {
        throw RuntimeError("the stub does not analyze images");
    }

    func generateImage(string prompt, dict<string, any> opts): dict<string, any> {
        throw RuntimeError("the stub does not generate images");
    }
}
`

const summaryTestSource = `import @NS@.tests.support.llm_stub as llm_stub;
import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class SummaryTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
        gebweb.useLlm(this.app, llm_stub.LlmStub());
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func textIsSummarised(): void {
        let response = test_app.Visitor(this.app).post("/summary", {"text": "A long article."});

        response.assertStatus(200);
        this.assertEquals("A fixed test summary.", response.json()["summary"]);
    }

    @test
    func blankTextIsRejected(): void {
        test_app.Visitor(this.app).post("/summary", {"text": ""}).assertStatus(422);
    }
}
`

const metricsTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class MetricsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func metricsCountRequests(): void {
        let client = gebweb.TestClient(this.app);
        client.get("/healthz");

        let response = client.get("/metrics");

        response.assertStatus(200);
        this.assertContains(response.text(), "# TYPE");
    }
}
`

const greetingControllerSource = `module @NS@.web.greeting_controller;
import gebweb;

@Controller("/greeting")
export class GreetingController extends gebweb.Controller {
    @Get("")
    @Summary("A greeting in the negotiated language")
    func greet(gebweb.Locale locale, gebweb.Translator translator, string name = "friend"): dict<string, string> {
        return {
            "locale": locale.tag,
            "greeting": translator.translate(locale.tag, "greeting", {"name": name}),
        };
    }
}
`

const greetingTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class GreetingTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func theGreetingFollowsTheLocale(): void {
        let client = gebweb.TestClient(this.app);

        let english = client.get("/greeting?name=Ada");
        let french = client.get("/fr/greeting?name=Ada");

        this.assertEquals("Hello, Ada!", english.json()["greeting"]);
        this.assertEquals("Bonjour, Ada !", french.json()["greeting"]);
    }
}
`

const userDomainSource = `module @NS@.domain.user;

@Entity("users")
export class User {
    @Id
    ?int id = null;

    string email = "";

    string passwordHash = "";

    bool verified = false;
}

export class NewUser {
    @Assert.email
    string email;

    @Assert.minLength(10)
    string password;
}
`

const userAccountsSource = `module @NS@.storage.user_accounts;
import @NS@.domain.user as user;
import crypt;
import gebweb;

export class UserRepository extends gebweb.SqlRepository<user.User> {
    func UserRepository(gebweb.Database database) {
        parent(database, user.User);
    }

    func findByEmail(string email): ?user.User {
        return this.findOneBy({"email": email.trim().lower()});
    }

    func register(user.NewUser input): user.User {
        let account = user.User();
        account.email = input.email.trim().lower();
        account.passwordHash = crypt.passwordHash(input.password);
        return this.insert(account);
    }
}

/** The account flows reach users through this provider, named in the auth_flows section. */
export class UserAccounts implements gebweb.UserProvider {
    UserRepository users;

    func UserAccounts(UserRepository users) {
        this.users = users;
    }

    func findByEmail(string email): ?any {
        return this.users.findByEmail(email);
    }

    func findById(string id): ?any {
        return this.users.find(id);
    }

    func idOf(any account): string {
        return (account as user.User).id as string;
    }

    func emailOf(any account): string {
        return (account as user.User).email;
    }

    func passwordHashOf(any account): string {
        return (account as user.User).passwordHash;
    }

    func setPasswordHash(any account, string hash): void {
        let found = account as user.User;
        found.passwordHash = hash;
        this.users.save(found);
    }

    func isVerified(any account): bool {
        return (account as user.User).verified;
    }

    func markVerified(any account): void {
        let found = account as user.User;
        found.verified = true;
        this.users.save(found);
    }
}
`

const signupControllerSource = `module @NS@.web.signup_controller;
import @NS@.domain.user as user;
import @NS@.storage.user_accounts as user_accounts;
import gebweb;
import gebweb.forms as forms;

@Controller("")
export class SignupController extends gebweb.Controller {
    gebweb.GebwebApp app;
    user_accounts.UserRepository users;

    func SignupController(gebweb.GebwebApp app, user_accounts.UserRepository users) {
        parent();
        this.app = app;
        this.users = users;
    }

    @Get("/signup")
    func form(gebweb.Request request): gebweb.Response {
        return this.view(request, "signup.html", {"title": "Create an account"});
    }

    @Post("/signup")
    func signup(gebweb.Request request, user.NewUser input): dict<string, any> {
        if (this.users.findByEmail(input.email) != null) {
            let sessions = gebweb.sessionStore(this.app);
            let response = this.redirect("/signup", 303).toDict();
            response = forms.preserveInput(sessions, response, request.toDict());
            return forms.withErrors(sessions, response, request.toDict(), {
                "email": ["That address already has an account. Sign in instead."],
            });
        }
        this.users.register(input);
        return this.redirectWithFlash(request, "/auth/login", "success", "Account created.");
    }

    @Get("/account")
    @Auth
    func account(gebweb.Request request, user.User current): gebweb.Response {
        return this.view(request, "account.html", {"title": "Your account", "email": current.email});
    }
}
`

const signupTemplate = `{% extends "layout.html" %}

{% block main %}
  <h1>{{ title }}</h1>
  <form method="post" action="/signup">
    <input type="hidden" name="_csrf" value="{{ csrf }}">
    <div class="form-row">
      <label for="email">Email</label>
      <input id="email" name="email" type="email" autocomplete="email" required value="{{ old.email | default('') }}"{% if errors.email %} aria-invalid="true" aria-describedby="email-error"{% endif %}>
      {% if errors.email %}<p class="form-errors" id="email-error">{{ errors.email | first }}</p>{% endif %}
    </div>
    <div class="form-row">
      <label for="password">Password</label>
      <input id="password" name="password" type="password" autocomplete="new-password" required{% if errors.password %} aria-invalid="true" aria-describedby="password-error"{% endif %}>
      {% if errors.password %}<p class="form-errors" id="password-error">{{ errors.password | first }}</p>{% endif %}
    </div>
    <button>Create account</button>
  </form>
  <p><a href="/auth/login">Sign in</a></p>
{% endblock %}
`

const accountTemplate = `{% extends "layout.html" %}

{% block main %}
  <h1>{{ title }}</h1>
  <p>Signed in as {{ email }}.</p>
  <form method="post" action="/auth/logout">
    <input type="hidden" name="_csrf" value="{{ csrf }}">
    <button>Sign out</button>
  </form>
{% endblock %}
`

const accountsTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class AccountsTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient browser;

    func setUp(): void {
        this.app = test_app.build();
        this.browser = gebweb.TestClient(this.app, {"cookieJar": true});
        this.browser.get("/signup");
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    func submit(string path, dict<string, any> fields): int {
        let body = fields.copy();
        body["_csrf"] = this.browser.cookie("geb_csrf") as string;
        return this.browser.form(path, body, {"Accept": "text/html"}).status;
    }

    @test
    func aNewAccountCanSignIn(): void {
        let account = {"email": "ada@example.com", "password": "correct horse battery"};

        let signup = this.submit("/signup", account);
        let signInPage = this.browser.get("/auth/login").text();
        let login = this.submit("/auth/login", account);

        this.assertEquals(303, signup);
        this.assertContains(signInPage, "Account created.");
        this.assertEquals(303, login);
        this.assertContains(this.browser.get("/account").text(), "Signed in as ada@example.com");
    }

    @test
    func theAccountPageSendsABrowserToSignIn(): void {
        let page = this.browser.request("GET", "/account", null, {"Accept": "text/html"});
        let api = this.browser.request("GET", "/account", null, {"Accept": "application/json"});

        this.assertEquals(303, page.status);
        this.assertEquals("/auth/login?return_to=%2Faccount", page.header("Location"));
        this.assertEquals(401, api.status);
    }
}
`

const userClaimsSource = `module @NS@.storage.user_accounts;
import @NS@.domain.user as user;
import crypt;
import gebweb;

export class UserRepository extends gebweb.SqlRepository<user.User> {
    func UserRepository(gebweb.Database database) {
        parent(database, user.User);
    }

    func findByEmail(string email): ?user.User {
        return this.findOneBy({"email": email.trim().lower()});
    }

    func register(user.NewUser input): user.User {
        let account = user.User();
        account.email = input.email.trim().lower();
        account.passwordHash = crypt.passwordHash(input.password);
        return this.insert(account);
    }
}

/** Turns verified token claims into the user, for the auth section's jwt resolver. */
export class UserClaims implements gebweb.JwtUserResolver {
    UserRepository users;

    func UserClaims(UserRepository users) {
        this.users = users;
    }

    func fromClaims(dict<string, any> claims): ?any {
        return this.users.find(claims["sub"]);
    }
}
`

const authControllerSource = `module @NS@.web.auth_controller;
import @NS@.domain.user as user;
import @NS@.storage.user_accounts as user_accounts;
import crypt;
import gebweb;
import gebweb.errors as errors;
import http;

export class Credentials {
    string email;
    string password;
}

export class Profile {
    int id;
    string email;

    func Profile(user.User account) {
        this.id = account.id as int;
        this.email = account.email;
    }
}

@Controller("")
export class AuthController extends gebweb.Controller {
    user_accounts.UserRepository users;
    string secret;

    func AuthController(user_accounts.UserRepository users, @Param("jwt.secret") string secret) {
        parent();
        this.users = users;
        this.secret = secret;
    }

    @Post("/auth/register")
    @AuthRateLimit
    @Summary("Create an account")
    @ApiResponse(201, "Created", schema: Profile)
    func register(@Body user.NewUser input): gebweb.Response {
        if (this.users.findByEmail(input.email) != null) {
            throw errors.ConflictError("that address already has an account");
        }
        return this.created(Profile(this.users.register(input)), "/me");
    }

    @Post("/auth/token")
    @AuthRateLimit
    @Summary("Exchange an email and password for an access token")
    func token(@Body Credentials input): http.Response {
        let found = this.users.findByEmail(input.email);
        if (found == null || !crypt.passwordVerify(input.password, (found as user.User).passwordHash)) {
            throw errors.UnauthorizedError("invalid email or password");
        }
        string token = gebweb.jwtIssue(
            this.secret,
            {"sub": (found as user.User).id as string, "iss": "@NS@"},
            3600
        );
        return http.response({
            "status": 200,
            "headers": {"Cache-Control": "no-store"},
            "body": {"access_token": token, "token_type": "Bearer", "expires_in": 3600},
        });
    }

    @Get("/me")
    @Auth
    @Summary("The signed-in user")
    func me(user.User current): Profile {
        return Profile(current);
    }
}
`

const authTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class AuthTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = test_app.build();
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func aRegisteredUserGetsATokenForMe(): void {
        let credentials = {"email": "ada@example.com", "password": "correct horse battery"};
        this.client.post("/auth/register", credentials).assertStatus(201);

        string token = this.client.post("/auth/token", credentials).json()["access_token"] as string;
        let me = this.client.request("GET", "/me", null, {"Authorization": "Bearer " + token});

        me.assertStatus(200);
        this.assertEquals("ada@example.com", me.json()["email"]);
    }

    @test
    func aWrongPasswordGetsNoToken(): void {
        let account = {"email": "ada@example.com", "password": "correct horse battery"};
        this.client.post("/auth/register", account);

        account["password"] = "wrong";
        let response = this.client.post("/auth/token", account);

        response.assertStatus(401);
    }

    @test
    func meNeedsAToken(): void {
        this.client.get("/me").assertStatus(401);
    }
}
`
