package main

import (
	"os"
	"strings"
	"testing"
)

func mustType(t *testing.T, name string) projectType {
	t.Helper()
	typ, ok := findType(name)
	if !ok {
		t.Fatalf("no project type %q", name)
	}
	return typ
}

func TestCheckTypeOptions_DefaultsAuthPerType(t *testing.T) {
	want := map[string]string{"app": "none", "api": "none", "realtime": "none", "mcp": "apikey", "agent": "none", "worker": "none", "mcp-stdio": ""}
	for typ, auth := range want {
		opts := newOptions{typ: typ, services: services{}}

		err := checkTypeOptions(&opts, map[string]bool{})

		if err != nil || opts.auth != auth {
			t.Errorf("%s: auth %q, err %v; want %q", typ, opts.auth, err, auth)
		}
	}
}

func TestCheckTypeOptions_WithAuthMeansAccounts(t *testing.T) {
	opts := newOptions{typ: "api", services: services{"auth": ""}}

	err := checkTypeOptions(&opts, map[string]bool{"with": true})

	if err != nil || opts.auth != "accounts" {
		t.Fatalf("auth %q, err %v; want accounts", opts.auth, err)
	}
}

func TestCheckTypeOptions_AuthAccountsTurnsTheAccountsServiceOn(t *testing.T) {
	opts := newOptions{typ: "app", auth: "accounts", services: services{}}

	err := checkTypeOptions(&opts, map[string]bool{"auth": true})

	if err != nil || !opts.services.on("auth") {
		t.Fatalf("services %v, err %v; want auth on", opts.services, err)
	}
}

func TestCheckTypeOptions_RefusesWhatDoesNotApply(t *testing.T) {
	cases := []struct {
		typ      string
		auth     string
		services services
		set      []string
		want     string
	}{
		{"worker", "", services{}, []string{"security"}, "--security does not apply to a worker project"},
		{"worker", "", services{}, []string{"proxies"}, "--trusted-proxies does not apply to a worker project"},
		{"worker", "", services{"mailer": "log"}, []string{"with"}, "--with mailer does not apply to a worker project"},
		{"mcp-stdio", "", services{}, []string{"db"}, "--db does not apply to a mcp-stdio project"},
		{"mcp-stdio", "", services{}, []string{"port"}, "--port does not apply to a mcp-stdio project"},
		{"mcp-stdio", "", services{"redis": ""}, []string{"with"}, "--with does not apply to a mcp-stdio project"},
		{"mcp", "", services{"auth": ""}, []string{"with"}, "--with auth does not apply to a mcp project; choose --auth (apikey, jwt, oauth, none)"},
		{"api", "apikey", services{"auth": ""}, []string{"with", "auth"}, "--with auth and --auth apikey conflict"},
		{"realtime", "apikey", services{}, []string{"auth"}, "unknown --auth \"apikey\" for a realtime project (want none, session, token)"},
		{"desktop", "", services{}, nil, "unknown --type \"desktop\""},
	}
	for _, c := range cases {
		opts := newOptions{typ: c.typ, auth: c.auth, services: c.services}
		set := map[string]bool{}
		for _, key := range c.set {
			set[key] = true
		}

		err := checkTypeOptions(&opts, set)

		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: got %v, want %q", c.typ, c.set, err, c.want)
		}
	}
}

func TestCheckTypeOptions_AcceptsTheWorkerServices(t *testing.T) {
	opts := newOptions{typ: "worker", services: services{"jobs": "", "scheduler": "", "broker": "kafka", "redis": ""}}

	if err := checkTypeOptions(&opts, map[string]bool{"with": true}); err != nil {
		t.Fatal(err)
	}
}

func TestRunNew_WorkerDockerRunsTheWorkerWithAPrivateOpsPort(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "worker", "--db", "postgres", "--docker", "--yes", "--with", "jobs,broker=rabbitmq"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if dockerfile := readFile(t, "proj/Dockerfile"); !strings.Contains(dockerfile, "COPY build/worker /worker\n") || !strings.Contains(dockerfile, "ENTRYPOINT [\"/worker\"]\n") {
		t.Errorf("Dockerfile does not run the worker:\n%s", dockerfile)
	}
	compose := readFile(t, "proj/compose.yaml")
	for _, want := range []string{
		"  worker:\n    build: .\n    ports:\n      - \"127.0.0.1:9090:9090\"\n",
		"  messaging-worker:\n    build: .\n    command: [\"--messaging-only\"]\n",
		"      OPS_ADDRESS: \"0.0.0.0:9090\"\n",
		"  rabbitmq:\n",
		"  db:\n",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose.yaml lacks %q:\n%s", want, compose)
		}
	}
	if strings.Contains(compose, "  app:\n") || strings.Contains(compose, "GEBWEB_PORT") {
		t.Errorf("a worker project has no app service:\n%s", compose)
	}
	for _, absent := range []string{"proj/src/main.gb", "proj/src/web/audit_middleware.gb", "proj/src/web/widget_controller.gb", "proj/tests/app_test.gb"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated for a worker", absent)
		}
	}
}
