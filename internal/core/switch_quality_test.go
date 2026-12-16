package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestClaudeSwitchRewritesConflictingPatchFromSettings(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "claude", "relay")
	mustWrite(t, filepath.Join(dir, "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"real-token\"}}\n")
	mustWrite(t, filepath.Join(dir, "patch.json"), "{\"knownKeys\":[\"model\",\"env.ANTHROPIC_AUTH_TOKEN\"],\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"stale-token\"}}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"old-token\"}}\n")

	text, err := ApplySwitch(home, "claude", "relay")
	if err != nil || !bytes.Contains([]byte(text), []byte("Switched to relay")) {
		t.Fatal("switch did not apply settings.json")
	}
	live := mustRead(t, filepath.Join(home, ".claude", "settings.json"))
	if bytes.Contains(live, []byte("stale-token")) || !bytes.Contains(live, []byte("real-token")) || !bytes.Contains(live, []byte("Bash")) {
		t.Fatal("live field env.ANTHROPIC_AUTH_TOKEN was not taken from settings.json")
	}
	patch := mustRead(t, filepath.Join(dir, "patch.json"))
	if bytes.Contains(patch, []byte("stale-token")) || !bytes.Contains(patch, []byte("real-token")) {
		t.Fatal("patch.json field env.ANTHROPIC_AUTH_TOKEN was not rewritten")
	}

	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash\"]},\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"real-token\"}}\n")
	mustWrite(t, filepath.Join(dir, "patch.json"), "{\"knownKeys\":[\"env.ANTHROPIC_AUTH_TOKEN\"],\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"stale-token\"}}\n")
	text, err = ApplySwitch(home, "claude", "relay")
	if err != nil || text != "Already on relay." {
		t.Fatal("matching settings.json was not treated as the current account")
	}
	live = mustRead(t, filepath.Join(home, ".claude", "settings.json"))
	if bytes.Contains(live, []byte("stale-token")) || !bytes.Contains(live, []byte("real-token")) {
		t.Fatal("current-account check wrote patch.json into settings.json")
	}
	patch = mustRead(t, filepath.Join(dir, "patch.json"))
	if bytes.Contains(patch, []byte("stale-token")) {
		t.Fatal("current-account check left a conflicting patch.json")
	}
}

func TestClaudeAPIKeyHelperIsIdentity(t *testing.T) {
	home := t.TempDir()
	left := filepath.Join(home, ".acm", "configs", "claude", "left")
	right := filepath.Join(home, ".acm", "configs", "claude", "right")
	mustWrite(t, filepath.Join(left, "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"same-token\"},\"apiKeyHelper\":\"helper-left\"}\n")
	mustWrite(t, filepath.Join(right, "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"same-token\"},\"apiKeyHelper\":\"helper-right\"}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"same-token\"},\"apiKeyHelper\":\"helper-right\"}\n")

	status, err := statusLine(home, "claude")
	if err != nil || status != "current config: unknown" {
		t.Fatal("status guessed an account before a switch")
	}
	if _, err := ApplySwitch(home, "claude", "left"); err != nil {
		t.Fatal("switch failed")
	}
	live := mustRead(t, filepath.Join(home, ".claude", "settings.json"))
	if !bytes.Contains(live, []byte("helper-left")) || bytes.Contains(live, []byte("helper-right")) {
		t.Fatal("live field apiKeyHelper was not replaced")
	}
}

func TestAccountReadErrorsFailWithoutActiveRecord(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm", "configs", "claude", "relay")
	mustWrite(t, filepath.Join(dir, "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"real-token\"}}\n")

	status, err := statusLine(home, "claude")
	if err != nil || status != "current config: not configured" {
		t.Fatal("missing settings.json was not empty")
	}

	live := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(live, 0o700); err != nil {
		t.Fatal("setup failed")
	}
	assertAccountReadFailure(t, home, "relay")
	if err := os.Remove(live); err != nil {
		t.Fatal("cleanup failed")
	}

	t.Run("unreadable POSIX mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("chmod does not revoke read access on Windows")
		}
		mustWrite(t, live, "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"old-token\"}}\n")
		if err := os.Chmod(live, 0); err != nil {
			t.Fatal("setup failed")
		}
		t.Cleanup(func() {
			if err := os.Chmod(live, 0o600); err != nil {
				t.Error(err)
			}
		})
		assertAccountReadFailure(t, home, "relay")
	})

	mustWrite(t, live, "{\n")
	assertAccountReadFailure(t, home, "relay")
}

func TestExportTabAssignmentIsRemovedWhenAbsent(t *testing.T) {
	home := t.TempDir()
	full := filepath.Join(home, ".acm", "configs", "gemini", "full")
	plain := filepath.Join(home, ".acm", "configs", "gemini", "plain")
	mustWrite(t, filepath.Join(full, ".env"), "KEEP=1\nexport\tGEMINI_API_KEY=secret-token\n")
	mustWrite(t, filepath.Join(plain, ".env"), "KEEP=1\n")
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "KEEP=1\n")

	if _, err := ApplySwitch(home, "gemini", "full"); err != nil {
		t.Fatal("gemini switch failed")
	}
	text, err := ApplySwitch(home, "gemini", "plain")
	if err != nil || !bytes.Contains([]byte(text), []byte("Switched to plain")) {
		t.Fatal("gemini switch failed")
	}
	env := mustRead(t, filepath.Join(home, ".gemini", ".env"))
	if bytes.Contains(env, []byte("GEMINI_API_KEY")) || bytes.Contains(env, []byte("secret-token")) || !bytes.Contains(env, []byte("KEEP=1")) {
		t.Fatal("baseline key stayed after the account dropped it")
	}
}

func TestLineBasedAccountFilesRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, client, file, original, alternate, changed, added string
	}{
		{"two dotenv keys", "gemini", ".env",
			"GEMINI_API_KEY=work\nGOOGLE_GEMINI_BASE_URL=https://work.example\n",
			"GEMINI_API_KEY=relay\nGOOGLE_CLOUD_PROJECT=fixture\n", "GEMINI_API_KEY=relay", "GOOGLE_CLOUD_PROJECT=fixture"},
		{"dotenv removed middle line", "gemini", ".env",
			"GEMINI_API_KEY=work\n# endpoint\nGOOGLE_GEMINI_BASE_URL=https://work.example\r\nKEEP=local\n",
			"GEMINI_API_KEY=relay\nGOOGLE_CLOUD_PROJECT=fixture\n", "GEMINI_API_KEY=relay", "GOOGLE_CLOUD_PROJECT=fixture"},
		{"dotenv removed unterminated line", "gemini", ".env",
			"GEMINI_API_KEY=work\r\nKEEP=local\r\nGOOGLE_GEMINI_BASE_URL=https://work.example",
			"GEMINI_API_KEY=relay\nGOOGLE_CLOUD_PROJECT=fixture\n", "GEMINI_API_KEY=relay", "GOOGLE_CLOUD_PROJECT=fixture"},
		{"dotenv comments and blanks", "gemini", ".env",
			"# credentials\r\nexport GEMINI_API_KEY=work\r\n\r\nKEEP=local\r\n# endpoint\r\nGOOGLE_GEMINI_BASE_URL=https://work.example\r\n\r\n",
			"GEMINI_API_KEY=relay\nGOOGLE_CLOUD_PROJECT=fixture\n", "GEMINI_API_KEY=relay", "GOOGLE_CLOUD_PROJECT=fixture"},
		{"dotenv without final newline", "gemini", ".env",
			"# credentials\nGEMINI_API_KEY=work\n\nKEEP=local",
			"GEMINI_API_KEY=relay\nGOOGLE_CLOUD_PROJECT=fixture\n", "GEMINI_API_KEY=relay", "GOOGLE_CLOUD_PROJECT=fixture"},
		{"codex TOML", "codex", "config.toml",
			"# configuration\nmodel = 'work' # keep this comment\n\nsandbox_mode = 'read-only'\n\n[features]\nfixture = true\n\n# local note\n",
			"model = 'relay'\n\n[model_providers.relay]\nname = 'fixture'\n", "model = 'relay'", "[model_providers.relay]"},
		{"grok TOML", "grok", "config.toml",
			"# configuration\ntheme = 'dark'\n\n[models]\n# model\ndefault = 'work' # keep this comment\n\n[ui]\ncompact_mode = false\n\n# local note\n",
			"[models]\ndefault = 'relay'\n\n[endpoints]\nmodels_base_url = 'https://relay.example'\n", "default = 'relay'", "[endpoints]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := t.TempDir(), t.TempDir()
			liveDir := filepath.Join(home, "."+tc.client)
			live := filepath.Join(liveDir, tc.file)
			mustWrite(t, live, tc.original)
			mustWrite(t, filepath.Join(source, tc.file), tc.alternate)
			if tc.client == "codex" || tc.client == "grok" {
				mustWrite(t, filepath.Join(liveDir, "auth.json"), "{}\n")
				mustWrite(t, filepath.Join(source, "auth.json"), "{}\n")
			}
			if _, err := SwitchAdd(home, tc.client, "work", "", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := SwitchAdd(home, tc.client, "relay", "", source); err != nil {
				t.Fatal(err)
			}
			sequence := []string{"work", "relay", "work"}
			if tc.name == "two dotenv keys" || strings.HasPrefix(tc.name, "dotenv removed") {
				// With an adopted config the original endpoint is removed on
				// the switch away, then reinserted when switching back.
				mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
				sequence = []string{"relay", "work"}
			}
			for _, name := range sequence {
				if _, err := ApplySwitch(home, tc.client, name); err != nil {
					t.Fatal(err)
				}
				got := string(mustRead(t, live))
				if name == "relay" {
					if !strings.Contains(got, tc.changed) || !strings.Contains(got, tc.added) {
						t.Fatalf("alternate values missing from %q", got)
					}
					if (tc.name == "two dotenv keys" || strings.HasPrefix(tc.name, "dotenv removed")) &&
						strings.Contains(got, "GOOGLE_GEMINI_BASE_URL") {
						t.Fatal("the outgoing endpoint was retained")
					}
				} else if got != tc.original {
					t.Fatalf("live bytes = %q, want %q", got, tc.original)
				}
				if tc.client == "codex" && string(mustRead(t, filepath.Join(liveDir, ".mode"))) != name+"\n" {
					t.Fatalf(".mode does not match %q", name)
				}
			}
		})
	}
}

func TestGeminiSwitchRejectsUnsupportedEnvBeforeWrites(t *testing.T) {
	for _, test := range []struct {
		name, content, hint string
	}{
		{"multiline", "# fixture\nKEEP=\"first\nGEMINI_API_KEY=inside\nlast\"\n", "Put the quoted value on one line"},
		{"duplicate", "GEMINI_API_KEY=first\nexport GEMINI_API_KEY=second\n", "Keep one assignment"},
	} {
		for _, where := range []string{"live", "saved"} {
			t.Run(test.name+"/"+where, func(t *testing.T) {
				home := t.TempDir()
				live := filepath.Join(home, ".gemini")
				saved := switchConfigDir(home, "gemini", "work")
				envs := map[string]string{live: "GEMINI_API_KEY=base\n", saved: "GEMINI_API_KEY=work\n"}
				dir := map[string]string{"live": live, "saved": saved}[where]
				envs[dir] = test.content
				for dir, content := range envs {
					mustWrite(t, filepath.Join(dir, ".env"), content)
					mustWrite(t, filepath.Join(dir, "settings.json"), "{}\n")
				}
				_, err := ApplySwitch(home, "gemini", "work")
				if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, ".env")+":2") || !strings.Contains(err.Error(), test.hint) {
					t.Fatalf("unexpected validation result: %v", err)
				}
				for dir, content := range envs {
					if string(mustRead(t, filepath.Join(dir, ".env"))) != content ||
						string(mustRead(t, filepath.Join(dir, "settings.json"))) != "{}\n" {
						t.Fatal("environment or settings changed on validation failure")
					}
				}
				if stackCurrentName(home, "gemini") != "" {
					t.Fatal("invalid input established an applied record")
				}
			})
		}
	}
}

func TestIdenticalSwitchPreservesFileIdentity(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", ".env")
	mustWrite(t, path, "GEMINI_API_KEY=work\r\nKEEP=local")
	stamp := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchAdd(home, "gemini", "work", "", ""); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) ||
		stackCurrentName(home, "gemini") != "work" || readBaselineName(home, "gemini") != "work" {
		t.Fatalf("identical switch rewrote the live file or omitted the applied record: %v", err)
	}
}

func TestEndpointRedactionAlsoCoversTOMLTableRows(t *testing.T) {
	change := accountChange{
		File: "config.toml", Key: "model_providers.relay",
		From: "[model_providers.relay]\nbase_url = 'https://fixture-user:fixture-password@relay.example/v1?token=fixture-query'\n",
		To:   "[model_providers.relay]\nbase_url = 'https://relay.example/v2?token=fixture-query'\n",
	}
	for _, text := range append(changeLines([]accountChange{change}), change.displayValue(change.From), change.displayValue(change.To)) {
		if !strings.Contains(text, "relay.example") || strings.Contains(text, "fixture-") {
			t.Fatal("TOML table output failed to redact an endpoint")
		}
	}
}

func TestCodexSwitchRestoresFilesAfterAuthWrite(t *testing.T) {
	cases := []struct {
		name  string
		fail  int
		setup func(t *testing.T, home string)
	}{
		{name: "config", fail: 1},
		{name: "mode", fail: 2},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, ".acm", "configs", "codex", "apikey")
			mustWrite(t, filepath.Join(dir, "auth.json"), `{"token":"saved-auth"}`)
			mustWrite(t, filepath.Join(dir, "config.toml"), "model = \"saved\"\n")
			mustWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"token":"live-auth"}`)
			mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"live\"\n")
			mustWrite(t, filepath.Join(home, ".codex", ".mode"), "old\n")
			if test.setup != nil {
				test.setup(t, home)
			}
			if test.fail > 0 {
				calls := 0
				previous := atomicBeforeRename
				atomicBeforeRename = func(path string) error {
					if filepath.Dir(path) == filepath.Join(home, ".codex") {
						calls++
						if calls == test.fail {
							return errors.New("write failed")
						}
					}
					return nil
				}
				t.Cleanup(func() { atomicBeforeRename = previous })
			}
			if _, err := ApplySwitch(home, "codex", "apikey"); err == nil {
				t.Fatal("switch succeeded")
			}
			if string(mustRead(t, filepath.Join(home, ".codex", "auth.json"))) != `{"token":"live-auth"}` {
				t.Fatal("auth.json was not restored")
			}
			if string(mustRead(t, filepath.Join(home, ".codex", "config.toml"))) != "model = \"live\"\n" {
				t.Fatal("config.toml was not restored")
			}
			if string(mustRead(t, filepath.Join(home, ".codex", ".mode"))) != "old\n" {
				t.Fatal(".mode was not restored")
			}
			if test.name != "active" {
				if _, err := os.Stat(filepath.Join(home, ".acm", "active.json")); !os.IsNotExist(err) {
					t.Fatal("active.json was written")
				}
			}
		})
	}
}

func TestAccountNameDelimiterDoesNotLookAmbiguous(t *testing.T) {
	home := t.TempDir()
	named := filepath.Join(home, ".acm", "configs", "claude", "a、b")
	other := filepath.Join(home, ".acm", "configs", "claude", "other")
	body := "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"same-token\"}}\n"
	mustWrite(t, filepath.Join(named, "settings.json"), body)
	mustWrite(t, filepath.Join(other, "settings.json"), "{\"env\":{\"ANTHROPIC_AUTH_TOKEN\":\"other-token\"}}\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), body)

	if _, err := ApplySwitch(home, "claude", "a、b"); err != nil {
		t.Fatal(err)
	}
	status, err := statusLine(home, "claude")
	if err != nil || status != "current config: a、b" {
		t.Fatal("status treated one delimited name as several accounts")
	}
}

func assertAccountReadFailure(t *testing.T, home, name string) {
	t.Helper()
	if _, err := statusLine(home, "claude"); err == nil {
		t.Fatal("status accepted an unreadable account file")
	}
	if _, err := ApplySwitch(home, "claude", name); err == nil {
		t.Fatal("switch accepted an unreadable account file")
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "active.json")); !os.IsNotExist(err) {
		t.Fatal("active.json was written")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("read failed")
	}
	return data
}

func mustConfigs(t *testing.T, home, client string) []SwitchConfig {
	t.Helper()
	configs, err := SwitchConfigs(home, client)
	if err != nil {
		t.Fatal("list failed")
	}
	return configs
}
