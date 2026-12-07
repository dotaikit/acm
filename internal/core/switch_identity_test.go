package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeIdentityIgnoresSparsePatch(t *testing.T) {
	home := t.TempDir()
	official := filepath.Join(home, ".acm", "configs", "claude", "claude")
	hub := filepath.Join(home, ".acm", "configs", "claude", "relay")
	mustWrite(t, filepath.Join(official, "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]}}\n")
	mustWrite(t, filepath.Join(official, "patch.json"), "{\"knownKeys\":[\"model\"]}\n")
	mustWrite(t, filepath.Join(official, "meta.json"), "{\"description\":\"Claude 官方账号配置\"}\n")
	mustWrite(t, filepath.Join(hub, "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"secret\",\"ANTHROPIC_BASE_URL\":\"https://hub.example\"}}\n")
	mustWrite(t, filepath.Join(hub, "patch.json"), "{\"knownKeys\":[\"model\",\"env.ANTHROPIC_AUTH_TOKEN\",\"env.ANTHROPIC_BASE_URL\"],\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"secret\",\"ANTHROPIC_BASE_URL\":\"https://hub.example\"}}\n")
	mustWrite(t, filepath.Join(hub, "meta.json"), "{\"description\":\"relay.example 中转配置\"}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]},\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"secret\",\"ANTHROPIC_BASE_URL\":\"https://hub.example\"}}\n")

	status, err := SwitchStatusLine(home, "claude")
	if err != nil || status != "current config: unknown" {
		t.Fatalf("status = %q %v", status, err)
	}
	saved, err := SwitchShow(home, "claude", "claude")
	if err != nil || !strings.Contains(saved, "current: no") {
		t.Fatalf("official show = %q %v", saved, err)
	}
	current, err := SwitchShow(home, "claude", "relay")
	if err != nil || !strings.Contains(current, "current: no") || strings.Contains(current, "secret") {
		t.Fatal("relay show mismatch")
	}
	if _, err := ApplySwitch(home, "claude", "relay"); err != nil {
		t.Fatal(err)
	}

	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]},\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"secret\",\"ANTHROPIC_BASE_URL\":\"https://hub.example\",\"ANTHROPIC_MODEL\":\"added-by-client\"}}\n")
	status, err = SwitchStatusLine(home, "claude")
	if err != nil || status != "current config: relay (base changed)" {
		t.Fatalf("extra key status = %q %v", status, err)
	}
	if _, err := RestoreSwitch(home, "claude", "relay"); err != nil {
		t.Fatal(err)
	}
	text, err := ApplySwitch(home, "claude", "relay")
	if err != nil || text != "Already on relay." {
		t.Fatalf("already = %q %v", text, err)
	}
	absorbed, err := os.ReadFile(filepath.Join(hub, "settings.json"))
	if err != nil || strings.Contains(string(absorbed), "added-by-client") {
		t.Fatal("untracked field was saved without confirmation")
	}
	active, err := os.ReadFile(filepath.Join(home, ".acm", "active.json"))
	if err != nil || !strings.Contains(string(active), "\"claude\": \"relay\"") {
		t.Fatal("active claude mismatch")
	}

	switched, err := ApplySwitch(home, "claude", "claude")
	if err != nil || !strings.Contains(switched, "Switched to claude") {
		t.Fatalf("switch official = %q %v", switched, err)
	}
	live, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(live), "ANTHROPIC_AUTH_TOKEN") || !strings.Contains(string(live), "https://hub.example") || !strings.Contains(string(live), "Bash(dotai:*)") {
		t.Fatal("live settings field mismatch")
	}
	status, err = SwitchStatusLine(home, "claude")
	if err != nil || status != "current config: claude" {
		t.Fatalf("official status = %q %v", status, err)
	}
}

func TestDuplicateAccountUsesActiveRecord(t *testing.T) {
	home := t.TempDir()
	body := "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"secret\",\"ANTHROPIC_BASE_URL\":\"https://hub.example\"}}\n"
	mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "claude", "settings.json"), body)
	mustWrite(t, filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"), body)
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), body)
	status, err := SwitchStatusLine(home, "claude")
	if err != nil || status != "current config: unknown" {
		t.Fatalf("ambiguous = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".acm", "active.json"), "{\"claude\":\"relay\"}\n")
	status, err = SwitchStatusLine(home, "claude")
	if err != nil || status != "current config: relay" {
		t.Fatalf("active = %q %v", status, err)
	}
}
