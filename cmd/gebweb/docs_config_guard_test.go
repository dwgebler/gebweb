package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	sectionClaim       = regexp.MustCompile(`(?s)\b(?:claimFeature|markCodeOwned)\(\s*app,\s*"([A-Za-z0-9_]+)"(.*?)\);`)
	quotedName         = regexp.MustCompile(`"([a-z][A-Za-z0-9]*)"`)
	facadeFunc         = regexp.MustCompile(`(?m)^export func ([a-z][A-Za-z0-9]*)\(`)
	connectionRegister = regexp.MustCompile(`noteCodeRegistration\(app, classRef, "([a-zA-Z]+)"\)`)
	connectionBuild    = regexp.MustCompile(`\bdb\.(?:connect|Connection)\(`)
)

// configRegistry maps each facade call that configures a feature in code to the services.yaml section that covers it.
type configRegistry struct {
	calls     map[string]string
	registers []string
}

// loadConfigRegistry reads the framework source, so a new section and its use* call are guarded without a hand list.
func loadConfigRegistry(src string) (configRegistry, error) {
	facade, err := os.ReadFile(filepath.Join(src, "gebweb.gb"))
	if err != nil {
		return configRegistry{}, err
	}
	exported := map[string]bool{}
	for _, m := range facadeFunc.FindAllStringSubmatch(string(facade), -1) {
		exported[m[1]] = true
	}
	files, err := filepath.Glob(filepath.Join(src, "*.gb"))
	if err != nil {
		return configRegistry{}, err
	}
	reg := configRegistry{calls: map[string]string{}}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return configRegistry{}, err
		}
		for _, m := range sectionClaim.FindAllStringSubmatch(string(raw), -1) {
			for _, q := range quotedName.FindAllStringSubmatch(m[2], -1) {
				if exported[q[1]] {
					reg.calls[q[1]] = m[1]
				}
			}
		}
		for _, m := range connectionRegister.FindAllStringSubmatch(string(raw), -1) {
			if exported[m[1]] {
				reg.registers = append(reg.registers, m[1])
			}
		}
	}
	sort.Strings(reg.registers)
	return reg, nil
}

// codeConfigFindings lists what a block configures in code that a section covers.
func codeConfigFindings(code string, reg configRegistry) []string {
	var found []string
	for call, section := range reg.calls {
		if strings.Contains(code, "gebweb."+call+"(") {
			found = append(found, fmt.Sprintf("gebweb.%s (section %s)", call, section))
		}
	}
	for _, call := range reg.registers {
		if regexp.MustCompile(`gebweb\.` + call + `\(\s*[A-Za-z_][A-Za-z0-9_.]*\s*,\s*db\.Connection\b`).MatchString(code) {
			found = append(found, fmt.Sprintf("gebweb.%s of db.Connection (section database)", call))
		}
	}
	if connectionBuild.MatchString(code) {
		found = append(found, "db.connect / db.Connection (section database)")
	}
	sort.Strings(found)
	return found
}

func codeConfigProblem(ex docExample, reg configRegistry) string {
	if ex.malformed || !ex.geblang || (ex.kind != "run" && ex.kind != "file") {
		return ""
	}
	found := codeConfigFindings(ex.code, reg)
	if ex.codeConfig != nil {
		if len(found) == 0 {
			return "doctest:code-config marks a block that configures nothing in code"
		}
		return ""
	}
	if len(found) == 0 {
		return ""
	}
	return "configures in code what a config/services.yaml section covers: " + strings.Join(found, ", ") +
		"; use the section, or mark the block <!-- doctest:code-config REASON -->"
}

func frameworkSourceDir(t *testing.T) string {
	t.Helper()
	dir := firstExistingDir("../../gebweb/src", "../../src")
	if dir == "" {
		t.Skip("framework source not found")
	}
	return dir
}

func TestManualExampleConfigRegistryDerivesFromFrameworkSource(t *testing.T) {
	reg, err := loadConfigRegistry(frameworkSourceDir(t))
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"useCsrf": "csrf", "useMailer": "mailer", "useSession": "session", "useStorage": "storage",
		"useJobs": "jobs", "useCacheStore": "cache", "useLocks": "locks", "useI18n": "i18n",
		"useWebhooks": "webhooks", "useDocsAuth": "docsAuth", "useAuth": "auth", "authFlows": "auth_flows",
		"useMessageQueue": "messaging", "useMessageTopic": "messaging", "useViews": "views",
		"useTransactions": "transactions", "useFeatures": "features",
	}
	for call, section := range want {
		if reg.calls[call] != section {
			t.Errorf("registry maps %s to %q, want %q", call, reg.calls[call], section)
		}
	}
	if got := strings.Join(reg.registers, ","); got != "register,registerInstance,registerPerRequest" {
		t.Errorf("connection registrations = %s", got)
	}
}

func TestManualExampleCodeConfigGuard(t *testing.T) {
	reg, err := loadConfigRegistry(frameworkSourceDir(t))
	if err != nil {
		t.Fatal(err)
	}
	oldEntry := "let conn = db.connect(\"sqlite\", \"notes.db\");\nlet app = gebweb.app();\ngebweb.registerInstance(app, db.Connection, conn);\ngebweb.useCsrf(app);"
	block := func(markers, code string) docExample {
		return onlyExample(t, markers+"\n```gb\n"+code+"\n```\n\n```text\n\n```\n")
	}

	flagged := codeConfigProblem(block("<!-- doctest:run -->", oldEntry), reg)
	exempt := codeConfigProblem(block("<!-- doctest:code-config tests build the connection -->\n<!-- doctest:run -->", oldEntry), reg)
	idle := codeConfigProblem(block("<!-- doctest:code-config no reason to -->\n<!-- doctest:run -->", "let app = gebweb.app();"), reg)
	fragment := codeConfigProblem(onlyExample(t, "<!-- doctest:fragment context=app -->\n```gb\ngebweb.useCsrf(app);\n```\n"), reg)
	_, noReason := parseDocExamples("<!-- doctest:code-config -->\n<!-- doctest:run -->\n```gb\ngebweb.useCsrf(app);\n```\n\n```text\n\n```\n")
	_, onFragment := parseDocExamples("<!-- doctest:code-config tests -->\n<!-- doctest:fragment context=app -->\n```gb\ngebweb.useCsrf(app);\n```\n")

	for _, want := range []string{"db.connect / db.Connection (section database)", "gebweb.registerInstance of db.Connection (section database)", "gebweb.useCsrf (section csrf)"} {
		if !strings.Contains(flagged, want) {
			t.Errorf("old entry point not flagged for %s: %q", want, flagged)
		}
	}
	if exempt != "" {
		t.Errorf("marked block flagged: %s", exempt)
	}
	if idle != "doctest:code-config marks a block that configures nothing in code" {
		t.Errorf("idle marker: %q", idle)
	}
	if fragment != "" {
		t.Errorf("fragment flagged: %s", fragment)
	}
	if len(noReason) != 1 || noReason[0].msg != "doctest:code-config needs a reason" {
		t.Errorf("missing reason: %v", noReason)
	}
	if len(onFragment) != 1 || onFragment[0].msg != "doctest:code-config applies only to doctest:run and doctest:file gb blocks" {
		t.Errorf("marker on a fragment: %v", onFragment)
	}
}

func TestManualExamplesConfigureThroughSections(t *testing.T) {
	reg, err := loadConfigRegistry(frameworkSourceDir(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := firstExistingDir("../../gebweb/docs", "../../docs")
	if dir == "" {
		t.Skip("gebweb manual not found")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		examples, _ := parseDocExamples(string(raw))
		for _, ex := range examples {
			if msg := codeConfigProblem(ex, reg); msg != "" {
				t.Errorf("%s:%d: %s", path, ex.line, msg)
			}
		}
	}
}
