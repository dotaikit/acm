package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedClientInstallStaysInsideAcmPrefix(t *testing.T) {
	home := t.TempDir()
	system := filepath.Join(home, "system", "codex")
	mustWrite(t, system, "system\n")
	runtime := ClientRuntime{
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return system, nil
			}
			return "", os.ErrNotExist
		},
		Alias: func(name string) (string, bool) {
			if name == "claude" {
				return "claude_safe", true
			}
			return "", false
		},
		Latest: func(id string) (string, error) { return "0.2.0", nil },
		Fetch: func(id, version, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte("#!/bin/sh\necho "+version+"\n"), 0o755)
		},
	}
	text, err := InstallManagedClient(home, "codex", "", runtime)
	if err != nil {
		t.Fatal(err)
	}
	if text != "installed codex 0.2.0" {
		t.Fatalf("text = %q", text)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "clients", "codex", "0.2.0", "codex")); err != nil {
		t.Fatal(err)
	}
	shim, err := os.ReadFile(filepath.Join(home, ".acm", "bin", "codex"))
	if err != nil || !strings.Contains(string(shim), "clients/codex/current/codex") || !strings.Contains(string(shim), "check_for_update_on_startup=false") || !strings.Contains(string(shim), "acm client prompt codex") || !strings.Contains(string(shim), "blocked the Codex upgrade") || !strings.Contains(string(shim), "libexec:$PATH") || !strings.Contains(string(shim), "acm client run codex") || strings.Contains(string(shim), "CODEX_HOME") {
		t.Fatalf("shim = %q %v", shim, err)
	}
	systemBody, err := os.ReadFile(system)
	if err != nil || string(systemBody) != "system\n" {
		t.Fatal("system binary changed")
	}
	lines, err := ListManagedClients(home, runtime)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "codex\tmanaged\t0.2.0") || !strings.Contains(joined, "codex\tpath\t"+system) || !strings.Contains(joined, "claude\talias\tclaude_safe") {
		t.Fatalf("list = %s", joined)
	}
	if strings.Contains(joined, "npm install -g") {
		t.Fatal("list mentioned a global install")
	}
}

func TestManagedLaunchDisablesClientSelfUpdate(t *testing.T) {
	if args := ManagedClientArgs("codex", []string{"exec", "hi"}); len(args) < 2 || args[0] != "-c" || args[1] != "check_for_update_on_startup=false" {
		t.Fatalf("args = %#v", args)
	}
	if args := ManagedClientArgs("codex", []string{"update"}); len(args) != 1 || args[0] != "update" {
		t.Fatalf("update args = %#v", args)
	}
	if env := ManagedClientEnv("claude", nil); len(env) != 1 || env[0] != "DISABLE_AUTOUPDATER=1" {
		t.Fatalf("env = %#v", env)
	}
}

func TestManagedClientUpdateKeepsOldVersionAndRespectsPin(t *testing.T) {
	home := t.TempDir()
	runtime := ClientRuntime{
		Latest: func(id string) (string, error) {
			if id == "codex" {
				return "0.2.0", nil
			}
			return "", os.ErrNotExist
		},
		Fetch: func(id, version, dest string) error {
			return os.WriteFile(filepath.Join(dest, id), []byte(version), 0o755)
		},
	}
	if _, err := InstallManagedClient(home, "codex", "0.1.0", runtime); err != nil {
		t.Fatal(err)
	}
	lines, err := UpdateManagedClients(home, true, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "codex\t0.1.0\t0.2.0\tupdate") {
		t.Fatalf("check = %#v", lines)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "clients", "codex", "0.2.0")); !os.IsNotExist(err) {
		t.Fatal("check downloaded a version")
	}
	lines, err = UpdateManagedClients(home, false, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "updated codex 0.2.0") {
		t.Fatalf("update = %#v", lines)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "clients", "codex", "0.1.0", "codex")); err != nil {
		t.Fatal("old version was removed")
	}
	current, err := os.Readlink(filepath.Join(home, ".acm", "clients", "codex", "current"))
	if err != nil || current != "0.2.0" {
		t.Fatalf("current = %q %v", current, err)
	}
	if err := PinManagedClient(home, "codex", "0.1.0"); err != nil {
		t.Fatal(err)
	}
	lines, err = UpdateManagedClients(home, false, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "updated codex 0.1.0") {
		t.Fatalf("pin update = %#v", lines)
	}
	current, err = os.Readlink(filepath.Join(home, ".acm", "clients", "codex", "current"))
	if err != nil || current != "0.1.0" {
		t.Fatalf("pinned current = %q %v", current, err)
	}
}

func TestNPMPrefixArgsStayInsideAcmPrefix(t *testing.T) {
	packages := map[string]string{
		"codex":  "@openai/codex@1.0.0",
		"claude": "@anthropic-ai/claude-code@1.0.0",
		"gemini": "@google/gemini-cli@1.0.0",
		"grok":   "@xai-official/grok@1.0.0",
	}
	for id, spec := range packages {
		args, err := NPMPrefixArgs(id, "1.0.0", "/tmp/acm-prefix")
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " -g") || strings.Contains(joined, "install.sh") || strings.Contains(joined, "github.com") || !strings.Contains(joined, "--prefix /tmp/acm-prefix") || !strings.Contains(joined, spec) {
			t.Fatalf("%s args = %q", id, joined)
		}
	}
}

func TestLinkNPMBinUsesNodeModulesBin(t *testing.T) {
	dest := t.TempDir()
	nested := filepath.Join(dest, "node_modules", ".bin")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "gemini"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := linkNPMBin(dest, "gemini"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "gemini")); err != nil {
		t.Fatal(err)
	}
}

func TestClientEnvDoesNotMentionShellRc(t *testing.T) {
	line := ClientEnvLine("/tmp/home")
	if line != "export PATH=\"/tmp/home/.acm/bin:$PATH\"" {
		t.Fatalf("line = %q", line)
	}
}
