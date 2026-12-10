# Launch hang on macOS and Rosetta architecture choice
Date: 2026-12-10
Status: done

## Goal

On the author's Mac, every interactive `claude` launched through the acm shim stops before the client starts. `acm client run` sends the kitty keyboard query `\x1b[?u` and reads the reply on a second open of `/dev/fd/<tty>` with `O_NONBLOCK`. On Linux that open creates a new file description, so the 80 ms budget holds. On macOS opening `/dev/fd/N` duplicates the existing description, `O_NONBLOCK` does not apply, and the read blocks until a key is pressed when the terminal does not answer. Non-terminal launches are unaffected (`claude --version` ends in about 0.08 s). The same Mac runs an x86_64 acm under Rosetta: `install.sh` chooses the architecture from `uname -m`, which reports `x86_64` in a translated shell, and `acm upgrade` keeps `runtime.GOARCH`. Fix both before the first formal release (user decision, 2026-12-10).

## Acceptance Criteria

### Terminal query

1. Terminal queries (`queryKitty`, `alternateScreenActive`, and any other caller of `queryTerminal`) never block past their budget on any Unix, whether the read descriptor is blocking or nonblocking and whether or not the terminal answers. The read path does not rely on `O_NONBLOCK` taking effect on a reopened `/dev/fd/N` (for example: termios `VMIN=0, VTIME=0` or a poll/select wait on the descriptor), and the caller's termios, file status flags, and stdin description are exactly restored afterwards.
2. A reply that arrives within the budget is still read completely and parsed, so no reply bytes are left in the input buffer to appear as typed text.
3. Regression tests on a pseudo-terminal: (a) a silent terminal read through a blocking descriptor that shares the caller's file description (modelling macOS `/dev/fd` semantics) returns within the budget plus a small margin, and the same test hangs or exceeds the budget on the pre.8 code; (b) an answering terminal yields the parsed kitty flags and leaves no bytes unread; (c) after the query the original descriptor's blocking mode and termios are unchanged. `acm client run` of a stub client on a silent pty starts the stub within the budget.

### Architecture on Apple Silicon

4. `install.sh` on macOS picks `arm64` when the machine supports it (`sysctl -n hw.optional.arm64` is `1`), even in a shell translated by Rosetta; other platforms keep the `uname -m` mapping. Test with stand-in `uname` and `sysctl` commands on PATH.
5. `acm upgrade` on darwin selects the `darwin_arm64` asset when the running amd64 binary is translated or the machine supports arm64 (`sysctl.proc_translated` or `hw.optional.arm64`), so a Rosetta install moves to the native binary on its next upgrade; the selected asset is reported. Explicit `GOARCH` overrides in tests still win. Test through an injectable probe; darwin cross-builds compile the real probe.
6. README states that macOS installs and upgrades use the native arm64 build on Apple Silicon, including from a Rosetta shell.

### Gates and scope

7. Gates in an image rebuilt from the workspace with `--pull=false --network=none`, no new image pulls: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin amd64/arm64, Windows, and Linux arm64 cross-builds, and solo performance runs in default and `--binary` modes.
8. No host changes, no real clients, no network, no git operations. The Worker does not edit `docs/readiness.md`, `AGENTS.md`, or `.ai/plan/`. No personal data in code, tests, or docs.

## Summary

Terminal queries no longer rely on `O_NONBLOCK` on a reopened `/dev/fd/N`. `queryTerminal` reads through a duplicate of the caller's descriptor with non-canonical `VMIN=0` and `VTIME=0`, so a silent terminal returns within the 80 ms budget on Linux and macOS, and termios and file status flags are restored afterwards. A pty test models the macOS shared description, shows the pre.8 read still blocked at 80 ms, and checks that kitty and alternate-screen queries return in time, that a reply is read completely, and that `acm client run` starts a stub on a silent pty. On macOS, `install.sh` and `acm upgrade` pick the arm64 build when `hw.optional.arm64` is 1 or the process is translated, so a Rosetta install moves to the native binary on its next upgrade; an explicit `GOARCH` still wins. Docker suite, race, vet, gofmt, Darwin, Windows, and Linux arm64 cross-builds, and both timer modes passed.

## Key Decisions

- The read path uses termios `VMIN=0/VTIME=0` on a duplicated descriptor instead of a poll wait, which works the same on every Unix and needs no new dependency.
- The regression test models the macOS shared file description on Linux, because native macOS cannot run here; the author confirms on the Mac with pre.9.
- A Rosetta install already at the latest version moves to arm64 only on the next release's upgrade.

## Changes

- Terminal query: `internal/core/terminal_unix.go`.
- Architecture: `install.sh`, `internal/core/upgrade.go`, `upgrade_arch_darwin.go`, `upgrade_arch_other.go`.
- Docs: `README.md`.
- Tests: `internal/core/terminal_linux_test.go`, `upgrade_arch_test.go`, `internal/cli/launch_query_linux_test.go`, `install_arch_linux_test.go`.

## Notes

- Native macOS behaviour cannot be run here; the fix is verified on Linux with a test that models the shared file description, by cross-builds, and later on the author's Mac with pre.9.
- Worker: Grok, after a nudge to stop planning and start editing.
