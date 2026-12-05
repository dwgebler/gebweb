package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// distDburlDir is the gebweb-dist copy of pkg/dburl; GEBWEB_DIST_DIR overrides the sibling checkout.
func distDburlDir() string {
	if dir := os.Getenv("GEBWEB_DIST_DIR"); dir != "" {
		return filepath.Join(dir, "internal", "dburl")
	}
	return filepath.Join("..", "..", "..", "gebweb-dist", "internal", "dburl")
}

func goSources(t *testing.T, dir string) map[string]string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(path)] = normaliseDburlSource(string(data))
	}
	return out
}

func normaliseDburlSource(src string) string {
	lines := strings.Split(src, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if strings.HasPrefix(line, "package ") {
			continue
		}
		kept = append(kept, strings.ReplaceAll(line, "github.com/dwgebler/gebweb/internal/", "geblang/pkg/"))
	}
	return strings.Join(kept, "\n")
}

func TestDistDatabaseURLParserMatchesEngine(t *testing.T) {
	engineDir := filepath.Join("..", "..", "pkg", "dburl")
	distDir := distDburlDir()
	for _, dir := range []string{engineDir, distDir} {
		if _, err := os.Stat(dir); err != nil {
			t.Skipf("%s not present", dir)
		}
	}
	engine, dist := goSources(t, engineDir), goSources(t, distDir)
	names := map[string]bool{}
	for name := range engine {
		names[name] = true
	}
	for name := range dist {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, name := range sorted {
		e, inEngine := engine[name]
		d, inDist := dist[name]
		switch {
		case !inEngine:
			t.Errorf("%s exists only in %s", name, distDir)
		case !inDist:
			t.Errorf("%s is missing from %s; copy pkg/dburl/%s", name, distDir, name)
		case e != d:
			t.Errorf("%s in %s has drifted from pkg/dburl/%s; copy it again", name, distDir, name)
		}
	}
}
