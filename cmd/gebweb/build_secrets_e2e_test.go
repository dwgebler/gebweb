package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRefusesResourcesEntriesThatIncludeSecretsFiles(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	cases := map[string][]string{
		"resources:\n  - config\n  - templates\n":       {`"config"`, "config/secrets.key", "config/secrets.enc", "config/secrets/prod.key"},
		"resources:\n  - .\n":                           {`"."`, "config/secrets/prod.key"},
		"resources:\n  - config/secrets\n":              {`"config/secrets"`, "config/secrets/prod.key"},
		"resources:\n  - config/*.key\n  - templates\n": {`"config/*.key"`, "config/secrets.key"},
		"resources:\n  - config/secrets.enc\n":          {`"config/secrets.enc"`, "config/secrets.enc"},
		"resources:\n  - ./config/\n":                   {`"./config/"`, "config/secrets/prod.key"},
	}
	for resources, want := range cases {
		t.Run(resources, func(t *testing.T) {
			project := t.TempDir()
			writeEmbedConfigProject(t, project, framework, resources)
			writeFile(t, project, "config/secrets/prod.key", "PERENVKEYMARKER9t4y\n")
			chdir(t, project)
			t.Setenv("GEBLANG_BIN", bin)
			built := filepath.Join(t.TempDir(), "cfgapp")

			code, stderr := captureBuildStderr(t, func() int { return runBuild([]string{"--out", built, "--no-swagger"}) })

			if code == 0 {
				t.Fatalf("build succeeded:\n%s", stderr)
			}
			if _, err := os.Stat(built); !os.IsNotExist(err) {
				t.Errorf("build wrote %s", built)
			}
			for _, part := range append(want, "list the specific files or subfolders") {
				if !strings.Contains(stderr, part) {
					t.Errorf("stderr lacks %q:\n%s", part, stderr)
				}
			}
		})
	}
}

func TestBuildRefusesLinkedOrAliasedSecretsAndSaysNothingIsLeftOut(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	for _, entry := range []string{"keylink.txt", "../%s/config", "../%s/config/secrets/prod.key", "public"} {
		t.Run(entry, func(t *testing.T) {
			project := t.TempDir()
			resources := strings.ReplaceAll(entry, "%s", filepath.Base(project))
			writeEmbedConfigProject(t, project, framework, "resources:\n  - "+resources+"\n")
			writeFile(t, project, "config/secrets/prod.key", "PERENVKEYMARKER9t4y\n")
			writeFile(t, project, "public/robots.txt", "")
			if err := os.Symlink("config/secrets/prod.key", filepath.Join(project, "keylink.txt")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			if err := os.Symlink("../config/secrets/prod.key", filepath.Join(project, "public", "k.txt")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			chdir(t, project)
			t.Setenv("GEBLANG_BIN", bin)
			built := filepath.Join(t.TempDir(), "cfgapp")

			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			orig := os.Stdout
			os.Stdout = w
			code, _ := captureBuildStderr(t, func() int { return runBuild([]string{"--out", built, "--no-swagger"}) })
			w.Close()
			os.Stdout = orig
			out, _ := io.ReadAll(r)
			printed := string(out)

			if code == 0 {
				t.Fatal("build succeeded")
			}
			if _, err := os.Stat(built); !os.IsNotExist(err) {
				t.Errorf("build wrote %s", built)
			}
			if strings.Contains(printed, "is not embedded") {
				t.Errorf("build said a secrets file is not embedded:\n%s", printed)
			}
		})
	}
}

func TestBuildWithSpecificResourcesAndStagedConfigLeavesOutSecretsFiles(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	markers := map[string]string{
		"config/secrets.key":      "LEGACYKEYMARKER7q2w",
		"config/secrets.enc":      "LEGACYVAULTMARKER8e3r",
		"config/secrets/prod.key": "PERENVKEYMARKER9t4y",
	}
	project := t.TempDir()
	writeEmbedConfigProject(t, project, framework, "resources:\n  - templates\n  - config/services.yaml\n  - config/secrets/prod\n")
	for file, marker := range markers {
		writeFile(t, project, file, marker+"\n")
	}
	writeFile(t, project, "config/secrets/prod/TITLE.enc", "ENCRYPTEDVALUEMARKER\n")
	chdir(t, project)
	t.Setenv("GEBLANG_BIN", bin)
	built := filepath.Join(t.TempDir(), "cfgapp")

	printed := captureStdout(t, func() int { return runBuild([]string{"--out", built, "--no-swagger"}) })

	data, err := os.ReadFile(built)
	if err != nil {
		t.Fatalf("no binary: %v\n%s", err, printed)
	}
	for file, marker := range markers {
		if bytes.Contains(data, []byte(marker)) {
			t.Errorf("binary embeds %s", file)
		}
		if !strings.Contains(printed, file+" is not embedded") {
			t.Errorf("build output does not report leaving out %s:\n%s", file, printed)
		}
	}
	if !bytes.Contains(data, []byte("ENCRYPTEDVALUEMARKER")) {
		t.Errorf("binary does not embed the per-environment secret file")
	}
	checkEmbeddedApp(t, startBuiltApp(t, built, t.TempDir()), "Embedded prod", false)
}

func TestManifestSecretsConflictsNamePerEnvironmentKeys(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", "parameters: {}\n")
	writeFile(t, root, "config/secrets/prod.key", "key")
	writeFile(t, root, "config/secrets/prod/A.enc", "value")
	cases := map[string]int{
		"resources:\n  - config\n":              1,
		"resources:\n  - config/secrets\n":      1,
		"resources:\n  - config/secrets/*\n":    1,
		"resources:\n  - .\n":                   1,
		"resources:\n  - config/*.yaml\n":       0,
		"resources:\n  - config/secrets/prod\n": 0,
	}
	for manifest, want := range cases {
		writeFile(t, root, "geblang.yaml", manifest)

		got, err := manifestSecretsConflicts("geblang.yaml")

		if err != nil || len(got) != want {
			t.Errorf("%q: conflicts %v (%v), want %d", manifest, got, err, want)
		}
	}
}
