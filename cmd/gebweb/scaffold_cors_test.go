package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const corsProbeTest = `import proj.tests.support.test_app as support;
import gebweb;
import io;
import test;

class CorsProbeTest extends test.Test {
    @test
    func printsTheCorsHeaders(): void {
        let app = support.build();
        let client = gebweb.TestClient(app);
        dict<string, string> preflight = {"Origin": "https://app.example.com", "Access-Control-Request-Method": "POST"};
        let responses = [
            client.request("GET", "/widgets", null, {"Origin": "https://app.example.com"}),
            client.request("OPTIONS", "/widgets", null, preflight),
        ];
        list<string> names = [];
        for (response in responses) {
            for (name in response.headers.keys()) {
                if ((name as string).lower().startsWith("access-control-")) {
                    names.push("${name}=${response.headers[name]}");
                }
            }
        }
        gebweb.shutdown(app);
        io.println("cors headers: ${names}");
    }
}
`

func TestScaffoldCorsIsSwitchedByCorsEnabledAndCorsOrigin(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	for _, typ := range []string{"api", "agent"} {
		t.Run(typ, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, typ, "sqlite")
			if err := os.WriteFile(filepath.Join(project, "tests", "cors_probe_test.gb"), []byte(corsProbeTest), 0o644); err != nil {
				t.Fatal(err)
			}
			probe := func(runtime string, env ...string) (string, string, error) {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/cors_probe_test.gb")
				cmd.Dir = project
				cmd.Env = append(os.Environ(), env...)
				out, err := cmd.CombinedOutput()
				for _, line := range strings.Split(string(out), "\n") {
					if strings.HasPrefix(line, "cors headers: ") {
						return strings.TrimPrefix(line, "cors headers: "), string(out), err
					}
				}
				return "", string(out), err
			}

			for _, runtime := range []string{"vm", "evaluator"} {
				unset, out, err := probe(runtime)
				if err != nil || unset != "[]" {
					t.Errorf("%s: with nothing set, CORS headers %q, want none: %v\n%s", runtime, unset, err, out)
				}
				set, out, err := probe(runtime, "CORS_ENABLED=true", "CORS_ORIGIN=https://app.example.com")
				if err != nil || strings.Count(set, `"Access-Control-Allow-Origin=https://app.example.com"`) != 2 {
					t.Errorf("%s: with CORS_ENABLED and CORS_ORIGIN set, CORS headers %q, want the origin allowed on both requests: %v\n%s", runtime, set, err, out)
				}
				_, out, err = probe(runtime, "CORS_ENABLED=true")
				if err == nil || !strings.Contains(out, "env var 'CORS_ORIGIN' is not set") {
					t.Errorf("%s: CORS_ENABLED without CORS_ORIGIN: err %v, want the unset-variable failure\n%s", runtime, err, out)
				}
			}
		})
	}
}
