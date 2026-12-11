package core

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestRollbackLauncherAcceptsActiveReinstall(t *testing.T) {
	home := t.TempDir()
	const id, version = "gemini", "1.2.3"
	runtime := ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, version, dest string) error {
		if err := os.WriteFile(filepath.Join(dest, "launcher"), []byte("#!/bin/sh\nprintf 'fixture launcher\\n'\n"), 0o755); err != nil {
			return err
		}
		return os.Symlink("launcher", filepath.Join(dest, id))
	}}
	if _, err := InstallManagedClient(home, id, version, runtime); err != nil {
		t.Fatal(err)
	}
	if err := PinManagedClient(home, id, version); err != nil {
		t.Fatal(err)
	}
	if _, err := ReinstallManagedClient(home, id, version, runtime); err != nil {
		t.Fatal(err)
	}
	link := currentLink(home, id)
	pre6Shim := filepath.Join(home, "fixture-pre6-shim")
	if err := os.WriteFile(pre6Shim, []byte(`#!/bin/sh
set -eu
client="$1"
version=$(readlink "$client/current")
case "$version" in
  ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*|*..*|*.|[Cc][Uu][Rr][Rr][Ee][Nn][Tt]|[Cc][Uu][Rr][Rr][Ee][Nn][Tt].[Tt][Mm][Pp]|[Pp][Ii][Nn]) exit 126 ;;
esac
[ -d "$client/$version" ] && [ ! -L "$client/$version" ] && [ -x "$client/$version/gemini" ]
exec "$client/$version/gemini"
`), 0o755); err != nil {
		t.Fatal(err)
	}
	pre6Version := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	check := func() string {
		t.Helper()
		target, err := os.Readlink(link)
		if err != nil || !pre6Version.MatchString(target) || strings.Contains(target, "..") || strings.HasSuffix(target, ".") {
			t.Fatalf("pre.6 would reject selector %q: %v", target, err)
		}
		for _, launcher := range []string{pre6Shim, shimPath(home, id)} {
			cmd := exec.Command(launcher, filepath.Dir(link))
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
			if output, err := cmd.CombinedOutput(); err != nil || string(output) != "fixture launcher\n" {
				t.Fatalf("launch with pre.6-compatible selector = %q, %v", output, err)
			}
		}
		return target
	}
	target := check()
	// The pre.7 on-disk spelling is also handled by the README's
	// pre-replacement handoff.
	legacy := versionDir(home, id, version+"~1")
	if err := os.Rename(versionDir(home, id, target), legacy); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(legacy, id)
	if err := os.Remove(launcher); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(legacy, "launcher"), launcher); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(legacy), link); err != nil {
		t.Fatal(err)
	}
	if err := PrepareClientRollback(home); err != nil {
		t.Fatal(err)
	}
	check()
	if pin, err := pinnedVersion(home, id); err != nil || pin != version {
		t.Fatalf("pin = %q, %v", pin, err)
	}
	if _, err := os.Stat(filepath.Join(legacy, id)); err != nil {
		t.Fatalf("previous package was unavailable: %v", err)
	}
}

func TestLegacyGeminiJournalRefusesUnsafeProjection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		remove  bool
		reached bool
	}{
		{"removal", true, false},
		{"partial removal", true, true},
		{"partial switch", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			spec, _ := switchSpec("gemini")
			config := switchConfigDir(home, spec.id, "work")
			live := filepath.Join(home, spec.liveDir)
			envFile, settings := filepath.Join(live, ".env"), filepath.Join(live, "settings.json")
			const original = "KEEP=\nGEMINI_MODEL=fixture\n\"quoted line\"\n"
			const unsafe = "KEEP=\n\"quoted line\"\n"
			mustWrite(t, filepath.Join(config, "settings.json"), "{}")
			mustWrite(t, envFile, original)
			const oldSettings, newSettings = "{}", "{\"model\":{\"name\":\"new\"}}"
			current := oldSettings
			if tc.reached {
				current = newSettings
			}
			mustWrite(t, settings, current)
			journal := stackJournal{
				Preimage: map[string]string{envFile: stackBytesHash([]byte(original)), settings: stackBytesHash([]byte(oldSettings))},
				Files:    map[string]string{envFile: unsafe, settings: newSettings},
			}
			if tc.remove {
				journal.Remove = "work"
			} else {
				journal.Next.Name = "work"
			}
			if err := writeStackJournal(home, spec.id, journal); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(switchAppliedDir(home, spec.id), stackJournalDir+".json")
			err := runR18RecoveryProcess(home)
			if err == nil || !strings.Contains(err.Error(), "unsafe .env") || !strings.Contains(err.Error(), "Move "+path+" aside to stop automatic recovery") ||
				!strings.Contains(err.Error(), "review the live files and saved config") || strings.Contains(err.Error(), "Nothing was changed") {
				t.Fatalf("legacy journal replay: %v", err)
			}
			if string(mustRead(t, envFile)) != original || string(mustRead(t, settings)) != current ||
				string(mustRead(t, filepath.Join(config, "settings.json"))) != "{}" {
				t.Fatal("unsafe replay changed live or saved bytes")
			}
			if err := os.Rename(path, path+".unsafe"); err != nil {
				t.Fatal(err)
			}
			if err := runR18RecoveryProcess(home); err != nil || string(mustRead(t, envFile)) != original || string(mustRead(t, settings)) != current {
				t.Fatalf("moving the journal aside did not preserve the live files: %v", err)
			}
		})
	}
}

func TestRemovalSyncsBackupAncestorsBeforePublication(t *testing.T) {
	for _, directory := range []string{"backups", "backups/configs", "backups/configs/gemini", "backups/configs/gemini/work", "applied/gemini"} {
		for _, inactive := range []bool{false, true} {
			name := directory + "/active"
			if inactive {
				name = directory + "/inactive"
			}
			t.Run(name, func(t *testing.T) {
				home := t.TempDir()
				spec, _ := switchSpec("gemini")
				live := filepath.Join(home, spec.liveDir, ".env")
				config := switchConfigDir(home, spec.id, "work")
				mustWrite(t, live, "GEMINI_MODEL=base\n")
				mustWrite(t, filepath.Join(config, ".env"), "GEMINI_MODEL=work\n")
				if !inactive {
					if _, err := ApplySwitch(home, spec.id, "work"); err != nil {
						t.Fatal(err)
					}
				}
				before := string(mustRead(t, live))
				original := syncSwitchDirectory
				failed := filepath.Join(home, ".acm", directory)
				syncSwitchDirectory = func(dir string) error {
					if dir == failed {
						return errors.New("fixture ancestor sync failure")
					}
					return original(dir)
				}
				t.Cleanup(func() { syncSwitchDirectory = original })
				at := time.Unix(1, 0)
				_, err := SwitchRemoveAt(home, spec.id, "work", at)
				if err == nil || !strings.Contains(err.Error(), "recovery is pending") || !strings.Contains(err.Error(), "acm config status gemini") {
					t.Fatalf("removal failure = %v", err)
				}
				if string(mustRead(t, live)) != before || !pathIsDir(config) {
					t.Fatal("removal published live changes before ancestor sync")
				}
				if _, err := readStackJournal(home, spec.id); err != nil {
					t.Fatalf("removal lost its journal: %v", err)
				}
				if err := runR18RecoveryProcess(home); err != nil {
					t.Fatal(err)
				}
				backup := RemovedConfigDir(home, spec.id, "work", at)
				if string(mustRead(t, live)) != "GEMINI_MODEL=base\n" ||
					string(mustRead(t, filepath.Join(backup, ".env"))) != "GEMINI_MODEL=work\n" || pathIsDir(config) {
					t.Fatal("fresh process did not complete removal")
				}
				if _, err := readStackJournal(home, spec.id); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("removal journal survived recovery: %v", err)
				}
			})
		}
	}
}

func runR18RecoveryProcess(home string) error {
	cmd := exec.Command(os.Args[0], "-test.run=^TestR18RecoveryProcess$")
	cmd.Env = append(os.Environ(), "ACM_TEST_R18_RECOVERY_HOME="+home)
	if output, err := cmd.CombinedOutput(); err != nil {
		return errors.New(string(output))
	}
	return nil
}

func TestR18RecoveryProcess(t *testing.T) {
	if home := os.Getenv("ACM_TEST_R18_RECOVERY_HOME"); home != "" {
		if _, err := SwitchStatusOf(home, "gemini"); err != nil {
			t.Fatal(err)
		}
	}
	if home := os.Getenv("ACM_TEST_R18_CREATE_HOME"); home != "" {
		if _, err := SwitchCreate(home, "gemini", "work", "", "", "fixture", "fixture-key"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigDirectoryAncestorsSyncBeforePublication(t *testing.T) {
	for _, directory := range []string{".", ".acm", ".acm/configs", ".acm/configs/gemini"} {
		t.Run(directory, func(t *testing.T) {
			home := t.TempDir()
			failed := filepath.Join(home, directory)
			original := syncSwitchDirectory
			syncSwitchDirectory = func(dir string) error {
				if dir == failed {
					return errors.New("fixture config ancestor sync failure")
				}
				return original(dir)
			}
			t.Cleanup(func() { syncSwitchDirectory = original })
			if _, err := SwitchCreate(home, "gemini", "work", "", "", "fixture", "fixture-key"); err == nil ||
				!strings.Contains(err.Error(), "fixture config ancestor sync failure") {
				t.Fatalf("config publication failure = %v", err)
			}
			config := switchConfigDir(home, "gemini", "work")
			if pathIsDir(config) {
				t.Fatal("the config became visible before its ancestors synced")
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestR18RecoveryProcess$")
			cmd.Env = append(os.Environ(), "ACM_TEST_R18_CREATE_HOME="+home)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fresh process could not retry creation: %v: %s", err, output)
			}
			if !strings.Contains(string(mustRead(t, filepath.Join(config, ".env"))), "GEMINI_API_KEY=") {
				t.Fatal("fresh process did not create the config")
			}
		})
	}
}

func TestGeminiRestoresEverySuccessiveDropOrder(t *testing.T) {
	lines := []string{
		"GEMINI_MODEL=fixture\r\n",
		"GOOGLE_GEMINI_BASE_URL=https://relay.example/v1\r\n",
		"GEMINI_API_KEY=fixture\n",
	}
	original := strings.Join(lines, "")
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		home := t.TempDir()
		const id = "gemini"
		live := filepath.Join(home, ".gemini", ".env")
		mustWrite(t, live, original)
		mustWrite(t, filepath.Join(home, ".acm", "active.json"), `{"gemini":"work"}`)
		mustWrite(t, filepath.Join(switchConfigDir(home, id, "work"), ".env"), original)
		remaining := append([]string(nil), lines...)
		for i, name := range []string{"two", "one", "settings"} {
			remaining[order[i]] = ""
			dir := switchConfigDir(home, id, name)
			mustWrite(t, filepath.Join(dir, "settings.json"), "{}\n")
			if i < 2 {
				mustWrite(t, filepath.Join(dir, ".env"), strings.Join(remaining, ""))
			}
			if _, err := ApplySwitch(home, id, name); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ApplySwitch(home, id, "work"); err != nil {
			t.Fatal(err)
		}
		if got := string(mustRead(t, live)); got != original {
			t.Fatalf("drop order %v round trip = %q, want %q", order, got, original)
		}
	}
}

func TestSwitchPublishesCredentialFilesPrivately(t *testing.T) {
	for client, files := range map[string]map[string][2]string{
		"codex":  {"auth.json": {`{"OPENAI_API_KEY":"base"}`, `{"OPENAI_API_KEY":"work"}`}},
		"claude": {"settings.json": {`{"env":{"ANTHROPIC_API_KEY":"base"}}`, `{"env":{"ANTHROPIC_API_KEY":"work"}}`}},
		"gemini": {".env": {"GEMINI_API_KEY=base\n", "GEMINI_API_KEY=work\n"}, "oauth_creds.json": {`{"access_token":"base"}`, `{"access_token":"work"}`}},
		"grok":   {"auth.json": {`{"token":"base"}`, `{"token":"work"}`}},
	} {
		t.Run(client, func(t *testing.T) {
			home := t.TempDir()
			spec, _ := switchSpec(client)
			live := filepath.Join(home, spec.liveDir)
			for file, content := range files {
				path := filepath.Join(live, file)
				mustWrite(t, path, content[0])
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
				mustWrite(t, filepath.Join(switchConfigDir(home, client, "work"), file), content[1])
			}
			if client == "codex" {
				mustWrite(t, filepath.Join(switchConfigDir(home, client, "work"), "config.toml"), "model = 'fixture'\n")
			}
			seen := map[string]bool{}
			original := atomicBeforeRename
			t.Cleanup(func() { atomicBeforeRename = original })
			atomicBeforeRename = func(path string) error {
				file := filepath.Base(path)
				if _, ok := files[file]; filepath.Dir(path) != live || !ok {
					return nil
				}
				temps, err := filepath.Glob(filepath.Join(live, ".acm-*"))
				if err != nil || len(temps) != 1 {
					t.Fatalf("expected one credential temp: %v, %v", temps, err)
				}
				if info, err := os.Stat(temps[0]); err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf("credential temp mode = %v, %v", info, err)
				}
				seen[file] = true
				return nil
			}
			if _, err := ApplySwitch(home, client, "work"); err != nil {
				t.Fatal(err)
			}
			for file := range files {
				if info, err := os.Stat(filepath.Join(live, file)); !seen[file] || err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf("%s credential publication mode = %v, %v", file, info, err)
				}
			}
		})
	}
}
