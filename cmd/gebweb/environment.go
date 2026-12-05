package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func projectEnvironment(root string, inherited []string) (map[string]string, error) {
	values := map[string]string{}
	for _, entry := range inherited {
		key, value, found := strings.Cut(entry, "=")
		if found {
			values[key] = value
		}
	}
	for _, name := range []string{".env.local", ".env"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		fileValues := map[string]string{}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			key, value, found := strings.Cut(line, "=")
			key = strings.TrimSpace(key)
			if !found || key == "" {
				continue
			}
			fileValues[key] = environmentValue(value)
		}
		for key, value := range fileValues {
			if _, exists := values[key]; !exists {
				values[key] = value
			}
		}
	}
	return values, nil
}

func environmentValue(value string) string {
	value = strings.TrimLeft(value, " \t")
	if len(value) > 1 && (value[0] == '"' || value[0] == '\'') {
		if end := strings.LastIndexByte(value, value[0]); end > 0 {
			inner := value[1:end]
			if value[0] == '"' {
				inner = strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`, `\\`, `\`).Replace(inner)
			}
			return inner
		}
	}
	if at := strings.Index(value, " #"); at >= 0 {
		value = value[:at]
	}
	return strings.TrimRight(value, " \t")
}

func migrationConnection(values map[string]string) (string, string, error) {
	dsn := values["DATABASE_URL"]
	if dsn == "" {
		return "", "", fmt.Errorf("DATABASE_URL is not set (configure the process, .env.local or .env)")
	}
	for _, prefix := range []string{"sqlite:", "postgres:", "postgresql:", "mysql://"} {
		if strings.HasPrefix(dsn, prefix) {
			return splitDSN(dsn)
		}
	}
	switch values["DB_DRIVER"] {
	case "sqlite", "mysql":
		return values["DB_DRIVER"], dsn, nil
	case "postgres", "pgvector":
		return "pgx", dsn, nil
	default:
		return "", "", fmt.Errorf("set DB_DRIVER to sqlite, postgres or mysql for a driver connection string, or use a scheme-prefixed DATABASE_URL")
	}
}
