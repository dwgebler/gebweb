package main

import (
	"os"
	"strings"
	"testing"
)

func TestRunNew_WafBlocksInProdAndLogsInDevAndTest(t *testing.T) {
	for _, profile := range []string{"standard", "strict"} {
		dir := t.TempDir()
		chdir(t, dir)

		code := runNew([]string{"proj", "--yes", "--type", "api", "--security", profile})

		if code != 0 {
			t.Fatalf("%s: exit %d", profile, code)
		}
		if services := readFile(t, "proj/config/services.yaml"); !strings.Contains(services, "waf:\n  mode: block") {
			t.Errorf("%s: services.yaml does not block:\n%s", profile, services)
		}
		for _, overlay := range []string{"proj/config/services_dev.yaml", "proj/config/services_test.yaml"} {
			if content := readFile(t, overlay); !strings.Contains(content, "waf:\n  mode: log\n") {
				t.Errorf("%s: %s does not switch the WAF to log:\n%s", profile, overlay, content)
			}
		}
	}
}

func TestRunNew_MinimalProfileWritesNoWafOverlay(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	code := runNew([]string{"proj", "--yes", "--type", "api", "--security", "minimal"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat("proj/config/services_dev.yaml"); !os.IsNotExist(err) {
		t.Errorf("minimal profile wrote services_dev.yaml (stat err %v)", err)
	}
	if content, err := os.ReadFile("proj/config/services_test.yaml"); err == nil && strings.Contains(string(content), "waf:") {
		t.Errorf("minimal profile configured the WAF in services_test.yaml:\n%s", content)
	}
}
