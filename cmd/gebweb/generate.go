package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type generatedFile struct {
	path    string
	content string
}

var generateKinds = []string{
	"controller", "form", "dto", "repository", "resource", "entity", "migration", "test",
	"job", "listener", "scheduled", "message", "middleware", "plugin", "mail",
	"seeder", "factory",
}

// runGenerate emits boilerplate files for `gebweb generate <kind> <Name>`.
func runGenerate(args []string) int {
	if hasHelpFlag(args) {
		printGenerateHelp(os.Stdout)
		return 0
	}
	// The `client` subcommand takes (spec, Name) rather than just Name.
	if len(args) >= 1 && args[0] == "client" {
		return runGenerateClient(args[1:])
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gebweb generate <kind> <Name>")
		fmt.Fprintln(os.Stderr, "       gebweb generate client <spec.yaml|spec.json> <Name>")
		fmt.Fprintf(os.Stderr, "kinds: %s\n", strings.Join(generateKinds, ", "))
		return 2
	}
	kind, name := args[0], args[1]
	layout := currentLayout()
	files, ok := generatedFiles(kind, name, time.Now(), layout)
	if !ok {
		fmt.Fprintf(os.Stderr, "gebweb generate: unknown kind %q (%s)\n", kind, strings.Join(generateKinds, ", "))
		return 2
	}
	if !validClientName(name) {
		fmt.Fprintf(os.Stderr, "gebweb generate %s: %q is not a valid name (PascalCase, letters and digits only)\n", kind, name)
		return 2
	}
	for _, f := range files {
		if fileExists(f.path) {
			fmt.Fprintf(os.Stderr, "gebweb generate %s: %s already exists\n", kind, f.path)
			return 1
		}
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "gebweb generate %s: %v\n", kind, err)
			return 1
		}
		if err := os.WriteFile(f.path, []byte(f.content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "gebweb generate %s: %v\n", kind, err)
			return 1
		}
		fmt.Printf("wrote %s\n", f.path)
	}
	if kind == "form" && !hasViewsSection() {
		fmt.Println("Next: add a `views:` section with `dir: templates` to config/services.yaml so the page can be rendered.")
	}
	if discovered[kind] {
		spec := generatorSpecs[kind]
		fmt.Printf("Next: add `import %s;` to %s so discovery can load it.\n", layout.module(spec[0], snakeCase(name)+spec[1]), filepath.Join(layout.source, "app.gb"))
		fmt.Println("Then run `gebweb routes` to check the registered routes.")
	}
	return 0
}

var discovered = map[string]bool{"controller": true, "form": true, "resource": true, "job": true, "listener": true, "scheduled": true, "message": true, "middleware": true}

// projectLayout places generated modules: by concern under the package namespace, or flat in source when ns is empty.
type projectLayout struct {
	ns      string
	source  string
	testApp bool
}

func (l projectLayout) module(dir, file string) string {
	if l.ns == "" {
		return file
	}
	return l.ns + "." + dir + "." + file
}

func (l projectLayout) path(dir, file string) string {
	if l.ns == "" {
		return filepath.Join(l.source, file+".gb")
	}
	return filepath.Join(l.source, dir, file+".gb")
}

func (l projectLayout) testPath(file string) string {
	if l.ns == "" {
		return filepath.Join(l.source, file+"_test.gb")
	}
	return filepath.Join("tests", file+"_test.gb")
}

func (l projectLayout) appModule() string {
	if l.ns == "" {
		return "app"
	}
	return l.ns + ".app"
}

// currentLayout reads the namespace from geblang.yaml; a missing manifest or a name that is not a module path keeps the flat layout.
func currentLayout() projectLayout {
	l := projectLayout{source: "src"}
	raw, err := os.ReadFile("geblang.yaml")
	if err != nil {
		return l
	}
	var manifest struct {
		Name   string `yaml:"name"`
		Source string `yaml:"source"`
	}
	if yaml.Unmarshal(raw, &manifest) != nil {
		return l
	}
	if manifest.Source != "" {
		l.source = manifest.Source
	}
	if namespacePattern.MatchString(manifest.Name) {
		l.ns = manifest.Name
		l.testApp = fileExists(filepath.Join("tests", "support", "test_app.gb"))
	}
	return l
}

var namespacePattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\.[a-z_][a-z0-9_]*)*$`)

// generatorSpecs is where a kind's main module goes: its concern directory and file-name suffix.
var generatorSpecs = map[string][2]string{
	"controller": {"web", "_controller"},
	"form":       {"web", "_form"},
	"middleware": {"web", "_middleware"},
	"plugin":     {"web", "_plugin"},
	"resource":   {"web", ""},
	"entity":     {"domain", ""},
	"dto":        {"domain", "_dto"},
	"repository": {"storage", "_repository"},
	"seeder":     {"storage", "_seeder"},
	"factory":    {"storage", "_factory"},
	"job":        {"background", "_job"},
	"listener":   {"background", "_listener"},
	"scheduled":  {"background", "_task"},
	"message":    {"background", "_message_handler"},
	"mail":       {"background", "_mail"},
}

func generatedFiles(kind, name string, now time.Time, l projectLayout) ([]generatedFile, bool) {
	snake := snakeCase(name)
	fill := func(tmpl, module, target string) string {
		return strings.NewReplacer("__MODULE__", module, "__TARGET__", target, "__APP__", l.appModule(), "__TESTAPP__", l.ns+".tests.support.test_app").Replace(fillTemplate(tmpl, name))
	}
	if kind == "migration" {
		path, content := newMigrationFile(sanitiseMigrationName(snake), now)
		return []generatedFile{{path, content}}, true
	}
	if kind == "test" {
		target := l.module("web", snake+"_controller")
		tmpl := controllerTestTemplate
		if l.testApp {
			tmpl = controllerSharedTestTemplate
		}
		return []generatedFile{{l.testPath(snake + "_controller"), fill(tmpl, "", target)}}, true
	}
	spec, ok := generatorSpecs[kind]
	if !ok {
		return nil, false
	}
	file := snake + spec[1]
	module := l.module(spec[0], file)
	main := func(tmpl, target string) generatedFile {
		return generatedFile{l.path(spec[0], file), fill(tmpl, module, target)}
	}
	switch kind {
	case "controller":
		return []generatedFile{main(controllerTemplate, "")}, true
	case "form":
		tmpl := formTestTemplate
		if l.testApp {
			tmpl = formSharedTestTemplate
		}
		page := formHTMLTemplate
		if hasMainLayout() {
			page = formLayoutHTMLTemplate
		}
		return []generatedFile{
			main(formTemplate, ""),
			{filepath.Join("templates", snake+"_form.html"), fill(page, "", "")},
			{l.testPath(file), fill(tmpl, "", module)},
		}, true
	case "dto":
		return []generatedFile{main(dtoTemplate, "")}, true
	case "repository":
		return []generatedFile{main(repositoryTemplate, "")}, true
	case "resource":
		tmpl := resourceTestTemplate
		if l.testApp {
			tmpl = resourceSharedTestTemplate
		}
		return []generatedFile{main(resourceTemplate, ""), {l.testPath(snake), fill(tmpl, module, "")}}, true
	case "entity":
		return []generatedFile{main(entityTemplate, "")}, true
	case "factory":
		return []generatedFile{main(factoryTemplate, l.module("domain", snake))}, true
	case "job":
		return []generatedFile{main(jobTemplate, "")}, true
	case "listener":
		return []generatedFile{main(listenerTemplate, "")}, true
	case "scheduled":
		return []generatedFile{main(scheduledTemplate, "")}, true
	case "message":
		return []generatedFile{main(messageTemplate, "")}, true
	case "middleware":
		return []generatedFile{main(middlewareTemplate, "")}, true
	case "plugin":
		return []generatedFile{main(pluginTemplate, "")}, true
	case "mail":
		return []generatedFile{
			main(mailTemplate, ""),
			{filepath.Join("templates", "emails", snake+".html"), fill(mailHTMLTemplate, "", "")},
		}, true
	case "seeder":
		return []generatedFile{main(seederTemplate, "")}, true
	}
	return nil, false
}

// hasMainLayout reports whether pages can extend templates/layout.html, as new projects have it.
func hasMainLayout() bool {
	raw, err := os.ReadFile(filepath.Join("templates", "layout.html"))
	return err == nil && strings.Contains(string(raw), "{% block main %}")
}

func hasViewsSection() bool {
	raw, err := os.ReadFile(filepath.Join("config", "services.yaml"))
	if err != nil {
		return false
	}
	var sections map[string]any
	return yaml.Unmarshal(raw, &sections) == nil && sections["views"] != nil
}

func lowerFirst(name string) string {
	if name == "" {
		return name
	}
	return strings.ToLower(name[:1]) + name[1:]
}

// fillTemplate substitutes the name-derived placeholders used by the templates below.
func fillTemplate(tmpl, name string) string {
	snake := snakeCase(name)
	return strings.NewReplacer(
		"__NAME__", name,
		"__SNAKE__", snake,
		"__LOWER__", strings.ToLower(name),
		"__CAMEL__", lowerFirst(name),
		"__TABLE__", snake+"s",
		"__ROUTE__", strings.ToLower(name)+"s",
		"__EVENT__", strings.ReplaceAll(snake, "_", "."),
		"__KEBAB__", strings.ReplaceAll(snake, "_", "-"),
	).Replace(tmpl)
}

// snakeCase lower-cases a PascalCase name with underscores between words.
func snakeCase(name string) string {
	var b strings.Builder
	prev := rune(0)
	for _, r := range name {
		if r >= 'A' && r <= 'Z' && ((prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9')) {
			b.WriteByte('_')
		}
		b.WriteRune(r)
		prev = r
	}
	return strings.ToLower(b.String())
}

const dtoTemplate = `module __MODULE__;

export class __NAME__DTO {
    @Assert.notBlank
    string name;
    ?string description;
}
`

const controllerTemplate = `module __MODULE__;

@Controller("")
export class __NAME__Controller {
    @Get("/__ROUTE__")
    func list(): list<any> {
        return [];
    }

    @Get("/__ROUTE__/{id}")
    func get(int id): dict<string, any> {
        return {"id": id};
    }
}
`

const formTemplate = `module __MODULE__;
import gebweb;

export class __NAME__Input {
    @Assert.notBlank
    @Assert.maxLength(100)
    string name;
    @Assert.email
    string email;
    @Field("Your message", widget: "textarea")
    @Assert.notBlank
    string message;
}

@Controller("/__KEBAB__")
export class __NAME__FormController extends gebweb.Controller {
    @Get("")
    func show(gebweb.Request request, gebweb.Form<__NAME__Input> form, bool sent = false): any {
        return this.view(request, "__SNAKE___form.html", {"form": form, "sent": sent});
    }

    @Post("")
    func submit(gebweb.Request request, gebweb.Form<__NAME__Input> form): any {
        if (!form.isValid()) {
            return this.view(request, "__SNAKE___form.html", {"form": form, "sent": false});
        }
        /* Use form.data() here: save it, or send an email. */
        return this.redirect("/__KEBAB__?sent=true", 303);
    }
}
`

const formLayoutHTMLTemplate = `{% extends "layout.html" %}

{% block title %}__NAME__{% endblock %}

{% block main %}
  <h1>__NAME__</h1>
  {% if sent %}<p role="status">Thank you. Your message has been received.</p>{% endif %}
  {{ renderForm(form, "Send", "/__KEBAB__") }}
{% endblock %}
`

const formHTMLTemplate = `<!doctype html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>__NAME__</title>
</head>
<body>
<h1>__NAME__</h1>
{% if sent %}<p role="status">Thank you. Your message has been received.</p>{% endif %}
{{ renderForm(form, "Send", "/__KEBAB__") }}
</body>
</html>
`

const formTestTemplate = `import __APP__ as application;
import __TARGET__ as page;
import gebweb;
import log;
import sys;
import test;

class __NAME__FormTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        ` + formTestBody + `
`

const formSharedTestTemplate = `import __TESTAPP__ as test_app;
import __TARGET__ as page;
import gebweb;
import test;

class __NAME__FormTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = test_app.build();
        ` + formTestBody + `
`

const formTestBody = `gebweb.useViews(this.app, "templates");
        gebweb.addControllers(this.app, [page.__NAME__FormController]);
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func showsTheForm(): void {
        let response = this.client.get("/__KEBAB__");
        response.assertStatus(200);
        this.assertContains(response.text(), 'name="email"');
    }

    @test
    func showsWhatIsWrongAndKeepsTheRest(): void {
        let response = this.client.submitForm(
            "/__KEBAB__",
            {"name": "Ada", "email": "nope", "message": "Hello"}
        );
        response.assertStatus(422);
        this.assertContains(response.text(), "must be a valid email");
        this.assertContains(response.text(), 'value="Ada"');
    }

    @test
    func acceptsAValidForm(): void {
        let response = this.client.submitForm(
            "/__KEBAB__",
            {"name": "Ada", "email": "ada@example.test", "message": "Hello"}
        );
        response.assertStatus(303);
        this.assertEquals("/__KEBAB__?sent=true", response.headers["Location"]);
        this.assertContains(this.client.get("/__KEBAB__?sent=true").text(), "Thank you");
    }
}`

const controllerTestTemplate = `import __APP__ as application;
import __TARGET__ as controller;
import gebweb;
import log;
import sys;
import test;

class __NAME__ControllerTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        gebweb.addControllers(this.app, [controller.__NAME__Controller]);
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func listRespondsOk(): void {
        let response = this.client.get("/__ROUTE__");
        response.assertStatus(200);
    }

    @test
    func getReturnsTheRequestedId(): void {
        let response = this.client.get("/__ROUTE__/7");
        response.assertStatus(200);
        this.assertEquals(7, response.json()["id"]);
    }

    @test
    func unknownRouteIsNotFound(): void {
        let response = this.client.get("/__ROUTE__/7/missing");
        response.assertStatus(404);
    }
}
`

const controllerSharedTestTemplate = `import __TESTAPP__ as test_app;
import __TARGET__ as controller;
import gebweb;
import test;

class __NAME__ControllerTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = test_app.build();
        gebweb.addControllers(this.app, [controller.__NAME__Controller]);
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func listRespondsOk(): void {
        let response = this.client.get("/__ROUTE__");
        response.assertStatus(200);
    }

    @test
    func getReturnsTheRequestedId(): void {
        let response = this.client.get("/__ROUTE__/7");
        response.assertStatus(200);
        this.assertEquals(7, response.json()["id"]);
    }

    @test
    func unknownRouteIsNotFound(): void {
        let response = this.client.get("/__ROUTE__/7/missing");
        response.assertStatus(404);
    }
}
`

const repositoryTemplate = `module __MODULE__;
import gebweb;

/* Table: CREATE TABLE __TABLE__ (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL) */
@Entity("__TABLE__")
export class __NAME__ {
    @Id
    ?int id = null;

    string name = "";
}

export class __NAME__Repository extends gebweb.SqlRepository<__NAME__> {
    func __NAME__Repository(gebweb.Database database) {
        parent(database, __NAME__);
    }

    func findByName(string name): ?__NAME__ {
        return this.findOneBy({"name": name});
    }
}
`

// resourceTemplate is the @ApiResource entity plus its Repository<T>.
const resourceTemplate = `module __MODULE__;
import gebweb.repository as repository;
import store;

@ApiResource("/__ROUTE__")
@Public
export class __NAME__ {
    @Groups("read")
    string id;

    @Groups("read", "write")
    @Assert.notBlank
    string name;

    @Groups("read", "write")
    ?string description;

    static func repositoryClass(): any {
        return __NAME__Repository;
    }
}

export class __NAME__Repository implements repository.Repository<__NAME__> {
    store.Store rows = store.Store();
    store.Store sequence = store.Store();

    func find(string id): ?__NAME__ {
        return this.rows.get(id) as ?__NAME__;
    }

    func list(repository.Page page): list<__NAME__> {
        list<__NAME__> out = [];
        for (value in this.rows.values()) {
            out.push(value as __NAME__);
        }
        return out;
    }

    func save(__NAME__ entity): __NAME__ {
        if (entity.id == null || entity.id == "") {
            while (true) {
                entity.id = "__LOWER__-" + (this.sequence.incr("id") as string);
                if (this.rows.compareAndSet(entity.id, null, entity)) {
                    break;
                }
            }
        } else {
            this.rows.set(entity.id, entity);
        }
        return entity;
    }

    func delete(string id): void {
        this.rows.delete(id);
    }
}
`

const resourceTestTemplate = `module __MODULE__;
import __APP__ as application;
import gebweb;
import log;
import sys;
import test;

class __NAME__ResourceTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        gebweb.addControllers(this.app, [__NAME__]);
        gebweb.registerInstance(this.app, __NAME__Repository, __NAME__Repository());
        this.client = gebweb.TestClient(this.app, {"cookieJar": true});
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    /* Echoes the CSRF cookie when the project enables csrf; an empty header otherwise. */
    func csrf(): dict<string, any> {
        return {"X-CSRF-Token": this.client.cookie("geb_csrf") ?? ""};
    }

    @test
    func listReturnsEmptyInitially(): void {
        let r = this.client.get("/__ROUTE__");
        r.assertStatus(200);
    }

    @test
    func deletingAnEarlierRecordDoesNotReuseAnExistingId(): void {
        this.client.get("/__ROUTE__");
        let first = this.client.request("POST", "/__ROUTE__", {"name": "first"}, this.csrf()).json()["id"] as string;
        let second = this.client.request("POST", "/__ROUTE__", {"name": "second"}, this.csrf()).json()["id"] as string;
        this.client.request("DELETE", "/__ROUTE__/" + first, null, this.csrf()).assertStatus(204);

        let third = this.client.request("POST", "/__ROUTE__", {"name": "third"}, this.csrf()).json()["id"] as string;

        this.assertTrue(second != third);
        this.assertEquals("second", this.client.get("/__ROUTE__/" + second).json()["name"]);
    }

    @test
    func createsAndReadsBack(): void {
        this.client.get("/__ROUTE__");
        let created = this.client.request("POST", "/__ROUTE__", {"name": "example"}, this.csrf());
        created.assertStatus(201);
        let id = created.json()["id"];
        let fetched = this.client.get("/__ROUTE__/${id}");
        fetched.assertStatus(200);
    }
}
`

const resourceSharedTestTemplate = `module __MODULE__;
import __TESTAPP__ as test_app;
import gebweb;
import test;

class __NAME__ResourceTest extends test.Test {
    gebweb.GebwebApp app;
    test_app.Visitor visitor;

    func setUp(): void {
        this.app = test_app.build();
        gebweb.addControllers(this.app, [__NAME__]);
        gebweb.registerInstance(this.app, __NAME__Repository, __NAME__Repository());
        this.visitor = test_app.Visitor(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func listReturnsEmptyInitially(): void {
        let r = this.visitor.client.get("/__ROUTE__");
        r.assertStatus(200);
    }

    @test
    func deletingAnEarlierRecordDoesNotReuseAnExistingId(): void {
        let first = this.visitor.post("/__ROUTE__", {"name": "first"}).json()["id"] as string;
        let second = this.visitor.post("/__ROUTE__", {"name": "second"}).json()["id"] as string;
        this.visitor.request("DELETE", "/__ROUTE__/" + first, null).assertStatus(204);

        let third = this.visitor.post("/__ROUTE__", {"name": "third"}).json()["id"] as string;

        this.assertTrue(second != third);
        let kept = this.visitor.client.get("/__ROUTE__/" + second);
        this.assertEquals("second", kept.json()["name"]);
    }

    @test
    func createsAndReadsBack(): void {
        let created = this.visitor.post("/__ROUTE__", {"name": "example"});
        created.assertStatus(201);
        let id = created.json()["id"];
        let fetched = this.visitor.client.get("/__ROUTE__/${id}");
        fetched.assertStatus(200);
    }
}
`

const entityTemplate = `module __MODULE__;

/* Table: CREATE TABLE __TABLE__ (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL) */
@Entity("__TABLE__")
export class __NAME__ {
    @Id
    ?int id = null;

    string name = "";
}
`

const jobTemplate = `module __MODULE__;
import gebweb;

@Tag("job.handler")
export class __NAME__Job {
    @Job("__SNAKE__")
    func handle(gebweb.Job job): void {
        any id = job.payload["id"];
        if (!(id instanceof string) || (id as string).isEmpty()) {
            throw ValueError("__SNAKE__ needs a non-empty string id");
        }
    }
}
`

const listenerTemplate = `module __MODULE__;
import gebweb;

@Tag("event.subscriber")
export class __NAME__Listener {
    @On("__EVENT__")
    func handle(gebweb.Event event): void {
        any id = event.payload["id"];
        if (!(id instanceof string)) {
            throw ValueError("__EVENT__ needs a string id");
        }
    }
}
`

const scheduledTemplate = `module __MODULE__;

@Tag("scheduled")
export class __NAME__Task {
    @Scheduled("0 * * * *", id: "__SNAKE__")
    func run(): void {}
}
`

const messageTemplate = `module __MODULE__;
import bytes;
import json;

@Tag("message.handler")
export class __NAME__MessageHandler {
    @OnMessage("__SNAKE__")
    func handle(dict<string, any> message): void {
        any raw = message["body"];
        string body = raw instanceof bytes ? bytes.toString(raw as bytes) : raw as string;
        let data = json.parse(body);
        if (!(data instanceof dict)) {
            throw ValueError("__SNAKE__ messages must be JSON objects");
        }
    }
}
`

const middlewareTemplate = `module __MODULE__;
import gebweb;

/** Application middleware; discovery registers it once its module is imported. */
@Middleware({"name": "__CAMEL__"})
export class __NAME__Middleware implements gebweb.RequestMiddleware, gebweb.ResponseMiddleware {
    func handle(gebweb.Request request): ?gebweb.Response {
        return null;
    }

    func handle(gebweb.Request request, gebweb.Response response): gebweb.Response {
        return response;
    }
}
`

const pluginTemplate = `module __MODULE__;
import gebweb;

export class __NAME__Plugin extends gebweb.Plugin {
    func __NAME__Plugin() {
        parent("__KEBAB__");
    }

    func install(any application): void {
        let app = application as gebweb.GebwebApp;
        gebweb.useEvents(app);
    }
}
`

const mailTemplate = `module __MODULE__;
import gebweb;

export class __NAME__Mail extends gebweb.Mailable {
    string name;

    func __NAME__Mail(string to, string name) {
        parent();
        this.to = to;
        this.name = name;
    }

    func subject(): string {
        return "Hello, " + this.name;
    }

    func template(): string {
        return "emails/__SNAKE__.html";
    }

    func context(): dict<string, any> {
        return {"name": this.name};
    }
}
`

const mailHTMLTemplate = `<p>Hello {{ name }}</p>
`

const seederTemplate = `module __MODULE__;
import gebweb;

export class __NAME__Seeder extends gebweb.Seeder {
    func order(): int {
        return 0;
    }

    func run(gebweb.Database database): void {}
}
`

const factoryTemplate = `module __MODULE__;
import __TARGET__ as entity;
import gebweb;

export class __NAME__Factory extends gebweb.Factory<entity.__NAME__> {
    func __NAME__Factory(any database) {
        parent(database, entity.__NAME__);
    }

    func definition(gebweb.FactoryContext f): dict<string, any> {
        return {"name": "__NAME__ ${f.n}"};
    }
}
`
