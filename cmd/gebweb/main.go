// gebweb is the developer CLI for the Gebweb web framework. It
// scaffolds new projects (`gebweb new`), runs them with hot-reload
// (`gebweb dev`), builds release binaries (`gebweb build`), prints
// the routes table (`gebweb routes`), and emits boilerplate
// (`gebweb generate`).
//
// The CLI shells out to the host `geblang` binary for execution.
// File watching uses fsnotify directly so the dev loop doesn't pay
// a Geblang startup cost per change.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		printUsage(os.Stdout)
		os.Exit(0)
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "doctor", "routes", "config", "migrate", "db", "search", "bans", "openapi", "worker":
		prepareAppCommand(args)
	case "dev":
		os.Setenv(cliVar, "1")
	}
	switch cmd {
	case "new":
		os.Exit(runNew(args))
	case "doctor":
		os.Exit(runDoctor(args))
	case "dev":
		os.Exit(runDev(args))
	case "build":
		os.Exit(runBuild(args))
	case "docker":
		os.Exit(runDocker(args))
	case "routes":
		os.Exit(runRoutes(args))
	case "generate", "gen":
		os.Exit(runGenerate(args))
	case "migrate":
		os.Exit(runMigrate(args))
	case "db":
		os.Exit(runDB(args))
	case "search":
		os.Exit(runSearch(args))
	case "bans":
		os.Exit(runBans(args))
	case "openapi":
		os.Exit(runOpenAPI(args))
	case "config":
		os.Exit(runConfig(args))
	case "worker":
		os.Exit(runWorker(args))
	case "secrets":
		os.Exit(runSecrets(args))
	case "version", "--version":
		fmt.Printf("gebweb %s\n", version)
		os.Exit(0)
	case "licenses":
		fmt.Fprint(os.Stdout, licenseText)
		os.Exit(0)
	case "help", "--help", "-h":
		os.Exit(runHelp(os.Stdout, args))
	default:
		fmt.Fprintf(os.Stderr, "gebweb: unknown command %q\n", cmd)
		printUsage(os.Stderr)
		os.Exit(2)
	}
}

// hasHelpFlag reports whether the argument list contains --help or
// -h anywhere. Used by every subcommand to short-circuit before any
// other parsing or file probing happens.
func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return false
}

// runHelp dispatches `gebweb help <command>` to the matching
// subcommand's help printer. Bare `gebweb help` prints the top-
// level usage.
func runHelp(w io.Writer, args []string) int {
	if len(args) == 0 {
		printUsage(w)
		return 0
	}
	switch args[0] {
	case "new":
		printNewHelp(w)
	case "doctor":
		printDoctorHelp(w)
	case "dev":
		printDevHelp(w)
	case "build":
		printBuildHelp(w)
	case "docker":
		printDockerHelp(w)
	case "routes":
		printRoutesHelp(w)
	case "generate", "gen":
		printGenerateHelp(w)
	case "generate-client", "client":
		printGenerateClientHelp(w)
	case "migrate":
		printMigrateHelp(w)
	case "db":
		printDBHelp(w)
	case "search":
		printSearchHelp(w)
	case "bans":
		printBansHelp(w)
	case "openapi":
		printOpenAPIHelp(w)
	case "config":
		printConfigHelp(w)
	case "worker":
		printWorkerHelp(w)
	case "secrets":
		printSecretsHelp(w)
	case "version":
		fmt.Fprintln(w, "usage: gebweb version")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Print the gebweb CLI version and exit.")
	default:
		fmt.Fprintf(os.Stderr, "gebweb help: unknown command %q\n", args[0])
		printUsage(os.Stderr)
		return 2
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "gebweb - the Gebweb framework CLI")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "usage: gebweb <command> [args...]")
	fmt.Fprintln(w, "       gebweb help [command]")
	fmt.Fprintln(w, "       gebweb <command> --help")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Scaffold a project:")
	fmt.Fprintln(w, "  new <name>                  Create a new Gebweb project at ./<name>/.")
	fmt.Fprintln(w, "  generate <kind> <Name>      Scaffold a controller, entity, job, mail,")
	fmt.Fprintln(w, "                              migration or other boilerplate, or an HTTP")
	fmt.Fprintln(w, "                              client from an OpenAPI 3.x spec.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run during development:")
	fmt.Fprintln(w, "  dev                         Rebuild and restart on source/config/asset changes.")
	fmt.Fprintln(w, "  doctor                      Check dependencies, setup, DI and registered routes.")
	fmt.Fprintln(w, "  routes                      List the registered routes (method + path +")
	fmt.Fprintln(w, "                              handler).")
	fmt.Fprintln(w, "  config [--env NAME]         Print the loaded configuration, secrets masked.")
	fmt.Fprintln(w, "  openapi [--out FILE]        Write the app's OpenAPI document.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Operate against the database and secrets:")
	fmt.Fprintln(w, "  migrate <up|down|status|create|diff>")
	fmt.Fprintln(w, "                              Apply / roll back / inspect SQL migrations,")
	fmt.Fprintln(w, "                              or write one from @Entity changes.")
	fmt.Fprintln(w, "  db seed                     Run the app's seeders.")
	fmt.Fprintln(w, "  search reindex [Entity]     Rebuild @Searchable full-text indexes.")
	fmt.Fprintln(w, "  bans <list|ban|unban>       Manage WAF and abuse-guard bans in a shared store.")
	fmt.Fprintln(w, "  secrets <init|set|get|list|rm|edit>")
	fmt.Fprintln(w, "                              Manage the encrypted secrets that")
	io.WriteString(w, "                              `%secret(...)%` markers in config/services.yaml\n")
	fmt.Fprintln(w, "                              resolve through.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Ship to production:")
	fmt.Fprintln(w, "  build                       Produce a single-binary release via")
	fmt.Fprintln(w, "                              `geblang build` (assets + templates embedded).")
	fmt.Fprintln(w, "  docker                      Generate a Dockerfile and compose.yaml.")
	fmt.Fprintln(w, "  worker                      Run the background-job + messaging worker.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Meta:")
	fmt.Fprintln(w, "  help [command]              Show help for a command (this page when bare).")
	fmt.Fprintln(w, "  version                     Print the gebweb CLI version.")
	fmt.Fprintln(w, "  licenses                    Print third-party attribution notices.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run `gebweb help <command>` or `gebweb <command> --help` for details.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Typical workflow:")
	fmt.Fprintln(w, "  gebweb new myapp && cd myapp")
	fmt.Fprintln(w, "  geblang install")
	fmt.Fprintln(w, "  gebweb migrate up")
	fmt.Fprintln(w, "  gebweb doctor")
	fmt.Fprintln(w, "  gebweb dev")
	fmt.Fprintln(w, "  gebweb generate controller User")
	fmt.Fprintln(w, "  gebweb migrate create add_users")
	fmt.Fprintln(w, "  gebweb migrate up")
	fmt.Fprintln(w, "  gebweb build --out app && ./app")
}

func printNewHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb new [<name>] [--type <type>] [--auth <scheme>] [--db <driver>]")
	fmt.Fprintln(w, "                  [--namespace <ns>] [--docker] [--port <port>] [--security <profile>]")
	fmt.Fprintln(w, "                  [--trusted-proxies none|private|<list>] [--ci|--no-ci]")
	fmt.Fprintln(w, "                  [--with <service>[=<variant>],...] [--yes]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Scaffold a new Gebweb project under ./<name>/. Run interactively,")
	fmt.Fprintln(w, "the command prompts for any option not given as a flag; pass --yes")
	fmt.Fprintln(w, "(or pipe stdin) to take defaults non-interactively.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --namespace <ns> Module namespace and package name; default derived from")
	fmt.Fprintln(w, "                   <name> (my-app -> my_app). Built-in module names are refused.")
	fmt.Fprintln(w, "  --type <type>    The kind of project; default app. See Project types.")
	fmt.Fprintln(w, "  --auth <scheme>  How callers authenticate; the schemes depend on the type")
	fmt.Fprintln(w, "                   and the first listed is the default. --with auth is")
	fmt.Fprintln(w, "                   --auth accounts on app and api.")
	fmt.Fprintln(w, "  --db <driver>    sqlite (default) | postgres | pgvector | mysql.")
	fmt.Fprintln(w, "  --docker         Also generate a Dockerfile and compose.yaml.")
	fmt.Fprintln(w, "  --port <port>    Port wired into main.gb, .env and Docker. Default 8080.")
	fmt.Fprintln(w, "  --security <p>   minimal | standard (default) | strict; see below.")
	fmt.Fprintln(w, "  --trusted-proxies <spec>")
	fmt.Fprintln(w, "                   Proxies whose X-Forwarded-* headers are trusted: none,")
	fmt.Fprintln(w, "                   private, or a comma list of IPs/CIDRs. Default none;")
	fmt.Fprintln(w, "                   private with --docker.")
	fmt.Fprintln(w, "  --ci, --no-ci    Generate a GitHub Actions workflow (default yes).")
	fmt.Fprintln(w, "  --with <list>    More services, comma-separated and repeatable; each adds")
	fmt.Fprintln(w, "                   its configuration, a sample module and a test. \"all\"")
	fmt.Fprintln(w, "                   picks every service with its default variant. Without")
	fmt.Fprintln(w, "                   --with, interactive mode offers them after the other")
	fmt.Fprintln(w, "                   questions.")
	fmt.Fprintln(w, "  --yes, -y        Accept defaults for unspecified options (no prompts).")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Project types (auth schemes in brackets):")
	fmt.Fprintln(w, "  app        server-rendered pages, templates and assets [none, accounts]")
	fmt.Fprintln(w, "  api        JSON API [none, accounts, apikey]")
	fmt.Fprintln(w, "  realtime   WebSocket and SSE rooms with a browser page [none, session, token]")
	fmt.Fprintln(w, "  mcp        MCP server over HTTP with gebweb.useMcp [apikey, jwt, oauth, none]")
	fmt.Fprintln(w, "  agent      LLM agent API with tools and streaming [none, accounts, apikey]")
	fmt.Fprintln(w, "  worker     jobs, scheduled tasks and message handlers, with health and")
	fmt.Fprintln(w, "             metrics on a private ops address [none, token]")
	fmt.Fprintln(w, "  mcp-stdio  a plain Geblang MCP server over stdio; takes only --namespace,")
	fmt.Fprintln(w, "             --docker and --ci")
	fmt.Fprintln(w, "  serve      a minimal app for `geblang serve`, which needs Geblang 1.54.0")
	fmt.Fprintln(w, "             or later; takes only --namespace, --docker and --ci")
	fmt.Fprintln(w, "Options that do not apply to a type are refused. worker takes no")
	fmt.Fprintln(w, "--security or --trusted-proxies, and its --with is limited to redis, jobs,")
	fmt.Fprintln(w, "scheduler, broker, logging and secrets; with none of jobs, scheduler or")
	fmt.Fprintln(w, "broker it selects jobs.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Created files (app and api; the other types say what they add in README.md):")
	fmt.Fprintln(w, "  geblang.yaml           package manifest (gebweb dependency, assets for app)")
	fmt.Fprintln(w, "  config/services.yaml   database, requestContext, security, health, the")
	fmt.Fprintln(w, "                         profile's cors, abuseGuard, rateLimit and waf")
	fmt.Fprintln(w, "                         sections and server.trustedProxies;")
	fmt.Fprintln(w, "                         app adds session, csrf, views and staticAssets;")
	fmt.Fprintln(w, "                         commented examples for more features")
	fmt.Fprintln(w, "  .env                   GEBWEB_PORT, DATABASE_URL (a URL such as")
	fmt.Fprintln(w, "                         sqlite:./app.db) and, for app, a random CSRF_SECRET")
	fmt.Fprintln(w, "  .env.test              the test DATABASE_URL, read when GEBWEB_ENV=test")
	fmt.Fprintln(w, "  src/main.gb            entry point: cli.checkArgs, then gebweb.cli(app.build(), ...)")
	fmt.Fprintln(w, "  src/app.gb             <ns>.app, build(opts): the app")
	fmt.Fprintln(w, "  src/domain/            <ns>.domain.widget: the entity and its input type")
	fmt.Fprintln(w, "  src/storage/           <ns>.storage.widget_repository")
	fmt.Fprintln(w, "  src/web/               the controller and an example @Middleware class")
	fmt.Fprintln(w, "  tests/app_test.gb      TestClient suite on an in-memory SQLite database")
	fmt.Fprintln(w, "  tests/support/test_app.gb  <ns>.tests.support.test_app: the shared test")
	fmt.Fprintln(w, "                         setup and a Visitor client for posts")
	fmt.Fprintln(w, "  migrations (widgets; for app sessions); for app a")
	fmt.Fprintln(w, "  template and a CSS/TS asset; Docker files with --docker;")
	fmt.Fprintln(w, "  .github/workflows/ci.yml unless --no-ci.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Services for --with (first variant is the default):")
	fmt.Fprintln(w, "  connections=a+b   named databases on the project's driver (reporting)")
	fmt.Fprintln(w, "  redis             cache, sessions, rate limits, bans, idempotency, locks")
	fmt.Fprintln(w, "  jobs              job queue and src/worker.gb")
	fmt.Fprintln(w, "  scheduler         scheduled tasks in the jobs worker; selects jobs")
	fmt.Fprintln(w, "  broker=rabbitmq|kafka|sqs|stomp   an events handle and @OnMessage handler")
	fmt.Fprintln(w, "  logging=FORMAT:SINK   text|json : stdout|file|syslog|cloudwatch|s3|database")
	fmt.Fprintln(w, "  mailer=log|smtp|ses   a contact endpoint and a mail template")
	fmt.Fprintln(w, "  storage=file|s3   an upload endpoint")
	fmt.Fprintln(w, "  llm=anthropic|openai|bedrock   a summary endpoint")
	fmt.Fprintln(w, "  secrets           config/services_prod.yaml reading secret() markers")
	fmt.Fprintln(w, "  metrics           Prometheus text at /metrics")
	fmt.Fprintln(w, "  i18n              messages/en.yaml and fr.yaml, a greeting endpoint")
	fmt.Fprintln(w, "  auth              accounts: sign-up and sign-in (app; selects mailer) or")
	fmt.Fprintln(w, "                    register, JWT token and /me (api)")
	fmt.Fprintln(w, "Tests switch services to in-memory stand-ins through")
	fmt.Fprintln(w, "config/services_test.yaml and .env.test; --docker adds the backing")
	fmt.Fprintln(w, "services to compose.yaml.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Security profiles (interactive mode asks about each item):")
	fmt.Fprintln(w, "  minimal    security headers only")
	fmt.Fprintln(w, "  standard   + abuse guard, WAF blocking (log in dev/test), rate limit 20/s,")
	fmt.Fprintln(w, "             CORS for api switched on by CORS_ENABLED")
	fmt.Fprintln(w, "  strict     + WAF blocking with bans, abuse guard threshold 2, both")
	fmt.Fprintln(w, "             banning into the connection blocklist, rate limit 10/s")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "After scaffolding:")
	fmt.Fprintln(w, "  cd <name>")
	fmt.Fprintln(w, "  geblang install       # fetch the framework package")
	fmt.Fprintln(w, "  gebweb migrate up     # create the tables")
	fmt.Fprintln(w, "  gebweb dev            # hot-reloading dev server")
	fmt.Fprintln(w, "  geblang test tests/   # run the starter test suite")
}

func printDevHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb dev [--entry <path>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run the entry script under a file watcher. The watcher walks")
	fmt.Fprintln(w, "the project, including new directories under src/, config/, templates/")
	fmt.Fprintln(w, "and assets/. It restarts on .gb or .yaml, .env, .html and asset changes.")
	fmt.Fprintln(w, "Repeated changes within a short window are coalesced into a")
	fmt.Fprintln(w, "single restart.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The entry script binds whatever address it serves on; the")
	fmt.Fprintln(w, "watcher itself does not impose a port. Press Ctrl+C to stop.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The app runs with GEBWEB_ENV=dev (API docs, development error")
	fmt.Fprintln(w, "pages, request log) unless GEBWEB_ENV is already set.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <path>    Entry file. Default: src/main.gb.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Notes:")
	fmt.Fprintln(w, "  - Assets are rebuilt before each restart; failed builds wait for a fix.")
	fmt.Fprintln(w, "  - Generated build/, dependency and VCS directories are excluded.")
	fmt.Fprintln(w, "  - App arguments such as --port 9000 are forwarded to the entry point.")
	fmt.Fprintln(w, "  - For production, prefer `gebweb build` over running `gebweb dev`")
	fmt.Fprintln(w, "    behind a process manager; the dev loop is optimised for fast")
	fmt.Fprintln(w, "    iteration, not durability.")
}

func printBuildHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb build [--entry <path>] [--out <path>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Produce a single-binary release of the project. Bundles the")
	fmt.Fprintln(w, "entry script and every reachable module (project source plus")
	fmt.Fprintln(w, "stdlib + dependency packages) into a self-contained executable")
	fmt.Fprintln(w, "that does not need geblang or any runtime files at deploy time.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Assets and templates are processed and embedded too. With an")
	fmt.Fprintln(w, "`assets:` block in geblang.yaml, entry points are bundled and")
	fmt.Fprintln(w, "minified (JS/TS/JSX via esbuild, SASS via dart-sass, CSS via")
	fmt.Fprintln(w, "esbuild); HTML templates are minified; and the compiled output,")
	fmt.Fprintln(w, "templates/, public/ and config/ are embedded so the binary is")
	fmt.Fprintln(w, "self-contained. The app reads them via sys.bundleDir(). A")
	fmt.Fprintln(w, "working-directory config/ file still wins over its embedded")
	fmt.Fprintln(w, "copy; the legacy secrets vault and every key file under")
	fmt.Fprintln(w, "config/secrets/ are never embedded (config/secrets/<env>/*.enc")
	fmt.Fprintln(w, "files are). Warns on stderr, naming file and key but never the")
	fmt.Fprintln(w, "value, when config/ holds a literal value under a secret-like key")
	fmt.Fprintln(w, "or a key, certificate or .env file.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <path>    Entry file. Default: src/main.gb.")
	fmt.Fprintln(w, "  --out <path>      Output binary path. Default: build/app.")
	fmt.Fprintln(w, "  --geblang <path>  geblang binary used to compile the bundle.")
	fmt.Fprintln(w, "                    Default: GEBLANG_BIN, else geblang on PATH.")
	fmt.Fprintln(w, "  --no-minify       Skip minification (assets and templates).")
	fmt.Fprintln(w, "  --no-sass         Skip SASS compilation when dart-sass is absent.")
	fmt.Fprintln(w, "  --no-swagger      Skip embedding the SwaggerUI assets.")
	fmt.Fprintln(w, "  --docker          Also generate a Dockerfile and compose.yaml.")
	fmt.Fprintln(w, "  --db <driver>     DB service for --docker: sqlite (default) |")
	fmt.Fprintln(w, "                    postgres | pgvector | mysql.")
	fmt.Fprintln(w, "  --port <port>     Port for --docker. Default 8080.")
	fmt.Fprintln(w, "  --force           Overwrite existing Docker files (with --docker).")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  gebweb build                            # build/app")
	fmt.Fprintln(w, "  gebweb build --out ./dist/myapp")
	fmt.Fprintln(w, "  gebweb build --entry src/cmd/api.gb --out api")
	fmt.Fprintln(w, "  gebweb build --no-minify                # faster, readable output")
}

func printRoutesHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb routes [--entry <path>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Print the project's registered routes (method, path, controller,")
	fmt.Fprintln(w, "handler) without starting the HTTP server.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "How it works: the command runs the entry script with the env var")
	fmt.Fprintln(w, "GEBWEB_PRINT_ROUTES=1 set. gebweb.cli() and gebweb.serve() honour it:")
	fmt.Fprintln(w, "it prints the route table and exits before binding the port, so this")
	fmt.Fprintln(w, "works for any app that calls either, with no app-side change.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Apps that call neither can list routes themselves via")
	fmt.Fprintln(w, "gebweb.routes(app) and gebweb.formatRouteTable(...).")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <path>    Entry file. Default: src/main.gb.")
}

func printGenerateHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb generate <kind> <Name>")
	fmt.Fprintln(w, "       gebweb generate client <spec-path> <Name>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Scaffold boilerplate by concern (plus templates/ or migrations/ where")
	fmt.Fprintln(w, "noted). <Name> must be PascalCase; file names use its snake_case form.")
	fmt.Fprintln(w, "When geblang.yaml's name is a namespace such as acme, OrderLine's")
	fmt.Fprintln(w, "controller goes to src/web/order_line_controller.gb as module")
	fmt.Fprintln(w, "acme.web.order_line_controller and tests go to tests/; otherwise every")
	fmt.Fprintln(w, "file is flat in src/ with a short module name. Existing files are never")
	fmt.Fprintln(w, "overwritten: the command writes nothing if any target exists.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Kinds:")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  controller <Name>")
	fmt.Fprintln(w, "      src/web/<name>_controller.gb: an exported <Name>Controller with")
	fmt.Fprintln(w, "      @Get(\"/<names>\") list and @Get(\"/<names>/{id}\") get stubs.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  form <Name>")
	fmt.Fprintln(w, "      src/web/<name>_form.gb, templates/<name>_form.html and")
	fmt.Fprintln(w, "      tests/<name>_form_test.gb: an input class, a controller that shows and")
	fmt.Fprintln(w, "      accepts its form at /<name>, the page and a TestClient test.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  test <Name>")
	fmt.Fprintln(w, "      tests/<name>_controller_test.gb: a TestClient test for the")
	fmt.Fprintln(w, "      <Name>Controller that `generate controller <Name>` writes.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  dto <Name>")
	fmt.Fprintln(w, "      src/domain/<name>_dto.gb: a class with example typed fields you replace.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  entity <Name>")
	fmt.Fprintln(w, "      src/domain/<name>.gb: an @Entity(\"<names>\") class with an @Id and a")
	fmt.Fprintln(w, "      name field, and the CREATE TABLE statement it expects in a comment.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  repository <Name>")
	fmt.Fprintln(w, "      src/storage/<name>_repository.gb: an @Entity class and a")
	fmt.Fprintln(w, "      <Name>Repository extending gebweb.SqlRepository.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  factory <Name>")
	fmt.Fprintln(w, "      src/storage/<name>_factory.gb: a <Name>Factory extending")
	fmt.Fprintln(w, "      gebweb.Factory for the entity that `generate entity <Name>` writes.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  seeder <Name>")
	fmt.Fprintln(w, "      src/storage/<name>_seeder.gb: a <Name>Seeder extending gebweb.Seeder,")
	fmt.Fprintln(w, "      run by `gebweb db seed`.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  migration <Name>")
	fmt.Fprintln(w, "      migrations/<timestamp>_<name>.sql: the same up/down file as")
	fmt.Fprintln(w, "      `gebweb migrate create <name>`.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  resource <Name>")
	fmt.Fprintln(w, "      src/web/<name>.gb and tests/<name>_test.gb: an @ApiResource class")
	fmt.Fprintln(w, "      with an in-memory repository, plus a TestClient test. The framework")
	fmt.Fprintln(w, "      generates LIST / GET / POST / PUT / PATCH / DELETE handlers.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  job <Name>")
	fmt.Fprintln(w, "      src/background/<name>_job.gb: a @Tag(\"job.handler\") <Name>Job with a")
	fmt.Fprintln(w, "      @Job(\"<name>\") handler.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  listener <Name>")
	fmt.Fprintln(w, "      src/background/<name>_listener.gb: a @Tag(\"event.subscriber\")")
	fmt.Fprintln(w, "      <Name>Listener with an @On handler; InvoicePaid listens for \"invoice.paid\".")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  scheduled <Name>")
	fmt.Fprintln(w, "      src/background/<name>_task.gb: a @Tag(\"scheduled\") <Name>Task with an")
	fmt.Fprintln(w, "      hourly @Scheduled method whose id is \"<name>\".")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  message <Name>")
	fmt.Fprintln(w, "      src/background/<name>_message_handler.gb: a @Tag(\"message.handler\")")
	fmt.Fprintln(w, "      <Name>MessageHandler with an @OnMessage(\"<name>\") handler.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  middleware <Name>")
	fmt.Fprintln(w, "      src/web/<name>_middleware.gb: a @Middleware class handling the")
	fmt.Fprintln(w, "      request and the response; discovery registers it once imported.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  plugin <Name>")
	fmt.Fprintln(w, "      src/web/<name>_plugin.gb: a <Name>Plugin extending gebweb.Plugin.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  mail <Name>")
	fmt.Fprintln(w, "      src/background/<name>_mail.gb and templates/emails/<name>.html: a")
	fmt.Fprintln(w, "      <Name>Mail extending gebweb.Mailable and the template it renders.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  client <spec-path> <Name>")
	fmt.Fprintln(w, "      Generate a Geblang HTTP client from an OpenAPI 3.x spec.")
	fmt.Fprintln(w, "      Run `gebweb help generate-client` for the full reference.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  gebweb generate controller User")
	fmt.Fprintln(w, "  gebweb generate form Contact")
	fmt.Fprintln(w, "  gebweb generate test User")
	fmt.Fprintln(w, "  gebweb generate entity OrderLine")
	fmt.Fprintln(w, "  gebweb generate job SendInvoice")
	fmt.Fprintln(w, "  gebweb generate mail Welcome")
	fmt.Fprintln(w, "  gebweb generate client ./openapi.yaml Stripe")
}

func printGenerateClientHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb generate client <spec-path> <Name>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Generate a Geblang HTTP client class from an OpenAPI 3.x spec.")
	fmt.Fprintln(w, "The output is plain Geblang you can read, edit, and re-generate.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Arguments:")
	fmt.Fprintln(w, "  <spec-path>   Path to the OpenAPI document. YAML or JSON accepted")
	fmt.Fprintln(w, "                (JSON is parsed via the YAML parser, which supports")
	fmt.Fprintln(w, "                JSON as a subset). Local file only; URLs not fetched.")
	fmt.Fprintln(w, "  <Name>        PascalCase prefix for the generated class. Letters")
	fmt.Fprintln(w, "                and digits only.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Output:")
	fmt.Fprintln(w, "  src/<name>_client.gb        (lowercase first letter of <Name>)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The command refuses to overwrite an existing file; remove it first")
	fmt.Fprintln(w, "or regenerate to a different <Name>.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "What gets generated:")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  DTOs")
	fmt.Fprintln(w, "    One Geblang class per object-shaped schema. Properties")
	fmt.Fprintln(w, "    use Geblang typed fields (`string`, `int`, `bool`, `?T` for")
	fmt.Fprintln(w, "    nullable, `list<T>` for arrays, nested class refs for object")
	fmt.Fprintln(w, "    schemas). References and single-reference allOf are followed;")
	fmt.Fprintln(w, "    oneOf, anyOf and other unsupported shapes fall back to `any`.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  Operations")
	fmt.Fprintln(w, "    One method per OpenAPI operation. Method name is the")
	fmt.Fprintln(w, "    `operationId` when set, otherwise built from the HTTP method")
	fmt.Fprintln(w, "    and path. Path / query / header parameters become")
	fmt.Fprintln(w, "    typed method arguments. Request bodies bind to the matching")
	fmt.Fprintln(w, "    DTO class. The return type is taken from the 2xx response")
	fmt.Fprintln(w, "    schema; non-2xx responses throw `RuntimeError`.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  Authentication")
	fmt.Fprintln(w, "    The constructor takes a base URL and an optional auth dict:")
	fmt.Fprintln(w, "      PetstoreClient(string baseUrl, dict<string, any> auth = {})")
	fmt.Fprintln(w, "    Auth keys depend on `components.securitySchemes`:")
	fmt.Fprintln(w, "      bearer:  {\"bearerToken\": \"<jwt>\"}     -> Authorization: Bearer <jwt>")
	fmt.Fprintln(w, "      basic:   basicUser + basicPassword -> Authorization: Basic")
	fmt.Fprintln(w, "      apiKey:  {\"apiKey\":  \"<key>\"}     -> header / query / cookie")
	fmt.Fprintln(w, "                                            named by the spec")
	fmt.Fprintln(w, "    Supplied credentials use shared request helpers; selection is")
	fmt.Fprintln(w, "    not made per operation. OAuth2 / OIDC use a supplied bearer")
	fmt.Fprintln(w, "    token; acquiring and refreshing it is the caller's responsibility.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  Server URL")
	fmt.Fprintln(w, "    Supply the base URL explicitly as the first constructor argument.")
	fmt.Fprintln(w, "    The servers entry in the spec is informational in generated docs.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  gebweb generate client ./openapi.yaml Stripe")
	fmt.Fprintln(w, "  gebweb generate client ./vendor/petstore.json Petstore")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Using the generated client:")
	fmt.Fprintln(w, "  import stripe_client as sc;")
	fmt.Fprintln(w, `  let client = sc.StripeClient("https://api.stripe.com", {`)
	fmt.Fprintln(w, `      "bearerToken": "sk_live_..."});`)
	fmt.Fprintln(w, "  /* Methods and DTO fields depend on the spec; inspect the output. */")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Notes:")
	fmt.Fprintln(w, "  - The generated file is marked with a `do not edit` banner. If")
	fmt.Fprintln(w, "    you need to customise behaviour, edit the spec or post-process")
	fmt.Fprintln(w, "    the output rather than hand-patching it.")
	fmt.Fprintln(w, "  - The generator never opens a network connection; pass a local")
	fmt.Fprintln(w, "    file path or pipe the spec to disk first.")
}

func printMigrateHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb migrate <subcommand> [args]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run versioned SQL migrations against the application's database,")
	fmt.Fprintln(w, "found the way the app finds it: DATABASE_URL, then the database")
	fmt.Fprintln(w, "section of config/services.yaml. Supports sqlite, postgres and")
	fmt.Fprintln(w, "mysql; the driver is selected from the URL scheme.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Migration files live under ./migrations/ and use a delimiter")
	fmt.Fprintln(w, "convention to separate the up and down SQL:")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "    -- +gebweb up")
	fmt.Fprintln(w, "    CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL);")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "    -- +gebweb down")
	fmt.Fprintln(w, "    DROP TABLE users;")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Applied versions are tracked in a `gebweb_schema_migrations` table")
	fmt.Fprintln(w, "the runner creates automatically.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  create <name>             Scaffold a new timestamped migration")
	fmt.Fprintln(w, "                            file under ./migrations/. The file name")
	fmt.Fprintln(w, "                            is `<timestamp>_<name>.sql`.")
	fmt.Fprintln(w, "  create <name> --auth-flows")
	fmt.Fprintln(w, "                            Write the tables gebweb.authFlows uses")
	fmt.Fprintln(w, "                            instead of an empty template.")
	fmt.Fprintln(w, "  up [--target <version>]   Apply every pending migration in order.")
	fmt.Fprintln(w, "                            With --target, stops after the named")
	fmt.Fprintln(w, "                            version (inclusive).")
	fmt.Fprintln(w, "  down [--steps <n>]        Roll back the most recent migration. With")
	fmt.Fprintln(w, "                            --steps, rolls back the last n migrations")
	fmt.Fprintln(w, "                            (default 1).")
	fmt.Fprintln(w, "  status                    List applied versions, then pending ones.")
	fmt.Fprintln(w, "  diff [--name <name>] [--entry <file>] [--ignore-table <glob>]")
	fmt.Fprintln(w, "                            Compare the app's @Entity classes with the")
	fmt.Fprintln(w, "                            live schema and write a new migration that")
	fmt.Fprintln(w, "                            creates missing tables and columns. Drops,")
	fmt.Fprintln(w, "                            type and nullability changes are written")
	fmt.Fprintln(w, "                            commented out for review. Never applies it;")
	fmt.Fprintln(w, "                            prints \"no changes\" when the schema matches.")
	fmt.Fprintln(w, "                            Entities are read by running the entry")
	fmt.Fprintln(w, "                            (default src/main.gb) up to gebweb.cli or")
	fmt.Fprintln(w, "                            gebweb.serve. Tables named gebweb_* and")
	fmt.Fprintln(w, "                            geblang_* are never proposed for dropping.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options (up, down, status, diff):")
	fmt.Fprintln(w, "  --connection NAME         Use the connection NAME declared under")
	fmt.Fprintln(w, "                            database.connections instead of the default.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Configuration:")
	fmt.Fprintln(w, "  config/services.yaml      The database section is read, with its")
	fmt.Fprintln(w, "                            imports and the services_<GEBWEB_ENV>.yaml")
	fmt.Fprintln(w, "                            overlay; env(...) markers resolve as in the")
	fmt.Fprintln(w, "                            app. secret() and parameter markers are not")
	fmt.Fprintln(w, "                            available here: use an environment variable.")
	fmt.Fprintln(w, "                            Pool and SQLite keys apply like URL options.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Environment (process, then .env.local or .env.test, then .env):")
	fmt.Fprintln(w, "  DATABASE_URL    The default connection; wins over the database")
	fmt.Fprintln(w, "                  section's url. Examples:")
	fmt.Fprintln(w, "                    sqlite:./app.db")
	fmt.Fprintln(w, "                    sqlite::memory:")
	fmt.Fprintln(w, "                    postgres://user:pass@localhost/db")
	fmt.Fprintln(w, "                    mysql://user:pass@localhost/db")
	fmt.Fprintln(w, "                  Same URL rules as db.connect(url): sqlite:PATH,")
	fmt.Fprintln(w, "                  sqlite:///ABS, postgres(ql)://, mysql://. SQLite")
	fmt.Fprintln(w, "                  options in the query (foreignKeys, wal, ...) are")
	fmt.Fprintln(w, "                  applied; pool options are validated but not applied;")
	fmt.Fprintln(w, "                  other sqlite parameters are rejected.")
	fmt.Fprintln(w, "  DATABASE_<NAME>_URL")
	fmt.Fprintln(w, "                  The URL of a named connection (NAME upper-cased,")
	fmt.Fprintln(w, "                  - and . as _); wins over its configured url.")
	fmt.Fprintln(w, "  DB_DRIVER       sqlite, postgres (or postgresql) or mysql when the URL")
	fmt.Fprintln(w, "                  is a raw driver connection string.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  gebweb migrate create add_users")
	fmt.Fprintln(w, "  gebweb migrate up")
	fmt.Fprintln(w, "  gebweb migrate up --target 20260101_120000")
	fmt.Fprintln(w, "  gebweb migrate down")
	fmt.Fprintln(w, "  gebweb migrate status")
	fmt.Fprintln(w, "  gebweb migrate up --connection reporting")
	fmt.Fprintln(w, "  gebweb migrate diff --name add_orders")
}

func printWorkerHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb worker [options]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run the project's background-job and messaging worker process.")
	fmt.Fprintln(w, "Module entry: gebweb worker --entry app.worker [--once|--max-jobs N]")
	fmt.Fprintln(w, "Export main(args) and return gebweb.workerCli(app, args).")
	fmt.Fprintln(w, "Module operators: stats --format json; dlq list|retry|purge.")
	fmt.Fprintln(w, "File entries below retain the legacy environment bootstrap.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "How it works: the command sets GEBWEB_RUN=worker and shells out")
	fmt.Fprintln(w, "to `geblang <entry>`. main.gb should branch on the env var and")
	fmt.Fprintln(w, "call `gebweb.runWorker(app)` and / or `gebweb.runMessageWorker(app)`")
	fmt.Fprintln(w, "instead of `gebweb.serve(...)`:")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "    if (sys.getenv(\"GEBWEB_RUN\") == \"worker\") {")
	fmt.Fprintln(w, "        gebweb.runWorker(app);            # @Job handlers")
	fmt.Fprintln(w, "        gebweb.runMessageWorker(app);     # @OnMessage handlers")
	fmt.Fprintln(w, "    } else {")
	fmt.Fprintln(w, "        gebweb.serve(app, \"0.0.0.0:8080\");")
	fmt.Fprintln(w, "    }")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run multiple worker processes in parallel: job-row claims are")
	fmt.Fprintln(w, "atomic and broker consumers fan out at the broker level.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Filtering: the flags below let a single server drain a subset")
	fmt.Fprintln(w, "of work, so different machines can specialise (e.g. one server")
	fmt.Fprintln(w, "processes email-send jobs, another processes image-resize jobs).")
	fmt.Fprintln(w, "A module entry receives the flags as arguments and passes them to")
	fmt.Fprintln(w, "workerCli. A file entry gets env vars instead: the job and message")
	fmt.Fprintln(w, "loops honour GEBWEB_WORKER_JOBS and GEBWEB_WORKER_HANDLES, but")
	fmt.Fprintln(w, "main.gb must read GEBWEB_WORKER_KIND itself to choose a loop.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <module|path> Module bootstrap or file. Default: src/main.gb.")
	fmt.Fprintln(w, "  --job <name>        Process only @Job(\"<name>\") handlers.")
	fmt.Fprintln(w, "                      Repeatable; jobs not in the list are skipped.")
	fmt.Fprintln(w, "  --handle <name>     Process only the @OnMessage(\"<name>\")")
	fmt.Fprintln(w, "                      handlers tied to this broker handle. Repeatable.")
	fmt.Fprintln(w, "  --jobs-only         Skip the messaging consumer entirely.")
	fmt.Fprintln(w, "                      Combine with --job to pin one server to a job pool.")
	fmt.Fprintln(w, "  --messaging-only    Skip the background-job loop entirely.")
	fmt.Fprintln(w, "                      Combine with --handle to pin one server to a")
	fmt.Fprintln(w, "                      broker handle.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  dlq <list|retry|purge>   Inspect and recover failed jobs via")
	fmt.Fprintln(w, "                           the migrate database. See `gebweb worker dlq --help`.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  gebweb worker")
	fmt.Fprintln(w, "      Start src/main.gb with GEBWEB_RUN=worker; it picks the loops.")
	fmt.Fprintln(w, "  gebweb worker --job email --job sms")
	fmt.Fprintln(w, "      Run only the `email` and `sms` background jobs.")
	fmt.Fprintln(w, "  gebweb worker --messaging-only --handle orders")
	fmt.Fprintln(w, "      Consume only the `orders` broker handle; skip jobs.")
	fmt.Fprintln(w, "  gebweb worker --jobs-only --job image-resize")
	fmt.Fprintln(w, "      Run only the `image-resize` job; skip messaging.")
}

// runDev watches src/ (recursively) and restarts the app on
// every change. Coalesces rapid bursts (e.g. editor saves) via a
// 200 ms debounce.
func runDev(args []string) int {
	helpArgs := args
	for i, arg := range args {
		if arg == "--" {
			helpArgs = args[:i]
			break
		}
	}
	if hasHelpFlag(helpArgs) {
		printDevHelp(os.Stdout)
		return 0
	}
	if !fileExists("geblang.yaml") {
		fmt.Fprintln(os.Stderr, "gebweb dev: no geblang.yaml in current directory")
		return 1
	}
	entry := "src/main.gb"
	var applicationArgs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--entry" {
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "gebweb dev: --entry needs a path")
				return 2
			}
			i++
			entry = args[i]
		} else if args[i] == "--" {
			applicationArgs = append(applicationArgs, args[i+1:]...)
			break
		} else {
			applicationArgs = append(applicationArgs, args[i])
		}
	}
	if !fileExists(entry) {
		fmt.Fprintf(os.Stderr, "gebweb dev: entry file %q not found\n", entry)
		return 1
	}
	var assetOutput string
	if cfg, err := readAssetsConfig("geblang.yaml"); err == nil && cfg != nil {
		assetOutput = cfg.OutDir
	}
	watcher, changes, err := watchDevProject(".", assetOutput)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb dev: watch: %v\n", err)
		return 1
	}
	defer watcher.Close()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	childEnv := devChildEnv(os.Environ())
	fmt.Printf("gebweb dev: starting %s (watching source, configuration, templates and assets, %s)\n", entry, envEntry(childEnv, "GEBWEB_ENV"))
	waitForChange := func() bool {
		select {
		case <-signals:
			return false
		case _, ok := <-changes:
			return ok
		}
	}
	for {
		cfg, buildErr := readAssetsConfig("geblang.yaml")
		if buildErr == nil && cfg != nil {
			buildErr = compileEntryPoints(cfg, assetBuildOptions{minify: false})
		}
		if buildErr != nil {
			fmt.Fprintf(os.Stderr, "gebweb dev: asset build failed: %v; fix the file to retry\n", buildErr)
			if !waitForChange() {
				return 0
			}
			continue
		}
		cmd := exec.Command("geblang", append([]string{entry}, applicationArgs...)...)
		cmd.Env, cmd.Stdout, cmd.Stderr, cmd.Stdin = childEnv, os.Stdout, os.Stderr, os.Stdin
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "gebweb dev: start: %v\n", err)
			return 1
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		stop := func() {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(12 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		}
		select {
		case <-signals:
			stop()
			return 0
		case _, ok := <-changes:
			stop()
			if !ok {
				return 0
			}
			fmt.Fprintln(os.Stderr, "gebweb dev: change detected, rebuilding assets and restarting")
		case err := <-done:
			if err != nil {
				fmt.Fprintf(os.Stderr, "gebweb dev: child exited: %v; waiting for a file change\n", err)
			} else {
				fmt.Fprintln(os.Stderr, "gebweb dev: child exited; waiting for a file change")
			}
			if !waitForChange() {
				return 0
			}
		}
	}
}

// devChildEnv defaults GEBWEB_ENV to dev; a blank value counts as unset, as gebweb's config reads it.
func devChildEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && name == "GEBWEB_ENV" {
			if strings.TrimSpace(value) != "" {
				return environ
			}
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GEBWEB_ENV=dev")
}

func envEntry(environ []string, name string) string {
	for _, kv := range environ {
		if strings.HasPrefix(kv, name+"=") {
			return kv
		}
	}
	return name + "="
}

// runBuild shells out to `geblang build` for the actual bundling.
func runBuild(args []string) int {
	if hasHelpFlag(args) {
		printBuildHelp(os.Stdout)
		return 0
	}
	if !fileExists("geblang.yaml") {
		fmt.Fprintln(os.Stderr, "gebweb build: no geblang.yaml in current directory")
		return 1
	}
	entry := "src/main.gb"
	out := "build/app"
	opts := assetBuildOptions{minify: true}
	noSwagger := false
	withDocker := false
	dockerOpts := dockerOptions{db: "sqlite", port: 8080}
	// --geblang / GEBLANG_BIN pin the exact geblang used to compile the bundle, instead of trusting PATH.
	geblangBin := "geblang"
	if env := os.Getenv("GEBLANG_BIN"); env != "" {
		geblangBin = env
	}
	for i, a := range args {
		if a == "--geblang" && i+1 < len(args) {
			geblangBin = args[i+1]
		}
		if a == "--entry" && i+1 < len(args) {
			entry = args[i+1]
		}
		if a == "--out" && i+1 < len(args) {
			out = args[i+1]
		}
		if a == "--no-minify" {
			opts.minify = false
		}
		if a == "--no-sass" {
			opts.noSass = true
		}
		if a == "--no-swagger" {
			noSwagger = true
		}
		if a == "--docker" {
			withDocker = true
		}
		if a == "--db" && i+1 < len(args) {
			dockerOpts.db = args[i+1]
		}
		if a == "--port" && i+1 < len(args) {
			p, err := strconv.Atoi(args[i+1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "gebweb build: invalid --port %q\n", args[i+1])
				return 2
			}
			dockerOpts.port = p
		}
		if a == "--force" {
			dockerOpts.force = true
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}

	conflicts, err := manifestSecretsConflicts("geblang.yaml")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	if len(conflicts) > 0 {
		for _, conflict := range conflicts {
			fmt.Fprintf(os.Stderr, "gebweb build: geblang.yaml %s\n", conflict)
		}
		fmt.Fprintln(os.Stderr, "gebweb build: refusing to embed secrets keys or the vault; list the specific files or subfolders the app needs under resources: instead (gebweb build embeds config/ without its secrets files by itself)")
		return 1
	}

	cfg, err := readAssetsConfig("geblang.yaml")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	resources, err := buildAssets(cfg, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	configResource, skipped, err := stageConfig(filepath.Join(stageDir, configDir))
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	embedded, err := resourceSecretsConflicts(resources)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	if len(embedded) > 0 {
		for _, conflict := range embedded {
			fmt.Fprintf(os.Stderr, "gebweb build: %s\n", conflict)
		}
		fmt.Fprintln(os.Stderr, "gebweb build: refusing to embed secrets keys or the vault; remove the link or file that points at them")
		return 1
	}
	if configResource != "" {
		resources = append(resources, configResource)
	}
	for _, file := range skipped {
		fmt.Printf("gebweb build: %s is not embedded; secrets files stay on the deploy host\n", file)
	}
	if configResource != "" {
		staged, err := stagedConfigFiles(filepath.Join(stageDir, configDir))
		if err != nil {
			fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
			return 1
		}
		warnings, err := buildSecretWarnings(staged)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
			return 1
		}
		for _, warning := range warnings {
			fmt.Fprintf(os.Stderr, "gebweb build: warning: %s\n", warning)
		}
	}
	if !noSwagger {
		swaggerDir, err := vendorSwaggerUI(httpDownload)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
			return 1
		}
		resources = append(resources, swaggerDir+"="+swaggerBundleDir)
	}

	buildArgs := []string{"build", "--entry", entryModuleName(entry), "--out", out}
	for _, r := range resources {
		buildArgs = append(buildArgs, "--resource", r)
	}
	buildArgs = append(buildArgs, ".")
	cmd := exec.Command(geblangBin, buildArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
		return 1
	}
	fmt.Printf("built %s\n", out)

	if withDocker {
		dockerOpts.binary = out
		if err := generateDocker(dockerOpts); err != nil {
			fmt.Fprintf(os.Stderr, "gebweb build: %v\n", err)
			return 1
		}
	}
	return 0
}

// entryModuleName converts an entry file path (e.g. "src/main.gb") to the
// canonical module name geblang build expects ("main"). A bare module name is
// returned unchanged.
func entryModuleName(entry string) string {
	e := filepath.ToSlash(entry)
	e = strings.TrimPrefix(e, "./")
	e = strings.TrimPrefix(e, "src/")
	e = strings.TrimSuffix(e, ".gb")
	return strings.ReplaceAll(e, "/", ".")
}

// runRoutes runs the app with GEBWEB_PRINT_ROUTES=1; gebweb.serve honours it (no app-side cooperation).
func runRoutes(args []string) int {
	if hasHelpFlag(args) {
		printRoutesHelp(os.Stdout)
		return 0
	}
	if !fileExists("geblang.yaml") {
		fmt.Fprintln(os.Stderr, "gebweb routes: no geblang.yaml in current directory")
		return 1
	}
	entry := "src/main.gb"
	for i, a := range args {
		if a == "--entry" && i+1 < len(args) {
			entry = args[i+1]
		}
	}
	cmd := exec.Command("geblang", entry)
	cmd.Env = append(os.Environ(), "GEBWEB_PRINT_ROUTES=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return appFailure("gebweb routes", err)
	}
	return 0
}

// runWorker executes the project entry script with GEBWEB_RUN=worker
// in the environment. The user's main.gb is expected to branch on
// that env var and call gebweb.runWorker(app) /
// gebweb.runMessageWorker(app).
//
// Filtering flags translate into env vars the Geblang-side facade
// consumes when building runWorker / runMessageWorker options:
//
//   - --job <name>     -> appended to GEBWEB_WORKER_JOBS (comma list)
//   - --handle <name>  -> appended to GEBWEB_WORKER_HANDLES (comma list)
//   - --jobs-only      -> GEBWEB_WORKER_KIND=jobs
//   - --messaging-only -> GEBWEB_WORKER_KIND=messaging
//
// Different worker processes can specialise on different work pools
// by combining these flags, e.g. one server runs `gebweb worker
// --jobs-only --job email --job sms` and another runs `gebweb worker
// --messaging-only --handle orders`.
func runWorker(args []string) int {
	moduleArgs, moduleMode, err := workerModuleArguments(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if moduleMode {
		cmd := exec.Command("geblang", moduleArgs...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return runChildWithGracefulSignals(cmd, 35*time.Second)
	}
	if len(args) > 0 && args[0] == "dlq" {
		return runDlq(args[1:])
	}
	if hasHelpFlag(args) {
		printWorkerHelp(os.Stdout)
		return 0
	}
	if !fileExists("geblang.yaml") {
		fmt.Fprintln(os.Stderr, "gebweb worker: no geblang.yaml in current directory")
		return 1
	}
	entry := "src/main.gb"
	var jobs, handles []string
	kind := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--entry":
			if i+1 < len(args) {
				entry = args[i+1]
				i++
			}
		case "--job":
			if i+1 < len(args) {
				jobs = append(jobs, args[i+1])
				i++
			}
		case "--handle":
			if i+1 < len(args) {
				handles = append(handles, args[i+1])
				i++
			}
		case "--jobs-only":
			kind = "jobs"
		case "--messaging-only":
			kind = "messaging"
		default:
			fmt.Fprintf(os.Stderr, "gebweb worker: unknown flag %q\n", a)
			printWorkerHelp(os.Stderr)
			return 2
		}
	}
	env := append(os.Environ(), "GEBWEB_RUN=worker")
	if kind != "" {
		env = append(env, "GEBWEB_WORKER_KIND="+kind)
	}
	if len(jobs) > 0 {
		env = append(env, "GEBWEB_WORKER_JOBS="+strings.Join(jobs, ","))
	}
	if len(handles) > 0 {
		env = append(env, "GEBWEB_WORKER_HANDLES="+strings.Join(handles, ","))
	}
	cmd := exec.Command("geblang", entry)
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	// Forward termination signals so the worker drains in-flight jobs before exit.
	return runChildWithGracefulSignals(cmd, 30*time.Second)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
