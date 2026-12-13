package core

import (
	"acm/internal/releasetest"
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStableReleaseRequiresBooleanFlags(t *testing.T) {
	for _, flags := range []string{
		`"draft":false`,
		`"prerelease":false`,
		`"draft":null,"prerelease":false`,
		`"draft":false,"prerelease":null`,
	} {
		t.Run(flags, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/example/acm/releases/latest" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				fmt.Fprintf(w, `{"tag_name":"v1.0.0",%s}`, flags)
			}))
			defer server.Close()
			_, err := CheckUpgrade(context.Background(), UpgradeOptions{
				WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
				APIBaseURL: server.URL, Owner: "example", Repo: "acm", Current: "1.0.0", Client: server.Client(),
			})
			if !errors.Is(err, ErrNoStableRelease) {
				t.Fatalf("malformed release was not rejected: %v", err)
			}
		})
	}
}

func TestDetectPackageManagerInstallScoopRoots(t *testing.T) {
	t.Setenv("SCOOP", `C:\Apps\Current User\`)
	t.Setenv("SCOOP_GLOBAL", `D:\Common\Packages`)
	for _, test := range []struct {
		path, upgrade string
	}{
		{`C:\apps\current user\apps\acm\0.1.0\acm.exe`, "scoop update; if ($?) { scoop update acm }"},
		{`D:\Common\Packages\shims\acm.exe`, "scoop update; if ($?) { scoop update -g acm }"},
		{`C:\ProgramData\scoop\apps\acm\current\acm.exe`, "scoop update; if ($?) { scoop update -g acm }"},
		{`D:\Common\Packages\apps\acm-rollback\current\acm.exe`, "follow Scoop rollback in README to return to the standard acm installation"},
		{`C:\ProgramData\scoop\shims\acm-rollback.exe`, "follow Scoop rollback in README to return to the standard acm installation"},
		{`D:\Common\Packages-other\shims\acm.exe`, ""},
	} {
		t.Run(test.path, func(t *testing.T) {
			got := DetectPackageManagerInstall(test.path)
			if got.UpgradeCommand != test.upgrade || (got.Manager == "scoop") != (test.upgrade != "") {
				t.Fatalf("unexpected package manager: %+v", got)
			}
		})
	}
}

func TestCheckUpgradeFindsLatestAsset(t *testing.T) {
	server := newUpgradeTestServer(t, "0.2.0", []byte("binary"))
	defer server.Close()

	result, err := CheckUpgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "0.1.0",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Client:     server.Client(),
	})
	if err != nil {
		t.Fatalf("CheckUpgrade returned error: %v", err)
	}
	if result.CurrentVersion != "0.1.0" || result.LatestVersion != "0.2.0" {
		t.Fatalf("versions = current %q latest %q", result.CurrentVersion, result.LatestVersion)
	}
	if result.AssetName != "acm_0.2.0_linux_amd64.tar.gz" {
		t.Fatalf("asset = %q", result.AssetName)
	}
	if result.AlreadyLatest {
		t.Fatalf("expected update available")
	}
}

func TestCheckUpgradeDetectsAlreadyLatest(t *testing.T) {
	server := newUpgradeTestServer(t, "0.2.0", []byte("binary"))
	defer server.Close()

	result, err := CheckUpgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "v0.2.0",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Client:     server.Client(),
	})
	if err != nil {
		t.Fatalf("CheckUpgrade returned error: %v", err)
	}
	if !result.AlreadyLatest {
		t.Fatalf("expected already latest")
	}
}

func TestUpgradeInstallsVerifiedArchive(t *testing.T) {
	const binary = "#!/bin/sh\nprintf 'acm 0.2.0\\n'\n"
	server := newUpgradeTestServer(t, "0.2.0", []byte(binary))
	defer server.Close()

	executable := filepath.Join(t.TempDir(), "acm")
	if err := os.WriteFile(executable, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}

	result, err := Upgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "0.1.0",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Executable: executable,
		Client:     server.Client(),
	})
	if err != nil {
		t.Fatalf("Upgrade returned error: %v", err)
	}
	if !result.Updated {
		t.Fatalf("expected update")
	}
	got, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	if string(got) != binary {
		t.Fatalf("executable = %q", string(got))
	}
	old, err := os.ReadFile(executable + ".old")
	if err != nil {
		t.Fatalf("read old executable: %v", err)
	}
	if string(old) != "old-binary" {
		t.Fatalf("old executable = %q", string(old))
	}
}

func TestUpgradeRejectsChecksumMismatch(t *testing.T) {
	server := newUpgradeTestServerWithChecksum(t, "0.2.0", []byte("new-binary"), "bad")
	defer server.Close()

	_, err := Upgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "0.1.0",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Executable: filepath.Join(t.TempDir(), "acm"),
		Client:     server.Client(),
	})
	if err == nil {
		t.Fatalf("expected checksum error")
	}
}

func TestUpgradeRejectsUnrunnableVerifiedExecutable(t *testing.T) {
	server := newUpgradeTestServer(t, "0.2.0", []byte("not an executable"))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "acm")
	for file, content := range map[string]string{path: "current", path + ".old": "previous"} {
		if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Upgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL, Current: "0.1.0", GOOS: "linux",
		GOARCH: "amd64", Executable: path, Client: server.Client(),
	})
	if !errors.Is(err, ErrUpgradeInstall) {
		t.Fatalf("upgrade error = %v", err)
	}
	for file, want := range map[string]string{path: "current", path + ".old": "previous"} {
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, %v", filepath.Base(file), data, err)
		}
	}
}

func TestUpgradeWindowsUnsupportedForInstall(t *testing.T) {
	server := newUpgradeTestServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	_, err := Upgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "0.1.0",
		GOOS:       "windows",
		GOARCH:     "amd64",
		Client:     server.Client(),
	})
	if err != ErrSelfUpdateUnsupported {
		t.Fatalf("error = %v, want ErrSelfUpdateUnsupported", err)
	}
}

func TestDetectPackageManagerInstall(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		manager string
		command string
	}{
		{
			name:    "homebrew mac",
			path:    "/opt/homebrew/Cellar/acm/0.2.0/bin/acm",
			manager: "homebrew",
			command: "brew update && brew upgrade acm",
		},
		{
			name:    "homebrew extracted formula",
			path:    "/opt/homebrew/Cellar/acm@0.1.0/0.1.0/bin/acm",
			manager: "homebrew",
			command: "follow Homebrew rollback in README to unlink the versioned keg and link acm",
		},
		{
			name:    "homebrew linux",
			path:    "/home/linuxbrew/.linuxbrew/Cellar/acm/0.2.0/bin/acm",
			manager: "homebrew",
			command: "brew update && brew upgrade acm",
		},
		{
			name:    "scoop app",
			path:    `C:\Users\me\scoop\apps\acm\current\acm.exe`,
			manager: "scoop",
			command: "scoop update; if ($?) { scoop update acm }",
		},
		{
			name:    "scoop shim",
			path:    `C:\Users\me\scoop\shims\acm.exe`,
			manager: "scoop",
			command: "scoop update; if ($?) { scoop update acm }",
		},
		{
			name:    "scoop rollback app",
			path:    `C:\Users\me\scoop\apps\acm-rollback\current\acm.exe`,
			manager: "scoop",
			command: "follow Scoop rollback in README to return to the standard acm installation",
		},
		{
			name:    "scoop rollback shim",
			path:    `C:\Users\me\scoop\shims\acm-rollback.exe`,
			manager: "scoop",
			command: "follow Scoop rollback in README to return to the standard acm installation",
		},
		{
			name: "manual local bin",
			path: "/Users/me/.local/bin/acm",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := DetectPackageManagerInstall(test.path)
			if got.Manager != test.manager || got.UpgradeCommand != test.command {
				t.Fatalf("DetectPackageManagerInstall() = %#v, want manager %q command %q", got, test.manager, test.command)
			}
		})
	}
}

func TestPreChannelSelectsHighestPublishedRelease(t *testing.T) {
	server := newChannelReleaseServer(t, `[
		{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","browser_download_url":"https://github.com/old"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.3","prerelease":true,"published_at":"2026-12-05T11:03:29Z","assets":[{"name":"acm_0.1.0-pre.3_linux_amd64.tar.gz","browser_download_url":"https://github.com/pre3"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.10","prerelease":true,"published_at":"2026-12-05T12:00:00Z","assets":[{"name":"acm_0.1.0-pre.10_linux_amd64.tar.gz","browser_download_url":"https://github.com/pre10"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]},
		{"draft":false,"tag_name":"v0.2.0","prerelease":false,"published_at":"2026-12-06T00:00:00Z","assets":[{"name":"acm_0.2.0_linux_amd64.tar.gz","browser_download_url":"https://github.com/formal"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","browser_download_url":"https://github.com/old"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`)
	defer server.Close()

	pre, err := CheckUpgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "v0.1.0-pre.2",
		Channel:    "pre",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Client:     server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if pre.Channel != "pre" || pre.AlreadyLatest || pre.LatestVersion != "0.2.0" {
		t.Fatalf("pre channel = %#v", pre)
	}

	onlyPre := newChannelReleaseServer(t, `[
		{"tag_name":"v9.0.0","draft":true,"prerelease":false,"assets":[]},
		{"draft":false,"tag_name":"v0.1.0-pre.10","prerelease":true,"published_at":"2026-12-05T12:00:00Z","assets":[{"name":"acm_0.1.0-pre.10_linux_amd64.tar.gz","browser_download_url":"https://github.com/pre10"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.3","prerelease":true,"published_at":"2026-12-05T11:03:29Z","assets":[{"name":"acm_0.1.0-pre.3_linux_amd64.tar.gz","browser_download_url":"https://github.com/pre3"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z"}`)
	defer onlyPre.Close()
	selected, err := CheckUpgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: onlyPre.URL,
		Current:    "v0.1.0-pre.4",
		Channel:    "pre",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Client:     onlyPre.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected.AlreadyLatest || selected.LatestVersion != "0.1.0-pre.10" {
		t.Fatalf("pre selection = %#v", selected)
	}

	current, err := CheckUpgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: onlyPre.URL,
		Current:    "0.1.0-pre.10",
		Channel:    "pre",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Client:     onlyPre.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !current.AlreadyLatest || current.LatestVersion != "0.1.0-pre.10" {
		t.Fatalf("current = %#v", current)
	}
}

func TestChannelsAcceptFormalReleasePublishedBeforePreview(t *testing.T) {
	server := newChannelReleaseServer(t, `[
		{"draft":false,"tag_name":"v0.1.0-pre.4","prerelease":true,"published_at":"2026-12-05T12:03:14Z","assets":[]},
		{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","browser_download_url":"https://github.com/old"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","browser_download_url":"https://github.com/old"},{"name":"checksums.txt","browser_download_url":"https://github.com/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"https://github.com/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`)
	defer server.Close()

	for _, channel := range []string{"stable", "pre"} {
		result, err := CheckUpgrade(context.Background(), UpgradeOptions{
			WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL,
			Current:    "v0.1.0-pre.4",
			Channel:    channel,
			GOOS:       "linux",
			GOARCH:     "amd64",
			Client:     server.Client(),
		})
		if err != nil || result.LatestVersion != "0.1.20" {
			t.Fatalf("%s result = %#v, error = %v", channel, result, err)
		}
	}
}

func TestCompareReleaseVersions(t *testing.T) {
	cases := []struct {
		next, current string
		want          int
	}{
		{"v0.1.0-pre.10", "v0.1.0-pre.5", 1},
		{"v0.1.0-pre.5", "v0.1.0-pre.10", -1},
		{"v0.1.0", "v0.1.0-pre.10", 1},
		{"v0.1.1-pre.1", "v0.1.0", 1},
		{"v0.1.0-pre.1", "v0.1.0", -1},
	}
	for _, test := range cases {
		got, err := compareReleaseVersions(test.next, test.current)
		if err != nil || got != test.want {
			t.Fatalf("compare %s %s = %d %v, want %d", test.next, test.current, got, err, test.want)
		}
	}
}

func TestUpdateChannelFile(t *testing.T) {
	home := t.TempDir()
	channel, err := ReadUpdateChannel(home)
	if err != nil || channel != "" {
		t.Fatalf("default channel = %q %v", channel, err)
	}
	if err := WriteUpdateChannel(home, "pre"); err != nil {
		t.Fatal(err)
	}
	channel, err = ReadUpdateChannel(home)
	if err != nil || channel != "pre" {
		t.Fatalf("saved channel = %q %v", channel, err)
	}
	if err := WriteUpdateChannel(home, "stable"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "update.json")); !os.IsNotExist(err) {
		t.Fatalf("stable channel left settings: %v", err)
	}
}

func TestUpgradeRefusesPackageManagedInstall(t *testing.T) {
	server := newUpgradeTestServer(t, "0.2.0", []byte("new-binary"))
	defer server.Close()

	_, err := Upgrade(context.Background(), UpgradeOptions{
		WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: server.URL,
		Current:    "0.1.0",
		GOOS:       "linux",
		GOARCH:     "amd64",
		Executable: "/home/linuxbrew/.linuxbrew/Cellar/acm/0.1.0/bin/acm",
		Client:     server.Client(),
	})
	if err != ErrPackageManagedInstall {
		t.Fatalf("error = %v, want ErrPackageManagedInstall", err)
	}
}

func newUpgradeTestServer(t *testing.T, version string, binary []byte) *httptest.Server {
	t.Helper()
	archive := makeTarGzip(t, binary)
	sum := sha256.Sum256(archive)
	return newUpgradeTestServerWithChecksum(t, version, binary, hex.EncodeToString(sum[:]))
}

func newUpgradeTestServerWithChecksum(t *testing.T, version string, binary []byte, checksum string) *httptest.Server {
	t.Helper()
	archive := makeTarGzip(t, binary)
	assetName := fmt.Sprintf("acm_%s_linux_amd64.tar.gz", version)
	windowsAsset := fmt.Sprintf("acm_%s_windows_amd64.zip", version)

	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"draft":false,"tag_name":"v%s","prerelease":false,"assets":[{"name":"%s","browser_download_url":"%s/%s"},{"name":"%s","browser_download_url":"%s/%s"},{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"},{"name":"checksums.txt.sig","browser_download_url":"%s/checksums.txt.sig"},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`,
				version, assetName, server.URL, assetName, windowsAsset, server.URL, windowsAsset, server.URL, server.URL)
		case "/repos/dotaikit/acm/releases":
			fmt.Fprintf(w, `[{"draft":false,"tag_name":"v%s","prerelease":false}]`, version)
		case "/" + assetName:
			_, _ = w.Write(archive)
		case "/" + windowsAsset:
			_, _ = w.Write([]byte("zip"))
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

func newChannelReleaseServer(t *testing.T, list, latest string) *httptest.Server {
	t.Helper()
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			fmt.Fprint(w, list)
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprint(w, latest)
		default:
			http.NotFound(w, r)
		}
	}))
}

func makeTarGzip(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{
		Name: "acm_0.2.0_linux_amd64/acm",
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
