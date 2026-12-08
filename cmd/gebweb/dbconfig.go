package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const servicesConfigPath = "config/services.yaml"

var databaseOptionKeys = []string{
	"maxOpenConns", "maxIdleConns", "connMaxLifetimeMs", "connMaxIdleTimeMs",
	"busyTimeoutMs", "wal", "synchronous", "foreignKeys", "cacheSizeKb", "mmapSizeMb", "tempStoreMemory", "txLock",
}

// resolveDatabase finds a connection's URL like gebweb.app: DATABASE_URL / DATABASE_<NAME>_URL, then services.yaml.
func resolveDatabase(root string, values map[string]string, name string) (string, string, error) {
	if name == "" {
		name = "default"
	}
	section, err := loadDatabaseSection(root, values)
	if err != nil {
		return "", "", err
	}
	spec, declared, err := connectionSpec(section, name)
	if err != nil {
		return "", "", err
	}
	envName := connectionEnvName(name)
	url, err := envOrFile(values, envName)
	if err != nil {
		return "", "", err
	}
	if url == "" && spec["url"] != nil {
		resolved, err := resolveDatabaseMarkers(root, spec["url"], values, connectionSetting(name))
		if err != nil {
			return "", "", err
		}
		url = fmt.Sprint(resolved)
	}
	if url == "" {
		if !declared && name == "default" {
			return "", "", fmt.Errorf("DATABASE_URL is not set (configure the process, .env.local, .env or the database section of %s)", servicesConfigPath)
		}
		return "", "", fmt.Errorf("database connection %q has no URL; set %s or %s", name, envName, connectionSetting(name))
	}
	options := map[string]any{}
	for key, value := range spec {
		if key == "url" {
			continue
		}
		resolved, err := resolveDatabaseMarkers(root, value, values, connectionPath(name)+"."+key)
		if err != nil {
			return "", "", err
		}
		if n, isInt := resolved.(int); isInt {
			resolved = int64(n)
		}
		options[key] = resolved
	}
	return databaseConnectionString(url, values["DB_DRIVER"], envName, options)
}

func databaseConnectionString(url, configuredDriver, source string, options map[string]any) (string, string, error) {
	var spec databaseSpec
	if hasDatabaseScheme(url) {
		parsed, err := parseDatabaseURL(url)
		if err != nil {
			return "", "", fmt.Errorf("%s: %w", source, err)
		}
		spec = parsed
	} else {
		driver, err := rawDSNDriver(configuredDriver)
		if err != nil {
			return "", "", err
		}
		if len(options) == 0 {
			return sqlDriverName(driver), url, nil
		}
		spec = databaseSpec{Driver: driver, DSN: url}
	}
	if spec.Options == nil {
		spec.Options = map[string]any{}
	}
	for key, value := range options {
		spec.Options[key] = value
	}
	dsn, err := spec.ConnectionString()
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", source, err)
	}
	return sqlDriverName(spec.Driver), dsn, nil
}

func hasDatabaseScheme(url string) bool {
	for _, prefix := range []string{"sqlite:", "postgres://", "postgresql://", "mysql://"} {
		if strings.HasPrefix(url, prefix) {
			return true
		}
	}
	return false
}

func connectionEnvName(name string) string {
	if name == "default" {
		return "DATABASE_URL"
	}
	return "DATABASE_" + strings.NewReplacer("-", "_", ".", "_").Replace(strings.ToUpper(name)) + "_URL"
}

func connectionPath(name string) string {
	if name == "default" {
		return "database"
	}
	return "database.connections." + name
}

func connectionSetting(name string) string {
	return connectionPath(name) + ".url"
}

// connectionSpec returns the named entry's options and whether the section declares it.
func connectionSpec(section map[string]any, name string) (map[string]any, bool, error) {
	if name == "default" {
		spec := map[string]any{}
		for key, value := range section {
			if key != "connections" {
				spec[key] = value
			}
		}
		return spec, section != nil, nil
	}
	named, _ := section["connections"].(map[string]any)
	entry, found := named[name]
	if !found {
		declared := []string{"default"}
		for key := range named {
			declared = append(declared, key)
		}
		sort.Strings(declared[1:])
		return nil, false, fmt.Errorf("unknown database connection %q (declared in %s: %s)", name, servicesConfigPath, strings.Join(declared, ", "))
	}
	spec, _ := entry.(map[string]any)
	if spec == nil {
		spec = map[string]any{}
	}
	return spec, true, nil
}

// loadDatabaseSection merges the database section of services.yaml, its imports and the GEBWEB_ENV overlay; nil when absent.
func loadDatabaseSection(root string, values map[string]string) (map[string]any, error) {
	base := filepath.Join(root, servicesConfigPath)
	if _, err := os.Stat(base); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	merged, found, err := loadDatabaseFile(base, map[string]bool{})
	if err != nil {
		return nil, err
	}
	ext := filepath.Ext(base)
	overlay := strings.TrimSuffix(base, ext) + "_" + overlayEnv(values["GEBWEB_ENV"]) + ext
	if _, statErr := os.Stat(overlay); statErr == nil {
		layer, layerFound, err := loadDatabaseFile(overlay, map[string]bool{})
		if err != nil {
			return nil, err
		}
		merged = mergeConfig(merged, layer)
		found = found || layerFound
	}
	if !found {
		return nil, nil
	}
	return merged, nil
}

// loadDatabaseFile follows imports like gebweb.config: relative to the importing file, optional entries skipped when missing.
func loadDatabaseFile(path string, loaded map[string]bool) (map[string]any, bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, false, err
	}
	if loaded[abs] {
		return nil, false, fmt.Errorf("gebweb config: cyclic import detected at %s", abs)
	}
	loaded[abs] = true
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	var top any
	if err := yaml.Unmarshal(raw, &top); err != nil {
		return nil, false, fmt.Errorf("gebweb config: %s: %w", path, err)
	}
	doc, isMap := top.(map[string]any)
	if top != nil && !isMap {
		return nil, false, fmt.Errorf("gebweb config: %s must be a mapping of sections at the top level (got %s)", path, yamlKind(top))
	}
	result := map[string]any{}
	found := false
	if imports, ok := doc["imports"]; ok {
		list, isList := imports.([]any)
		if !isList {
			return nil, false, fmt.Errorf("gebweb config: 'imports' must be a list in %s", path)
		}
		for _, entry := range list {
			resource, optional := "", false
			switch e := entry.(type) {
			case string:
				resource = e
			case map[string]any:
				r, ok := e["resource"].(string)
				if !ok {
					return nil, false, fmt.Errorf("gebweb config: import entry missing 'resource' in %s", path)
				}
				resource = r
				optional, _ = e["optional"].(bool)
			default:
				return nil, false, fmt.Errorf("gebweb config: import entry must be a string or dict in %s", path)
			}
			importPath := filepath.Join(filepath.Dir(abs), resource)
			if _, statErr := os.Stat(importPath); statErr != nil {
				if optional {
					continue
				}
				return nil, false, fmt.Errorf("gebweb config: required import not found: %s", importPath)
			}
			imported, importedFound, err := loadDatabaseFile(importPath, loaded)
			if err != nil {
				return nil, false, err
			}
			result = mergeConfig(result, imported)
			found = found || importedFound
		}
	}
	if section, ok := doc["database"]; ok {
		if err := validateDatabaseSection(section, path); err != nil {
			return nil, false, err
		}
		own, _ := section.(map[string]any)
		if own == nil {
			own = map[string]any{}
		}
		result = mergeConfig(result, own)
		found = true
	}
	return result, found, nil
}

func mergeConfig(base, overlay map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overlay {
		existing, baseIsMap := out[key].(map[string]any)
		layer, overlayIsMap := value.(map[string]any)
		if baseIsMap && overlayIsMap {
			out[key] = mergeConfig(existing, layer)
		} else {
			out[key] = value
		}
	}
	return out
}

func validateDatabaseSection(section any, path string) error {
	if section == nil {
		return nil
	}
	fields, ok := section.(map[string]any)
	if !ok {
		return fmt.Errorf("gebweb config: the database section must be a mapping in %s", path)
	}
	for key, value := range fields {
		if key != "connections" {
			if err := validateConnectionKey(key, "database", path); err != nil {
				return err
			}
			continue
		}
		if value == nil {
			continue
		}
		named, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("gebweb config: database.connections must map connection names to options in %s", path)
		}
		for name, entry := range named {
			where := "database.connections." + name
			if name == "default" {
				return fmt.Errorf("gebweb config: %s in %s is reserved; configure the default connection at the top of the database section", where, path)
			}
			if entry == nil {
				continue
			}
			options, ok := entry.(map[string]any)
			if !ok {
				return fmt.Errorf("gebweb config: %s must be a mapping in %s", where, path)
			}
			for key := range options {
				if err := validateConnectionKey(key, where, path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateConnectionKey(key, where, path string) error {
	if key == "url" {
		return nil
	}
	for _, known := range databaseOptionKeys {
		if key == known {
			return nil
		}
	}
	return fmt.Errorf("gebweb config: unknown key '%s' in section %s of %s (known: url, %s)", key, where, path, strings.Join(databaseOptionKeys, ", "))
}

// resolveDatabaseMarkers applies the app's %env()% and %secret()% grammar; %param% needs the running app.
func resolveDatabaseMarkers(root string, value any, values map[string]string, setting string) (any, error) {
	text, isString := value.(string)
	if !isString || !strings.Contains(text, "%") {
		return value, nil
	}
	if len(text) >= 3 && text[0] == '%' && text[len(text)-1] == '%' && !strings.Contains(text[1:len(text)-1], "%") {
		return resolveDatabaseToken(root, text[1:len(text)-1], values, setting)
	}
	var out strings.Builder
	for i := 0; i < len(text); {
		pct := strings.IndexByte(text[i:], '%')
		if pct < 0 {
			out.WriteString(text[i:])
			break
		}
		start := i + pct
		out.WriteString(text[i:start])
		if start+1 < len(text) && text[start+1] == '%' {
			out.WriteByte('%')
			i = start + 2
			continue
		}
		rel := strings.IndexByte(text[start+1:], '%')
		if rel < 0 {
			return nil, fmt.Errorf("gebweb config: %s: unterminated %% in the value", setting)
		}
		end := start + 1 + rel
		resolved, err := resolveDatabaseToken(root, text[start+1:end], values, setting)
		if err != nil {
			return nil, err
		}
		fmt.Fprint(&out, resolved)
		i = end + 1
	}
	return out.String(), nil
}

func resolveDatabaseToken(root, token string, values map[string]string, setting string) (any, error) {
	if strings.HasPrefix(token, "secret(") && strings.HasSuffix(token, ")") {
		value, err := resolveSecret(root, values, token[7:len(token)-1])
		if err != nil {
			return nil, fmt.Errorf("gebweb config: %s: %w", setting, err)
		}
		return value, nil
	}
	if !strings.HasPrefix(token, "env(") || !strings.HasSuffix(token, ")") {
		return nil, fmt.Errorf("gebweb config: %s uses %%%s%%, which the gebweb CLI cannot resolve; use %%env(NAME)%% or %%secret(NAME)%%", setting, token)
	}
	spec := token[4 : len(token)-1]
	name, fallback, hasFallback := strings.Cut(spec, ":-")
	kind := "string"
	if typ, rest, typed := strings.Cut(name, ":"); typed {
		kind, name = typ, rest
		if kind != "int" && kind != "bool" && kind != "decimal" {
			return nil, fmt.Errorf("gebweb config: unknown %%env() type '%s' for env var '%s' (use int, bool or decimal)", kind, name)
		}
	}
	text, err := envOrFile(values, name)
	if err != nil {
		return nil, err
	}
	if text == "" {
		if !hasFallback {
			return nil, fmt.Errorf("gebweb config: env var '%s' is not set", name)
		}
		text = fallback
	}
	switch kind {
	case "bool":
		switch strings.ToLower(text) {
		case "true", "1":
			return true, nil
		case "false", "0":
			return false, nil
		}
		return nil, fmt.Errorf("gebweb config: env var '%s' must be a bool (true, false, 1 or 0)", name)
	case "int":
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("gebweb config: env var '%s' must be an int", name)
		}
		return n, nil
	case "decimal":
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("gebweb config: env var '%s' must be a decimal", name)
		}
		return f, nil
	}
	return text, nil
}

func yamlKind(v any) string {
	switch v.(type) {
	case []any:
		return "list"
	case string:
		return "string"
	case bool:
		return "bool"
	case int, int64, uint64:
		return "int"
	case float64:
		return "float"
	}
	return fmt.Sprintf("%T", v)
}
