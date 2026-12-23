package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestScaffoldedMetricsStayMountedOutsideDevAndTest(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	project := scaffoldLocalProject(t, framework, "api", "sqlite", "--with", "metrics")
	if services := readFile(t, project+"/config/services.yaml"); !strings.Contains(services, "metrics:\n  path: /metrics\n  ## With a reverse proxy on this host, set server.trustedProxies, or\n  ## 127.0.0.1 admits every client the proxy forwards.\n  allowIps: [\"127.0.0.1\"]\n") {
		t.Fatalf("metrics section does not allow loopback:\n%s", services)
	}
	chdir(t, project)
	if code := runMigrateUp(nil); code != 0 {
		t.Fatalf("migrate exit %d", code)
	}
	t.Setenv("GEBWEB_ENV", "prod")

	base, stop := startScaffold(t, bin, project)
	request, err := http.NewRequest("GET", base+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	status, body := send(t, request)
	logs := stop()

	if status != 200 || !strings.Contains(body, "# TYPE") {
		t.Errorf("GET /metrics in prod = %d %q\n%s", status, body, logs)
	}
}
