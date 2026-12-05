package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stderr.Len() != 0 {
		t.Fatal("field stderr")
	}
	if !strings.Contains(stdout.String(), "Agent Config Manager") {
		t.Fatal("field stdout")
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run([]string{"version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stderr.Len() != 0 {
		t.Fatal("field stderr")
	}
	if !strings.Contains(stdout.String(), "acm 0.1.0-dev") {
		t.Fatal("field stdout")
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run([]string{"install"}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit code")
	}
	if stdout.Len() != 0 {
		t.Fatal("field stdout")
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Fatal("field stderr")
	}
}

func TestRunListColorsOnlyForTerminal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	mainDir := filepath.Join(home, ".acm", "runtime", "codex", "main")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "main\n", 0o600)
	mustWriteFile(t, filepath.Join(mainDir, "config.toml"), "main\n", 0o600)

	code := RunWithOptions([]string{"list", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Env:        []string{},
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if !strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"list", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Env:        []string{"NO_COLOR=1"},
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}
}

func TestListLeavesRuntimeDirectoryUnchanged(t *testing.T) {
	home := t.TempDir()
	runtime := filepath.Join(home, ".acm", "runtime", "codex", "work")
	mustWriteFile(t, filepath.Join(runtime, "config.toml"), "keep-me\n", 0o640)
	mustWriteFile(t, filepath.Join(runtime, "nested", "note.txt"), "same\n", 0o600)
	before := treeDigest(t, filepath.Join(home, ".acm", "runtime"))

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"list"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Old profiles") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "keep-me") || strings.Contains(stdout.String(), "work") {
		t.Fatalf("list printed a runtime directory: %q", stdout.String())
	}
	if treeDigest(t, filepath.Join(home, ".acm", "runtime")) != before {
		t.Fatal("legacy runtime directory changed")
	}

	stdout.Reset()
	plain := t.TempDir()
	code = RunWithOptions([]string{"list"}, &stdout, &stderr, Options{Home: plain})
	if code != 0 || strings.Contains(stdout.String(), "Old profiles") || strings.Contains(stdout.String(), "runtime") {
		t.Fatalf("plain list = %q exit %d", stdout.String(), code)
	}
}

func treeDigest(t *testing.T, root string) string {
	t.Helper()
	sum := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		sum.Write([]byte(rel))
		sum.Write([]byte{0})
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum.Write(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func TestRunDoctor(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "", 0o600)

	code := RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{
		Home: home,
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	output := stdout.String()
	for _, client := range []string{"codex", "claude", "gemini", "grok"} {
		if !strings.Contains(output, client+" config") {
			t.Fatalf("doctor output has no %s: %q", client, output)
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
