//go:build linux

package cli

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const fixtureUpgradeAsset = "acm_0.2.0_linux_amd64.tar.gz"
const fixtureOldExecutable = "#!/bin/sh\nprintf 'fixture old\\n'\n"
const fixtureNewExecutable = "#!/bin/sh\nprintf 'fixture new\\n'\n"

func TestUpgradeDownloadBounds(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, message string
		min, max      time.Duration
	}{
		{"trickle", "download failed (archive): download deadline exceeded (30s)", 30 * time.Second, 32 * time.Second},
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
			var archiveStart atomic.Int64
			start := time.Now()
			server := upgradeDownloadFixture(t, func(w http.ResponseWriter, r *http.Request, checksum bool) {
				if checksum {
					if test.name == "checksum oversize" {
						w.Header().Set("Content-Length", "1048577")
						_, _ = w.Write([]byte("first byte"))
						w.(http.Flusher).Flush()
						<-r.Context().Done()
						close(requestClosed)
						return
					}
					if test.name == "trickle" {
						time.Sleep(2 * time.Second)
					}
					fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(archive), fixtureUpgradeAsset)
					return
				}
				switch test.name {
				case "trickle":
					defer close(requestClosed)
					archiveStart.Store(time.Since(start).Nanoseconds())
					ticks := time.NewTicker(200 * time.Millisecond)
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
			code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, &stderr, fixtureUpgradeOptions(home, server.URL))
			elapsed := time.Since(invoked)
			next := "Check the network connection, then retry 'acm upgrade'."
			if test.name == "binary oversize" {
				next = "The release files may be invalid. Report the failure before attempting another installation."
			}
			want := "acm: error: " + test.message + ". Current version kept. " + next + "\n"
			if code != 1 || elapsed < test.min || elapsed > test.max || stderr.String() != want {
				t.Fatalf("exit %d after %s, stderr %q", code, elapsed, stderr.String())
			}
			if test.name == "trickle" || test.name == "checksum oversize" {
				select {
				case <-requestClosed:
				case <-time.After(time.Second):
					t.Fatal("download request remained open")
				}
			}
			if test.name == "trickle" {
				duringArchive := time.Since(start) - time.Duration(archiveStart.Load())
				if archiveStart.Load() == 0 || duringArchive >= 29*time.Second {
					t.Fatalf("archive was given a separate deadline, ran for %s", duringArchive)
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
	checksum := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), fixtureUpgradeAsset)
	server := upgradeDownloadFixture(t, func(w http.ResponseWriter, r *http.Request, isChecksum bool) {
		time.Sleep(1600 * time.Millisecond)
		if isChecksum {
			fmt.Fprint(w, checksum)
		} else {
			_, _ = w.Write(archive)
		}
	})
	home := t.TempDir()
	path := filepath.Join(home, "acm")
	mustWriteFile(t, path, fixtureOldExecutable, 0o755)
	master, slave := upgradeTestPTY(t)
	defer master.Close()
	type line struct {
		text string
		at   time.Duration
	}
	var stdout bytes.Buffer
	start := time.Now()
	lines := make(chan []line, 1)
	go func() {
		var output []line
		scanner := bufio.NewScanner(master)
		for scanner.Scan() {
			output = append(output, line{scanner.Text(), time.Since(start)})
		}
		lines <- output
	}()
	code := RunWithOptions([]string{"upgrade", "--yes"}, &stdout, slave, fixtureUpgradeOptions(home, server.URL))
	elapsed := time.Since(start)
	_ = slave.Close()
	got := <-lines
	if code != 0 || elapsed < 3200*time.Millisecond || elapsed > 5*time.Second || len(got) != 2 ||
		got[0].text != "acm: downloading checksums.txt…" || got[1].text != "acm: downloading "+fixtureUpgradeAsset+"…" ||
		got[0].at < time.Second || got[0].at > 1500*time.Millisecond ||
		got[1].at < 2600*time.Millisecond || got[1].at > elapsed {
		t.Fatalf("exit %d after %s, terminal progress %v", code, elapsed, got)
	}
	verifyFixtureExecutable(t, path, "fixture new\n")
	verifyFixtureExecutable(t, path+".old", "fixture old\n")
	t.Logf("reported the checksum at %s and the archive at %s, installed in %s", got[0].at, got[1].at, elapsed)
}

func TestUpgradeQueryExitWithBlockedStderr(t *testing.T) {
	t.Parallel()
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocked=%t", blocked), func(t *testing.T) {
			t.Parallel()
			cancelled := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			ctx, cancel := context.WithTimeout(context.Background(), 11*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUpgradeQueryProcess$", "--", home, server.URL)
			command.Env = []string{"HOME=" + home, "GORACE=atexit_sleep_ms=0"}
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
				const want = "acm: checking the published version…\n" +
					"acm: error: release query failed: fetch releases: request timed out (query deadline exceeded (10s)). " +
					"Current version kept. Check the network connection, then retry 'acm upgrade'.\n"
				if stderr.String() != want {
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
	os.Exit(RunWithOptions([]string{"upgrade", "--check"}, io.Discard, os.Stderr, fixtureUpgradeOptions(home, endpoint)))
}

func fixtureUpgradeOptions(home, endpoint string) Options {
	return Options{Home: home, Upgrade: UpgradeOptions{
		APIBaseURL: endpoint, GOOS: "linux", GOARCH: "amd64", Executable: filepath.Join(home, "acm"),
	}}
}

func upgradeDownloadFixture(t *testing.T, serve func(http.ResponseWriter, *http.Request, bool)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases":
			fmt.Fprint(w, "[]")
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
				fixtureUpgradeAsset, "http://"+r.Host+"/archive", "http://"+r.Host+"/checksum")
		case "/archive":
			serve(w, r, false)
		case "/checksum":
			serve(w, r, true)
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
