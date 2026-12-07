package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchShowHidesSecrets(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"read-only\"\n")
	if _, err := SwitchCreate(home, "codex", "proxy", "proxy api", "https://proxy.example/v1", "gpt-test", "sk-codex-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "claude", "relay", "relay", "https://relay.example", "claude-test", "sk-claude-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "gemini", "studio", "", "https://gemini.example", "gemini-2.5-flash", "sk-gemini-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "grok", "build", "", "https://api.example", "grok-4.7", "sk-grok-secret"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"auth_mode\":\"chatgpt\",\"tokens\":{\"account_id\":\"acc\",\"refresh_token\":\"refresh-secret\"}}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "meta.json"), "{\"description\":\"ChatGPT 账号\"}\n")

	cases := []struct {
		client string
		name   string
		want   []string
		secret string
	}{
		{"codex", "proxy", []string{"codex/proxy", "description: proxy api", "login: apikey", "endpoint: https://proxy.example/v1", "model: gpt-test", "key: set", "current: no"}, "sk-codex-secret"},
		{"claude", "relay", []string{"login: api", "endpoint: https://relay.example", "model: claude-test", "key: set"}, "sk-claude-secret"},
		{"gemini", "studio", []string{"login: api", "endpoint: https://gemini.example", "model: gemini-2.5-flash", "key: set"}, "sk-gemini-secret"},
		{"grok", "build", []string{"login: api", "endpoint: https://api.example", "model: grok-4.7", "key: set"}, "sk-grok-secret"},
		{"codex", "chatgpt", []string{"login: chatgpt", "account: acc", "key: not set", "credentials: set", "description: ChatGPT 账号"}, "refresh-secret"},
	}
	for _, item := range cases {
		text, err := SwitchShow(home, item.client, item.name)
		if err != nil {
			t.Fatalf("show %s/%s: %v", item.client, item.name, err)
		}
		for _, want := range item.want {
			if !strings.Contains(text, want) {
				t.Fatalf("show %s/%s missing field %s", item.client, item.name, want)
			}
		}
		if strings.Contains(text, item.secret) {
			t.Fatalf("show %s/%s printed the secret", item.client, item.name)
		}
	}
	if _, err := ApplySwitch(home, "codex", "proxy"); err != nil {
		t.Fatal(err)
	}
	live, err := SwitchShow(home, "codex", "")
	if err != nil || !strings.Contains(live, "current: proxy") || !strings.Contains(live, "description: proxy api") || strings.Contains(live, "sk-codex-secret") {
		t.Fatalf("live show = %q %v", live, err)
	}
	saved, err := SwitchShow(home, "codex", "proxy")
	if err != nil || !strings.Contains(saved, "current: yes") {
		t.Fatalf("current show = %q %v", saved, err)
	}
}

func TestSwitchEditUpdatesSavedAndCurrentAccount(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_API_KEY\":\"sk-old\"}}\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"read-only\"\n")
	mustWrite(t, filepath.Join(home, ".grok", "config.toml"), "[permission]\nallow = [\"Bash\"]\n")
	if _, err := SwitchCreate(home, "claude", "direct", "direct", "", "", "sk-old"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "claude", "relay", "", "https://relay.example", "", "sk-relay"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "codex", "proxy", "proxy", "https://proxy.example/v1", "gpt-test", "sk-codex-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "grok", "build", "", "https://api.example", "grok-4.7", "sk-grok-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "claude", "direct"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "proxy"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "grok", "build"); err != nil {
		t.Fatal(err)
	}

	text, err := ApplySwitchEdit(home, "claude", "direct", SwitchEdit{APIKey: stringPtr("sk-new-secret")})
	if err != nil || strings.Contains(text, "sk-new-secret") || !strings.Contains(text, "updated claude/direct") {
		t.Fatalf("edit current = %q %v", text, err)
	}
	live, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(live), "sk-new-secret") || strings.Contains(string(live), "sk-old") || !strings.Contains(string(live), "Bash") {
		t.Fatal("live claude field mismatch")
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "direct", "settings.json"))
	if err != nil || !strings.Contains(string(saved), "sk-new-secret") || strings.Contains(string(saved), "sk-old") {
		t.Fatal("saved claude field mismatch")
	}

	before, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	text, err = ApplySwitchEdit(home, "claude", "relay", SwitchEdit{Model: stringPtr("claude-test")})
	if err != nil || !strings.Contains(text, "Run acm switch claude relay") {
		t.Fatalf("edit other = %q %v", text, err)
	}
	after, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || string(after) != string(before) {
		t.Fatal("edit changed the other live account")
	}

	description := "renamed proxy"
	if _, err := ApplySwitchEdit(home, "codex", "proxy", SwitchEdit{Description: &description}); err != nil {
		t.Fatal(err)
	}
	codex, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(codex), "sandbox_mode = \"read-only\"") || strings.Contains(string(codex), "renamed proxy") {
		t.Fatal("description edit changed codex config")
	}
	shown, err := SwitchShow(home, "codex", "proxy")
	if err != nil || !strings.Contains(shown, "description: renamed proxy") || strings.Contains(shown, "sk-codex-secret") {
		t.Fatalf("description show = %q %v", shown, err)
	}

	if _, err := ApplySwitchEdit(home, "codex", "proxy", SwitchEdit{Endpoint: stringPtr("https://next.example/v1")}); err != nil {
		t.Fatal(err)
	}
	codex, err = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(codex), "https://next.example/v1") || !strings.Contains(string(codex), "sandbox_mode = \"read-only\"") {
		t.Fatal("current codex edit field mismatch")
	}

	if _, err := ApplySwitchEdit(home, "grok", "build", SwitchEdit{Model: stringPtr("grok-next")}); err != nil {
		t.Fatal(err)
	}
	grok, err := os.ReadFile(filepath.Join(home, ".grok", "config.toml"))
	if err != nil || !strings.Contains(string(grok), "[model.grok-next]") || strings.Contains(string(grok), "[model.grok-4.7]") || !strings.Contains(string(grok), "[permission]") || !strings.Contains(string(grok), "sk-grok-secret") {
		t.Fatal("grok edit field mismatch")
	}
}

func TestSwitchEditRejectsLoginChanges(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "codex", "chatgpt")
	auth := "{\"auth_mode\":\"chatgpt\",\"tokens\":{\"account_id\":\"acc\",\"refresh_token\":\"refresh-secret\"}}\n"
	mustWrite(t, filepath.Join(dir, "auth.json"), auth)
	mustWrite(t, filepath.Join(dir, "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(dir, "meta.json"), "{\"description\":\"ChatGPT 账号\"}\n")

	if _, err := ApplySwitchEdit(home, "codex", "chatgpt", SwitchEdit{APIKey: stringPtr("sk-new")}); err == nil || !strings.Contains(err.Error(), "can only change its description") {
		t.Fatalf("oauth key edit = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil || string(got) != auth {
		t.Fatal("oauth auth field changed")
	}
	description := "登录账号"
	if _, err := ApplySwitchEdit(home, "codex", "chatgpt", SwitchEdit{Description: &description}); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "gemini", "studio", "", "", "", "sk-gemini"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitchEdit(home, "gemini", "studio", SwitchEdit{Endpoint: stringPtr("https://example"), Model: stringPtr("gemini-2.5-flash")}); err != nil {
		t.Fatal(err)
	}
	edited, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", ".env"))
	if err != nil || !strings.Contains(string(edited), "https://example") || !strings.Contains(string(edited), "GEMINI_MODEL") || strings.Contains(string(edited), "sk-gemini") == false {
		t.Fatal("gemini edit env field mismatch")
	}
	editedSettings, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", "settings.json"))
	if err != nil || !strings.Contains(string(editedSettings), "gemini-2.5-flash") {
		t.Fatal("gemini edit settings field mismatch")
	}
	if _, err := SwitchCreate(home, "codex", "show", "", "", "", "sk"); err == nil {
		t.Fatal("reserved name succeeded")
	}
}

func stringPtr(value string) *string {
	return &value
}

func TestSwitchEditModelKeepsLoginMethod(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "# head\nmodel = \"gpt-5\"\napproval_policy = \"on-request\"\n\n[mcp_servers.docs]\ncommand = \"docs\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-1\"}\n")
	saved := filepath.Join(home, ".acm", "configs", "codex", "work")
	mustWrite(t, filepath.Join(saved, "config.toml"), "model = \"gpt-5\"\n")
	mustWrite(t, filepath.Join(saved, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-1\"}\n")
	if _, err := ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitchEdit(home, "codex", "work", SwitchEdit{Model: stringPtr("gpt-5.1")}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(saved, "config.toml"), filepath.Join(home, ".codex", "config.toml")} {
		got := string(mustRead(t, path))
		if strings.Contains(got, "preferred_auth_method") || !strings.Contains(got, "model = \"gpt-5.1\"") {
			t.Fatalf("%s after model edit:\n%s", path, got)
		}
	}
	if _, err := ApplySwitchEdit(home, "codex", "work", SwitchEdit{APIKey: stringPtr("sk-2")}); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, filepath.Join(saved, "config.toml"))); !strings.Contains(got, "preferred_auth_method = \"apikey\"") {
		t.Fatalf("api key edit did not set the login method:\n%s", got)
	}
}

func TestInvalidJSONNamesTheFile(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".acm", "clients", "claude", "9"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("9", filepath.Join(home, ".acm", "clients", "claude", "current")); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(home, ".claude", "settings.json")
	mustWrite(t, live, "{\"model\":\"opus\",\"theme\":\"dark\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json"), "{\"model\":\"opus\"}\n")
	if _, err := ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	broken := "{ \"model\": \"opus\", \"theme\": \"dark\", }\n"
	mustWrite(t, live, broken)
	_, err := SwitchStatusLine(home, "claude")
	if err == nil || !strings.Contains(err.Error(), live) {
		t.Fatalf("status error = %v", err)
	}
	overview, err := SwitchOverview(home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(overview, live) || strings.Contains(overview, filepath.Join(home, ".acm", "applied", "claude")) {
		t.Fatalf("overview = %q", overview)
	}
	if got := string(mustRead(t, live)); got != broken {
		t.Fatalf("broken file was rewritten: %q", got)
	}
}
