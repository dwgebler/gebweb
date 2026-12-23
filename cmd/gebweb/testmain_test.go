package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
)

// Children inherit the isolated temp dir, so built binaries and test runs never extract into the real one.
func TestMain(m *testing.M) {
	if args := os.Getenv(secretsEditHelperEnv); args != "" {
		os.Exit(runSecrets(strings.Fields(args)))
	}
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
