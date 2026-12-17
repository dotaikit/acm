package core

import (
	"acm/internal/releasetest"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
				ReleaseKey: releasetest.PublicKey(),
				APIBaseURL: server.URL, Owner: "example", Repo: "acm", Current: "1.0.0", Client: server.Client(),
			})
			if !errors.Is(err, ErrNoStableRelease) {
				t.Fatalf("malformed release was not rejected: %v", err)
			}
		})
	}
}

func TestDetectPackageManagerInstallScoopRoots(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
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
	options := upgradeTestOptions(t, "binary", "")
	result, err := CheckUpgrade(t.Context(), options)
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
	options := upgradeTestOptions(t, "binary", "")
	options.Current = "v0.2.0"
	result, err := CheckUpgrade(t.Context(), options)
	if err != nil {
		t.Fatalf("CheckUpgrade returned error: %v", err)
	}
	if !result.AlreadyLatest {
		t.Fatalf("expected already latest")
	}
}

func TestUpgradeInstallsVerifiedArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("self-upgrade runs a POSIX shell executable and replaces the live binary")
	}
	const binary = "#!/bin/sh\nprintf 'acm 0.2.0\\n'\n"
	options := upgradeTestOptions(t, binary, "")

	executable := filepath.Join(t.TempDir(), "acm")
	if err := os.WriteFile(executable, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}

	options.Executable = executable
	check, err := CheckUpgrade(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	result, err := InstallUpgrade(t.Context(), options, check)
	if err != nil {
		t.Fatalf("InstallUpgrade returned error: %v", err)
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
	for _, checksum := range []string{"bad", strings.Repeat("0", 64)} {
		options := upgradeTestOptions(t, "new-binary", checksum)
		options.Executable = filepath.Join(t.TempDir(), "acm")
		check, err := CheckUpgrade(t.Context(), options)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := InstallUpgrade(t.Context(), options, check); !errors.Is(err, ErrUpgradeVerification) {
			t.Fatalf("checksum %q: expected verification failure, got %v", checksum, err)
		}
	}
}

func TestExtractBinaryRejectsUnexpectedFormats(t *testing.T) {
	archive, err := os.CreateTemp(t.TempDir(), "archive")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if _, err := archive.Write(releasetest.TarGzip(t, "acm", []byte("binary"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acm.zip", "acm.tar", "acm.tar.gz.bak"} {
		if _, err := extractBinary(archive, name); err == nil {
			t.Fatalf("accepted unexpected archive name %q", name)
		}
	}
}

func TestUpgradeRejectsUnrunnableVerifiedExecutable(t *testing.T) {
	options := upgradeTestOptions(t, "not an executable", "")
	path := filepath.Join(t.TempDir(), "acm")
	for file, content := range map[string]string{path: "current", path + ".old": "previous"} {
		if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	options.Executable = path
	check, err := CheckUpgrade(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	_, err = InstallUpgrade(t.Context(), options, check)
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
	options := upgradeTestOptions(t, "new-binary", "")
	options.GOOS = "windows"
	check, err := CheckUpgrade(t.Context(), options)
	if err != nil || check.AssetName != "acm_0.2.0_windows_amd64.zip" {
		t.Fatalf("Windows check = %+v, %v", check, err)
	}
	_, err = InstallUpgrade(t.Context(), options, check)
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
		{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.3","prerelease":true,"published_at":"2026-12-05T11:03:29Z","assets":[{"name":"acm_0.1.0-pre.3_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.10","prerelease":true,"published_at":"2026-12-05T12:00:00Z","assets":[{"name":"acm_0.1.0-pre.10_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]},
		{"draft":false,"tag_name":"v0.2.0","prerelease":false,"published_at":"2026-12-06T00:00:00Z","assets":[{"name":"acm_0.2.0_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]}`)
	defer server.Close()

	pre, err := CheckUpgrade(context.Background(), UpgradeOptions{
		ReleaseKey: releasetest.PublicKey(),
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
		{"draft":false,"tag_name":"v0.1.0-pre.10","prerelease":true,"published_at":"2026-12-05T12:00:00Z","assets":[{"name":"acm_0.1.0-pre.10_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]},
		{"draft":false,"tag_name":"v0.1.0-pre.3","prerelease":true,"published_at":"2026-12-05T11:03:29Z","assets":[{"name":"acm_0.1.0-pre.3_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z"}`)
	defer onlyPre.Close()
	selected, err := CheckUpgrade(context.Background(), UpgradeOptions{
		ReleaseKey: releasetest.PublicKey(),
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
		ReleaseKey: releasetest.PublicKey(),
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
		{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]}
	]`, `{"draft":false,"tag_name":"v0.1.20","prerelease":false,"published_at":"2026-07-10T06:24:10Z","assets":[{"name":"acm_0.1.20_linux_amd64.tar.gz","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/1"},{"name":"checksums.txt","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/2"},{"name":"checksums.txt.sig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/3"},{"name":"checksums.txt.sshsig","url":"https://api.github.com/repos/dotaikit/acm/releases/assets/4"}]}`)
	defer server.Close()

	for _, channel := range []string{"stable", "pre"} {
		result, err := CheckUpgrade(context.Background(), UpgradeOptions{
			ReleaseKey: releasetest.PublicKey(),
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
	options := upgradeTestOptions(t, "new-binary", "")
	options.Executable = "/home/linuxbrew/.linuxbrew/Cellar/acm/0.1.0/bin/acm"
	check, err := CheckUpgrade(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	_, err = InstallUpgrade(t.Context(), options, check)
	if err != ErrPackageManagedInstall {
		t.Fatalf("error = %v, want ErrPackageManagedInstall", err)
	}
}

func upgradeTestOptions(t *testing.T, binary, checksum string) UpgradeOptions {
	t.Helper()
	archive := releasetest.TarGzip(t, "acm_0.2.0_linux_amd64/acm", []byte(binary))
	server := releasetest.NewServer("0.2.0", archive, checksum,
		releasetest.Asset{Name: "acm_0.2.0_windows_amd64.zip", Data: []byte("zip")})
	t.Cleanup(server.Close)
	return UpgradeOptions{
		ReleaseKey: releasetest.PublicKey(), APIBaseURL: server.URL, Client: server.Client(),
		Current: "0.1.0", GOOS: "linux", GOARCH: "amd64",
	}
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
