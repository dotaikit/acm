package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readTestStack(t *testing.T, path string) stackState {
	t.Helper()
	var state stackState
	if err := json.Unmarshal(mustRead(t, path), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestStackTOMLChangesOneTableKey(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".grok", "config.toml")
	saved := filepath.Join(home, ".acm", "configs", "grok", "a", "config.toml")
	base := "# base\n[models] # section\nfirst = \"keep\" # first\n# between\ndefault = \"base\"\nlast = [\n  \"also keep\",\n]\n"
	mustWrite(t, live, base)
	mustWrite(t, saved, "[models]\ndefault = \"saved\"\n")
	if _, err := ApplySwitch(home, "grok", "a"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(base, `"base"`, `"saved"`, 1)
	if got := string(mustRead(t, live)); got != want {
		t.Errorf("switch rendered %q, want %q", got, want)
	}
	mustWrite(t, live, strings.Replace(want, `"saved"`, `"edited"`, 1))
	if _, err := RestoreSwitch(home, "grok", "a"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, live)); got != want {
		t.Errorf("restore rendered %q, want %q", got, want)
	}
}

func TestStackRestoresCoveredKeysFromLegacyTOMLTable(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".grok", "config.toml")
	configs := filepath.Join(home, ".acm", "configs", "grok")
	const overlay = "[models]\ndefault = \"active\"\nprofile_only = true\n"
	mustWrite(t, live, overlay)
	mustWrite(t, filepath.Join(configs, "a", "config.toml"), overlay)
	mustWrite(t, filepath.Join(configs, "b", "config.toml"), "# no keys set\n")
	legacy := stackState{
		Name:    "a",
		Covered: map[string]string{accountKeyID("config.toml", "models"): "[models]\ndefault = \"base\"\nsibling = true"},
		Seen:    map[string]string{accountKeyID("config.toml", "models"): strings.TrimSpace(overlay)},
	}
	if err := saveStackState(home, "grok", legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "grok", "b"); err != nil {
		t.Fatal(err)
	}
	got := parseTomlDoc(mustRead(t, live))
	if len(got) != 2 || got["models.default"] != `default = "base"` || got["models.sibling"] != "sibling = true" {
		t.Fatalf("live keys = %v", got)
	}
}

func TestStackTOMLRetainsCommentsAndWhitespace(t *testing.T) {
	for _, base := range []string{"# keep this comment\n\n", " \n\t\n", ""} {
		t.Run(base, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".grok", "config.toml")
			configs := filepath.Join(home, ".acm", "configs", "grok")
			mustWrite(t, live, base)
			mustWrite(t, filepath.Join(configs, "a", "auth.json"), `{"token":"a"}`)
			mustWrite(t, filepath.Join(configs, "b", "config.toml"), "# saved comment\n")
			if got := parseAccountDoc("config.toml", []byte(base)); len(got) != 0 {
				t.Errorf("parsed keys = %v", got)
			}
			if _, err := ApplySwitch(home, "grok", "a"); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(live); string(got) != base || err != nil {
				t.Errorf("switch left config = %q, %v", got, err)
			}
			if _, err := ApplySwitch(home, "grok", "b"); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(live); string(got) != base || err != nil {
				t.Errorf("switch with comment-only draft left config = %q, %v", got, err)
			}
			mustWrite(t, live, base+"model = \"temporary\"\n")
			if _, err := RestoreSwitch(home, "grok", "b"); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(live); string(got) != base || (base != "" && err != nil) {
				t.Errorf("restore left config = %q, %v", got, err)
			}
		})
	}
}

func TestStackRemoveCurrentConfig(t *testing.T) {
	for _, scenario := range []string{"config edit", "base edit", "clean", "inactive", "write failure"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".codex")
			configs := filepath.Join(home, ".acm", "configs", "codex")
			base := "model = \"base\"\nsandbox_mode = \"read-only\"\n"
			mustWrite(t, filepath.Join(live, "auth.json"), "base-auth\n")
			mustWrite(t, filepath.Join(live, "config.toml"), base)
			mustWrite(t, filepath.Join(configs, "a", "auth.json"), "saved-auth\n")
			mustWrite(t, filepath.Join(configs, "a", "config.toml"), "model = \"saved\"\nmodel_provider = \"openai\"\n")
			mustWrite(t, filepath.Join(configs, "b", "config.toml"), "model = \"other\"\n")
			if _, err := ApplySwitch(home, "codex", "a"); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(live, "config.toml")
			stackPath := filepath.Join(switchAppliedDir(home, "codex"), "stack.json")
			activePath := filepath.Join(home, ".acm", "active.json")
			before := string(mustRead(t, configPath))
			name := "a"
			switch scenario {
			case "config edit":
				mustWrite(t, configPath, strings.Replace(before, `"saved"`, `"edited"`, 1))
			case "base edit", "inactive":
				mustWrite(t, configPath, strings.Replace(before, `"read-only"`, `"workspace-write"`, 1))
				if scenario == "inactive" {
					name = "b"
				}
			case "write failure":
				write := writeSwitchFile
				writeSwitchFile = func(path string, data []byte, mode os.FileMode) error {
					if path == configPath {
						return errors.New("injected config write failure")
					}
					return write(path, data, mode)
				}
				t.Cleanup(func() { writeSwitchFile = write })
			}
			before = string(mustRead(t, configPath))
			stack := string(mustRead(t, stackPath))
			active := string(mustRead(t, activePath))
			saved := string(mustRead(t, filepath.Join(configs, "a", "config.toml")))
			_, err := SwitchRemove(home, "codex", name)
			switch scenario {
			case "config edit", "base edit":
				var failure *SwitchFailure
				if !errors.As(err, &failure) || failure.Code != 1 || !strings.Contains(failure.Text, "Save or restore") {
					t.Fatalf("remove error = %v", err)
				}
			case "write failure":
				if err == nil || !strings.Contains(err.Error(), "injected config write failure") {
					t.Fatalf("remove error = %v", err)
				}
			case "clean":
				if err != nil {
					t.Fatal(err)
				}
				if got := string(mustRead(t, configPath)); got != base {
					t.Fatalf("live config = %q, want %q", got, base)
				}
				if got := string(mustRead(t, filepath.Join(live, "auth.json"))); got != "base-auth\n" {
					t.Fatalf("live auth = %q", got)
				}
				for _, path := range []string{stackPath, filepath.Join(configs, "a"),
					filepath.Join(filepath.Dir(stackPath), switchBaselineName),
					filepath.Join(filepath.Dir(stackPath), "journal.json")} {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("stat %s = %v", path, err)
					}
				}
				if got := readActiveName(home, "codex"); got != "" {
					t.Fatalf("active name = %q", got)
				}
				return
			case "inactive":
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(configs, "b")); !os.IsNotExist(err) {
					t.Fatalf("inactive config stat = %v", err)
				}
			}
			for path, want := range map[string]string{configPath: before, stackPath: stack, activePath: active,
				filepath.Join(live, "auth.json"): "saved-auth\n", filepath.Join(configs, "a", "config.toml"): saved} {
				if got := string(mustRead(t, path)); got != want {
					t.Errorf("%s = %q, want %q", path, got, want)
				}
			}
		})
	}
}

func TestStackRetriesInterruptedCurrentRemoval(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	auth := filepath.Join(live, "auth.json")
	toml := filepath.Join(live, "config.toml")
	saved := switchConfigDir(home, "codex", "a")
	mustWrite(t, auth, "base-auth\n")
	mustWrite(t, toml, "model = \"base\"\n")
	mustWrite(t, filepath.Join(saved, "auth.json"), "saved-auth\n")
	mustWrite(t, filepath.Join(saved, "config.toml"), "model = \"saved\"\n")
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	journal := stackJournal{
		Remove: "a",
		Preimage: map[string]string{
			auth: stackBytesHash([]byte("saved-auth\n")),
			toml: stackBytesHash([]byte("model = \"saved\"\n")),
		},
		Files: map[string]string{auth: "base-auth\n", toml: "model = \"base\"\n"},
	}
	if err := writeStackJournal(home, "codex", journal); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, auth, "base-auth\n")
	if _, err := SwitchRemove(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, toml)); got != "model = \"base\"\n" {
		t.Fatalf("live config = %q", got)
	}
	for _, path := range []string{saved, stagedStackConfig(saved),
		filepath.Join(switchAppliedDir(home, "codex"), stackStateFile),
		filepath.Join(switchAppliedDir(home, "codex"), "journal.json")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat %s = %v", path, err)
		}
	}
	if name := readActiveName(home, "codex"); name != "" {
		t.Fatalf("active name = %q", name)
	}
}

func TestStackSwitchRefreshPreservesExtraDraftAuthKeys(t *testing.T) {
	home := t.TempDir()
	configs := filepath.Join(home, ".acm", "configs", "codex")
	for _, name := range []string{"a", "b"} {
		mustWrite(t, filepath.Join(configs, name, "config.toml"), "model = \""+name+"\"\n")
		mustWrite(t, filepath.Join(configs, name, "auth.json"), `{"tokens":{"account_id":"account","refresh_token":"live"}}`)
	}
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	draft := filepath.Join(configs, "a", "auth.json")
	const before = `{"tokens":{"account_id":"account","refresh_token":"draft","id_token":"draft-only"}}`
	mustWrite(t, draft, before)
	if _, err := ApplySwitch(home, "codex", "b"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, draft)); got != before {
		t.Fatalf("automatic credential writeback replaced the draft: %q", got)
	}
}

func TestStackSwitchOverlaysSetFieldsAndRestoresBase(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"base\"\nsandbox_mode = \"read-only\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "base-auth\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "auth.json"), "auth-a\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "config.toml"), "model = \"b\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "auth.json"), "auth-a\n")

	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	live := string(mustRead(t, filepath.Join(home, ".codex", "config.toml")))
	if !strings.Contains(live, "model = \"a\"") || !strings.Contains(live, "sandbox_mode = \"read-only\"") {
		t.Fatalf("overlay = %q", live)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"used\"\nsandbox_mode = \"workspace-write\"\n")
	status, err := SwitchStatusLine(home, "codex")
	if err != nil || status != "current config: a (current config changed, base changed)" {
		t.Fatalf("status = %q %v", status, err)
	}
	if _, err := SaveSwitch(home, "codex", "a", true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "b"); err != nil {
		t.Fatal(err)
	}
	live = string(mustRead(t, filepath.Join(home, ".codex", "config.toml")))
	if !strings.Contains(live, "model = \"b\"") || !strings.Contains(live, "sandbox_mode = \"workspace-write\"") {
		t.Fatalf("next = %q", live)
	}
	saved := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "a", "config.toml")))
	if !strings.Contains(saved, "model = \"used\"") || strings.Contains(saved, "sandbox_mode") {
		t.Fatalf("saved config = %q", saved)
	}
}

func TestStackJSONKeepsUntouchedBytes(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".claude", "settings.json")
	configs := filepath.Join(home, ".acm", "configs", "claude")
	const base = "{ \"model\": \"opus\", \"theme\": \"dark\",\n" +
		"  \"hooks\": {\"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"a && b > /tmp/x\"}]}]},\n" +
		"  \"env\": {\"ANTHROPIC_BASE_URL\": \"https://base.example\", \"BIG\": 12345678901234567890},\n" +
		"  \"alwaysThinkingEnabled\": true }\n"
	mustWrite(t, live, base)
	mustWrite(t, filepath.Join(configs, "a", "settings.json"), `{"model":"ma","env":{"ANTHROPIC_BASE_URL":"https://a.example","ANTHROPIC_AUTH_TOKEN":"k1&<>"}}`)
	mustWrite(t, filepath.Join(configs, "b", "settings.json"), `{"model":"mb"}`)
	if _, err := ApplySwitch(home, "claude", "a"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(strings.Replace(base, `"opus"`, `"ma"`, 1), `"https://base.example", "BIG": 12345678901234567890}`,
		`"https://a.example", "BIG": 12345678901234567890, "ANTHROPIC_AUTH_TOKEN": "k1&<>"}`, 1)
	if got := string(mustRead(t, live)); got != want {
		t.Fatalf("switch a rendered\n%s\nwant\n%s", got, want)
	}
	if _, err := ApplySwitch(home, "claude", "b"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustRead(t, live)), strings.Replace(base, `"opus"`, `"mb"`, 1); got != want {
		t.Fatalf("switch b rendered\n%s\nwant\n%s", got, want)
	}
	if _, err := SwitchRemove(home, "claude", "b"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, live)); got != base {
		t.Fatalf("remove rendered\n%s\nwant\n%s", got, base)
	}
}

func TestRenderJSONDocEditsInPlace(t *testing.T) {
	const live = "{\n    \"z\": 1,\n    \"env\": {\n        \"KEEP\": \"x\",\n        \"DROP\": \"y\"\n    },\n    \"a\": 1.50\n}\n"
	got := string(renderJSONDoc([]byte(live), map[string]string{"z": "2", "env.NEW": `"n"`, "ui.theme": `"dark"`}, []string{"a"}))
	want := "{\n    \"z\": 2,\n    \"env\": {\n        \"KEEP\": \"x\",\n        \"DROP\": \"y\",\n        \"NEW\": \"n\"\n    },\n    \"ui\": {\n        \"theme\": \"dark\"\n    }\n}\n"
	if got != want {
		t.Fatalf("render =\n%s\nwant\n%s", got, want)
	}
	got = string(renderJSONDoc([]byte(want), nil, []string{"env.KEEP", "env.DROP", "env.NEW", "ui.theme"}))
	if want := "{\n    \"z\": 2\n}\n"; got != want {
		t.Fatalf("delete =\n%s\nwant\n%s", got, want)
	}
	if got := renderJSONDoc([]byte("{\"z\": 2}"), nil, []string{"z"}); got != nil {
		t.Fatalf("empty document = %q", got)
	}
	if got := string(renderJSONDoc(nil, map[string]string{"b": `"x"`, "a.c": `[1,{"k":"v"}]`}, nil)); got != "{\n  \"a\": {\n    \"c\": [\n      1,\n      {\n        \"k\": \"v\"\n      }\n    ]\n  },\n  \"b\": \"x\"\n}\n" {
		t.Fatalf("new document =\n%s", got)
	}
	if got := parseJSONDoc([]byte(`{"n": 12345678901234567890}`))["n"]; got != "12345678901234567890" {
		t.Fatalf("parsed number = %s", got)
	}
}

// crashMidSwitch switches to target and then puts the record back as it was
// before, with the journal stackPush writes: the files are written, the
// record is not.
func crashMidSwitch(t *testing.T, home, client, target string) {
	t.Helper()
	spec, _ := switchSpec(client)
	keep := map[string]string{}
	for _, path := range stackRemovalMetadata(home, client) {
		keep[path] = string(mustRead(t, path))
	}
	var paths []string
	for _, file := range spec.files {
		paths = append(paths, filepath.Join(home, spec.liveDir, file))
	}
	before := map[string]string{}
	for _, path := range paths {
		data, err := readAccountFile(path, false)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = string(data)
	}
	if _, err := ApplySwitch(home, client, target); err != nil {
		t.Fatal(err)
	}
	next, err := loadStackState(home, client)
	if err != nil {
		t.Fatal(err)
	}
	next.Seen = map[string]string{}
	journal := stackJournal{Preimage: map[string]string{}, Next: next, Files: map[string]string{}, Before: before}
	for _, path := range paths {
		after, err := readAccountFile(path, false)
		if err != nil {
			t.Fatal(err)
		}
		journal.Preimage[path] = stackBytesHash([]byte(before[path]))
		if string(after) != before[path] {
			journal.Files[path] = string(after)
		}
	}
	for path, data := range keep {
		mustWrite(t, path, data)
	}
	if err := writeStackJournal(home, client, journal); err != nil {
		t.Fatal(err)
	}
}

const claudeTestBase = "{\n  \"model\": \"opus\",\n  \"theme\": \"dark\"\n}\n"

func claudeStackAB(t *testing.T) (home, live, draftA string) {
	t.Helper()
	home = t.TempDir()
	live = filepath.Join(home, ".claude", "settings.json")
	configs := filepath.Join(home, ".acm", "configs", "claude")
	mustWrite(t, live, claudeTestBase)
	draftA = filepath.Join(configs, "a", "settings.json")
	mustWrite(t, draftA, `{"model":"ma","env":{"ANTHROPIC_BASE_URL":"https://a.example","ANTHROPIC_AUTH_TOKEN":"k1"}}`)
	mustWrite(t, filepath.Join(configs, "b", "settings.json"), `{"model":"mb","env":{"ANTHROPIC_BASE_URL":"https://b.example","ANTHROPIC_AUTH_TOKEN":"k2"}}`)
	if _, err := ApplySwitch(home, "claude", "a"); err != nil {
		t.Fatal(err)
	}
	return home, live, draftA
}

func TestStackInterruptedSwitchToRemovedConfig(t *testing.T) {
	t.Run("remove target", func(t *testing.T) {
		home, live, _ := claudeStackAB(t)
		crashMidSwitch(t, home, "claude", "b")
		if _, err := SwitchRemove(home, "claude", "b"); err != nil {
			t.Fatal(err)
		}
		if got := string(mustRead(t, live)); got != claudeTestBase {
			t.Fatalf("live = %s", got)
		}
		if _, err := os.Stat(filepath.Join(switchAppliedDir(home, "claude"), stackStateFile)); !os.IsNotExist(err) {
			t.Fatalf("stack left after removing the current config: %v", err)
		}
	})
	t.Run("target deleted by hand", func(t *testing.T) {
		home, live, _ := claudeStackAB(t)
		before := string(mustRead(t, live))
		crashMidSwitch(t, home, "claude", "b")
		if err := os.RemoveAll(switchConfigDir(home, "claude", "b")); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "claude", "a"); err == nil || err.Error() != unfinishedSwitch("claude").Error() {
			t.Fatalf("switch = %v", err)
		}
		if got := stackCurrentName(home, "claude"); got != "a" {
			t.Fatalf("record names %q", got)
		}
		if _, err := RestoreSwitch(home, "claude", ""); err != nil {
			t.Fatal(err)
		}
		if got := string(mustRead(t, live)); got != before {
			t.Fatalf("live = %s", got)
		}
	})
}

func TestStackSwitchChecksEditsWhenCurrentConfigDeleted(t *testing.T) {
	home, live, _ := claudeStackAB(t)
	edited := strings.Replace(string(mustRead(t, live)), `"ma"`, `"mx"`, 1)
	mustWrite(t, live, edited)
	if err := os.RemoveAll(switchConfigDir(home, "claude", "a")); err != nil {
		t.Fatal(err)
	}
	_, err := ApplySwitch(home, "claude", "b")
	if err == nil || !strings.Contains(err.Error(), "is gone") || !strings.Contains(err.Error(), "acm switch restore claude") {
		t.Fatalf("switch = %v", err)
	}
	if got := string(mustRead(t, live)); got != edited {
		t.Fatalf("live overwritten: %s", got)
	}
	if _, err := RestoreSwitch(home, "claude", ""); err != nil {
		t.Fatal(err)
	}
	if got := parseJSONDoc(mustRead(t, live))["model"]; got != `"ma"` {
		t.Fatalf("model after restore = %s", got)
	}
	if _, err := ApplySwitch(home, "claude", "b"); err != nil {
		t.Fatal(err)
	}
	if got := parseJSONDoc(mustRead(t, live))["model"]; got != `"mb"` {
		t.Fatalf("model after switch = %s", got)
	}
}

func TestStackRestoreBacksUpLive(t *testing.T) {
	home, live, _ := claudeStackAB(t)
	edited := strings.Replace(string(mustRead(t, live)), `"ma"`, `"mx"`, 1)
	mustWrite(t, live, edited)
	text, err := RestoreSwitch(home, "claude", "a")
	if err != nil || !strings.HasPrefix(text, "backed up: ") {
		t.Fatalf("restore = %q %v", text, err)
	}
	dir := strings.TrimPrefix(strings.SplitN(text, "\n", 2)[0], "backed up: ")
	if got := string(mustRead(t, filepath.Join(dir, "settings.json"))); got != edited {
		t.Fatalf("backup = %s", got)
	}
}

func testJWT(claims string) string {
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".sig"
}

func TestStackAbsorbsSameAccountCredentialRefresh(t *testing.T) {
	t.Run("codex", func(t *testing.T) {
		home := t.TempDir()
		live := filepath.Join(home, ".codex")
		configs := filepath.Join(home, ".acm", "configs", "codex")
		mustWrite(t, filepath.Join(live, "config.toml"), "model = \"base\"\nsandbox_mode = \"read-only\"\n")
		mustWrite(t, filepath.Join(live, "auth.json"), `{"OPENAI_API_KEY":"base"}`)
		// A ChatGPT login is one account when the workspace and the user match.
		user := testJWT(`{"sub":"u1"}`)
		mustWrite(t, filepath.Join(configs, "chat", "auth.json"), `{"tokens":{"id_token":"`+user+`","account_id":"acc1","refresh_token":"RT1"}}`)
		mustWrite(t, filepath.Join(configs, "chat", "config.toml"), "model_provider = \"openai\"\n")
		mustWrite(t, filepath.Join(configs, "api", "auth.json"), `{"OPENAI_API_KEY":"sk-xyz"}`)
		mustWrite(t, filepath.Join(configs, "api", "config.toml"), "model = \"gpt-x\"\n")
		if _, err := ApplySwitch(home, "codex", "chat"); err != nil {
			t.Fatal(err)
		}
		refreshed := `{"tokens":{"id_token":"` + user + `","account_id":"acc1","refresh_token":"RT2"}}`
		mustWrite(t, filepath.Join(live, "auth.json"), refreshed)
		if status, err := SwitchStatusLine(home, "codex"); err != nil || status != "current config: chat" {
			t.Fatalf("status = %q %v", status, err)
		}
		if got := string(mustRead(t, filepath.Join(configs, "chat", "auth.json"))); got != refreshed {
			t.Fatalf("draft = %s", got)
		}
		// A base edit still asks; discarding it keeps the refreshed token.
		toml := filepath.Join(live, "config.toml")
		mustWrite(t, toml, strings.Replace(string(mustRead(t, toml)), "read-only", "workspace-write", 1))
		mustWrite(t, filepath.Join(live, "auth.json"), strings.Replace(refreshed, "RT2", "RT3", 1))
		if _, err := ApplySwitch(home, "codex", "api"); err == nil {
			t.Fatal("switch with a base edit did not ask")
		} else if prompt, ok := IsSwitchPrompt(err); !ok || prompt.Kind != "review" {
			t.Fatalf("switch = %v", err)
		}
		if _, err := RestoreSwitch(home, "codex", "chat"); err != nil {
			t.Fatal(err)
		}
		rt3 := strings.Replace(refreshed, "RT2", "RT3", 1)
		if got := string(mustRead(t, filepath.Join(live, "auth.json"))); got != rt3 {
			t.Fatalf("restore put back %s", got)
		}
		if _, err := ApplySwitch(home, "codex", "api"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "codex", "chat"); err != nil {
			t.Fatal(err)
		}
		if got := string(mustRead(t, filepath.Join(live, "auth.json"))); got != rt3 {
			t.Fatalf("switch back wrote %s", got)
		}
		// Another account is an unsaved edit and the draft keeps its account.
		mustWrite(t, filepath.Join(live, "auth.json"), `{"tokens":{"account_id":"acc2","refresh_token":"X"}}`)
		if status, err := SwitchStatusLine(home, "codex"); err != nil || status != "current config: chat (current config changed)" {
			t.Fatalf("other account status = %q %v", status, err)
		}
		if got := string(mustRead(t, filepath.Join(configs, "chat", "auth.json"))); got != rt3 {
			t.Fatalf("draft took another account: %s", got)
		}
	})
	t.Run("gemini", func(t *testing.T) {
		home := t.TempDir()
		live := filepath.Join(home, ".gemini", "oauth_creds.json")
		config := filepath.Join(home, ".acm", "configs", "gemini", "g")
		saved := `{"access_token":"A1","refresh_token":"R1","id_token":"` + testJWT(`{"sub":"u1"}`) + `"}`
		mustWrite(t, filepath.Join(config, "settings.json"), `{"security":{"auth":{"selectedType":"oauth-personal"}}}`)
		mustWrite(t, filepath.Join(config, "oauth_creds.json"), saved)
		if _, err := ApplySwitch(home, "gemini", "g"); err != nil {
			t.Fatal(err)
		}
		refreshed := `{"access_token":"A2","refresh_token":"R1","id_token":"` + testJWT(`{"sub":"u1","iat":2}`) + `"}`
		mustWrite(t, live, refreshed)
		if status, err := SwitchStatusLine(home, "gemini"); err != nil || status != "current config: g" {
			t.Fatalf("status = %q %v", status, err)
		}
		if got := string(mustRead(t, filepath.Join(config, "oauth_creds.json"))); got != refreshed {
			t.Fatalf("draft = %s", got)
		}
		mustWrite(t, live, `{"access_token":"B","id_token":"`+testJWT(`{"sub":"u2"}`)+`"}`)
		if status, err := SwitchStatusLine(home, "gemini"); err != nil || status != "current config: g (current config changed)" {
			t.Fatalf("other account status = %q %v", status, err)
		}
	})
}

func ptr(text string) *string { return &text }

func TestRenderTomlDocDropsEmptiedTable(t *testing.T) {
	cases := []struct {
		name, in, want string
		deletes        []string
	}{
		{"table and its comments", "a = 1\n\n# about x\n[x]\n# inside\nk = 1\n\n# about y\n[y]\nv = 2\n", "a = 1\n\n# about y\n[y]\nv = 2\n", []string{"x.k"}},
		{"keeps table with other keys", "[x]\nk = 1\nj = 2\n", "[x]\nj = 2\n", []string{"x.k"}},
		{"keeps table with subtable", "[x]\nk = 1\n[x.sub]\nj = 2\n", "[x]\n[x.sub]\nj = 2\n", []string{"x.k"}},
		{"parent emptied with child", "[x]\nk = 1\n[x.sub]\nj = 2\n", "", []string{"x.k", "x.sub.j"}},
		{"keeps untouched empty table", "[x]\n[y]\nk = 1\n", "[x]\n", []string{"y.k"}},
		{"keeps file comment", "# file\n[x]\nk = 1\n", "# file\n", []string{"x.k"}},
		{"keeps comments that continue the previous section", "[projects.\"/data/x\"]\ntrust_level = \"trusted\"\n# trailing note: keep me\n# second line\n[model_providers.proxy]\nname = \"proxy\"\n", "[projects.\"/data/x\"]\ntrust_level = \"trusted\"\n# trailing note: keep me\n# second line\n", []string{"model_providers.proxy.name"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, err := renderTomlDoc([]byte(c.in), nil, c.deletes); err != nil || string(got) != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// legacySwitched leaves the client as a version before stack.json did: the
// live files are the config's files and only active.json names it.
func legacySwitched(t *testing.T, home, client, name string, live map[string]string) {
	t.Helper()
	spec, _ := switchSpec(client)
	for file, data := range live {
		mustWrite(t, filepath.Join(home, spec.liveDir, file), data)
	}
	mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"`+client+`":"`+name+`"}`)
}

func TestOverviewIsolatesOneClient(t *testing.T) {
	home := t.TempDir()
	for _, id := range []string{"codex", "claude"} {
		link := filepath.Join(home, ".acm", "clients", id, "current")
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("1.0.0", link); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"), "{\"model\":\"opus\"}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"opus\"}\n")
	mustWrite(t, filepath.Join(switchAppliedDir(home, "codex"), "journal.json"), "{not json\n")
	overview, err := SwitchOverview(home)
	if err != nil {
		t.Fatalf("overview error = %v", err)
	}
	if !strings.Contains(overview, "claude\t") || !strings.Contains(overview, "codex\t") {
		t.Fatalf("overview = %q", overview)
	}
	for _, line := range strings.Split(overview, "\n") {
		if strings.HasPrefix(line, "codex\t") && !strings.Contains(line, "error:") {
			t.Fatalf("codex line = %q", line)
		}
	}
}

// requireRefusedUnchanged checks that a TOML shape conflict stopped the
// command with a message naming the key, and left every file as it was.
func requireRefusedUnchanged(t *testing.T, err error, files map[string]string, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected the write to be refused")
	}
	for _, text := range want {
		if !strings.Contains(err.Error(), text) {
			t.Fatalf("error does not mention %q:\n%v", text, err)
		}
	}
	for path, data := range files {
		if got := string(mustRead(t, path)); got != data {
			t.Fatalf("%s changed:\n%s\nwant\n%s", path, got, data)
		}
	}
}

func liveSnapshot(t *testing.T, paths ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, path := range paths {
		files[path] = string(mustRead(t, path))
	}
	return files
}

func TestInlineTableInsideSectionIsRefused(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	const base = "model = \"gpt-5\"\n\n[model_providers]\nmine = { name = \"mine\", base_url = \"http://mine/v1\" }\nother = { name = \"other\", base_url = \"http://other/v1\" }\n"
	mustWrite(t, filepath.Join(live, "config.toml"), base)
	mustWrite(t, filepath.Join(live, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-a\"}\n")
	if _, err := SwitchAdd(home, "codex", "base", "", ""); err != nil {
		t.Fatal(err)
	}
	from := filepath.Join(t.TempDir(), "wire")
	mustWrite(t, filepath.Join(from, "config.toml"), "model = \"gpt-5\"\n\n[model_providers.mine]\nwire_api = \"chat\"\n")
	mustWrite(t, filepath.Join(from, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-a\"}\n")
	if _, err := SwitchAdd(home, "codex", "wire", "", from); err != nil {
		t.Fatal(err)
	}
	files := liveSnapshot(t, filepath.Join(live, "config.toml"), filepath.Join(live, "auth.json"))
	_, err := ApplySwitch(home, "codex", "wire")
	requireRefusedUnchanged(t, err, files, "model_providers.mine", "inline table", "[model_providers.mine]")
}

// Audit3 Blocking 2: an inline value must not replace the user's own
// [model_providers.corp] table.
func TestInlineWriteDoesNotDropUserTable(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	toml := filepath.Join(live, "config.toml")
	mustWrite(t, toml, "model = \"gpt-5\"\nmodel_provider = \"mine\"\nmodel_providers = { mine = { name = \"mine\", base_url = \"http://mine/v1\" } }\n")
	mustWrite(t, filepath.Join(live, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-a\"}\n")
	if _, err := SwitchAdd(home, "codex", "inl", "", ""); err != nil {
		t.Fatal(err)
	}
	// The user's own base, written after the import.
	mustWrite(t, toml, "model = \"o3\"\nmodel_provider = \"corp\"\napproval_policy = \"never\"\n\n[model_providers.corp]\nname = \"corp\"\nbase_url = \"http://corp/v1\"\nenv_key = \"CORP_KEY\"\n")
	files := liveSnapshot(t, toml, filepath.Join(live, "auth.json"))
	_, err := ApplySwitch(home, "codex", "inl")
	requireRefusedUnchanged(t, err, files, "model_providers", "[model_providers.corp]")
	_, _ = SwitchRemove(home, "codex", "inl")
	if got := string(mustRead(t, toml)); !strings.Contains(got, "[model_providers.corp]") || !strings.Contains(got, "CORP_KEY") {
		t.Fatalf("user table lost:\n%s", got)
	}
}

func TestGrokTableShapeConflictIsRefused(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".grok")
	mustWrite(t, filepath.Join(live, "config.toml"), "[models.default]\nname = \"old\"\n")
	mustWrite(t, filepath.Join(live, "auth.json"), "{\"token\":\"t\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "a", "config.toml"), "[models]\ndefault = \"grok-x\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "a", "auth.json"), "{\"token\":\"t\"}\n")
	files := liveSnapshot(t, filepath.Join(live, "config.toml"), filepath.Join(live, "auth.json"))
	_, err := ApplySwitch(home, "grok", "a")
	requireRefusedUnchanged(t, err, files, "models.default", "[models.default]")
}

// Grok tracks every key, so a whole inline table and a [table] of the same
// name replace each other when the old one is deleted in the same switch.
func TestGrokSwapsInlineAndTableWhenReplaced(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".grok")
	const base = "# grok\n[ui]\ntheme = \"dark\"\n"
	mustWrite(t, filepath.Join(live, "config.toml"), base)
	mustWrite(t, filepath.Join(live, "auth.json"), "{\"token\":\"t\"}\n")
	if _, err := SwitchAdd(home, "grok", "base", "", ""); err != nil {
		t.Fatal(err)
	}
	configs := filepath.Join(home, ".acm", "configs", "grok")
	mustWrite(t, filepath.Join(configs, "inl", "config.toml"), "endpoints = { models_base_url = \"https://a/v1\" }\n")
	mustWrite(t, filepath.Join(configs, "inl", "auth.json"), "{\"token\":\"t\"}\n")
	mustWrite(t, filepath.Join(configs, "tbl", "config.toml"), "[endpoints]\nmodels_base_url = \"https://b/v1\"\n")
	mustWrite(t, filepath.Join(configs, "tbl", "auth.json"), "{\"token\":\"t\"}\n")
	for _, name := range []string{"inl", "tbl", "inl", "base"} {
		if _, err := ApplySwitch(home, "grok", name); err != nil {
			t.Fatalf("switch %s: %v", name, err)
		}
		got := mustRead(t, filepath.Join(live, "config.toml"))
		if _, err := decodeTomlTree(got); err != nil {
			t.Fatalf("after %s: %v\n%s", name, err, got)
		}
	}
	if got := string(mustRead(t, filepath.Join(live, "config.toml"))); got != base {
		t.Fatalf("config.toml =\n%s\nwant\n%s", got, base)
	}
}

// Audit3 Blocking 3: the user's comment block at the end of the file, set
// off by a blank line, stays when acm's appended table is dropped.
func plantRemovalJournal(t *testing.T, home, name string) string {
	t.Helper()
	dir := switchConfigDir(home, "codex", name)
	journal := stackJournal{Remove: name, Preimage: map[string]string{}, Files: map[string]string{}}
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(switchAppliedDir(home, "codex"), "journal.json"), string(data)+"\n")
	return dir
}

func TestRemovalJournalKeepsConfigAfterRecordCleared(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	mustWrite(t, filepath.Join(live, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n")
	mustWrite(t, filepath.Join(live, "config.toml"), "model = \"old\"\n")
	dir := plantRemovalJournal(t, home, "k")
	mustWrite(t, filepath.Join(dir, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-NEW\"}\n")
	mustWrite(t, filepath.Join(dir, "config.toml"), "model = \"m\"\n")
	if _, err := SwitchStatusLine(home, "codex"); err != nil {
		t.Fatal(err)
	}
	if saved := string(mustRead(t, filepath.Join(dir, "auth.json"))); !strings.Contains(saved, "sk-NEW") {
		t.Fatalf("config created after the record was cleared was deleted: %s", saved)
	}
}

func TestRemoveAdoptedCurrentKeepsLiveAccount(t *testing.T) {
	home := t.TempDir()
	const auth = "{\"OPENAI_API_KEY\":\"sk-proxy\"}\n"
	const config = "model = \"gpt-5.1\"\nmodel_provider = \"proxy\"\n"
	configs := filepath.Join(home, ".acm", "configs", "codex")
	mustWrite(t, filepath.Join(configs, "proxy", "auth.json"), auth)
	mustWrite(t, filepath.Join(configs, "proxy", "config.toml"), config)
	mustWrite(t, filepath.Join(configs, "base", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-base\"}\n")
	mustWrite(t, filepath.Join(configs, "base", "config.toml"), "model = \"gpt-5\"\n")
	legacySwitched(t, home, "codex", "proxy", map[string]string{
		"auth.json":   auth,
		"config.toml": config,
	})
	if _, err := SwitchRemove(home, "codex", "proxy"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(configs, "proxy")); !os.IsNotExist(err) {
		t.Fatalf("proxy config dir = %v", err)
	}
	if got := string(mustRead(t, filepath.Join(home, ".codex", "auth.json"))); got != auth {
		t.Fatalf("auth.json = %q", got)
	}
	if got := string(mustRead(t, filepath.Join(home, ".codex", "config.toml"))); got != config {
		t.Fatalf("config.toml =\n%s", got)
	}
	status, err := SwitchStatusLine(home, "codex")
	if err != nil || !strings.Contains(status, "base changed") {
		t.Fatalf("status = %q, %v", status, err)
	}
}

func TestCodexImportKeepsOpenAIBaseURLAndSwitchClearsIt(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	const relayAuth = "{\"OPENAI_API_KEY\":\"sk-relay\"}\n"
	const relayConfig = "model = \"gpt-5\"\nopenai_base_url = \"https://relay.example/v1\"\n"
	mustWrite(t, filepath.Join(live, "auth.json"), relayAuth)
	mustWrite(t, filepath.Join(live, "config.toml"), relayConfig)
	if _, err := SwitchAdd(home, "codex", "relay", "", ""); err != nil {
		t.Fatal(err)
	}
	saved := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "relay", "config.toml")))
	if !strings.Contains(saved, "openai_base_url = \"https://relay.example/v1\"") || !strings.Contains(saved, "model = \"gpt-5\"") {
		t.Fatalf("import dropped the endpoint:\n%s", saved)
	}
	chat := t.TempDir()
	mustWrite(t, filepath.Join(chat, "auth.json"), "{\"auth_mode\":\"chatgpt\",\"tokens\":{\"id_token\":\"x\"}}\n")
	mustWrite(t, filepath.Join(chat, "config.toml"), "model = \"gpt-5.2\"\n")
	if _, err := SwitchAdd(home, "codex", "chat", "", chat); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "chat"); err != nil {
		t.Fatal(err)
	}
	got := string(mustRead(t, filepath.Join(live, "config.toml")))
	if strings.Contains(got, "openai_base_url") || strings.Contains(got, "relay.example") {
		t.Fatalf("endpoint stayed on the live file:\n%s", got)
	}
	if !strings.Contains(got, "model = \"gpt-5.2\"") {
		t.Fatalf("model not applied:\n%s", got)
	}
	if auth := string(mustRead(t, filepath.Join(live, "auth.json"))); !strings.Contains(auth, "chatgpt") {
		t.Fatalf("auth.json = %s", auth)
	}
}

func TestCodexAccountFieldsAreListed(t *testing.T) {
	for _, key := range []string{"model", "model_provider", "model_providers.apikey.base_url", "model_providers.apikey.name", "model_providers.apikey.wire_api", "model_providers.apikey.requires_openai_auth", "model_reasoning_effort", "model_reasoning_summary", "model_verbosity", "model_context_window", "review_model", "preferred_auth_method", "forced_login_method", "forced_chatgpt_workspace_id", "chatgpt_base_url", "disable_response_storage", "openai_base_url"} {
		if !stackListedKey("codex", "config.toml", key, nil) {
			t.Errorf("%s is not an account field", key)
		}
	}
	for _, key := range []string{"mcp_servers.x.command", "features.web_search_request", "profiles.p.model", "profile", "hooks.x", "approval_policy", "sandbox_mode", "sandbox_workspace_write.network_access", `projects."/w".trust_level`, "tui.theme", "notice.hide", "shell_environment_policy.inherit", "history.persistence", "sqlite_home"} {
		if stackListedKey("codex", "config.toml", key, nil) {
			t.Errorf("%s is an account field", key)
		}
	}
}

func TestCodexSwitchLeavesFrameworkTablesLive(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	toml := filepath.Join(live, "config.toml")
	const base = "model = \"gpt-5\"\n\n[features]\nweb_search_request = true\n\n[mcp_servers.base]\ncommand = \"base\"\n\n[profiles.fast]\nmodel = \"gpt-5-mini\"\n"
	mustWrite(t, toml, base)
	mustWrite(t, filepath.Join(live, "auth.json"), `{"OPENAI_API_KEY":"sk-base"}`)
	// "add" saves only the account fields.
	if _, err := SwitchAdd(home, "codex", "mine", "", ""); err != nil {
		t.Fatal(err)
	}
	saved := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "mine", "config.toml")))
	if saved != "model = \"gpt-5\"\n" {
		t.Fatalf("saved config.toml = %q", saved)
	}
	// A config saved by an older version with whole tables: those tables are
	// ignored on switch.
	old := filepath.Join(home, ".acm", "configs", "codex", "old")
	mustWrite(t, filepath.Join(old, "auth.json"), `{"OPENAI_API_KEY":"sk-old"}`)
	mustWrite(t, filepath.Join(old, "config.toml"), "model = \"gpt-old\"\n\n[features]\nweb_search_request = false\n\n[mcp_servers.old]\ncommand = \"old\"\n")
	if _, err := ApplySwitch(home, "codex", "old"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, toml)); got != strings.Replace(base, "gpt-5\"", "gpt-old\"", 1) {
		t.Fatalf("config.toml = %s", got)
	}
	if _, err := ApplySwitch(home, "codex", "mine"); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, toml)); got != base {
		t.Fatalf("config.toml = %s", got)
	}
}

// adoptLegacyModel is the pre.6 shape: a saved config, a drifted live file,
// active.json, and no stack.json.
func adoptLegacyModel(t *testing.T, home, client, name, other string, saved, live map[string]string) {
	t.Helper()
	spec, _ := switchSpec(client)
	for file, data := range saved {
		mustWrite(t, filepath.Join(home, ".acm", "configs", client, name, file), data)
	}
	for file, data := range live {
		mustWrite(t, filepath.Join(home, spec.liveDir, file), data)
	}
	if other != "" {
		for file, data := range saved {
			mustWrite(t, filepath.Join(home, ".acm", "configs", client, other, file), data)
		}
	}
	mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"`+client+`":"`+name+`"}`)
}

func requireConfigDrift(t *testing.T, text string, fragments ...string) {
	t.Helper()
	if !strings.Contains(text, "current config changes:") || !strings.Contains(text, "base changes:") {
		t.Fatalf("diff =\n%s", text)
	}
	configPart, basePart, ok := strings.Cut(text, "base changes:")
	if !ok {
		t.Fatalf("diff =\n%s", text)
	}
	for _, fragment := range fragments {
		if !strings.Contains(configPart, fragment) {
			t.Fatalf("config diff missing %q:\n%s", fragment, text)
		}
		if strings.Contains(basePart, fragment) {
			t.Fatalf("%q listed as base:\n%s", fragment, text)
		}
	}
}

func TestAdoptLegacyKeepsCodexModelEdits(t *testing.T) {
	const savedConfig = "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"xhigh\"\n"
	const liveConfig = "model = \"gpt-test-b\"\nmodel_reasoning_effort = \"high\"\n\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n"
	const auth = "{\"OPENAI_API_KEY\":\"sk-old\"}\n"
	const otherConfig = "model = \"gpt-5\"\n"
	setup := func(t *testing.T) (home, toml string) {
		t.Helper()
		home = t.TempDir()
		toml = filepath.Join(home, ".codex", "config.toml")
		adoptLegacyModel(t, home, "codex", "apikey", "", map[string]string{
			"config.toml": savedConfig,
			"auth.json":   auth,
		}, map[string]string{
			"config.toml": liveConfig,
			"auth.json":   auth,
		})
		mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), otherConfig)
		mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-chat\"}\n")
		return home, toml
	}
	t.Run("diff and refuse", func(t *testing.T) {
		home, toml := setup(t)
		text, err := SwitchDiff(home, "codex", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "model", "gpt-test-a", "gpt-test-b", "reasoning effort", "xhigh", "high")
		if strings.Contains(text, "sk-old") || strings.Contains(text, "projects") {
			t.Fatalf("diff =\n%s", text)
		}
		before := string(mustRead(t, toml))
		_, err = ApplySwitch(home, "codex", "chatgpt")
		prompt, ok := IsSwitchPrompt(err)
		if !ok || prompt.Target != "chatgpt" || prompt.Name != "apikey" {
			t.Fatalf("switch = %#v %v", prompt, err)
		}
		if got := string(mustRead(t, toml)); got != before {
			t.Fatalf("refused switch wrote config.toml:\n%s", got)
		}
	})
	t.Run("save round trip", func(t *testing.T) {
		home, toml := setup(t)
		if _, err := SwitchDiff(home, "codex", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveSwitch(home, "codex", "apikey", true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "codex", "chatgpt"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
			t.Fatal(err)
		}
		got := string(mustRead(t, toml))
		if !strings.Contains(got, "gpt-test-b") || !strings.Contains(got, "high") || strings.Contains(got, "gpt-test-a") || strings.Contains(got, "xhigh") || !strings.Contains(got, "trust_level = \"trusted\"") {
			t.Fatalf("config.toml =\n%s", got)
		}
	})
	t.Run("discard round trip", func(t *testing.T) {
		home, toml := setup(t)
		if _, err := SwitchDiff(home, "codex", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreSwitch(home, "codex", "apikey"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "codex", "chatgpt"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
			t.Fatal(err)
		}
		got := string(mustRead(t, toml))
		if !strings.Contains(got, "gpt-test-a") || !strings.Contains(got, "xhigh") || strings.Contains(got, "gpt-test-b") {
			t.Fatalf("config.toml =\n%s", got)
		}
		saved := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml")))
		if saved != savedConfig {
			t.Fatalf("saved config changed:\n%s", saved)
		}
	})
}

func TestAdoptLegacyKeepsClaudeAndGeminiEdits(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		home := t.TempDir()
		const saved = "{\"model\":\"old-model\",\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"k-secret\"}}\n"
		const live = "{\"theme\":\"dark\",\"model\":\"new-model\",\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"k-secret\"}}\n"
		const other = "{\"model\":\"other-model\"}\n"
		adoptLegacyModel(t, home, "claude", "work", "", map[string]string{"settings.json": saved}, map[string]string{"settings.json": live})
		mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "other", "settings.json"), other)
		text, err := SwitchDiff(home, "claude", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "model", "old-model", "new-model")
		if strings.Contains(text, "k-secret") || strings.Contains(text, "theme") {
			t.Fatalf("diff =\n%s", text)
		}
		settings := filepath.Join(home, ".claude", "settings.json")
		if _, err := SaveSwitch(home, "claude", "work", true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "claude", "other"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "claude", "work"); err != nil {
			t.Fatal(err)
		}
		got := string(mustRead(t, settings))
		if !strings.Contains(got, "new-model") || strings.Contains(got, "old-model") || !strings.Contains(got, "dark") {
			t.Fatalf("settings.json =\n%s", got)
		}

		home = t.TempDir()
		adoptLegacyModel(t, home, "claude", "work", "", map[string]string{"settings.json": saved}, map[string]string{"settings.json": live})
		mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "other", "settings.json"), other)
		settings = filepath.Join(home, ".claude", "settings.json")
		if _, err := SwitchDiff(home, "claude", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreSwitch(home, "claude", "work"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "claude", "other"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "claude", "work"); err != nil {
			t.Fatal(err)
		}
		got = string(mustRead(t, settings))
		if !strings.Contains(got, "old-model") || strings.Contains(got, "new-model") || !strings.Contains(got, "dark") {
			t.Fatalf("settings.json =\n%s", got)
		}
	})
	t.Run("gemini", func(t *testing.T) {
		home := t.TempDir()
		const savedSettings = "{\"model\":{\"name\":\"gemini-old\"},\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n"
		const liveSettings = "{\"model\":{\"name\":\"gemini-new\"},\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n"
		const env = "GEMINI_API_KEY=secret-key\n"
		const otherSettings = "{\"model\":{\"name\":\"gemini-other\"},\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n"
		adoptLegacyModel(t, home, "gemini", "studio", "", map[string]string{
			"settings.json": savedSettings,
			".env":          env,
		}, map[string]string{
			"settings.json": liveSettings,
			".env":          env,
		})
		mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "other", "settings.json"), otherSettings)
		mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "other", ".env"), env)
		text, err := SwitchDiff(home, "gemini", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "model.name", "gemini-old", "gemini-new")
		if strings.Contains(text, "secret-key") {
			t.Fatalf("diff printed a key:\n%s", text)
		}
		settings := filepath.Join(home, ".gemini", "settings.json")
		if _, err := SaveSwitch(home, "gemini", "studio", true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "gemini", "other"); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "gemini", "studio"); err != nil {
			t.Fatal(err)
		}
		got := string(mustRead(t, settings))
		if !strings.Contains(got, "gemini-new") || strings.Contains(got, "gemini-old") || !strings.Contains(got, "gemini-api-key") {
			t.Fatalf("settings.json =\n%s", got)
		}
	})
}

func TestAdoptLegacyMatchKeepsFieldValues(t *testing.T) {
	home := t.TempDir()
	const saved = "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"xhigh\"\n"
	const live = saved + "\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n"
	const auth = "{\"OPENAI_API_KEY\":\"sk-old\"}\n"
	toml := filepath.Join(home, ".codex", "config.toml")
	adoptLegacyModel(t, home, "codex", "apikey", "", map[string]string{
		"config.toml": saved,
		"auth.json":   auth,
	}, map[string]string{
		"config.toml": live,
		"auth.json":   auth,
	})
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), "model = \"gpt-5\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-chat\"}\n")
	text, err := SwitchDiff(home, "codex", "")
	if err != nil || strings.Count(text, "(none)") != 2 {
		t.Fatalf("diff = %q %v", text, err)
	}
	if _, err := ApplySwitch(home, "codex", "chatgpt"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	got := string(mustRead(t, toml))
	if !strings.Contains(got, "gpt-test-a") || !strings.Contains(got, "xhigh") || !strings.Contains(got, "trust_level = \"trusted\"") || strings.Contains(got, "gpt-5\"") {
		t.Fatalf("config.toml =\n%s", got)
	}
}

func TestAdoptLegacyCredentialIdentity(t *testing.T) {
	t.Run("same account refresh", func(t *testing.T) {
		home := t.TempDir()
		savedAuth := "{\"tokens\":{\"id_token\":\"" + testJWT(`{"sub":"u1"}`) + "\",\"account_id\":\"acc\",\"refresh_token\":\"old\"}}\n"
		liveAuth := "{\"tokens\":{\"id_token\":\"" + testJWT(`{"sub":"u1"}`) + "\",\"account_id\":\"acc\",\"refresh_token\":\"new\"}}\n"
		const config = "model = \"gpt-5\"\n"
		adoptLegacyModel(t, home, "codex", "chatgpt", "", map[string]string{
			"config.toml": config,
			"auth.json":   savedAuth,
		}, map[string]string{
			"config.toml": config,
			"auth.json":   liveAuth,
		})
		text, err := SwitchDiff(home, "codex", "")
		if err != nil || strings.Count(text, "(none)") != 2 {
			t.Fatalf("diff = %q %v", text, err)
		}
		if got := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"))); got != liveAuth {
			t.Fatalf("refresh not written back:\n%s", got)
		}
	})
	t.Run("different account", func(t *testing.T) {
		home := t.TempDir()
		const savedAuth = "{\"OPENAI_API_KEY\":\"sk-old\"}\n"
		const liveAuth = "{\"OPENAI_API_KEY\":\"sk-new\"}\n"
		const config = "model = \"gpt-5\"\n"
		adoptLegacyModel(t, home, "codex", "apikey", "", map[string]string{
			"config.toml": config,
			"auth.json":   savedAuth,
		}, map[string]string{
			"config.toml": config,
			"auth.json":   liveAuth,
		})
		text, err := SwitchDiff(home, "codex", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "auth.json", "changed")
		if strings.Contains(text, "sk-old") || strings.Contains(text, "sk-new") {
			t.Fatalf("diff printed a key:\n%s", text)
		}
	})
	t.Run("gemini oauth", func(t *testing.T) {
		home := t.TempDir()
		const savedCreds = "{\"email\":\"a@b.c\",\"refresh_token\":\"old-token\"}\n"
		const liveCreds = "{\"email\":\"c@d.e\",\"refresh_token\":\"new-token\"}\n"
		const settings = "{\"security\":{\"auth\":{\"selectedType\":\"oauth-personal\"}}}\n"
		adoptLegacyModel(t, home, "gemini", "google", "", map[string]string{
			"settings.json":    settings,
			"oauth_creds.json": savedCreds,
		}, map[string]string{
			"settings.json":    settings,
			"oauth_creds.json": liveCreds,
		})
		text, err := SwitchDiff(home, "gemini", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "oauth_creds.json", "changed")
		if strings.Contains(text, "old-token") || strings.Contains(text, "new-token") {
			t.Fatalf("diff printed a token:\n%s", text)
		}
	})
}

func TestAdoptLegacyPresenceMismatch(t *testing.T) {
	t.Run("live only", func(t *testing.T) {
		home := t.TempDir()
		const saved = "model = \"gpt-5\"\n"
		const live = "model = \"gpt-5\"\nmodel_reasoning_effort = \"high\"\n"
		const auth = "{\"OPENAI_API_KEY\":\"sk\"}\n"
		adoptLegacyModel(t, home, "codex", "apikey", "", map[string]string{
			"config.toml": saved,
			"auth.json":   auth,
		}, map[string]string{
			"config.toml": live,
			"auth.json":   auth,
		})
		text, err := SwitchDiff(home, "codex", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "reasoning effort", "high")
		if _, err := SaveSwitch(home, "codex", "apikey", true, false); err != nil {
			t.Fatal(err)
		}
		got := string(mustRead(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml")))
		if !strings.Contains(got, "model_reasoning_effort") || !strings.Contains(got, "high") {
			t.Fatalf("saved =\n%s", got)
		}
		if text, err := SwitchDiff(home, "codex", ""); err != nil || strings.Count(text, "(none)") != 2 {
			t.Fatalf("diff after save = %q %v", text, err)
		}
	})
	t.Run("saved only", func(t *testing.T) {
		home := t.TempDir()
		const saved = "model = \"gpt-5\"\nmodel_reasoning_effort = \"xhigh\"\n"
		const live = "model = \"gpt-5\"\n"
		const auth = "{\"OPENAI_API_KEY\":\"sk\"}\n"
		adoptLegacyModel(t, home, "codex", "apikey", "", map[string]string{
			"config.toml": saved,
			"auth.json":   auth,
		}, map[string]string{
			"config.toml": live,
			"auth.json":   auth,
		})
		text, err := SwitchDiff(home, "codex", "")
		if err != nil {
			t.Fatal(err)
		}
		requireConfigDrift(t, text, "reasoning effort", "xhigh")
		if !strings.Contains(strings.Split(text, "base changes:")[0], "(none)") {
			t.Fatalf("diff =\n%s", text)
		}
	})
}

func requireRenamedMeta(t *testing.T, path, description string) {
	t.Helper()
	meta, err := readSwitchMeta(path)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Description != description {
		t.Fatalf("description = %q", meta.Description)
	}
	if meta.Success != "" {
		t.Fatalf("success stored = %q", meta.Success)
	}
}

func markTestClient(t *testing.T, home, id string) {
	t.Helper()
	link := filepath.Join(home, ".acm", "clients", id, "current")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("1.0.0", link); err != nil {
		t.Fatal(err)
	}
}

func TestListProblemHasOneFullStop(t *testing.T) {
	text := switchListProblem("/h", "codex", errors.New("error: read failed."))
	if strings.Contains(text, "..") || !strings.Contains(text, "Check ") {
		t.Fatalf("text = %q", text)
	}
}

// A removal of an adopted current config that stopped after its staged
// directory was deleted, before the journal was: finishing it still marks
// the client as base modified.
func TestRemovalRecoveryMarksDetached(t *testing.T) {
	home := t.TempDir()
	const auth = "{\"OPENAI_API_KEY\":\"sk-proxy\"}\n"
	const config = "model = \"gpt-5.1\"\nmodel_provider = \"proxy\"\n"
	configs := filepath.Join(home, ".acm", "configs", "codex")
	mustWrite(t, filepath.Join(configs, "proxy", "auth.json"), auth)
	mustWrite(t, filepath.Join(configs, "proxy", "config.toml"), config)
	mustWrite(t, filepath.Join(configs, "base", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-base\"}\n")
	mustWrite(t, filepath.Join(configs, "base", "config.toml"), "model = \"gpt-5\"\n")
	legacySwitched(t, home, "codex", "proxy", map[string]string{"auth.json": auth, "config.toml": config})
	if _, err := SwitchRemove(home, "codex", "proxy"); err != nil {
		t.Fatal(err)
	}
	// Put the client back to the moment before the journal was removed.
	if err := os.Remove(filepath.Join(switchAppliedDir(home, "codex"), stackDetachedFile)); err != nil {
		t.Fatal(err)
	}
	journal := stackJournal{Remove: "proxy", Preimage: map[string]string{}, Files: map[string]string{}, KeepLive: true, Config: "gone"}
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(switchAppliedDir(home, "codex"), "journal.json"), string(data)+"\n")
	status, err := SwitchStatusLine(home, "codex")
	if err != nil || !strings.Contains(status, "base changed") {
		t.Fatalf("status = %q, %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(switchAppliedDir(home, "codex"), "journal.json")); !os.IsNotExist(err) {
		t.Fatalf("journal left: %v", err)
	}
}

func TestStackWriteValuesIsAllOrNothing(t *testing.T) {
	dir := t.TempDir()
	auth := filepath.Join(dir, "auth.json")
	toml := filepath.Join(dir, "config.toml")
	mustWrite(t, auth, "{\"OPENAI_API_KEY\":\"sk-a\"}\n")
	const config = "model = \"gpt-5\"\nmodel_providers = { mine = { name = \"mine\" } }\n"
	mustWrite(t, toml, config)
	err := stackWriteValues([]stackValueWrite{
		{auth, "auth.json", stackWholeKey, "{\"OPENAI_API_KEY\":\"sk-b\"}\n"},
		{toml, "config.toml", "model", `model = "gpt-6"`},
		{toml, "config.toml", "model_providers.relay.name", `name = "relay"`},
	})
	requireRefusedUnchanged(t, err, map[string]string{auth: "{\"OPENAI_API_KEY\":\"sk-a\"}\n", toml: config}, "model_providers", "inline table")
	if err := stackWriteValues([]stackValueWrite{
		{auth, "auth.json", stackWholeKey, "{\"OPENAI_API_KEY\":\"sk-b\"}\n"},
		{toml, "config.toml", "model", `model = "gpt-6"`},
		{toml, "config.toml", "model_providers", `model_providers = { relay = { name = "relay" } }`},
	}); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, toml)); got != "model = \"gpt-6\"\nmodel_providers = { relay = { name = \"relay\" } }\n" {
		t.Fatalf("config.toml = %q", got)
	}
}
