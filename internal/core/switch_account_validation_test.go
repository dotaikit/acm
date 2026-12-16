package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokBrokenConfigPreservesSavedBase(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	auth := filepath.Join(home, ".grok", "auth.json")
	toml := filepath.Join(home, ".grok", "config.toml")
	mustWrite(t, toml, "keep = \"base\"\n")
	mustWrite(t, filepath.Join(source, "auth.json"), `{"user_id":"one"}`)
	if _, err := SwitchAdd(home, "grok", "work", "", source); err != nil {
		t.Fatal(err)
	}
	// A previous version accepted this whole file as a single opaque key.
	broken := filepath.Join(switchConfigDir(home, "grok", "broken"), "config.toml")
	mustWrite(t, broken, "bad text")
	if _, err := ApplySwitch(home, "grok", "work"); err != nil {
		t.Fatal(err)
	}
	const base = "keep = \"new-base\"\n"
	mustWrite(t, toml, base)
	if _, err := SaveSwitch(home, "grok", "work", false, true); err != nil {
		t.Fatal(err)
	}
	before := liveSnapshot(t, auth, toml, filepath.Join(switchAppliedDir(home, "grok"), stackStateFile))
	_, err := ApplySwitch(home, "grok", "broken")
	if err == nil {
		t.Error("accepted a broken config")
	} else {
		requireRefusedUnchanged(t, err, before, broken, nothingChanged)
	}
	if _, err := ApplySwitch(home, "grok", "work"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(toml); err != nil || string(got) != base {
		t.Fatalf("saved base after switching back = %q, %v", got, err)
	}
}

func TestImportAndUseRejectInvalidAccountFiles(t *testing.T) {
	for _, tc := range []struct{ client, file, bad string }{
		{"grok", "config.toml", "bad text"},
		{"codex", "config.toml", "model = 'other'\nbad text"},
		{"codex", "auth.json", "not json"},
		{"codex", "auth.json", "{}{}"},
		{"codex", "auth.json", ""},
		{"gemini", "oauth_creds.json", "not json"},
		{"gemini", "oauth_creds.json", "[]"},
		{"gemini", "oauth_creds.json", "  "},
		{"grok", "auth.json", "null"},
		{"gemini", "settings.json", "[]"},
	} {
		t.Run(tc.client+"/"+tc.file, func(t *testing.T) {
			home, source := t.TempDir(), t.TempDir()
			spec, _ := switchSpec(tc.client)
			live := filepath.Join(home, spec.liveDir)
			if tc.client == "codex" {
				mustWrite(t, filepath.Join(source, "config.toml"), "model = 'other'\n")
				mustWrite(t, filepath.Join(source, "auth.json"), `{"token":"other"}`)
			}
			bad := filepath.Join(source, tc.file)
			mustWrite(t, bad, tc.bad)
			_, err := SwitchAdd(home, tc.client, "broken", "", source)
			if err == nil || !strings.Contains(err.Error(), bad) || !strings.Contains(err.Error(), nothingChanged) {
				t.Errorf("import error = %v", err)
			}
			if _, err := os.Stat(switchConfigDir(home, tc.client, "broken")); !os.IsNotExist(err) {
				t.Errorf("invalid import published a config: %v", err)
			}

			// Simulate a previously imported config, including a valid sibling file.
			saved := switchConfigDir(home, tc.client, "old")
			var paths []string
			for _, file := range spec.files {
				if file == ".env" {
					continue
				}
				path := filepath.Join(live, file)
				paths = append(paths, path)
				data := `{"token":"base"}`
				if file == "config.toml" {
					data = "model = 'base'\n"
				}
				mustWrite(t, path, data)
				if input, err := os.ReadFile(filepath.Join(source, file)); err == nil {
					mustWrite(t, filepath.Join(saved, file), string(input))
				}
			}
			before := liveSnapshot(t, paths...)
			_, err = ApplySwitch(home, tc.client, "old")
			requireRefusedUnchanged(t, err, before, filepath.Join(saved, tc.file), nothingChanged)
			for _, name := range []string{stackStateFile, "journal.json"} {
				if _, err := os.Stat(filepath.Join(switchAppliedDir(home, tc.client), name)); !os.IsNotExist(err) {
					t.Errorf("invalid switch published %s: %v", name, err)
				}
			}
		})
	}
}

func TestRecoveryRejectsInvalidAccountFilesBeforeReplay(t *testing.T) {
	for _, tc := range []struct{ client, file, bad, operation string }{
		{"codex", "config.toml", "bad text", "switch"},
		{"grok", "config.toml", "model =", "removal"},
		{"codex", "auth.json", "[]", "rollback"},
		{"gemini", "oauth_creds.json", "{}{}", "switch"},
		{"gemini", "settings.json", "null", "switch"},
	} {
		t.Run(tc.client+"/"+tc.file, func(t *testing.T) {
			home := t.TempDir()
			spec, _ := switchSpec(tc.client)
			live := filepath.Join(home, spec.liveDir)
			bad := filepath.Join(live, tc.file)
			mustWrite(t, bad, tc.bad)
			other := filepath.Join(live, spec.files[0])
			if other == bad {
				other = filepath.Join(live, spec.files[1])
			}
			sibling := "{}"
			switch filepath.Base(other) {
			case "config.toml":
				sibling = "model = 'work'\n"
			case ".env":
				sibling = "GEMINI_MODEL=work\n"
			}
			mustWrite(t, other, sibling)
			mustWrite(t, filepath.Join(switchConfigDir(home, tc.client, "work"), "meta.json"), "{}")
			journal := stackJournal{
				Next:     stackState{Name: "work"},
				Preimage: map[string]string{bad: stackBytesHash(nil), other: stackBytesHash([]byte(sibling))},
				Files:    map[string]string{bad: tc.bad, other: ""},
			}
			switch tc.operation {
			case "removal":
				journal.Remove = "work"
			case "rollback":
				journal.Rollback = true
				journal.Before = journal.Files
				journal.Files = nil
			}
			if err := writeStackJournal(home, tc.client, journal); err != nil {
				t.Fatal(err)
			}
			before := liveSnapshot(t, bad, other, filepath.Join(switchAppliedDir(home, tc.client), "journal.json"))
			err := settleStackJournal(home, spec)
			requireRefusedUnchanged(t, err, before, tc.file, nothingChanged)
		})
	}
}

func TestRecoveryRejectsInvalidUnchangedCredential(t *testing.T) {
	home, toml := codexEndpointHome(t)
	auth := filepath.Join(home, ".codex", "auth.json")
	mustWrite(t, auth, "not json")
	// The interrupted switch updated the model but left auth.json alone.
	journal := stackJournal{
		Next:     stackState{Name: "chatgpt"},
		Preimage: map[string]string{auth: stackBytesHash(mustRead(t, auth)), toml: stackBytesHash(nil)},
		Files:    map[string]string{toml: string(mustRead(t, toml))},
	}
	if err := writeStackJournal(home, "codex", journal); err != nil {
		t.Fatal(err)
	}
	applied := switchAppliedDir(home, "codex")
	before := liveSnapshot(t, auth, toml, filepath.Join(applied, stackStateFile), filepath.Join(applied, "journal.json"))
	spec, _ := switchSpec("codex")
	err := settleStackJournal(home, spec)
	requireRefusedUnchanged(t, err, before, auth, nothingChanged)
}

func TestLegacyRecoveryRejectsInvalidCredentialBeforeBackup(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex", "auth.json")
	mustWrite(t, live, "{}")
	state := stackState{Name: "work", Seen: map[string]string{accountKeyID("auth.json", stackWholeKey): "not json"}}
	if err := saveStackState(home, "codex", state); err != nil {
		t.Fatal(err)
	}
	spec, _ := switchSpec("codex")
	_, err := stackRecoverSwitch(home, spec, stackJournal{})
	requireRefusedUnchanged(t, err, map[string]string{live: "{}"}, live, nothingChanged)
	if _, err := os.Stat(filepath.Join(home, ".acm", "backups")); !os.IsNotExist(err) {
		t.Errorf("created a backup before rejecting malformed credentials: %v", err)
	}
}

func TestCodexClearedEndpointStaysCovered(t *testing.T) {
	const base = `openai_base_url = "https://relay.example/v1"`
	const updated = `openai_base_url = "https://custom.example/v1"`
	for _, tc := range []struct{ name, initial, want string }{
		{"reselect", base, base},
		{"replace base", base, updated},
		{"add to base", "", updated},
		{"drop from config", base, base},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			toml := filepath.Join(home, ".codex", "config.toml")
			mustWrite(t, toml, tc.initial+"\n")
			if _, err := SwitchCreate(home, "codex", "work", "", "", "work-model", "fixture"); err != nil {
				t.Fatal(err)
			}
			if tc.name == "drop from config" {
				path := filepath.Join(switchConfigDir(home, "codex", "work"), "config.toml")
				mustWrite(t, path, updated+"\n"+string(mustRead(t, path)))
			}
			if _, err := ApplySwitch(home, "codex", "work"); err != nil {
				t.Fatal(err)
			}
			if tc.name == "drop from config" {
				mustWrite(t, toml, strings.Replace(string(mustRead(t, toml)), updated+"\n", "", 1))
				if _, err := SaveSwitch(home, "codex", "work", true, false); err != nil {
					t.Fatal(err)
				}
			} else if tc.want == updated {
				mustWrite(t, toml, updated+"\n"+string(mustRead(t, toml)))
				if text, err := SaveSwitch(home, "codex", "work", false, true); err != nil || text != "Saved the base." {
					t.Fatalf("save = %q, %v", text, err)
				}
			} else if text, err := ApplySwitch(home, "codex", "work"); err != nil || text != "Already on work." {
				t.Fatalf("reselect = %q, %v", text, err)
			}
			if got := string(mustRead(t, toml)); strings.Contains(got, "openai_base_url") {
				t.Errorf("live endpoint was not cleared: %s", got)
			}
			state := readTestStack(t, filepath.Join(switchAppliedDir(home, "codex"), stackStateFile))
			if got := state.Covered[accountKeyID("config.toml", "openai_base_url")]; got != tc.want {
				t.Errorf("covered endpoint = %q, want %q", got, tc.want)
			}
			if _, err := SwitchRemove(home, "codex", "work"); err != nil {
				t.Fatal(err)
			}
			if got := parseTomlDoc(mustRead(t, toml))["openai_base_url"]; got != tc.want {
				t.Errorf("restored endpoint = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEscapedTOMLEndpointRefused(t *testing.T) {
	const endpoint = `"openai_base_\u0075rl" = "https://relay.example/v1"` + "\n"
	for _, action := range []string{"select", "select saved", "save base", "reselect", "remove"} {
		t.Run(action, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".codex", "config.toml")
			auth := filepath.Join(home, ".codex", "auth.json")
			dir := switchConfigDir(home, "codex", "work")
			saved := filepath.Join(dir, "config.toml")
			stack := filepath.Join(switchAppliedDir(home, "codex"), stackStateFile)
			if _, err := SwitchCreate(home, "codex", "work", "", "", "demo", "fixture"); err != nil {
				t.Fatal(err)
			}
			paths := []string{live, auth, saved, filepath.Join(dir, "auth.json")}
			initial := action == "select" || action == "select saved"
			if initial {
				mustWrite(t, auth, "{}")
				mustWrite(t, live, "model = 'base'\n")
			} else {
				if _, err := ApplySwitch(home, "codex", "work"); err != nil {
					t.Fatal(err)
				}
				// An otherwise eligible refresh must wait for TOML validation.
				mustWrite(t, auth, string(jsonSetPath(mustRead(t, auth), []string{"extra"}, "1")))
				paths = append(paths, stack)
			}
			path := live
			if action == "select saved" {
				path = saved
			}
			mustWrite(t, path, endpoint+string(mustRead(t, path)))
			before := liveSnapshot(t, paths...)
			var err error
			switch action {
			case "save base":
				_, err = SaveSwitch(home, "codex", "work", false, true)
			case "remove":
				_, err = SwitchRemove(home, "codex", "work")
			default:
				_, err = ApplySwitch(home, "codex", "work")
			}
			requireRefusedUnchanged(t, err, before, path, "openai_base_url", nothingChanged, "retry")
			if initial {
				if _, err := os.Stat(stack); !os.IsNotExist(err) {
					t.Errorf("created applied record: %v", err)
				}
			}
			if len(switchBackupFiles(t, home)) != 0 {
				t.Error("refused operation created a backup")
			}
		})
	}
}

func TestEscapedTOMLKeysOnly(t *testing.T) {
	for _, doc := range []string{
		`[model_providers."r\u0065lay"]`,
		`[["r\u0065lay".options]]`,
		`settings = [{ "r\u0065lay" = true }]`,
	} {
		if err := validateAccountFile("config.toml", []byte(doc)); err == nil || !strings.Contains(err.Error(), "relay") {
			t.Errorf("escaped key in %s: %v", doc, err)
		}
	}
	const plain = `"openai_base_url" = "https://relay.example/\u00761"
'literal\u0061' = "value" # "comment\u0061" = true
`
	if err := validateAccountFile("config.toml", []byte(plain)); err != nil {
		t.Fatal(err)
	}
}

func TestCodexBaseEndpointSurvivesRecordWriteFailure(t *testing.T) {
	home := t.TempDir()
	if _, err := SwitchCreate(home, "codex", "work", "", "", "work-model", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	edited := "openai_base_url = 'https://custom.example/v1'\n" + string(mustRead(t, path))
	mustWrite(t, path, edited)
	original := atomicBeforeRename
	t.Cleanup(func() { atomicBeforeRename = original })
	atomicBeforeRename = func(path string) error {
		if filepath.Base(path) == stackStateFile {
			return os.ErrPermission
		}
		return nil
	}
	_, err := SaveSwitch(home, "codex", "work", false, true)
	requireRefusedUnchanged(t, err, map[string]string{path: edited}, os.ErrPermission.Error())
}

func TestImportSettlesPartialSwitchBeforeReadingSource(t *testing.T) {
	for _, mode := range []string{"live", "from"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			for _, name := range []string{"one", "two"} {
				if _, err := SwitchCreate(home, "codex", name, "", "", name, "fixture-"+name); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ApplySwitch(home, "codex", "one"); err != nil {
				t.Fatal(err)
			}
			toml := filepath.Join(home, ".codex", "config.toml")
			first := string(mustRead(t, toml))
			crashMidSwitch(t, home, "codex", "two")
			mustWrite(t, toml, first) // Only auth.json made it to disk.
			source := ""
			want := switchConfigDir(home, "codex", "two")
			if mode == "from" {
				source = t.TempDir()
				want = source
				mustWrite(t, filepath.Join(source, "config.toml"), "custom_mode = 'fast'\n")
				mustWrite(t, filepath.Join(source, "auth.json"), "{}")
				journal, err := readStackJournal(home, "codex")
				if err != nil {
					t.Fatal(err)
				}
				journal.Next.Custom = []string{accountKeyID("config.toml", "custom_mode")}
				if err := writeStackJournal(home, "codex", journal); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := SwitchAdd(home, "codex", "copy", "", source); err != nil {
				t.Fatal(err)
			}
			if got := stackCurrentName(home, "codex"); got != "two" {
				t.Fatalf("current = %q", got)
			}
			spec, _ := switchSpec("codex")
			for _, file := range spec.files {
				got := mustRead(t, filepath.Join(switchConfigDir(home, "codex", "copy"), file))
				if string(got) != string(mustRead(t, filepath.Join(want, file))) {
					t.Errorf("imported %s before recovery finished", file)
				}
			}
		})
	}
}
