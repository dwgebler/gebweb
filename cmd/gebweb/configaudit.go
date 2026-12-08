package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var secretKeyNames = []string{"secret", "password", "passwd", "apikey", "secretkey", "accesskey", "token", "privatekey", "statesecret"}

// secretLikeKey matches the names that usually hold credentials, ignoring case, '_' and '-'.
func secretLikeKey(key string) bool {
	norm := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key))
	if norm == "keys" {
		return true
	}
	for _, name := range secretKeyNames {
		if strings.HasSuffix(norm, name) {
			return true
		}
	}
	return false
}

// configYAMLFiles lists the YAML files under dir that a build embeds, as slash paths.
func configYAMLFiles(dir string) ([]string, error) {
	var files []string
	if !dirExists(dir) {
		return nil, nil
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".yaml" || ext == ".yml" {
			files = append(files, filepath.ToSlash(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

// secretValueFindings reports "file: key.path" for secret-like literals, or with defaults for :- marker defaults.
func secretValueFindings(dir string, defaults bool) ([]string, error) {
	files, err := configYAMLFiles(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var doc any
		if yaml.Unmarshal(raw, &doc) != nil {
			continue
		}
		walkSecretValues(doc, "", false, func(path string, value any) {
			if defaults && hasMarkerDefault(value) || !defaults && isLiteralSecret(value) {
				out = append(out, file+": "+path)
			}
		})
	}
	return dedupe(out), nil
}

func walkSecretValues(node any, path string, secret bool, report func(string, any)) {
	switch v := node.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		// Only a `keys` collection passes its secrecy to nested maps; an apiKey scheme's type/name are not secret.
		inherit := secret && strings.EqualFold(path[strings.LastIndex(path, ".")+1:], "keys")
		for _, k := range keys {
			child := k
			if path != "" {
				child = path + "." + k
			}
			walkSecretValues(v[k], child, inherit || secretLikeKey(k), report)
		}
	case []any:
		for _, item := range v {
			walkSecretValues(item, path, secret, report)
		}
	default:
		if secret {
			report(path, v)
		}
	}
}

func isLiteralSecret(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != "" && !strings.Contains(v, "%")
	case bool:
		return false
	}
	return true
}

var envDefaultMarker = regexp.MustCompile(`%env\([^%)]*:-[^%]*\)%`)

func hasMarkerDefault(value any) bool {
	text, ok := value.(string)
	return ok && envDefaultMarker.MatchString(text)
}

func dedupe(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

// sensitiveConfigFile reports key, certificate and .env files, which do not belong in embedded config.
func sensitiveConfigFile(path string, data []byte) bool {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	if strings.HasPrefix(base, ".env") || ext == ".key" || ext == ".pem" || ext == ".p12" || ext == ".pfx" {
		return true
	}
	return bytes.Contains(data, []byte("-----BEGIN ")) && bytes.Contains(data, []byte("PRIVATE KEY-----"))
}

// buildSecretWarnings lists what `gebweb build` warns about in the staged config/ files.
func buildSecretWarnings(embedded []string) ([]string, error) {
	var out []string
	for _, file := range embedded {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if sensitiveConfigFile(file, data) {
			out = append(out, fmt.Sprintf("%s looks like a key, certificate or environment file and is embedded in the binary; keep it out of config/", file))
		}
	}
	literals, err := secretValueFindings(configDir, false)
	if err != nil {
		return nil, err
	}
	for _, finding := range literals {
		out = append(out, fmt.Sprintf("%s holds a literal value that is embedded in the binary; use %%env(NAME)%% or %%secret(NAME)%%", finding))
	}
	return out, nil
}

var markerToken = regexp.MustCompile(`%(env|secret)\(([^%)]*)\)%`)

// missingParameterReferences names the %env()% variables and %secret()% secrets in parameters that resolve to nothing.
func missingParameterReferences(root string, values map[string]string) ([]string, error) {
	params, err := loadParameters(root, values)
	if err != nil || params == nil {
		return nil, err
	}
	var missing []string
	var visit func(any)
	visit = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			for _, child := range v {
				visit(child)
			}
		case []any:
			for _, child := range v {
				visit(child)
			}
		case string:
			for _, match := range markerToken.FindAllStringSubmatch(v, -1) {
				if match[1] == "env" {
					spec, _, hasDefault := strings.Cut(match[2], ":-")
					if _, name, typed := strings.Cut(spec, ":"); typed {
						spec = name
					}
					if value, err := envOrFile(values, spec); !hasDefault && (err != nil || value == "") {
						missing = append(missing, "env "+spec)
					}
				} else if !secretPresent(root, values, match[2]) {
					missing = append(missing, "secret "+match[2])
				}
			}
		}
	}
	visit(params)
	sort.Strings(missing)
	return dedupe(missing), nil
}

func secretPresent(root string, values map[string]string, name string) bool {
	if value, err := envOrFile(values, name); err == nil && value != "" {
		return true
	}
	env := overlayEnv(values[gebwebEnvVar])
	if validSecretName(name) && fileExists(secretFilePath(filepath.Join(root, secretsStoreRoot), env, name)) {
		return true
	}
	vaultPath := filepath.Join(root, secretsDefaultEnc)
	if !fileExists(vaultPath) {
		return false
	}
	key, err := legacyVaultKey(root, values)
	if err != nil {
		return true
	}
	vault, err := loadVault(vaultPath, key)
	if err != nil {
		return true
	}
	_, ok := vault[name]
	return ok
}

// loadParameters merges the parameters section of services.yaml, its imports and the current overlay.
func loadParameters(root string, values map[string]string) (map[string]any, error) {
	base := filepath.Join(root, servicesConfigPath)
	if !fileExists(base) {
		return nil, nil
	}
	merged, err := loadParametersFile(base, map[string]bool{})
	if err != nil {
		return nil, err
	}
	ext := filepath.Ext(base)
	overlay := strings.TrimSuffix(base, ext) + "_" + overlayEnv(values[gebwebEnvVar]) + ext
	if fileExists(overlay) {
		layer, err := loadParametersFile(overlay, map[string]bool{})
		if err != nil {
			return nil, err
		}
		merged = mergeConfig(merged, layer)
	}
	return merged, nil
}

func loadParametersFile(path string, loaded map[string]bool) (map[string]any, error) {
	abs, err := filepath.Abs(path)
	if err != nil || loaded[abs] {
		return map[string]any{}, err
	}
	loaded[abs] = true
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	result := map[string]any{}
	if imports, ok := doc["imports"].([]any); ok {
		for _, entry := range imports {
			resource := ""
			switch e := entry.(type) {
			case string:
				resource = e
			case map[string]any:
				resource, _ = e["resource"].(string)
			}
			importPath := filepath.Join(filepath.Dir(abs), resource)
			if resource == "" || !fileExists(importPath) {
				continue
			}
			imported, err := loadParametersFile(importPath, loaded)
			if err != nil {
				return nil, err
			}
			result = mergeConfig(result, imported)
		}
	}
	if own, ok := doc["parameters"].(map[string]any); ok {
		result = mergeConfig(result, own)
	}
	return result, nil
}

// trackedKeyFiles lists key files under config/ that git tracks; ok is false without git or a repository.
func trackedKeyFiles() ([]string, bool) {
	out, err := exec.Command("git", "ls-files", "-z", "--", configDir).Output()
	if err != nil {
		return nil, false
	}
	var keys []string
	for _, file := range strings.Split(string(out), "\x00") {
		if strings.HasSuffix(file, ".key") {
			keys = append(keys, file)
		}
	}
	return keys, true
}

// doctorSecretWarnings collects the doctor's configuration and secrets checks; none print a value.
func doctorSecretWarnings(values map[string]string) []string {
	var out []string
	if keys, ok := trackedKeyFiles(); ok {
		for _, key := range keys {
			out = append(out, fmt.Sprintf("%s is tracked by git; remove it with `git rm --cached %s`, add it to .gitignore and rotate the key", key, key))
		}
	}
	if literals, err := secretValueFindings(configDir, false); err == nil {
		for _, finding := range literals {
			out = append(out, fmt.Sprintf("%s holds a literal value; use %%env(NAME)%% or %%secret(NAME)%%", finding))
		}
	}
	if defaults, err := secretValueFindings(configDir, true); err == nil {
		for _, finding := range defaults {
			out = append(out, fmt.Sprintf("%s has a :- default; a secret should fail when it is missing, not fall back", finding))
		}
	}
	if missing, err := missingParameterReferences(".", values); err == nil && len(missing) > 0 {
		out = append(out, "parameters reference values that are not set: "+strings.Join(missing, ", "))
	}
	return out
}
