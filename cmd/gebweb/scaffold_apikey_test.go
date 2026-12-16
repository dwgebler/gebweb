package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestScaffoldedApiWithApiKeyPassesItsTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	project := scaffoldLocalProject(t, framework, "api", "sqlite", "--auth", "apikey")
	checkScaffoldSources(t, bin, project)

	for _, runtime := range []string{"vm", "evaluator"} {
		cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
		cmd.Dir = project
		out, err := cmd.CombinedOutput()

		if err != nil || !strings.Contains(string(out), "tests: total=5 failed=0") {
			t.Fatalf("%s tests: %v\n%s", runtime, err, out)
		}
	}
}

func TestRunNew_ApiKeyGatesTheWidgetApi(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "api", "--auth", "apikey", "--with", "secrets", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(readFile(t, "proj/src/web/widget_controller.gb"), "@Controller(\"/widgets\")\n@Auth\n") {
		t.Error("the widget controller is not gated")
	}
	if !strings.Contains(readFile(t, "proj/config/services.yaml"), "  apiKey:\n    resolver: ApiKeys\n") {
		t.Error("services.yaml has no apiKey authenticator")
	}
	if !strings.Contains(readFile(t, "proj/config/services_prod.yaml"), "  api.key: \"%secret(API_KEY)%\"\n") {
		t.Error("production does not read API_KEY from the secret store")
	}
	if !strings.Contains(readFile(t, "proj/.env.example"), "API_KEY=\n") {
		t.Error(".env.example does not list API_KEY")
	}
}
