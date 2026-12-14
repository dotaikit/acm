package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNpmCodexGlobalUpgradeOnlyMatchesCodexUpgrade(t *testing.T) {
	yes := [][]string{
		{"install", "-g", "@openai/codex"},
		{"install", "-g", "@openai/codex@latest"},
		{"-g", "install", "@openai/codex"},
		{"install", "--global", "@openai/codex"},
		{"install", "-g", "@anthropic-ai/claude-code"},
		{"install", "-g", "@google/gemini-cli@latest"},
		{"install", "-g", "@xai-official/grok"},
		{"update", "-g", "@openai/codex"},
		{"upgrade", "-g", "@openai/codex@latest"},
		{"install", "--location=global", "@anthropic-ai/claude-code"},
		{"install", "--location", "global", "@google/gemini-cli"},
	}
	no := [][]string{
		{"install", "@openai/codex"},
		{"install", "-g", "left-pad"},
		{"install", "-g", "@openai/codex", "left-pad"},
		{"install", "-g", "@openai/codex@1.2.3"},
		{"install", "-g", "@anthropic-ai/claude-code@2.0.0"},
		{"install", "-g", "--prefix", "/tmp/other", "@openai/codex"},
		{"ls", "-g"},
		{"uninstall", "-g", "@openai/codex"},
		{"update", "-g"},
		{"install", "--global=false", "@openai/codex"},
		{"update", "-g", "@openai/codex@1.2.3"},
		{"install", "-g", "@openai/codex", "left-pad"},
	}
	for _, args := range yes {
		if _, ok := NpmManagedGlobalUpgrade(args); !ok {
			t.Fatalf("expected upgrade: %#v", args)
		}
	}
	for _, args := range no {
		if _, ok := NpmManagedGlobalUpgrade(args); ok {
			t.Fatalf("expected passthrough: %#v", args)
		}
	}
}

func TestCodexNpmWrapperForwardsOtherCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executes a POSIX shell wrapper and shell commands")
	}
	home := t.TempDir()
	if err := writeNpmWrapper(home); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	logDir := filepath.Join(home, "log")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(bin, "npm"), "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$LOG/npm\"\n")
	mustWrite(t, filepath.Join(bin, "acm"), "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$LOG/acm\"\ncase \" $* \" in\n*\"@openai/codex\"*) exit 1 ;;\nesac\nexit 10\n")
	if err := os.Chmod(filepath.Join(bin, "npm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(bin, "acm"), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, ".acm", "libexec", "npm")
	env := []string{"PATH=" + filepath.Dir(wrapper) + ":" + bin, "LOG=" + logDir, "HOME=" + home}
	run := func(args ...string) {
		t.Helper()
		os.Remove(filepath.Join(logDir, "npm"))
		os.Remove(filepath.Join(logDir, "acm"))
		command := exec.Command(wrapper, args...)
		command.Env = env
		if err := command.Run(); err != nil {
			t.Fatal(err)
		}
	}
	run("install", "left-pad")
	npmLog, err := os.ReadFile(filepath.Join(logDir, "npm"))
	if err != nil || strings.TrimSpace(string(npmLog)) != "install left-pad" {
		t.Fatalf("npm log = %q %v", npmLog, err)
	}
	os.Remove(filepath.Join(logDir, "npm"))
	os.Remove(filepath.Join(logDir, "acm"))
	command := exec.Command(wrapper, "install", "-g", "@openai/codex")
	command.Env = env
	if err := command.Run(); err == nil {
		t.Fatal("intercepted upgrade exited 0")
	}
	if _, err := os.Stat(filepath.Join(logDir, "npm")); !os.IsNotExist(err) {
		t.Fatal("upgrade reached the real npm")
	}
	acmLog, err := os.ReadFile(filepath.Join(logDir, "acm"))
	if err != nil || !strings.Contains(string(acmLog), "__npm-guard") || !strings.Contains(string(acmLog), "@openai/codex") {
		t.Fatalf("acm log = %q %v", acmLog, err)
	}
}
