package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type generatedFile struct {
	path    string
	content string
}

var generateKinds = []string{
	"controller", "dto", "repository", "resource", "entity", "migration", "test",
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
	files, ok := generatedFiles(kind, name, time.Now())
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
	if kind == "controller" || kind == "resource" || kind == "job" || kind == "listener" || kind == "scheduled" || kind == "message" {
		module := snakeCase(name)
		switch kind {
		case "controller":
			module += "_controller"
		case "job":
			module += "_job"
		case "listener":
			module += "_listener"
		case "scheduled":
			module += "_task"
		case "message":
			module += "_message_handler"
		}
		fmt.Printf("Next: add `import %s;` to src/app.gb so discovery can load it.\n", module)
		fmt.Println("Then run `gebweb routes` to check the registered routes.")
	}
	return 0
}

func generatedFiles(kind, name string, now time.Time) ([]generatedFile, bool) {
	snake := snakeCase(name)
	src := func(file, tmpl string) generatedFile {
		return generatedFile{filepath.Join("src", file), fillTemplate(tmpl, name)}
	}
	switch kind {
	case "controller":
		return []generatedFile{src(snake+"_controller.gb", controllerTemplate)}, true
	case "dto":
		return []generatedFile{{filepath.Join("src", snake+"_dto.gb"), scaffoldDTO(name)}}, true
	case "repository":
		return []generatedFile{src(snake+"_repository.gb", repositoryTemplate)}, true
	case "resource":
		return []generatedFile{src(snake+".gb", resourceTemplate), src(snake+"_test.gb", resourceTestTemplate)}, true
	case "entity":
		return []generatedFile{src(snake+".gb", entityTemplate)}, true
	case "migration":
		path, content := newMigrationFile(sanitiseMigrationName(snake), now)
		return []generatedFile{{path, content}}, true
	case "test":
		return []generatedFile{src(snake+"_controller_test.gb", controllerTestTemplate)}, true
	case "job":
		return []generatedFile{src(snake+"_job.gb", jobTemplate)}, true
	case "listener":
		return []generatedFile{src(snake+"_listener.gb", listenerTemplate)}, true
	case "scheduled":
		return []generatedFile{src(snake+"_task.gb", scheduledTemplate)}, true
	case "message":
		return []generatedFile{src(snake+"_message_handler.gb", messageTemplate)}, true
	case "middleware":
		return []generatedFile{src(snake+"_middleware.gb", middlewareTemplate)}, true
	case "plugin":
		return []generatedFile{src(snake+"_plugin.gb", pluginTemplate)}, true
	case "mail":
		return []generatedFile{
			src(snake+"_mail.gb", mailTemplate),
			{filepath.Join("templates", "emails", snake+".html"), fillTemplate(mailHTMLTemplate, name)},
		}, true
	case "seeder":
		return []generatedFile{src(snake+"_seeder.gb", seederTemplate)}, true
	case "factory":
		return []generatedFile{src(snake+"_factory.gb", factoryTemplate)}, true
	}
	return nil, false
}

// fillTemplate substitutes the name-derived placeholders used by the templates below.
func fillTemplate(tmpl, name string) string {
	snake := snakeCase(name)
	return strings.NewReplacer(
		"__NAME__", name,
		"__SNAKE__", snake,
		"__LOWER__", strings.ToLower(name),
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

func scaffoldDTO(name string) string {
	return fmt.Sprintf(`module %s_dto;

export class %sDTO {
    @Assert.notBlank
    string name;
    ?string description;
}
`, snakeCase(name), name)
}

const controllerTemplate = `module __SNAKE___controller;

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

const controllerTestTemplate = `import app as application;
import gebweb;
import log;
import sys;
import test;
import __SNAKE___controller as controller;

class __NAME__ControllerTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setup(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        gebweb.addControllers(this.app, [controller.__NAME__Controller]);
        this.client = gebweb.TestClient(this.app);
    }

    func teardown(): void {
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

const repositoryTemplate = `module __SNAKE___repository;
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
const resourceTemplate = `module __SNAKE__;
import gebweb.repository as repository;
import store;

@ApiResource("/__ROUTE__")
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

const resourceTestTemplate = `module __SNAKE__;
import app as application;
import gebweb;
import log;
import sys;
import test;

class __NAME__ResourceTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setup(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        gebweb.addControllers(this.app, [__NAME__]);
        gebweb.registerInstance(this.app, __NAME__Repository, __NAME__Repository());
        this.client = gebweb.TestClient(this.app, {"cookieJar": true});
    }

    func teardown(): void {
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

const entityTemplate = `module __SNAKE__;

/* Table: CREATE TABLE __TABLE__ (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL) */
@Entity("__TABLE__")
export class __NAME__ {
    @Id
    ?int id = null;

    string name = "";
}
`

const jobTemplate = `module __SNAKE___job;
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

const listenerTemplate = `module __SNAKE___listener;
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

const scheduledTemplate = `module __SNAKE___task;

@Tag("scheduled")
export class __NAME__Task {
    @Scheduled("0 * * * *", id: "__SNAKE__")
    func run(): void {}
}
`

const messageTemplate = `module __SNAKE___message_handler;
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

const middlewareTemplate = `module __SNAKE___middleware;
import gebweb;
import http;

export func handleRequest(gebweb.Request request): ?http.Response {
    return null;
}

export func handleResponse(gebweb.Request request, http.Response response): http.Response {
    return response;
}

export func install(gebweb.GebwebApp app): void {
    gebweb.before(app, handleRequest);
    gebweb.use(app, handleResponse);
}
`

const pluginTemplate = `module __SNAKE___plugin;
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

const mailTemplate = `module __SNAKE___mail;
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

const seederTemplate = `module __SNAKE___seeder;
import gebweb;

export class __NAME__Seeder extends gebweb.Seeder {
    func order(): int {
        return 0;
    }

    func run(gebweb.Database database): void {}
}
`

const factoryTemplate = `module __SNAKE___factory;
import __SNAKE__;
import gebweb;

export class __NAME__Factory extends gebweb.Factory<__SNAKE__.__NAME__> {
    func __NAME__Factory(any database) {
        parent(database, __SNAKE__.__NAME__);
    }

    func definition(gebweb.FactoryContext f): dict<string, any> {
        return {"name": "__NAME__ ${f.n}"};
    }
}
`
