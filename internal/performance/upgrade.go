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
	"acm/internal/releasetest"
)

const releaseHost = "api.github.com"
const releaseAssetHost = "release-assets.githubusercontent.com"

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

func measureUpgrade(acm cli, root, versionText, version string, signedFixture bool) {
	asset := fmt.Sprintf("acm_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	releasePath := "/repos/" + core.DefaultReleaseOwner + "/" + core.DefaultReleaseRepo + "/releases"
	canary := "redaction-canary"
	manifest := releasetest.Manifest(version, strings.Repeat("0", 64), asset)
	assets := releasePath + "/assets/"
	base := "https://" + releaseHost + assets
	release := fmt.Sprintf(`{"draft":false,"tag_name":%q,"prerelease":false,"assets":[{"name":%q,"url":%q},{"name":"checksums.txt","url":%q},{"name":"checksums.txt.sig","url":%q},{"name":"checksums.txt.sshsig","url":%q}]}`,
		"v"+version, asset, base+"1", base+"2", base+"3", base+"4")
	var stall atomic.Value
	stall.Store("")
	env, closeServer := localHTTPSFixture(acm.proxy, root, releaseHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		case assets + "1", assets + "2", assets + "3":
			if r.Host != releaseHost || r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "expected API download", http.StatusNotAcceptable)
				return
			}
			name := map[string]string{"1": "artifact", "2": "checksums.txt", "3": "checksums.txt.sig"}[strings.TrimPrefix(r.URL.Path, assets)]
			http.Redirect(w, r, "https://"+releaseAssetHost+"/"+name+"?fixture="+canary, http.StatusFound)
		case "/checksums.txt":
			if fault == "checksum body" {
				stallBody(w, r, false)
				return
			}
			_, _ = w.Write(manifest)
		case "/checksums.txt.sig":
			if !signedFixture {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(releasetest.Sign(manifest))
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
	}), releaseAssetHost)
	defer closeServer()

	measure("upgrade check", budget{p95: time.Second}, func() time.Duration {
		return acm.run("upgrade check", "", env, 0, []string{"New version:      " + version}, "upgrade", "--check")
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
	const retry = "Check the network connection, then retry 'acm upgrade'."
	if signedFixture {
		measure("upgrade checksum mismatch", writeBudget, func() time.Duration {
			result := acm.execute("", env, "upgrade", "--yes")
			assertFailure(result, "upgrade checksum mismatch", "verification failed: checksum mismatch",
				"Report the failure before attempting another installation.")
			return result.duration
		})
		stall.Store("HTTP status")
		assertFailure(acm.execute("", env, "upgrade", "--yes"), "upgrade HTTP status", "download failed (archive): HTTP status 502", retry)
	} else {
		measure("upgrade missing signature", writeBudget, func() time.Duration {
			result := acm.execute("", env, "upgrade", "--yes")
			assertFailure(result, "upgrade missing signature", "could not download release manifest signature",
				"Report the failure before attempting another installation.")
			return result.duration
		})
	}

	for _, probe := range []struct {
		fault, arg, message          string
		minTotal, maxTotal, maxFirst time.Duration
	}{
		{"later page", "--check", "release query failed: fetch releases: request timed out for api.github.com (query deadline exceeded (10s))", 10 * time.Second, 11 * time.Second, 11 * time.Second},
		{"latest", "--check", "release query failed: fetch latest release: request timed out for api.github.com (query deadline exceeded (10s))", 10 * time.Second, 11 * time.Second, 11 * time.Second},
		{"checksum body", "--yes", "download failed (checksum): no bytes received for 45s", 45 * time.Second, 47 * time.Second, time.Second},
		{"archive body", "--yes", "download failed (archive): no bytes received for 45s", 46 * time.Second, 48 * time.Second, time.Second},
	} {
		if probe.fault == "archive body" && !signedFixture {
			continue
		}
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
		checking := strings.Count(result.stderr, "Checking version\n")
		if result.first <= 0 || probe.arg == "--check" && checking != 0 ||
			probe.arg == "--yes" && (checking != 1 || !strings.Contains(result.stderr, "Downloading\n") || result.stdout != "") {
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

func localHTTPSFixture(proxy *fixtureProxy, root, hostname string, handler http.Handler, aliases ...string) ([]string, func()) {
	server := httptest.NewUnstartedServer(handler)
	hosts := append([]string{hostname}, aliases...)
	cert, trust := releaseCertificate(hosts...)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	owned := proxy == nil
	if owned {
		proxy = newFixtureProxy()
	}
	for _, host := range hosts {
		proxy.register(host, server.Listener.Addr().String())
	}
	trustPath := filepath.Join(root, hostname+".pem")
	must(os.WriteFile(trustPath, trust, 0o600))
	return []string{"HTTPS_PROXY=" + proxy.server.URL, "SSL_CERT_FILE=" + trustPath}, func() {
		for _, host := range hosts {
			proxy.unregister(host)
		}
		if owned {
			proxy.server.Close()
			must(proxy.check())
		}
		server.Close()
	}
}

func releaseCertificate(hostnames ...string) (tls.Certificate, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		DNSNames:              hostnames,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	must(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// Tunnel a verified hostname to its registered loopback fixture.
func tunnelFixture(w http.ResponseWriter, fixture string) {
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
}
