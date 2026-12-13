//go:build linux

package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallScriptArch(t *testing.T) {
	installer := fixtureInstaller(t)
	downloads := completionDownloads(t)
	cases := []struct {
		name, unameS, machine, arm64, want string
		sysctl                             bool
	}{
		{name: "rosetta", unameS: "Darwin", machine: "x86_64", arm64: "1", want: "darwin_arm64", sysctl: true},
		{name: "apple silicon", unameS: "Darwin", machine: "arm64", arm64: "1", want: "darwin_arm64", sysctl: true},
		{name: "intel", unameS: "Darwin", machine: "x86_64", arm64: "0", want: "darwin_amd64", sysctl: true},
		{name: "darwin without sysctl", unameS: "Darwin", machine: "x86_64", want: "darwin_amd64", sysctl: true},
		{name: "linux amd64 ignores arm64 sysctl", unameS: "Linux", machine: "x86_64", arm64: "1", want: "linux_amd64"},
		{name: "linux aarch64", unameS: "Linux", machine: "aarch64", arm64: "1", want: "linux_arm64"},
		{name: "linux arm64 name", unameS: "Linux", machine: "arm64", arm64: "1", want: "linux_arm64"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, "stub-bin")
			urlLog := filepath.Join(home, "urls")
			sysctlLog := filepath.Join(home, "sysctl")
			mustWriteFile(t, filepath.Join(bin, "uname"), `#!/bin/sh
case "$1" in
  -s) printf '%s\n' "$STUB_UNAME_S" ;;
  -m) printf '%s\n' "$STUB_UNAME_M" ;;
  *) printf 'unexpected uname %s\n' "$*" >&2; exit 1 ;;
esac
`, 0o755)
			mustWriteFile(t, filepath.Join(bin, "sysctl"), `#!/bin/sh
printf '%s\n' "$*" >> "$ACM_SYSCTL_LOG"
if [ "$1" = "-n" ] && [ "$2" = "hw.optional.arm64" ] && [ -n "$STUB_ARM64" ]; then
  printf '%s\n' "$STUB_ARM64"
  exit 0
fi
exit 1
`, 0o755)
			mustWriteFile(t, filepath.Join(bin, "curl"), `#!/bin/sh
out=
url=
show_version=0
prev=
for arg in "$@"; do
  case "$prev" in
    o) out=$arg; prev=; continue ;;
  esac
  case "$arg" in
    --version) show_version=1 ;;
    -o) prev=o ;;
    https://*) url=$arg ;;
  esac
done
if [ "$show_version" -eq 1 ]; then
  printf 'curl 8.0.0\n'
  exit 0
fi
printf '%s\n' "$url" >> "$ACM_URL_LOG"
case "$url" in
  */withdrawn-versions.txt?ref=main) printf '# fixture policy\n' > "$out"; printf '200 '; exit 0 ;;
  */checksums.txt|*/checksums.txt.sshsig) cp "$FIXTURE_DOWNLOADS/${url##*/}" "$out"; exit 0 ;;
esac
exit 1
`, 0o755)
			mustWriteFile(t, filepath.Join(bin, "gh"), "#!/bin/sh\nexit 1\n", 0o755)
			if err := os.Mkdir(filepath.Join(home, "tmp"), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", installer)
			cmd.Env = []string{
				"HOME=" + home,
				"PATH=" + bin + ":/usr/bin:/bin",
				"TMPDIR=" + filepath.Join(home, "tmp"),
				"ACM_INSTALL_DIR=" + filepath.Join(home, "bin"),
				"ACM_VERSION=v1.2.3",
				"ACM_COMPLETION=no",
				"STUB_UNAME_S=" + test.unameS,
				"STUB_UNAME_M=" + test.machine,
				"STUB_ARM64=" + test.arm64,
				"ACM_URL_LOG=" + urlLog,
				"FIXTURE_DOWNLOADS=" + downloads,
				"ACM_SYSCTL_LOG=" + sysctlLog,
			}
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("installer completed without an archive: %s", out)
			}
			wantArchive := "acm_1.2.3_" + test.want + ".tar.gz"
			if !bytes.Contains(out, []byte(wantArchive)) {
				t.Fatalf("output missing %s: %s", wantArchive, out)
			}
			opposite := "arm64"
			if strings.HasSuffix(test.want, "arm64") {
				opposite = "amd64"
			}
			platform := strings.TrimSuffix(strings.TrimSuffix(test.want, "arm64"), "amd64")
			other := platform + opposite
			if bytes.Contains(out, []byte("acm_1.2.3_"+other+".tar.gz")) {
				t.Fatalf("selected %s as well as %s: %s", other, test.want, out)
			}
			logged, readErr := os.ReadFile(sysctlLog)
			called := readErr == nil && len(bytes.TrimSpace(logged)) > 0
			if called != test.sysctl {
				t.Fatalf("sysctl called = %v, log %q, err %v", called, logged, readErr)
			}
			if test.sysctl && !bytes.Contains(logged, []byte("hw.optional.arm64")) {
				t.Fatalf("sysctl log = %q", logged)
			}
		})
	}
}
