package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDevHelpDescribesSourceWatchScope(t *testing.T) {
	var output bytes.Buffer

	code := runHelp(&output, []string{"dev"})

	if code != 0 {
		t.Fatalf("help exit code: %d", code)
	}
	help := output.String()
	if !strings.Contains(help, ".gb or .yaml") || !strings.Contains(help, "src/") {
		t.Errorf("help must describe watched source files:\n%s", help)
	}
	if !strings.Contains(help, ".html") || !strings.Contains(help, "Assets are rebuilt") {
		t.Errorf("help must describe template watching and asset rebuilds:\n%s", help)
	}
}

func TestWorkerHelpSaysAFileEntryChoosesItsLoop(t *testing.T) {
	var output bytes.Buffer

	code := runHelp(&output, []string{"worker"})

	if code != 0 {
		t.Fatalf("help exit code: %d", code)
	}
	help := output.String()
	if !strings.Contains(help, "main.gb must read GEBWEB_WORKER_KIND itself") {
		t.Errorf("help must say a file entry reads GEBWEB_WORKER_KIND itself:\n%s", help)
	}
	if !strings.Contains(help, "A module entry receives the flags as arguments") {
		t.Errorf("help must say a module entry receives the flags as arguments:\n%s", help)
	}
	if strings.Contains(help, "the runtime\nhonours") || strings.Contains(help, "Drain every job and every messaging handle") {
		t.Errorf("help still claims the runtime selects the loops:\n%s", help)
	}
}

func TestGeneratedClientHelpMatchesGeneratedAPI(t *testing.T) {
	spec, err := loadSpec(petstoreFixturePath(t))
	if err != nil {
		t.Fatal(err)
	}
	spec.Components.SecuritySchemes["basicAuth"] = &apiSecurityScheme{Type: "http", Scheme: "basic"}
	generated, err := emitClient(spec, "Petstore", "petstore_client")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	code := runHelp(&output, []string{"generate-client"})

	if code != 0 {
		t.Fatalf("help exit code: %d", code)
	}
	help := output.String()
	for _, contract := range []string{
		"PetstoreClient(string baseUrl, dict<string, any> auth = {})",
		"bearerToken", "basicUser", "basicPassword", "apiKey", "RuntimeError",
	} {
		if !strings.Contains(help, contract) || !strings.Contains(generated, contract) {
			t.Errorf("help and generated API must both describe %q", contract)
		}
	}
	for _, obsolete := range []string{"errors.HttpException", "config dict's \"baseUrl\"", "security` clause"} {
		if strings.Contains(help, obsolete) {
			t.Errorf("help retains unsupported contract %q", obsolete)
		}
	}
}
