package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRefreshRefusesConflictingIdentity(t *testing.T) {
	for _, tc := range []struct{ client, file, saved, changed string }{
		{"codex", "auth.json", `{"OPENAI_API_KEY":"fixture","user_id":"one"}`, `{"OPENAI_API_KEY":"fixture","user_id":"two"}`},
		{"grok", "auth.json", `{"account_id":"team","user_id":"one","token":"first"}`, `{"account_id":"team","user_id":"two","token":"second"}`},
		{"gemini", "oauth_creds.json", `{"user_id":"one","email":"same@example.org"}`, `{"user_id":"two","email":"same@example.org"}`},
		{"gemini", "oauth_creds.json", `{"email":"same@example.org","id_token":"` + testJWT(`{"sub":"one"}`) + `"}`, `{"email":"same@example.org","id_token":"` + testJWT(`{"sub":"two"}`) + `"}`},
	} {
		t.Run(tc.client, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, "."+tc.client, tc.file)
			saved := filepath.Join(switchConfigDir(home, tc.client, "work"), tc.file)
			mustWrite(t, live, tc.saved)
			if tc.client == "codex" {
				mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = 'work'\n")
			}
			if _, err := SwitchAdd(home, tc.client, "work", "", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := ApplySwitch(home, tc.client, "work"); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, live, tc.changed)
			if status, err := SwitchStatusOf(home, tc.client); err != nil || !status.Edited {
				t.Errorf("status = %+v, %v", status, err)
			}
			if string(mustRead(t, saved)) != tc.saved || string(mustRead(t, live)) != tc.changed {
				t.Error("status replaced credentials belonging to another user")
			}
		})
	}
}

func TestCodexKeyDoesNotOverrideTokenIdentity(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex", "auth.json")
	saved := filepath.Join(switchConfigDir(home, "codex", "work"), "auth.json")
	mustWrite(t, live, `{"tokens":{"account_id":"team","user_id":"one","id_token":{"sub":"one"}}}`)
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = 'work'\n")
	if _, err := SwitchAdd(home, "codex", "work", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitchEdit(home, "codex", "work", SwitchEdit{APIKey: ptr("fixture")}); err != nil {
		t.Fatal(err)
	}
	before := string(mustRead(t, saved))
	if !strings.Contains(before, "OPENAI_API_KEY") || strings.Count(before, `"one"`) != 2 || string(mustRead(t, live)) != before {
		t.Fatal("expected a key and both token identifiers in the saved and live copies")
	}
	backups := switchBackupFiles(t, home)
	changed := strings.ReplaceAll(before, `"one"`, `"two"`)
	mustWrite(t, live, changed)
	if status, err := SwitchStatusOf(home, "codex"); err != nil || !status.Edited {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if string(mustRead(t, saved)) != before || string(mustRead(t, live)) != changed {
		t.Error("status replaced credentials belonging to another user")
	}
	if !reflect.DeepEqual(switchBackupFiles(t, home), backups) {
		t.Error("status changed backups for a skipped refresh")
	}
}

func TestCodexMixedCredentialIdentifiers(t *testing.T) {
	auth := func(claims string) string {
		return `{"OPENAI_API_KEY":"fixture","tokens":{"account_id":"team","user_id":"one","sub":"user","id_token":"` + testJWT(claims) + `"}}`
	}
	const claims = `{"account_id":"team","user_id":"one","sub":"user","https://api.openai.com/auth":{"chatgpt_user_id":"shared"}}`
	saved := auth(claims)
	for _, part := range []string{"team", "one", "user", "shared"} {
		change := func(text string) string { return strings.Replace(text, `"`+part+`"`, `"other"`, 1) }
		if sameCodexIdentity([]byte(auth(change(claims))), []byte(saved)) {
			t.Errorf("accepted a change to %s in the JWT", part)
		}
		if part != "shared" && sameCodexIdentity([]byte(change(saved)), []byte(saved)) {
			t.Errorf("accepted a change to %s in tokens", part)
		}
	}
	keyOnly := []byte(`{"OPENAI_API_KEY":"fixture"}`)
	if sameCodexIdentity(keyOnly, []byte(saved)) || sameCodexIdentity([]byte(saved), keyOnly) {
		t.Error("accepted tokens on just one side")
	}
	if !sameCodexIdentity([]byte(auth(strings.Replace(claims, "{", `{"exp":2,`, 1))), []byte(saved)) {
		t.Error("refused a refresh for the same user")
	}
}

// Include both live switch backups and the saved copies kept at refresh.
func switchBackupFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	root := filepath.Join(home, ".acm", "backups")
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if path == root && os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			files[path] = string(mustRead(t, path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestRefusedDiscardPreservesBackupHistory(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".gemini", "settings.json")
	env := filepath.Join(home, ".gemini", ".env")
	const original = `{"model":{"name":"old"}}`
	mustWrite(t, live, original)
	if _, err := SwitchCreate(home, "gemini", "work", "", "", "demo", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
		t.Fatal(err)
	}
	backups := switchBackupFiles(t, home)
	if len(backups) != 1 {
		t.Fatalf("expected one original switch backup, got %d files", len(backups))
	}
	for _, data := range backups {
		if data != original {
			t.Fatal("missing the original settings backup")
		}
	}
	mustWrite(t, live, `{"model":"x"}`)
	mustWrite(t, env, "GEMINI_API_KEY=changed\n")
	before := liveSnapshot(t, live, env, filepath.Join(switchAppliedDir(home, "gemini"), stackStateFile))
	for range 20 {
		_, err := RestoreSwitch(home, "gemini", "work")
		requireRefusedUnchanged(t, err, before, "model", nothingChanged)
	}
	if got := switchBackupFiles(t, home); !reflect.DeepEqual(got, backups) {
		t.Fatalf("refused discards changed backup paths or contents, now %d files", len(got))
	}
}

func TestMigrateMissingCurrentPreservesCoveredBase(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "clients", "claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	makeTestSymlink(t, "1.0.0", filepath.Join(dir, "current"))
	live := filepath.Join(home, ".claude", "settings.json")
	mustWrite(t, live, "{}")
	stale, err := PlanMigrate(home)
	if err != nil || migrateStep(t, stale, "claude").Action != MigrateCreate {
		t.Fatalf("initial plan = %+v, %v", stale, err)
	}
	if _, err := SwitchCreate(home, "claude", "work", "", "", "", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, live, string(jsonSetPath(mustRead(t, live), []string{"model"}, `"base-value"`)))
	if _, err := SaveSwitch(home, "claude", "work", false, true); err != nil {
		t.Fatal(err)
	}
	model := "changed"
	if _, err := ApplySwitchEdit(home, "claude", "work", SwitchEdit{Model: &model}); err != nil {
		t.Fatal(err)
	}
	current := switchConfigDir(home, "claude", "work")
	if err := os.Rename(current, filepath.Join(home, "aside")); err != nil {
		t.Fatal(err)
	}
	stack := filepath.Join(switchAppliedDir(home, "claude"), stackStateFile)
	before := liveSnapshot(t, stack, live)
	if !strings.Contains(before[stack], "base-value") {
		t.Fatal("missing covered base in fixture")
	}
	if _, err := PlanMigrate(home); err == nil || !strings.Contains(err.Error(), "work") || !strings.Contains(err.Error(), "acm config use claude") {
		t.Errorf("plan error = %v", err)
	}
	_, err = ApplyMigrate(home, stale)
	requireRefusedUnchanged(t, err, before, "work", "acm config use claude")
	if _, err := os.Stat(switchConfigDir(home, "claude", "live")); !os.IsNotExist(err) {
		t.Fatalf("published live config: %v", err)
	}
}

func TestJSONMemberPathsRoundTrip(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".claude", "settings.json")
	const base = `{"enabledPlugins":{"work.plugin@market":true},"":{"x.y":1}}`
	mustWrite(t, live, base)
	if _, err := SwitchCreate(home, "claude", "work", "", "", "x", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	original := string(mustRead(t, live))
	changed := strings.ReplaceAll(strings.Replace(original, `"x.y":1`, `"x.y":2`, 1), "true", "false")
	mustWrite(t, live, changed)
	if diff, _, count, err := SwitchDiffCounts(home, "claude", "work"); err != nil || count != 2 || !strings.Contains(diff, "work.plugin@market") {
		t.Errorf("diff = %q, base count = %d, %v", diff, count, err)
	}
	if _, err := RestoreSwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	assertSettingsTree(t, live, original)
	mustWrite(t, live, changed)
	if _, err := SaveSwitch(home, "claude", "work", false, true); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, live, original)
	if _, err := RestoreSwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	assertSettingsTree(t, live, changed)
}

func assertSettingsTree(t *testing.T, path, want string) {
	t.Helper()
	var actual, expected map[string]any
	got := mustRead(t, path)
	if decodeJSONNumbers(got, &actual) != nil || decodeJSONNumbers([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("settings = %s, want %s", got, want)
	}
}

func TestJSONLegacyAmbiguousPathRefused(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".claude", "settings.json")
	stack := filepath.Join(switchAppliedDir(home, "claude"), stackStateFile)
	mustWrite(t, filepath.Join(switchConfigDir(home, "claude", "work"), "settings.json"), "{}")
	mustWrite(t, stack, `{"name":"work","seen":{"settings.json\u0000a.b":"true"},"covered":{}}`)
	mustWrite(t, live, `{"a.b":false,"a":{"b":false}}`)
	before := liveSnapshot(t, live, stack)
	_, err := RestoreSwitch(home, "claude", "work")
	requireRefusedUnchanged(t, err, before, "ambiguous", "a.b")
	// If the member has gone from both files, the record alone cannot
	// distinguish a deleted literal key from a deleted nested member.
	mustWrite(t, live, `{}`)
	before = liveSnapshot(t, live, stack)
	_, err = RestoreSwitch(home, "claude", "work")
	requireRefusedUnchanged(t, err, before, "ambiguous", "a.b")
	mustWrite(t, live, `{"a":{"b":false}}`)
	if _, err := RestoreSwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	assertSettingsTree(t, live, `{"a":{"b":true}}`)
}

func TestOverlayArrayTables(t *testing.T) {
	const model = "model = 'work'\n"
	const hooks = "[[hooks.run]]\ncommand = 'local-only'\n[[hooks.run]]\ncommand = 'second'\n"
	const servers = "[[mcp_servers]]\nname = 'helper'\n"
	for _, client := range []string{"codex", "grok"} {
		t.Run(client, func(t *testing.T) {
			home, source := t.TempDir(), t.TempDir()
			mustWrite(t, filepath.Join(source, "config.toml"), model+hooks+servers)
			mustWrite(t, filepath.Join(source, "auth.json"), "{}")
			if _, err := SwitchAdd(home, client, "work", "", source); err != nil {
				t.Fatal(err)
			}
			saved := filepath.Join(switchConfigDir(home, client, "work"), "config.toml")
			if client == "codex" {
				if got := string(mustRead(t, saved)); got != model {
					t.Fatalf("import kept live-only tables: %s", got)
				}
				return
			}
			live := filepath.Join(home, ".grok", "config.toml")
			const base = "keep = 1\n[[hooks.run]]\ncommand = 'base'\n"
			mustWrite(t, live, base)
			if _, err := ApplySwitch(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			assertTomlTree := func(want string) {
				t.Helper()
				wantDoc, err := decodeTomlTree([]byte(want))
				if err != nil {
					t.Fatal(err)
				}
				got, err := decodeTomlTree(mustRead(t, live))
				if err != nil || !reflect.DeepEqual(got, wantDoc) {
					t.Fatalf("live = %#v, want %#v, error %v", got, wantDoc, err)
				}
			}
			assertTomlTree("keep = 1\n" + model + hooks + servers)
			changed := strings.Replace(string(mustRead(t, live)), "second", "edited", 1)
			mustWrite(t, live, changed)
			if diff, n, _, err := SwitchDiffCounts(home, client, "work"); err != nil || n != 1 || !strings.Contains(diff, "hooks.run") {
				t.Fatalf("array diff = %q, %v", diff, err)
			}
			if _, err := RestoreSwitch(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			assertTomlTree("keep = 1\n" + model + hooks + servers)
			mustWrite(t, live, changed)
			if _, err := SaveSwitch(home, client, "work", true, false); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(mustRead(t, saved)), "edited") {
				t.Fatal("array edit missing from saved config")
			}
			if _, err := SwitchRemove(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			assertTomlTree(base)
		})
	}
}

func TestEditAndSavePreserveJSONNumbers(t *testing.T) {
	for _, client := range []string{"gemini", "claude"} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, "."+client, "settings.json")
			saved := filepath.Join(switchConfigDir(home, client, "work"), "settings.json")
			const numbers = `"extra":9007199254740993,"more":[1.2000e+03,-0,1e+400]`
			model := `"work"`
			if client == "gemini" {
				model = `{"name":"work"}`
				mustWrite(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=fixture\n")
			}
			mustWrite(t, live, `{"model":`+model+","+numbers+"}")
			if _, err := AddSwitchField(home, client, "settings.json", "extra"); err != nil {
				t.Fatal(err)
			}
			if _, err := SwitchAdd(home, client, "work", "", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := ApplySwitch(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			name := "new"
			if _, err := ApplySwitchEdit(home, client, "work", SwitchEdit{Model: &name}); err != nil {
				t.Fatal(err)
			}
			for _, stage := range []string{"edit", "save"} {
				if stage == "save" {
					mustWrite(t, live, strings.Replace(string(mustRead(t, live)), `"new"`, `"again"`, 1))
					if _, err := SaveSwitch(home, client, "work", true, false); err != nil {
						t.Fatal(err)
					}
				}
				for _, path := range []string{live, saved} {
					if got := string(mustRead(t, path)); !strings.Contains(got, numbers) {
						t.Errorf("numbers changed during %s in %s: %s", stage, path, got)
					}
				}
			}
		})
	}
}

func TestOverlayJSONShapeConflicts(t *testing.T) {
	for _, tc := range []struct{ client, settings, key string }{
		{"gemini", `{"model":"previous","setting":true}`, "model"},
		{"gemini", `{"model":{},"setting":true}`, "model"},
		{"gemini", `{"security":{"auth":null}}`, "security.auth"},
		{"claude", `{"model":{"other":"base-value"},"env":null,"permissions":{"allow":["keep"]}}`, "model"},
		{"claude", `{"model":{}}`, "model"},
		{"claude", `{"env":null}`, "env"},
	} {
		t.Run(tc.client+"/"+tc.key, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, "."+tc.client, "settings.json")
			mustWrite(t, live, tc.settings)
			if _, err := SwitchCreate(home, tc.client, "work", "", "", "x", "fixture"); err != nil {
				t.Fatal(err)
			}
			_, err := ApplySwitch(home, tc.client, "work")
			if err == nil {
				if _, err := SwitchRemove(home, tc.client, "work"); err != nil {
					t.Fatal(err)
				}
				if got := string(mustRead(t, live)); got != tc.settings {
					t.Fatalf("lost the base on removal: %s", got)
				}
				return
			}
			requireRefusedUnchanged(t, err, map[string]string{live: tc.settings}, tc.key, nothingChanged)
			if _, err := os.Stat(filepath.Join(home, "."+tc.client, ".env")); !os.IsNotExist(err) {
				t.Errorf("wrote a sibling file: %v", err)
			}
		})
	}
}

func TestJSONLiteralAndNestedFieldsStaySeparate(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".claude", "settings.json")
	saved := filepath.Join(switchConfigDir(home, "claude", "work"), "settings.json")
	const original = `{"a.b":1,"a":{"b":2,"":3},"*":4,"x\".y":5}`
	mustWrite(t, live, original)
	if _, err := AddSwitchField(home, "claude", "settings.json", `"a.b"`); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchAdd(home, "claude", "work", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, live, `{"a.b":6,"a":{"b":7,"":8},"*":9,"x\".y":10}`)
	if _, config, base, err := SwitchDiffCounts(home, "claude", "work"); err != nil || config != 1 || base != 4 {
		t.Fatalf("diff counts = %d, %d, %v", config, base, err)
	}
	if _, err := SaveSwitch(home, "claude", "work", true, false); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(original, "1", "6", 1)
	assertSettingsTree(t, saved, want)
	if _, err := RestoreSwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	assertSettingsTree(t, live, want)
	if _, err := SwitchRemove(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	assertSettingsTree(t, live, original)
}

func TestEditJSONShapeConflictBeforePublication(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".gemini", "settings.json")
	mustWrite(t, live, `{"model":"base"}`)
	if _, err := SwitchCreate(home, "gemini", "work", "", "", "", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
		t.Fatal(err)
	}
	dir := switchConfigDir(home, "gemini", "work")
	before := liveSnapshot(t, live, filepath.Join(home, ".gemini", ".env"), filepath.Join(dir, ".env"), filepath.Join(dir, "settings.json"), filepath.Join(dir, switchMetaFile), filepath.Join(switchAppliedDir(home, "gemini"), stackStateFile))
	_, err := ApplySwitchEdit(home, "gemini", "work", SwitchEdit{Model: ptr("changed"), Description: ptr("change")})
	requireRefusedUnchanged(t, err, before, "model", nothingChanged)
}

func TestArrayTableKeepsNestedBlocksAndSiblings(t *testing.T) {
	const allowed = "[[model_options]]\nvalue = '''one\n[[not_a_table]]\ntwo'''\n[model_options.child]\nkeep = 1\n"
	const hooks = "[[hooks.run]]\ncommand = 'local-only'\n[hooks.run.options]\ndrop = 1\n"
	const more = "[[model_options]]\nvalue = 'next'\n"
	source := []byte(allowed + hooks + more)
	got, err := codexAccountOnly(source, nil)
	if err != nil || string(got) != allowed+more {
		t.Fatalf("filtered TOML = %q, %v", got, err)
	}
	fields := parseTomlDoc(source)
	if len(fields) != 2 || fields["model_options"] != strings.TrimSpace(allowed+more) {
		t.Fatalf("array grouping = %#v", fields)
	}
	if _, err := renderTomlDoc(nil, fields, nil); err != nil {
		t.Fatal(err)
	}
}

func TestArrayTableShapeConflictRefused(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".grok", "config.toml")
	auth := filepath.Join(home, ".grok", "auth.json")
	mustWrite(t, live, "mcp_servers = []\n")
	mustWrite(t, auth, `{"user_id":"one"}`)
	dir := switchConfigDir(home, "grok", "work")
	mustWrite(t, filepath.Join(dir, "config.toml"), "[[mcp_servers]]\nname = 'other'\n")
	mustWrite(t, filepath.Join(dir, "auth.json"), `{"user_id":"two"}`)
	before := liveSnapshot(t, live, auth)
	_, err := ApplySwitch(home, "grok", "work")
	requireRefusedUnchanged(t, err, before, "mcp_servers", nothingChanged)
}

func TestArrayTableRemovalWithRootInsertion(t *testing.T) {
	const base = "keep = 1\n\n[[hooks.run]]\ncommand = 'work'\n"
	got, err := renderTomlDoc([]byte(base), map[string]string{"model": "model = 'next'"}, []string{"hooks.run"})
	if err != nil || string(got) != "keep = 1\nmodel = 'next'\n" {
		t.Fatalf("TOML = %q, %v", got, err)
	}
}

func TestMigrateMissingConfigStopsBeforeAnotherRefresh(t *testing.T) {
	home := t.TempDir()
	for _, client := range []string{"codex", "claude"} {
		dir := filepath.Join(home, ".acm", "clients", client)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		makeTestSymlink(t, "1.0.0", filepath.Join(dir, "current"))
		if _, err := SwitchCreate(home, client, "work", "", "", "", "fixture"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, client, "work"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(switchConfigDir(home, "claude", "work"), filepath.Join(home, "aside")); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(switchConfigDir(home, "codex", "work"), "auth.json")
	live := filepath.Join(home, ".codex", "auth.json")
	mustWrite(t, live, string(jsonSetPath(mustRead(t, live), []string{"extra"}, "1")))
	before := liveSnapshot(t, saved, live, filepath.Join(switchAppliedDir(home, "codex"), stackStateFile))
	_, err := PlanMigrate(home)
	requireRefusedUnchanged(t, err, before, "acm config use claude")
}

func TestCredentialSubjectConflictBeatsFallback(t *testing.T) {
	left := []byte(`{"tokens":{"account_id":"team","id_token":{"chatgpt_user_id":"shared","sub":"one"}}}`)
	right := []byte(`{"tokens":{"account_id":"team","id_token":{"chatgpt_user_id":"shared","sub":"two"}}}`)
	if sameCredentialAccount("codex", left, right) {
		t.Fatal("a conflicting token subject qualified as a refresh")
	}
}

func TestJSONSaveCannotDeleteDisplacedObject(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".claude", "settings.json")
	saved := filepath.Join(switchConfigDir(home, "claude", "work"), "settings.json")
	mustWrite(t, saved, `{"model":"work"}`)
	if _, err := ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, live, `{"model":{"other":"keep"}}`)
	before := liveSnapshot(t, live, saved, filepath.Join(switchAppliedDir(home, "claude"), stackStateFile))
	_, err := SaveSwitch(home, "claude", "work", true, false)
	requireRefusedUnchanged(t, err, before, "model", nothingChanged)
}
