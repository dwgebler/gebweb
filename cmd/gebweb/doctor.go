package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func printDoctorHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb doctor [--entry PATH] [--static] [--strict]")
	fmt.Fprintln(w, "Check the manifest, installed toolchain and strict source diagnostics.")
	fmt.Fprintln(w, "Normally also start the app in route-printing mode (opening configured")
	fmt.Fprintln(w, "connections and building controllers) to validate DI, required settings")
	fmt.Fprintln(w, "and routes without starting a listener.")
	fmt.Fprintln(w, "Setup code still runs; --static skips that bootstrap step.")
	fmt.Fprintln(w, "Warns about key files under config/ that git tracks, literal values or")
	fmt.Fprintln(w, ":- defaults under secret-like keys in config/, and parameters whose")
	io.WriteString(w, "%env()% variables or %secret()% secrets are not set (names only).\n")
	fmt.Fprintln(w, "Warns about configuration sections that code overrides; --strict makes")
	fmt.Fprintln(w, "warnings fail the check (exit 1).")
	fmt.Fprintln(w, "The entry defaults to src/main.gb. GEBLANG_BIN overrides geblang on PATH.")
}

func runDoctor(args []string) int { return doctorTo(os.Stdout, args) }

func doctorTo(output io.Writer, args []string) int {
	if hasHelpFlag(args) {
		printDoctorHelp(output)
		return 0
	}
	entry := "src/main.gb"
	static := false
	strict := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--static":
			static = true
		case "--strict":
			strict = true
		case "--entry":
			if i+1 >= len(args) {
				fmt.Fprintln(output, "error: --entry needs a path")
				return 2
			}
			i++
			entry = args[i]
		default:
			fmt.Fprintf(output, "error: unknown doctor option %s\n", args[i])
			return 2
		}
	}
	raw, err := os.ReadFile("geblang.yaml")
	if err != nil {
		fmt.Fprintf(output, "error: read geblang.yaml: %v; run doctor from the project root\n", err)
		return 1
	}
	var manifest struct {
		Name   string `yaml:"name"`
		Source string `yaml:"source"`
	}
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		fmt.Fprintf(output, "error: invalid geblang.yaml: %v\n", err)
		return 1
	}
	if manifest.Source == "" {
		manifest.Source = "src"
	}
	if !fileExists(entry) {
		fmt.Fprintf(output, "error: entry %s not found; choose --entry PATH\n", entry)
		return 1
	}
	fmt.Fprintf(output, "ok: project %s, entry %s\n", manifest.Name, entry)
	binary := os.Getenv("GEBLANG_BIN")
	if binary == "" {
		binary, err = exec.LookPath("geblang")
	}
	if err != nil || binary == "" {
		fmt.Fprintln(output, "error: geblang not found; install the toolchain or set GEBLANG_BIN")
		return 1
	}
	run := func(extra []string, command ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, command...)
		cmd.Env = append(os.Environ(), extra...)
		result, err := cmd.CombinedOutput()
		return string(result), err
	}
	versionOutput, err := run(nil, "--version")
	if err != nil {
		fmt.Fprintf(output, "error: cannot run geblang: %v\n", err)
		return 1
	}
	fmt.Fprintf(output, "ok: %s\n", strings.TrimSpace(versionOutput))
	values, err := projectEnvironment(".", os.Environ())
	if err != nil {
		fmt.Fprintf(output, "error: environment files: %v\n", err)
		return 1
	}
	secretWarnings := doctorSecretWarnings(values)
	for _, warning := range secretWarnings {
		fmt.Fprintf(output, "warning: %s\n", warning)
	}
	if result, err := run(nil, "check", "--strict", manifest.Source); err != nil {
		fmt.Fprintf(output, "error: strict source check failed; verify dependencies with `geblang install`\n%s", result)
		return 1
	}
	fmt.Fprintln(output, "ok: strict source check and dependency resolution")
	if static {
		fmt.Fprintln(output, "skipped: application setup and discovery (--static)")
		if strict && len(secretWarnings) > 0 {
			fmt.Fprintf(output, "error: %d configuration warning(s) with --strict\n", len(secretWarnings))
			return 1
		}
		return 0
	}
	result, err := run([]string{"GEBWEB_PRINT_ROUTES=1", "GEBWEB_DOCTOR=1"}, "run", entry)
	if err != nil {
		fmt.Fprintf(output, "error: application setup/discovery failed; check configuration, migrations and DI registrations\n%s", result)
		return 1
	}
	fmt.Fprintln(output, "ok: application setup and discovery")
	result, warnings := splitDoctorWarnings(result)
	for _, warning := range warnings {
		fmt.Fprintf(output, "warning: %s\n", warning)
	}
	result, notes := splitPrefixedLines(result, doctorNotePrefix)
	for _, note := range notes {
		fmt.Fprintf(output, "note: %s\n", note)
	}
	fmt.Fprint(output, result)
	routes := 0
	for _, line := range strings.Split(result, "\n") {
		for _, method := range []string{"GET ", "POST ", "PUT ", "PATCH ", "DELETE ", "HEAD ", "OPTIONS "} {
			if strings.HasPrefix(line, method) {
				routes++
				break
			}
		}
	}
	if routes == 0 {
		candidates, _ := filepath.Glob(filepath.Join(manifest.Source, "*_controller.gb"))
		if len(candidates) > 0 {
			fmt.Fprintln(output, "error: no application routes registered; import controller modules from src/app.gb")
			return 1
		}
		fmt.Fprintln(output, "note: no application routes registered; discovery only sees imported modules")
	}
	if total := len(warnings) + len(secretWarnings); strict && total > 0 {
		fmt.Fprintf(output, "error: %d configuration warning(s) with --strict\n", total)
		return 1
	}
	return 0
}

const (
	doctorWarningPrefix = "gebweb-doctor-warning: "
	doctorNotePrefix    = "gebweb-doctor-note: "
)

func splitDoctorWarnings(output string) (string, []string) {
	return splitPrefixedLines(output, doctorWarningPrefix)
}

func splitPrefixedLines(output, prefix string) (string, []string) {
	var kept []string
	var found []string
	for _, line := range strings.SplitAfter(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			found = append(found, strings.TrimSpace(strings.TrimPrefix(line, prefix)))
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, ""), found
}
