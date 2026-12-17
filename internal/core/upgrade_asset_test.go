package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"acm/internal/releasetest"
)

type assetTransport func(*http.Request) (*http.Response, error)

func (f assetTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpgradeUsesAPIAssetsAndVerifiesRedirectedDownloads(t *testing.T) {
	const apiPath = "/repos/dotaikit/acm/releases"
	const name = "acm_2.0.0_linux_amd64.tar.gz"
	const assetHost = "release-assets.githubusercontent.com"
	const metadata = `{"draft":false,"prerelease":false,"tag_name":"v2.0.0","assets":[
		{"name":"` + name + `","url":"https://api.github.com` + apiPath + `/assets/1","browser_download_url":"https://github.com/forbidden"},
		{"name":"checksums.txt","url":"https://api.github.com` + apiPath + `/assets/2"},
		{"name":"checksums.txt.sig","url":"https://api.github.com` + apiPath + `/assets/3"},
		{"name":"checksums.txt.sshsig","url":"https://api.github.com` + apiPath + `/assets/4"}]}`
	manifest := releasetest.Manifest("2.0.0", strings.Repeat("0", 64), name)
	for _, badSignature := range []bool{true, false} {
		signature := releasetest.Sign(manifest)
		want := "checksum mismatch"
		requests := "23"
		if badSignature {
			signature[0] ^= 1
			want = "signature"
		} else {
			requests += "1"
		}
		files := map[string][]byte{"1": []byte("tampered"), "2": manifest, "3": signature}
		var api, storage string
		client := &http.Client{Transport: assetTransport(func(r *http.Request) (*http.Response, error) {
			response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody, Request: r}
			switch r.URL.Host {
			case "api.github.com":
				if r.URL.Path == apiPath+"/latest" {
					if r.Header.Get("Accept") != "application/vnd.github+json" {
						t.Fatal("wrong metadata accept header")
					}
					response.Body = io.NopCloser(strings.NewReader(metadata))
					return response, nil
				}
				id := strings.TrimPrefix(r.URL.Path, apiPath+"/assets/")
				if files[id] == nil || r.Header.Get("Accept") != "application/octet-stream" {
					t.Fatal("wrong asset endpoint or accept header")
				}
				api += id
				response.StatusCode = http.StatusFound
				response.Header.Set("Location", "https://"+assetHost+"/"+id+"?signature=secret")
			case assetHost:
				if r.Header.Get("Referer") != "" || r.URL.Query().Get("signature") != "secret" {
					t.Fatal("unexpected redirect headers or query")
				}
				id := strings.TrimPrefix(r.URL.Path, "/")
				storage += id
				response.Body = io.NopCloser(bytes.NewReader(files[id]))
			default:
				t.Fatalf("unexpected host %s", r.URL.Host)
			}
			return response, nil
		})}
		path := filepath.Join(t.TempDir(), "acm")
		if err := os.WriteFile(path, []byte("kept"), 0o755); err != nil {
			t.Fatal(err)
		}
		opts := UpgradeOptions{Client: client, ReleaseKey: releasetest.PublicKey(), Executable: path, Current: "1.0.0", GOOS: "linux", GOARCH: "amd64"}
		result, err := CheckUpgrade(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		_, err = InstallUpgrade(t.Context(), opts, result)
		if !errors.Is(err, ErrUpgradeVerification) || !strings.Contains(err.Error(), want) || api != requests || storage != requests {
			t.Fatalf("verification %v, API requests %q, storage requests %q", err, api, storage)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "kept" {
			t.Fatal("failed verification changed executable")
		}
	}
}

func TestUpgradeAssetRedirectOrigins(t *testing.T) {
	const start = "https://api.github.com/repos/dotaikit/acm/releases/assets/1"
	for _, host := range []string{"api.github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com", "github.com", "api.github.com:444", "release-assets.githubusercontent.com.example", "user@objects.githubusercontent.com"} {
		allowed := host == "api.github.com" || host == "objects.githubusercontent.com" || host == "release-assets.githubusercontent.com"
		requests := 0
		client := &http.Client{Transport: assetTransport(func(r *http.Request) (*http.Response, error) {
			requests++
			response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody, Request: r}
			if requests == 1 {
				response.StatusCode = http.StatusFound
				response.Header.Set("Location", "https://"+host+"/asset?signature=secret")
			}
			return response, nil
		})}
		response, err := startUpgradeDownload(t.Context(), client, start, DefaultGitHubAPIBaseURL)
		if response != nil {
			response.Body.Close()
		}
		if allowed && (err != nil || requests != 2) || !allowed && (err == nil || requests != 1 || strings.Contains(err.Error(), "secret")) {
			t.Errorf("redirect to %s made %d requests, error %v", host, requests, err)
		}
	}
}

func TestUpgradeNetworkCauseOmitsSignedURL(t *testing.T) {
	target, _ := url.Parse("https://api.github.com")
	const signed = "https://release-assets.githubusercontent.com/private?signature=secret"
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, "dial: " + syscall.ECONNREFUSED.Error()},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Name: "secret", Err: "no such host"}}, "DNS: no such host"},
		{fmt.Errorf("read %s: %w", signed, io.ErrUnexpectedEOF), "unexpected EOF"},
		{&net.OpError{Op: "read", Err: errors.New(signed)}, "read failed"},
	} {
		err := safeUpgradeNetworkError(context.Background(), &url.Error{Op: "Get", URL: signed, Err: tc.cause}, target, http.DefaultClient)
		if !errors.Is(err, ErrUpgradeNetwork) || !strings.Contains(err.Error(), tc.want) || strings.ContainsAny(err.Error(), "?/") || strings.Contains(err.Error(), "secret") {
			t.Errorf("unsafe or incomplete diagnostic %q, want %q", err, tc.want)
		}
	}
}
