package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// newOptions captures the `gebweb new` wizard choices.
type newOptions struct {
	name   string
	typ    string // app | api
	db     string // sqlite | postgres | pgvector | mysql
	docker bool
	port   int
}

func runNew(args []string) int {
	if hasHelpFlag(args) {
		printNewHelp(os.Stdout)
		return 0
	}

	opts := newOptions{typ: "app", db: "sqlite", port: 8080}
	set := map[string]bool{}
	yes := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--type" && i+1 < len(args):
			i++
			opts.typ = args[i]
			set["type"] = true
		case a == "--db" && i+1 < len(args):
			i++
			opts.db = args[i]
			set["db"] = true
		case a == "--port" && i+1 < len(args):
			i++
			p, err := strconv.Atoi(args[i])
			if err != nil {
				fmt.Fprintf(os.Stderr, "gebweb new: invalid --port %q\n", args[i])
				return 2
			}
			opts.port = p
			set["port"] = true
		case a == "--docker":
			opts.docker = true
			set["docker"] = true
		case a == "--no-docker":
			opts.docker = false
			set["docker"] = true
		case a == "--yes" || a == "-y":
			yes = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "gebweb new: unknown flag %s\n", a)
			return 2
		default:
			if opts.name == "" {
				opts.name = a
				set["name"] = true
			}
		}
	}

	if err := fillOptions(&opts, set, isInteractive() && !yes); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 2
	}
	if opts.name == "" {
		fmt.Fprintln(os.Stderr, "gebweb new: a project name is required")
		return 2
	}
	if opts.typ != "app" && opts.typ != "api" {
		fmt.Fprintf(os.Stderr, "gebweb new: unknown --type %q (want app or api)\n", opts.typ)
		return 2
	}
	if !validDBs[opts.db] {
		fmt.Fprintf(os.Stderr, "gebweb new: unknown --db %q (want sqlite, postgres, pgvector, or mysql)\n", opts.db)
		return 2
	}
	if _, err := os.Stat(opts.name); err == nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %s already exists\n", opts.name)
		return 1
	}

	if err := scaffoldProject(opts); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 1
	}

	fmt.Printf("scaffolded %s/ (%s, %s)\n", opts.name, opts.typ, opts.db)
	fmt.Printf("\n  cd %s\n  geblang install\n  gebweb migrate up\n  gebweb dev\n\n", opts.name)
	return 0
}

func isInteractive() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// fillOptions prompts for any option not set by a flag when interactive; in
// non-interactive mode it leaves defaults in place (but a name is still
// required, enforced by the caller).
func fillOptions(opts *newOptions, set map[string]bool, interactive bool) error {
	if !interactive {
		return nil
	}
	r := bufio.NewReader(os.Stdin)
	if !set["name"] {
		opts.name = strings.TrimSpace(promptLine(r, "Project name", ""))
	}
	if !set["type"] {
		opts.typ = promptChoice(r, "Project type", []string{"app", "api"}, "app")
	}
	if !set["db"] {
		opts.db = promptChoice(r, "Database", []string{"sqlite", "postgres", "pgvector", "mysql"}, "sqlite")
	}
	if !set["docker"] {
		opts.docker = promptYesNo(r, "Generate Docker files?", false)
	}
	if !set["port"] {
		s := promptLine(r, "Port", strconv.Itoa(opts.port))
		if p, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			opts.port = p
		}
	}
	return nil
}

func promptLine(r *bufio.Reader, label, def string) string {
	if def != "" {
		fmt.Printf("%s (%s): ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, _ := r.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptChoice(r *bufio.Reader, label string, choices []string, def string) string {
	fmt.Printf("%s [%s] (%s): ", label, strings.Join(choices, "/"), def)
	line, _ := r.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptYesNo(r *bufio.Reader, label string, def bool) bool {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	fmt.Printf("%s [%s]: ", label, hint)
	line, _ := r.ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		return def
	}
	return line == "y" || line == "yes"
}

func scaffoldProject(opts newOptions) error {
	dirs := []string{filepath.Join(opts.name, "src"), filepath.Join(opts.name, "migrations"), filepath.Join(opts.name, "config")}
	if opts.typ == "app" {
		dirs = append(dirs, filepath.Join(opts.name, "templates"), filepath.Join(opts.name, "assets"))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	csrfSecret, err := randomSecret()
	if err != nil {
		return err
	}

	files := map[string]string{
		"geblang.yaml":                      manifestContent(opts),
		".env":                              envContent(opts, csrfSecret),
		".env.test":                         envTestContent(opts),
		".env.example":                      envExampleContent(opts),
		".gitignore":                        scaffoldGitignore,
		"README.md":                         readmeContent(opts),
		"config/services.yaml":              servicesContent(opts),
		"src/widget.gb":                     modelContent(),
		"src/widget_repository.gb":          repositoryContent(),
		"src/main.gb":                       mainContent(opts),
		"src/app.gb":                        appContent(opts),
		"migrations/001_create_widgets.sql": widgetMigration(opts.db),
		"src/main_test.gb":                  testContent(opts),
	}
	if opts.typ == "app" {
		files["src/home_controller.gb"] = appControllerContent()
		files["templates/page.html"] = templateContent(opts.name)
		files["assets/app.ts"] = "const ready = () => document.querySelector(\"h1\")?.classList.add(\"loaded\");\nready();\n"
		files["assets/app.css"] = "body { font-family: system-ui, sans-serif; margin: 2rem; }\nh1.loaded { color: teal; }\n"
	} else {
		files["src/widget_controller.gb"] = apiControllerContent()
	}

	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(opts.name, rel), []byte(content), 0o644); err != nil {
			return err
		}
	}

	if opts.docker {
		prev, err := os.Getwd()
		if err != nil {
			return err
		}
		if err := os.Chdir(opts.name); err != nil {
			return err
		}
		defer os.Chdir(prev)
		if err := generateDocker(dockerOptions{db: opts.db, port: opts.port, binary: "build/app"}); err != nil {
			return err
		}
	}
	return nil
}

func databaseURL(db, name string) string {
	switch db {
	case "postgres", "pgvector":
		return "postgres://app:app@localhost:5432/" + name + "?sslmode=disable"
	case "mysql":
		return "mysql://app:app@localhost:3306/" + name
	default:
		return "sqlite:./" + name + ".db"
	}
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func manifestContent(opts newOptions) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\nversion: 0.1.0\nsource: src\n", opts.name)
	fmt.Fprintf(&b, "dependencies:\n  gebweb:\n    git: https://github.com/dwgebler/gebweb\n    version: v%s\n", version)
	if opts.typ == "app" {
		b.WriteString("assets:\n")
		b.WriteString("  sourceDir: assets\n")
		b.WriteString("  outDir: build/assets\n")
		b.WriteString("  entryPoints:\n")
		b.WriteString("    - app.ts\n")
		b.WriteString("    - app.css\n")
	}
	return b.String()
}

func envContent(opts newOptions, csrfSecret string) string {
	env := fmt.Sprintf("GEBWEB_PORT=%d\nDATABASE_URL=%s\n", opts.port, databaseURL(opts.db, "app"))
	if opts.typ == "app" {
		env += "CSRF_SECRET=" + csrfSecret + "\n"
	}
	return env
}

const scaffoldGitignore = "/build/\n*.db\n.env\n.env.local\n.env.*.local\nconfig/secrets.key\nconfig/secrets/*.key\n"

// envTestContent is loaded instead of .env.local when GEBWEB_ENV=test, which the generated tests set.
func envTestContent(opts newOptions) string {
	env := "DATABASE_URL=" + databaseURL(opts.db, "app_test") + "\n"
	if opts.typ == "app" {
		env += "# Test-only value, committed so a fresh clone's tests run. Never use it elsewhere.\n"
		env += "CSRF_SECRET=test-only-csrf-secret-do-not-use-in-production\n"
	}
	return env
}

// envExampleContent is the committed template for .env, with no real values.
func envExampleContent(opts newOptions) string {
	var b strings.Builder
	b.WriteString("# Copy to .env for local development; never commit .env.\n")
	b.WriteString("# Production sets these in the real environment, not in a file.\n")
	fmt.Fprintf(&b, "GEBWEB_PORT=%d\n", opts.port)
	fmt.Fprintf(&b, "DATABASE_URL=%s\n", databaseURL(opts.db, "app"))
	if opts.typ == "app" {
		b.WriteString("# Generate one with: openssl rand -hex 32\n")
		b.WriteString("CSRF_SECRET=\n")
	}
	return b.String()
}

func servicesContent(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## Each section turns a framework feature on; see Configuration in the\n")
	b.WriteString("## Gebweb manual. The database URL comes from DATABASE_URL.\n")
	b.WriteString("database: {}\nrequestContext: {}\nsecurity: {}\nhealth: {}\n")
	if opts.typ == "app" {
		b.WriteString("session:\n  driver: database\n")
		b.WriteString("csrf:\n  secret: \"%env(CSRF_SECRET)%\"\n")
		b.WriteString("views:\n  dir: templates\n")
		b.WriteString("staticAssets:\n  dir: build/assets\n")
	} else {
		b.WriteString("\n## Document an auth scheme in OpenAPI once an authenticator is configured:\n")
		b.WriteString("# securitySchemes:\n")
		b.WriteString("#   apiKey:\n")
		b.WriteString("#     type: apiKey\n")
		b.WriteString("#     in: header\n")
		b.WriteString("#     name: X-API-Key\n")
		b.WriteString("#     default: true\n")
	}
	b.WriteString("\n## More features: uncomment a section to turn it on.\n")
	b.WriteString("# jobs:\n")
	b.WriteString("#   maxAttempts: 5\n")
	b.WriteString("# mailer:\n")
	b.WriteString("#   url: \"log:\"                     # MAILER_URL overrides\n")
	b.WriteString("#   from: \"noreply@example.com\"\n")
	b.WriteString("# redis:\n")
	b.WriteString("#   url: \"redis://localhost:6379/0\"  # REDIS_URL overrides\n")
	b.WriteString("# cache:\n")
	b.WriteString("#   driver: redis\n")
	b.WriteString("#   ttl: 300\n")
	return b.String()
}

func modelContent() string {
	return `module widget;

@Entity("widgets")
export class Widget {
    @Id
    ?int id = null;
    string name = "";
}

export class NewWidget {
    @Assert.notBlank
    @Assert.maxLength(255)
    string name;
}
`
}

func repositoryContent() string {
	return `module widget_repository;
import gebweb;
import widget as model;

export class WidgetRepository extends gebweb.SqlRepository<model.Widget> {
    func WidgetRepository(gebweb.Database database) {
        parent(database, model.Widget);
    }

    func create(model.NewWidget input): model.Widget {
        let entity = model.Widget();
        entity.name = input.name;
        return this.insert(entity);
    }
}
`
}

func appControllerContent() string {
	return `module home_controller;
import gebweb;
import widget_repository as repo;

@Controller("")
export class HomeController extends gebweb.Controller {
    repo.WidgetRepository repository;

    func HomeController(repo.WidgetRepository repository) {
        parent();
        this.repository = repository;
    }

    @Get("/")
    @Summary("Home page")
    func index(gebweb.Request request): gebweb.Response {
        return this.view(request, "page.html", {
            "title": "Welcome",
            "widgets": this.repository.findAll(),
        });
    }
}
`
}

func apiControllerContent() string {
	return `module widget_controller;
import gebweb;
import widget as model;
import widget_repository as repo;

@Controller("/widgets")
export class WidgetController extends gebweb.Controller {
    repo.WidgetRepository repository;

    func WidgetController(repo.WidgetRepository repository) {
        parent();
        this.repository = repository;
    }

    @Get("")
    @Summary("List widgets")
    func list(): list<model.Widget> {
        return this.repository.findAll();
    }

    @Get("/{id}")
    @Summary("Get one widget")
    func get(int id): model.Widget {
        let found = this.repository.find(id);
        if (found == null) {
            this.notFound("widget not found");
        }
        return found as model.Widget;
    }

    @Post("")
    @Summary("Create a widget")
    @ApiResponse(201, "Created", schema: model.Widget)
    func create(@Body model.NewWidget input): gebweb.Response {
        let saved = this.repository.create(input);
        return this.created(saved, "/widgets/${saved.id}");
    }
}
`
}

func widgetMigration(driver string) string {
	id := "INTEGER PRIMARY KEY AUTOINCREMENT"
	if driver == "postgres" || driver == "pgvector" {
		id = "BIGSERIAL PRIMARY KEY"
	} else if driver == "mysql" {
		id = "BIGINT PRIMARY KEY AUTO_INCREMENT"
	}
	return "-- +gebweb up\nCREATE TABLE widgets (id " + id + ", name VARCHAR(255) NOT NULL);\n\n-- +gebweb down\nDROP TABLE widgets;\n"
}

func appContent(opts newOptions) string {
	controller := "widget_controller"
	if opts.typ == "app" {
		controller = "home_controller"
	}
	return `/**
 * Builds the app; configuration comes from config/services.yaml and the environment.
 * @allowUnusedImports
 */
module app;
import gebweb;
import ` + controller + `;

export func build(dict<string, any> opts = {}): gebweb.GebwebApp {
    return gebweb.app([], opts);
}
`
}

func templateContent(name string) string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{{ title }} | ` + name + `</title>
  <link rel="stylesheet" href="{{ 'app.css' | asset }}">
</head>
<body>
  <h1>{{ title }}</h1>
  <ul>
  {% for w in widgets %}
    <li>{{ w.name }}</li>
  {% endfor %}
  </ul>
  <script src="{{ 'app.js' | asset }}"></script>
</body>
</html>
`
}

func mainContent(opts newOptions) string {
	return fmt.Sprintf(`module main;
import app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    let defaults = {"name": "%s", "port": %d};
    cli.checkArgs(args, defaults);
    gebweb.cli(application.build(), defaults);
    return 0;
}
`, opts.name, opts.port)
}

func testContent(opts newOptions) string {
	path := "/widgets"
	extra := ""
	if opts.typ == "app" {
		path = "/"
	} else {
		extra = `
    @test
    func createsDistinctValidatedRecords(): void {
        let first = this.client.post("/widgets", {"name": "First", "id": 99});
        let second = this.client.post("/widgets", {"name": "Second", "id": 99});

        first.assertStatus(201);
        second.assertStatus(201);
        this.assertTrue(first.json()["id"] != second.json()["id"]);
        this.assertEquals(
            "First",
            this.client.get(first.header("Location") as string).json()["name"]
        );
        this.assertEquals(2, (this.client.get("/widgets").json() as list<any>).length());
    }

    @test
    func invalidInputDoesNotWrite(): void {
        let response = this.client.post("/widgets", {"name": ""});

        response.assertStatus(422);
        this.assertEquals(0, (this.client.get("/widgets").json() as list<any>).length());
    }
`
	}
	return fmt.Sprintf(`import app as application;
import gebweb;
import log;
import sys;
import test;

class MainTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        sys.setenv("GEBWEB_ENV", "test");
        this.app = application.build({"connections": {"default": "sqlite::memory:"}});
        gebweb.useLogger(this.app, log.stdout({"level": "warn"}));
        gebweb.connection(this.app).exec(
            "CREATE TABLE widgets (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)"
        );
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func indexReturns200(): void {
        let response = this.client.get("%s");

        response.assertStatus(200);
    }

    @test
    func healthEndpointAnswers(): void {
        this.client.get("/healthz").assertStatus(200);
    }
%s}
`, path, extra)
}

func readmeContent(opts newOptions) string {
	var b strings.Builder
	kind := "server-rendered app"
	if opts.typ == "api" {
		kind = "JSON API"
	}
	fmt.Fprintf(&b, "# %s\n\nA Gebweb %s (database: %s).\n\n", opts.name, kind, opts.db)
	b.WriteString("## Install dependencies\n\n    geblang install\n\n")
	b.WriteString("## Configure\n\nconfig/services.yaml turns the framework features on. The environment wins over\nthe files: the process, then .env.local, then .env. DATABASE_URL names the\ndatabase; with GEBWEB_ENV=test, .env.test replaces .env.local. A .env file\ncannot set GEBWEB_ENV.\n\n")
	b.WriteString("Copy .env.example to .env for local development. .env and key files are\ngitignored; .env.test holds test-only values. In production, set the variables\nin the real environment and keep .env files off the server.\n\n")
	b.WriteString("## Prepare the database\n\n    gebweb migrate up\n\nThe app and the migration CLI read the same DATABASE_URL.\n\n")
	b.WriteString("## Develop\n\n    gebweb dev\n\n")
	b.WriteString("## Test\n\n    geblang test src/\n    geblang test --runtime=evaluator src/\n\nTests build the same app on an in-memory SQLite database (the `connections` option of `gebweb.app`) and shut it down in tearDown.\n\n")
	b.WriteString("## Build\n\n    gebweb build            # single binary at build/app\n")
	if opts.docker {
		b.WriteString("    gebweb build --docker   # also (re)generate Docker files\n\n")
		b.WriteString("## Run with Docker\n\n    gebweb build --docker\n    docker compose up --build\n")
	} else {
		b.WriteString("\nGenerate Docker files later with `gebweb docker`.\n")
	}
	return b.String()
}
