package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBinaryHarnessFailsNonFixtureRequests(t *testing.T) {
	for _, mode := range []string{"proxy", "direct"} {
		t.Run(mode, func(t *testing.T) {
			harness := newFixtureProxy()
			defer harness.server.Close()
			harness.guard = guardNetwork(harness.server.Listener.Addr().(*net.TCPAddr).Port, harness.reject)
			defer harness.guard.close()
			candidate := cli{home: t.TempDir(), binary: os.Args[0], proxy: harness}
			env := []string{"ACM_TEST_NETWORK=" + mode, "HTTPS_PROXY=http://other.example", "NO_PROXY=other.example", "rsync_proxy=http://other.example"}
			result := candidate.execute("", env, "-test.run=^TestNetworkFixtureChild$")
			if result.timedOut || result.code != 0 || harness.check() == nil {
				t.Fatalf("outside request did not invalidate %s run: exit %d, stderr %s, stdout %s", mode, result.code, result.stderr, result.stdout)
			}
		})
	}
}

func TestBinaryHarnessBlocksLocalIPC(t *testing.T) {
	harness := newFixtureProxy()
	defer harness.server.Close()
	harness.guard = guardNetwork(harness.server.Listener.Addr().(*net.TCPAddr).Port, harness.reject)
	defer harness.guard.close()
	home := t.TempDir()
	path := filepath.Join(home, "service.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	candidate := cli{home: home, binary: os.Args[0], proxy: harness}
	env := []string{"ACM_TEST_NETWORK=local", "ACM_TEST_SOCKET=" + path, "rsync_proxy=http://other.example"}
	result := candidate.execute("", env, "-test.run=^TestNetworkFixtureChild$")
	if result.timedOut || result.code != 0 || harness.check() != nil {
		t.Fatalf("local IPC probe: exit %d, stderr %s, stdout %s, guard %v", result.code, result.stderr, result.stdout, harness.check())
	}
}

func TestNetworkFixtureChild(t *testing.T) {
	mode := os.Getenv("ACM_TEST_NETWORK")
	if mode == "" {
		return
	}
	proxy := os.Getenv("HTTP_PROXY")
	if proxy == "" || os.Getenv("NO_PROXY") != "" || os.Getenv("no_proxy") != "" {
		t.Fatal("invalid proxy environment")
	}
	for _, key := range []string{"HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy", "rsync_proxy"} {
		if os.Getenv(key) != proxy {
			t.Fatalf("invalid %s", key)
		}
	}
	switch mode {
	case "proxy":
		client := http.Client{Timeout: time.Second}
		response, err := client.Get("http://other.example/")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != http.StatusBadRequest || string(body) != "unexpected fixture request\n" {
			t.Fatal("request did not reach the fixture proxy's rejection path")
		}
	case "direct", "local":
		network, destination := "tcp", "192.0.2.1:443"
		if mode == "local" {
			network, destination = "unix", os.Getenv("ACM_TEST_SOCKET")
		}
		conn, err := net.DialTimeout(network, destination, time.Second)
		if err == nil {
			conn.Close()
		}
		if !errors.Is(err, syscall.EACCES) {
			t.Fatalf("non-fixture connection escaped the guard: %v", err)
		}
	}
}

func TestBinaryModeExitsOnWrongHost(t *testing.T) {
	if candidate := os.Getenv("ACM_TEST_HARNESS"); candidate != "" {
		os.Args = []string{os.Args[0], "--binary", candidate}
		main()
		os.Exit(0)
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Fatal("curl is required by this test image fixture")
	}
	candidate := filepath.Join(t.TempDir(), "candidate")
	if err := os.WriteFile(candidate, []byte(`#!/bin/sh
curl -fsS --max-time 1 http://other.example/ >/dev/null 2>&1 || :
printf 'acm 1.0.0\n'
`), 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestBinaryModeExitsOnWrongHost$")
	command.Env = append(os.Environ(), "ACM_TEST_HARNESS="+candidate)
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(output), "outside the active network fixtures") {
		t.Fatalf("binary harness exit: %v, output %s", err, output)
	}
}
