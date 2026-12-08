package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRunUpgradeInstallsConfirmedReleaseWithoutRequery(t *testing.T) {
	const version = "0.2.0"
	const asset = "acm_0.2.0_linux_amd64.tar.gz"
	archive := makeCLITarGzip(t, []byte("confirmed-release"))
	var lists, latest atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			if lists.Add(1) > 1 {
				http.Error(w, "release list changed", http.StatusGone)
				return
			}
			fmt.Fprint(w, "[]")
		case "/repos/dotaikit/acm/releases/latest":
			if latest.Add(1) > 1 {
				http.Error(w, "latest release changed", http.StatusGone)
				return
			}
			fmt.Fprintf(w, `{"tag_name":"v%s","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
				version, asset, "http://"+r.Host+"/archive", "http://"+r.Host+"/checksum")
		case "/archive":
			_, _ = w.Write(archive)
		case "/checksum":
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(archive), asset)
		}
	}))
	defer server.Close()

	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, "original", 0o755)
	var stdout, stderr bytes.Buffer
	var refreshed []string
	code := RunWithOptions([]string{"upgrade"}, &stdout, &stderr, Options{
		Home: home, Stdin: strings.NewReader("yes\n"), IsTerminal: func() bool { return true },
		Upgrade: UpgradeOptions{APIBaseURL: server.URL, GOOS: "linux", GOARCH: "amd64", Executable: path, Client: server.Client(),
			RefreshShims: func(executable string) error { refreshed = append(refreshed, executable); return nil }},
	})
	// The new binary is asked to rewrite the shims, once, after the swap.
	if len(refreshed) != 1 || refreshed[0] != path {
		t.Fatalf("shim refresh = %v", refreshed)
	}
	data, err := os.ReadFile(path)
	question := ") with " + version + ". The current binary is kept as " + path + ".old. Continue? [y/N] "
	if code != 0 || !strings.HasPrefix(stderr.String(), "This replaces "+path+" (") || !strings.HasSuffix(stderr.String(), question) || err != nil || string(data) != "confirmed-release" {
		t.Fatalf("confirmed release not installed, exit=%d, read error=%v", code, err)
	}
	if lists.Load() != 1 || latest.Load() != 1 ||
		strings.Contains(stdout.String(), "This replaces") ||
		!strings.Contains(stdout.String(), "updated acm to "+version) {
		t.Fatal("confirmation, installed release, and query count disagree")
	}
}

func TestRunUpgradeFailureStagesPreserveBinaryAndRedactURLs(t *testing.T) {
	const canary = "fixture-url-canary"
	const asset = "acm_0.2.0_linux_amd64.tar.gz"
	const retry = "Check the network connection, then retry 'acm upgrade'."
	for _, tc := range []struct{ stage, message, next string }{
		{"query", "release query failed: fetch releases: HTTP status 502", retry},
		{"checksum download", "download failed (checksum): HTTP status 502", retry},
		{"archive download", "download failed (archive): HTTP status 502", retry},
		{"verification", "verification failed: checksum mismatch", "The release files may be invalid. Report the failure before attempting another installation."},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/dotaikit/acm/releases":
					if tc.stage == "query" {
						http.Error(w, canary, http.StatusBadGateway)
						return
					}
					fmt.Fprint(w, "[]")
				case "/repos/dotaikit/acm/releases/latest":
					fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
						asset, "http://"+r.Host+"/archive?canary="+canary, "http://"+r.Host+"/checksum?canary="+canary)
				case "/checksum":
					if tc.stage == "checksum download" {
						http.Error(w, canary, http.StatusBadGateway)
						return
					}
					fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
				case "/archive":
					if tc.stage == "archive download" {
						http.Error(w, canary, http.StatusBadGateway)
						return
					}
					fmt.Fprint(w, "archive with different checksum")
				}
			}))
			defer server.Close()
			home := t.TempDir()
			path := filepath.Join(home, "acm")
			mustWriteFile(t, path, "original", 0o755)
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, Options{
				Home:    home,
				Upgrade: UpgradeOptions{APIBaseURL: server.URL, GOOS: "linux", GOARCH: "amd64", Executable: path, Client: server.Client()},
			})
			want := "acm: error: " + tc.message + ". Current version kept. " + tc.next + "\n"
			if code != 1 || stderr.String() != want {
				t.Fatal("incorrect exit code or upgrade diagnostic")
			}
			if text := stdout.String() + stderr.String(); strings.Contains(text, canary) || strings.Contains(text, "://") {
				t.Fatal("upgrade printed URL data")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "original" {
				t.Fatal("upgrade changed the installed binary")
			}
			if _, err := os.Stat(path + ".old"); !os.IsNotExist(err) {
				t.Fatal("upgrade created a backup before verifying the release")
			}
		})
	}
}

func TestRunUpgradeChannelRepairAndNetworkRetry(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, ".acm", "update.json"), "{", 0o600)
	var stdout, stderr bytes.Buffer
	options := Options{
		Home:    home,
		Upgrade: UpgradeOptions{Client: &http.Client{Transport: failingUpgradeTransport{}}},
	}
	if code := RunWithOptions([]string{"upgrade", "--check"}, &stdout, &stderr, options); code != 1 ||
		stderr.String() != "acm: error: invalid update channel settings. Current version kept. Reset the channel with 'acm upgrade channel stable' or 'acm upgrade channel pre'.\n" {
		t.Fatalf("saved channel error, exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := RunWithOptions([]string{"upgrade", "channel", "pre"}, &stdout, &stderr, options); code != 0 || stderr.Len() != 0 {
		t.Fatalf("channel repair, exit %d, stderr %q", code, stderr.String())
	}
	if code := RunWithOptions([]string{"upgrade", "--check", "--pre"}, &stdout, &stderr, options); code != 1 ||
		stderr.String() != "acm: error: release query failed: fetch releases: network request failed. Current version kept. Check the network connection, then retry 'acm upgrade --pre'.\n" {
		t.Fatalf("network error, exit %d, stderr %q", code, stderr.String())
	}
}

type failingUpgradeTransport struct{}

func (failingUpgradeTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("fixture transport error with https://fixture.invalid/secret")
}
