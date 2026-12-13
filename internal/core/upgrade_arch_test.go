package core

import (
	"acm/internal/releasetest"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestUpgradeSelectsNativeDarwinArm64(t *testing.T) {
	assets := []string{
		"acm_0.2.0_darwin_amd64.tar.gz",
		"acm_0.2.0_darwin_arm64.tar.gz",
		"acm_0.2.0_linux_amd64.tar.gz",
		"acm_0.2.0_linux_arm64.tar.gz",
		"checksums.txt",
		"checksums.txt.sig",
		"checksums.txt.sshsig",
	}
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/dotaikit/acm/releases/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"draft":false,"tag_name":"v0.2.0","prerelease":false,"assets":[`)
		for i, name := range assets {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"name":"%s","browser_download_url":"%s/%s"}`, name, server.URL, name)
		}
		fmt.Fprint(w, "]}")
	}))
	defer server.Close()

	original := hostArchProbe
	t.Cleanup(func() { hostArchProbe = original })

	cases := []struct {
		name                string
		goos, goarch        string
		translated, silicon bool
		callProbe           bool
		want                string
	}{
		{name: "rosetta", goos: "darwin", translated: true, callProbe: true, want: "acm_0.2.0_darwin_arm64.tar.gz"},
		{name: "apple silicon", goos: "darwin", silicon: true, callProbe: true, want: "acm_0.2.0_darwin_arm64.tar.gz"},
		{name: "translated apple silicon", goos: "darwin", translated: true, silicon: true, callProbe: true, want: "acm_0.2.0_darwin_arm64.tar.gz"},
		{name: "intel", goos: "darwin", callProbe: true, want: "acm_0.2.0_darwin_" + runtime.GOARCH + ".tar.gz"},
		{name: "explicit amd64", goos: "darwin", goarch: "amd64", translated: true, silicon: true, want: "acm_0.2.0_darwin_amd64.tar.gz"},
		{name: "explicit arm64", goos: "darwin", goarch: "arm64", want: "acm_0.2.0_darwin_arm64.tar.gz"},
		{name: "linux ignores probe", goos: "linux", translated: true, silicon: true, want: "acm_0.2.0_linux_" + runtime.GOARCH + ".tar.gz"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			called := false
			hostArchProbe = func() (bool, bool) {
				called = true
				return test.translated, test.silicon
			}
			result, err := CheckUpgrade(context.Background(), UpgradeOptions{
				WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
				APIBaseURL: server.URL,
				Current:    "0.1.0",
				GOOS:       test.goos,
				GOARCH:     test.goarch,
				Client:     server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.AssetName != test.want {
				t.Fatalf("asset = %q, want %q", result.AssetName, test.want)
			}
			if called != test.callProbe {
				t.Fatalf("probe called = %v, want %v", called, test.callProbe)
			}
		})
	}
	t.Run("same-version Rosetta reinstall", func(t *testing.T) {
		hostArchProbe = func() (bool, bool) { return true, true }
		result, err := CheckUpgrade(context.Background(), UpgradeOptions{
			WithdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
			APIBaseURL: server.URL, Current: "0.2.0", GOOS: "darwin", Client: server.Client(),
		})
		if err != nil || result.AlreadyLatest || !result.ReinstallForArchitecture ||
			result.AssetName != "acm_0.2.0_darwin_arm64.tar.gz" {
			t.Fatalf("same-version translated check = %+v, %v", result, err)
		}
	})
}
