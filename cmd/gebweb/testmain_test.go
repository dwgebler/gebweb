package main

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

// Children inherit the isolated temp dir, so built binaries and test runs never extract into the real one.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gebweb-cli-tmp-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	vars := []string{"TMPDIR"}
	if runtime.GOOS == "windows" {
		vars = append(vars, "TMP", "TEMP")
	}
	for _, name := range vars {
		os.Setenv(name, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
