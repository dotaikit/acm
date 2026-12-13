package cli

import (
	"acm/internal/releasetest"
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureVersionProbe(_, _, _ string) error { return nil }

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stderr.Len() != 0 {
		t.Fatal("field stderr")
	}
	if !strings.Contains(stdout.String(), "acm config list") {
		t.Fatal("field stdout")
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run([]string{"version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stderr.Len() != 0 {
		t.Fatal("field stderr")
	}
	if !strings.Contains(stdout.String(), "acm 0.1.0-dev") {
		t.Fatal("field stdout")
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run([]string{"install"}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit code")
	}
	if stdout.Len() != 0 {
		t.Fatal("field stdout")
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Fatal("field stderr")
	}
}

func TestRunUpgradeCheck(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	code := RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, Options{
		Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Client:     server.Client(),
		},
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	output := stdout.String()
	if !strings.Contains(output, "Current version:  0.1.0-dev\nNew version:      0.2.0\n") {
		t.Fatal("field stdout")
	}
}

func TestRunUpgradeRequiresConfirmation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()
	executable := filepath.Join(t.TempDir(), "acm")
	mustWriteFile(t, executable, "old-binary", 0o755)

	upgrade := UpgradeOptions{
		withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		GOOS:       "linux",
		GOARCH:     "amd64",
		Executable: executable,
		Client:     server.Client(),
	}
	code := RunWithOptions([]string{"upgrade"}, &stdout, &stderr, Options{
		Stdin:      strings.NewReader("n\n"),
		IsTerminal: func() bool { return true },
		Upgrade:    upgrade,
	})
	if code != 0 || stdout.Len() != 0 || !strings.HasSuffix(stderr.String(), "Upgrade now? [y/N] Cancelled. Nothing was changed.\n") || !strings.Contains(stderr.String(), executable+".old") || strings.Contains(stdout.String(), "Upgrade now?") {
		t.Fatalf("cancelled upgrade = %d %q %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade"}, &stdout, &stderr, Options{
		Stdin:      strings.NewReader("y\n"),
		IsTerminal: func() bool { return false },
		Upgrade:    upgrade,
	})
	if code != 2 || !strings.Contains(stderr.String(), "--yes") || strings.Contains(stderr.String(), "[y/N]") {
		t.Fatalf("piped upgrade = %d %q %q", code, stdout.String(), stderr.String())
	}
	got, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	if string(got) != "old-binary" {
		t.Fatalf("executable changed after cancellation: %q", string(got))
	}
}

func TestRunUpgradeYesInstallsUpdate(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte(fixtureNewExecutable))
	defer server.Close()
	executable := filepath.Join(t.TempDir(), "acm")
	mustWriteFile(t, executable, "old-binary", 0o755)

	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, Options{
		Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Executable: executable,
			Client:     server.Client(),
		},
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	got, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	if string(got) != fixtureNewExecutable {
		t.Fatalf("executable = %q", string(got))
	}
	if !strings.Contains(stdout.String(), "Updated acm to 0.2.0") {
		t.Fatal("field stdout")
	}
}

func TestRunUpgradePackageManagedInstallPrintsCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, Options{
		Home: t.TempDir(),
		Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Executable: "/home/linuxbrew/.linuxbrew/Cellar/acm/0.1.0/bin/acm",
			Client:     server.Client(),
		},
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	output := stdout.String()
	if !strings.Contains(output, "Managed by:       homebrew") || !strings.Contains(output, "Upgrade command:  brew update && brew upgrade acm") {
		t.Fatal("field stdout")
	}
	if strings.Contains(output, "[y/N]") || strings.Contains(output, "Updated acm") {
		t.Fatal("field stdout")
	}
}

func TestUpgradeChannelFlagDoesNotSave(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			fmt.Fprint(w, `[{"draft":false,"tag_name":"v0.1.0-pre.4","prerelease":true,"assets":[{"name":"acm_0.1.0-pre.4_linux_amd64.tar.gz","browser_download_url":"https://github.com/acm"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}]`)
		case "/repos/dotaikit/acm/releases/latest":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	options := Options{
		Home: home,
		Upgrade: UpgradeOptions{
			withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Client:     server.Client(),
		},
	}

	code := RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, options)
	if code == 0 || !strings.Contains(stderr.String(), "acm upgrade --pre") {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade", "--pre", "--check"}, &stdout, &stderr, options)
	if code != 0 || !strings.Contains(stdout.String(), "New version:      0.1.0-pre.4 (pre-release)") {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "update.json")); !os.IsNotExist(err) {
		t.Fatalf("--pre saved the channel: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade", "channel", "pre"}, &stdout, &stderr, options)
	if code != 0 || strings.TrimSpace(stdout.String()) != "Set release channel to pre." {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, options)
	if code != 0 || !strings.Contains(stdout.String(), "New version:      0.1.0-pre.4 (pre-release)") {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
}

func TestRunListShowsSavedSwitchAccounts(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	auth := "{\"OPENAI_API_KEY\":\"secret\"}\n"
	config := "model_provider = \"openai\"\n"
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), auth, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), config, 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"auth_mode\":\"chatgpt\"}\n", 0o600)
	mustWriteFile(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), config, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "auth.json"), auth, 0o600)
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), config, 0o600)
	markInstalled(t, home, "codex")

	code := RunWithOptions([]string{"config", "list"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	output := stdout.String()
	if strings.Contains(output, "no profiles") {
		t.Fatal("field stdout")
	}
	if !strings.Contains(output, "codex  unknown\n     apikey\n     chatgpt\n\n") {
		t.Fatal("field stdout")
	}
	if !strings.Contains(output, "gemini  not installed\n") {
		t.Fatal("field stdout")
	}
}

func TestRunListColorsOnlyForTerminal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	mainDir := filepath.Join(home, ".acm", "runtime", "codex", "main")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "main\n", 0o600)
	mustWriteFile(t, filepath.Join(mainDir, "config.toml"), "main\n", 0o600)

	code := RunWithOptions([]string{"config", "list", "codex"}, &stdout, &stderr, Options{
		Home:           home,
		Env:            []string{},
		StdoutTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if !strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"config", "list", "codex"}, &stdout, &stderr, Options{
		Home:           home,
		Env:            []string{"NO_COLOR=1"},
		StdoutTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}
}

func TestRemovedCommandsMatchUnknownErrors(t *testing.T) {
	baseCode, baseOut, baseErr := runCLI(t, "nope")
	if baseCode != 2 || baseOut != "" || !strings.Contains(baseErr, "unknown command \"nope\"") || !strings.Contains(baseErr, "Usage: acm <command>\n") || !strings.Contains(baseErr, "Run 'acm help' for details.") || strings.Contains(baseErr, "hint:") {
		t.Fatalf("unknown = %d %q %q", baseCode, baseOut, baseErr)
	}

	for _, command := range []string{"new", "use", "import", "diff", "current", "rm", "backup", "restore", "alias", "local", "info", "env", "run", "shell", "shim", "__shim", "remove", "delete", "trash"} {
		code, stdout, stderr := runCLI(t, command, "codex")
		want := strings.ReplaceAll(baseErr, "\"nope\"", "\""+command+"\"")
		if code != baseCode || stdout != "" || stderr != want {
			t.Fatalf("%s stderr = %q, want %q", command, stderr, want)
		}
	}
	for _, args := range [][]string{{"list"}, {"list", "codex"}, {"switch"}, {"switch", "codex", "work"}, {"client", "env"}} {
		code, stdout, stderr := runCLI(t, args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "was removed") || strings.Count(stderr, "\n") != 1 {
			t.Fatalf("%v = %d %q %q", args, code, stdout, stderr)
		}
	}
}

func TestListLeavesRuntimeDirectoryUnchanged(t *testing.T) {
	home := t.TempDir()
	runtime := filepath.Join(home, ".acm", "runtime", "codex", "work")
	mustWriteFile(t, filepath.Join(runtime, "config.toml"), "keep-me\n", 0o640)
	mustWriteFile(t, filepath.Join(runtime, "nested", "note.txt"), "same\n", 0o600)
	before := treeDigest(t, filepath.Join(home, ".acm", "runtime"))

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"config", "list"}, &stdout, &stderr, Options{Home: home})
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Old profiles") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "keep-me") || strings.Contains(stdout.String(), "work") {
		t.Fatalf("list printed a runtime directory: %q", stdout.String())
	}
	if treeDigest(t, filepath.Join(home, ".acm", "runtime")) != before {
		t.Fatal("legacy runtime directory changed")
	}

	stdout.Reset()
	plain := t.TempDir()
	code = RunWithOptions([]string{"config", "list"}, &stdout, &stderr, Options{Home: plain})
	if code != 0 || strings.Contains(stdout.String(), "Old profiles") || strings.Contains(stdout.String(), "runtime") {
		t.Fatalf("plain list = %q exit %d", stdout.String(), code)
	}
}

func TestTemporaryHomeAccountCommands(t *testing.T) {
	home := t.TempDir()
	markInstalled(t, home, "codex")
	source := filepath.Join(home, "import-src")
	mustWriteFile(t, filepath.Join(source, "auth.json"), "other-auth\n", 0o600)
	mustWriteFile(t, filepath.Join(source, "config.toml"), "model = \"other\"\n", 0o600)

	runOK := func(args []string, stdin string, want string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWithOptions(args, &stdout, &stderr, Options{
			Home:       home,
			Stdin:      strings.NewReader(stdin),
			IsTerminal: func() bool { return false },
		})
		if code != 0 || !strings.Contains(stdout.String(), want) {
			t.Fatalf("%v exit %d stdout %q stderr %q", args, code, stdout.String(), stderr.String())
		}
		return stdout.String()
	}

	runOK([]string{"config", "create", "codex", "work", "--description", "Work", "--endpoint", "https://proxy.example/v1", "--model", "gpt-test", "--api-key-stdin"}, "sk-work\n", "Created codex/work.")
	runOK([]string{"config", "import", "codex", "other", "--from", source}, "", "Imported codex/other.")
	runOK([]string{"config", "use", "codex", "work"}, "", "Switched to work")
	runOK([]string{"config", "use", "codex", "other"}, "", "Switched to other")
	runOK([]string{"config", "diff", "codex"}, "", "No unsaved changes.")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"live\"\n", 0o600)
	runOK([]string{"config", "diff", "codex"}, "", "live")
	runOK([]string{"config", "save", "codex", "--to", "config", "--yes"}, "", "Saved codex/other.")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"dirty\"\n", 0o600)
	runOK([]string{"config", "discard", "codex", "--yes"}, "", "Discarded changes to codex/")
	runOK([]string{"config", "remove", "codex", "work"}, "", "Removed codex/work.")
	runOK([]string{"config", "list"}, "", "codex")
	runOK([]string{"doctor"}, "", "Codex config")
	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{Home: home})
	if code != 0 || strings.Contains(stdout.String(), "shim") || strings.Contains(stdout.String(), "runtime root") {
		t.Fatalf("doctor = %q", stdout.String())
	}
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func treeDigest(t *testing.T, root string) string {
	t.Helper()
	sum := sha256.New()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%s %v\n", rel, info.Mode())
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(sum, "link %s\n", target)
			return nil
		}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum.Write(data)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func TestRunDoctor(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "", 0o600)

	code := RunWithOptions([]string{"doctor"}, &stdout, &stderr, Options{
		Home: home,
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	output := stdout.String()
	for _, client := range []string{"codex", "claude", "gemini", "grok"} {
		if !strings.Contains(output, strings.ToUpper(client[:1])+client[1:]+" config") {
			t.Fatalf("doctor output has no %s: %q", client, output)
		}
	}
}

func mustWriteFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write file: %v", err)
	}
}

func newCLIUpgradeServer(t *testing.T, version string, binary []byte) *httptest.Server {
	t.Helper()
	archive := makeCLITarGzip(t, binary)
	sum := sha256.Sum256(archive)
	checksum := hex.EncodeToString(sum[:])
	assetName := fmt.Sprintf("acm_%s_linux_amd64.tar.gz", version)

	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"draft":false,"tag_name":"v%s","prerelease":false,"assets":[{"name":"%s","browser_download_url":"%s/%s"},{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"%s/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`,
				version, assetName, server.URL, assetName, server.URL, server.URL)
		case "/repos/dotaikit/acm/releases":
			fmt.Fprintf(w, `[{"draft":false,"tag_name":"v%s","prerelease":false}]`, version)
		case "/" + assetName:
			_, _ = w.Write(archive)
		case "/checksums.txt":
			_, _ = w.Write(releasetest.Manifest(version, checksum, assetName))
		case "/checksums.txt.sig":
			_, _ = w.Write(releasetest.Sign(releasetest.Manifest(version, checksum, assetName)))
		default:
			http.NotFound(w, r)
		}
	}))
	return server
}

func makeCLITarGzip(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{
		Name: "acm/acm",
		Mode: 0o755,
		Size: int64(len(binary)),
	}); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tarWriter.Write(binary); err != nil {
		t.Fatalf("write tar body: %v", err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buffer.Bytes()
}
