package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportFailureTextHasTheErrorShape(t *testing.T) {
	if text := exportWriteFailure("/tmp/out", os.ErrPermission).Error(); !HasErrorShape(text) {
		t.Fatalf("%q lacks the error shape", text)
	}
}

func exportFixture(t *testing.T) (home, target string) {
	t.Helper()
	home = t.TempDir()
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "work", "config.toml"), "model = \"demo\"\n")
	return home, filepath.Join(t.TempDir(), "out")
}

func TestExportMissingParentLeavesNothing(t *testing.T) {
	home, parent := exportFixture(t)
	if _, err := SwitchExport(home, "grok", "work", filepath.Join(parent, "sub", "out")); err == nil || !HasErrorShape(err.Error()) {
		t.Fatalf("export = %v", err)
	}
	if _, err := os.Lstat(parent); !os.IsNotExist(err) {
		t.Fatalf("missing parent was created: %v", err)
	}
}

func TestExportFailureLeavesNothing(t *testing.T) {
	home, target := exportFixture(t)
	parent := filepath.Dir(target)
	var staged bool
	before := atomicBeforeRename
	t.Cleanup(func() { atomicBeforeRename = before })
	atomicBeforeRename = func(path string) error {
		if filepath.Dir(filepath.Dir(path)) == parent && filepath.Base(path) == "config.toml" {
			staged = true
			return os.ErrPermission
		}
		return nil
	}
	if _, err := SwitchExport(home, "grok", "work", target); !staged || err == nil || !HasErrorShape(err.Error()) {
		t.Fatalf("staged = %v, export = %v", staged, err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("after failed write: %v, %v", entries, err)
	}
}

func TestExportPreservesTargetChangedDuringStaging(t *testing.T) {
	for _, kind := range []string{"file", "nonempty directory"} {
		t.Run(kind, func(t *testing.T) {
			home, target := exportFixture(t)
			if err := os.Mkdir(target, 0o755); err != nil {
				t.Fatal(err)
			}
			var keep string
			before := atomicBeforeRename
			t.Cleanup(func() { atomicBeforeRename = before })
			atomicBeforeRename = func(path string) error {
				if filepath.Base(path) != "config.toml" {
					return nil
				}
				keep = filepath.Join(target, "notes")
				if kind == "file" {
					if err := os.Rename(target, filepath.Join(home, "original")); err != nil {
						t.Fatal(err)
					}
					keep = target
				}
				mustWrite(t, keep, "keep")
				return nil
			}
			if _, err := SwitchExport(home, "grok", "work", target); err == nil || !HasErrorShape(err.Error()) {
				t.Fatalf("export = %v", err)
			}
			if got, err := os.ReadFile(keep); err != nil || string(got) != "keep" {
				t.Fatalf("replacement = %q, %v", got, err)
			}
			if entries, err := os.ReadDir(filepath.Dir(target)); err != nil || len(entries) != 1 {
				t.Fatalf("after refused export: %v, %v", entries, err)
			}
		})
	}
}

func TestExportFailedPublishRestoresEmptyDirectory(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "out")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o755); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	// A missing stage makes the final rename fail after the move aside.
	missing := filepath.Join(parent, "missing")
	if err := publishExport(missing, target, true); err == nil || !strings.Contains(err.Error(), missing) || !HasErrorShape(err.Error()) {
		t.Fatalf("publish = %v", err)
	}
	restored, err := os.Stat(target)
	if err != nil || !os.SameFile(original, restored) || restored.Mode() != original.Mode() {
		t.Fatalf("original = %v, restored = %v, %v", original, restored, err)
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("restored directory: %v, %v", entries, err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
		t.Fatalf("after rollback: %v, %v", entries, err)
	}
}

func TestExportRollbackPreservesSecondReplacement(t *testing.T) {
	for _, when := range []string{"before check", "after check"} {
		t.Run(when, func(t *testing.T) {
			testExportRollbackReplacement(t, when == "after check")
		})
	}
}

func testExportRollbackReplacement(t *testing.T, afterCheck bool) {
	parent := t.TempDir()
	old, target := filepath.Join(parent, "old"), filepath.Join(parent, "out")
	mustWrite(t, old, "first")
	if afterCheck {
		before := exportBeforeRestore
		t.Cleanup(func() { exportBeforeRestore = before })
		exportBeforeRestore = func(path string) { mustWrite(t, path, "second") }
	} else {
		mustWrite(t, target, "second")
	}
	err := restoreExportTarget(old, target, os.ErrPermission)
	if err == nil || !HasErrorShape(err.Error()) || !strings.Contains(err.Error(), old) {
		t.Fatalf("missing recovery path: %v", err)
	}
	for path, want := range map[string]string{old: "first", target: "second"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", path, got, err)
		}
	}
}
