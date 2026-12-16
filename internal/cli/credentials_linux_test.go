package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acm/internal/core"
)

const urlCredentials = "https://fixture-user:fixture-password@relay.example:8443/v1?token=fixture-query"

func TestConfigEndpointCredentialsAreRedacted(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	seedSwitchAccount(t, home, "claude", "work", "", map[string]string{
		"settings.json": fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":%q}}`, urlCredentials),
	})
	live := filepath.Join(home, ".claude", "settings.json")
	mustWriteFile(t, live, "{}\n", 0o600)
	if _, err := core.ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, live, `{"env":{"ANTHROPIC_BASE_URL":"https://relay.example:8443/v2/sk-fixture-path-marker?token=fixture-query"}}`, 0o600)
	for _, args := range [][]string{
		{"config", "show", "claude", "work"}, {"config", "show", "claude", "work", "--json"},
		{"config", "diff", "claude"}, {"config", "diff", "claude", "--json"},
		{"config", "status", "claude"}, {"config", "status", "claude", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, Options{Home: home}); code != 0 || stderr.Len() != 0 {
			t.Fatalf("%v = %d, config diagnostic present=%t", args, code, stderr.Len() != 0)
		}
		assertNoMarkerCredentials(t, stdout.String()+stderr.String())
		if strings.Contains(stdout.String()+stderr.String(), "sk-fixture-path-marker") {
			t.Fatalf("%v disclosed the path marker", args)
		}
		if args[1] != "status" && !strings.Contains(stdout.String(), "https://relay.example:8443/v1?[redacted]") {
			t.Fatalf("%v omitted the original endpoint path: %s", args, &stdout)
		}
		if args[1] == "diff" && !strings.Contains(stdout.String(), "https://relay.example:8443/v2/[redacted]?[redacted]") {
			t.Fatalf("%v omitted the changed endpoint path: %s", args, &stdout)
		}
	}
}

func TestManagedNPMLogsUsePrivateTemporaryDirectory(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	record := filepath.Join(home, "logs-path")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("npm_config_logs_dir", filepath.Join(home, "insecure-logs"))
	t.Setenv("NPM_CONFIG_LOGS_DIR", filepath.Join(home, "insecure-logs"))
	t.Setenv("FIXTURE_LOG_PATH_RECORD", record)
	mustWriteFile(t, filepath.Join(bin, "npm"), `#!/bin/sh
set -eu
printf '%s' "$npm_config_logs_dir" > "$FIXTURE_LOG_PATH_RECORD"
test "$(stat -c %a "$npm_config_logs_dir")" = 700
test "$npm_config_logs_max" = 0
test -z "${NPM_CONFIG_LOGS_DIR:-}"
printf 'fixture-password\n' > "$npm_config_logs_dir/debug.log"
exit 42
`, 0o755)
	var stdout, stderr bytes.Buffer
	if err := core.PinManagedClient(home, "gemini", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	opts := Options{Home: home}
	if code := RunWithOptions([]string{"client", "install", "gemini"}, &stdout, &stderr, opts); code != 1 ||
		!strings.Contains(stderr.String(), "exit status 42") {
		t.Fatalf("fake npm install = %d: %s", code, &stderr)
	}
	assertNoMarkerCredentials(t, stdout.String()+stderr.String())
	logDir := string(mustReadCLI(t, record))
	for _, path := range []string{logDir, filepath.Join(home, "insecure-logs")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("npm log survived the failed install")
		}
	}
}

func assertNoMarkerCredentials(t *testing.T, text string) {
	t.Helper()
	for _, credential := range []string{"fixture-user", "fixture-password", "fixture-query"} {
		if strings.Contains(text, credential) {
			t.Fatal("synthetic URL credentials were disclosed")
		}
	}
}
