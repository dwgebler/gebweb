package main

import (
	"fmt"
	"slices"
	"strings"
)

// projectType describes what a `gebweb new --type` generates and which options apply to it.
type projectType struct {
	name     string
	summary  string
	gebweb   bool     // a Gebweb app configured by config/services.yaml
	public   bool     // answers public HTTP, so the security profile and proxies apply
	pages    bool     // server-rendered pages with sessions, CSRF and assets
	auths    []string // --auth values; the first is the default
	services []string // --with groups the type accepts; nil accepts every group
}

var projectTypes = []projectType{
	{"app", "server-rendered app", true, true, true, []string{"none", "accounts"}, nil},
	{"api", "JSON API", true, true, false, []string{"none", "accounts", "apikey"}, nil},
	{"realtime", "WebSocket and SSE app", true, true, true, []string{"none", "session", "token"}, withoutGroups("auth")},
	{"mcp", "MCP server over HTTP", true, true, false, []string{"apikey", "jwt", "oauth", "none"}, withoutGroups("auth")},
	{"agent", "LLM agent API", true, true, false, []string{"none", "accounts", "apikey"}, nil},
	{"worker", "background worker", true, false, false, []string{"none", "token"}, []string{"redis", "jobs", "scheduler", "broker", "logging", "secrets"}},
	{"mcp-stdio", "MCP server over stdio", false, false, false, nil, []string{}},
	{"serve", "app for geblang serve (Geblang 1.54.0 or later)", false, false, false, nil, []string{}},
}

func withoutGroups(names ...string) []string {
	var out []string
	for _, g := range serviceGroups {
		if !slices.Contains(names, g.name) {
			out = append(out, g.name)
		}
	}
	return out
}

func typeNames() []string {
	var names []string
	for _, t := range projectTypes {
		names = append(names, t.name)
	}
	return names
}

func findType(name string) (projectType, bool) {
	for _, t := range projectTypes {
		if t.name == name {
			return t, true
		}
	}
	return projectType{}, false
}

func (t projectType) accepts(group string) bool {
	return t.services == nil || slices.Contains(t.services, group)
}

func (opts newOptions) kind() projectType {
	t, _ := findType(opts.typ)
	return t
}

// pages reports a server-rendered project: templates, assets, sessions and CSRF.
func (opts newOptions) pages() bool {
	return opts.kind().pages
}

// checkTypeOptions refuses flags that do not apply to the type and settles --auth against --with auth.
func checkTypeOptions(opts *newOptions, set map[string]bool) error {
	t, ok := findType(opts.typ)
	if !ok {
		return fmt.Errorf("unknown --type %q (want %s)", opts.typ, strings.Join(typeNames(), ", "))
	}
	refuse := func(flag string) error {
		return fmt.Errorf("%s does not apply to a %s project", flag, t.name)
	}
	if !t.public {
		for flag, key := range map[string]string{"--security": "security", "--trusted-proxies": "proxies"} {
			if set[key] {
				return refuse(flag)
			}
		}
	}
	if !t.gebweb {
		for flag, key := range map[string]string{"--db": "db", "--port": "port", "--with": "with", "--auth": "auth"} {
			if set[key] {
				return refuse(flag)
			}
		}
	}
	for group := range opts.services {
		if !t.accepts(group) {
			if group == "auth" {
				return fmt.Errorf("--with auth does not apply to a %s project; choose --auth (%s)", t.name, strings.Join(t.auths, ", "))
			}
			return refuse("--with " + group)
		}
	}
	if opts.services.on("auth") {
		if set["auth"] && opts.auth != "accounts" {
			return fmt.Errorf("--with auth and --auth %s conflict; --with auth means --auth accounts", opts.auth)
		}
		opts.auth = "accounts"
	}
	if opts.auth == "" {
		if len(t.auths) > 0 {
			opts.auth = t.auths[0]
		}
		return nil
	}
	if !slices.Contains(t.auths, opts.auth) {
		return fmt.Errorf("unknown --auth %q for a %s project (want %s)", opts.auth, t.name, strings.Join(t.auths, ", "))
	}
	if opts.auth == "accounts" || (t.name == "realtime" && opts.auth == "session") {
		opts.services["auth"] = ""
	}
	return nil
}

// tokenAuth is a realtime project whose callers present a JWT instead of signing in.
func tokenAuth(opts newOptions) bool {
	return opts.typ == "realtime" && opts.auth == "token"
}

func signsWithJWTSecret(opts newOptions) bool {
	return tokenAuth(opts) || (opts.typ == "mcp" && opts.auth == "jwt") || (opts.services.on("auth") && !opts.pages())
}

func scaffoldedSummary(opts newOptions) string {
	t := opts.kind()
	parts := []string{t.name}
	if t.gebweb {
		parts = append(parts, opts.db)
	}
	if t.public {
		parts = append(parts, opts.security.profile+" security")
	}
	if opts.auth != "" && opts.auth != "none" {
		parts = append(parts, opts.auth+" auth")
	}
	return fmt.Sprintf("scaffolded %s/ (%s)", opts.name, strings.Join(parts, ", "))
}

func nextSteps(opts newOptions) string {
	switch opts.typ {
	case "mcp-stdio":
		return "  geblang install\n  geblang test tests/\n"
	case "serve":
		return "  geblang install\n  geblang serve --dev src/main.gb\n"
	case "worker":
		return "  geblang install\n  gebweb migrate up\n  gebweb worker --entry " + opts.namespace + ".worker\n"
	}
	return "  geblang install\n  gebweb migrate up\n  gebweb dev\n"
}
