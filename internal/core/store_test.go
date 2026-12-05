package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctor(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "", 0o600)

	checks, err := Doctor(home)
	if err != nil {
		t.Fatalf("Doctor returned error: %v", err)
	}

	want := map[string]string{"acm root": "missing", "codex config": "ok", "claude config": "missing", "gemini config": "missing", "grok config": "missing"}
	if len(checks) != len(want) {
		t.Fatalf("checks = %#v", checks)
	}
	for _, check := range checks {
		if want[check.Name] != check.Status {
			t.Fatalf("%s = %#v, want %s", check.Name, check, want[check.Name])
		}
	}
	for _, check := range checks {
		if strings.Contains(check.Name, "runtime") || strings.Contains(check.Name, "shim") || strings.Contains(check.Name, "managed link") {
			t.Fatalf("profile check remained: %#v", check)
		}
	}
}

func mustWriteFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write file: %v", err)
	}
}
