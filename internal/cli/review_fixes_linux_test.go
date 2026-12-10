package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"acm/internal/core"
)

func TestSchemaPrivateInputAndRedirects(t *testing.T) {
	const marker = "fixture-credential"
	received := make(chan string, 3)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		received <- request.Header.Get("Referer")
		io.WriteString(w, `{"version":"1.0.0"}`)
	}))
	defer sink.Close()
	redirect := func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, sink.URL, http.StatusFound)
	}
	plain := httptest.NewServer(http.HandlerFunc(redirect))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(redirect))
	defer tls.Close()

	client := tls.Client()
	client.CheckRedirect = schemaRedirect
	if response, err := client.Get(tls.URL + "/?token=" + marker); err == nil {
		response.Body.Close()
		t.Fatal("accepted HTTPS to HTTP redirect")
	} else if !strings.Contains(err.Error(), "HTTPS to HTTP") {
		t.Fatal(err)
	}
	for _, source := range []string{"--url-file", "--url-stdin"} {
		t.Run(source, func(t *testing.T) {
			home := t.TempDir()
			url := plain.URL + "/?token=" + marker + "&key=" + marker
			args := []string{"schema", "source", "codex", source}
			if source == "--url-file" {
				path := filepath.Join(home, "source-url")
				mustWriteFile(t, path, url+"\n", 0o600)
				args = append(args, path)
			}
			options := Options{Home: home, Stdin: strings.NewReader(url + "\n")}
			for _, args := range [][]string{args, {"schema", "update", "codex"}, {"schema", "show", "codex"}, {"schema", "show", "codex", "--json"}} {
				var stdout, stderr bytes.Buffer
				if code := RunWithOptions(args, &stdout, &stderr, options); code != 0 || strings.Contains(stdout.String()+stderr.String(), marker) {
					t.Fatalf("schema command exited %d with %q %q", code, &stdout, &stderr)
				}
			}
			select {
			case referer := <-received:
				if referer != "" {
					t.Fatalf("redirect sent a Referer: %q", referer)
				}
			default:
				t.Fatal("redirect did not reach its destination")
			}
		})
	}
}

func TestConfigOutputRedactsURLsInDescriptionsAndArrays(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "grok")
	const marker = "fixture-credential"
	const url = "https://fixture-credential@relay.example/v1?token=fixture-credential&key=fixture-credential"
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "grok", "work", "meta.json"), `{"description":"Docs at `+url+` for support"}`, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "grok", "work", "config.toml"), "model = 'fixture'\n", 0o600)
	options := Options{Home: home}
	for _, args := range [][]string{
		{"config", "show", "grok", "work"}, {"config", "show", "grok", "work", "--json"},
		{"config", "list"}, {"config", "list", "--json"}, {"config", "use", "grok", "work"},
	} {
		var stdout, stderr bytes.Buffer
		if code := RunWithOptions(args, &stdout, &stderr, options); code != 0 || strings.Contains(stdout.String()+stderr.String(), marker) {
			t.Fatalf("%v exited %d with %q %q", args, code, &stdout, &stderr)
		}
	}
	// A tracked Claude JSON field can contain arrays with nested objects.
	markInstalled(t, home, "claude")
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json"), `{"model":"fixture","env":{"FIXTURE":["old"]}}`, 0o600)
	var stdout, stderr bytes.Buffer
	if code := RunWithOptions([]string{"config", "use", "claude", "work"}, &stdout, &stderr, options); code != 0 {
		t.Fatalf("claude fixture setup exited %d with %q %q", code, &stdout, &stderr)
	}
	mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"fixture","env":{"FIXTURE":[{"nested":["`+url+`"]}]}}`, 0o600)
	for _, flags := range [][]string{nil, {"--json"}} {
		stdout.Reset()
		stderr.Reset()
		if code := RunWithOptions(append([]string{"config", "diff", "claude"}, flags...), &stdout, &stderr, options); code != 0 ||
			strings.Contains(stdout.String()+stderr.String(), marker) || !strings.Contains(stdout.String(), "relay.example") {
			t.Fatalf("diff exited %d with %q %q", code, &stdout, &stderr)
		}
	}
}

func TestDiffUsageUsesParsedJSONFlag(t *testing.T) {
	for _, flag := range []string{"--json", "--json=true", "--json=1", "--json=TRUE", "--json=false", "--json=0"} {
		var stdout, stderr bytes.Buffer
		code := RunWithOptions([]string{"config", "diff", "--unknown", flag}, &stdout, &stderr, Options{Home: t.TempDir()})
		wantJSON := flag != "--json=false" && flag != "--json=0"
		if code != 2 || strings.Contains(stdout.String(), "invalid arguments") != wantJSON {
			t.Fatalf("%s exited %d with %q %q", flag, code, &stdout, &stderr)
		}
	}
}

func TestPinnedUpdateWithMissingNPMOnlyNamesInstallRemedy(t *testing.T) {
	home := t.TempDir()
	runtime := cliFixtureClientRuntime()
	if _, err := core.InstallManagedClient(home, "gemini", "1.0.0", runtime); err != nil {
		t.Fatal(err)
	}
	if err := core.PinManagedClient(home, "gemini", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	runtime.Fetch = func(string, string, string) error { return &exec.Error{Name: "npm", Err: exec.ErrNotFound} }
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"client", "update", "gemini"}, &stdout, &stderr, Options{Home: home, Client: runtime})
	if code != 1 || !strings.Contains(stderr.String(), "Install npm") ||
		strings.Contains(stderr.String(), "client pin") || strings.Contains(stderr.String(), "unpin") {
		t.Fatalf("update exited %d with %q %q", code, &stdout, &stderr)
	}
}

func TestRunAndShimRejectUnsafeSelectedTree(t *testing.T) {
	for _, kind := range []string{"outside", "cycle", "special", "writable"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			runtime := cliFixtureClientRuntime()
			for _, id := range []string{"gemini", "codex"} {
				if _, err := core.InstallManagedClient(home, id, "1.0.0", runtime); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(home, ".acm", "clients", "gemini", "1.0.0", "dependency")
			var err error
			switch kind {
			case "outside":
				err = os.Symlink(home, path)
			case "cycle":
				err = os.Symlink(filepath.Base(path), path)
			case "special":
				err = syscall.Mkfifo(path, 0o600)
			case "writable":
				mustWriteFile(t, path, "fixture", 0o755)
				err = os.Chmod(path, 0o775)
			}
			if err != nil {
				t.Fatal(err)
			}
			runtime.Run = func(launcher string, _ []string) error {
				if filepath.Base(launcher) != "codex" {
					return errors.New("unsafe fixture ran")
				}
				return nil
			}
			var stdout, stderr bytes.Buffer
			options := Options{Home: home, Client: runtime}
			if code := RunWithOptions([]string{"client", "run", "gemini"}, &stdout, &stderr, options); code == 0 ||
				!strings.Contains(stderr.String(), path) || !strings.Contains(stderr.String(), "client install gemini --reinstall") {
				t.Fatalf("gemini run exited %d with %q %q", code, &stdout, &stderr)
			}
			if code := RunWithOptions([]string{"client", "run", "codex"}, &stdout, &stderr, options); code != 0 {
				t.Fatalf("healthy client exited %d with %q %q", code, &stdout, &stderr)
			}
			stdout.Reset()
			stderr.Reset()
			if code := RunWithOptions([]string{"client", "list", "codex"}, &stdout, &stderr, options); code != 0 ||
				strings.Contains(stdout.String()+stderr.String(), "gemini") {
				t.Fatalf("selected list exited %d with %q %q", code, &stdout, &stderr)
			}
			shim := exec.Command(filepath.Join(home, ".acm", "bin", "gemini"))
			shim.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
			if output, err := shim.CombinedOutput(); err == nil || !strings.Contains(string(output), path) ||
				!strings.Contains(string(output), "client install gemini --reinstall") {
				t.Fatalf("shim = %s, %v", output, err)
			}
		})
	}
}
