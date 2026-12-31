package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// environmentNotices receives the .env notices; tests replace it.
var environmentNotices io.Writer = os.Stderr

const gebwebEnvVar = "GEBWEB_ENV"

// noticeShownVar tells the app, and later reads in this command, that the .env notices are printed.
const noticeShownVar = "GEBWEB_ENV_NOTICE"

// cliVar makes the app report a configuration mistake as one line with exit status 2.
const cliVar = "GEBWEB_CLI"

// prepareAppCommand prints the .env notices once, before a command that reads the project's environment or runs its app.
func prepareAppCommand(args []string) {
	os.Setenv(cliVar, "1")
	if hasHelpFlag(args) || slices.Contains(args, "--dev") || slices.ContainsFunc(args, choosesEnvironment) || !fileExists("geblang.yaml") {
		return
	}
	values, err := projectEnvironment(".", os.Environ())
	if err != nil {
		return
	}
	if strings.TrimSpace(values[gebwebEnvVar]) == "" && (fileExists(".env") || fileExists(".env.local")) {
		fmt.Fprintf(environmentNotices, "gebweb: %s is not set, so this runs as prod; for local work set %s=dev\n", gebwebEnvVar, gebwebEnvVar)
	}
	os.Setenv(noticeShownVar, "shown")
}

// choosesEnvironment reports a --env flag, whose notices the app itself prints.
func choosesEnvironment(arg string) bool {
	return arg == "--env" || strings.HasPrefix(arg, "--env=")
}

// appFailure is the exit status after the app process failed; one that ended with status 2 has explained itself.
func appFailure(label string, err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return 2
	}
	fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
	return 1
}

// projectEnvironment layers .env.local (.env.test when GEBWEB_ENV is test) and .env under the inherited variables, like gebweb.app.
// A file cannot set GEBWEB_ENV.
func projectEnvironment(root string, inherited []string) (map[string]string, error) {
	values := map[string]string{}
	for _, entry := range inherited {
		key, value, found := strings.Cut(entry, "=")
		if found {
			values[key] = value
		}
	}
	names := []string{".env.local", ".env"}
	if normalisedEnv(values[gebwebEnvVar]) == "test" {
		names[0] = ".env.test"
	}
	var loaded, ignored []string
	for _, name := range names {
		file := filepath.Join(root, name)
		raw, err := os.ReadFile(file)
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
		if _, sets := fileValues[gebwebEnvVar]; sets {
			delete(fileValues, gebwebEnvVar)
			ignored = append(ignored, file)
		}
		for key, value := range fileValues {
			if _, exists := values[key]; !exists {
				values[key] = value
			}
		}
		loaded = append(loaded, file)
	}
	shown := values[noticeShownVar] == "shown"
	if !shown && len(ignored) > 0 {
		fmt.Fprintf(environmentNotices, "gebweb: ignoring %s in %s; set it in the real environment or pass --dev\n", gebwebEnvVar, strings.Join(ignored, ", "))
	}
	if !shown && len(loaded) > 0 && normalisedEnv(values[gebwebEnvVar]) == "prod" {
		fmt.Fprintf(environmentNotices, "gebweb: the prod environment loaded %s; production should use the real environment\n", strings.Join(loaded, ", "))
	}
	return values, nil
}

// envOrFile mirrors gebweb.config's envOrFile: NAME, else the file NAME_FILE names minus one trailing newline.
func envOrFile(values map[string]string, name string) (string, error) {
	if value := values[name]; value != "" {
		return value, nil
	}
	path := values[name+"_FILE"]
	if path == "" {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("gebweb config: %s_FILE names %s, which cannot be read", name, path)
	}
	text := string(raw)
	if trimmed, ok := strings.CutSuffix(text, "\r\n"); ok {
		return trimmed, nil
	}
	return strings.TrimSuffix(text, "\n"), nil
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
