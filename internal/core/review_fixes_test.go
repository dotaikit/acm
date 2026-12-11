package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDotenvBoundariesBeforeWriting(t *testing.T) {
	for _, fixture := range []struct {
		name, value string
		line        int
	}{
		{"next-line-quote", "# local\r\nKEEP=\r\n \"value\r\nGEMINI_API_KEY=inside\r\nlast\"\r\n", 2},
		{"bom", "\ufeffGEMINI_API_KEY=old\nGEMINI_API_KEY=new\n", 1},
	} {
		for _, operation := range []string{"switch-live", "switch-saved", "create", "import-live", "import-external", "save-live", "save-saved"} {
			t.Run(fixture.name+"/"+operation, func(t *testing.T) {
				home := t.TempDir()
				live := filepath.Join(home, ".gemini", ".env")
				saved := filepath.Join(switchConfigDir(home, "gemini", "work"), ".env")
				mustWrite(t, live, "KEEP=base\n")
				mustWrite(t, saved, "GEMINI_API_KEY=fixture\n")
				path := live
				if strings.HasPrefix(operation, "save") {
					if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
						t.Fatal(err)
					}
				}
				if strings.HasSuffix(operation, "-saved") {
					path = saved
				} else if operation == "import-external" {
					path = filepath.Join(t.TempDir(), ".env")
				}
				mustWrite(t, path, fixture.value)
				record := filepath.Join(switchAppliedDir(home, "gemini"), stackStateFile)
				before, _ := os.ReadFile(record)
				var err error
				switch operation {
				case "switch-live", "switch-saved":
					_, err = ApplySwitch(home, "gemini", "work")
				case "create":
					_, err = SwitchCreate(home, "gemini", "new", "", "", "fixture", "fixture-key")
				case "import-live", "import-external":
					_, err = SwitchAdd(home, "gemini", "new", "", filepath.Dir(path))
				case "save-live", "save-saved":
					_, err = SaveSwitch(home, "gemini", "work", true, true)
				}
				if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%s:%d", path, fixture.line)) {
					t.Fatalf("validation = %v", err)
				}
				after, _ := os.ReadFile(record)
				if string(after) != string(before) || string(mustRead(t, path)) != fixture.value {
					t.Fatal("validation failure changed data")
				}
				if _, err := os.Stat(switchConfigDir(home, "gemini", "new")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected new config: %v", err)
				}
			})
		}
	}
}

func TestGeminiRestoresAssignmentsAgainstSurvivingLines(t *testing.T) {
	for _, fixture := range []struct {
		name     string
		sequence []string
		comment  bool
	}{
		{"three-switches", []string{"model", "key", "work"}, false},
		{"four-switches", []string{"model", "key", "other", "work"}, false},
		{"inserted-comment", []string{"model", "key", "work"}, true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".gemini", ".env")
			const endpoint = "GOOGLE_GEMINI_BASE_URL=https://relay.example/v1"
			const key = "GEMINI_API_KEY=fixture"
			original := "# first\r\n\r\n" + endpoint + "\r\n# second\r\n" + key
			mustWrite(t, live, original)
			mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
			for name, body := range map[string]string{
				"work":  endpoint + "\r\n" + key,
				"model": endpoint + "\r\n" + key + "\r\nGEMINI_MODEL=fixture\r\n",
				"key":   key,
				"other": key + "\r\nGEMINI_MODEL=other\r\n",
			} {
				mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", name), ".env"), body)
			}
			for _, name := range fixture.sequence {
				if _, err := ApplySwitch(home, "gemini", name); err != nil {
					t.Fatal(err)
				}
				if fixture.comment && name == "key" {
					comment := "# inserted\r\n"
					mustWrite(t, live, comment+string(mustRead(t, live)))
					original = comment + original
				}
			}
			if got := string(mustRead(t, live)); got != original {
				t.Fatalf("round trip = %q, want %q", got, original)
			}
		})
	}
}

func TestGeminiRestoresAssignmentsAmidRepeatedLines(t *testing.T) {
	const before = "KEEP_ONE=fixture\r\n# repeated\r\n\r\n"
	const middle = "# GOOGLE_API_KEY=fixture-comment-marker\r\n"
	const after = "\r\n# repeated\r\nKEEP_TWO=fixture\r\n"
	const endpoint = "GOOGLE_GEMINI_BASE_URL=https://relay.example/v1"
	const key = "GEMINI_API_KEY=fixture"
	for _, setup := range []string{"blank-lines", "duplicated-comment", "legacy-raw-anchors"} {
		t.Run(setup, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".gemini", ".env")
			left, right := before+middle, after
			if setup == "duplicated-comment" {
				left, right = before+middle+"# repeated\r\n", "# repeated\r\n"+after
			}
			original := left + endpoint + "\r\n" + right + key
			mustWrite(t, live, original)
			mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
			mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "work"), ".env"), endpoint+"\n"+key+"\n")
			mustWrite(t, filepath.Join(switchConfigDir(home, "gemini", "relay"), ".env"), key+"\n")
			if _, err := ApplySwitch(home, "gemini", "relay"); err != nil {
				t.Fatal(err)
			}
			record := filepath.Join(switchAppliedDir(home, "gemini"), stackStateFile)
			saved := string(mustRead(t, record))
			digest := envLineDigest(strings.TrimSuffix(middle, "\r\n"))
			if strings.Contains(saved, "fixture-comment-marker") || !strings.Contains(saved, digest) {
				t.Fatal("record must contain a digest for the private comment")
			}
			if setup == "legacy-raw-anchors" {
				mustWrite(t, record, strings.ReplaceAll(saved, digest, "line:"+strings.TrimSuffix(middle, "\r\n")))
			}
			if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
				t.Fatal(err)
			}
			if got := string(mustRead(t, live)); got != original {
				t.Fatalf("round trip = %q, want %q", got, original)
			}
			if strings.Contains(string(mustRead(t, record)), "fixture-comment-marker") {
				t.Fatal("published record persisted the private comment")
			}
		})
	}
}

func TestGeminiRestoresOldIndexedPosition(t *testing.T) {
	var record envLinePosition
	if err := json.Unmarshal([]byte(`{"index":1,"ending":"\r\n"}`), &record); err != nil {
		t.Fatal(err)
	}
	got := string(projectEnvLines([]byte("# first\r\n# second\r\n"), map[string]string{"GEMINI_API_KEY": "GEMINI_API_KEY=fixture"},
		map[string]envLinePosition{"GEMINI_API_KEY": record}))
	if got != "# first\r\nGEMINI_API_KEY=fixture\r\n# second\r\n" {
		t.Fatalf("legacy index restored %q", got)
	}
}

func TestSchemaVersionStaysInCache(t *testing.T) {
	home := t.TempDir()
	for _, version := range []string{"/nested", "..", "a/../../outside", `a`, "\x00", "C:drive", "NUL", "com1.release", "LPT9", "SOURCE"} {
		t.Run(fmt.Sprintf("%q", version), func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"version": version})
			if err != nil {
				t.Fatal(err)
			}
			_, err = SchemaUpdate(home, "codex", SchemaRuntime{Get: func(string) ([]byte, string, error) { return body, "", nil }})
			if err == nil || !strings.Contains(err.Error(), "safe cache filename") {
				t.Fatalf("schema update = %v", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(home, ".acm")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected schema touched cache: %v", err)
	}
}

func TestRecordRecoveryProcess(t *testing.T) {
	if fixtureHome := os.Getenv("ACM_TEST_RECORD_HOME"); fixtureHome != "" {
		spec, _ := switchSpec(os.Getenv("ACM_TEST_RECORD_CLIENT"))
		if os.Getenv("ACM_TEST_RECORD_DISCARD") == "1" {
			if _, err := RestoreSwitch(fixtureHome, spec.id, ""); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := settleStackJournal(fixtureHome, spec); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, operation := range []string{"rename", "rollback", "switch-delete", "remove-delete", "remove-conflict"} {
		t.Run(operation, func(t *testing.T) {
			home := t.TempDir()
			id := "gemini"
			spec, _ := switchSpec(id)
			if _, err := InstallManagedClient(home, id, "1.0.0", ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, _ string, dest string) error {
				return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\n"), 0o755)
			}}); err != nil {
				t.Fatal(err)
			}
			work := switchConfigDir(home, id, "work")
			mustWrite(t, filepath.Join(work, ".env"), "GEMINI_API_KEY=fixture\n")
			live := filepath.Join(home, ".gemini", ".env")
			if _, err := ApplySwitch(home, id, "work"); err != nil {
				t.Fatal(err)
			}
			applied := switchAppliedDir(home, id)
			namePath := filepath.Join(applied, switchBaselineName)
			journalPath := filepath.Join(applied, stackJournalDir+".json")
			name := "work"
			var fault error
			if operation == "rename" || operation == "rollback" {
				before := atomicBeforeRename
				t.Cleanup(func() { atomicBeforeRename = before })
				atomicBeforeRename = func(path string) error {
					if path == namePath {
						return errors.New("fixture publication fault")
					}
					return nil
				}
				if operation == "rename" {
					name = "renamed"
					_, fault = SwitchMove(home, id, "work", name)
				} else {
					state, err := loadStackState(home, id)
					if err != nil {
						t.Fatal(err)
					}
					journal := stackJournal{Previous: &state, Before: map[string]string{live: "GEMINI_API_KEY=fixture\n"}}
					mustWrite(t, namePath, "other\n")
					mustWrite(t, live, "GEMINI_API_KEY=other\n")
					_, fault = stackRecoverSwitch(home, spec, journal)
				}
				atomicBeforeRename = before
				if string(mustRead(t, namePath)) == name+"\n" || stackCurrentName(home, id) != name {
					t.Fatalf("fixture did not stop between stack.json and name: %v", fault)
				}
			} else {
				sync := syncSwitchDirectory
				t.Cleanup(func() { syncSwitchDirectory = sync })
				syncSwitchDirectory = func(dir string) error {
					if _, err := os.Lstat(live); dir == filepath.Dir(live) && errors.Is(err, os.ErrNotExist) {
						return errors.New("fixture sync fault")
					}
					return sync(dir)
				}
				if operation == "switch-delete" {
					name = "other"
					mustWrite(t, filepath.Join(switchConfigDir(home, id, name), "settings.json"), "{}\n")
					_, fault = ApplySwitch(home, id, name)
				} else {
					name = ""
					_, fault = SwitchRemove(home, id, "work")
				}
				syncSwitchDirectory = sync
				if _, err := os.Stat(live); !errors.Is(err, os.ErrNotExist) || stackCurrentName(home, id) != "work" {
					t.Fatalf("fixture should have stopped after removal and before record publication: %v", err)
				}
				if operation == "remove-conflict" {
					mustWrite(t, live, "GEMINI_API_KEY=intervening\n")
					err := settleStackJournal(home, spec)
					if err == nil || !strings.Contains(err.Error(), "acm config discard gemini") {
						t.Fatalf("removal diagnostic = %v", err)
					}
				}
			}
			if fault == nil || !strings.Contains(fault.Error(), "recovery is pending") || !strings.Contains(fault.Error(), "acm config status "+id) {
				t.Fatalf("fault = %v", fault)
			}
			if _, err := os.Stat(journalPath); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestRecordRecoveryProcess$")
			cmd.Env = append(os.Environ(), "ACM_TEST_RECORD_HOME="+home, "ACM_TEST_RECORD_CLIENT="+id)
			if operation == "remove-conflict" {
				cmd.Env = append(cmd.Env, "ACM_TEST_RECORD_DISCARD=1")
			}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fresh recovery: %v; %s", err, output)
			}
			if stackCurrentName(home, id) != name || readBaselineName(home, id) != name {
				t.Fatal("recovery left a stale record")
			}
			if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("recovery left a journal: %v", err)
			}
			if operation == "remove-conflict" {
				backups, err := ConfigBackups(home, id)
				if err != nil {
					t.Fatalf("conflicting live file was not backed up: %v, %v", backups, err)
				}
				if !slices.ContainsFunc(backups, func(backup ConfigBackup) bool {
					return backup.Reason == "switch" && string(mustRead(t, filepath.Join(backup.Path, ".env"))) == "GEMINI_API_KEY=intervening\n"
				}) {
					t.Fatal("the conflicting bytes were not preserved")
				}
			}
		})
	}
}

func TestSwitchSyncsLiveAndRecordBeforeRetiringJournal(t *testing.T) {
	home := t.TempDir()
	spec, _ := switchSpec("codex")
	live := filepath.Join(home, spec.liveDir)
	applied := switchAppliedDir(home, spec.id)
	for _, name := range []string{"work", "relay"} {
		dir := switchConfigDir(home, spec.id, name)
		mustWrite(t, filepath.Join(dir, "config.toml"), "model = \""+name+"\"\n")
		mustWrite(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":"`+name+`"}`)
	}
	if _, err := ApplySwitch(home, spec.id, "work"); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(applied, stackJournalDir+".json")
	var events []string
	sync := syncSwitchDirectory
	t.Cleanup(func() { syncSwitchDirectory = sync })
	syncSwitchDirectory = func(dir string) error {
		phase := filepath.Base(dir)
		if dir == applied {
			phase = "journal"
			if _, err := os.Lstat(journal); errors.Is(err, os.ErrNotExist) {
				phase = "retire"
			} else if readBaselineName(home, spec.id) == "relay" {
				phase = "record"
			}
		}
		events = append(events, phase)
		return sync(dir)
	}
	if _, err := ApplySwitch(home, spec.id, "relay"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"applied", ".acm", filepath.Base(home), "journal", ".codex", "record", "retire"}; !slices.Equal(events, want) {
		t.Fatalf("sync sequence = %v, want %v", events, want)
	}

	syncSwitchDirectory = func(dir string) error {
		if dir == live {
			return errors.New("fixture live sync failure")
		}
		return sync(dir)
	}
	if _, err := ApplySwitch(home, spec.id, "work"); err == nil {
		t.Fatal("switch succeeded after live directory sync failed")
	}
	if err := settleStackJournal(home, spec); err == nil || !strings.Contains(err.Error(), "fixture live sync failure") {
		t.Fatalf("recovery with matching live files = %v", err)
	}
	if stackCurrentName(home, spec.id) != "relay" {
		t.Fatal("applied record was published before the live directory synced")
	}
	if _, err := os.Stat(journal); err != nil {
		t.Fatal(err)
	}
	syncSwitchDirectory = sync
	if err := settleStackJournal(home, spec); err != nil || stackCurrentName(home, spec.id) != "work" {
		t.Fatalf("recovery after sync was restored = %v", err)
	}
}

func TestSwitchBackupAppearsAfterPublication(t *testing.T) {
	home := t.TempDir()
	first := filepath.Join(home, "one")
	second := filepath.Join(home, "two")
	mustWrite(t, first, "first")
	mustWrite(t, second, "second")
	before := atomicBeforeRename
	t.Cleanup(func() { atomicBeforeRename = before })
	atomicBeforeRename = func(path string) error {
		backups, err := ConfigBackups(home, "gemini")
		if filepath.Base(path) == "two" && (err != nil || len(backups) != 0) {
			t.Fatal("a partial backup was visible")
		}
		return nil
	}
	dir, err := backupLiveSwitchFiles(home, "gemini", []string{first, second})
	backups, listErr := ConfigBackups(home, "gemini")
	if err != nil || listErr != nil || len(backups) != 1 || string(mustRead(t, filepath.Join(dir, "two"))) != "second" {
		t.Fatalf("completed backup = %q, %v", dir, err)
	}
}

func TestInactiveRemovalSyncFailureKeepsJournal(t *testing.T) {
	home := t.TempDir()
	spec, _ := switchSpec("gemini")
	dir := switchConfigDir(home, spec.id, "work")
	mustWrite(t, filepath.Join(dir, ".env"), "GEMINI_API_KEY=fixture\n")
	sync := syncSwitchDirectory
	t.Cleanup(func() { syncSwitchDirectory = sync })
	syncSwitchDirectory = func(path string) error {
		if _, err := os.Lstat(dir); path == filepath.Dir(dir) && errors.Is(err, os.ErrNotExist) {
			return errors.New("fixture removal sync fault")
		}
		return sync(path)
	}
	if _, err := SwitchRemove(home, spec.id, "work"); err == nil || !strings.Contains(err.Error(), "recovery is pending") {
		t.Fatalf("inactive removal = %v", err)
	}
	syncSwitchDirectory = sync
	journal, err := readStackJournal(home, spec.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := settleStackJournal(home, spec); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, filepath.Join(journal.Backup, ".env"))); got != "GEMINI_API_KEY=fixture\n" {
		t.Fatalf("backup = %q", got)
	}
	if _, err := readStackJournal(home, spec.id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery left a journal: %v", err)
	}
}
