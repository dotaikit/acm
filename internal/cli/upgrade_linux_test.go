//go:build linux

package cli

import (
	"acm/internal/releasetest"
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const fixtureUpgradeAsset = "acm_0.2.0_linux_amd64.tar.gz"
const fixtureOldExecutable = "#!/bin/sh\nprintf 'fixture old\\n'\n"

func TestUpgradeWithdrawalPolicyHTTPResponses(t *testing.T) {
	for _, channel := range []string{"stable", "pre"} {
		t.Run(channel, func(t *testing.T) {
			for _, mode := range []string{"--check", "--yes"} {
				for _, status := range []int{404, 403, 500, 302} {
					t.Run(fmt.Sprintf("%s/%d", mode, status), func(t *testing.T) {
						testUpgradeWithdrawalPolicy(t, channel, mode, status, false)
					})
				}
			}
			t.Run("failure before promotion", func(t *testing.T) {
				testUpgradeWithdrawalPolicy(t, channel, "--yes", 500, true)
			})
		})
	}
}

func testUpgradeWithdrawalPolicy(t *testing.T, channel, mode string, status int, failBeforePromotion bool) {
	t.Helper()
	version := "0.2.0"
	if channel == "pre" {
		version = "0.3.0-pre.1"
	}
	binary := strings.Replace(fixtureNewExecutable, "0.2.0", version, 1)
	archive := makeCLITarGzip(t, []byte(binary))
	asset := fmt.Sprintf("acm_%s_linux_amd64.tar.gz", version)
	manifest := releasetest.Manifest(version, fmt.Sprintf("%x", sha256.Sum256(archive)), asset)
	var policyReads, releaseReads atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const repo = "/repos/dotaikit/acm"
		switch r.URL.Path {
		case repo + "/contents/deploy/withdrawn-versions.txt":
			if r.URL.RawQuery != "ref=main" || r.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("unexpected policy request: %s, headers %v", r.URL, r.Header)
			}
			read := policyReads.Add(1)
			if failBeforePromotion && read < 3 {
				http.NotFound(w, r)
				return
			}
			if status == http.StatusFound {
				http.Redirect(w, r, "/missing", status)
				return
			}
			http.Error(w, "fixture policy response", status)
		case repo + "/releases", repo + "/releases/latest":
			releaseReads.Add(1)
			base := "https://" + r.Host + "/"
			release := fmt.Sprintf(`{"draft":false,"tag_name":%q,"prerelease":%t,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q},{"name":"checksums.txt.sig","browser_download_url":%q},{"name":"checksums.txt.sshsig","browser_download_url":%q}]}`,
				"v"+version, channel == "pre", asset, base+asset, base+"checksums.txt", base+"checksums.txt.sig", base+"checksums.txt.sshsig")
			if r.URL.Path == repo+"/releases" {
				release = "[" + release + "]"
			}
			fmt.Fprint(w, release)
		case "/" + asset:
			_, _ = w.Write(archive)
		case "/checksums.txt":
			_, _ = w.Write(manifest)
		case "/checksums.txt.sig":
			_, _ = w.Write(releasetest.Sign(manifest))
		default:
			t.Errorf("unexpected fixture request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, fixtureOldExecutable, 0o755)
	options := fixtureUpgradeOptions(home, server.URL, server.Client())
	options.Upgrade.withdrawnVersions = nil
	args := []string{"upgrade", mode, "--json"}
	if channel == "pre" {
		args = append(args, "--pre")
	}
	var stdout, stderr bytes.Buffer
	code := RunWithOptions(args, &stdout, &stderr, options)
	wantBinary, wantPolicyReads, wantReleaseReads := fixtureOldExecutable, int32(1), int32(0)
	if status == http.StatusNotFound {
		var result upgradeJSON
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || code != 0 || result.Latest != version || result.Channel != channel {
			t.Fatalf("exit %d stdout %q stderr %q, decode error %v", code, &stdout, &stderr, err)
		}
		wantReleaseReads = 1
		if mode == "--yes" {
			wantBinary, wantPolicyReads = binary, 3
		}
	} else {
		message := fmt.Sprintf("fetch withdrawal policy: HTTP status %d", status)
		if failBeforePromotion {
			message = fmt.Sprintf("could not recheck release withdrawal policy: HTTP status %d", status)
			wantPolicyReads, wantReleaseReads = 3, 1
		}
		if code != 1 || !strings.Contains(stderr.String(), message) {
			t.Fatalf("exit %d stdout %q stderr %q, expected %q", code, &stdout, &stderr, message)
		}
	}
	if policyReads.Load() != wantPolicyReads || releaseReads.Load() != wantReleaseReads {
		t.Fatalf("policy reads %d, release reads %d, want %d and %d", policyReads.Load(), releaseReads.Load(), wantPolicyReads, wantReleaseReads)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != wantBinary {
		t.Fatalf("executable %q, read error %v, want %q", data, err, wantBinary)
	}
}

func TestUpgradeRefusesReplacementBeforeQuery(t *testing.T) {
	running, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(running)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "acm")
	if err := os.WriteFile(path, binary, 0o755); err != nil {
		t.Fatal(err)
	}
	replacement := append(append([]byte(nil), binary...), []byte("distinct same-version build")...)
	if err := os.WriteFile(path+".next", replacement, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".old", []byte(fixtureOldExecutable), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-test.run=^TestUpgradeReplacedProcess$", "--", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("replacement fixture: %v, %s", err, output)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, replacement) {
		t.Fatalf("competing binary was changed: %v", err)
	}
	if old, err := os.ReadFile(path + ".old"); err != nil || string(old) != fixtureOldExecutable {
		t.Fatalf("rollback path changed: %v", err)
	}
}

func TestUpgradeReplacedProcess(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" {
		return
	}
	path := os.Args[len(os.Args)-1]
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
	queried := make(chan struct{}, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		queried <- struct{}{}
		http.Error(w, "unexpected query", http.StatusBadRequest)
	}))
	defer server.Close()
	var stderr bytes.Buffer
	code := RunWithOptions([]string{"upgrade", "--yes"}, io.Discard, &stderr, Options{
		Home: t.TempDir(), Upgrade: UpgradeOptions{withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(), APIBaseURL: server.URL, Client: server.Client()},
	})
	if code != 1 || len(queried) != 0 || !strings.Contains(stderr.String(), "executable changed before the release query") {
		t.Fatalf("upgrade exit %d, requests %d, stderr %q", code, len(queried), stderr.String())
	}
}

func TestUpgradeDownloadBounds(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, message string
		min, max      time.Duration
	}{
		{"archive stall", "download failed (archive): no bytes received for 5s", 5 * time.Second, 7 * time.Second},
		{"checksum oversize", "download failed (checksum): response exceeds 1 MiB limit", 0, 3 * time.Second},
		{"archive oversize", "download failed (archive): response exceeds 64 MiB limit", 0, 3 * time.Second},
		{"binary oversize", "verification failed: expanded binary exceeds 64 MiB limit", 0, 3 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var archive []byte
			if test.name == "binary oversize" {
				archive = oversizeUpgradeBinary(t)
			}
			requestClosed := make(chan struct{})
			manifest := releasetest.Manifest("0.2.0", fmt.Sprintf("%x", sha256.Sum256(archive)), fixtureUpgradeAsset)
			server := upgradeDownloadFixture(t, manifest, func(w http.ResponseWriter, r *http.Request, checksum bool) {
				if checksum {
					if test.name == "checksum oversize" {
						w.Header().Set("Content-Length", "1048577")
						_, _ = w.Write([]byte("first byte"))
						w.(http.Flusher).Flush()
						<-r.Context().Done()
						close(requestClosed)
						return
					}
					_, _ = w.Write(manifest)
					return
				}
				switch test.name {
				case "archive stall":
					defer close(requestClosed)
					fmt.Fprint(w, "first byte")
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				case "archive oversize":
					// Flush headers first so the limit must count the body.
					w.(http.Flusher).Flush()
					_, _ = io.CopyN(w, zeroUpgradeReader{}, 64<<20+1)
				default:
					_, _ = w.Write(archive)
				}
			})
			home := t.TempDir()
			path := filepath.Join(home, "acm")
			mustWriteFile(t, path, fixtureOldExecutable, 0o755)
			var stdout, stderr bytes.Buffer
			invoked := time.Now()
			code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, fixtureUpgradeOptions(home, server.URL, server.Client()))
			elapsed := time.Since(invoked)
			next := "Check the network connection, then retry 'acm upgrade'. For a verified manual install, see 'GitHub CLI' in the README."
			if test.name == "binary oversize" {
				next = "The release files may be invalid. Report the failure before attempting another installation."
			}
			want := "acm: error: " + test.message + ". Current version kept. " + next + "\n"
			if code != 1 || elapsed < test.min || elapsed > test.max || !strings.HasSuffix(stderr.String(), want) {
				t.Fatalf("exit %d after %s, stderr %q", code, elapsed, stderr.String())
			}
			if test.name == "archive stall" || test.name == "checksum oversize" {
				select {
				case <-requestClosed:
				case <-time.After(time.Second):
					t.Fatal("download request remained open")
				}
			}
			verifyFixtureExecutable(t, path, "fixture old\n")
			if _, err := os.Stat(path + ".old"); !os.IsNotExist(err) {
				t.Fatal("created a backup before verifying release")
			}
			t.Logf("exited in %s and the previous executable remained runnable", elapsed)
		})
	}
}

func TestUpgradeReportsSlowDownloadInTerminalAndInstalls(t *testing.T) {
	t.Parallel()
	archive := makeCLITarGzip(t, []byte(fixtureNewExecutable))
	manifest := releasetest.Manifest("0.2.0", fmt.Sprintf("%x", sha256.Sum256(archive)), fixtureUpgradeAsset)
	server := upgradeDownloadFixture(t, manifest, func(w http.ResponseWriter, r *http.Request, isChecksum bool) {
		if isChecksum {
			time.Sleep(1600 * time.Millisecond)
			_, _ = w.Write(manifest)
			return
		}
		// Stream the complete archive over 32 seconds, with data every two seconds.
		const chunks = 17
		ticks := time.NewTicker(2 * time.Second)
		defer ticks.Stop()
		for i := 0; i < chunks; i++ {
			if i > 0 {
				select {
				case <-r.Context().Done():
					return
				case <-ticks.C:
				}
			}
			if _, err := w.Write(archive[i*len(archive)/chunks : (i+1)*len(archive)/chunks]); err != nil {
				return
			}
			if http.NewResponseController(w).Flush() != nil {
				return
			}
		}
	})
	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, fixtureOldExecutable, 0o755)
	master, slave := upgradeTestPTY(t)
	defer master.Close()
	var stdout bytes.Buffer
	start := time.Now()
	output := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(master)
		output <- strings.ReplaceAll(string(data), "\r\n", "\n")
	}()
	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, slave, fixtureUpgradeOptions(home, server.URL, server.Client()))
	elapsed := time.Since(start)
	_ = slave.Close()
	got := <-output
	// Step labels, then the download line redrawn in place.
	steps := []string{"Checking version\n", "Downloading\n", "\rDownloading: 0.00 / ", "(100%)", "\x1b[K\nVerifying checksum\nInstalling\n"}
	at := 0
	for _, step := range steps {
		next := strings.Index(got[at:], step)
		if next < 0 {
			t.Fatalf("exit %d after %s, missing %q in terminal output %q", code, elapsed, step, got)
		}
		at += next + len(step)
	}
	redraws := strings.Count(got, "\rDownloading: ")
	if code != 0 || elapsed < 32*time.Second || elapsed > 45*time.Second || redraws < 16 ||
		strings.Count(got, "Downloading: ") != redraws || strings.Contains(got, "bytes received") {
		t.Fatalf("exit %d after %s, %d redraws, terminal output %q", code, elapsed, redraws, got)
	}
	verifyFixtureExecutable(t, path, "fixture new\n")
	verifyFixtureExecutable(t, path+".old", "fixture old\n")
	t.Logf("redrew the download line %d times and installed in %s", redraws, elapsed)
}

func TestUpgradeStalledDownloadExitsWithUnreadTerminal(t *testing.T) {
	t.Parallel()
	archiveCancelled := make(chan struct{})
	manifest := releasetest.Manifest("0.2.0", strings.Repeat("0", 64), fixtureUpgradeAsset)
	server := upgradeDownloadFixture(t, manifest, func(w http.ResponseWriter, r *http.Request, checksum bool) {
		if checksum {
			_, _ = w.Write(manifest)
			return
		}
		defer close(archiveCancelled)
		ticks := time.NewTicker(50 * time.Millisecond)
		defer ticks.Stop()
		for i := 0; i < 16; i++ {
			fmt.Fprint(w, "progress")
			if http.NewResponseController(w).Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticks.C:
			}
		}
		<-r.Context().Done()
	})
	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, fixtureOldExecutable, 0o755)
	master, slave := upgradeTestPTY(t)
	defer slave.Close()
	defer master.Close()
	fd, err := syscall.Open("/dev/fd/"+strconv.Itoa(int(slave.Fd())), syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	for _, size := range []int{4096, 1} {
		buffer := bytes.Repeat([]byte{'x'}, size)
		for {
			if _, err := syscall.Write(fd, buffer); err == syscall.EAGAIN {
				break
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}

	options := fixtureUpgradeOptions(home, server.URL, server.Client())
	result := make(chan int, 1)
	start := time.Now()
	go func() { result <- RunWithOptions([]string{"upgrade", "--yes"}, slave, slave, options) }()
	select {
	case code := <-result:
		if code != 1 || time.Since(start) < 5*time.Second {
			t.Fatalf("exit %d after %s", code, time.Since(start))
		}
	case <-time.After(7 * time.Second):
		t.Fatal("a stalled download did not exit with terminal stderr blocked")
	}
	select {
	case <-archiveCancelled:
	case <-time.After(time.Second):
		t.Fatal("archive request remained open")
	}
	verifyFixtureExecutable(t, path, "fixture old\n")
}

func TestUpgradeChecksumAndArchiveShareDownloadBudget(t *testing.T) {
	t.Parallel()
	archiveStarted := make(chan time.Time, 1)
	archiveCancelled := make(chan struct{})
	manifest := releasetest.Manifest("0.2.0", strings.Repeat("0", 64), fixtureUpgradeAsset)
	server := upgradeDownloadFixture(t, manifest, func(w http.ResponseWriter, r *http.Request, checksum bool) {
		if checksum {
			time.Sleep(600 * time.Millisecond)
			_, _ = w.Write(manifest)
			return
		}
		archiveStarted <- time.Now()
		defer close(archiveCancelled)
		ticks := time.NewTicker(25 * time.Millisecond)
		defer ticks.Stop()
		for {
			fmt.Fprint(w, "progress")
			if http.NewResponseController(w).Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticks.C:
			}
		}
	})
	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, fixtureOldExecutable, 0o755)
	options := fixtureUpgradeOptions(home, server.URL, server.Client())
	options.Upgrade.downloadTimeout = time.Second
	var stderr bytes.Buffer
	code := RunWithOptions([]string{"upgrade", "--yes"}, io.Discard, &stderr, options)
	if code != 1 || !bytes.Contains(stderr.Bytes(), []byte("download failed (archive): total download time limit exceeded (1s)")) {
		t.Fatalf("exit %d, diagnostics %q", code, stderr.String())
	}
	select {
	case start := <-archiveStarted:
		if time.Since(start) >= 850*time.Millisecond {
			t.Fatal("archive was given its own budget")
		}
	default:
		t.Fatal("archive download did not start")
	}
	select {
	case <-archiveCancelled:
	case <-time.After(time.Second):
		t.Fatal("archive request remained open")
	}
	verifyFixtureExecutable(t, path, "fixture old\n")
}

func TestUpgradeQueryExitWithBlockedStderr(t *testing.T) {
	t.Parallel()
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocked=%t", blocked), func(t *testing.T) {
			t.Parallel()
			cancelled := make(chan struct{})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") == "1" {
					_ = json.NewEncoder(w).Encode(make([]struct{}, 100))
					return
				}
				<-r.Context().Done()
				close(cancelled)
			}))
			defer server.Close()
			home := t.TempDir()
			path := filepath.Join(home, "acm")
			mustWriteFile(t, path, fixtureOldExecutable, 0o755)
			trust := filepath.Join(home, "fixture.pem")
			mustWriteFile(t, trust, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})), 0o600)
			ctx, cancel := context.WithTimeout(context.Background(), 11*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUpgradeQueryProcess$", "--", home, server.URL)
			command.Env = []string{"HOME=" + home, "GORACE=atexit_sleep_ms=0", "SSL_CERT_FILE=" + trust}
			var stderr bytes.Buffer
			command.Stderr = &stderr
			if blocked {
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				defer w.Close()
				const fGetPipeSize = 1032
				size, _, errno := syscall.Syscall(syscall.SYS_FCNTL, w.Fd(), fGetPipeSize, 0)
				if errno != 0 {
					t.Fatal(errno)
				}
				if _, err := w.Write(make([]byte, int(size))); err != nil {
					t.Fatal(err)
				}
				command.Stderr = w
			}
			start := time.Now()
			err := command.Run()
			elapsed := time.Since(start)
			if err == nil || command.ProcessState == nil || command.ProcessState.ExitCode() != 1 || ctx.Err() != nil ||
				elapsed < 10*time.Second || elapsed >= 11*time.Second {
				t.Fatalf("query exit after %s: %v", elapsed, err)
			}
			if !blocked {
				const want = "acm: error: release query failed: fetch releases: request timed out for 127.0.0.1 (query deadline exceeded (10s)). " +
					"Current version kept. Check the network connection, then retry 'acm upgrade --check --pre'.\n"
				if !strings.HasSuffix(stderr.String(), want) {
					t.Fatalf("stderr = %q", stderr.String())
				}
			}
			select {
			case <-cancelled:
			case <-time.After(time.Second):
				t.Fatal("query request remained open")
			}
			verifyFixtureExecutable(t, path, "fixture old\n")
			t.Logf("queried later page and exited in %s", elapsed)
		})
	}
}

func TestUpgradeQueryProcess(t *testing.T) {
	if len(os.Args) < 4 || os.Args[len(os.Args)-3] != "--" {
		return
	}
	home, endpoint := os.Args[len(os.Args)-2], os.Args[len(os.Args)-1]
	os.Exit(RunWithOptions([]string{"upgrade", "--check", "--pre"}, io.Discard, os.Stderr, fixtureUpgradeOptions(home, endpoint, nil)))
}

func fixtureUpgradeOptions(home, endpoint string, client *http.Client) Options {
	return Options{Home: home, Upgrade: UpgradeOptions{
		withdrawnVersions: []string{}, ReleaseKey: releasetest.PublicKey(),
		APIBaseURL: endpoint, Client: client, GOOS: "linux", GOARCH: "amd64", Executable: filepath.Join(home, "acm"),
		downloadIdle: 5 * time.Second,
	}}
}

func upgradeDownloadFixture(t *testing.T, manifest []byte, serve func(http.ResponseWriter, *http.Request, bool)) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			fmt.Fprint(w, "[]")
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"draft":false,"tag_name":"v0.2.0","prerelease":false,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q},{"name":"checksums.txt.sig","browser_download_url":%q},{"name":"checksums.txt.sshsig","browser_download_url":"https://github.com/checksums.txt.sshsig"}]}`,
				fixtureUpgradeAsset, "https://"+r.Host+"/archive", "https://"+r.Host+"/checksum", "https://"+r.Host+"/checksum.sig")
		case "/archive":
			serve(w, r, false)
		case "/checksum":
			serve(w, r, true)
		case "/checksum.sig":
			_, _ = w.Write(releasetest.Sign(manifest))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

type zeroUpgradeReader struct{}

func (zeroUpgradeReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func oversizeUpgradeBinary(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter, err := gzip.NewWriterLevel(&buffer, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	tarWriter := tar.NewWriter(gzipWriter)
	const size = 64<<20 + 1
	if err := tarWriter.WriteHeader(&tar.Header{Name: "acm/acm", Mode: 0o755, Size: size}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(tarWriter, zeroUpgradeReader{}, size); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func verifyFixtureExecutable(t *testing.T, path, want string) {
	t.Helper()
	out, err := exec.Command(path).Output()
	if err != nil || string(out) != want {
		t.Fatalf("executable content %q, error %v", out, err)
	}
}

func upgradeTestPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = master.Close() })
	var unlock int32
	var number uint32
	for _, op := range []struct {
		request uintptr
		pointer unsafe.Pointer
	}{{syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)}, {syscall.TIOCGPTN, unsafe.Pointer(&number)}} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), op.request, uintptr(op.pointer)); errno != 0 {
			t.Fatal(errno)
		}
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.FormatUint(uint64(number), 10), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	return master, slave
}
