package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acm/internal/core"
)

func TestSwitchCreateRequiresInstalledClient(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "create", "gemini", "studio"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-test\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 1 || stdout.String() != "" || !strings.Contains(stderr.String(), "gemini is not installed") || !strings.Contains(stderr.String(), "acm client install gemini") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini")); !os.IsNotExist(err) {
		t.Fatal("create wrote a config before the client was installed")
	}
}

func TestSwitchImportRequiresName(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "api-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "api-config\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "import"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "usage: acm switch import <") {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("import without a name wrote a config")
	}
	auth, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || string(auth) != "api-auth\n" {
		t.Fatalf("live auth changed: %q %v", auth, err)
	}
}

func TestSwitchOverviewDoesNotImport(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "sandbox_mode = \"read-only\"\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "codex\tnot installed\nclaude\tnot installed\ngemini\tnot installed\ngrok\tnot installed\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("overview imported configs")
	}
}

func TestSwitchCodexCopiesFilesAndWritesMode(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	target := filepath.Join(home, "other-auth.json")
	mustWriteFile(t, target, "old-target\n", 0o600)
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".codex", "auth.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".codex", "config.toml")); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "codex", "apikey"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "backed up: ") || !strings.Contains(stdout.String(), "→ Switched to apikey (relay.example)\nRestart Codex if it is running.\n") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "api-auth") {
		t.Fatalf("exit %d field stdout", code)
	}
	assertRegularFile(t, filepath.Join(home, ".codex", "auth.json"), "api-auth\n")
	assertRegularFile(t, filepath.Join(home, ".codex", "config.toml"), "api-config\n")
	if got, err := os.ReadFile(target); err != nil || string(got) != "old-target\n" {
		t.Fatalf("symlink target changed: %q %v", got, err)
	}
	mode, err := os.ReadFile(filepath.Join(home, ".codex", ".mode"))
	if err != nil || string(mode) != "apikey\n" {
		t.Fatalf("mode = %q %v", mode, err)
	}
	assertActive(t, home, "codex", "apikey")
	if _, err := os.Stat(filepath.Join(home, ".codex", "meta.json")); !os.IsNotExist(err) {
		t.Fatal("meta.json was copied onto the live directory")
	}

	stdout.Reset()
	code = RunWithOptions([]string{"switch", "codex", "chatgpt"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || !strings.Contains(stdout.String(), "backed up: ") || !strings.Contains(stdout.String(), "→ Switched to chatgpt (ChatGPT account)\nRestart Codex if it is running.\n") {
		t.Fatalf("chatgpt stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}
}

func TestSwitchStatusDetectsMatchDriftAndMissing(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	seedSwitchConfigs(t, home)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: not configured\n" {
		t.Fatalf("missing stdout = %q, exit = %d", stdout.String(), code)
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "api-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "other\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: unknown\n" {
		t.Fatalf("drift stdout = %q", stdout.String())
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "api-config\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: unknown\n" {
		t.Fatalf("match stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "api-auth") {
		t.Fatalf("exit %d field stdout", code)
	}
}

func TestSwitchClaudeBackupSymlinkAndInvalidJSON(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://old\",\"BASH_DEFAULT_TIMEOUT_MS\":\"1\"},\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]}}\n", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "claude", "relay"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "backed up: ") || !strings.Contains(stdout.String(), "→ Switched to relay (relay.example)\nRestart Claude Code if it is running.") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	backups, err := filepath.Glob(filepath.Join(home, ".claude", "backups", "switch", "settings.json.bak.*"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, err = %v", backups, err)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || !strings.Contains(string(backup), "https://old") || !strings.Contains(string(backup), "Bash(dotai:*)") {
		t.Fatal("backup field mismatch")
	}
	info, err := os.Stat(backups[0])
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("backup perm = %v %v", info, err)
	}
	assertJSONFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\",\"BASH_DEFAULT_TIMEOUT_MS\":\"1\"},\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]}}")

	stdout.Reset()
	code = RunWithOptions([]string{"switch", "claude", "relay"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "Already on relay.\n" {
		t.Fatalf("already stdout = %q, exit = %d", stdout.String(), code)
	}
	backups, _ = filepath.Glob(filepath.Join(home, ".claude", "backups", "switch", "settings.json.bak.*"))
	if len(backups) != 1 {
		t.Fatalf("already-active created another backup: %v", backups)
	}

	live := filepath.Join(home, ".claude", "settings.json")
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.relay.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)
	if err := os.Symlink(filepath.Join(home, ".claude", "settings.relay.json"), live); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "claude", "claude"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || stderr.String() != "error: settings.json is a symlink or not a regular file. Check what it is first.\n" {
		t.Fatalf("symlink exit = %d, stderr = %q, stdout = %q", code, stderr.String(), stdout.String())
	}
	link, err := os.Readlink(live)
	if err != nil || !strings.HasSuffix(link, "settings.relay.json") {
		t.Fatalf("symlink changed: %q %v", link, err)
	}

	canonical := filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json")
	mustWriteFile(t, canonical, "not-json\n", 0o600)
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, live, "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n", 0o600)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "claude", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "must contain one JSON object. The current config was not changed.") {
		t.Fatalf("json exit = %d, stderr = %q", code, stderr.String())
	}
	assertJSONFile(t, live, "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}")
}

func TestSwitchClaudeDriftedStatusUsesScriptSentence(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchConfigs(t, home)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"A\":\"custom\"}}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "claude", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: unknown\n" {
		t.Fatalf("stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}
}

func TestSwitchNonTerminalUsageAndInteractiveChoice(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || stderr.String() != "usage: acm switch codex [name|status]\n" {
		t.Fatalf("usage exit = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("non-terminal switch wrote a config")
	}

	home = t.TempDir()
	markInstalled(t, home, "codex", "claude")
	seedSwitchConfigs(t, home)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 1 || !strings.Contains(stdout.String(), "Cancelled. Nothing was changed.") ||
		!strings.Contains(stdout.String(), "  1) apikey    (relay.example)") ||
		!strings.Contains(stdout.String(), "  2) chatgpt   (ChatGPT account)") ||
		!strings.Contains(stdout.String(), "Choose a config [1/2]: ") {
		t.Fatalf("cancel stdout = %q, exit = %d", stdout.String(), code)
	}

	stdout.Reset()
	code = RunWithOptions([]string{"switch", "claude"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("2\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("interactive exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "  1) claude     (Official Claude account)") ||
		!strings.Contains(stdout.String(), "  2) relay      (relay.example)") ||
		!strings.Contains(stdout.String(), "Choose a config [1/2/3, Enter cancels]: ") ||
		!strings.Contains(stdout.String(), "→ Switched to relay (relay.example)\nRestart Claude Code if it is running.") {
		t.Fatalf("interactive stdout = %q", stdout.String())
	}
	assertJSONFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}")
}

func TestListContinuesWhenOneClientFails(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"), "{\"model\":\"opus\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"opus\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "applied", "codex", "journal.json"), "{not json\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "runtime", "codex", "work", "config.toml"), "model = \"gpt-5\"\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"list"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit %d stderr %q stdout %q", code, stderr.String(), stdout.String())
	}
	output := stdout.String()
	if !strings.Contains(output, "error:") || !strings.Contains(output, "relay") {
		t.Fatalf("stdout = %q", output)
	}
	if strings.Contains(output, "\n     work\n") || strings.Contains(output, "-> work") {
		t.Fatalf("listed a runtime directory: %q", output)
	}
	if strings.Contains(output, "Old profiles") {
		t.Fatalf("stdout = %q", output)
	}
	got, err := os.ReadFile(filepath.Join(home, ".acm", "runtime", "codex", "work", "config.toml"))
	if err != nil || string(got) != "model = \"gpt-5\"\n" {
		t.Fatalf("legacy runtime changed: %q %v", got, err)
	}
}

func TestSwitchStatusWhenNothingImported(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json.profile.apikey"), "api-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml.profile.apikey"), "api-config\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: not imported\n" {
		t.Fatalf("status = %q exit = %d stderr = %q", stdout.String(), code, stderr.String())
	}
	if stderr.String() != "" {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs")); !os.IsNotExist(err) {
		t.Fatal("status wrote a config")
	}
}

func TestSwitchUsageListsSavedAccounts(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "create", "codex", "one"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-one\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 {
		t.Fatalf("create exit = %d, stderr = %q", code, stderr.String())
	}
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || stderr.String() != "usage: acm switch codex [one|status]\n" {
		t.Fatalf("usage = %q, exit = %d", stderr.String(), code)
	}
}

func TestSwitchUsageErrors(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "gemini"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "gemini is not installed") {
		t.Fatalf("missing client exit = %d, stderr = %q", code, stderr.String())
	}
	markInstalled(t, home, "codex")
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "import"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "usage: acm switch import <") {
		t.Fatalf("reserved exit = %d, stderr = %q", code, stderr.String())
	}
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "gemini", "create"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 1 || !strings.Contains(stderr.String(), "gemini is not installed") {
		t.Fatalf("create without client = %q exit %d", stderr.String(), code)
	}
	markInstalled(t, home, "gemini")
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "gemini", "create"}, &stdout, &stderr, Options{
		Home:       home,
		IsTerminal: func() bool { return false },
	})
	if code != 2 || strings.Contains(stderr.String(), "config file not found") || !strings.Contains(stderr.String(), "switch <codex|claude|gemini|grok> create") {
		t.Fatalf("create usage = %q exit %d", stderr.String(), code)
	}
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "nope"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || stderr.String() != "unknown config: nope\n" {
		t.Fatalf("unknown mode exit = %d, stderr = %q", code, stderr.String())
	}
}

func TestSwitchImportLiveAndCreateAPIAccount(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini", "claude", "codex", "grok")
	mustWriteFile(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=live\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "import", "gemini", "live"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "imported gemini/live\n" {
		t.Fatalf("import live = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "gemini", "live", ".env"), "GEMINI_API_KEY=live\n")
	assertRegularFile(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=live\n")

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "create", "claude", "direct"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-direct\n"),
		IsTerminal: func() bool { return false },
	})
	if strings.Contains(stdout.String(), "sk-direct") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "created claude/direct") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "direct", "settings.json"))
	if err != nil || !strings.Contains(string(saved), "sk-direct") || !strings.Contains(string(saved), "ANTHROPIC_API_KEY") {
		t.Fatal("saved claude field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("create wrote a live settings file")
	}
}

func TestSwitchCreatePromptsForAccountFields(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude", "gemini", "grok")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "create", "claude", "relay"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("中转\nhttps://relay.example\nclaude-sonnet\nsk-prompt-secret\n"),
		IsTerminal: func() bool { return true },
	})
	if strings.Contains(stdout.String(), "sk-prompt-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "description: ") || !strings.Contains(stderr.String(), "endpoint: ") || !strings.Contains(stderr.String(), "model: ") || !strings.Contains(stderr.String(), "API key: ") {
		t.Fatalf("prompts = %q", stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "relay", "settings.json"))
	if err != nil || !strings.Contains(string(saved), "https://relay.example") || !strings.Contains(string(saved), "claude-sonnet") || !strings.Contains(string(saved), "sk-prompt-secret") || !strings.Contains(string(saved), "ANTHROPIC_AUTH_TOKEN") {
		t.Fatal("saved field mismatch")
	}
	meta, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "claude", "relay", "meta.json"))
	if err != nil || !strings.Contains(string(meta), "中转") {
		t.Fatal("meta field mismatch")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "create", "gemini", "studio"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\nhttps://gemini.example\ngemini-2.5-flash\nsk-gemini-prompt\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || !strings.Contains(stderr.String(), "endpoint: ") || !strings.Contains(stderr.String(), "model: ") || !strings.Contains(stderr.String(), "description: ") {
		t.Fatalf("gemini prompts = %q exit %d stdout %q", stderr.String(), code, stdout.String())
	}
	geminiSaved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", "settings.json"))
	if err != nil || !strings.Contains(string(geminiSaved), "gemini-2.5-flash") {
		t.Fatal("gemini settings field mismatch")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "create", "grok", "build"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n\n\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 2 || !strings.Contains(stderr.String(), "Model is required") {
		t.Fatalf("grok prompts = %q exit %d", stderr.String(), code)
	}
}

func TestSwitchClientFirstCreatePromptsForName(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "gemini", "create"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("studio\n\nhttps://gemini.example\ngemini-2.5-flash\nsk-gemini-named\n"),
		IsTerminal: func() bool { return true },
	})
	if strings.Contains(stdout.String(), "sk-gemini-named") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "created gemini/studio") {
		t.Fatalf("create = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "name: ") || !strings.Contains(stderr.String(), "description: ") || !strings.Contains(stderr.String(), "endpoint: ") || !strings.Contains(stderr.String(), "model: ") {
		t.Fatalf("prompts = %q", stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", ".env"))
	if err != nil || !strings.Contains(string(saved), "sk-gemini-named") {
		t.Fatal("saved field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("create wrote a live settings file")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "gemini", "create"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 2 || !strings.Contains(stderr.String(), "the name cannot be empty") {
		t.Fatalf("empty name = %q exit %d", stderr.String(), code)
	}
}

func TestSwitchShowAndEditCommands(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "gemini")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "show"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "acm switch show") {
		t.Fatalf("show usage = %q exit %d", stderr.String(), code)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "create", "gemini", "studio"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-edit-secret\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 {
		t.Fatalf("create = %q %q", stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "show", "gemini", "studio"}, &stdout, &stderr, Options{Home: home})
	if strings.Contains(stdout.String(), "sk-edit-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "key: set") {
		t.Fatalf("show = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "edit", "gemini", "studio", "--api-key"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("sk-next-secret\n"),
		IsTerminal: func() bool { return false },
	})
	if strings.Contains(stdout.String(), "sk-next-secret") {
		t.Fatalf("exit %d field stdout", code)
	}
	if code != 0 || !strings.Contains(stdout.String(), "updated gemini/studio") {
		t.Fatalf("edit = %q exit %d stderr %q", stdout.String(), code, stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "studio", ".env"))
	if err != nil || !strings.Contains(string(saved), "sk-next-secret") || strings.Contains(string(saved), "sk-edit-secret") {
		t.Fatal("edited env field mismatch")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatal("edit wrote a live gemini directory")
	}
}

func TestSwitchMoveCommand(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk\"}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "add", "codex", "work", "--description", "Kept"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatal(stderr.String())
	}
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "codex", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatal(stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "mv", "codex", "work", "desk"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "renamed codex/work desk\n" || stderr.String() != "" {
		t.Fatalf("mv = %d %q %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "rename", "codex", "desk", "work"}, &stdout, &stderr, Options{Home: home})
	if code != 2 || !strings.Contains(stderr.String(), "usage: acm switch [") {
		t.Fatalf("rename = %d %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "codex", "desk")); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyDriftRefusesNonInteractiveSwitch(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	const saved = "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"xhigh\"\n"
	const live = "model = \"gpt-test-b\"\nmodel_reasoning_effort = \"high\"\n"
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), saved, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), "model = \"gpt-5\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-chat\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), live, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "active.json"), "{\"codex\":\"apikey\"}\n", 0o600)
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "codex", "chatgpt"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader(""),
		IsTerminal: func() bool { return false },
	})
	if code != 1 || !strings.Contains(stdout.String(), "Cancelled. Nothing was changed.") {
		t.Fatalf("switch = %d %q %q", code, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml")); err != nil || string(got) != live {
		t.Fatalf("config.toml = %q %v", got, err)
	}
}

func TestSwitchHelpListsCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"help"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "switch") || strings.Contains(stdout.String(), "Copy, compare") {
		t.Fatalf("help = %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "acm switch field ") || !strings.Contains(stdout.String(), "acm switch mv ") {
		t.Fatalf("help has no switch field or mv example: %q", stdout.String())
	}
	if usage, ok := core.Usage("switch"); !ok || !strings.Contains(usage, "restore|field|mv]") {
		t.Fatalf("switch usage = %q", usage)
	}
}

func TestSwitchRestoreWithoutAppliedRecord(t *testing.T) {
	for _, scenario := range []string{"missing", "corrupt", "empty name", "never applied"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			live := filepath.Join(home, ".claude", "settings.json")
			const edited = "{\"model\":\"edited\"}\n"
			mustWriteFile(t, live, edited, 0o600)
			args := []string{"switch", "restore"}
			if scenario != "never applied" {
				mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "a", "settings.json"), "{\"model\":\"saved\"}\n", 0o600)
				mustWriteFile(t, filepath.Join(home, ".acm", "active.json"), "{\"claude\":\"a\"}\n", 0o600)
				applied := filepath.Join(home, ".acm", "applied", "claude")
				mustWriteFile(t, filepath.Join(applied, "name"), "a\n", 0o600)
				switch scenario {
				case "corrupt":
					mustWriteFile(t, filepath.Join(applied, "stack.json"), "{", 0o600)
				case "empty name":
					mustWriteFile(t, filepath.Join(applied, "stack.json"), `{"name":"","covered":{},"seen":{}}`, 0o600)
				}
				args = append(args, "claude")
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader("y\n")})
			if scenario == "missing" {
				// No stack.json next to a name is a pre-stack install. A live
				// account field that differs from the saved config is an
				// unsaved edit, and confirming restore puts the saved value back.
				if code != 0 || !strings.Contains(stdout.String(), "edited → saved") {
					t.Errorf("restore exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
				}
				assertRegularFile(t, live, "{\"model\":\"saved\"}\n")
				return
			}
			if code != 1 || !strings.Contains(stderr.String(), "no record of the last applied values") {
				t.Errorf("restore exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
			}
			assertRegularFile(t, live, edited)
		})
	}
}

func TestSwitchSaveWarnsAboutReplacingAuthFiles(t *testing.T) {
	for _, scenario := range []struct{ client, file, settings string }{
		{"codex", "auth.json", "config.toml"},
		{"grok", "auth.json", "config.toml"},
		{"gemini", "oauth_creds.json", "settings.json"},
	} {
		t.Run(scenario.client, func(t *testing.T) {
			home := t.TempDir()
			markInstalled(t, home, scenario.client)
			configs := filepath.Join(home, ".acm", "configs", scenario.client)
			saved := filepath.Join(configs, "a", scenario.file)
			live := filepath.Join(home, "."+scenario.client, scenario.file)
			const before = "{\"tokens\":{\"access_token\":\"original\",\"refresh_token\":\"never-print-this\"}}\n"
			const after = "{\"tokens\":{\"access_token\":\"replacement-secret\"}}\n"
			content := "model = \"saved\"\n"
			if scenario.client == "gemini" {
				content = "{\"model\":{\"name\":\"saved\"}}\n"
			}
			for _, name := range []string{"a", "b"} {
				mustWriteFile(t, filepath.Join(configs, name, scenario.settings), content, 0o600)
				mustWriteFile(t, filepath.Join(configs, name, scenario.file), before, 0o600)
			}
			var stdout, stderr bytes.Buffer
			run := func(stdin string, args ...string) int {
				stdout.Reset()
				stderr.Reset()
				return RunWithOptions(append([]string{"switch"}, args...), &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin)})
			}
			if code := run("", scenario.client, "a"); code != 0 {
				t.Fatalf("switch exit = %d, stderr = %q", code, stderr.String())
			}
			mustWriteFile(t, live, after, 0o600)
			checkWarning := func(output string) {
				t.Helper()
				if !strings.Contains(output, scenario.file+" is replaced as a whole file") || strings.Contains(output, "never-print-this") || strings.Contains(output, "replacement-secret") {
					t.Errorf("auth warning = %q", output)
				}
			}
			if code := run("", "diff", scenario.client, "a"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stdout.String())
			if code := run("\n", "apply", scenario.client, "a"); code != 1 {
				t.Fatal(stderr.String())
			}
			checkWarning(stdout.String())
			assertRegularFile(t, saved, before)
			if code := run("\n", scenario.client, "b"); code != 1 {
				t.Fatal(stderr.String())
			}
			checkWarning(stderr.String())
			assertRegularFile(t, saved, before)
			if code := run("1\n", "apply", scenario.client, "a"); code != 0 {
				t.Fatal(stderr.String())
			}
			checkWarning(stdout.String())
			assertRegularFile(t, saved, after)
		})
	}
}

func TestSwitchAddAndRemoveConfig(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "proxy-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "proxy-config\n", 0o600)
	liveAuth := filepath.Join(home, ".codex", "auth.json")
	before, err := os.ReadFile(liveAuth)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "add", "codex", "proxy", "--description", "another API"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "added codex/proxy\n" {
		t.Fatalf("add exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	after, err := os.ReadFile(liveAuth)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("add changed live auth: %q %v", after, err)
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "codex", "proxy", "auth.json"), "proxy-auth\n")

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "add", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "error: config already exists:") {
		t.Fatalf("duplicate exit = %d, stderr = %q", code, stderr.String())
	}
	assertRegularFile(t, filepath.Join(home, ".acm", "configs", "codex", "proxy", "auth.json"), "proxy-auth\n")

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || !strings.Contains(stdout.String(), "Switched to proxy") {
		t.Fatalf("switch added config stdout = %q, exit = %d, stderr = %q", stdout.String(), code, stderr.String())
	}

	source := t.TempDir()
	mustWriteFile(t, filepath.Join(source, "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://fourth\"}}\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "add", "claude", "fourth", "--from", source, "--description", "fourth API"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "added claude/fourth\n" {
		t.Fatalf("add from dir exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://custom\"}}\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "claude", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "current config: unknown\n" {
		t.Fatalf("count stdout = %q, exit = %d", stdout.String(), code)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "rm", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || stdout.String() != "removed codex/proxy\n" {
		t.Fatalf("rm exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "codex", "proxy")); !os.IsNotExist(err) {
		t.Fatal("removed config directory still exists")
	}
	assertRegularFile(t, liveAuth, "proxy-auth\n")
	data, err := os.ReadFile(filepath.Join(home, ".acm", "active.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "proxy") {
		t.Fatal("active still names removed config")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "rm", "codex", "proxy"}, &stdout, &stderr, Options{Home: home})
	if code != 1 || !strings.Contains(stderr.String(), "error: config file not found:") {
		t.Fatalf("missing rm exit = %d, stderr = %q", code, stderr.String())
	}
	code = RunWithOptions([]string{"switch", "add", "codex", "status"}, &stdout, &stderr, Options{Home: home})
	if code != 2 {
		t.Fatalf("reserved name exit = %d, stderr = %q", code, stderr.String())
	}
}

func TestSwitchDiffApplyAndConflictConfirm(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"saved\"\nsandbox_mode = \"read-only\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model = \"saved\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "auth\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "meta.json"), "{}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "other", "config.toml"), "model = \"other\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "other", "auth.json"), "auth\n", 0o600)

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"switch", "diff"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }})
	if code != 1 || !strings.Contains(stderr.String(), "no config was selected") {
		t.Fatalf("diff guess exit = %d stderr = %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "apikey"}, &stdout, &stderr, Options{Home: home, IsTerminal: func() bool { return false }})
	if code != 0 {
		t.Fatalf("switch exit = %d stderr = %q", code, stderr.String())
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"live\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	stdout.Reset()
	code = RunWithOptions([]string{"switch", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("1\n"),
		IsTerminal: func() bool { return true },
	})
	if code != 0 || !strings.Contains(stdout.String(), "  1) Show changes") || !strings.Contains(stdout.String(), "  2) Save live changes") || !strings.Contains(stdout.String(), "  3) Restore the saved config") || !strings.Contains(stdout.String(), "current config changes:") || !strings.Contains(stdout.String(), "saved → live") || !strings.Contains(stdout.String(), "base changes:") {
		t.Fatalf("review menu = %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "apply", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("1\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 || !strings.Contains(stdout.String(), "saved codex/apikey") {
		t.Fatalf("apply = %q stderr = %q", stdout.String(), stderr.String())
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") || !strings.Contains(string(saved), "live") {
		t.Fatal("apply stored an untracked key")
	}
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"dirty\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "other"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 1 || !strings.Contains(stdout.String(), "Cancelled. Nothing was changed.") {
		t.Fatalf("conflict cancel = %d %q", code, stdout.String())
	}
	got, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(got), "model = \"dirty\"") {
		t.Fatal("cancelled conflict wrote the live file")
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"switch", "codex", "other"}, &stdout, &stderr, Options{
		Home:       home,
		Stdin:      strings.NewReader("n\n"),
		IsTerminal: func() bool { return false },
	})
	if code != 0 || !strings.Contains(stdout.String(), "Switched to other") {
		t.Fatalf("conflict take = %q stderr = %q", stdout.String(), stderr.String())
	}
}

func markInstalled(t *testing.T, home string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		link := filepath.Join(home, ".acm", "clients", id, "current")
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(link)
		if err := os.Symlink("1.0.0", link); err != nil {
			t.Fatal(err)
		}
	}
}

func seedSwitchConfigs(t *testing.T, home string) {
	t.Helper()
	seedSwitchAccount(t, home, "codex", "apikey", "relay.example", map[string]string{
		"auth.json":   "api-auth\n",
		"config.toml": "api-config\n",
	})
	seedSwitchAccount(t, home, "codex", "chatgpt", "ChatGPT account", map[string]string{
		"auth.json":   "chat-auth\n",
		"config.toml": "chat-config\n",
	})
	seedSwitchAccount(t, home, "claude", "claude", "Official Claude account", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://claude.example\"}}\n",
	})
	seedSwitchAccount(t, home, "claude", "relay", "relay.example", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://relay.example\"}}\n",
	})
	seedSwitchAccount(t, home, "claude", "work", "example provider", map[string]string{
		"settings.json": "{\"env\":{\"ANTHROPIC_BASE_URL\":\"https://work.example\"}}\n",
	})
}

func seedSwitchAccount(t *testing.T, home, client, name, description string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(home, ".acm", "configs", client, name)
	for file, body := range files {
		mustWriteFile(t, filepath.Join(dir, file), body, 0o600)
	}
	if description == "" {
		return
	}
	payload, err := json.Marshal(map[string]string{"description": description})
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dir, "meta.json"), string(payload)+"\n", 0o600)
}

func assertJSONFile(t *testing.T, path, want string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var left, right any
	if err := json.Unmarshal(got, &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatal(err)
	}
	var fields []string
	jsonDiffFields(left, right, "", &fields)
	if len(fields) > 0 {
		t.Fatalf("%s fields mismatch: %s", path, strings.Join(fields, ", "))
	}
}

func jsonDiffFields(left, right any, prefix string, out *[]string) {
	name := prefix
	if name == "" {
		name = "root"
	}
	switch got := left.(type) {
	case map[string]any:
		want, ok := right.(map[string]any)
		if !ok {
			*out = append(*out, name)
			return
		}
		seen := map[string]bool{}
		for key, value := range got {
			seen[key] = true
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			jsonDiffFields(value, want[key], next, out)
		}
		for key := range want {
			if seen[key] {
				continue
			}
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			*out = append(*out, next)
		}
	case []any:
		want, ok := right.([]any)
		if !ok || len(got) != len(want) {
			*out = append(*out, name)
			return
		}
		for i := range got {
			jsonDiffFields(got[i], want[i], fmt.Sprintf("%s[%d]", name, i), out)
		}
	default:
		if fmt.Sprint(left) != fmt.Sprint(right) {
			*out = append(*out, name)
		}
	}
}

func assertRegularFile(t *testing.T, path, want string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file: %v", path, info.Mode())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s content mismatch", path)
	}
}

func assertActive(t *testing.T, home, client, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".acm", "active.json"))
	if err != nil {
		t.Fatal(err)
	}
	var active map[string]string
	if err := json.Unmarshal(data, &active); err != nil {
		t.Fatal(err)
	}
	if active[client] != name {
		t.Fatalf("active %s mismatch", client)
	}
}

func TestListStaysOverviewAndDiffReadsLikeValues(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"high\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-old\"}\n", 0o600)
	config := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(config, "config.toml"), "model = \"gpt-test-a\"\nmodel_reasoning_effort = \"high\"\n", 0o600)
	mustWriteFile(t, filepath.Join(config, "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-old\"}\n", 0o600)
	runExit := func(want int, stdin string, args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return false }})
		if code != want {
			t.Fatalf("%v exit %d stderr %q", args, code, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	run := func(stdin string, args ...string) (string, string) {
		t.Helper()
		return runExit(0, stdin, args...)
	}
	run("", "switch", "codex", "apikey")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-test-b\"\nmodel_reasoning_effort = \"xhigh\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-test-new\"}\n", 0o600)

	list, _ := run("", "list", "codex")
	if list != "codex  apikey (current config changed)\n  -> apikey\n" {
		t.Fatalf("list = %q", list)
	}
	diff, _ := run("", "switch", "diff", "codex")
	wantDiff := "current config changes:\n" +
		"  auth.json         changed\n" +
		"  model             gpt-test-a → gpt-test-b\n" +
		"  reasoning effort  high → xhigh\n" +
		"base changes:\n" +
		"  (none)\n"
	if diff != wantDiff {
		t.Fatalf("diff =\n%s\nwant\n%s", diff, wantDiff)
	}
	apply, applyMenu := runExit(1, "\n", "switch", "apply", "codex")
	if apply != wantDiff+"Cancelled. Nothing was changed.\n" {
		t.Fatalf("apply preview =\n%s", apply)
	}
	if applyMenu != "1) Merge into the current config\nEnter numbers separated by spaces. Enter cancels: " {
		t.Fatalf("apply menu = %q", applyMenu)
	}
	restore, _ := runExit(1, "\n", "switch", "restore", "codex")
	wantRestore := "Restore codex/apikey. These live changes will be discarded (current value → restored):\n" +
		"  auth.json         changed\n" +
		"  model             gpt-test-b → gpt-test-a\n" +
		"  reasoning effort  xhigh → high\n" +
		"The live files are backed up first.\n" +
		"Cancelled. Nothing was changed.\n"
	if restore != wantRestore {
		t.Fatalf("restore preview =\n%s\nwant\n%s", restore, wantRestore)
	}
	for _, out := range []string{list, diff, apply, restore} {
		if strings.Contains(out, "sk-test") || strings.Contains(out, " = ") {
			t.Fatalf("output leaked a secret or raw TOML: %q", out)
		}
	}
}

func TestSwitchApplyOffersNoAdoptionForCodexClientState(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "auth\n", 0o600)
	codex := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(codex, "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(codex, "auth.json"), "auth\n", 0o600)
	run := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return false }})
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("", "switch", "codex", "apikey"); code != 0 {
		t.Fatalf("switch codex stderr %q", stderr)
	}
	state := "model = \"a\"\n\n[projects.\"/a\"]\ntrust_level = \"trusted\"\n\n[tui]\nshow_tooltips = false\n"
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), state, 0o600)
	want := "current config changes:\n  (none)\nbase changes:\n  (none)\n"
	code, stdout, stderr := run("", "switch", "diff", "codex")
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("diff = %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr = run("1\n", "switch", "apply", "codex")
	if code != 0 || stdout != want+"Nothing to save.\n" || stderr != "" {
		t.Fatalf("apply = %d %q %q", code, stdout, stderr)
	}
	saved, err := os.ReadFile(filepath.Join(codex, "config.toml"))
	if err != nil || string(saved) != "model = \"a\"\n" {
		t.Fatalf("apply touched the saved config: %q", saved)
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || string(live) != state {
		t.Fatalf("apply touched the live file: %q", live)
	}
}

func TestSwitchApplyOffersOnlyChangedGroupsAndClaudeLabelsCarrySource(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex", "claude")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), "auth\n", 0o600)
	codex := filepath.Join(home, ".acm", "configs", "codex", "apikey")
	mustWriteFile(t, filepath.Join(codex, "config.toml"), "model = \"a\"\n", 0o600)
	mustWriteFile(t, filepath.Join(codex, "auth.json"), "auth\n", 0o600)
	claude := filepath.Join(home, ".acm", "configs", "claude", "work")
	mustWriteFile(t, filepath.Join(claude, "settings.json"), "{\"model\":\"opus\",\"env\":{\"ANTHROPIC_MODEL\":\"relay-a\"}}\n", 0o600)
	run := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return false }})
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("", "switch", "codex", "apikey"); code != 0 {
		t.Fatalf("switch codex stderr %q", stderr)
	}

	code, stdout, stderr := run("\n", "switch", "apply", "codex")
	if code != 0 || stdout != "current config changes:\n  (none)\nbase changes:\n  (none)\nNothing to save.\n" || stderr != "" {
		t.Fatalf("clean apply = %d %q %q", code, stdout, stderr)
	}

	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"a\"\nsandbox_mode = \"workspace-write\"\n", 0o600)
	code, stdout, stderr = run("2\n", "switch", "apply", "codex")
	wantUntracked := "current config changes:\n  (none)\nbase changes:\n  sandbox  (none) → workspace-write\n"
	if code != 2 || stdout != wantUntracked || !strings.Contains(stderr, "Change the base") || !strings.Contains(stderr, "no change was accepted") {
		t.Fatalf("hidden option accepted = %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr = run("1\n", "switch", "apply", "codex")
	if code != 0 || stdout != wantUntracked+"saved codex/apikey\n" {
		t.Fatalf("untracked apply = %d %q %q", code, stdout, stderr)
	}
	saved, err := os.ReadFile(filepath.Join(codex, "config.toml"))
	if err != nil || strings.Contains(string(saved), "sandbox_mode") {
		t.Fatalf("base change was saved into the config: %q", saved)
	}

	if code, _, stderr := run("", "switch", "claude", "work"); code != 0 {
		t.Fatalf("switch claude stderr %q", stderr)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), "{\"model\":\"sonnet\",\"env\":{\"ANTHROPIC_MODEL\":\"relay-b\"}}\n", 0o600)
	code, stdout, stderr = run("", "switch", "diff", "claude")
	wantClaude := "current config changes:\n" +
		"  model (env)       relay-a → relay-b\n" +
		"  model (settings)  opus → sonnet\n" +
		"base changes:\n" +
		"  (none)\n"
	if code != 0 || stdout != wantClaude {
		t.Fatalf("claude diff = %d\n%s\nwant\n%s\nstderr %q", code, stdout, wantClaude, stderr)
	}
	code, stdout, _ = run("\n", "switch", "restore", "claude")
	wantRestore := "Restore claude/work. These live changes will be discarded (current value → restored):\n" +
		"  model (env)       relay-b → relay-a\n" +
		"  model (settings)  sonnet → opus\n" +
		"The live files are backed up first.\n" +
		"Cancelled. Nothing was changed.\n"
	if code != 1 || stdout != wantRestore {
		t.Fatalf("claude restore = %d\n%s\nwant\n%s", code, stdout, wantRestore)
	}
}

func TestSwitchCancelExitsNonZero(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	live := filepath.Join(home, ".claude", "settings.json")
	configs := filepath.Join(home, ".acm", "configs", "claude")
	mustWriteFile(t, live, "{\"theme\":\"dark\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(configs, "a", "settings.json"), "{\"model\":\"ma\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(configs, "b", "settings.json"), "{\"model\":\"mb\"}\n", 0o600)
	run := func(stdin string, args ...string) (int, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(append([]string{"switch"}, args...), &stdout, &stderr, Options{Home: home, Stdin: strings.NewReader(stdin), IsTerminal: func() bool { return false }})
		return code, stdout.String() + stderr.String()
	}
	if code, out := run("", "claude", "a"); code != 0 {
		t.Fatalf("switch = %d %q", code, out)
	}
	edited := "{\"theme\":\"dark\",\"model\":\"edited\"}\n"
	mustWriteFile(t, live, edited, 0o600)
	for _, c := range []struct {
		name  string
		stdin string
		args  []string
	}{
		{"switch without input", "", []string{"claude", "b"}},
		{"switch cancelled", "\n", []string{"claude", "b"}},
		{"apply cancelled", "\n", []string{"apply", "claude"}},
		{"restore cancelled", "\n", []string{"restore", "claude"}},
		{"edit conflict cancelled", "\n", []string{"edit", "claude", "a", "--model", "new"}},
		{"edit conflict kept live", "k\n", []string{"edit", "claude", "a", "--model", "new"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out := run(c.stdin, c.args...)
			if code != 1 || (!strings.Contains(out, "Nothing was changed") && !strings.Contains(out, "did not apply")) {
				t.Fatalf("exit = %d, output = %q", code, out)
			}
			assertRegularFile(t, live, edited)
		})
	}
}
