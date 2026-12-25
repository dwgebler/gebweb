package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenAPICommand_ExportsEveryScaffoldWithoutItsDatabase(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	want := map[string][]string{
		"app-none": {}, "app-accounts": {"cookieAuth"},
		"api-none": {}, "api-accounts": {"bearerAuth"}, "api-apikey": {"apiKeyAuth"},
		"realtime-none": {}, "realtime-session": {"cookieAuth"}, "realtime-token": {"bearerAuth"},
		"mcp-none": {}, "mcp-apikey": {"apiKeyAuth", "bearerAuth"}, "mcp-jwt": {"bearerAuth"}, "mcp-oauth": {"bearerAuth"},
		"agent-none": {}, "agent-accounts": {"bearerAuth"}, "agent-apikey": {"apiKeyAuth"},
	}
	for _, typ := range projectTypes {
		if !typ.public {
			continue
		}
		for _, auth := range typ.auths {
			name := typ.name + "-" + auth
			t.Run(name, func(t *testing.T) {
				project := scaffoldLocalProject(t, framework, typ.name, "sqlite", "--auth", auth)
				chdir(t, project)
				t.Setenv("DATABASE_URL", "postgres://app:pw@db.invalid/app")
				t.Setenv("GEBWEB_ENV", "")
				t.Setenv("OAUTH_PUBLIC_KEY", "unused")

				code := runOpenAPI([]string{"--out", "spec.json"})

				if code != 0 {
					t.Fatalf("exit code %d", code)
				}
				raw, err := os.ReadFile("spec.json")
				if err != nil {
					t.Fatal(err)
				}
				var spec struct {
					Components struct {
						SecuritySchemes map[string]any `json:"securitySchemes"`
					} `json:"components"`
				}
				if err := json.Unmarshal(raw, &spec); err != nil {
					t.Fatal(err)
				}
				got := []string{}
				for scheme := range spec.Components.SecuritySchemes {
					got = append(got, scheme)
				}
				slices.Sort(got)
				if schemes, known := want[name]; !known || !slices.Equal(got, schemes) {
					t.Fatalf("security schemes %v, want %v", got, want[name])
				}
			})
		}
	}
}
