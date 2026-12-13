package cli

import (
	"acm/internal/releaseauth"
	"acm/internal/releasetest"
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	completionBegin = "# >>> acm completion >>>"
	completionEnd   = "# <<< acm completion <<<"
)

func TestInstallShellCompletion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the fixture installer runs in the Linux test image")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	installer := fixtureInstaller(t)
	readme := string(mustReadCLI(t, filepath.Join(root, "README.md")))
	_, removal, _ := strings.Cut(readme, "### Remove installer-managed tab completion")
	uninstall := map[string]string{
		"bash": sectionCode(t, removal, "#### Bash", "sh"),
		"zsh":  sectionCode(t, removal, "#### Zsh", "sh"),
		"fish": sectionCode(t, removal, "#### Fish", "sh"),
	}
	downloads := completionDownloads(t)
	for _, test := range []struct {
		name, shell, answer, tty, original      string
		link, blocked, installBlock, idempotent bool
		wantOutput                              string
	}{
		{name: "terminal yes", shell: "bash", tty: "y\n", original: "# before\r\n# keep  \n", installBlock: true, idempotent: true, wantOutput: "Add tab completion to"},
		{name: "terminal no", shell: "bash", tty: "n\n", original: "# before\n", wantOutput: "Add tab completion to"},
		{name: "terminal default no", shell: "bash", tty: "\n", wantOutput: "[y/N]"},
		{name: "nonterminal", shell: "bash", original: "# before\n", wantOutput: "To enable tab completion, add this to"},
		{name: "env yes through symlink", shell: "zsh", answer: "yes", original: "# fixture \xff\r\n# tail\r", link: true, installBlock: true, idempotent: true},
		{name: "env yes creates fish profile", shell: "fish", answer: "yes", installBlock: true, idempotent: true},
		{name: "env no", shell: "fish", answer: "no"},
		{name: "write failure warning", shell: "bash", answer: "yes", blocked: true, wantOutput: "warning: could not update"},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			target := filepath.Join(home, "bin with 'quotes' and $", "acm")
			homeRCs := map[string]string{
				"bash": filepath.Join(home, ".bashrc"),
				"zsh":  filepath.Join(home, ".zshrc"),
				"fish": filepath.Join(home, ".config", "fish", "config.fish"),
			}
			rc := homeRCs[test.shell]
			rcTarget := rc
			for name, other := range homeRCs {
				if name != test.shell {
					mustWriteFile(t, other, "# do not edit\n", 0o600)
				}
			}
			if test.link {
				rcTarget = filepath.Join(home, "profiles", "linked")
				mustWriteFile(t, rcTarget, test.original, 0o640)
				if err := os.Symlink("profiles/linked", rc); err != nil {
					t.Fatal(err)
				}
			} else if test.blocked {
				if err := os.Mkdir(rc, 0o700); err != nil {
					t.Fatal(err)
				}
			} else if test.original != "" {
				mustWriteFile(t, rc, test.original, 0o640)
			}
			runInstaller := func(terminalInput string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				call := exec.CommandContext(ctx, "sh", installer)
				if terminalInput != "" {
					script := requireCompletionTool(t, "script")
					call = exec.CommandContext(ctx, script, "-qefc", "sh '"+installer+"'", "/dev/null")
					// Keep the PTY open until the installer has consumed the answer.
					stdin, err := call.StdinPipe()
					if err != nil {
						t.Fatal(err)
					}
					defer stdin.Close()
					if _, err := fmt.Fprint(stdin, terminalInput); err != nil {
						t.Fatal(err)
					}
				} else {
					call = exec.CommandContext(ctx, requireCompletionTool(t, "setsid"), "sh", installer)
				}
				call.Env = []string{"HOME=" + home, "PATH=" + filepath.Join(downloads, "bin") + ":" + os.Getenv("PATH"),
					"SHELL=/bin/" + test.shell, "ACM_INSTALL_DIR=" + filepath.Dir(target), "ACM_VERSION=v1.2.3",
					"ACM_COMPLETION=" + test.answer, "FIXTURE_DOWNLOADS=" + downloads, "LANG=C.UTF-8", "TERM=dumb"}
				call.Dir = home
				out, err := call.CombinedOutput()
				if err != nil {
					t.Fatalf("installer failed: %v\n%s", err, out)
				}
				return string(out)
			}
			out := runInstaller(test.tty)
			if !strings.Contains(out, "installed acm 1.2.3") || !strings.Contains(out, test.wantOutput) {
				t.Fatalf("unexpected installer output: %q, wanted %q", out, test.wantOutput)
			}
			if test.tty == "" && (strings.Contains(out, "[y/N]") || strings.Contains(out, "/dev/tty")) {
				t.Fatalf("terminal prompt or diagnostic in nonterminal run: %q", out)
			}
			if _, err := os.Stat(target); err != nil {
				t.Fatalf("acm was not installed: %v", err)
			}
			if test.installBlock {
				data := mustReadCLI(t, rcTarget)
				if bytes.Count(data, []byte(completionBegin)) != 1 || bytes.Count(data, []byte(completionEnd)) != 1 ||
					!strings.Contains(string(data), " completion "+test.shell) {
					t.Fatalf("incorrect startup block: %q", data)
				}
				if test.link {
					info, err := os.Lstat(rc)
					if err != nil || info.Mode()&os.ModeSymlink == 0 {
						t.Fatalf("installer replaced the symlink: %v", err)
					}
					info, err = os.Stat(rcTarget)
					if err != nil || info.Mode().Perm() != 0o640 {
						t.Fatalf("target mode was not kept: %v, %v", info, err)
					}
				}
				if test.idempotent {
					info, err := os.Stat(rcTarget)
					if err != nil {
						t.Fatal(err)
					}
					runInstaller(test.tty)
					after, err := os.Stat(rcTarget)
					if err != nil || !os.SameFile(info, after) || !bytes.Equal(data, mustReadCLI(t, rcTarget)) {
						t.Fatalf("second install rewrote the startup file: %v", err)
					}
				}
				if test.shell == "bash" {
					runCompletionFixture(t, home, target, "bash", "--noprofile", "--norc", "-c",
						`source "$1"; test "$ACM_FIXTURE_LOADED" = yes`, "bash", rc)
				}
				before, err := os.Stat(rcTarget)
				if err != nil {
					t.Fatal(err)
				}
				runCompletionFixture(t, home, target, "sh", "-c", uninstall[test.shell])
				after, err := os.Stat(rcTarget)
				if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
					t.Fatalf("uninstall changed the profile inode or mode: %v", err)
				}
				if test.link {
					if link, err := os.Readlink(rc); err != nil || link != "profiles/linked" {
						t.Fatalf("uninstall changed the profile symlink: %q, %v", link, err)
					}
				}
				got := string(mustReadCLI(t, rcTarget))
				want := test.original
				addedNewline := want != "" && !strings.HasSuffix(want, "\n") && got == want+"\n"
				if got != want && !addedNewline {
					t.Fatalf("uninstall changed original bytes: %q, want %q", got, want)
				}
			} else if test.blocked {
				if !strings.Contains(out, "Add this line manually:") || !strings.Contains(out, " completion bash)") {
					t.Fatalf("warning lacks the manual line: %q", out)
				}
			} else if test.original != "" {
				if got := mustReadCLI(t, rc); string(got) != test.original {
					t.Fatalf("startup file changed: %q", got)
				}
			} else if _, err := os.Stat(rc); !os.IsNotExist(err) {
				t.Fatalf("startup file was created: %v", err)
			}
			for name, other := range homeRCs {
				if name != test.shell && string(mustReadCLI(t, other)) != "# do not edit\n" {
					t.Errorf("installer changed the %s profile", name)
				}
			}
		})
	}

	for _, newline := range []string{"\n", "\r\n"} {
		t.Run(fmt.Sprintf("uninstall preserves bytes around a block with %q line endings", newline), func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, ".bashrc")
			before := "# before\r\n" + completionBegin + " (another comment)\n"
			after := "# after\xff\r\n"
			block := strings.Join([]string{completionBegin, "source <(acm completion bash)", completionEnd, ""}, newline)
			mustWriteFile(t, path, before+block+after, 0o600)
			runCompletionFixture(t, home, filepath.Join(home, "bin", "acm"), "sh", "-c", uninstall["bash"])
			if out := string(mustReadCLI(t, path)); out != before+after {
				t.Fatalf("uninstall changed bytes around the block: %q", out)
			}
		})
	}
}

func completionDownloads(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	arch := runtime.GOARCH
	archive := "acm_1.2.3_linux_" + arch + ".tar.gz"
	const fake = `#!/bin/sh
case "$*" in
  version) printf 'acm 1.2.3\n' ;;
  'completion bash') printf 'ACM_FIXTURE_LOADED=yes\n' ;;
  *) exit 1 ;;
esac
`
	var buffer bytes.Buffer
	zip := gzip.NewWriter(&buffer)
	bundle := tar.NewWriter(zip)
	if err := bundle.WriteHeader(&tar.Header{Name: strings.TrimSuffix(archive, ".tar.gz") + "/acm", Mode: 0o755, Size: int64(len(fake))}); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Write([]byte(fake)); err != nil {
		t.Fatal(err)
	}
	if err := bundle.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dir, archive), buffer.String(), 0o600)
	manifest := releasetest.Manifest("1.2.3", fmt.Sprintf("%x", sha256.Sum256(buffer.Bytes())), archive)
	mustWriteFile(t, filepath.Join(dir, "checksums.txt"), string(manifest), 0o600)
	mustWriteFile(t, filepath.Join(dir, "checksums.txt.sshsig"), string(releaseauth.SSHSignature(releasetest.PrivateKey(), manifest)), 0o600)
	mustWriteFile(t, filepath.Join(dir, "bin", "curl"), `#!/bin/sh
while [ "$#" -gt 0 ]; do
  case "$1" in
    --version) printf 'curl 8.0.0\n'; exit ;;
    -o) shift; out=$1 ;;
    https://*) asset=${1##*/} ;;
  esac
  shift
done
case "$asset" in
  withdrawn-versions.txt?ref=main) printf '# fixture policy\n' > "$out"; printf '200 ' ;;
  *) cp "$FIXTURE_DOWNLOADS/$asset" "$out" ;;
esac
`, 0o700)
	return dir
}

func sectionCode(t *testing.T, doc, section, language string) string {
	t.Helper()
	_, sectionText, ok := strings.Cut(doc, section)
	_, rest, foundFence := strings.Cut(sectionText, "```"+language+"\n")
	code, _, closed := strings.Cut(rest, "\n```")
	if !ok || !foundFence || !closed {
		t.Fatalf("%s has no %s block", section, language)
	}
	return code
}

func fixtureInstaller(t *testing.T) string {
	t.Helper()
	requireCompletionTool(t, "ssh-keygen")
	source := string(mustReadCLI(t, "../../install.sh"))
	path := filepath.Join(t.TempDir(), "install.sh")
	signer := releaseauth.SSHSignerLine(releasetest.PublicKey())
	const prefix = "acm_release_signer="
	lines := strings.Split(source, "\n")
	count := 0
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			lines[i] = prefix + "'" + signer + "'"
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one installer signer assignment, got %d", count)
	}
	mustWriteFile(t, path, strings.Join(lines, "\n"), 0o700)
	return path
}
