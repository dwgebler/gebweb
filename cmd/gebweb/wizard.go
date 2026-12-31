package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// newOptions captures the `gebweb new` wizard choices.
type newOptions struct {
	name      string
	namespace string
	typ       string // a projectTypes name
	auth      string // one of the type's auths
	db        string // sqlite | postgres | pgvector | mysql
	docker    bool
	port      int
	security  securityOptions
	proxies   []string
	ci        bool
	services  services
}

// securityOptions is the profile plus the items it turns on, each adjustable when prompting.
type securityOptions struct {
	profile    string // minimal | standard | strict
	abuseGuard bool
	waf        bool
	rateLimit  bool
	cors       bool
}

var securityProfiles = []string{"minimal", "standard", "strict"}

func securityProfile(profile, typ string) securityOptions {
	on := profile != "minimal"
	return securityOptions{profile: profile, abuseGuard: on, waf: on, rateLimit: on, cors: on && corsTypes[typ]}
}

// corsTypes are the JSON APIs a browser on another origin may call.
var corsTypes = map[string]bool{"api": true, "agent": true}

func runNew(args []string) int {
	if hasHelpFlag(args) {
		printNewHelp(os.Stdout)
		return 0
	}

	opts := newOptions{typ: "app", db: "sqlite", port: 8080, security: securityOptions{profile: "standard"}, ci: true, services: services{}}
	proxySpec := ""
	set := map[string]bool{}
	yes := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--type" && i+1 < len(args):
			i++
			opts.typ = args[i]
			set["type"] = true
		case a == "--auth" && i+1 < len(args):
			i++
			opts.auth = args[i]
			set["auth"] = true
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
		case a == "--security" && i+1 < len(args):
			i++
			opts.security.profile = args[i]
			set["security"] = true
		case a == "--namespace" && i+1 < len(args):
			i++
			opts.namespace = args[i]
			set["namespace"] = true
		case a == "--trusted-proxies" && i+1 < len(args):
			i++
			proxySpec = args[i]
			set["proxies"] = true
		case a == "--with" && i+1 < len(args):
			i++
			if err := parseWith(args[i], opts.services); err != nil {
				fmt.Fprintf(os.Stderr, "gebweb new: --with: %v\n", err)
				return 2
			}
			set["with"] = true
		case a == "--ci":
			opts.ci = true
			set["ci"] = true
		case a == "--no-ci":
			opts.ci = false
			set["ci"] = true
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

	if err := fillOptions(&opts, set, &proxySpec, isInteractive() && !yes); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 2
	}
	if opts.name == "" {
		fmt.Fprintln(os.Stderr, "gebweb new: a project name is required")
		return 2
	}
	if opts.namespace == "" {
		opts.namespace = deriveNamespace(opts.name)
	}
	if err := checkNamespace(opts.namespace); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 2
	}
	if err := checkTypeOptions(&opts, set); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 2
	}
	if !validDBs[opts.db] {
		fmt.Fprintf(os.Stderr, "gebweb new: unknown --db %q (want sqlite, postgres, pgvector, or mysql)\n", opts.db)
		return 2
	}
	if !slices.Contains(securityProfiles, opts.security.profile) {
		fmt.Fprintf(os.Stderr, "gebweb new: unknown --security %q (want minimal, standard or strict)\n", opts.security.profile)
		return 2
	}
	if !set["proxies"] && proxySpec == "" && opts.docker && opts.kind().public {
		proxySpec = "private"
	}
	proxies, err := parseProxies(proxySpec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: --trusted-proxies: %v\n", err)
		return 2
	}
	opts.proxies = proxies
	if !opts.kind().public {
		opts.security = securityOptions{profile: "minimal"}
	} else if !set["securityItems"] {
		opts.security = securityProfile(opts.security.profile, opts.typ)
	}
	completeServices(&opts)
	if _, err := os.Stat(opts.name); err == nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %s already exists\n", opts.name)
		return 1
	}

	if err := scaffoldProject(opts); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb new: %v\n", err)
		return 1
	}

	fmt.Println(scaffoldedSummary(opts))
	fmt.Printf("\n  cd %s\n%s\n", opts.name, nextSteps(opts))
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
func fillOptions(opts *newOptions, set map[string]bool, proxySpec *string, interactive bool) error {
	if !interactive {
		return nil
	}
	r := bufio.NewReader(os.Stdin)
	if !set["name"] {
		opts.name = strings.TrimSpace(promptLine(r, "Project name", ""))
	}
	if !set["namespace"] {
		for {
			opts.namespace = promptLine(r, "Module namespace", deriveNamespace(opts.name))
			err := checkNamespace(opts.namespace)
			if err == nil {
				break
			}
			if atEOF(r) {
				return err
			}
			fmt.Println(err)
		}
	}
	if !set["type"] {
		opts.typ = promptChoice(r, "Project type", typeNames(), "app")
	}
	t, ok := findType(opts.typ)
	if !ok {
		return fmt.Errorf("unknown project type %q (want %s)", opts.typ, strings.Join(typeNames(), ", "))
	}
	if !set["db"] && t.gebweb {
		opts.db = promptChoice(r, "Database", []string{"sqlite", "postgres", "pgvector", "mysql"}, "sqlite")
	}
	if !set["docker"] {
		opts.docker = promptYesNo(r, "Generate Docker files?", false)
	}
	if !set["auth"] && !opts.services.on("auth") && len(t.auths) > 1 {
		opts.auth = promptChoice(r, "Authentication", t.auths, t.auths[0])
		set["auth"] = true
	}
	if !set["port"] && t.gebweb {
		s := promptLine(r, "Port", strconv.Itoa(opts.port))
		if p, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			opts.port = p
		}
	}
	if !set["security"] && t.public {
		opts.security = promptSecurity(r, opts.typ, opts.security.profile)
		set["securityItems"] = true
	}
	if !set["proxies"] && t.public {
		def := "none"
		if opts.docker {
			def = "private"
		}
		for {
			*proxySpec = promptLine(r, "Behind a reverse proxy or load balancer? none, private, or a comma list of IPs/CIDRs", def)
			_, err := parseProxies(*proxySpec)
			if err == nil {
				break
			}
			if atEOF(r) {
				return err
			}
			fmt.Println(err)
		}
		set["proxies"] = true
	}
	if !set["ci"] {
		opts.ci = promptYesNo(r, "Generate a GitHub Actions CI workflow?", opts.ci)
	}
	if !set["with"] && (t.services == nil || len(t.services) > 0) {
		opts.services = promptServices(r, t)
	}
	return nil
}

// deriveNamespace turns a project name into a module namespace: my-app becomes my_app.
func deriveNamespace(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	ns := strings.TrimSuffix(b.String(), "_")
	if ns == "" || (ns[0] >= '0' && ns[0] <= '9') {
		ns = "app_" + ns
	}
	return strings.TrimSuffix(ns, "_")
}

// checkNamespace refuses a namespace whose first word geblang already resolves, such as a built-in module.
func checkNamespace(ns string) error {
	if !namespacePattern.MatchString(ns) {
		return fmt.Errorf("namespace %q must be lower-case words joined by dots, such as acme or acme.shop", ns)
	}
	top := strings.SplitN(ns, ".", 2)[0]
	if top == "gebweb" || top == "geblang" {
		return fmt.Errorf("namespace %q starts with %q, which the toolchain reserves; choose another, such as myorg.app (--namespace)", ns, top)
	}
	bin, err := exec.LookPath("geblang")
	if err != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "gebweb-namespace-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command(bin, "resolve", top)
	cmd.Dir = dir
	if cmd.Run() == nil {
		return fmt.Errorf("namespace %q starts with the module name %q, which geblang already provides; choose another, such as myorg.%s (--namespace)", ns, top, top)
	}
	return nil
}

// parseProxies reads none, private or a comma list of IPs and CIDRs.
func parseProxies(spec string) ([]string, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" || spec == "none" {
		return nil, nil
	}
	if spec == "private" {
		return []string{"private"}, nil
	}
	var out []string
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "private" || net.ParseIP(entry) != nil {
			out = append(out, entry)
			continue
		}
		if _, _, err := net.ParseCIDR(entry); err != nil {
			return nil, fmt.Errorf("%q is not none, private, an IP address or a CIDR", entry)
		}
		out = append(out, entry)
	}
	return out, nil
}

func promptSecurity(r *bufio.Reader, typ, def string) securityOptions {
	sec := securityProfile(promptChoice(r, "Security profile", securityProfiles, def), typ)
	sec.abuseGuard = promptYesNo(r, "Ban clients that probe for credentials (abuse guard)?", sec.abuseGuard)
	sec.waf = promptYesNo(r, "Inspect requests for attacks (WAF)?", sec.waf)
	sec.rateLimit = promptYesNo(r, "Rate-limit each client?", sec.rateLimit)
	if corsTypes[typ] {
		sec.cors = promptYesNo(r, "Allow browser calls from other origins (CORS)?", sec.cors)
	}
	return sec
}

// atEOF reports whether the input has no more lines, so a retry prompt cannot loop forever.
func atEOF(r *bufio.Reader) bool {
	_, err := r.Peek(1)
	return err != nil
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
	if opts.typ == "serve" {
		return scaffoldServeProject(opts)
	}
	if !opts.kind().gebweb {
		return scaffoldStdioProject(opts)
	}
	dirs := []string{filepath.Join(opts.name, "src"), filepath.Join(opts.name, "migrations"), filepath.Join(opts.name, "config")}
	if opts.pages() {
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

	l := projectLayout{ns: opts.namespace, source: "src"}
	vars := serviceEnvVars(opts, func() string {
		value, _ := randomSecret()
		return value
	})
	audit, _ := generatedFiles("middleware", "Audit", time.Time{}, l)
	files := map[string]string{
		"geblang.yaml":                         manifestContent(opts),
		".env":                                 envContent(opts, csrfSecret, vars),
		".env.test":                            envTestContent(opts, vars),
		".env.example":                         envExampleContent(opts, vars),
		".gitignore":                           scaffoldGitignore,
		"README.md":                            readmeContent(opts),
		"config/services.yaml":                 servicesContent(opts),
		l.path("domain", "widget"):             modelContent(l),
		l.path("storage", "widget_repository"): repositoryContent(l),
		"src/main.gb":                          mainContent(opts),
		"src/app.gb":                           appContent(opts),
		"migrations/001_create_widgets.sql":    widgetMigration(opts.db),
		"tests/app_test.gb":                    testContent(opts),
		"tests/support/test_app.gb":            testAppSource(opts),
		audit[0].path:                          audit[0].content,
	}
	for path, content := range serviceFiles(opts) {
		files[path] = content
	}
	if opts.ci {
		files[".github/workflows/ci.yml"] = ciContent(opts)
	}
	if opts.typ == "worker" {
		delete(files, "src/main.gb")
		delete(files, "tests/app_test.gb")
		delete(files, audit[0].path)
		for path, content := range workerFiles(opts) {
			files[path] = content
		}
	} else if opts.typ == "mcp" {
		delete(files, "tests/app_test.gb")
		for path, content := range mcpFiles(opts) {
			files[path] = content
		}
	} else if opts.pages() {
		if opts.typ == "realtime" {
			for path, content := range realtimeFiles(opts) {
				files[path] = content
			}
		}
		files["migrations/002_create_sessions.sql"] = sessionsMigration(opts.db)
		files[l.path("web", "home_controller")] = appControllerContent(l)
		files["templates/layout.html"] = layoutContent(opts.name)
		files["templates/page.html"] = pageTemplate
		files["assets/app.ts"] = "const ready = () => document.querySelector(\"h1\")?.classList.add(\"loaded\");\nready();\n"
		files["assets/app.css"] = appStyles
	} else {
		files[l.path("web", "widget_controller")] = apiControllerContent(l, usesAPIKey(opts))
	}
	if opts.typ == "agent" {
		for path, content := range agentFiles(opts) {
			files[path] = content
		}
	}
	if usesAPIKey(opts) {
		files["src/domain/member.gb"] = nsSource(opts.namespace, memberDomainSource)
		files["src/web/api_keys.gb"] = nsSource(opts.namespace, apiKeysSource)
		files["tests/app_test.gb"] = apiKeyTests(files["tests/app_test.gb"])
	}

	for rel, content := range files {
		if err := os.MkdirAll(filepath.Join(opts.name, filepath.Dir(rel)), 0o755); err != nil {
			return err
		}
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
		if err := generateDocker(dockerOptions{db: opts.db, port: opts.port, binary: "build/app", services: opts.services, namespace: opts.namespace, typ: opts.typ, auth: opts.auth}); err != nil {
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
	fmt.Fprintf(&b, "name: %s\nversion: 0.1.0\nsource: src\n", opts.namespace)
	fmt.Fprintf(&b, "dependencies:\n  gebweb:\n    git: https://github.com/dwgebler/gebweb\n    version: v%s\n", version)
	if opts.pages() {
		b.WriteString("assets:\n")
		b.WriteString("  sourceDir: assets\n")
		b.WriteString("  outDir: build/assets\n")
		b.WriteString("  entryPoints:\n")
		b.WriteString("    - app.ts\n")
		b.WriteString("    - app.css\n")
		if opts.typ == "realtime" && opts.auth != "token" {
			b.WriteString("    - room.ts\n")
		}
	}
	return b.String()
}

func envContent(opts newOptions, csrfSecret string, vars []envVar) string {
	var b strings.Builder
	if opts.typ == "worker" {
		fmt.Fprintf(&b, "OPS_ADDRESS=%s\nDATABASE_URL=%s\n", defaultOpsAddress, databaseURL(opts.db, "app"))
	} else {
		fmt.Fprintf(&b, "GEBWEB_PORT=%d\nDATABASE_URL=%s\n", opts.port, databaseURL(opts.db, "app"))
	}
	if opts.pages() {
		b.WriteString("CSRF_SECRET=" + csrfSecret + "\n")
	}
	writeEnvVars(&b, vars, func(v envVar) string { return v.dev }, true)
	return b.String()
}

const scaffoldGitignore = "/build/\n*.db\n.env\n.env.local\n.env.*.local\nconfig/secrets.key\nconfig/secrets/*.key\n"

// envTestContent is loaded instead of .env.local when GEBWEB_ENV=test, which the generated tests set.
func envTestContent(opts newOptions, vars []envVar) string {
	var b strings.Builder
	b.WriteString("DATABASE_URL=" + databaseURL(opts.db, "app_test") + "\n")
	if opts.pages() {
		b.WriteString("# Test-only value, committed so a fresh clone's tests run. Never use it elsewhere.\n")
		b.WriteString("CSRF_SECRET=test-only-csrf-secret-do-not-use-in-production\n")
	}
	writeEnvVars(&b, vars, func(v envVar) string { return v.test }, false)
	return b.String()
}

// envExampleContent is the committed template for .env, with no real values.
func envExampleContent(opts newOptions, vars []envVar) string {
	var b strings.Builder
	b.WriteString("# Copy to .env for local development; never commit .env.\n")
	b.WriteString("# Production sets these in the real environment, not in a file.\n")
	if opts.typ == "worker" {
		b.WriteString("# Where health and metrics listen; keep it private.\n")
		fmt.Fprintf(&b, "OPS_ADDRESS=%s\n", defaultOpsAddress)
	} else {
		fmt.Fprintf(&b, "GEBWEB_PORT=%d\n", opts.port)
	}
	fmt.Fprintf(&b, "DATABASE_URL=%s\n", databaseURL(opts.db, "app"))
	if opts.pages() {
		b.WriteString("# Generate one with: openssl rand -hex 32\n")
		b.WriteString("CSRF_SECRET=\n")
	}
	if opts.kind().public {
		b.WriteString("# Comma-separated proxy IPs/CIDRs (or private) trusted for X-Forwarded-*;\n")
		b.WriteString("# replaces server.trustedProxies in config/services.yaml.\n")
		b.WriteString("# GEBWEB_TRUSTED_PROXIES=private\n")
	}
	if opts.security.cors {
		b.WriteString("# CORS is off. To let a browser on another origin call the API, uncomment\n")
		b.WriteString("# both lines and set CORS_ORIGIN to that origin.\n")
		b.WriteString("# CORS_ENABLED=true\n")
		b.WriteString("# CORS_ORIGIN=https://app.example.com\n")
	}
	writeEnvVars(&b, vars, func(v envVar) string { return v.example }, true)
	return b.String()
}

func servicesContent(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## Each section turns a framework feature on; see Configuration in the\n")
	b.WriteString("## Gebweb manual. The database URL comes from DATABASE_URL.\n")
	b.WriteString(databaseSection(opts))
	b.WriteString("requestContext: {}\nsecurity: {}\nhealth: {}\n")
	if opts.pages() {
		b.WriteString("session:\n  driver: " + sessionDriver(opts) + "\n")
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
	if len(opts.proxies) > 0 {
		b.WriteString("\n## Proxies whose X-Forwarded-* headers are trusted; GEBWEB_TRUSTED_PROXIES replaces them.\n")
		b.WriteString("server:\n  trustedProxies:\n")
		for _, p := range opts.proxies {
			fmt.Fprintf(&b, "    - %q\n", p)
		}
	} else {
		b.WriteString("\nserver:\n")
	}
	b.WriteString("  ## Headers only a trusted proxy may set; they are removed from other requests.\n")
	b.WriteString("  trustedHeaders:\n    - \"X-Request-Id\"\n")
	b.WriteString(guardSections(opts.security, opts.services.on("redis")))
	b.WriteString(serviceSections(opts))
	b.WriteString(commentedExamples(opts))
	return b.String()
}

func ciContent(opts newOptions) string {
	return `name: CI

on:
  push:
  pull_request:

jobs:
  test:
    runs-on: ubuntu-latest
    env:
      GEBLANG_VERSION: "` + geblangVersion + `"
    steps:
      - uses: actions/checkout@v4
      - name: Install Geblang
        run: |
          curl -fsSL -o geblang.tar.gz "https://github.com/dwgebler/geblang/releases/download/${GEBLANG_VERSION}/geblang_${GEBLANG_VERSION}_linux_amd64.tar.gz"
          mkdir -p "$HOME/.local/bin"
          tar -xzf geblang.tar.gz -C "$HOME/.local/bin" geblang
          rm geblang.tar.gz
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - name: Install dependencies
        run: geblang install
      - name: Check
        run: |
          geblang check --strict src/
          geblang check --strict tests/
      - name: Test on the VM
        run: geblang test tests/
      - name: Test on the evaluator
        run: geblang test --runtime=evaluator tests/
`
}

func modelContent(l projectLayout) string {
	return `module ` + l.module("domain", "widget") + `;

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

func repositoryContent(l projectLayout) string {
	return `module ` + l.module("storage", "widget_repository") + `;
import ` + l.module("domain", "widget") + ` as model;
import gebweb;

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

func appControllerContent(l projectLayout) string {
	return `module ` + l.module("web", "home_controller") + `;
import ` + l.module("storage", "widget_repository") + ` as repo;
import gebweb;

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

func apiControllerContent(l projectLayout, gated bool) string {
	gate := ""
	if gated {
		gate = "@Auth\n"
	}
	return `module ` + l.module("web", "widget_controller") + `;
import ` + l.module("domain", "widget") + ` as model;
import ` + l.module("storage", "widget_repository") + ` as repo;
import gebweb;

@Controller("/widgets")
` + gate + `export class WidgetController extends gebweb.Controller {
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

// sessionsMigration matches the columns the session section's database driver reads.
func sessionsMigration(driver string) string {
	columns := "id TEXT PRIMARY KEY, data TEXT NOT NULL, expires_at INTEGER NOT NULL"
	if driver == "mysql" {
		columns = "id VARCHAR(768) PRIMARY KEY, data LONGTEXT NOT NULL, expires_at BIGINT NOT NULL"
	} else if driver == "postgres" || driver == "pgvector" {
		columns = "id TEXT PRIMARY KEY, data TEXT NOT NULL, expires_at BIGINT NOT NULL"
	}
	return "-- +gebweb up\nCREATE TABLE sessions (" + columns + ");\n\n-- +gebweb down\nDROP TABLE sessions;\n"
}

func guardSections(sec securityOptions, redis bool) string {
	if !sec.abuseGuard && !sec.waf && !sec.rateLimit && !sec.cors {
		return ""
	}
	strict := sec.profile == "strict"
	var b strings.Builder
	b.WriteString("\n## Request guards (" + sec.profile + " profile); see the WAF chapter of the manual.\n")
	if sec.cors {
		b.WriteString("## CORS is off until CORS_ENABLED=true; no Access-Control-* headers are sent.\n")
		b.WriteString("## Turned on, it needs CORS_ORIGIN, the browser origin allowed to call the API.\n")
		b.WriteString("cors:\n  enabled: \"%env(bool:CORS_ENABLED:-false)%\"\n  origin: \"%env(CORS_ORIGIN)%\"\n")
	}
	if sec.abuseGuard {
		if strict {
			b.WriteString("abuseGuard:\n  threshold: 2\n  blocklist: true\n")
		} else {
			b.WriteString("abuseGuard: {}\n")
		}
	}
	if sec.rateLimit {
		rate, burst := 20, 40
		if strict {
			rate, burst = 10, 20
		}
		fmt.Fprintf(&b, "rateLimit:\n  perSecond: %d\n  burst: %d\n", rate, burst)
		if redis {
			b.WriteString("  driver: redis\n")
		}
	}
	if sec.waf {
		if strict {
			b.WriteString("waf:\n  mode: block\n  ban:\n    threshold: 5\n    windowSeconds: 600\n    banSeconds: 900\n  blocklist: true\n")
		} else {
			b.WriteString("waf:\n  mode: block                        # the dev and test overlays log instead\n")
		}
	}
	if redis && (sec.abuseGuard || sec.waf) {
		b.WriteString("bans:\n  driver: redis\n")
	}
	return b.String()
}

// wafLogOverlay keeps the WAF in log mode where false matches should not block development.
func wafLogOverlay(sec securityOptions) string {
	if !sec.waf {
		return ""
	}
	return "waf:\n  mode: log\n"
}

func appContent(opts newOptions) string {
	l := projectLayout{ns: opts.namespace, source: "src"}
	controller := "widget_controller"
	if opts.pages() {
		controller = "home_controller"
	}
	var mods []string
	switch opts.typ {
	case "worker":
	case "mcp":
		mods = []string{l.module("web", "audit_middleware")}
	default:
		mods = []string{l.module("web", "audit_middleware"), l.module("web", controller)}
	}
	mods = append(mods, serviceModules(opts)...)
	slices.Sort(mods)
	imports := ""
	for _, m := range mods {
		imports += "import " + m + ";\n"
	}
	imports += "import gebweb;\n"
	body := "    return gebweb.app([], opts);\n"
	return "/**\n * Builds the app; configuration comes from config/services.yaml and the environment.\n * @allowUnusedImports\n */\nmodule " + l.appModule() + ";\n" +
		imports + "\nexport func build(dict<string, any> opts = {}): gebweb.GebwebApp {\n" + body + "}\n"
}

func layoutContent(name string) string {
	return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{% block title %}{{ title }}{% endblock %} | ` + name + `</title>
  <link rel="stylesheet" href="{{ 'app.css' | asset }}">
</head>
<body>
  <main>
{% block main %}{% endblock %}
  </main>
  <script src="{{ 'app.js' | asset }}"></script>
</body>
</html>
`
}

const pageTemplate = `{% extends "layout.html" %}

{% block main %}
  <h1>{{ title }}</h1>
  <ul>
  {% for w in widgets %}
    <li>{{ w.name }}</li>
  {% endfor %}
  </ul>
{% endblock %}
`

const appStyles = `body { font-family: system-ui, sans-serif; line-height: 1.5; margin: 2rem; }
main { max-width: 40rem; }
h1.loaded { color: teal; }

form { margin-block: 1rem; }
.form-row { border: 0; margin: 0 0 1rem; padding: 0; }
.form-row > label, .form-row > legend { display: block; font-weight: 600; margin-bottom: 0.25rem; padding: 0; }
.form-check > label { display: inline; font-weight: 400; }
.form-row :where(input:not([type="checkbox"], [type="radio"], [type="file"]), select, textarea) {
  border: 1px solid #767676; border-radius: 0.25rem; box-sizing: border-box; font: inherit; padding: 0.5rem; width: 100%;
}
.form-row [aria-invalid="true"] { border-color: #b00020; }
.form-help { color: #595959; font-size: 0.9rem; margin: 0.25rem 0 0; }
.form-errors { color: #b00020; font-size: 0.9rem; list-style: none; margin: 0.25rem 0 0; padding: 0; }
.form-repeat { border-left: 3px solid #d0d0d0; margin-bottom: 1rem; padding-left: 1rem; }
button { font: inherit; padding: 0.5rem 1rem; }
`

func mainContent(opts newOptions) string {
	host := ""
	if opts.typ == "mcp" && opts.auth == "none" {
		host = `, "host": "127.0.0.1"`
	}
	return fmt.Sprintf(`module main;
import %s.app as application;
import gebweb;
import gebweb.cli as cli;

export func main(list<string> args): int {
    let defaults = {"name": "%s", "port": %d%s};
    cli.checkArgs(args, defaults);
    gebweb.cli(application.build(), defaults);
    return 0;
}
`, opts.namespace, opts.name, opts.port, host)
}

func testContent(opts newOptions) string {
	path := "/widgets"
	extra := ""
	if opts.pages() {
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
	return fmt.Sprintf(`import %s.tests.support.test_app as test_app;
import gebweb;
import test;

class AppTest extends test.Test {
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
    func indexReturns200(): void {
        let response = this.client.get("%s");

        response.assertStatus(200);
    }

    @test
    func healthEndpointAnswers(): void {
        this.client.get("/healthz").assertStatus(200);
    }
%s}
`, opts.namespace, path, extra)
}

func readmeContent(opts newOptions) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nA Gebweb %s (database: %s).\n\n", opts.name, opts.kind().summary, opts.db)
	if opts.typ == "realtime" {
		b.WriteString(realtimeReadme(opts))
	}
	if opts.typ == "mcp" {
		b.WriteString(mcpReadme(opts))
	}
	if opts.typ == "agent" {
		b.WriteString(agentReadme(opts))
	}
	if usesAPIKey(opts) {
		b.WriteString("## API key\n\nCallers send `X-API-Key: <API_KEY>`. `@Auth` on a controller or route requires\nit; the generated API controllers have it. Production reads the key with\n`%secret(API_KEY)%`.\n\n")
	}
	b.WriteString("## Install dependencies\n\n    geblang install\n\n")
	b.WriteString("## Configure\n\nconfig/services.yaml turns the framework features on. The environment wins over\nthe files: the process, then .env.local, then .env. DATABASE_URL names the\ndatabase; with GEBWEB_ENV=test, .env.test replaces .env.local. A .env file\ncannot set GEBWEB_ENV.\n\n")
	b.WriteString("Copy .env.example to .env for local development. .env and key files are\ngitignored; .env.test holds test-only values. In production, set the variables\nin the real environment and keep .env files off the server.\n\n")
	b.WriteString("## Prepare the database\n\n    gebweb migrate up\n\nThe app and the migration CLI read the same DATABASE_URL.\n\n")
	b.WriteString("## Develop\n\n    gebweb dev\n\n")
	b.WriteString(servicesReadme(opts))
	b.WriteString("## Layout\n\nModules live under the `" + opts.namespace + "` namespace, grouped by concern: `src/domain/`\nfor entities and input types, `src/storage/` for repositories, `src/web/` for\ncontrollers and middleware. `src/main.gb` is the entry point and `src/app.gb`\nbuilds the app; import every module that discovery should load from `src/app.gb`.\n`gebweb generate` places new modules the same way.\n\n")
	b.WriteString("## Test\n\n    geblang test tests/\n    geblang test --runtime=evaluator tests/\n\nTests build the same app on an in-memory SQLite database (the `connections` option of `gebweb.app`) and shut it down in tearDown.\n\n")
	if opts.ci {
		b.WriteString("CI (.github/workflows/ci.yml) runs the same check and both test runs on every\npush and pull request.\n\n")
	}
	b.WriteString("## Build\n\n    gebweb build            # single binary at build/app\n")
	if opts.services.worker() {
		b.WriteString("    gebweb build --entry src/worker.gb --out build/worker\n")
	}
	if opts.docker {
		b.WriteString("    gebweb build --docker   # also (re)generate Docker files\n\n")
		b.WriteString("## Run with Docker\n\n    gebweb build --docker\n")
		if opts.services.worker() {
			b.WriteString("    gebweb build --entry src/worker.gb --out build/worker\n")
		}
		if opts.db == "sqlite" {
			b.WriteString("    DATABASE_URL=sqlite:./var/data/app.db gebweb migrate up\n")
		} else {
			b.WriteString("    docker compose up -d db\n    gebweb migrate up\n")
		}
		b.WriteString("    docker compose up --build\n\nThe container reads the database the host migrated: ")
		if opts.db == "sqlite" {
			b.WriteString("./var/data is mounted at /data.\n")
		} else {
			b.WriteString("the db service publishes its port\nfor `gebweb migrate` and `gebweb dev`.\n")
		}
	} else {
		b.WriteString("\nGenerate Docker files later with `gebweb docker`.\n")
	}
	return b.String()
}
