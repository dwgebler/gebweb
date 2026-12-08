package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// projectEnvironment layers .env.local (.env.test when GEBWEB_ENV is test) and .env under the inherited variables, like gebweb.app.
func projectEnvironment(root string, inherited []string) (map[string]string, error) {
	values := map[string]string{}
	for _, entry := range inherited {
		key, value, found := strings.Cut(entry, "=")
		if found {
			values[key] = value
		}
	}
	names := []string{".env.local", ".env"}
	if normalisedEnv(values["GEBWEB_ENV"]) == "test" {
		names[0] = ".env.test"
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		fileValues, err := parseDotenv(string(raw), name)
		if err != nil {
			return nil, err
		}
		for key, value := range fileValues {
			if _, exists := values[key]; !exists {
				values[key] = value
			}
		}
	}
	return values, nil
}

func normalisedEnv(raw string) string {
	env := strings.ToLower(strings.TrimSpace(raw))
	switch env {
	case "", "production":
		return "prod"
	case "development":
		return "dev"
	}
	return env
}

// overlayEnv names the services_<env>.yaml overlay like gebweb.config: lower-cased, not aliased.
func overlayEnv(raw string) string {
	env := strings.ToLower(strings.TrimSpace(raw))
	if env == "" {
		return "prod"
	}
	return env
}

// parseDotenv follows the engine's dotenv rules; errors never echo the line, which may hold a secret.
func parseDotenv(text, file string) (map[string]string, error) {
	values := map[string]string{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			line = strings.TrimSpace(rest)
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return nil, fmt.Errorf("dotenv: %s: line %d: expected KEY=VALUE", file, i+1)
		}
		key := strings.TrimSpace(line[:eq])
		if key == "" {
			return nil, fmt.Errorf("dotenv: %s: line %d: empty key", file, i+1)
		}
		if strings.ContainsAny(key, " \t\v\f") {
			return nil, fmt.Errorf("dotenv: %s: line %d: invalid key", file, i+1)
		}
		values[key] = environmentValue(line[eq+1:])
	}
	return values, nil
}

var dotenvEscapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`)

func environmentValue(value string) string {
	value = strings.TrimLeft(value, " \t")
	if len(value) > 1 && (value[0] == '"' || value[0] == '\'') {
		if end := strings.LastIndexByte(value, value[0]); end > 0 {
			inner := value[1:end]
			if value[0] == '"' {
				inner = dotenvEscapes.Replace(inner)
			}
			return inner
		}
	}
	if at := strings.Index(value, " #"); at >= 0 {
		value = value[:at]
	}
	return strings.TrimRight(value, " \t")
}

// rawDSNDriver maps DB_DRIVER to the driver of a connection string without a URL scheme.
func rawDSNDriver(configured string) (string, error) {
	switch configured {
	case "sqlite", "mysql":
		return configured, nil
	case "postgres", "postgresql", "pgvector":
		return "postgres", nil
	}
	return "", fmt.Errorf("set DB_DRIVER to sqlite, postgres or mysql for a driver connection string, or use a scheme-prefixed database URL")
}

func migrationConnection(values map[string]string) (string, string, error) {
	return resolveDatabase(".", values, "")
}
