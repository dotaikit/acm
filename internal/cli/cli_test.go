package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := Run(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stderr.Len() != 0 {
		t.Fatal("field stderr")
	}
	if !strings.Contains(stdout.String(), "Agent Config Manager") {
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

func TestRunListColorsOnlyForTerminal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	home := t.TempDir()
	mainDir := filepath.Join(home, ".acm", "runtime", "codex", "main")
	mustWriteFile(t, filepath.Join(home, ".codex", "config.toml"), "main\n", 0o600)
	mustWriteFile(t, filepath.Join(mainDir, "config.toml"), "main\n", 0o600)

	code := RunWithOptions([]string{"list", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Env:        []string{},
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if !strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"list", "codex"}, &stdout, &stderr, Options{
		Home:       home,
		Env:        []string{"NO_COLOR=1"},
		IsTerminal: func() bool { return true },
	})
	if code != 0 {
		t.Fatalf("exit %d field stderr", code)
	}
	if strings.Contains(stdout.String(), "\x1b[") {
		t.Fatal("field stdout")
	}
}

func TestListLeavesRuntimeDirectoryUnchanged(t *testing.T) {
	home := t.TempDir()
	runtime := filepath.Join(home, ".acm", "runtime", "codex", "work")
	mustWriteFile(t, filepath.Join(runtime, "config.toml"), "keep-me\n", 0o640)
	mustWriteFile(t, filepath.Join(runtime, "nested", "note.txt"), "same\n", 0o600)
	before := treeDigest(t, filepath.Join(home, ".acm", "runtime"))

	var stdout, stderr bytes.Buffer
	code := RunWithOptions([]string{"list"}, &stdout, &stderr, Options{Home: home})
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
	code = RunWithOptions([]string{"list"}, &stdout, &stderr, Options{Home: plain})
	if code != 0 || strings.Contains(stdout.String(), "Old profiles") || strings.Contains(stdout.String(), "runtime") {
		t.Fatalf("plain list = %q exit %d", stdout.String(), code)
	}
}

func treeDigest(t *testing.T, root string) string {
	t.Helper()
	sum := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		sum.Write([]byte(rel))
		sum.Write([]byte{0})
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum.Write(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func TestRunUpgradeCheck(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	code := RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, Options{
		Upgrade: UpgradeOptions{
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
	if !strings.Contains(output, "latest: 0.2.0") || !strings.Contains(output, "status: update available") {
		t.Fatal("field stdout")
	}
}

func TestRunUpgradeRequiresConfirmation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()
	executable := filepath.Join(t.TempDir(), "acm")
	mustWriteFile(t, executable, "old-binary", 0o755)

	code := RunWithOptions([]string{"upgrade"}, &stdout, &stderr, Options{
		Stdin: strings.NewReader("n\n"),
		Upgrade: UpgradeOptions{
			APIBaseURL: server.URL,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Executable: executable,
			Client:     server.Client(),
		},
	})
	if code == 0 {
		t.Fatalf("expected cancelled upgrade to fail")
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
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()
	executable := filepath.Join(t.TempDir(), "acm")
	mustWriteFile(t, executable, "old-binary", 0o755)

	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, Options{
		Upgrade: UpgradeOptions{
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
	if string(got) != "new-binary" {
		t.Fatalf("executable = %q", string(got))
	}
	if !strings.Contains(stdout.String(), "updated acm to 0.2.0") {
		t.Fatal("field stdout")
	}
}

func TestRunUpgradePackageManagedInstallPrintsCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := newCLIUpgradeServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, Options{
		Upgrade: UpgradeOptions{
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
	if !strings.Contains(output, "managed-by: homebrew") || !strings.Contains(output, "upgrade-command: brew update && brew upgrade acm") {
		t.Fatal("field stdout")
	}
	if strings.Contains(output, "Continue? [y/N]") || strings.Contains(output, "updated acm") {
		t.Fatal("field stdout")
	}
}

func TestUpgradeChannelFlagDoesNotSave(t *testing.T) {
	var stdout, stderr bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			fmt.Fprint(w, `[{"tag_name":"v0.1.0-pre.4","prerelease":true,"published_at":"2026-12-05T12:03:14Z","assets":[{"name":"acm_0.1.0-pre.4_linux_amd64.tar.gz","browser_download_url":"https://example.test/acm"},{"name":"checksums.txt","browser_download_url":"https://example.test/checksums.txt"}]},{"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[]}]`)
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprint(w, `{"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","browser_download_url":"https://example.test/old"},{"name":"checksums.txt","browser_download_url":"https://example.test/checksums.txt"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	options := Options{
		Home: home,
		Upgrade: UpgradeOptions{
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
	if code != 0 || !strings.Contains(stdout.String(), "channel: pre") || !strings.Contains(stdout.String(), "latest: 0.1.0-pre.4") {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "update.json")); !os.IsNotExist(err) {
		t.Fatalf("--pre saved the channel: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade", "channel", "pre"}, &stdout, &stderr, options)
	if code != 0 || strings.TrimSpace(stdout.String()) != "channel: pre" {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
	stdout.Reset()
	stderr.Reset()
	code = RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, options)
	if code != 0 || !strings.Contains(stdout.String(), "latest: 0.1.0-pre.4") {
		t.Fatalf("exit %d field stdout field stderr", code)
	}
}

func newCLIUpgradeServer(t *testing.T, version string, binary []byte) *httptest.Server {
	t.Helper()
	archive := makeCLITarGzip(t, binary)
	sum := sha256.Sum256(archive)
	checksum := hex.EncodeToString(sum[:])
	assetName := fmt.Sprintf("acm_%s_linux_amd64.tar.gz", version)

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v%s","prerelease":false,"assets":[{"name":"%s","browser_download_url":"%s/%s"},{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"}]}`,
				version, assetName, server.URL, assetName, server.URL)
		case "/repos/dotaikit/acm/releases":
			fmt.Fprintf(w, `[{"tag_name":"v%s","prerelease":false}]`, version)
		case "/" + assetName:
			_, _ = w.Write(archive)
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", checksum, assetName)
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
		if !strings.Contains(output, client+" config") {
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
