package core

import (
	"acm/internal/releasetest"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestReleaseRedirectsStayOnAllowedOrigins(t *testing.T) {
	for _, stage := range []string{"stable", "pre", "checksum", "archive"} {
		for _, scheme := range []string{"http", "https"} {
			t.Run(stage+"-"+scheme, func(t *testing.T) {
				var visited atomic.Int32
				handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { visited.Add(1) })
				var destination *httptest.Server
				if scheme == "https" {
					destination = httptest.NewTLSServer(handler)
				} else {
					destination = httptest.NewServer(handler)
				}
				defer destination.Close()
				const asset = "acm_2.0.0_linux_amd64.tar.gz"
				origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/checksum":
						if stage == "checksum" {
							http.Redirect(w, r, destination.URL, http.StatusFound)
							return
						}
						_, _ = w.Write(releasetest.Manifest("2.0.0", fmt.Sprintf("%064x", 1), asset))
					case "/checksum.sig":
						_, _ = w.Write(releasetest.Sign(releasetest.Manifest("2.0.0", fmt.Sprintf("%064x", 1), asset)))
					case "/archive":
						http.Redirect(w, r, destination.URL, http.StatusFound)
					default:
						if stage == "stable" || stage == "pre" {
							http.Redirect(w, r, destination.URL, http.StatusFound)
							return
						}
						fmt.Fprintf(w, `{"tag_name":"v2.0.0","draft":false,"prerelease":false,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q},{"name":"checksums.txt.sig","browser_download_url":%q},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`,
							asset, "https://"+r.Host+"/archive", "https://"+r.Host+"/checksum", "https://"+r.Host+"/checksum.sig")
					}
				}))
				defer origin.Close()
				executable := filepath.Join(t.TempDir(), "acm")
				for _, path := range []string{executable, filepath.Join(filepath.Dir(executable), "acm.old")} {
					if err := os.WriteFile(path, []byte("kept\n"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				options := UpgradeOptions{ReleaseKey: releasetest.PublicKey(), APIBaseURL: origin.URL, Client: origin.Client(), Current: "1.0.0", Executable: executable, GOOS: "linux", GOARCH: "amd64"}
				if stage == "pre" {
					options.Channel = "pre"
				}
				result, err := CheckUpgrade(t.Context(), options)
				if stage == "checksum" || stage == "archive" {
					if err != nil {
						t.Fatal(err)
					}
					result, err = InstallUpgrade(t.Context(), options, result)
				}
				if err == nil || result.Updated || visited.Load() != 0 {
					t.Fatalf("redirect result = %#v, %v, forbidden requests = %d", result, err, visited.Load())
				}
				for _, path := range []string{executable, filepath.Join(filepath.Dir(executable), "acm.old")} {
					data, err := os.ReadFile(path)
					if err != nil || string(data) != "kept\n" {
						t.Fatalf("protected executable changed: %v", err)
					}
				}
			})
		}
	}
}

func TestReleaseRejectsAmbiguousMetadataAndChecksum(t *testing.T) {
	for _, extra := range []string{" {}", strings.Repeat(" ", releaseMetadataLimit)} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"tag_name":"v1.0.0","draft":false,"prerelease":false}`, extra)
		}))
		var release releaseInfo
		err := getReleaseJSON(context.Background(), UpgradeOptions{ReleaseKey: releasetest.PublicKey(), Client: server.Client(), APIBaseURL: server.URL}, server.URL, &release)
		server.Close()
		if err == nil {
			t.Fatal("accepted ambiguous release metadata")
		}
	}
	checksum := strings.Repeat("1", 64)
	body := fmt.Sprintf("%s  archive\n%s *archive\n", checksum, checksum)
	if _, err := checksumFor([]byte(body), "archive"); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("checksum = %v", err)
	}
}

func TestReleaseNetworkErrorIdentifiesProxyAndHost(t *testing.T) {
	target, _ := url.Parse("https://release-assets.githubusercontent.com/private?fixture=canary")
	proxy, _ := url.Parse("http://fixture:canary@proxy.example:1234")
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
	err := safeUpgradeNetworkError(context.Background(), &net.OpError{Op: "read", Err: syscall.ECONNRESET}, target, client)
	if !errors.Is(err, ErrUpgradeNetwork) || err.Error() != "proxy connection reset for release-assets.githubusercontent.com" {
		t.Fatalf("unsafe or incomplete diagnostic: %v", err)
	}
}
