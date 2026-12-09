//go:build linux

package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const replacementFixture = "#!/bin/sh\necho 'acm 0.2.0'\n"

func TestUpgradeReplacementFailuresKeepLiveExecutable(t *testing.T) {
	for _, failure := range []string{"stage", "validate", "preserve backup", "link current", "publish backup", "promote"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "acm")
			old := path + ".old"
			makeExecutable := func(name, output string) {
				t.Helper()
				if err := os.WriteFile(name, []byte("#!/bin/sh\necho '"+output+"'\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			checkExecutable := func(name, want string) {
				t.Helper()
				got, err := exec.Command(name).Output()
				if err != nil || string(got) != want+"\n" {
					t.Fatalf("executable %s = %q, %v", filepath.Base(name), got, err)
				}
			}
			makeExecutable(path, "current")
			makeExecutable(old, "previous")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			injected := errors.New("injected failure")
			ops := upgradeReplacement{
				stage: func(dir string, content []byte) (string, error) {
					if failure == "stage" {
						return "", injected
					}
					return stageUpgradeExecutable(dir, content)
				},
				validate: func(ctx context.Context, name, version string) error {
					checkExecutable(path, "current")
					if failure == "validate" {
						return validateUpgradeExecutable(ctx, name, "wrong")
					}
					return validateUpgradeExecutable(ctx, name, version)
				},
				link: func(src, dest string) error {
					checkExecutable(path, "current")
					if failure == "preserve backup" && src == old || failure == "link current" && src == path {
						return injected
					}
					return os.Link(src, dest)
				},
				rename: func(src, dest string) error {
					if dest == path {
						checkExecutable(path, "current")
						checkExecutable(old, "previous")
					} else {
						checkExecutable(path, "acm 0.2.0")
					}
					if dest == path && failure == "promote" || dest == old && failure == "publish backup" {
						return injected
					}
					return os.Rename(src, dest)
				},
			}
			err = ops.replace(context.Background(), path, []byte(replacementFixture), "0.2.0", info)
			if err == nil {
				t.Fatal("expected replacement failure")
			}
			if failure == "publish backup" {
				recovery := filepath.Join(dir, ".acm.upgrade-recovery")
				if !strings.Contains(err.Error(), recovery) {
					t.Fatalf("backup diagnostic %v does not name recovery directory", err)
				}
				checkExecutable(path, "acm 0.2.0")
				checkExecutable(filepath.Join(recovery, "current"), "current")
				checkExecutable(filepath.Join(recovery, "previous"), "previous")
			} else {
				checkExecutable(path, "current")
			}
			checkExecutable(old, "previous")
		})
	}
}

func TestUpgradeReplacementSurvivesProcessKill(t *testing.T) {
	for _, point := range []string{"before-promotion", "after-promotion", "after-backup"} {
		t.Run(point, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "acm")
			for file, version := range map[string]string{path: "0.1.0", path + ".old": "0.0.9"} {
				if err := os.WriteFile(file, []byte("#!/bin/sh\necho 'acm "+version+"'\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command(os.Args[0], "-test.run=^TestUpgradeReplacementKillProcess$", "--", path, point)
			err := command.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("upgrade process did not reach the kill point: %v", err)
			}
			check := func(file, version string) {
				t.Helper()
				output, err := exec.Command(file, "version").Output()
				if err != nil || string(output) != "acm "+version+"\n" {
					t.Fatalf("%s version: %q, %v", file, output, err)
				}
			}
			recovery := filepath.Join(dir, ".acm.upgrade-recovery")
			check(filepath.Join(recovery, "previous"), "0.0.9")
			if point == "before-promotion" {
				check(path, "0.1.0")
			} else {
				check(path, "0.2.0")
			}
			if point == "after-backup" {
				check(path+".old", "0.1.0")
			} else {
				check(path+".old", "0.0.9")
				check(filepath.Join(recovery, "current"), "0.1.0")
			}
			original, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := replaceExecutable(context.Background(), path, []byte(replacementFixture), "0.2.0", original); err == nil || !strings.Contains(err.Error(), recovery) {
				t.Fatalf("retry did not identify the retained recovery directory: %v", err)
			}
		})
	}
}

func TestUpgradeReplacementKillProcess(t *testing.T) {
	if len(os.Args) < 4 || os.Args[len(os.Args)-3] != "--" {
		return
	}
	path, point := os.Args[len(os.Args)-2], os.Args[len(os.Args)-1]
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	kill := func() { _ = syscall.Kill(syscall.Getpid(), syscall.SIGKILL) }
	ops := upgradeReplacement{
		stage: stageUpgradeExecutable, validate: validateUpgradeExecutable, link: os.Link,
		rename: func(src, dst string) error {
			if dst == path && point == "before-promotion" {
				kill()
			}
			if err := os.Rename(src, dst); err != nil {
				return err
			}
			if dst == path && point == "after-promotion" || dst == path+".old" && point == "after-backup" {
				kill()
			}
			return nil
		},
	}
	t.Fatalf("upgrade returned instead of reaching the kill point: %v", ops.replace(context.Background(), path, []byte(replacementFixture), "0.2.0", info))
}

func TestUpgradeReplacementSerializesAndRejectsStaleExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acm")
	original := []byte("#!/bin/sh\necho original\n")
	newBinary := []byte("#!/bin/sh\necho 'acm 0.2.0'\n")
	if err := os.WriteFile(path, original, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	locked, resume := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	holder := upgradeReplacement{
		stage: stageUpgradeExecutable, link: os.Link, rename: os.Rename,
		validate: func(ctx context.Context, staged, version string) error {
			close(locked)
			<-resume
			return validateUpgradeExecutable(ctx, staged, version)
		},
	}
	go func() { result <- holder.replace(context.Background(), path, newBinary, "0.2.0", info) }()
	<-locked
	err = replaceExecutable(context.Background(), path, newBinary, "0.2.0", info)
	close(resume)
	if err == nil || !strings.Contains(err.Error(), "holds the install lock") {
		t.Fatalf("competing upgrade error: %v", err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutable(context.Background(), path, newBinary, "0.2.0", info); err == nil || !strings.Contains(err.Error(), "changed after the upgrade started") {
		t.Fatalf("stale upgrade error: %v", err)
	}
	got, err := os.ReadFile(path + ".old")
	if err != nil || string(got) != string(original) {
		t.Fatalf("previous executable: %q, %v", got, err)
	}
}

func TestDownloadUpgradeAssetDoesNotWaitForProgressCallback(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for range 5 {
			time.Sleep(25 * time.Millisecond)
			w.Write([]byte("part"))
			w.(http.Flusher).Flush()
		}
	}))
	defer server.Close()
	entered, unblock := make(chan struct{}, 1), make(chan struct{})
	defer close(unblock)
	options := UpgradeOptions{
		Client: server.Client(), ProgressInterval: 10 * time.Millisecond,
		DownloadProgress: func(string, int64) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-unblock
		},
	}
	result := make(chan error, 1)
	go func() {
		var data strings.Builder
		err := downloadUpgradeAsset(context.Background(), options, &data, server.URL, "archive", 1024)
		if err == nil && data.Len() != 20 {
			err = errors.New("incomplete response")
		}
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no progress callback")
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("download blocked on progress")
	}
}

func TestUpgradeRejectsNonHTTPSAssetAndRedirect(t *testing.T) {
	var plaintextRequests atomic.Int32
	plaintext := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		plaintextRequests.Add(1)
	}))
	defer plaintext.Close()
	https := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plaintext.URL+"/sensitive-path", http.StatusFound)
	}))
	defer https.Close()
	for _, url := range []string{plaintext.URL, https.URL} {
		response, err := startUpgradeDownload(context.Background(), https.Client(), url)
		if response != nil || !errors.Is(err, errUpgradeAssetHTTPS) || plaintextRequests.Load() != 0 {
			t.Fatalf("wrong result for insecure asset or redirect: %v", err)
		}
	}
}

func TestReadUpdateChannelRejectsOversizeAndPipe(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".acm")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "update.json")
	if err := os.WriteFile(path, []byte(`{"channel":"pre"}`+strings.Repeat(" ", upgradeChannelLimit)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadUpdateChannel(home); !errors.Is(err, ErrUpgradeChannel) {
		t.Fatalf("oversize channel: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadUpdateChannel(home); !errors.Is(err, ErrUpgradeChannel) {
		t.Fatalf("channel pipe: %v", err)
	}
}
