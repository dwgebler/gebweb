package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const appCommandMain = `import gebweb;

class Member {
    string id = "";
}

class KeyLookup implements gebweb.ApiKeyResolver {
    func findByKey(string key): ?any {
        return null;
    }
}

class Hello {
    @Get("/hello/{name}")
    @Auth
    func hello(string name): dict<string, any> {
        return {"hello": name};
    }
}

let app = gebweb.app([Hello], {"docs": false});
gebweb.setInfo(app, {"title": "Probe API", "version": "2.0.0"});
gebweb.cli(app);
`

const appCommandConfig = `parameters:
  jwt_secret: "%env(JWT_SECRET:-dev-only-secret)%"
  partner: "%secret(partner_key)%"
  support_email: "help@example.com"
database:
  url: "%env(DATABASE_URL)%"
mailer:
  url: "smtp://mailer:hunter2@smtp.example:587"
  from: "noreply@example.com"
auth:
  user: Member
  apiKey:
    resolver: KeyLookup
securitySchemes:
  partner:
    type: apiKey
    in: header
    name: X-Partner
    default: true
`

func appCommandProject(t *testing.T, config string) {
	t.Helper()
	entityProject(t, appCommandMain)
	writeProjectFile(t, ".", "config/services.yaml", config)
	t.Setenv("GEBWEB_ENV", "")
}

func TestConfigCommand_MasksSecretsAndAnnotatesMarkers(t *testing.T) {
	appCommandProject(t, appCommandConfig)
	t.Setenv("DATABASE_URL", "postgres://app:s3cret@db.internal/app")
	t.Setenv("partner_key", "pk-live-123")

	out := captureStdout(t, func() int { return runConfig(nil) })

	for _, want := range []string{
		"# from config/services.yaml",
		"jwt_secret: xxxxx # %env(JWT_SECRET:-dev-only-secret)%",
		"support_email: help@example.com",
		"partner: xxxxx # %secret(partner_key)%",
		"url: postgres://app:xxxxx@db.internal/app # %env(DATABASE_URL)%",
		"url: smtp://mailer:xxxxx@smtp.example:587",
		"from: noreply@example.com",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("config output lacks %q:\n%s", want, out)
		}
	}
	for _, leaked := range []string{"s3cret", "hunter2", "dev-only-secret\n", "pk-live-123"} {
		if strings.Contains(out, leaked) {
			t.Errorf("config output leaks %q:\n%s", leaked, out)
		}
	}
}

func TestConfigCommand_SectionAsJSONHasNoComments(t *testing.T) {
	appCommandProject(t, appCommandConfig)

	out := captureStdout(t, func() int { return runConfig([]string{"--section", "mailer", "--json"}) })

	var got map[string]map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json output %q: %v", out, err)
	}
	if got["mailer"]["url"] != "smtp://mailer:xxxxx@smtp.example:587" || len(got) != 1 {
		t.Fatalf("mailer section = %v", got)
	}
}

func TestConfigCommand_EnvSelectsTheOverlay(t *testing.T) {
	appCommandProject(t, appCommandConfig+"cors:\n  origin: \"https://base.example\"\n")
	writeProjectFile(t, ".", "config/services_staging.yaml", "cors:\n  origin: \"https://staging.example\"\n")

	staging := captureStdout(t, func() int { return runConfig([]string{"--env", "staging", "--section", "cors"}) })
	base := captureStdout(t, func() int { return runConfig([]string{"--section", "cors"}) })

	if !strings.Contains(staging, "origin: https://staging.example") || !strings.Contains(staging, "# from config/services_staging.yaml") {
		t.Errorf("staging output:\n%s", staging)
	}
	if !strings.Contains(base, "origin: https://base.example") {
		t.Errorf("default output:\n%s", base)
	}
}

func TestOpenAPICommand_ExportsWithoutReachingTheDatabase(t *testing.T) {
	appCommandProject(t, appCommandConfig)
	t.Setenv("DATABASE_URL", "postgres://app:s3cret@db.invalid/app")

	out := captureStdout(t, func() int { return runOpenAPI(nil) })
	yamlOut := captureStdout(t, func() int { return runOpenAPI([]string{"--out", "spec.yml"}) })

	var spec struct {
		Info       map[string]string         `json:"info"`
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			SecuritySchemes map[string]any `json:"securitySchemes"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(out), &spec); err != nil {
		t.Fatalf("spec %q: %v", out, err)
	}
	if spec.Info["title"] != "Probe API" || spec.Paths["/hello/{name}"] == nil || spec.Components.SecuritySchemes["partner"] == nil {
		t.Fatalf("spec = %+v", spec)
	}
	if yamlOut != "wrote spec.yml\n" {
		t.Fatalf("yaml export output %q", yamlOut)
	}
	written, err := os.ReadFile("spec.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"openapi: 3.1.0\n", "  title: Probe API\n", "  /hello/{name}:\n", "    partner:\n"} {
		if !strings.Contains(string(written), want) {
			t.Errorf("yaml spec lacks %q:\n%s", want, written)
		}
	}
}

func TestBansCommand_RefusesAnInMemoryStore(t *testing.T) {
	appCommandProject(t, appCommandConfig)

	code := runBans([]string{"list"})

	if code != 1 {
		t.Fatalf("list on a memory store exit code %d, want 1", code)
	}
}

func TestBansCommand_ListBanUnbanOnRedis(t *testing.T) {
	addr := os.Getenv("GEBLANG_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set GEBLANG_REDIS_TEST_ADDR to run against Redis")
	}
	appCommandProject(t, appCommandConfig+"bans:\n  driver: redis\n  address: \""+addr+"\"\n  prefix: \"gebweb-cli-test:"+filepath.Base(t.TempDir())+":\"\n")

	empty := captureStdout(t, func() int { return runBans([]string{"list"}) })
	banned := captureStdout(t, func() int {
		return runBans([]string{"ban", "2001:db8::7", "--seconds", "120", "--reason", "abuse report"})
	})
	listed := captureStdout(t, func() int { return runBans([]string{"list", "--json"}) })
	lifted := captureStdout(t, func() int { return runBans([]string{"unban", "2001:db8::9"}) })
	again := runBans([]string{"unban", "2001:db8::9"})

	if empty != "no active bans\n" {
		t.Errorf("empty list %q", empty)
	}
	if banned != "banned 2001:db8::/64 for 120s\n" {
		t.Errorf("ban output %q", banned)
	}
	var bans []map[string]any
	if err := json.Unmarshal([]byte(listed), &bans); err != nil || len(bans) != 1 || bans[0]["reason"] != "abuse report" || bans[0]["guard"] != "manual" {
		t.Errorf("listed %q (%v)", listed, err)
	}
	if lifted != "unbanned 2001:db8::9\n" || again != 1 {
		t.Errorf("unban output %q, second unban exit %d", lifted, again)
	}
}

func TestAppCommands_RejectBadArguments(t *testing.T) {
	appCommandProject(t, appCommandConfig)
	cases := []struct {
		name string
		run  func([]string) int
		args []string
		want int
	}{
		{"bans bare", runBans, nil, 2},
		{"bans help", runBans, []string{"--help"}, 0},
		{"bans unknown", runBans, []string{"clear"}, 2},
		{"ban without seconds", runBans, []string{"ban", "1.2.3.4"}, 2},
		{"ban zero seconds", runBans, []string{"ban", "1.2.3.4", "--seconds", "0"}, 2},
		{"ban without key", runBans, []string{"ban", "--seconds", "5"}, 2},
		{"list with key", runBans, []string{"list", "1.2.3.4"}, 2},
		{"unban with seconds", runBans, []string{"unban", "1.2.3.4", "--seconds", "5"}, 2},
		{"bans unknown flag", runBans, []string{"list", "--all"}, 2},
		{"bans missing entry", runBans, []string{"list", "--entry", "src/missing.gb"}, 1},
		{"openapi format", runOpenAPI, []string{"--format", "xml"}, 2},
		{"openapi flag without value", runOpenAPI, []string{"--out"}, 2},
		{"openapi argument", runOpenAPI, []string{"extra"}, 2},
		{"openapi help", runOpenAPI, []string{"--help"}, 0},
		{"config unknown section", runConfig, []string{"--section", "nope"}, 1},
		{"config argument", runConfig, []string{"extra"}, 2},
		{"config help", runConfig, []string{"-h"}, 0},
	}
	for _, c := range cases {
		if code := c.run(c.args); code != c.want {
			t.Errorf("%s: exit code %d, want %d", c.name, code, c.want)
		}
	}
}
