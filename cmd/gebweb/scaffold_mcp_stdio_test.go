package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldedMcpStdioServerPassesItsTestsAndServesWhenBuilt(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	dir := t.TempDir()
	chdir(t, dir)
	if code := runNew([]string{"proj", "--type", "mcp-stdio", "--docker", "--yes"}); code != 0 {
		t.Fatalf("runNew exit code: %d", code)
	}
	project := filepath.Join(dir, "proj")
	checkScaffoldSources(t, bin, project)

	for _, runtime := range []string{"vm", "evaluator"} {
		cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "tests: total=3 failed=0") {
			t.Fatalf("%s tests: %v\n%s", runtime, err, out)
		}
	}
	build := exec.Command(bin, "build", "--entry", "proj.main", "--out", "build/server")
	build.Dir = project
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	probe := filepath.Join(dir, "probe.gb")
	if err := os.WriteFile(probe, []byte("import io;\nimport mcp;\nimport sys;\n\nlet client = mcp.connect({\"command\": sys.args()[0]});\nio.println(client.callTool(\"countWords\", {\"text\": \"a b c\"})[\"structuredContent\"]);\nclient.close();\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(bin, "run", probe, filepath.Join(project, "build", "server")).CombinedOutput()

	if err != nil || strings.TrimSpace(string(out)) != "3" {
		t.Fatalf("stdio call: %v\n%s", err, out)
	}
}

func TestRunNew_McpStdioIsAPlainGeblangPackage(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "mcp-stdio", "--docker", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if manifest := readFile(t, "proj/geblang.yaml"); strings.Contains(manifest, "gebweb") {
		t.Errorf("the manifest depends on gebweb:\n%s", manifest)
	}
	if dockerfile := readFile(t, "proj/Dockerfile"); !strings.Contains(dockerfile, "ENTRYPOINT [\"/server\"]") || strings.Contains(dockerfile, "EXPOSE") {
		t.Errorf("unexpected Dockerfile:\n%s", dockerfile)
	}
	for _, absent := range []string{"proj/compose.yaml", "proj/config", "proj/migrations", "proj/.env.example"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated for a stdio server", absent)
		}
	}
	if !strings.Contains(readFile(t, "proj/README.md"), `"command": "docker", "args": ["run", "-i", "--rm", "proj"]`) {
		t.Error("the README lacks the docker client configuration")
	}
}
