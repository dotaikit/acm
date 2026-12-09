//go:build linux

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"acm/internal/core"
)

const releaseHost = "api.github.com"

func fixtureReleaseVersion(versionText string) string {
	fields := strings.Fields(versionText)
	if len(fields) < 2 || fields[0] != "acm" {
		panic("--binary did not report an acm version")
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(fields[1], "v"), ".")
	number, ok := new(big.Int).SetString(major, 10)
	if !ok || number.Sign() < 0 {
		panic("--binary did not report a numeric major version")
	}
	// A higher major version makes the upgrade and download probes work
	// against stable, preview, and development versions of the binary.
	return number.Add(number, big.NewInt(1)).String() + ".0.0"
}

func measureUpgrade(acm cli, root, versionText, version string) {
	asset := fmt.Sprintf("acm_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	releasePath := "/repos/" + core.DefaultReleaseOwner + "/" + core.DefaultReleaseRepo + "/releases"
	canary := "redaction-canary"
	release := fmt.Sprintf(`{"draft":false,"tag_name":%q,"prerelease":false,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
		"v"+version, asset, "https://"+releaseHost+"/artifact?fixture="+canary, "https://"+releaseHost+"/checksums.txt?fixture="+canary)
	var stall atomic.Value
	stall.Store("")
	env, closeServer := localHTTPSFixture(root, releaseHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fault := stall.Load().(string)
		switch r.URL.Path {
		case releasePath:
			if fault == "later page" {
				if r.URL.Query().Get("page") == "1" {
					time.Sleep(2 * time.Second)
					_ = json.NewEncoder(w).Encode(make([]struct{}, 100))
					return
				}
				<-r.Context().Done()
				return
			}
			fmt.Fprint(w, "["+release+"]")
		case releasePath + "/latest":
			if fault == "latest" {
				<-r.Context().Done()
				return
			}
			fmt.Fprint(w, release)
		case "/checksums.txt":
			if fault == "checksum body" {
				stallBody(w, r, false)
				return
			}
			fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
		case "/artifact":
			if fault == "archive body" {
				stallBody(w, r, true)
				return
			}
			if fault == "HTTP status" {
				http.Error(w, canary, http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, "fixture release download")
		default:
			http.NotFound(w, r)
		}
	}))
	defer closeServer()

	measure("upgrade check", budget{p95: time.Second}, func() time.Duration {
		return acm.run("upgrade check", "", env, 0, []string{"latest: " + version, "status: update available"}, "upgrade", "--check")
	})
	before := treeDigest(root)
	assertFailure := func(result commandResult, label string, want ...string) {
		want = append(want, "Current version kept.")
		result.expect(label, 1, result.stderr, want...)
		if strings.Contains(result.stdout+result.stderr, canary) || strings.Contains(result.stdout+result.stderr, "://") {
			panic(label + ": upgrade error disclosed fixture URL data")
		}
		if treeDigest(root) != before {
			panic(label + ": failed upgrade changed the executable or fixtures")
		}
		acm.run(label+" preserved binary", "", nil, 0, []string{versionText}, "version")
	}
	measure("upgrade checksum mismatch", writeBudget, func() time.Duration {
		result := acm.execute("", env, "upgrade", "--yes")
		assertFailure(result, "upgrade checksum mismatch", "verification failed: checksum mismatch",
			"Report the failure before attempting another installation.")
		return result.duration
	})
	stall.Store("HTTP status")
	const retry = "Check the network connection, then retry 'acm upgrade'."
	assertFailure(acm.execute("", env, "upgrade", "--yes"), "upgrade HTTP status", "download failed (archive): HTTP status 502", retry)

	for _, probe := range []struct {
		fault, arg, message          string
		minTotal, maxTotal, maxFirst time.Duration
	}{
		{"later page", "--check", "release query failed: fetch releases: request timed out (query deadline exceeded (10s))", 10 * time.Second, 11 * time.Second, 1500 * time.Millisecond},
		{"latest", "--check", "release query failed: fetch latest release: request timed out (query deadline exceeded (10s))", 10 * time.Second, 11 * time.Second, 1500 * time.Millisecond},
		{"checksum body", "--yes", "download failed (checksum): no download progress", 5 * time.Second, 6 * time.Second, time.Second},
		{"archive body", "--yes", "download failed (archive): no download progress", 6 * time.Second, 7 * time.Second, time.Second},
	} {
		stall.Store(probe.fault)
		label := "upgrade stall " + probe.fault
		command := []string{"upgrade", probe.arg}
		retryHint := retry
		if probe.arg == "--check" {
			retryHint = "Check the network connection, then retry 'acm upgrade --check'."
		}
		if probe.fault == "later page" {
			command = append(command, "--pre")
			retryHint = "Check the network connection, then retry 'acm upgrade --check --pre'."
		}
		result := acm.execute("", env, command...)
		assertFailure(result, label, probe.message, retryHint)
		noticeCount := strings.Count(result.stderr, "checking the published version")
		if result.first <= 0 || probe.arg == "--check" && (noticeCount != 1 || result.first < time.Second) ||
			probe.arg == "--yes" && (noticeCount != 0 || !strings.Contains(result.stdout, "status: update available")) {
			panic(label + ": unexpected first output")
		}
		if result.duration < probe.minTotal {
			panic(label + ": fixture returned before deadline")
		}
		printSamples(label+" total", []time.Duration{result.duration}, budget{p95: probe.maxTotal})
		printSamples(label+" first output", []time.Duration{result.first}, budget{p95: probe.maxFirst})
	}
}

func stallBody(w http.ResponseWriter, r *http.Request, trickle bool) {
	controller := http.NewResponseController(w)
	fmt.Fprint(w, "partial")
	if controller.Flush() != nil {
		return
	}
	if trickle {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
			fmt.Fprint(w, "progress")
			if controller.Flush() != nil {
				return
			}
		}
	}
	<-r.Context().Done()
}

func localHTTPSFixture(root, hostname string, handler http.Handler) ([]string, func()) {
	server := httptest.NewUnstartedServer(handler)
	cert, trust := releaseCertificate(hostname)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	proxy := localReleaseProxy(hostname, server.Listener.Addr().String())
	trustPath := filepath.Join(root, hostname+".pem")
	must(os.WriteFile(trustPath, trust, 0o600))
	return []string{"HTTPS_PROXY=" + proxy.URL, "SSL_CERT_FILE=" + trustPath}, func() {
		proxy.Close()
		server.Close()
	}
}

func releaseCertificate(hostname string) (tls.Certificate, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		DNSNames:              []string{hostname},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	must(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// Tunnel only the fixture hostname and always dial the loopback fixture.
func localReleaseProxy(hostname, fixture string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != hostname+":443" {
			http.Error(w, "unexpected fixture request", http.StatusBadRequest)
			return
		}
		upstream, err := net.DialTimeout("tcp", fixture, time.Second)
		if err != nil {
			http.Error(w, "fixture unavailable", http.StatusBadGateway)
			return
		}
		defer upstream.Close()
		client, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer client.Close()
		if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		if err := rw.Flush(); err != nil {
			return
		}
		forwarded := make(chan struct{})
		go func() {
			defer close(forwarded)
			io.Copy(upstream, rw)
			upstream.Close()
		}()
		io.Copy(client, upstream)
		client.Close()
		<-forwarded
	}))
}
