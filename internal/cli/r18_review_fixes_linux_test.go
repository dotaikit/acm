package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"acm/internal/core"
)

func TestManagedLaunchAddsOnlyNpmWrapper(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	runtime := core.ClientRuntime{Fetch: func(id, version, dest string) error {
		return os.WriteFile(filepath.Join(dest, id), []byte(`#!/bin/sh
set -eu
if command -v acm-fixture-extra >/dev/null; then exit 88; fi
command -v npm > "$HOME/fixture-npm-path"
`), 0o755)
	}}
	if _, err := core.InstallManagedClient(home, "gemini", "1.2.3", runtime); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".acm", "libexec", "acm-fixture-extra"), "#!/bin/sh\nexit 88\n", 0o755)
	var stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "run", "gemini"}, io.Discard, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("managed launch = %d, %s", code, &stderr)
	}
	marker := filepath.Join(home, "fixture-npm-path")
	want := filepath.Join(core.NpmWrapperDir(home), "npm")
	if got := strings.TrimSpace(string(mustReadCLI(t, marker))); got != want {
		t.Fatalf("child resolved npm at %q, want %q", got, want)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(home, ".acm", "bin", "gemini"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shim fallback = %v: %s", err, output)
	}
	if got := strings.TrimSpace(string(mustReadCLI(t, marker))); got != want {
		t.Fatalf("fallback resolved npm at %q, want %q", got, want)
	}
}

func TestConfigStatusNamesMissingSavedConfig(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	for _, name := range []string{"work", "other"} {
		if _, err := core.SwitchCreate(home, "codex", name, "", "", name, "fixture"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := core.ApplySwitch(home, "codex", "work"); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".acm", "configs", "codex", "work")
	if err := os.Rename(config, filepath.Join(home, "fixture-saved-config")); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(home, ".codex", "config.toml")
	record := filepath.Join(home, ".acm", "applied", "codex", "stack.json")
	before, applied := mustReadCLI(t, live), mustReadCLI(t, record)
	code, stdout, stderr := run3(t, home, false, "", "config", "status", "codex")
	if code != 1 || !strings.Contains(stdout, "saved config work is missing") ||
		!strings.Contains(stdout, "acm config use codex <name>") || stderr != "" {
		t.Fatalf("status = %d, %q, %q", code, stdout, stderr)
	}
	code, stdout, _ = run3(t, home, false, "", "config", "status", "codex", "--json")
	var result statusListJSON
	if code != 1 || json.Unmarshal([]byte(stdout), &result) != nil || len(result.Clients) != 1 ||
		result.Clients[0].State != "missing config" || result.Clients[0].Config != "work" ||
		!strings.Contains(result.Clients[0].Problem, "acm config use codex <name>") {
		t.Fatalf("JSON status = %d, %q", code, stdout)
	}
	if !bytes.Equal(before, mustReadCLI(t, live)) || !bytes.Equal(applied, mustReadCLI(t, record)) {
		t.Fatal("status changed the live config or applied record")
	}
}

func TestREADMEUsesSameRemovalConflictRecovery(t *testing.T) {
	readme := string(mustReadCLI(t, filepath.Join("..", "..", "README.md")))
	const recovery = "`acm config discard <client>`"
	_, configStatus, _ := strings.Cut(readme, "### Status\n")
	status, prompts, _ := strings.Cut(configStatus, "### Prompts\n")
	prompts, _, _ = strings.Cut(prompts, "### Exit codes\n")
	for title, section := range map[string]string{"Status": status, "Prompts": prompts} {
		if !strings.Contains(section, "interrupted removal") || !strings.Contains(section, recovery) {
			t.Fatalf("%s does not document discard for an interrupted removal", title)
		}
	}
}

func TestClientRemoveReportsAbsentPackage(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	code, stdout, stderr := run3(t, home, false, "", "client", "remove", "codex", "9.0.0")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "codex 9.0.0 is not installed") {
		t.Fatalf("client remove = %d, %q, %q", code, stdout, stderr)
	}
}

func TestConfigEndpointStdinAndFile(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	const first = "https://relay.example/token/short-fixture?x=fixture"
	const second = "https://relay.example/key/other-fixture"
	file := filepath.Join(home, "endpoint")
	mustWriteFile(t, file, second+"\r\n", 0o600)
	for _, tc := range []struct {
		args            []string
		input, endpoint string
	}{
		{[]string{"create", "codex", "work", "--endpoint-stdin", "--api-key-stdin"}, first + "\nfixture-key\n", first},
		{[]string{"edit", "codex", "work", "--endpoint-file", file}, "", second},
		{[]string{"create", "codex", "other", "--endpoint-file", file, "--api-key-stdin"}, "fixture-key\n", second},
		{[]string{"edit", "codex", "other", "--endpoint-stdin", "--api-key-stdin"}, first + "\nfixture-key\n", first},
	} {
		code, stdout, stderr := run3(t, home, false, tc.input, append([]string{"config"}, tc.args...)...)
		if code != 0 || strings.Contains(stdout+stderr, tc.endpoint) {
			t.Fatalf("%v = %d, %s", tc.args[:3], code, stderr)
		}
		path := filepath.Join(home, ".acm", "configs", "codex", tc.args[2], "config.toml")
		if !bytes.Contains(mustReadCLI(t, path), []byte(tc.endpoint)) {
			t.Fatalf("%v did not store the endpoint", tc.args[:3])
		}
	}
	if code, _, _ := run3(t, home, false, "", "config", "edit", "codex", "work", "--endpoint-stdin", "--endpoint-file", file); code != 2 {
		t.Fatalf("conflicting endpoint inputs = %d", code)
	}
}

func TestConfigEndpointPromptDisablesEcho(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	master, slave := upgradeTestPTY(t)
	defer master.Close()
	defer slave.Close()
	const endpoint = "https://relay.example/token/fixture-echo-marker"
	result := make(chan int, 1)
	go func() {
		result <- RunWithOptions([]string{"config", "create", "codex", "work", "--description", "fixture", "--model", "fixture"}, io.Discard, slave,
			Options{Home: home, Stdin: slave})
	}()
	captured := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(master)
		captured <- data
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var terminal syscall.Termios
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, slave.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&terminal)))
		if err != 0 {
			t.Fatal(err)
		}
		if terminal.Lflag&syscall.ECHO == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the endpoint prompt did not disable echo")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := io.WriteString(master, endpoint+"\nfixture-key\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-result:
		if code != 0 {
			t.Fatalf("create = %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("create did not consume both input lines")
	}
	slave.Close()
	select {
	case output := <-captured:
		if !bytes.Contains(output, []byte("endpoint: ")) || bytes.Contains(output, []byte("fixture-echo-marker")) {
			t.Fatal("endpoint prompt missing or credential echoed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("terminal capture did not finish")
	}
}

func TestCredentialPathAndQueryMarkersAreRedacted(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "claude")
	const endpoint = "https://relay.example/v1/API-KEY/m1/items;session=m2?template={m3}&key=m4"
	settings := fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":%q}}`, endpoint)
	seedSwitchAccount(t, home, "claude", "work", endpoint, map[string]string{"settings.json": settings})
	if _, err := core.ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"),
		strings.ReplaceAll(settings, "m1", "m5"), 0o600)
	source := fmt.Sprintf(`{"kind":"url","location":%q,"error":%q}`, endpoint, "request failed for "+endpoint)
	mustWriteFile(t, filepath.Join(home, ".acm", "schema", "claude", "source.json"), source, 0o600)
	for _, args := range [][]string{{"config", "show", "claude", "work"}, {"config", "diff", "claude"}, {"schema", "show", "claude"}} {
		for _, format := range [][]string{nil, {"--json"}} {
			code, stdout, stderr := run3(t, home, false, "", append(args, format...)...)
			if code != 0 || !strings.Contains(stdout, "https://relay.example/v1/API-KEY/[redacted]/items;[redacted]?[redacted]") {
				t.Fatalf("%v = %d, %q, %q", args, code, stdout, stderr)
			}
			for _, marker := range []string{"m1", "m2", "m3", "m4", "m5"} {
				if strings.Contains(stdout+stderr, marker) {
					t.Fatalf("%v disclosed a marker", args)
				}
			}
		}
	}
	var stdout, stderr bytes.Buffer
	options := Options{Home: home, Schema: core.SchemaRuntime{Get: func(string) ([]byte, string, error) {
		return nil, "", fmt.Errorf("failed fetching %s", endpoint)
	}}}
	if code := RunWithOptions([]string{"schema", "update", "claude"}, &stdout, &stderr, options); code != 1 ||
		!strings.Contains(stderr.String(), "failed fetching https://relay.example/v1/API-KEY/[redacted]") {
		t.Fatalf("schema error = %d, %s", code, &stderr)
	}
	for _, marker := range []string{"m1", "m2", "m3", "m4"} {
		if strings.Contains(stderr.String(), marker) {
			t.Fatal("schema error disclosed a marker")
		}
	}
}

func TestRemoteHTTPSchemaSourceReachesNoListener(t *testing.T) {
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	defer server.Close()
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".acm", "schema", "claude", "source.json"),
		fmt.Sprintf(`{"kind":"url","location":%q}`, server.URL+"/token/short-fixture"), 0o600)
	var stdout, stderr bytes.Buffer
	options := Options{Home: home, schemaClient: server.Client()}
	if code := RunWithOptions([]string{"schema", "update", "claude"}, &stdout, &stderr, options); code != 1 ||
		!strings.Contains(stderr.String(), "require HTTPS") || requests.Load() != 0 {
		t.Fatalf("plain HTTP update = %d, requests %d, %s", code, requests.Load(), &stderr)
	}
}
