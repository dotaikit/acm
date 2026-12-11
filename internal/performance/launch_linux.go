//go:build linux

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"acm/internal/core"
)

const launchVersion = "codex-cli 1.0.0"

func runLaunchChain(binary string) {
	interfaces, err := net.Interfaces()
	must(err)
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback == 0 {
			panic("run the launch-chain harness in Docker with --network=none")
		}
	}
	node := os.Getenv("ACM_PERFORMANCE_NODE")
	if !filepath.IsAbs(node) {
		panic("set ACM_PERFORMANCE_NODE to an absolute path to Node.js")
	}
	root, err := os.MkdirTemp("", "acm-launch-chain-")
	must(err)
	defer os.RemoveAll(root)
	acm := cli{home: filepath.Join(root, "home"), binary: filepath.Join(root, "acm")}
	stageBinary(binary, acm.binary)
	enableChildReaping()
	defer finishChildren()
	measureLaunchChain(acm, root, node)
}

func measureLaunchChain(acm cli, root, node string) {
	acm.home = filepath.Join(root, "launch-home")
	must(os.Mkdir(acm.home, 0o700))
	source := filepath.Join(root, "launch-native.go")
	native := filepath.Join(root, "launch-native")
	must(os.WriteFile(source, []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\""+launchVersion+"\") }\n"), 0o600))
	build := exec.Command("go", "build", "-o", native, source)
	build.Env = append(os.Environ(), "HOME="+acm.home, "GOTOOLCHAIN=local", "GOPROXY=off")
	built := captureCommand(build, "", 2*time.Minute)
	built.expect("build native version fixture", 0, built.stderr)
	_, err := core.InstallManagedClient(acm.home, "codex", "1.0.0", core.ClientRuntime{
		Fetch: func(id, version, destination string) error {
			stageBinary(native, filepath.Join(destination, "native"))
			for index := 0; index < 1000; index++ {
				path := filepath.Join(destination, fmt.Sprintf("fixture-%04d.js", index))
				must(os.WriteFile(path, []byte("export {};\n"), 0o600))
			}
			return os.WriteFile(filepath.Join(destination, id), []byte("#!"+node+`
const child = require("node:child_process").spawnSync(
  require("node:path").join(__dirname, "native"),
  process.argv.includes("--version") ? ["--version"] : [],
  { stdio: "inherit" },
);
process.exit(child.status ?? 1);
`), 0o700)
		},
	})
	must(err)
	acm.run("launch chain refresh", "", nil, 0, nil, "__refresh-shims")
	until := time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	notice := fmt.Sprintf(`{"until":%q,"current":"1.0.0","latest":"1.0.0"}`, until)
	must(os.WriteFile(noticePath(acm, "codex"), []byte(notice), 0o600))
	launcher := filepath.Join(acm.home, ".acm", "clients", "codex", "current", "codex")
	shim := filepath.Join(acm.home, ".acm", "bin", "codex")
	for _, probe := range []struct {
		label, path string
		args        []string
	}{
		{"Codex native fixture", native, []string{"--version"}},
		{"Codex Node launcher", launcher, []string{"--version"}},
		{"Codex acm client run", acm.binary, []string{"client", "run", "codex", "--", "--version"}},
		{"Codex PATH shim", shim, []string{"--version"}},
	} {
		command := func() *exec.Cmd {
			// Keep Node's file I/O on ordinary syscalls. The network guard
			// rejects io_uring because it could otherwise issue socket calls.
			return acm.command(probe.path, []string{"UV_USE_IO_URING=0"}, probe.args...)
		}
		measure(probe.label, budget{p95: time.Second}, func() time.Duration {
			result := captureCommandWithStart(command(), "", 2*time.Second, acm.start)
			result.expect(probe.label, 0, result.stdout, launchVersion)
			return result.duration
		})
		for _, terminal := range []struct {
			label   string
			replies terminalReplies
		}{
			{"silent tty", terminalSilent},
			{"DA1-only tty", terminalDA1Only},
			{"answering tty", terminalModeAware},
		} {
			measure(probe.label+" on "+terminal.label, budget{p95: time.Second}, func() time.Duration {
				return measureVersionOnTTY(acm, command(), terminal.replies)
			})
		}
	}
}

func measureVersionOnTTY(acm cli, cmd *exec.Cmd, replies terminalReplies) time.Duration {
	master, slave := openPTY()
	defer master.Close()
	defer slave.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	start := time.Now()
	must(acm.start(cmd))
	slave.Close()
	waited := make(chan error, 1)
	output := make(chan string, 1)
	go func() { waited <- cmd.Wait() }()
	go func() {
		var transcript strings.Builder
		var replyOffset int
		var buf [512]byte
		for {
			n, err := master.Read(buf[:])
			transcript.Write(buf[:n])
			replyOffset += replyToTerminalQueries(master, transcript.String()[replyOffset:], replies)
			if err != nil {
				output <- transcript.String()
				return
			}
		}
	}()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for range 2 {
		select {
		case err := <-waited:
			must(err)
		case text := <-output:
			if !strings.Contains(text, launchVersion) {
				panic("version missing from PTY fixture output")
			}
		case <-timer.C:
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			panic("version PTY exceeded harness deadline")
		}
	}
	return time.Since(start)
}
