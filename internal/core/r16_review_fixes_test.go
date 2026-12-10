package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeminiRefusesInvalidProjectedEnv(t *testing.T) {
	const endpoint = "GOOGLE_GEMINI_BASE_URL=https://relay.example/v1"
	const original = "KEEP=\n" + endpoint + "\n\"quoted line\"\nGEMINI_MODEL=fixture\n"
	home := t.TempDir()
	spec, _ := switchSpec("gemini")
	liveDir := filepath.Join(home, spec.liveDir)
	live := filepath.Join(liveDir, ".env")
	settings := filepath.Join(liveDir, "settings.json")
	mustWrite(t, live, original)
	mustWrite(t, settings, "{}\n")
	mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
	mustWrite(t, filepath.Join(switchConfigDir(home, spec.id, "work"), ".env"), endpoint+"\nGEMINI_MODEL=fixture\n")
	mustWrite(t, filepath.Join(switchConfigDir(home, spec.id, "other"), "settings.json"), `{"model":{"name":"other"}}`)
	if _, err := ApplySwitch(home, spec.id, "work"); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(switchAppliedDir(home, spec.id), stackStateFile)
	before := string(mustRead(t, record))
	if _, err := ApplySwitch(home, spec.id, "other"); err == nil || !strings.Contains(err.Error(), live+":1") {
		t.Fatalf("switch = %v", err)
	}
	if string(mustRead(t, live)) != original || string(mustRead(t, settings)) != "{}\n" || string(mustRead(t, record)) != before {
		t.Fatal("refused projection changed live files or the applied record")
	}
	if _, err := readStackJournal(home, spec.id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused projection wrote a journal: %v", err)
	}
}

func TestGeminiRestoresSparseAndRepeatedEnvLayout(t *testing.T) {
	const first = "GEMINI_MODEL=fixture\r\n"
	const second = "GOOGLE_GEMINI_BASE_URL=https://relay.example/v1\r\n"
	const third = "GEMINI_API_KEY=fixture"
	for _, fixture := range []struct {
		name, original, bOnly, comment string
	}{
		{"sparse", first + second + third, second, ""},
		{"repeated", "# repeated\r\n" + second + "# repeated\r\n", "", "# inserted\r\n"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".gemini", ".env")
			mustWrite(t, live, fixture.original)
			mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
			mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "work"), ".env"), fixture.original)
			mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "settings"), "settings.json"), "{}\n")
			steps := []string{"settings"}
			if fixture.bOnly != "" {
				mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "one"), ".env"), fixture.bOnly)
				steps = append(steps, "one", "settings")
			}
			for _, name := range steps {
				if _, err := ApplySwitch(home, "gemini", name); err != nil {
					t.Fatal(err)
				}
			}
			if fixture.comment != "" {
				mustWrite(t, live, fixture.comment+string(mustRead(t, live)))
			}
			if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
				t.Fatal(err)
			}
			if got, want := string(mustRead(t, live)), fixture.comment+fixture.original; got != want {
				t.Fatalf("round trip = %q, want %q", got, want)
			}
		})
	}
}

func TestRemovalKeepsJournalUntilMatchingLiveFileSyncs(t *testing.T) {
	home := t.TempDir()
	spec, _ := switchSpec("gemini")
	live := filepath.Join(home, spec.liveDir, ".env")
	const base = "GEMINI_MODEL=base\n"
	mustWrite(t, live, base)
	mustWrite(t, filepath.Join(switchConfigDir(home, spec.id, "work"), ".env"), "GEMINI_MODEL=fixture\n")
	if _, err := ApplySwitch(home, spec.id, "work"); err != nil {
		t.Fatal(err)
	}
	original := syncSwitchDirectory
	t.Cleanup(func() { syncSwitchDirectory = original })
	syncSwitchDirectory = func(dir string) error {
		if dir == filepath.Dir(live) {
			return errors.New("fixture sync failure")
		}
		return original(dir)
	}
	for _, remove := range []func() error{
		func() error { _, err := SwitchRemove(home, spec.id, "work"); return err },
		func() error { return settleStackJournal(home, spec) },
	} {
		if err := remove(); err == nil || !strings.Contains(err.Error(), "recovery is pending") ||
			!strings.Contains(err.Error(), "acm config status gemini") || !strings.Contains(err.Error(), "fixture sync failure") {
			t.Fatalf("removal failure = %v", err)
		}
		if string(mustRead(t, live)) != base || stackCurrentName(home, spec.id) != "work" {
			t.Fatal("removal published metadata before the live file synced")
		}
		if _, err := readStackJournal(home, spec.id); err != nil {
			t.Fatal(err)
		}
	}
	syncSwitchDirectory = original
	if err := settleStackJournal(home, spec); err != nil || stackCurrentName(home, spec.id) != "" {
		t.Fatalf("removal replay = %v", err)
	}
	if _, err := readStackJournal(home, spec.id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removal journal = %v", err)
	}
}

func TestRemovalPublicationErrorNamesRecovery(t *testing.T) {
	home := t.TempDir()
	spec, _ := switchSpec("gemini")
	live := filepath.Join(home, spec.liveDir, ".env")
	mustWrite(t, live, "GEMINI_MODEL=base\n")
	mustWrite(t, filepath.Join(switchConfigDir(home, spec.id, "work"), ".env"), "GEMINI_MODEL=fixture\n")
	if _, err := ApplySwitch(home, spec.id, "work"); err != nil {
		t.Fatal(err)
	}
	original := atomicBeforeRename
	t.Cleanup(func() { atomicBeforeRename = original })
	atomicBeforeRename = func(path string) error {
		if path == live {
			return errors.New("fixture publication failure")
		}
		return nil
	}
	_, err := SwitchRemove(home, spec.id, "work")
	if err == nil || !strings.Contains(err.Error(), "recovery is pending") || !strings.Contains(err.Error(), "acm config status gemini") {
		t.Fatalf("removal = %v", err)
	}
	atomicBeforeRename = original
	if err := settleStackJournal(home, spec); err != nil {
		t.Fatal(err)
	}
}
