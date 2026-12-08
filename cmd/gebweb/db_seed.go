package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
)

func runDB(args []string) int {
	if len(args) == 0 || (len(args) == 1 && hasHelpFlag(args)) {
		printDBHelp(os.Stdout)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "seed":
		return runDBSeed(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "gebweb db: unknown subcommand %q (seed)\n", args[0])
		return 2
	}
}

func printDBHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb db seed [--class <Name>] [--entry <file>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run the app's seeders: every loaded class that extends gebweb.Seeder,")
	fmt.Fprintln(w, "in ascending order() and then by class name, inside one transaction")
	fmt.Fprintln(w, "on the app's database (the database section of config/services.yaml).")
	fmt.Fprintln(w, "A failing seeder rolls back every seeder of the run.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The command runs the entry file with GEBWEB_SEED set; gebweb.cli and")
	fmt.Fprintln(w, "gebweb.serve then seed instead of serving, so the app builds its")
	fmt.Fprintln(w, "container and connection exactly as it does at startup.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --class <Name>   Run only the seeder class with this name.")
	fmt.Fprintln(w, "  --entry <file>   The app entry. Default: src/main.gb.")
}

func runDBSeed(args []string) int {
	if hasHelpFlag(args) {
		printDBHelp(os.Stdout)
		return 0
	}
	entry := "src/main.gb"
	class := ""
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			fmt.Fprintf(os.Stderr, "gebweb db seed: %s needs a value\n", args[i])
			return 2
		}
		switch args[i] {
		case "--class":
			class = args[i+1]
		case "--entry":
			entry = args[i+1]
		default:
			fmt.Fprintf(os.Stderr, "gebweb db seed: unknown flag %q\n", args[i])
			return 2
		}
		i++
	}
	if !fileExists(entry) {
		fmt.Fprintf(os.Stderr, "gebweb db seed: entry %s not found (pass --entry)\n", entry)
		return 1
	}
	report, err := os.CreateTemp("", "gebweb-seed-*.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb db seed: %v\n", err)
		return 1
	}
	reportPath := report.Name()
	report.Close()
	os.Remove(reportPath)
	defer os.Remove(reportPath)
	cmd := exec.Command("geblang", entry)
	cmd.Env = append(os.Environ(), "GEBWEB_SEED="+reportPath, "GEBWEB_SEED_CLASS="+class)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb db seed: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb db seed: %s did not call gebweb.cli or gebweb.serve, so nothing was seeded\n", entry)
		return 1
	}
	var ran []string
	if err := json.Unmarshal(raw, &ran); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb db seed: reading the seed report: %v\n", err)
		return 1
	}
	if len(ran) == 0 {
		fmt.Println("no seeders found")
		return 0
	}
	for _, name := range ran {
		fmt.Printf("seeded %s\n", name)
	}
	return 0
}
