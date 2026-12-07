package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchKeepsDotaiFrameworkFields(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "api-auth\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model_provider = \"relay\"\napproval_policy = \"never\"\n\n[model_providers.relay]\nbase_url = \"https://proxy.example\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"workspace-write\"\n\n[sandbox_workspace_write]\nwritable_roots = [\"/dotai\"]\n\n[projects.\"/dotai\"]\ntrust_level = \"trusted\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"},\"model\":\"relay-model\",\"permissions\":{\"allow\":[\"Bash(rm:*)\"]}}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://old\"},\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]},\"hooks\":{\"Stop\":[]}}\n")
	mustWrite(t, filepath.Join(home, ".claude", "rules", "agents.md"), "keep\n")

	text, err := ApplySwitch(home, "codex", "apikey")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Restart Codex if it is running.") {
		t.Fatalf("text = %q", text)
	}
	config, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(config)
	if !strings.Contains(got, "model_provider = \"relay\"") || !strings.Contains(got, "sandbox_mode = \"workspace-write\"") || !strings.Contains(got, "writable_roots") || !strings.Contains(got, "trust_level = \"trusted\"") {
		t.Fatal("config field mismatch")
	}
	if strings.Contains(got, "approval_policy = \"never\"") {
		t.Fatal("saved framework key overwrote live config")
	}
	if strings.Index(got, "sandbox_mode") > strings.Index(got, "[model_providers.relay]") {
		t.Fatal("root key follows a table")
	}
	status, err := SwitchStatusLine(home, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if status != "current config: apikey" {
		t.Fatal("status or config field mismatch")
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"relay\"\nsandbox_mode = \"read-only\"\n\n[model_providers.relay]\nbase_url = \"https://proxy.example\"\n")
	status, err = SwitchStatusLine(home, "codex")
	if err != nil || !strings.Contains(status, "apikey") || !strings.Contains(status, "base changed") {
		t.Fatalf("framework edit status = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"edited\"\nsandbox_mode = \"read-only\"\n")
	status, err = SwitchStatusLine(home, "codex")
	if err != nil || status != "current config: apikey (current config changed, base changed)" {
		t.Fatalf("account edit status = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "chat-auth\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"openai\"\nsandbox_mode = \"read-only\"\n")
	status, err = SwitchStatusLine(home, "codex")
	if err != nil || !strings.Contains(status, "apikey") || !strings.Contains(status, "current config changed") {
		t.Fatalf("content match status = %q %v", status, err)
	}

	text, err = ApplySwitch(home, "claude", "relay")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(settings)
	if !strings.Contains(body, "https://relay.example") || !strings.Contains(body, "relay-model") || !strings.Contains(body, "Bash(dotai:*)") || !strings.Contains(body, "hooks") {
		t.Fatal("settings field mismatch")
	}
	if strings.Contains(body, "Bash(rm:*)") {
		t.Fatal("saved permissions overwrote live permissions")
	}
	rule, err := os.ReadFile(filepath.Join(home, ".claude", "rules", "agents.md"))
	if err != nil || string(rule) != "keep\n" {
		t.Fatalf("rules changed: %q %v", rule, err)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
