package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestSchemaSourcesKeepLastGoodCopy(t *testing.T) {
	for _, name := range []string{"http oversize", "http invalid", "http status", "http stall", "command oversize", "command invalid", "command stall"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			const cached = `{"version":"v1","title":"cached"}`
			if _, err := core.SchemaImport(home, "claude", "v1", []byte(cached)); err != nil {
				t.Fatal(err)
			}
			var kind, location, hint string
			if strings.HasPrefix(name, "http") {
				kind = "url"
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch name {
					case "http oversize":
						fmt.Fprint(w, `{"version":"v2"}`)
						fmt.Fprint(w, strings.Repeat(" ", core.SchemaSizeLimit))
					case "http invalid":
						fmt.Fprint(w, `{"version":`)
					case "http status":
						http.Error(w, "fixture-query", http.StatusBadGateway)
					case "http stall":
						<-r.Context().Done()
					}
				}))
				t.Cleanup(server.Close)
				location = server.URL
			} else {
				kind = "command"
				location = "# fixture-query\n" + map[string]string{
					"command oversize": fmt.Sprintf("head -c %d /dev/zero", core.SchemaSizeLimit+1),
					"command invalid":  "printf '{'",
					"command stall":    "sleep 60",
				}[name]
			}
			switch {
			case strings.HasSuffix(name, "oversize"):
				hint = "limit"
			case strings.HasSuffix(name, "invalid"):
				hint = "valid JSON"
			case name == "http status":
				hint = "HTTP 502"
			case name == "http stall":
				hint = "network request failed"
			default:
				hint = "exceeded its deadline"
			}
			if err := core.SchemaSetSource(home, "claude", kind, location); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(home, ".acm", "schema", "claude")
			source := mustReadCLI(t, filepath.Join(dir, "source.json"))
			options := Options{Home: home}
			if name == "command stall" {
				// Exercise the same process supervisor quickly.
				options.Schema.Command = func(script string) (string, error) {
					ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
					defer cancel()
					return core.RunSchemaCommand(ctx, script)
				}
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"schema", "update", "claude"}, &stdout, &stderr, options)
			assertNoMarkerCredentials(t, stdout.String()+stderr.String())
			if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), hint) {
				t.Fatalf("update = %d, unexpected diagnostic: %s", code, &stderr)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 2 || !bytes.Equal(source, mustReadCLI(t, filepath.Join(dir, "source.json"))) ||
				string(mustReadCLI(t, filepath.Join(dir, "v1.json"))) != cached+"\n" {
				t.Fatalf("failed schema update changed the cache: %v", err)
			}
			for _, args := range [][]string{{"schema", "show", "claude"}, {"schema", "show", "claude", "--json"}, {"schema", "list", "--json"}} {
				stdout.Reset()
				stderr.Reset()
				if code := RunWithOptions(args, &stdout, &stderr, Options{Home: home}); code != 0 {
					t.Fatalf("schema source display = %d", code)
				}
				assertNoMarkerCredentials(t, stdout.String()+stderr.String())
			}
		})
	}
}

func TestSchemaCommandSourceStaysOutOfProcessArguments(t *testing.T) {
	home := t.TempDir()
	args := filepath.Join(home, "argv")
	script := fmt.Sprintf("cat /proc/$$/cmdline > %q # fixture-password\nprintf '{\"version\":\"v2\"}'\n", args)
	if err := core.SchemaSetSource(home, "claude", "command", script); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"schema", "update", "claude"}, &stdout, &stderr, Options{Home: home}); code != 0 ||
		!strings.Contains(stdout.String(), "v2") || !strings.Contains(stderr.String(), "running schema command") {
		t.Fatalf("command source = %d", code)
	}
	assertNoMarkerCredentials(t, stdout.String()+stderr.String()+string(mustReadCLI(t, args)))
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
