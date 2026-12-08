package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// secretsStoreRoot holds one directory of NAME.enc files per environment and an untracked <env>.key beside each.
const secretsStoreRoot = "config/secrets"

func validSecretName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

func secretFilePath(root, env, name string) string {
	return filepath.Join(root, env, name+".enc")
}

func secretKeyPath(root, env string) string {
	return filepath.Join(root, env+".key")
}

// encryptSecretValue matches gebweb.secretstore: base64(nonce || ciphertext) with the name as additional data.
func encryptSecretValue(name, value string, key []byte) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	payload := make([]byte, gcm.NonceSize(), gcm.NonceSize()+len(value)+gcm.Overhead())
	if _, err := rand.Read(payload); err != nil {
		return "", err
	}
	payload = gcm.Seal(payload, payload[:gcm.NonceSize()], []byte(value), []byte(name))
	return base64.StdEncoding.EncodeToString(payload) + "\n", nil
}

func decryptSecretValue(name, body string, key []byte) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body))
	if err != nil {
		return "", fmt.Errorf("secret %q is not valid base64", name)
	}
	if len(payload) <= gcmNonceSize {
		return "", fmt.Errorf("secret %q is shorter than its nonce", name)
	}
	plain, err := gcm.Open(nil, payload[:gcmNonceSize], payload[gcmNonceSize:], []byte(name))
	if err != nil {
		return "", fmt.Errorf("cannot decrypt secret %q (wrong key, or the file was modified or renamed)", name)
	}
	return string(plain), nil
}

// environmentSecretKey reads GEBWEB_SECRETS_KEY from values, else <root>/<env>.key.
func environmentSecretKey(root, env string, values map[string]string) ([]byte, error) {
	if encoded := strings.TrimSpace(values[secretsKeyEnv]); encoded != "" {
		return base64.StdEncoding.DecodeString(encoded)
	}
	path := secretKeyPath(root, env)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no key for the %s secrets (set %s or create %s)", env, secretsKeyEnv, path)
		}
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
}

// resolveSecret follows the app's %secret(NAME)% order: NAME or NAME_FILE, this env's store, the legacy vault.
func resolveSecret(root string, values map[string]string, name string) (string, error) {
	fromEnv, err := envOrFile(values, name)
	if err != nil || fromEnv != "" {
		return fromEnv, err
	}
	env := overlayEnv(values[gebwebEnvVar])
	storeRoot := filepath.Join(root, secretsStoreRoot)
	file := secretFilePath(storeRoot, env, name)
	if validSecretName(name) {
		if body, err := os.ReadFile(file); err == nil {
			key, err := environmentSecretKey(storeRoot, env, values)
			if err != nil {
				return "", err
			}
			return decryptSecretValue(name, string(body), key)
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	vaultPath := filepath.Join(root, secretsDefaultEnc)
	if fileExists(vaultPath) {
		key, err := legacyVaultKey(root, values)
		if err != nil {
			return "", err
		}
		vault, err := loadVault(vaultPath, key)
		if err != nil {
			return "", err
		}
		if value, ok := vault[name]; ok {
			return value, nil
		}
	}
	return "", fmt.Errorf("secret %q not found in the environment (%s, %s_FILE), %s or %s", name, name, name, filepath.ToSlash(secretFilePath(secretsStoreRoot, env, name)), secretsDefaultEnc)
}

func legacyVaultKey(root string, values map[string]string) ([]byte, error) {
	if encoded := strings.TrimSpace(values[secretsKeyEnv]); encoded != "" {
		return base64.StdEncoding.DecodeString(encoded)
	}
	path := filepath.Join(root, secretsDefaultKey)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no key available (set %s or create %s)", secretsKeyEnv, path)
		}
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
}
