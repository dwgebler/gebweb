package main

import (
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestManualExamplePrograms(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	bin, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	var programs []string
	err = filepath.WalkDir(filepath.Join(framework, "examples"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "build" || d.Name() == "vendor" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, ".gb") {
			rel, err := filepath.Rel(framework, path)
			programs = append(programs, rel)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) == 0 {
		t.Fatal("no example programs found")
	}
	for _, program := range programs {
		t.Run(filepath.ToSlash(program), func(t *testing.T) {
			cmd := exec.Command(bin, "check", "--strict", program)
			cmd.Dir = framework
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}
