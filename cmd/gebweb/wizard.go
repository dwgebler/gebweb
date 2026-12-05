package main

import (
	"bufio"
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
	dirs := []string{filepath.Join(opts.name, "src"), filepath.Join(opts.name, "migrations")}
	if opts.typ == "app" {
		dirs = append(dirs, filepath.Join(opts.name, "templates"), filepath.Join(opts.name, "assets"))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	files := map[string]string{
		"geblang.yaml":                      manifestContent(opts),
		".env":                              envContent(opts),
		".gitignore":                        "/build/\n*.db\n.env\n",
		"README.md":                         readmeContent(opts),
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

func dbDriver(db string) string {
	if db == "pgvector" {
		return "postgres"
	}
	return db
}

func dbDSN(db string) string {
	switch db {
	case "postgres", "pgvector":
		return "postgres://app:app@localhost:5432/app?sslmode=disable"
	case "mysql":
		return "app:app@tcp(localhost:3306)/app"
	default:
		return "./app.db"
	}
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

func envContent(opts newOptions) string {
	return fmt.Sprintf("GEBWEB_PORT=%d\nDB_DRIVER=%s\nDATABASE_URL=%s\n",
		opts.port, dbDriver(opts.db), dbDSN(opts.db))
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
	features := ""
	if opts.typ == "app" {
		controller = "home_controller"
		features = "    gebweb.useViews(app, \"templates\");\n    gebweb.useStaticAssets(app, \"build/assets\");\n"
	}
	return fmt.Sprintf(`/** @allowUnusedImports */
module app;
import db;
import gebweb;
import %s;

export func build(db.Connection conn): gebweb.GebwebApp {
    let app = gebweb.app();
    gebweb.registerInstance(app, db.Connection, conn);
    gebweb.useOps(app);
%s    return app;
}
`, controller, features)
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
import db;
import dotenv;
import gebweb;
import gebweb.cli as cli;
import io;
import sys;

export func main(list<string> args): int {
    for (path in [".env.local", ".env"]) {
        if (io.exists(path)) {
            dotenv.loadAndApply(path);
        }
    }
    let defaults = {"name": "%s", "port": %d};
    cli.checkArgs(args, defaults);
    let conn = db.connect(
        sys.getenv("DB_DRIVER") ?? "%s",
        sys.getenv("DATABASE_URL") ?? "%s"
    );
    ?gebweb.GebwebApp app = null;
    try {
        app = application.build(conn);
        gebweb.onShutdown(app as gebweb.GebwebApp, "database", func(): void {
            conn.close();
        });
        gebweb.cli(app as gebweb.GebwebApp, defaults);
    } finally {
        if (app == null) {
            conn.close();
        } else {
            gebweb.shutdown(app as gebweb.GebwebApp);
        }
    }
    return 0;
}
`, opts.name, opts.port, dbDriver(opts.db), dbDSN(opts.db))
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
import db;
import gebweb;
import test;

class MainTest extends test.Test {
    db.Connection conn;
    gebweb.TestClient client;

    func setUp(): void {
        this.conn = db.connect("sqlite", ":memory:");
        this.conn.exec(
            "CREATE TABLE widgets (id INTEGER PRIMARY KEY AUTOINCREMENT, name VARCHAR(255) NOT NULL)"
        );
        this.client = gebweb.TestClient(application.build(this.conn));
    }

    func tearDown(): void {
        this.conn.close();
    }

    @test
    func indexReturns200(): void {
        let response = this.client.get("%s");

        response.assertStatus(200);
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
	b.WriteString("## Prepare the database\n\n    gebweb migrate up\n\nThe app and migration CLI share DB_DRIVER and DATABASE_URL from the process, .env.local, then .env.\n\n")
	b.WriteString("## Develop\n\n    gebweb dev\n\n")
	b.WriteString("## Test\n\n    geblang test src/\n    geblang test --runtime=evaluator src/\n\nTests build the same app with an isolated SQLite database and close it in tearDown.\n\n")
	b.WriteString("## Build\n\n    gebweb build            # single binary at build/app\n")
	if opts.docker {
		b.WriteString("    gebweb build --docker   # also (re)generate Docker files\n\n")
		b.WriteString("## Run with Docker\n\n    gebweb build --docker\n    docker compose up --build\n")
	} else {
		b.WriteString("\nGenerate Docker files later with `gebweb docker`.\n")
	}
	return b.String()
}
