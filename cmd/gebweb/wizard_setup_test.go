package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRunNew_TrustedProxiesWriteTheServerSection(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--trusted-proxies", "none", "--docker"}, ""},
		{[]string{"--docker"}, "server:\n  trustedProxies:\n    - \"private\"\n"},
		{[]string{"--trusted-proxies", "private"}, "server:\n  trustedProxies:\n    - \"private\"\n"},
		{[]string{"--trusted-proxies", "10.0.0.0/8, 192.168.1.5,fd00::/8"}, "server:\n  trustedProxies:\n    - \"10.0.0.0/8\"\n    - \"192.168.1.5\"\n    - \"fd00::/8\"\n"},
	}
	for _, c := range cases {
		chdir(t, t.TempDir())

		code := runNew(append([]string{"proj", "--yes"}, c.args...))

		if code != 0 {
			t.Fatalf("%v: exit %d", c.args, code)
		}
		services := readFile(t, "proj/config/services.yaml")
		if c.want == "" && strings.Contains(services, "trustedProxies") {
			t.Errorf("%v: services.yaml trusts proxies:\n%s", c.args, services)
		}
		if c.want != "" && !strings.Contains(services, c.want) {
			t.Errorf("%v: services.yaml lacks %q:\n%s", c.args, c.want, services)
		}
		var config struct {
			Server struct {
				TrustedHeaders []string `yaml:"trustedHeaders"`
			} `yaml:"server"`
		}
		if err := yaml.Unmarshal([]byte(services), &config); err != nil || len(config.Server.TrustedHeaders) != 1 || config.Server.TrustedHeaders[0] != "X-Request-Id" {
			t.Errorf("%v: server.trustedHeaders %v, %v", c.args, config.Server.TrustedHeaders, err)
		}
		if !strings.Contains(readFile(t, "proj/.env.example"), "# GEBWEB_TRUSTED_PROXIES=private\n") {
			t.Errorf("%v: .env.example does not document GEBWEB_TRUSTED_PROXIES", c.args)
		}
	}
}

func TestRunNew_RejectsAnInvalidProxy(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--yes", "--trusted-proxies", "10.0.0.0/8,proxy.internal"})

	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if fileExists("proj") {
		t.Fatal("an invalid option still scaffolded the project")
	}
}

func TestRunNew_CIWorkflowRunsCheckAndBothTestLanes(t *testing.T) {
	chdir(t, t.TempDir())

	withCI := runNew([]string{"proj", "--yes"})
	withoutCI := runNew([]string{"bare", "--yes", "--no-ci"})

	if withCI != 0 || withoutCI != 0 {
		t.Fatalf("exit codes %d, %d", withCI, withoutCI)
	}
	raw := readFile(t, "proj/.github/workflows/ci.yml")
	var workflow struct {
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(raw), &workflow); err != nil {
		t.Fatalf("ci.yml is not YAML: %v\n%s", err, raw)
	}
	job := workflow.Jobs["test"]
	if job.Env["GEBLANG_VERSION"] != geblangVersion {
		t.Errorf("GEBLANG_VERSION = %q, want %q", job.Env["GEBLANG_VERSION"], geblangVersion)
	}
	var runs []string
	for _, step := range job.Steps {
		runs = append(runs, strings.TrimSpace(step.Run))
	}
	for _, want := range []string{"geblang install", "geblang check --strict src/", "geblang check --strict tests/", "geblang test tests/", "geblang test --runtime=evaluator tests/"} {
		if !strings.Contains(strings.Join(runs, "\n"), want) {
			t.Errorf("ci.yml lacks the step %q:\n%s", want, raw)
		}
	}
	if !strings.Contains(raw, "releases/download/${GEBLANG_VERSION}/geblang_${GEBLANG_VERSION}_linux_amd64.tar.gz") {
		t.Errorf("ci.yml does not download the pinned release:\n%s", raw)
	}
	if fileExists(filepath.Join("bare", ".github")) {
		t.Error("--no-ci still wrote .github/")
	}
}

func TestParseProxies(t *testing.T) {
	cases := map[string]string{
		"":                      "",
		"none":                  "",
		" private ":             "private",
		"10.0.0.1":              "10.0.0.1",
		"10.0.0.0/8,private":    "10.0.0.0/8|private",
		"2001:db8::1, fd00::/8": "2001:db8::1|fd00::/8",
	}
	for spec, want := range cases {
		got, err := parseProxies(spec)
		if err != nil || strings.Join(got, "|") != want {
			t.Errorf("parseProxies(%q) = %v, %v; want %q", spec, got, err, want)
		}
	}
	for _, bad := range []string{"localhost", "10.0.0.0/33", "10.0.0.1,", "all"} {
		if _, err := parseProxies(bad); err == nil {
			t.Errorf("parseProxies(%q) accepted", bad)
		}
	}
}

func TestCLIManualStatesTheRequiredGeblangVersion(t *testing.T) {
	_, framework := scaffoldToolchain(t)

	manual := readFile(t, filepath.Join(framework, "docs", "15-cli.md"))

	if !strings.Contains(manual, "requires Geblang "+geblangVersion+" or later") {
		t.Errorf("15-cli.md does not state the required Geblang version %s", geblangVersion)
	}
}

func TestScaffoldedProjectStartsWithTrustedProxies(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	project := scaffoldLocalProject(t, framework, "api", "sqlite", "--trusted-proxies", "10.0.0.0/8,private")

	for _, runtime := range []string{"vm", "evaluator"} {
		cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
		cmd.Dir = project
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "failed=0") {
			t.Fatalf("%s tests failed: %v\n%s", runtime, err, out)
		}
	}
	serveScaffold(t, bin, project, "api")
}

func TestDeriveNamespace(t *testing.T) {
	cases := map[string]string{
		"myapp":          "myapp",
		"my-app":         "my_app",
		"My App!":        "my_app",
		"shop--front_v2": "shop_front_v2",
		"2fast":          "app_2fast",
		"---":            "app",
		"sites/blog":     "blog",
	}
	for name, want := range cases {
		if got := deriveNamespace(name); got != want {
			t.Errorf("deriveNamespace(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestRunNew_NamespaceNamesThePackageAndItsModules(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	chdir(t, t.TempDir())

	derived := runNew([]string{"my-shop", "--yes", "--type", "api"})
	explicit := runNew([]string{"store", "--yes", "--namespace", "acme.store"})
	reserved := runNew([]string{"log", "--yes"})
	framework := runNew([]string{"site", "--yes", "--namespace", "gebweb.site"})
	invalid := runNew([]string{"other", "--yes", "--namespace", "Acme-Store"})

	if derived != 0 || explicit != 0 {
		t.Fatalf("exit codes %d, %d", derived, explicit)
	}
	if !strings.HasPrefix(readFile(t, "my-shop/geblang.yaml"), "name: my_shop\n") ||
		!strings.HasPrefix(readFile(t, "my-shop/src/web/widget_controller.gb"), "module my_shop.web.widget_controller;\n") {
		t.Errorf("derived namespace not applied")
	}
	if !strings.HasPrefix(readFile(t, "store/geblang.yaml"), "name: acme.store\n") ||
		!strings.Contains(readFile(t, "store/src/main.gb"), "import acme.store.app as application;\n") {
		t.Errorf("--namespace not applied")
	}
	if reserved != 2 || fileExists("log") {
		t.Errorf("a built-in namespace exit %d, scaffolded %v", reserved, fileExists("log"))
	}
	if framework != 2 || fileExists("site") {
		t.Errorf("a gebweb namespace exit %d", framework)
	}
	if invalid != 2 || fileExists("other") {
		t.Errorf("an invalid namespace exit %d", invalid)
	}
}

func TestFillOptions_StopsRetryingAtEndOfInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString("bad\n")
	w.Close()
	stdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = stdin }()
	opts := newOptions{typ: "app", db: "sqlite", port: 8080}
	spec := ""

	err = fillOptions(&opts, map[string]bool{"name": true, "namespace": true, "type": true, "db": true, "docker": true, "port": true, "security": true, "auth": true, "ci": true}, &spec, true)

	if err == nil || !strings.Contains(err.Error(), `"bad"`) {
		t.Fatalf("fillOptions = %v, want the proxy error after input ends", err)
	}
}
