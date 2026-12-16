package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestScaffoldedAgentProjectsPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	totals := map[string]string{"none": "total=10 failed=0", "apikey": "total=12 failed=0", "accounts": "total=14 failed=0"}
	for _, auth := range []string{"none", "apikey", "accounts"} {
		t.Run(auth, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, "agent", "sqlite", "--auth", auth)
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

func TestRunNew_AgentUsesTheLlmServiceWithoutTheSummarySample(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "agent", "--auth", "accounts", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	services := readFile(t, "proj/config/services.yaml")
	for _, want := range []string{"llm:\n  provider: anthropic\n", "  chat.perSecond: 1", "  agent.mcpUrl: \"%env(AGENT_MCP_URL:-)%\"\n"} {
		if !strings.Contains(services, want) {
			t.Errorf("services.yaml lacks %q:\n%s", want, services)
		}
	}
	if !strings.Contains(readFile(t, "proj/config/services_test.yaml"), "  chat.perSecond: 0") {
		t.Error("the test overlay does not stop the chat limit refilling")
	}
	if !strings.Contains(readFile(t, "proj/src/web/chat_limit.gb"), "gebweb.authenticate(this.app") {
		t.Error("the chat limit is not keyed by the signed-in user")
	}
	controller := readFile(t, "proj/src/web/chat_controller.gb")
	if !strings.Contains(controller, "@Auth\n@Middleware(chat_limit.ChatLimit)\n") {
		t.Errorf("the chat controller is not gated and limited:\n%s", controller)
	}
	for _, absent := range []string{"proj/src/web/summary_controller.gb", "proj/src/clients/summariser.gb"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated for an agent", absent)
		}
	}
}
