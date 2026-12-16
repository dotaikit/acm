//go:build linux

package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupR23Account(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = 'base-model'\n")
	dir := switchConfigDir(home, "codex", "work")
	mustWrite(t, filepath.Join(dir, "config.toml"), "model = 'saved-model'\n")
	mustWrite(t, filepath.Join(dir, "auth.json"), "{\"OPENAI_API_KEY\":\"fixture-old-key\"}\n")
	if _, err := ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestR23RemovePreviewRecognizesJournalTargetAsCurrent(t *testing.T) {
	home := setupR23Account(t)
	work := switchConfigDir(home, "codex", "next")
	mustWrite(t, filepath.Join(work, "config.toml"), "model = 'next-model'\n")
	mustWrite(t, filepath.Join(work, "auth.json"), "{\"OPENAI_API_KEY\":\"fixture-old-key\"}\n")
	live := filepath.Join(home, ".codex", "config.toml")
	atomicBeforeRename = func(path string) error {
		if filepath.Base(path) == "stack.json" {
			return errors.New("fixture interrupt")
		}
		return nil
	}
	_, err := ApplySwitch(home, "codex", "next")
	atomicBeforeRename = nil
	if err == nil {
		t.Fatal("failed to seed the interrupted switch")
	}
	review, err := PrepareSwitchRemoval(home, "codex", "next", time.Now())
	if err != nil || review.Preview == "" {
		t.Fatalf("pending target lacked a remove confirmation: %v", err)
	}
	mustWrite(t, live, "model = 'edited-after-preview'\n")
	if _, err := review.Apply(); err == nil || !strings.Contains(err.Error(), "state changed while reviewing") {
		t.Fatalf("remove after a live edit = %v", err)
	}
	if got := string(mustRead(t, live)); got != "model = 'edited-after-preview'\n" || !stackConfigExists(home, switchSpecsForTest(t, "codex"), "next") {
		t.Fatalf("remove changed the live file or removed the saved config: %s", got)
	}
}

func TestR23UnfinishedDiscardPreviewEscapesLivePaths(t *testing.T) {
	home := filepath.Join(t.TempDir(), "fixture\x1b\npath")
	spec := switchSpecsForTest(t, "codex")
	path := filepath.Join(home, spec.liveDir, "config.toml")
	mustWrite(t, path, "model = 'new'\n")
	journal := stackJournal{Before: map[string]string{path: "model = 'prior'\n"}, Preimage: map[string]string{path: "other"}}
	if err := writeStackJournal(home, spec.id, journal); err != nil {
		t.Fatal(err)
	}
	preview, err := RestorePreview(home, spec.id, "")
	if err != nil || strings.ContainsRune(preview, '\x1b') || !strings.Contains(preview, `fixture\x1b\npath`) {
		t.Fatalf("unsafe discard preview = %q, %v", preview, err)
	}
}

func switchSpecsForTest(t *testing.T, client string) switchClientSpec {
	t.Helper()
	spec, ok := switchSpec(client)
	if !ok {
		t.Fatal(fmt.Errorf("unknown fixture client %s", client))
	}
	return spec
}
