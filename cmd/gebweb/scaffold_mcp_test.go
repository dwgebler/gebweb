package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestScaffoldedMcpProjectsPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	totals := map[string]string{"none": "total=3 failed=0", "apikey": "total=4 failed=0", "jwt": "total=4 failed=0", "oauth": "total=5 failed=0"}
	for _, auth := range []string{"none", "apikey", "jwt", "oauth"} {
		t.Run(auth, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, "mcp", "sqlite", "--auth", auth)
			checkScaffoldSources(t, bin, project)

			for _, runtime := range []string{"vm", "evaluator"} {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil || !strings.Contains(string(out), "tests: "+totals[auth]) {
					t.Fatalf("%s tests: %v\n%s", runtime, err, out)
				}
			}
		})
	}
}

func TestRunNew_McpApiKeyReadsTheKeyFromTheSecretStoreInProduction(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "mcp", "--with", "secrets", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	services := readFile(t, "proj/config/services.yaml")
	for _, want := range []string{"apiKey:\n    resolver: McpKeys\n    bearer: true\n", "mcp:\n  provider: WidgetTools\n  path: /mcp\n", "  mcp.apiKey: \"%env(MCP_API_KEY)%\"\n"} {
		if !strings.Contains(services, want) {
			t.Errorf("services.yaml lacks %q:\n%s", want, services)
		}
	}
	if !strings.Contains(readFile(t, "proj/config/services_prod.yaml"), "  mcp.apiKey: \"%secret(MCP_API_KEY)%\"\n") {
		t.Error("production does not read MCP_API_KEY from the secret store")
	}
	if strings.Contains(readFile(t, "proj/.env.example"), "MCP_API_KEY=test-only") {
		t.Error(".env.example carries the test key")
	}
	for _, absent := range []string{"proj/src/web/widget_controller.gb", "proj/tests/app_test.gb"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated for an MCP project", absent)
		}
	}
}

func TestRunNew_McpWithoutAuthBindsToLoopbackAndWarns(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "mcp", "--auth", "none", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(readFile(t, "proj/src/main.gb"), `"host": "127.0.0.1"`) {
		t.Error("main.gb does not default to the loopback address")
	}
	if !strings.Contains(readFile(t, "proj/config/services.yaml"), "  auth: false") {
		t.Error("the mcp section does not turn authentication off")
	}
	if !strings.Contains(readFile(t, "proj/README.md"), "**Warning:** the endpoint has no authentication") {
		t.Error("the README does not warn about the open endpoint")
	}
}

func TestRunNew_McpWithoutAuthInDockerListensInsideTheContainerButPublishesOnHostLoopback(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "mcp", "--auth", "none", "--docker", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	compose := readFile(t, "proj/compose.yaml")
	if !strings.Contains(compose, `      - "127.0.0.1:${GEBWEB_PORT:-8080}:8080"`) {
		t.Errorf("the port is not published on host loopback only:\n%s", compose)
	}
	if !strings.Contains(compose, `      GEBWEB_HOST: "0.0.0.0"`) {
		t.Errorf("the container does not listen beyond its own loopback:\n%s", compose)
	}
	if !strings.Contains(readFile(t, "proj/README.md"), "published on the\nhost's 127.0.0.1 only") {
		t.Error("the README does not explain the compose binding")
	}
}

func TestRunNew_McpWithAuthInDockerPublishesThePortNormally(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "mcp", "--auth", "apikey", "--docker", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	compose := readFile(t, "proj/compose.yaml")
	if !strings.Contains(compose, `      - "${GEBWEB_PORT:-8080}:8080"`) || strings.Contains(compose, "GEBWEB_HOST") {
		t.Errorf("an authenticated MCP server should publish its port as other apps do:\n%s", compose)
	}
}
