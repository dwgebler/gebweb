package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

func runSearch(args []string) int {
	if len(args) == 0 || (len(args) == 1 && hasHelpFlag(args)) {
		printSearchHelp(os.Stdout)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "reindex":
		return runSearchReindex(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "gebweb search: unknown subcommand %q (reindex)\n", args[0])
		return 2
	}
}

func printSearchHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb search reindex [<Entity>] [--entry <file>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Rebuild the full-text index of every @Searchable entity, or of the")
	fmt.Fprintln(w, "entity class named <Entity>, from the rows already in its table.")
	fmt.Fprintln(w, "On SQLite the FTS5 table is rebuilt; on PostgreSQL the GIN index is")
	fmt.Fprintln(w, "reindexed. MySQL is not supported.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The command runs the entry file with GEBWEB_SEARCH_REINDEX set;")
	fmt.Fprintln(w, "gebweb.cli and gebweb.serve then reindex instead of serving, using")
	fmt.Fprintln(w, "the database the app configures at startup.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <file>   The app entry. Default: src/main.gb.")
}

type reindexResult struct {
	Entity string `json:"entity"`
	Table  string `json:"table"`
	Rows   int    `json:"rows"`
}

func runSearchReindex(args []string) int {
	if hasHelpFlag(args) {
		printSearchHelp(os.Stdout)
		return 0
	}
	entry := "src/main.gb"
	entity := ""
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			if entity != "" {
				fmt.Fprintf(os.Stderr, "gebweb search reindex: unexpected argument %q\n", args[i])
				return 2
			}
			entity = args[i]
			continue
		}
		if args[i] != "--entry" {
			fmt.Fprintf(os.Stderr, "gebweb search reindex: unknown flag %q\n", args[i])
			return 2
		}
		if i+1 >= len(args) {
			fmt.Fprintf(os.Stderr, "gebweb search reindex: %s needs a value\n", args[i])
			return 2
		}
		entry = args[i+1]
		i++
	}
	if !fileExists(entry) {
		fmt.Fprintf(os.Stderr, "gebweb search reindex: entry %s not found (pass --entry)\n", entry)
		return 1
	}
	report, err := os.CreateTemp("", "gebweb-reindex-*.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb search reindex: %v\n", err)
		return 1
	}
	reportPath := report.Name()
	report.Close()
	os.Remove(reportPath)
	defer os.Remove(reportPath)
	cmd := exec.Command("geblang", entry)
	cmd.Env = append(os.Environ(), "GEBWEB_SEARCH_REINDEX="+reportPath, "GEBWEB_SEARCH_ENTITY="+entity)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb search reindex: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gebweb search reindex: %s did not call gebweb.cli or gebweb.serve, so nothing was reindexed\n", entry)
		return 1
	}
	var done []reindexResult
	if err := json.Unmarshal(raw, &done); err != nil {
		fmt.Fprintf(os.Stderr, "gebweb search reindex: reading the report: %v\n", err)
		return 1
	}
	if len(done) == 0 {
		fmt.Println("no @Searchable entities found")
		return 0
	}
	for _, r := range done {
		fmt.Printf("reindexed %s (%s): %d rows\n", r.Entity, r.Table, r.Rows)
	}
	return 0
}
