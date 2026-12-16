package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchGeminiKeepsFrameworkAndReplacesAccount(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), "{\n  \"ui\": {\"theme\": \"dark\"},\n  \"model\": {\"name\": \"old-model\", \"maxSessionTurns\": 10},\n  \"security\": {\"auth\": {\"selectedType\": \"oauth-personal\", \"enforcedType\": \"oauth-personal\"}, \"toolSandboxing\": true},\n  \"mcpServers\": {\"files\": {\"command\": \"npx\"}}\n}\n")
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "KEEP=1\nGEMINI_API_KEY=old\nGOOGLE_GEMINI_BASE_URL=\"https://old.example\"\n")
	mustWrite(t, filepath.Join(home, ".gemini", "oauth_creds.json"), "{\"refresh_token\":\"old\"}\n")
	text, err := SwitchAdd(home, "gemini", "apikey", "AI Studio", "")
	if err != nil || text != "added gemini/apikey" {
		t.Fatalf("add = %q %v", text, err)
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "apikey", "settings.json"), "{\"model\":{\"name\":\"gemini-2.5-flash\"},\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "apikey", ".env"), "GEMINI_API_KEY=new\nGOOGLE_CLOUD_PROJECT=proj\nGOOGLE_GEMINI_BASE_URL=\"https://proxy.example\"\n")
	if err := os.Remove(filepath.Join(home, ".acm", "configs", "gemini", "apikey", "oauth_creds.json")); err != nil {
		t.Fatal(err)
	}
	switched, err := ApplySwitch(home, "gemini", "apikey")
	if err != nil || !strings.Contains(switched, "Switched to apikey") {
		t.Fatalf("switch = %q %v", switched, err)
	}
	settings, err := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
	if err != nil || !strings.Contains(string(settings), "gemini-api-key") || !strings.Contains(string(settings), "\"theme\": \"dark\"") || !strings.Contains(string(settings), "toolSandboxing") || !strings.Contains(string(settings), "mcpServers") || !strings.Contains(string(settings), "enforcedType") || !strings.Contains(string(settings), "gemini-2.5-flash") || !strings.Contains(string(settings), "maxSessionTurns") || strings.Contains(string(settings), "old-model") {
		t.Fatal("settings field mismatch")
	}
	env, err := os.ReadFile(filepath.Join(home, ".gemini", ".env"))
	if err != nil || !strings.Contains(string(env), "KEEP=1") || !strings.Contains(string(env), "GEMINI_API_KEY=new") || strings.Contains(string(env), "GEMINI_API_KEY=old") || !strings.Contains(string(env), "https://proxy.example") || strings.Contains(string(env), "https://old.example") {
		t.Fatal("env field mismatch")
	}
	oauth, err := os.ReadFile(filepath.Join(home, ".gemini", "oauth_creds.json"))
	if err != nil || string(oauth) != "{\"refresh_token\":\"old\"}\n" {
		t.Fatal("unset oauth file did not stay as base")
	}
	status, err := statusLine(home, "gemini")
	if err != nil || status != "current config: apikey" {
		t.Fatalf("status = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), strings.Replace(string(settings), "\"theme\": \"dark\"", "\"theme\": \"light\"", 1))
	status, err = statusLine(home, "gemini")
	if err != nil || status != "current config: apikey (base edited)" {
		t.Fatalf("framework status = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "KEEP=1\n\nGEMINI_API_KEY=edited\nGOOGLE_CLOUD_PROJECT=proj\n")
	status, err = statusLine(home, "gemini")
	if err != nil || status != "current config: apikey (edited, base edited)" {
		t.Fatalf("edited status = %q %v", status, err)
	}
}

func TestSwitchGrokKeepsPermissionAndReplacesAuth(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".grok", "auth.json"), "{\"token\":\"old\"}\n")
	mustWrite(t, filepath.Join(home, ".grok", "config.toml"), "theme = \"dark\"\n\n[permission]\nallow = [\"Bash\"]\n\n[models]\ndefault = \"grok-old\"\n\n[ui]\ncompact_mode = false\n")
	mustWrite(t, filepath.Join(home, ".grok", "trusted_folders.toml"), "keep\n")
	if _, err := SwitchAdd(home, "grok", "oauth", "", ""); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "oauth", "auth.json"), "{\"token\":\"new\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "grok", "oauth", "config.toml"), "[models]\ndefault = \"grok-build\"\n\n[endpoints]\nmodels_base_url = \"https://api.x.ai\"\n")
	switched, err := ApplySwitch(home, "grok", "oauth")
	if err != nil || !strings.Contains(switched, "Switched to oauth") {
		t.Fatalf("switch = %q %v", switched, err)
	}
	config, err := os.ReadFile(filepath.Join(home, ".grok", "config.toml"))
	if err != nil || !strings.Contains(string(config), "grok-build") || !strings.Contains(string(config), "models_base_url") || !strings.Contains(string(config), "[permission]") || !strings.Contains(string(config), "[ui]") || strings.Contains(string(config), "grok-old") {
		t.Fatal("config field mismatch")
	}
	auth, err := os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil || string(auth) != "{\"token\":\"new\"}\n" {
		t.Fatal("auth field mismatch")
	}
	trust, err := os.ReadFile(filepath.Join(home, ".grok", "trusted_folders.toml"))
	if err != nil || string(trust) != "keep\n" {
		t.Fatal("trust store changed")
	}
	status, err := statusLine(home, "grok")
	if err != nil || status != "current config: oauth" {
		t.Fatalf("status = %q %v", status, err)
	}
	mustWrite(t, filepath.Join(home, ".grok", "config.toml"), strings.Replace(string(config), "allow = [\"Bash\"]", "allow = [\"Read\"]", 1))
	status, err = statusLine(home, "grok")
	if err != nil || status != "current config: oauth (base edited)" {
		t.Fatalf("framework status = %q %v", status, err)
	}
	if _, err := RestoreSwitch(home, "grok", "oauth"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, ".acm", "configs", "grok", "oauth", "auth.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "grok", "oauth"); err != nil {
		t.Fatal(err)
	}
	auth, err = os.ReadFile(filepath.Join(home, ".grok", "auth.json"))
	if err != nil || string(auth) != "{\"token\":\"old\"}\n" {
		t.Fatal("removed auth setting did not return to base")
	}
}

func TestSwitchAddAcceptsPartialGeminiAccount(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=only\n")
	if _, err := SwitchAdd(home, "gemini", "key", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "key", ".env")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "key", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("missing settings was created")
	}
}

func TestSwitchAddKeepsEmptyGeminiEnv(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "")
	if _, err := SwitchAdd(home, "gemini", "work", "", ""); err != nil {
		t.Fatal(err)
	}
	if data := mustRead(t, filepath.Join(switchConfigDir(home, "gemini", "work"), ".env")); len(data) != 0 {
		t.Fatalf("imported .env contains %d bytes", len(data))
	}
}

func TestCancelledGeminiEditKeepsEmptyEnv(t *testing.T) {
	home := t.TempDir()
	dir := switchConfigDir(home, "gemini", "work")
	mustWrite(t, filepath.Join(dir, ".env"), "")
	mustWrite(t, filepath.Join(dir, "settings.json"), `{"model":{"name":"saved"}}`)
	if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), `{"model":{"name":"live"}}`)
	_, err := ApplySwitchEdit(home, "gemini", "work", SwitchEdit{Model: ptr("draft")})
	if prompt, ok := IsSwitchPrompt(err); !ok || prompt.Kind != "edit" {
		t.Fatalf("edit = %v", err)
	}
	if data := mustRead(t, filepath.Join(dir, ".env")); len(data) != 0 {
		t.Fatalf("cancelled edit left %d bytes in .env", len(data))
	}
}
