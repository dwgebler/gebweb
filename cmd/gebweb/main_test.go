package main

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestRunNewCreatesScaffold covers the default (app + sqlite) wizard output.
// In `go test` stdin is not a TTY, so the wizard is non-interactive and uses
// defaults without --yes.
func TestRunNewCreatesScaffold(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	if code := runNew([]string{"myapp"}); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	for _, rel := range []string{
		"myapp/geblang.yaml",
		"myapp/.env",
		"myapp/.env.test",
		"myapp/.env.example",
		"myapp/.gitignore",
		"myapp/config/services.yaml",
		"myapp/README.md",
		"myapp/src/main.gb",
		"myapp/src/app.gb",
		"myapp/tests/app_test.gb",
		"myapp/src/domain/widget.gb",
		"myapp/src/storage/widget_repository.gb",
		"myapp/src/web/home_controller.gb",
		"myapp/src/web/audit_middleware.gb",
		"myapp/templates/page.html",
		"myapp/assets/app.ts",
		"myapp/assets/app.css",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("expected file %s: %v", rel, err)
		}
	}
	main := readFile(t, filepath.Join(dir, "myapp/src/main.gb"))
	for _, want := range []string{"module main;", "import myapp.app as application;", "import gebweb.cli as cli;", `let defaults = {"name": "myapp", "port": 8080};`,
		"cli.checkArgs(args, defaults);", "gebweb.cli(application.build(), defaults);"} {
		if !strings.Contains(main, want) {
			t.Errorf("main.gb lacks %q:\n%s", want, main)
		}
	}
	if strings.Index(main, "cli.checkArgs") > strings.Index(main, "application.build()") {
		t.Errorf("main.gb must check arguments before building the app:\n%s", main)
	}
	for _, manual := range []string{"dotenv", "db.connect", "onShutdown", "gebweb.shutdown"} {
		if strings.Contains(main, manual) {
			t.Errorf("main.gb still does what the framework does (%s):\n%s", manual, main)
		}
	}
	app := readFile(t, filepath.Join(dir, "myapp/src/app.gb"))
	if !strings.Contains(app, "export func build(dict<string, any> opts = {}): gebweb.GebwebApp {") || strings.Contains(app, "db.Connection") {
		t.Errorf("app factory should take options, not a connection:\n%s", app)
	}
	services := readFile(t, filepath.Join(dir, "myapp/config/services.yaml"))
	for _, section := range []string{"database: {}\n", "requestContext: {}\n", "security: {}\n", "health: {}\n",
		"session:\n  driver: database\n", "csrf:\n  secret: \"%env(CSRF_SECRET)%\"\n", "views:\n  dir: templates\n", "staticAssets:\n  dir: build/assets\n"} {
		if !strings.Contains(services, section) {
			t.Errorf("services.yaml missing %q:\n%s", section, services)
		}
	}
	if strings.Contains(services, "securitySchemes") {
		t.Errorf("app services.yaml should not carry the API securitySchemes example:\n%s", services)
	}
	manifest := readFile(t, filepath.Join(dir, "myapp/geblang.yaml"))
	if !strings.Contains(manifest, "assets:") {
		t.Errorf("app manifest should declare an assets block:\n%s", manifest)
	}
	if !strings.HasPrefix(manifest, "name: myapp\n") {
		t.Errorf("manifest name should be the namespace:\n%s", manifest)
	}
	if !strings.Contains(manifest, "dependencies:\n  gebweb:\n    git: https://github.com/dwgebler/gebweb\n    version: v"+version+"\n") {
		t.Errorf("manifest should depend on this gebweb version:\n%s", manifest)
	}
	repository := readFile(t, filepath.Join(dir, "myapp/src/storage/widget_repository.gb"))
	if !strings.HasPrefix(repository, "module myapp.storage.widget_repository;\nimport myapp.domain.widget as model;\n") {
		t.Errorf("repository is not namespaced by concern:\n%s", repository)
	}
	if !strings.Contains(repository, "extends gebweb.SqlRepository<model.Widget>") || strings.Contains(repository, "CREATE TABLE") {
		t.Errorf("repository should use typed SQL storage without owning schema creation:\n%s", repository)
	}
	migration := readFile(t, filepath.Join(dir, "myapp/migrations/001_create_widgets.sql"))
	if !strings.Contains(migration, "CREATE TABLE widgets") || !strings.Contains(migration, "-- +gebweb down") {
		t.Errorf("scaffold must provide reversible schema setup:\n%s", migration)
	}

	if !strings.Contains(readFile(t, filepath.Join(dir, "myapp/README.md")), "    geblang install\n") {
		t.Errorf("README should tell the user to run geblang install")
	}
	env := readFile(t, filepath.Join(dir, "myapp/.env"))
	secret := regexp.MustCompile(`(?m)^CSRF_SECRET=([0-9a-f]{64})$`).FindStringSubmatch(env)
	if !strings.Contains(env, "GEBWEB_PORT=8080\nDATABASE_URL=sqlite:./app.db\n") || strings.Contains(env, "DB_DRIVER") || secret == nil {
		t.Errorf(".env not wired: %s", env)
	}
	if got := readFile(t, filepath.Join(dir, "myapp/.env.test")); got != "DATABASE_URL=sqlite:./app_test.db\n# Test-only value, committed so a fresh clone's tests run. Never use it elsewhere.\nCSRF_SECRET=test-only-csrf-secret-do-not-use-in-production\n" {
		t.Errorf(".env.test: %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "myapp/.gitignore")); got != "/build/\n*.db\n.env\n.env.local\n.env.*.local\nconfig/secrets.key\nconfig/secrets/*.key\n" {
		t.Errorf(".gitignore: %q", got)
	}
	example := readFile(t, filepath.Join(dir, "myapp/.env.example"))
	if !strings.Contains(example, "GEBWEB_PORT=8080\nDATABASE_URL=sqlite:./app.db\n# Generate one with: openssl rand -hex 32\nCSRF_SECRET=\n") || strings.Contains(example, secret[1]) {
		t.Errorf(".env.example: %q", example)
	}
	chdir(t, t.TempDir())
	if code := runNew([]string{"other"}); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	if strings.Contains(readFile(t, "other/.env"), secret[1]) {
		t.Error("two scaffolds share a CSRF secret")
	}
}

func TestRunNewDatabaseURLs(t *testing.T) {
	for db, want := range map[string][2]string{
		"sqlite":   {"sqlite:./app.db", "sqlite:./app_test.db"},
		"postgres": {"postgres://app:app@localhost:5432/app?sslmode=disable", "postgres://app:app@localhost:5432/app_test?sslmode=disable"},
		"pgvector": {"postgres://app:app@localhost:5432/app?sslmode=disable", "postgres://app:app@localhost:5432/app_test?sslmode=disable"},
		"mysql":    {"mysql://app:app@localhost:3306/app", "mysql://app:app@localhost:3306/app_test"},
	} {
		t.Run(db, func(t *testing.T) {
			chdir(t, t.TempDir())
			if code := runNew([]string{"svc", "--type", "api", "--db", db, "--yes"}); code != 0 {
				t.Fatalf("runNew exit code: %d", code)
			}
			if got := readFile(t, "svc/.env"); got != "GEBWEB_PORT=8080\nDATABASE_URL="+want[0]+"\n" {
				t.Errorf(".env: %q", got)
			}
			if got := readFile(t, "svc/.env.test"); got != "DATABASE_URL="+want[1]+"\n" {
				t.Errorf(".env.test: %q", got)
			}
			if got := readFile(t, "svc/.env.example"); !strings.Contains(got, "GEBWEB_PORT=8080\nDATABASE_URL="+want[0]+"\n") || strings.Contains(got, "CSRF_SECRET") {
				t.Errorf(".env.example: %q", got)
			}
		})
	}
}

// TestRunNewApiPostgresDocker covers the api + postgres + docker combination
// via flags (non-interactive).
func TestRunNewApiPostgresDocker(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	if code := runNew([]string{"svc", "--type", "api", "--db", "postgres", "--docker", "--port", "9000", "--yes"}); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	// API: a JSON controller, no templates/assets.
	if _, err := os.Stat(filepath.Join(dir, "svc/src/web/widget_controller.gb")); err != nil {
		t.Errorf("api controller missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "svc/templates")); err == nil {
		t.Errorf("api project should not scaffold templates/")
	}
	manifest := readFile(t, filepath.Join(dir, "svc/geblang.yaml"))
	if strings.Contains(manifest, "assets:") {
		t.Errorf("api manifest should not declare assets")
	}
	env := readFile(t, filepath.Join(dir, "svc/.env"))
	if env != "GEBWEB_PORT=9000\nDATABASE_URL=postgres://app:app@localhost:5432/app?sslmode=disable\n" {
		t.Errorf(".env not wired for postgres/9000: %s", env)
	}
	if main := readFile(t, filepath.Join(dir, "svc/src/main.gb")); !strings.Contains(main, `{"name": "svc", "port": 9000}`) {
		t.Errorf("main.gb not wired for port 9000:\n%s", main)
	}
	services := readFile(t, filepath.Join(dir, "svc/config/services.yaml"))
	if !strings.HasPrefix(services, "## ") || strings.Contains(services, "\nsession:") || strings.Contains(services, "csrf") ||
		!strings.Contains(services, "\n# securitySchemes:\n#   apiKey:\n") || strings.Contains(services, "\nsecuritySchemes:") {
		t.Errorf("api services.yaml:\n%s", services)
	}
	compose := readFile(t, filepath.Join(dir, "svc/compose.yaml"))
	if !strings.Contains(compose, "postgres:16") ||
		!strings.Contains(compose, `DATABASE_URL: "postgres://${POSTGRES_USER:-app}:${POSTGRES_PASSWORD:-app}@db:5432/${POSTGRES_DB:-app}?sslmode=disable"`) {
		t.Errorf("compose missing postgres service or URL:\n%s", compose)
	}
	if dockerfile := readFile(t, filepath.Join(dir, "svc/Dockerfile")); strings.Contains(dockerfile, "COPY config") {
		t.Errorf("Dockerfile copies config/, which the binary embeds:\n%s", dockerfile)
	}
	if ignore := readFile(t, filepath.Join(dir, "svc/.dockerignore")); !strings.Contains(ignore, "\n.env\n") || !strings.Contains(ignore, "\n!.env.example\n") {
		t.Errorf(".dockerignore:\n%s", ignore)
	}
}

func TestRunGenerateController(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if code := runGenerate([]string{"controller", "Product"}); code != 0 {
		t.Fatalf("runGenerate exit code: %d", code)
	}
	body, err := os.ReadFile(filepath.Join(dir, "src/product_controller.gb"))
	if err != nil {
		t.Fatalf("read controller: %v", err)
	}
	if !strings.Contains(string(body), `class ProductController`) {
		t.Errorf("controller missing class name: %s", string(body))
	}
	if !strings.Contains(string(body), `"/products"`) {
		t.Errorf("controller missing route path: %s", string(body))
	}
}

func TestRunGenerateRejectsUnknownKind(t *testing.T) {
	if code := runGenerate([]string{"widget", "X"}); code != 2 {
		t.Errorf("expected exit 2 for unknown kind, got %d", code)
	}
}

func TestRunGenerateResource(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if code := runGenerate([]string{"resource", "Article"}); code != 0 {
		t.Fatalf("runGenerate resource exit code: %d", code)
	}
	for _, rel := range []string{
		"src/article.gb",
		"src/article_test.gb",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("expected file %s: %v", rel, err)
		}
	}
	res, err := os.ReadFile(filepath.Join(dir, "src/article.gb"))
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	for _, want := range []string{
		`module article;`,
		`@ApiResource("/articles")`,
		`export class Article {`,
		`static func repositoryClass(): any`,
		`export class ArticleRepository implements repository.Repository<Article>`,
	} {
		if !strings.Contains(string(res), want) {
			t.Errorf("generated resource missing %q:\n%s", want, string(res))
		}
	}
	testSrc, err := os.ReadFile(filepath.Join(dir, "src/article_test.gb"))
	if err != nil {
		t.Fatalf("read resource test: %v", err)
	}
	if !strings.Contains(string(testSrc), `module article;`) {
		t.Errorf("resource test should declare the same module:\n%s", string(testSrc))
	}
}

func TestRunWorkerRequiresManifest(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if code := runWorker(nil); code != 1 {
		t.Errorf("expected exit 1 without manifest, got %d", code)
	}
}

func TestHasHelpFlag(t *testing.T) {
	for _, args := range [][]string{
		{"--help"},
		{"-h"},
		{"--entry", "foo", "--help"},
		{"--job", "email", "-h"},
	} {
		if !hasHelpFlag(args) {
			t.Errorf("expected hasHelpFlag(%v) = true", args)
		}
	}
	for _, args := range [][]string{
		nil,
		{},
		{"--entry", "foo"},
	} {
		if hasHelpFlag(args) {
			t.Errorf("expected hasHelpFlag(%v) = false", args)
		}
	}
}

func TestRunWorkerHelpShortCircuits(t *testing.T) {
	/* --help must work even with no manifest in cwd. */
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if code := runWorker([]string{"--help"}); code != 0 {
		t.Errorf("worker --help should exit 0, got %d", code)
	}
}

func TestRunWorkerRejectsUnknownFlag(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if err := os.WriteFile("geblang.yaml", []byte("name: t\nversion: 0.1.0\nsource: src\n"), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if code := runWorker([]string{"--nonsense"}); code != 2 {
		t.Errorf("expected exit 2 on unknown flag, got %d", code)
	}
}

func TestCLIManualShowsCurrentScaffold(t *testing.T) {
	_, framework := scaffoldToolchain(t)
	manual := readFile(t, filepath.Join(framework, "docs", "15a-new-projects.md"))
	opts := newOptions{name: "myapp", namespace: "myapp", typ: "app", db: "sqlite", port: 8080, security: securityProfile("standard", "app")}
	for _, block := range []string{
		"```gb\n" + mainContent(opts) + "```",
		"```gb\n" + appContent(opts) + "```",
		"```yaml\n" + servicesContent(opts) + "```",
	} {
		if !strings.Contains(manual, block) {
			t.Errorf("15-cli.md does not show the current scaffold output:\n%s", block)
		}
	}
	shownBlock := func(opening string) string {
		start := strings.Index(manual, "```gb\n"+opening)
		if start < 0 {
			t.Fatalf("15-cli.md does not show %q", opening)
		}
		shown := manual[start+len("```gb\n"):]
		return shown[:strings.Index(shown, "```")]
	}
	if build := shownBlock("export func build(): gebweb.GebwebApp {\n"); !strings.Contains(testAppSource(opts), build) {
		t.Errorf("15-cli.md test_app.build differs from the generated helper:\n%s", build)
	}
	indented := ""
	for _, line := range strings.SplitAfter(shownBlock("func setUp(): void {\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			line = "    " + line
		}
		indented += line
	}
	if !strings.Contains(testContent(opts), indented) {
		t.Errorf("15-cli.md setUp/tearDown differ from the generated test:\n%s", indented)
	}
}

func TestRunNewSecurityProfiles(t *testing.T) {
	cases := []struct {
		args        []string
		services    []string
		noServices  []string
		app         []string
		noApp       []string
		corsExample bool
	}{
		{[]string{"--type", "app"}, []string{"abuseGuard: {}\n", "waf:\n  mode: block", "rateLimit:\n  perSecond: 20\n  burst: 40\n"}, []string{"blocklist", "cors:"},
			[]string{"return gebweb.app([], opts);", "import proj.web.audit_middleware;"}, []string{"rateLimit", "cors"}, false},
		{[]string{"--type", "api"}, []string{"cors:\n  enabled: \"%env(bool:CORS_ENABLED:-false)%\"\n  origin: \"%env(CORS_ORIGIN)%\"\n", "abuseGuard: {}\n", "waf:\n  mode: block", "rateLimit:\n  perSecond: 20\n  burst: 40\n"}, []string{"# cors:"},
			[]string{"return gebweb.app([], opts);"}, []string{"rateLimit", "cors", "import sys;"}, true},
		{[]string{"--type", "api", "--security", "strict"},
			[]string{"\ncors:\n  enabled: \"%env(bool:CORS_ENABLED:-false)%\"\n", "abuseGuard:\n  threshold: 2\n  blocklist: true\n", "rateLimit:\n  perSecond: 10\n  burst: 20\n", "waf:\n  mode: block\n  ban:\n    threshold: 5\n    windowSeconds: 600\n    banSeconds: 900\n  blocklist: true\n"}, []string{"# cors:"},
			[]string{"return gebweb.app([], opts);"}, []string{"rateLimit"}, true},
		{[]string{"--type", "api", "--security", "minimal"}, []string{"security: {}\n"}, []string{"abuseGuard", "waf:", "rateLimit", "cors:"},
			[]string{"return gebweb.app([], opts);", "import proj.web.audit_middleware;"}, []string{"rateLimit", "cors", "import sys;"}, false},
	}
	for _, c := range cases {
		dir := t.TempDir()
		chdir(t, dir)

		code := runNew(append([]string{"proj", "--yes"}, c.args...))

		if code != 0 {
			t.Fatalf("%v: exit %d", c.args, code)
		}
		services := readFile(t, "proj/config/services.yaml")
		app := readFile(t, "proj/src/app.gb")
		for _, want := range c.services {
			if !strings.Contains(services, want) {
				t.Errorf("%v: services.yaml lacks %q:\n%s", c.args, want, services)
			}
		}
		for _, unwanted := range c.noServices {
			if strings.Contains(services, unwanted) {
				t.Errorf("%v: services.yaml has %q:\n%s", c.args, unwanted, services)
			}
		}
		for _, want := range c.app {
			if !strings.Contains(app, want) {
				t.Errorf("%v: app.gb lacks %q:\n%s", c.args, want, app)
			}
		}
		for _, unwanted := range c.noApp {
			if strings.Contains(app, unwanted) {
				t.Errorf("%v: app.gb has %q:\n%s", c.args, unwanted, app)
			}
		}
		envExample := readFile(t, "proj/.env.example")
		for _, line := range []string{"# CORS_ENABLED=true\n", "# CORS_ORIGIN="} {
			if got := strings.Contains(envExample, line); got != c.corsExample {
				t.Errorf("%v: .env.example %q present = %v", c.args, line, got)
			}
		}
		if !strings.Contains(readFile(t, "proj/src/web/audit_middleware.gb"), `@Middleware({"name": "audit"})`) {
			t.Errorf("%v: missing the example @Middleware class", c.args)
		}
	}
	if code := runNew([]string{"bad", "--yes", "--security", "loose"}); code != 2 {
		t.Errorf("unknown profile exit %d, want 2", code)
	}
}

func TestPromptSecurityStartsFromTheProfileAndAsksEachItem(t *testing.T) {
	cases := []struct {
		typ, answers string
		want         securityOptions
	}{
		{"app", "\n\n\n\n", securityOptions{profile: "standard", abuseGuard: true, waf: true, rateLimit: true}},
		{"api", "strict\n\nn\n\n\n", securityOptions{profile: "strict", abuseGuard: true, rateLimit: true, cors: true}},
		{"api", "minimal\n\ny\n\n\n", securityOptions{profile: "minimal", waf: true}},
	}
	for _, c := range cases {
		got := promptSecurity(bufio.NewReader(strings.NewReader(c.answers)), c.typ, "standard")

		if got != c.want {
			t.Errorf("%s %q: got %+v, want %+v", c.typ, c.answers, got, c.want)
		}
	}
}
