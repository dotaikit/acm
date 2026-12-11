package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func enableChildReaping() {
	// Adopt short-lived refresh processes after the launchers exit, including
	// workers in a separate session.
	const prSetChildSubreaper = 36
	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0, 0, 0, 0); errno != 0 {
		panic(errno)
	}
}

// Call only after exec.Cmd.Wait has finished for the foreground commands.
func waitForChildren(limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		switch err {
		case syscall.ECHILD:
			return true
		case syscall.EINTR:
			continue
		case nil:
		default:
			must(err)
		}
		if pid == 0 {
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func finishChildren() {
	if waitForChildren(5 * time.Second) {
		return
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		paths, err := filepath.Glob("/proc/self/task/*/children")
		must(err)
		for _, path := range paths {
			children, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			for _, child := range strings.Fields(string(children)) {
				pid, err := strconv.Atoi(child)
				if err == nil && pid > 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
		if waitForChildren(20 * time.Millisecond) {
			panic("timing harness had to terminate remaining subprocesses")
		}
	}
	panic("timing harness could not reap remaining subprocesses")
}

type commandResult struct {
	duration, first time.Duration
	stdout, stderr  string
	code            int
	timedOut        bool
}

type outputCapture struct {
	buffer bytes.Buffer
	start  time.Time
	first  time.Duration
}

func (c *outputCapture) Write(data []byte) (int, error) {
	if c.first == 0 && len(data) > 0 {
		c.first = time.Since(c.start)
	}
	return c.buffer.Write(data)
}

func (c cli) command(binary string, env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(binary, args...)
	cmd.Dir = c.home
	cmd.Env = append([]string{"HOME=" + c.home, "PATH=" + c.path(), "LANG=C.UTF-8"}, env...)
	if c.proxy != nil {
		cmd.Env = c.proxy.environment(cmd.Env)
	}
	return cmd
}

func (c cli) path() string { return c.binaryDir() + ":/usr/bin:/bin" }

func (c cli) run(label, stdin string, env []string, code int, want []string, args ...string) time.Duration {
	result := c.execute(stdin, env, args...)
	result.expect(label, code, result.stdout+result.stderr, want...)
	return result.duration
}

func (c cli) execute(stdin string, env []string, args ...string) commandResult {
	cmd := c.command(c.binary, env, args...)
	// The upgrade stall cases wait for the 45-second download idle limit.
	return captureCommandWithStart(cmd, stdin, 60*time.Second, c.start)
}

func (c cli) start(cmd *exec.Cmd) error {
	if c.proxy != nil {
		return c.proxy.start(cmd)
	}
	return cmd.Start()
}

func (r commandResult) expect(label string, code int, output string, want ...string) {
	if r.timedOut || r.code != code {
		panic(fmt.Sprintf("%s: timeout=%t, exit=%d, expected exit=%d", label, r.timedOut, r.code, code))
	}
	for index, part := range want {
		if !strings.Contains(output, part) {
			panic(fmt.Sprintf("%s: output assertion %d failed", label, index+1))
		}
	}
}

func captureCommand(cmd *exec.Cmd, stdin string, limit time.Duration) commandResult {
	return captureCommandWithStart(cmd, stdin, limit, (*exec.Cmd).Start)
}

func captureCommandWithStart(cmd *exec.Cmd, stdin string, limit time.Duration, startCommand func(*exec.Cmd) error) commandResult {
	outRead, outWrite, err := os.Pipe()
	must(err)
	defer outRead.Close()
	defer outWrite.Close()
	errRead, errWrite, err := os.Pipe()
	must(err)
	defer errRead.Close()
	defer errWrite.Close()
	cmd.Stdout, cmd.Stderr = outWrite, errWrite
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	start := time.Now()
	must(startCommand(cmd))
	outWrite.Close()
	errWrite.Close()
	var stdout, stderr outputCapture
	stdout.start, stderr.start = start, start
	drained := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(&stdout, outRead); drained <- struct{}{} }()
	go func() { _, _ = io.Copy(&stderr, errRead); drained <- struct{}{} }()
	waited := make(chan int, 1)
	go func() {
		_ = cmd.Wait()
		waited <- cmd.ProcessState.ExitCode()
	}()
	timeout := time.NewTimer(time.Until(start.Add(limit)))
	defer timeout.Stop()
	var result commandResult
	for remaining := 3; remaining > 0; {
		select {
		case result.code = <-waited:
			remaining--
		case <-drained:
			remaining--
		case <-timeout.C:
			result.timedOut = true
			// Kill the group even if its leader has already exited.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			outRead.Close()
			errRead.Close()
		}
	}
	result.duration = time.Since(start)
	result.stdout, result.stderr = stdout.buffer.String(), stderr.buffer.String()
	result.first = stdout.first
	if result.first == 0 || stderr.first != 0 && stderr.first < result.first {
		result.first = stderr.first
	}
	return result
}

func runHarnessProbe(mode string) bool {
	cmd := exec.Command("/bin/sh", "-c", "sleep 0.15")
	if mode == "--probe-delay" {
		result := captureCommand(cmd, "", time.Second)
		result.expect("injected delay", 0, "")
		printSamples("injected delay", []time.Duration{result.duration}, budget{p95: 25 * time.Millisecond})
		return true
	}
	if mode == "--probe-pipe" {
		cmd = exec.Command("/bin/sh", "-c", "sleep 30 & printf '%s\\n' \"$!\"")
		result := captureCommand(cmd, "", 250*time.Millisecond)
		pid, err := strconv.Atoi(strings.TrimSpace(result.stdout))
		if !result.timedOut || result.code != 0 || err != nil || pid <= 0 || result.duration > time.Second {
			panic("descendant pipe probe did not hit its deadline after the leader exited")
		}
		if !waitForChildren(time.Second) {
			panic("pipe descendant was not reaped")
		}
		if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); !os.IsNotExist(err) {
			panic("pipe descendant survived cleanup")
		}
		fmt.Printf("timeout_ms\tinherited pipe\t%.3f\tfail\n", milliseconds(result.duration))
		failed = true
		return true
	}
	return false
}
