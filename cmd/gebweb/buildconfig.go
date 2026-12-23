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

// stageConfig copies config/ minus the secrets vault and key files; it returns the --resource spec and the files left out.
func stageConfig(staged string) (string, []string, error) {
	if !dirExists(configDir) {
		return "", nil, nil
	}
	secrets, err := secretsFiles()
	if err != nil {
		return "", nil, err
	}
	_, realSecrets, err := realSecretsFiles()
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
		real, _ := realPath(path)
		if _, linked := realSecrets[real]; secrets[filepath.Clean(path)] || storeKeyFile(path) || linked {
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

func storeKeyFile(path string) bool {
	slashed := filepath.ToSlash(filepath.Clean(path))
	return strings.HasPrefix(slashed, secretsStoreRoot+"/") && strings.HasSuffix(slashed, ".key")
}

// stagedConfigFiles names the files a staged config directory embeds, as config/ paths.
func stagedConfigFiles(staged string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(staged, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(staged, path)
		if err == nil {
			files = append(files, filepath.ToSlash(filepath.Join(configDir, rel)))
		}
		return err
	})
	sort.Strings(files)
	return files, err
}

// secretsFiles lists the default vault and key plus every literal secrets.file / keyFile in config/*.yaml.
func secretsFiles() (map[string]bool, error) {
	out := map[string]bool{
		filepath.Clean(secretsDefaultEnc): true,
		filepath.Clean(secretsDefaultKey): true,
	}
	if !dirExists(configDir) {
		return out, nil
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

// manifestSecretsConflicts names each geblang.yaml resources entry that would embed a secrets file, or that resolves outside the project.
func manifestSecretsConflicts(manifestPath string) ([]string, error) {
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
	if len(m.Resources) == 0 {
		return nil, nil
	}
	root, secrets, err := realSecretsFiles()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range m.Resources {
		for _, covered := range resourceEntryPaths(entry) {
			out = append(out, pathSecretsConflicts(fmt.Sprintf("resources entry %q", entry), covered, root, secrets)...)
		}
	}
	return out, nil
}

// resourceSecretsConflicts names each --resource spec whose files would embed a secrets file; a staged copy is checked at its project source.
func resourceSecretsConflicts(specs []string) ([]string, error) {
	root, secrets, err := realSecretsFiles()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, spec := range specs {
		src, dest, staged := strings.Cut(spec, "=")
		if staged && strings.HasPrefix(filepath.ToSlash(src), filepath.ToSlash(stageDir)+"/") {
			src = dest
		}
		out = append(out, pathSecretsConflicts(fmt.Sprintf("resource %q", src), src, root, secrets)...)
	}
	return out, nil
}

// realSecretsFiles returns the project's real path and the real path of every existing secrets file, mapped to its config path.
func realSecretsFiles() (string, map[string]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", nil, err
	}
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", nil, err
	}
	secrets, err := secretsFiles()
	if err != nil {
		return "", nil, err
	}
	_ = filepath.WalkDir(secretsStoreRoot, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && storeKeyFile(path) {
			secrets[filepath.Clean(path)] = true
		}
		return nil
	})
	out := map[string]string{}
	for file := range secrets {
		if real, err := realPath(file); err == nil {
			out[real] = filepath.ToSlash(file)
		}
	}
	return root, out, nil
}

func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// pathSecretsConflicts resolves path, and each file under it as geblang build reads them, against the real secrets paths.
func pathSecretsConflicts(label, path, root string, secrets map[string]string) []string {
	real, err := realPath(path)
	if err != nil {
		return nil
	}
	if !within(root, real) {
		return []string{fmt.Sprintf("%s resolves outside the project", label)}
	}
	var out []string
	_ = filepath.WalkDir(real, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil
		}
		if file, ok := secrets[resolved]; ok {
			out = append(out, fmt.Sprintf("%s includes the secrets file %s", label, file))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// resourceEntryPaths expands a resources entry as geblang build does: an existing path, else a glob.
func resourceEntryPaths(entry string) []string {
	matches := []string{entry}
	if _, err := os.Stat(entry); err != nil {
		matches, _ = filepath.Glob(entry)
	}
	cwd, _ := os.Getwd()
	var out []string
	for _, m := range matches {
		if filepath.IsAbs(m) {
			rel, err := filepath.Rel(cwd, m)
			if err != nil {
				continue
			}
			m = rel
		}
		out = append(out, filepath.ToSlash(filepath.Clean(m)))
	}
	return out
}
