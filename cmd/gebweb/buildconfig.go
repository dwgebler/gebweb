package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const configDir = "config"

// stageConfig copies config/ minus the secrets vault and key; it returns the --resource spec and the files left out.
func stageConfig(staged string) (string, []string, error) {
	if !dirExists(configDir) {
		return "", nil, nil
	}
	secrets, err := secretsFiles()
	if err != nil {
		return "", nil, err
	}
	if err := os.RemoveAll(staged); err != nil {
		return "", nil, err
	}
	var skipped []string
	err = filepath.WalkDir(configDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if secrets[filepath.Clean(path)] {
			skipped = append(skipped, filepath.ToSlash(path))
			return nil
		}
		rel, err := filepath.Rel(configDir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dest := filepath.Join(staged, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(staged, 0o755); err != nil {
		return "", nil, err
	}
	return staged + "=" + configDir, skipped, nil
}

// secretsFiles lists the default vault and key plus every literal secrets.file / keyFile in config/*.yaml.
func secretsFiles() (map[string]bool, error) {
	out := map[string]bool{
		filepath.Clean(secretsDefaultEnc): true,
		filepath.Clean(secretsDefaultKey): true,
	}
	err := filepath.WalkDir(configDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var doc struct {
			Secrets map[string]any `yaml:"secrets"`
		}
		if yaml.Unmarshal(raw, &doc) != nil {
			return nil
		}
		for _, key := range []string{"file", "keyFile"} {
			if value, ok := doc.Secrets[key].(string); ok && value != "" && !strings.Contains(value, "%") {
				out[filepath.Clean(value)] = true
			}
		}
		return nil
	})
	return out, err
}

// manifestSecretWarnings names the secrets files that a geblang.yaml resources entry embeds anyway.
func manifestSecretWarnings(manifestPath string) ([]string, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var m struct {
		Resources []string `yaml:"resources"`
	}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", manifestPath, err)
	}
	if len(m.Resources) == 0 || !dirExists(configDir) {
		return nil, nil
	}
	secrets, err := secretsFiles()
	if err != nil {
		return nil, err
	}
	var out []string
	for file := range secrets {
		if !fileExists(file) {
			continue
		}
		slashed := filepath.ToSlash(file)
		for _, entry := range m.Resources {
			pattern := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(entry)), "/")
			matched, _ := filepath.Match(pattern, slashed)
			if matched || strings.HasPrefix(slashed, pattern+"/") {
				out = append(out, fmt.Sprintf("%s (resources entry %q)", slashed, entry))
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
