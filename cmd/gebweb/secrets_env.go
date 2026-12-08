package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func runEnvSecrets(sub string, opts secretsOptions, rest []string) int {
	dir := filepath.Join(secretsStoreRoot, opts.env)
	keyPath := secretKeyPath(secretsStoreRoot, opts.env)
	switch sub {
	case "init":
		if len(rest) != 0 {
			fmt.Fprintln(os.Stderr, "usage: gebweb secrets init --env <env> [--force]")
			return 2
		}
		if !opts.force {
			if rc, refused := refuseIfExists(keyPath); refused {
				return rc
			}
		}
		key := make([]byte, aesKeySize)
		if _, err := rand.Read(key); err != nil {
			return fail("key generation failed: %v", err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail("%v", err)
		}
		if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
			return fail("writing key: %v", err)
		}
		fmt.Printf("Wrote %s (mode 0600) and created %s/\n", filepath.ToSlash(keyPath), filepath.ToSlash(dir))
		reportGitignore(keyPath)
		fmt.Println("Pass GEBWEB_SECRETS_KEY in production instead of shipping the key file.")
		return 0
	case "set":
		name, value, ok := secretsSetArgs(opts, rest)
		if !ok {
			return 2
		}
		if !validSecretName(name) {
			return fail("invalid secret name %q (use letters, digits, _, . and -)", name)
		}
		key, err := environmentSecretKey(secretsStoreRoot, opts.env, environValues())
		if err != nil {
			return fail("%v", err)
		}
		body, err := encryptSecretValue(name, value, key)
		if err != nil {
			return fail("%v", err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail("%v", err)
		}
		if err := os.WriteFile(secretFilePath(secretsStoreRoot, opts.env, name), []byte(body), 0o644); err != nil {
			return fail("%v", err)
		}
		return 0
	case "get":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "usage: gebweb secrets get <name> [--env <env>]")
			return 2
		}
		body, code := readEnvSecret(opts.env, rest[0])
		if code != 0 {
			return code
		}
		key, err := environmentSecretKey(secretsStoreRoot, opts.env, environValues())
		if err != nil {
			return fail("%v", err)
		}
		value, err := decryptSecretValue(rest[0], body, key)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Println(value)
		return 0
	case "list":
		names, err := envSecretNames(dir)
		if err != nil {
			return fail("%v", err)
		}
		for _, name := range names {
			fmt.Println(name)
		}
		return 0
	case "rm":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "usage: gebweb secrets rm <name> [--env <env>]")
			return 2
		}
		if _, code := readEnvSecret(opts.env, rest[0]); code != 0 {
			return code
		}
		if err := os.Remove(secretFilePath(secretsStoreRoot, opts.env, rest[0])); err != nil {
			return fail("%v", err)
		}
		return 0
	case "edit":
		return fail("edit works on the legacy vault (pass --file); use set and rm for the %s store", opts.env)
	}
	fmt.Fprintf(os.Stderr, "gebweb secrets: unknown subcommand %q\n", sub)
	printSecretsHelp(os.Stderr)
	return 2
}

func readEnvSecret(env, name string) (string, int) {
	if !validSecretName(name) {
		return "", fail("invalid secret name %q (use letters, digits, _, . and -)", name)
	}
	body, err := os.ReadFile(secretFilePath(secretsStoreRoot, env, name))
	if os.IsNotExist(err) {
		return "", fail("unknown secret %q in the %s store", name, env)
	}
	if err != nil {
		return "", fail("%v", err)
	}
	return string(body), 0
}

func envSecretNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if name, ok := strings.CutSuffix(entry.Name(), ".enc"); ok && !entry.IsDir() {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func environValues() map[string]string {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, found := strings.Cut(entry, "="); found {
			values[key] = value
		}
	}
	return values
}

// reportGitignore adds keyPath to the project's .gitignore unless a pattern already covers it.
func reportGitignore(keyPath string) {
	added, err := gitignoreKey(".gitignore", keyPath)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "gebweb secrets: could not update .gitignore: %v; add %s yourself\n", err, keyPath)
	case added:
		fmt.Printf("Added %s to .gitignore\n", filepath.ToSlash(keyPath))
	case !fileExists(".gitignore"):
		fmt.Printf("No .gitignore found; keep %s out of version control\n", filepath.ToSlash(keyPath))
	}
}

func gitignoreKey(gitignore, keyPath string) (bool, error) {
	raw, err := os.ReadFile(gitignore)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	target := filepath.ToSlash(filepath.Clean(keyPath))
	if filepath.IsAbs(keyPath) || strings.HasPrefix(target, "../") {
		return false, nil
	}
	text := string(raw)
	if gitignoreCovers(text, target) {
		return false, nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return true, os.WriteFile(gitignore, []byte(text+target+"\n"), 0o644)
}

// gitignoreCovers is a conservative match: plain and glob lines, no negation handling.
func gitignoreCovers(text, target string) bool {
	for _, line := range strings.Split(text, "\n") {
		pattern := strings.TrimPrefix(strings.TrimSpace(line), "/")
		if pattern == "" || strings.HasPrefix(pattern, "#") || strings.HasPrefix(pattern, "!") {
			continue
		}
		if matched, _ := filepath.Match(pattern, target); matched {
			return true
		}
		if !strings.Contains(pattern, "/") {
			if matched, _ := filepath.Match(pattern, filepath.Base(target)); matched {
				return true
			}
		}
	}
	return false
}
