package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pre.20 skipped [[...]] bodies but resumed recording individual assignments
// at a standard table header, even inside an array element.
func pre20ArrayHome(t *testing.T, client string, nested bool) (home, live, saved, stack string) {
	t.Helper()
	home = t.TempDir()
	live = filepath.Join(home, "."+client, "config.toml")
	saved = filepath.Join(switchConfigDir(home, client, "work"), "config.toml")
	stack = filepath.Join(switchAppliedDir(home, client), stackStateFile)
	const model = "model = 'work'\n"
	local := "[[hooks.run]]\ncommand = 'local'\n"
	stored := "[[hooks.run]]\ncommand = 'stored'\n"
	seen := map[string]string{"config.toml\x00model": "model = 'work'", "auth.json\x00*": "{}"}
	covered := map[string]string{"config.toml\x00model": "model = 'base'", "auth.json\x00*": "{}"}
	if nested {
		const option = "config.toml\x00hooks.run.options.delay"
		seen[option] = "delay = 1"
		if client == "grok" {
			covered[option] = "delay = 0"
		}
		const options = "[hooks.run.options]\ndelay = 1\n[[hooks.run.steps]]\nname = 'first'\n"
		local += options
		stored += options
	}
	data, err := json.Marshal(map[string]any{"name": "work", "seen": seen, "covered": covered, "custom": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, stack, string(data))
	mustWrite(t, filepath.Join(filepath.Dir(stack), "name"), "work\n")
	mustWrite(t, live, model+local)
	mustWrite(t, saved, model+stored)
	for _, path := range []string{live, saved} {
		mustWrite(t, filepath.Join(filepath.Dir(path), "auth.json"), "{}")
	}
	return home, live, saved, stack
}

func TestPre20ArrayUpgrade(t *testing.T) {
	for _, client := range []string{"grok", "codex"} {
		for _, shape := range []string{"simple", "nested"} {
			t.Run(client+"/"+shape, func(t *testing.T) {
				home, live, saved, stack := pre20ArrayHome(t, client, shape == "nested")
				original, payload := string(mustRead(t, live)), string(mustRead(t, saved))
				if diff, n, b, err := SwitchDiffCounts(home, client, "work"); err != nil || n+b != 0 {
					t.Fatalf("upgrade diff = %q, %v", diff, err)
				}
				if _, err := SaveSwitch(home, client, "", true, true); err != nil {
					t.Fatal(err)
				}
				if _, err := RestoreSwitch(home, client, ""); err != nil {
					t.Fatal(err)
				}
				if string(mustRead(t, saved)) != payload || string(mustRead(t, live)) != original {
					t.Fatal("upgrade changed the saved or live hook")
				}
				upgraded := readTestStack(t, stack)
				if !upgraded.TOMLArrays || upgraded.Seen["config.toml\x00hooks.run"] != parseTomlDoc([]byte(original))["hooks.run"] {
					t.Fatalf("missing array baseline in %v", upgraded.Seen)
				}
				// After the first read a new array is a real edit. Discard
				// must restore the live baseline, even for a tracked hook.
				mustWrite(t, live, strings.Replace(original, "local", "changed", 1)+"[[other]]\nx = 1\n")
				if diff, n, b, err := SwitchDiffCounts(home, client, "work"); err != nil || n+b != 2 || (n == 1) != (client == "grok") {
					t.Fatalf("post-upgrade diff = %q (%d/%d), %v", diff, n, b, err)
				}
				if _, err := RestoreSwitch(home, client, ""); err != nil {
					t.Fatal(err)
				}
				if string(mustRead(t, live)) != original || string(mustRead(t, saved)) != payload {
					t.Fatal("discard did not preserve the two independent hooks")
				}
				if _, err := ApplySwitch(home, client, "work"); err != nil {
					t.Fatal(err)
				}
				if _, err := SwitchRemove(home, client, "work"); err != nil {
					t.Fatal(err)
				}
				want := strings.Replace(original, "'work'", "'base'", 1)
				if client == "grok" {
					want = strings.Replace(want, "delay = 1", "delay = 0", 1)
				}
				if got := string(mustRead(t, live)); got != want {
					t.Fatalf("restored base = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestPre20ArrayFirstSaveOrDiscard(t *testing.T) {
	for _, client := range []string{"grok", "codex"} {
		t.Run(client, func(t *testing.T) {
			home, live, saved, _ := pre20ArrayHome(t, client, true)
			original, payload := string(mustRead(t, live)), string(mustRead(t, saved))
			mustWrite(t, live, strings.Replace(original, "'work'", "'edited'", 1))
			if client == "grok" {
				if _, err := SaveSwitch(home, client, "", true, false); err != nil {
					t.Fatal(err)
				}
				if got := string(mustRead(t, saved)); got != strings.Replace(payload, "'work'", "'edited'", 1) {
					t.Fatalf("saving the model replaced the stored hook: %q", got)
				}
			} else {
				if _, err := RestoreSwitch(home, client, ""); err != nil {
					t.Fatal(err)
				}
				if got := string(mustRead(t, live)); got != original {
					t.Fatalf("discarding the model edit changed the local hook: %q", got)
				}
			}
		})
	}
}

func TestPre20AmbiguousArrayRefused(t *testing.T) {
	for _, change := range []string{"edited", "repeated"} {
		t.Run(change, func(t *testing.T) {
			home, live, saved, stack := pre20ArrayHome(t, "grok", true)
			original := string(mustRead(t, live))
			if change == "edited" {
				mustWrite(t, live, strings.Replace(original, "delay = 1", "delay = 2", 1))
			} else {
				mustWrite(t, live, original+"[[hooks.run]]\n[hooks.run.options]\ndelay = 1\n")
			}
			before := liveSnapshot(t, live, saved, stack)
			_, err := SaveSwitch(home, "grok", "", true, true)
			requireRefusedUnchanged(t, err, before, "hooks.run", nothingChanged, "retry")
			_, err = RestoreSwitch(home, "grok", "")
			requireRefusedUnchanged(t, err, before, "hooks.run", nothingChanged, "retry")
			if backups, err := ConfigBackups(home, "grok"); err != nil || len(backups) != 0 {
				t.Fatalf("backups = %v, %v", backups, err)
			}
		})
	}
}

func TestPre20QuotedArraySubtable(t *testing.T) {
	home, live, saved, stack := pre20ArrayHome(t, "grok", true)
	for _, path := range []string{live, saved, stack} {
		mustWrite(t, path, strings.ReplaceAll(string(mustRead(t, path)), "hooks.run", "hooks.'run.local'"))
	}
	if diff, n, b, err := SwitchDiffCounts(home, "grok", "work"); err != nil || n+b != 0 {
		t.Fatalf("upgrade diff = %q, %v", diff, err)
	}
	if _, err := SwitchRemove(home, "grok", "work"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, live)); !strings.Contains(got, "delay = 0") {
		t.Fatalf("lost quoted nested base: %q", got)
	}
}

func TestUnmarkedRecordedArrayEdit(t *testing.T) {
	home, live, saved, stack := pre20ArrayHome(t, "grok", false)
	// An intermediate build already tracked this array, without a marker.
	mustWrite(t, stack, `{"name":"work","seen":{"config.toml\u0000model":"model = 'work'","auth.json\u0000*":"{}","config.toml\u0000hooks.run":"[[hooks.run]]\ncommand = 'stored'"},"covered":{"config.toml\u0000hooks.run":"\u0000"}}`)
	if diff, n, b, err := SwitchDiffCounts(home, "grok", "work"); err != nil || n != 1 || b != 0 {
		t.Fatalf("pending array edit = %q, %v", diff, err)
	}
	if _, err := RestoreSwitch(home, "grok", ""); err != nil {
		t.Fatal(err)
	}
	if string(mustRead(t, live)) != string(mustRead(t, saved)) {
		t.Fatal("discard did not use the previously recorded array")
	}
}

func TestPre20JSONJournalPreservesAmbiguity(t *testing.T) {
	const settings = `{"enabledPlugins":{"work.plugin@market":true},"model":"x"}`
	const legacy = `{"name":"work","seen":{"settings.json\u0000enabledPlugins.work.plugin@market":"true","settings.json\u0000model":"\"x\""},"covered":{"settings.json\u0000model":"\u0000"},"custom":[]}`
	for _, phase := range []string{"before rename", "after rename", "rollback", "legacy discard", "forward"} {
		t.Run(phase, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".claude", "settings.json")
			applied := switchAppliedDir(home, "claude")
			stack := filepath.Join(applied, stackStateFile)
			journal := filepath.Join(applied, "journal.json")
			name := "work"
			mustWrite(t, live, settings)
			mustWrite(t, stack, legacy)
			switch phase {
			case "before rename", "after rename":
				mustWrite(t, journal, `{"renameFrom":"work","renameTo":"desk","current":true}`)
				if phase == "after rename" {
					name = "desk"
				}
			case "rollback":
				mustWrite(t, stack, `{"name":"next","seen":{},"covered":{},"jsonPaths":true}`)
				mustWrite(t, journal, `{"rollback":true,"before":{},"previous":`+legacy+`}`)
			case "legacy discard":
				preimage, err := json.Marshal(map[string]string{live: stackBytesHash(nil)})
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, journal, `{"next":{"name":"gone"},"preimage":`+string(preimage)+`}`)
			case "forward":
				files, err := json.Marshal(map[string]string{live: strings.Replace(settings, `"x"`, `"next"`, 1)})
				if err != nil {
					t.Fatal(err)
				}
				mustWrite(t, journal, `{"next":`+legacy+`,"preimage":{},"files":`+string(files)+`}`)
			}
			mustWrite(t, filepath.Join(switchConfigDir(home, "claude", name), "settings.json"), settings)
			if phase != "legacy discard" {
				_, err := SwitchStatusOf(home, "claude")
				requireRefusedUnchanged(t, err, map[string]string{live: settings}, "ambiguous", "work.plugin@market")
			}
			state := readTestStack(t, stack)
			if state.JSONPaths || strings.Contains(phase, "rename") && state.Name != "desk" {
				t.Fatalf("unexpected recovered state: %+v", state)
			}
			before := liveSnapshot(t, live, stack)
			_, err := RestoreSwitch(home, "claude", "")
			requireRefusedUnchanged(t, err, before, "ambiguous", "work.plugin@market")
		})
	}
}

func TestMigratedRemovalRestoresBase(t *testing.T) {
	const model = "model = 'work'\n"
	const url = "openai_base_url = 'https://base.example'"
	const auth = `{"user_id":"fixture"}`
	for _, phase := range []string{"remove", "interrupted", "legacy journal", "unsafe"} {
		t.Run(phase, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, ".acm", "clients", "codex")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			makeTestSymlink(t, "1.0.0", filepath.Join(dir, "current"))
			live := filepath.Join(home, ".codex", "config.toml")
			login := filepath.Join(home, ".codex", "auth.json")
			mustWrite(t, live, model)
			mustWrite(t, login, auth)
			steps, err := PlanMigrate(home)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ApplyMigrate(home, steps); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, live, model+url+"\n")
			if _, err := SaveSwitch(home, "codex", "live", false, true); err != nil {
				t.Fatal(err)
			}
			stack := filepath.Join(switchAppliedDir(home, "codex"), stackStateFile)
			state := readTestStack(t, stack)
			if !state.Adopted || state.Covered[codexBaseURLID] != url || string(mustRead(t, live)) != model {
				t.Fatalf("expected a covered URL and a model-only live file, got %+v", state)
			}
			dir = switchConfigDir(home, "codex", "live")
			switch phase {
			case "remove":
				if _, err := SwitchRemove(home, "codex", "live"); err != nil {
					t.Fatal(err)
				}
			case "interrupted":
				original := atomicBeforeRename
				t.Cleanup(func() { atomicBeforeRename = original })
				atomicBeforeRename = func(path string) error {
					if path == live {
						return os.ErrPermission
					}
					return nil
				}
				_, err := SwitchRemove(home, "codex", "live")
				atomicBeforeRename = original
				if err == nil || !strings.Contains(err.Error(), "recovery is pending") {
					t.Fatalf("interruption error = %v", err)
				}
				journal, err := readStackJournal(home, "codex")
				if err != nil || !journal.KeepLive || len(journal.Files) != 1 || !strings.Contains(journal.Files[live], url) {
					t.Fatalf("removal journal = %+v, %v", journal, err)
				}
			case "legacy journal":
				mustWrite(t, filepath.Join(filepath.Dir(stack), "journal.json"), `{"remove":"live","keepLive":true,"files":{},"preimage":{}}`)
			case "unsafe":
				mustWrite(t, live, model+"[openai_base_url]\n")
				before := liveSnapshot(t, stack, live, login, filepath.Join(dir, "config.toml"))
				_, err := SwitchRemove(home, "codex", "live")
				requireRefusedUnchanged(t, err, before, "openai_base_url", nothingChanged)
				return
			}
			if status, err := SwitchStatusOf(home, "codex"); err != nil || status.State != StateDetached {
				t.Fatalf("status = %+v, %v", status, err)
			}
			got := parseTomlDoc(mustRead(t, live))
			if got["openai_base_url"] != url || got["model"] != strings.TrimSpace(model) || string(mustRead(t, login)) != auth {
				t.Fatalf("missing restored base or adopted login: %v", got)
			}
			for _, path := range []string{dir, stack, filepath.Join(filepath.Dir(stack), "journal.json")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("removal left %s: %v", path, err)
				}
			}
		})
	}
}
