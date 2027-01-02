package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const secretsEditHelperEnv = "GEBWEB_TEST_SECRETS_EDIT_ARGS"

const recordingEditor = `#!/bin/sh
printf '%s\n' "$$" "$1" > "$MARKER.tmp"
ls -ld "$(dirname "$1")" | cut -c1-10 >> "$MARKER.tmp"
ls -l "$1" | cut -c1-10 >> "$MARKER.tmp"
mv "$MARKER.tmp" "$MARKER"
case "$EDIT_ACTION" in
  write) printf '{"API": "v2"}\n' > "$1" ;;
  fail) exit 3 ;;
  badjson) printf 'nope' > "$1" ;;
  hang) exec sleep 30 ;;
esac
`

type editRecord struct {
	pid      int
	path     string
	dirMode  string
	fileMode string
}

func secretsEditProject(t *testing.T, action string) (tmp, marker string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("secrets edit runs the editor through sh")
	}
	envSecretsProject(t)
	tools := t.TempDir()
	tmp = t.TempDir()
	marker = filepath.Join(tools, "marker")
	editor := filepath.Join(tools, "editor.sh")
	if err := os.WriteFile(editor, []byte(recordingEditor), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", editor)
	t.Setenv("VISUAL", "")
	t.Setenv("MARKER", marker)
	t.Setenv("EDIT_ACTION", action)
	captureStdout(t, func() int { return runSecrets([]string{"init", "--key-file", "config/secrets.key"}) })
	if rc := runSecrets([]string{"set", "API", "v1", "--key-file", "config/secrets.key"}); rc != 0 {
		t.Fatalf("set exit %d", rc)
	}
	t.Setenv("TMPDIR", tmp)
	return tmp, marker
}

func readEditRecord(t *testing.T, marker string) editRecord {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(readFile(t, marker)), "\n")
	if len(lines) != 4 {
		t.Fatalf("editor record %q", lines)
	}
	pid, err := strconv.Atoi(lines[0])
	if err != nil {
		t.Fatal(err)
	}
	return editRecord{pid: pid, path: lines[1], dirMode: lines[2], fileMode: lines[3]}
}

func assertPrivateAndRemoved(t *testing.T, tmp string, rec editRecord) {
	t.Helper()
	if rec.dirMode != "drwx------" || rec.fileMode != "-rw-------" {
		t.Errorf("temp dir %s, temp file %s", rec.dirMode, rec.fileMode)
	}
	if filepath.Dir(filepath.Dir(rec.path)) != tmp {
		t.Errorf("temp file %s is not in a directory of its own under %s", rec.path, tmp)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Errorf("temp dir left behind: %v %v", entries, err)
	}
}

func legacyGet(t *testing.T) string {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	return captureStdout(t, func() int { return runSecrets([]string{"get", "API", "--key-file", "config/secrets.key"}) })
}

func TestSecretsEdit_SavesTheEditFromAPrivateTempFileThenRemovesIt(t *testing.T) {
	tmp, marker := secretsEditProject(t, "write")

	rc := runSecrets([]string{"edit", "--key-file", "config/secrets.key"})

	if rc != 0 {
		t.Fatalf("edit exit %d", rc)
	}
	assertPrivateAndRemoved(t, tmp, readEditRecord(t, marker))
	if got := legacyGet(t); got != "v2\n" {
		t.Fatalf("API = %q", got)
	}
}

func TestSecretsEdit_EditorFailureOrInvalidJSON_RemovesTheTempFileAndKeepsTheVault(t *testing.T) {
	for _, action := range []string{"fail", "badjson"} {
		t.Run(action, func(t *testing.T) {
			tmp, marker := secretsEditProject(t, action)

			rc := runSecrets([]string{"edit", "--key-file", "config/secrets.key"})

			if rc != 1 {
				t.Fatalf("edit exit %d", rc)
			}
			assertPrivateAndRemoved(t, tmp, readEditRecord(t, marker))
			if got := legacyGet(t); got != "v1\n" {
				t.Fatalf("API = %q", got)
			}
		})
	}
}

func TestSecretsEdit_Signal_StopsTheEditorAndRemovesTheTempFile(t *testing.T) {
	for _, tc := range []struct {
		sig  syscall.Signal
		code int
	}{{syscall.SIGINT, 130}, {syscall.SIGTERM, 143}} {
		t.Run(tc.sig.String(), func(t *testing.T) {
			tmp, marker := secretsEditProject(t, "hang")
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), secretsEditHelperEnv+"=edit --key-file config/secrets.key")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(20 * time.Second)
			for !fileExists(marker) {
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					t.Fatal("the editor never started")
				}
				time.Sleep(20 * time.Millisecond)
			}
			rec := readEditRecord(t, marker)

			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()

			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != tc.code {
				t.Fatalf("edit exit: %v", err)
			}
			assertPrivateAndRemoved(t, tmp, rec)
			editor, err := os.FindProcess(rec.pid)
			if err == nil {
				err = editor.Signal(syscall.Signal(0))
			}
			if !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("editor %d still running: %v", rec.pid, err)
			}
			if got := legacyGet(t); got != "v1\n" {
				t.Fatalf("API = %q", got)
			}
		})
	}
}
