package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"acm/internal/core"
)

func TestCLIProcessHelper(t *testing.T) {
	index := slices.Index(os.Args, "--")
	if index != -1 {
		os.Exit(RunWithOptions(os.Args[index+1:], os.Stdout, os.Stderr, Options{Home: os.Getenv("HOME")}))
	}
}

func cliCommand(ctx context.Context, home string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestCLIProcessHelper$", "--"}, args...)...)
	cmd.Env = []string{"HOME=" + home, "ACM_CLI_TEST_HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb", "LANG=C.UTF-8"}
	return cmd
}

func cliClaudeConfigs(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	markInstalled(t, home, "claude")
	for _, name := range []string{"work", "relay"} {
		seedSwitchAccount(t, home, "claude", name, "", map[string]string{"settings.json": `{"model":"` + name + `"}`})
	}
	if _, err := core.ApplySwitch(home, "claude", "work"); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestSwitchRecordRecoversAfterNamePublicationFails(t *testing.T) {
	for _, identical := range []bool{false, true} {
		t.Run(map[bool]string{false: "changed live bytes", true: "identical live bytes"}[identical], func(t *testing.T) {
			home := cliClaudeConfigs(t)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			live := filepath.Join(home, ".claude", "settings.json")
			before := sha256.Sum256(mustReadCLI(t, live))
			if identical {
				seedSwitchAccount(t, home, "claude", "relay", "", map[string]string{"settings.json": `{"model":"work"}`})
			}
			applied := filepath.Join(home, ".acm", "applied", "claude")
			name := filepath.Join(applied, "name")
			if err := os.Rename(name, name+".before"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(name, 0o700); err != nil {
				t.Fatal(err)
			}
			if out, err := cliCommand(ctx, home, "config", "use", "claude", "relay").CombinedOutput(); err == nil {
				t.Fatalf("fault did not fail name publication: %s", out)
			}
			if !bytes.Contains(mustReadCLI(t, filepath.Join(applied, "stack.json")), []byte(`"name": "relay"`)) {
				t.Fatal("fault happened before stack.json was replaced")
			}
			journal := filepath.Join(applied, "journal.json")
			mustReadCLI(t, journal)
			reached := sha256.Sum256(mustReadCLI(t, live))
			if (reached == before) != identical {
				t.Fatal("live files and published stack disagree before recovery")
			}
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(name+".before", name); err != nil {
				t.Fatal(err)
			}
			if out, err := cliCommand(ctx, home, "config", "status", "claude").CombinedOutput(); err != nil || string(out) != "Current config: relay\n" {
				t.Fatalf("fresh status = %s, %v", out, err)
			}
			if out, err := cliCommand(ctx, home, "config", "diff", "claude", "--json").Output(); err != nil {
				t.Fatalf("fresh diff: %v", err)
			} else {
				var diff diffListJSON
				if err := json.Unmarshal(out, &diff); err != nil || len(diff.Clients) != 1 || diff.Clients[0].Config != "relay" ||
					len(diff.Clients[0].ConfigChanges)+len(diff.Clients[0].BaseChanges) != 0 {
					t.Fatalf("fresh diff disagrees with status: %s, %v", out, err)
				}
			}
			if string(mustReadCLI(t, name)) != "relay\n" || sha256.Sum256(mustReadCLI(t, live)) != reached {
				t.Fatal("recovery did not commit the live files and name to the same side")
			}
			if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("committed recovery retained the journal: %v", err)
			}
		})
	}
}

func TestConfigUsePickerCarriesConflictChoice(t *testing.T) {
	for _, flag := range []string{"--discard", "--save", "--keep-live", "--take-config"} {
		t.Run(flag, func(t *testing.T) {
			var result [][]byte
			for _, picked := range []bool{false, true} {
				home := cliClaudeConfigs(t)
				live := filepath.Join(home, ".claude", "settings.json")
				if flag == "--discard" || flag == "--save" {
					mustWriteFile(t, live, `{"model":"edited"}`, 0o600)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				args := []string{"config", "use", "claude"}
				if !picked {
					args = append(args, "relay")
				}
				cmd := cliCommand(ctx, home, append(args, flag)...)
				master, slave := upgradeTestPTY(t)
				cmd.Stdin, cmd.Stderr = slave, slave
				var stdout bytes.Buffer
				cmd.Stdout = &stdout
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				slave.Close()
				if picked {
					if _, err := master.WriteString("1\n"); err != nil {
						t.Fatal(err)
					}
				}
				output, _ := io.ReadAll(master)
				master.Close()
				if err := cmd.Wait(); err != nil || !strings.Contains(stdout.String(), "Switched to relay") ||
					strings.Contains(string(output), "Save, discard, or cancel?") ||
					strings.Contains(string(output), "Switch to which config?") != picked {
					t.Fatalf("picked=%t: %v\nstdout: %s\nterminal: %s", picked, err, &stdout, output)
				}
				saved := filepath.Join(home, ".acm", "configs", "claude", "work", "settings.json")
				result = append(result, append(mustReadCLI(t, live), mustReadCLI(t, saved)...))
			}
			if !bytes.Equal(result[0], result[1]) || bytes.Contains(result[0], []byte("edited")) != (flag == "--save") {
				t.Fatal("the named and picked invocations applied different decisions")
			}
		})
	}
}

func TestConfigDiffJSONFailureAndNamedStatusExit(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(map[bool]string{false: "damaged", true: "busy"}[busy], func(t *testing.T) {
			home := cliClaudeConfigs(t)
			state := "error"
			if busy {
				state = "busy"
				lock, err := os.Open(filepath.Join(home, ".acm", "applied", "claude", "lock"))
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
					t.Fatal(err)
				}
			} else {
				mustWriteFile(t, filepath.Join(home, ".claude", "settings.json"), `{"model":`, 0o600)
			}
			for _, format := range []string{"text", "json"} {
				args := []string{"config", "status", "claude"}
				if format == "json" {
					args = append(args, "--json")
				}
				var stdout, stderr bytes.Buffer
				if code := RunWithOptions(args, &stdout, &stderr, Options{Home: home}); code != 1 || stderr.Len() != 0 ||
					!strings.Contains(stdout.String(), state) || (format == "json" && !json.Valid(stdout.Bytes())) {
					t.Fatalf("named %s status = %d, stdout %q, stderr %q", format, code, &stdout, &stderr)
				}
			}
			var stdout, stderr bytes.Buffer
			code := RunWithOptions([]string{"config", "diff", "claude", "--json"}, &stdout, &stderr, Options{Home: home})
			var diff diffListJSON
			if err := json.Unmarshal(stdout.Bytes(), &diff); err != nil || code != 1 || diff.Error == "" ||
				stderr.Len() == 0 || busy && (len(diff.Clients) != 1 || !diff.Clients[0].Busy) {
				t.Fatalf("diff = %d, stdout %q, stderr %q, parse %v", code, &stdout, &stderr, err)
			}
		})
	}
}
