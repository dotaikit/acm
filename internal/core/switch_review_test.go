package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaselineStaysWhenSnapshotChanges(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"old\"\nsandbox_mode = \"workspace-write\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-live\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-live\"}\n")

	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	baseline := filepath.Join(home, ".acm", "applied", "codex", "stack.json")
	before, err := os.ReadFile(baseline)
	if err != nil || !strings.Contains(string(before), "saved") {
		t.Fatal("baseline was not written")
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"edited-later\"\n")
	after, err := os.ReadFile(baseline)
	if err != nil || string(after) != string(before) {
		t.Fatal("editing the saved config changed the baseline")
	}
	status, err := statusLine(home, "codex")
	if err != nil || status != "current config: apikey" {
		t.Fatalf("status = %q %v", status, err)
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "sandbox_mode") || !strings.Contains(string(live), "saved") {
		t.Fatal("switch changed an unowned key or dropped the model")
	}
}

func TestSwitchDiffListsConfigAndBaseChangesWithoutSecrets(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"old\"\nsandbox_mode = \"read-only\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n")
	if _, err := SwitchDiff(home, "", ""); err == nil {
		t.Fatal("diff guessed a target")
	}
	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"new\"\nsandbox_mode = \"workspace-write\"\nnotify = [\"say\", \"done\"]\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-new\"}\n")
	text, err := SwitchDiff(home, "codex", "apikey")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "sk-new") || strings.Contains(text, "sk-old") {
		t.Fatal("diff printed a secret")
	}
	want := "Current config changes:\n" +
		"  auth.json  changed\n" +
		"  model      saved -> new\n" +
		"Base changes:\n" +
		"  notify   (none) -> [redacted]\n" +
		"  sandbox  read-only -> workspace-write"
	if text != want {
		t.Fatalf("diff =\n%s\nwant\n%s", text, want)
	}
	diff, err := SwitchDiffDetail(home, "codex")
	if err != nil || len(diff.BaseChanges) != 2 || diff.BaseChanges[0].From != "(none)" || diff.BaseChanges[0].To != "[redacted]" ||
		diff.BaseChanges[1].From != "read-only" || diff.BaseChanges[1].To != "workspace-write" {
		t.Fatalf("base changes = %+v, %v", diff.BaseChanges, err)
	}
	status, err := statusLine(home, "codex")
	if err != nil || !strings.Contains(status, "edited") {
		t.Fatalf("status = %q %v", status, err)
	}
}

func TestChangeRowsReadLikeValues(t *testing.T) {
	changes := []accountChange{
		{File: "config.toml", Key: "model", From: `model = "gpt-test-a"`, To: `model = "gpt-test-b" # newest`},
		{File: "config.toml", Key: "model_reasoning_effort", From: "model_reasoning_effort = 'high'", To: "(none)"},
		{File: "config.toml", Key: "model_providers.relay", From: "[model_providers.relay]\nbase_url = \"https://a\"\nenv_key = \"RELAY_KEY\"", To: "[model_providers.relay]\nbase_url = \"https://b\"\nenv_key = \"RELAY_KEY\""},
		{File: ".env", Key: "GEMINI_MODEL", From: "GEMINI_MODEL=\"pro\"", To: "export GEMINI_MODEL=flash"},
		{File: "settings.json", Key: "env.ANTHROPIC_BASE_URL", From: `"https://old"`, To: `"https://new"`},
		{File: "settings.json", Key: "includeCoAuthoredBy", From: "true", To: "false"},
		{File: "auth.json", Key: opaqueKey, From: "auth-a", To: "auth-b"},
	}
	got := strings.Join(changeLines(changes), "\n")
	want := "model (settings)     gpt-test-a -> gpt-test-b\n" +
		"reasoning effort     high -> (none)\n" +
		"endpoint (settings)  https://a -> https://b\n" +
		"model (env)          pro -> flash\n" +
		"endpoint (env)       https://old -> https://new\n" +
		"includeCoAuthoredBy  true -> false\n" +
		"auth.json            changed"
	if got != want {
		t.Fatalf("rows =\n%s\nwant\n%s", got, want)
	}
}

func TestChangeRowsQualifyCollidingLabels(t *testing.T) {
	claude := []accountChange{
		{File: "settings.json", Key: "env.ANTHROPIC_MODEL", From: `"relay-a"`, To: `"relay-b"`},
		{File: "settings.json", Key: "model", From: `"opus"`, To: `"sonnet"`},
	}
	got := strings.Join(changeLines(claude), "\n")
	want := "model (env)       relay-a -> relay-b\n" +
		"model (settings)  opus -> sonnet"
	if got != want {
		t.Fatalf("claude rows =\n%s\nwant\n%s", got, want)
	}
	single := strings.Join(changeLines(claude[1:]), "\n")
	if single != "model  opus -> sonnet" {
		t.Fatalf("label without a collision = %q", single)
	}
	codex := []accountChange{
		{File: "config.toml", Key: "base_url", From: `base_url = "a"`, To: `base_url = "b"`},
		{File: "config.toml", Key: "x.base_url", From: `base_url = "c"`, To: `base_url = "d"`},
	}
	got = strings.Join(changeLines(codex), "\n")
	want = "endpoint (base_url)    a -> b\n" +
		"endpoint (x.base_url)  c -> d"
	if got != want {
		t.Fatalf("same-source rows =\n%s\nwant\n%s", got, want)
	}
	conflict := (&SwitchAction{Kind: "edit", Groups: claude}).ConflictText()
	wantConflict := "The values in use differ from this edit. Nothing was written.\n" +
		"1) model (env)\n   live: relay-a\n   this config: relay-b\n" +
		"2) model (settings)\n   live: opus\n   this config: sonnet"
	if conflict != wantConflict {
		t.Fatalf("conflict =\n%s\nwant\n%s", conflict, wantConflict)
	}
}

func TestThreeWaySwitchKeepsLiveOrStops(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\nsandbox_mode = \"workspace-write\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "config.toml"), "model = \"b\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "auth.json"), `{"token":"auth-b"}`)
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\nsandbox_mode = \"workspace-write\"\n")
	if _, err := ApplySwitch(home, "codex", "b"); err != nil {
		t.Fatal(err)
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "model = \"b\"") || !strings.Contains(string(live), "sandbox_mode") {
		t.Fatal("clean switch did not keep the unowned key")
	}

	home = t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "auth.json"), `{"token":"auth-b"}`)
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"local\"\n")
	if _, err := ApplySwitch(home, "codex", "b"); err == nil {
		t.Fatal("switch did not ask before dropping the live edit")
	}
	live, err = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "model = \"local\"") {
		t.Fatal("review wrote the live file")
	}

	home = t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "a", "auth.json"), `{"token":"auth-a"}`)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "config.toml"), "model = \"b\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "b", "auth.json"), `{"token":"auth-b"}`)
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"local\"\n")
	before, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "b"); err == nil {
		t.Fatal("conflict wrote the live config")
	}
	after, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || string(after) != string(before) {
		t.Fatal("conflict changed the live config")
	}
	if _, err := SaveSwitch(home, "codex", "a", true, false); err != nil {
		t.Fatal(err)
	}
	text, err := ApplySwitch(home, "codex", "b")
	if err != nil || !strings.Contains(text, "Switched to b") {
		t.Fatal("resolving the conflict did not switch")
	}
	live, err = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "model = \"b\"") {
		t.Fatal("adopted value was not written")
	}
}

func TestSaveAndRestoreTrackedKeys(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\nsandbox_mode = \"read-only\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{}")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{}")
	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"live\"\nsandbox_mode = \"workspace-write\"\n")
	if _, err := ApplySwitch(home, "codex", "apikey"); err == nil {
		t.Fatal("switching to the dirty config overwrote the live file")
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "model = \"live\"") {
		t.Fatal("review wrote the live file")
	}
	preview, err := RestorePreview(home, "codex", "apikey")
	if err != nil || !strings.Contains(preview, "live -> saved") || !strings.Contains(preview, "workspace-write -> read-only") {
		t.Fatalf("restore preview = %q", preview)
	}
	if _, err := SaveSwitch(home, "codex", "apikey", true, false); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"))
	if err != nil || !strings.Contains(string(saved), "live") || strings.Contains(string(saved), "sandbox_mode") {
		t.Fatal("save did not keep untracked keys out of the snapshot")
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"dirty\"\nsandbox_mode = \"workspace-write\"\n")
	if _, err := RestoreSwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	live, err = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "model = \"live\"") || !strings.Contains(string(live), "read-only") {
		t.Fatal("restore did not return the directory to the last applied values")
	}
}

func TestSaveAdoptsUntrackedKey(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\nsandbox_mode = \"workspace-write\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{}")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{}")
	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSwitch(home, "codex", "apikey", false, true); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") {
		t.Fatal("base key was saved into the config")
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "other", "config.toml"), "model = \"other\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "other", "auth.json"), "{}")
	if _, err := ApplySwitch(home, "codex", "other"); err != nil {
		t.Fatal(err)
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(live), "sandbox_mode") || !strings.Contains(string(live), "other") {
		t.Fatal("base key was removed while switching configs")
	}
}

func TestSwitchRemovesOnlySessionCredentialsWhenFileIsAbsent(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), "{\"ui\":{\"theme\":\"dark\"},\"security\":{\"auth\":{\"selectedType\":\"oauth-personal\"}}}\n")
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "KEEP=1\nGEMINI_API_KEY=old\n")
	mustWrite(t, filepath.Join(home, ".gemini", "oauth_creds.json"), "{\"refresh_token\":\"old\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "apikey", "settings.json"), "{\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n")
	switched, err := ApplySwitch(home, "gemini", "apikey")
	if err != nil || !strings.Contains(switched, "Switched to apikey") {
		t.Fatalf("exit %d field gemini", 1)
	}
	env, err := os.ReadFile(filepath.Join(home, ".gemini", ".env"))
	if err != nil || !strings.Contains(string(env), "KEEP=1") {
		t.Fatal("exit 1 field env")
	}
	oauth, err := os.ReadFile(filepath.Join(home, ".gemini", "oauth_creds.json"))
	if err != nil || !strings.Contains(string(oauth), "old") {
		t.Fatal("exit 1 field oauth")
	}
	settings, err := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
	if err != nil || !strings.Contains(string(settings), "theme") || !strings.Contains(string(settings), "gemini-api-key") {
		t.Fatal("exit 1 field settings")
	}

	mustWrite(t, filepath.Join(home, ".grok", "config.toml"), "theme = \"dark\"\n\n[permission]\nallow = [\"Bash\"]\n")
	mustWrite(t, filepath.Join(home, ".grok", "auth.json"), "{\"token\":\"old\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "apikey", "auth.json"), "{\"token\":\"new\"}\n")
	switched, err = ApplySwitch(home, "grok", "apikey")
	if err != nil || !strings.Contains(switched, "Switched to apikey") {
		t.Fatalf("exit %d field grok", 1)
	}
	config, err := os.ReadFile(filepath.Join(home, ".grok", "config.toml"))
	if err != nil || !strings.Contains(string(config), "[permission]") {
		t.Fatal("exit 1 field config")
	}
	auth, err := os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil || !strings.Contains(string(auth), "\"token\":\"new\"") {
		t.Fatal("exit 1 field auth")
	}
}

func TestChangeRowsModelLabelOnlyForTopLevelKeys(t *testing.T) {
	codex := []accountChange{
		{File: "config.toml", Key: "model", From: `model = "gpt-a"`, To: `model = "gpt-b"`},
		{File: "config.toml", Key: "model_providers.one.name", From: `name = "One"`, To: `name = "Uno"`},
		{File: "config.toml", Key: "profiles.fast.model", From: `model = "c"`, To: `model = "d"`},
	}
	got := strings.Join(changeLines(codex), "\n")
	want := "model                     gpt-a -> gpt-b\n" +
		"model_providers.one.name  One -> Uno\n" +
		"profiles.fast.model       c -> d"
	if got != want {
		t.Fatalf("codex rows =\n%s\nwant\n%s", got, want)
	}
	for key, wantLabel := range map[string]string{
		"model":                        "model",
		"env.ANTHROPIC_MODEL":          "model",
		"GEMINI_MODEL":                 "model",
		"model_providers.one.name":     "model_providers.one.name",
		"profiles.fast.model":          "profiles.fast.model",
		"model_providers.one.base_url": "endpoint",
	} {
		if got := accountFieldLabel(key); got != wantLabel {
			t.Fatalf("label(%q) = %q, want %q", key, got, wantLabel)
		}
	}
}

func TestChangeRowsAlignLongLabels(t *testing.T) {
	codex := []accountChange{
		{File: "config.toml", Key: "model", From: `model = "gpt-a"`, To: `model = "gpt-b"`},
		{File: "config.toml", Key: `projects."/home/me/work/some/long/path".trust_level`, From: `trust_level = "untrusted"`, To: `trust_level = "trusted"`},
		{File: "config.toml", Key: "model_reasoning_effort", From: `model_reasoning_effort = "low"`, To: `model_reasoning_effort = "high"`},
	}
	got := strings.Join(changeLines(codex), "\n")
	want := "model                                                gpt-a -> gpt-b\n" +
		`projects."/home/me/work/some/long/path".trust_level  untrusted -> trusted` + "\n" +
		"reasoning effort                                     low -> high"
	if got != want {
		t.Fatalf("rows =\n%s\nwant\n%s", got, want)
	}
}

const codexClientState = "[projects.\"/a\"]\ntrust_level = \"trusted\"\n\n[projects.\"/b\"]\ntrust_level = \"untrusted\"\n\n[tui]\nshow_tooltips = false\n\n[notice.model_migrations]\n\"gpt-5\" = \"gpt-5.1\"\n"

func TestSwitchDiffFoldsCodexClientState(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{}")
	config := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWrite(t, filepath.Join(config, "config.toml"), "model = \"saved\"\n")
	mustWrite(t, filepath.Join(config, "auth.json"), "{}")
	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}

	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\n\n"+codexClientState)
	text, tracked, untracked, err := SwitchDiffCounts(home, "codex", "apikey")
	if err != nil {
		t.Fatal(err)
	}
	wantOnlyState := "Current config changes:\n" +
		"  (none)\n" +
		"Base changes:\n" +
		"  (none)"
	if text != wantOnlyState || tracked != 0 || untracked != 0 {
		t.Fatalf("diff = %d %d\n%s\nwant\n%s", tracked, untracked, text, wantOnlyState)
	}
	if review, err := SwitchNeedsReview(home, "codex"); err != nil || review {
		t.Fatalf("client state alone marked the config modified: %v %v", review, err)
	}

	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\nsandbox_mode = \"workspace-write\"\n\n"+codexClientState)
	text, tracked, untracked, err = SwitchDiffCounts(home, "codex", "apikey")
	if err != nil {
		t.Fatal(err)
	}
	wantMixed := "Current config changes:\n" +
		"  (none)\n" +
		"Base changes:\n" +
		"  sandbox  (none) -> workspace-write"
	if text != wantMixed || tracked != 0 || untracked != 1 {
		t.Fatalf("diff = %d %d\n%s\nwant\n%s", tracked, untracked, text, wantMixed)
	}

	if _, err := SaveSwitch(home, "codex", "apikey", false, true); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(config, "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") || strings.Contains(string(saved), "projects") || strings.Contains(string(saved), "tui") || strings.Contains(string(saved), "notice") {
		t.Fatalf("save adopted client state: %q", saved)
	}
	text, err = SwitchDiff(home, "codex", "apikey")
	if err != nil || strings.Contains(text, "projects") || strings.Contains(text, "tui") || strings.Contains(text, "sandbox") {
		t.Fatalf("diff after save = %q %v", text, err)
	}
}

func TestClientStateGroupsMatchOnlyClientKeys(t *testing.T) {
	for _, key := range []string{"tui", "tui.model_availability_nux", "notice", `projects."/x"`} {
		if !clientStateKey("codex", "config.toml", key) {
			t.Fatalf("%s is not client state", key)
		}
	}
	for _, key := range []string{"model", "tuix", "projectsx", "sandbox_mode"} {
		if clientStateKey("codex", "config.toml", key) {
			t.Fatalf("%s treated as client state", key)
		}
	}
	if clientStateKey("codex", "auth.json", "tui") {
		t.Fatal("client state matched outside config.toml")
	}
	if clientStateKey("claude", "settings.json", "projects.x") {
		t.Fatal("client state guessed for claude")
	}
}

func TestSwitchAndRestoreKeepCodexClientState(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"auth-a"}`)
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(home, ".acm", "configs", "codex", name)
		mustWrite(t, filepath.Join(dir, "config.toml"), "model = \""+name+"\"\n")
		mustWrite(t, filepath.Join(dir, "auth.json"), `{"token":"auth-`+name+`"}`)
	}
	if _, err := ApplySwitch(home, "codex", "a"); err != nil {
		t.Fatal(err)
	}
	livePath := filepath.Join(home, ".codex", "config.toml")
	mustWrite(t, livePath, "model = \"a\"\n\n"+codexClientState)
	if _, err := ApplySwitch(home, "codex", "b"); err != nil {
		t.Fatal(err)
	}
	live, err := os.ReadFile(livePath)
	if err != nil || string(live) != "model = \"b\"\n\n"+codexClientState {
		t.Fatalf("switch changed client state:\n%s", live)
	}
	mustWrite(t, livePath, "model = \"dirty\"\n\n"+codexClientState)
	if _, err := RestoreSwitch(home, "codex", "b"); err != nil {
		t.Fatal(err)
	}
	live, err = os.ReadFile(livePath)
	if err != nil || string(live) != "model = \"b\"\n\n"+codexClientState {
		t.Fatalf("restore changed client state:\n%s", live)
	}
}
