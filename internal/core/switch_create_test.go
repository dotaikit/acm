package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchCreateWritesAccountWithoutTouchingLive(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"read-only\"\napproval_policy = \"never\"\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_API_KEY\":\"old\"}}\n")
	mustWrite(t, filepath.Join(home, ".grok", "config.toml"), "[permission]\nallow = [\"Bash\"]\n\n[models]\ndefault = \"old\"\n")
	mustWrite(t, filepath.Join(home, ".grok", "auth.json"), "{\"token\":\"old\"}\n")

	text, err := SwitchCreate(home, "codex", "proxy", "proxy", "https://proxy.example/v1", "gpt-test", "sk-codex")
	if err != nil || !strings.Contains(text, "created codex/proxy") {
		t.Fatalf("codex create = %q %v", text, err)
	}
	text, err = SwitchCreate(home, "claude", "relay", "", "https://relay.example", "relay-flash[1m]", "sk-claude")
	if err != nil || !strings.Contains(text, "created claude/relay") {
		t.Fatalf("claude create = %q %v", text, err)
	}
	text, err = SwitchCreate(home, "gemini", "studio", "", "https://gemini.example", "gemini-2.5-flash", "sk-gemini")
	if err != nil || !strings.Contains(text, "created gemini/studio") {
		t.Fatalf("gemini create = %q %v", text, err)
	}
	text, err = SwitchCreate(home, "grok", "build", "", "https://api.example", "grok-4.7", "sk-grok")
	if err != nil || !strings.Contains(text, "created grok/build") {
		t.Fatalf("grok create = %q %v", text, err)
	}

	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || strings.Contains(string(live), "sk-codex") || strings.Contains(string(live), "proxy.example") {
		t.Fatal("create changed codex live config")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatal("create made a live gemini directory")
	}

	for _, apply := range []struct {
		client string
		name   string
	}{
		{"codex", "proxy"},
		{"claude", "relay"},
		{"gemini", "studio"},
		{"grok", "build"},
	} {
		if _, err := ApplySwitch(home, apply.client, apply.name); err != nil {
			t.Fatalf("switch %s: %v", apply.client, err)
		}
		status, err := SwitchStatusLine(home, apply.client)
		if err != nil || status != "current config: "+apply.name {
			t.Fatalf("status %s = %q %v", apply.client, status, err)
		}
	}

	codex, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(codex), "sandbox_mode = \"read-only\"") || !strings.Contains(string(codex), "https://proxy.example/v1") || !strings.Contains(string(codex), "disable_response_storage = true") {
		t.Fatal("codex config field mismatch")
	}
	auth, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || !strings.Contains(string(auth), "sk-codex") || !strings.Contains(string(auth), "apikey") {
		t.Fatal("auth field mismatch")
	}
	claude, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(claude), "Bash") || !strings.Contains(string(claude), "sk-claude") || !strings.Contains(string(claude), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_API_KEY\":\"old\",") || !strings.Contains(string(claude), "https://relay.example") || !strings.Contains(string(claude), "relay-flash[1m]") || !strings.Contains(string(claude), "ANTHROPIC_DEFAULT_HAIKU_MODEL") {
		t.Fatalf("claude settings field mismatch: %q", claude)
	}
	gemini, err := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
	if err != nil || !strings.Contains(string(gemini), "gemini-api-key") || !strings.Contains(string(gemini), "gemini-2.5-flash") {
		t.Fatal("gemini settings field mismatch")
	}
	env, err := os.ReadFile(filepath.Join(home, ".gemini", ".env"))
	if err != nil || !strings.Contains(string(env), "sk-gemini") || !strings.Contains(string(env), "https://gemini.example") || !strings.Contains(string(env), "GEMINI_MODEL") {
		t.Fatal("gemini env field mismatch")
	}
	grok, err := os.ReadFile(filepath.Join(home, ".grok", "config.toml"))
	if err != nil || !strings.Contains(string(grok), "sk-grok") || !strings.Contains(string(grok), "[permission]") || strings.Contains(string(grok), "default = \"old\"") || !strings.Contains(string(grok), "models_base_url") || !strings.Contains(string(grok), "https://api.example/models") {
		t.Fatal("grok config field mismatch")
	}
	auth, err = os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil || string(auth) != "{\"token\":\"old\"}\n" {
		t.Fatal("unset grok auth file did not stay as base")
	}
}

func TestSwitchCreateRejectsIncompleteInput(t *testing.T) {
	home := t.TempDir()
	if _, err := SwitchCreate(home, "grok", "build", "", "", "", "sk"); err == nil {
		t.Fatal("grok without model succeeded")
	}
	if _, err := SwitchCreate(home, "codex", "proxy", "", "", "", "  "); err == nil {
		t.Fatal("empty key succeeded")
	}
	if _, err := SwitchCreate(home, "gemini", "studio", "", "", "", "sk"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "gemini", "studio", "", "", "", "sk-2"); err == nil {
		t.Fatal("duplicate create succeeded")
	}
}
