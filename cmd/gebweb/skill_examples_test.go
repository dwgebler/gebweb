package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const skillDir = "../../.claude/skills/gebweb"

var manualLink = regexp.MustCompile(`https://geblang\.com/gebweb/docs/([A-Za-z0-9_/.-]+)\.html`)

func skillMarkdownFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"*.md", "references/*.md"} {
		matches, err := filepath.Glob(filepath.Join(skillDir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	return files
}

func TestSkillExamples(t *testing.T) {
	files := skillMarkdownFiles(t)
	if len(files) == 0 {
		t.Skip("gebweb skill not found")
	}
	bin, framework := scaffoldToolchain(t)
	manual := firstExistingDir("../../gebweb/docs", "../../docs")
	if manual == "" {
		t.Skip("gebweb manual not found")
	}
	abs, err := filepath.Abs(manual)
	if err != nil {
		t.Fatal(err)
	}
	tc := docToolchain{bin: bin, framework: framework, contexts: filepath.Join(abs, "doctest"), excerpts: framework}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), strictMarker) {
			t.Errorf("%s: missing %s", path, strictMarker)
		}
		tc.verifyChapter(t, path)
	}
}

func TestSkillManualLinksResolve(t *testing.T) {
	manual := firstExistingDir("../../gebweb/docs", "../../docs")
	if manual == "" {
		t.Skip("gebweb manual not found")
	}
	chapters, err := filepath.Glob(filepath.Join(manual, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]bool{}
	for _, chapter := range chapters {
		name := strings.TrimSuffix(filepath.Base(chapter), ".md")
		if i := strings.Index(name, "-"); i >= 0 && i+1 < len(name) {
			name = name[i+1:]
		}
		pages[name] = true
	}
	for _, path := range skillMarkdownFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range manualLink.FindAllStringSubmatch(string(raw), -1) {
			if !pages[m[1]] {
				t.Errorf("%s: %s names no manual chapter", path, m[0])
			}
		}
	}
}
