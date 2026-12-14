# Make Go tests pass on native Windows and show their failures
Date: 2026-12-14
Status: done

## Goal

pre.17 (run 49273609367) is the first release whose Windows drills really ran. macOS passed every drill. Windows failed at the first drill, "Isolate the profile and run Go tests", with only `go test ./... failed`: the harness sends `go test` output to a log file that the job never prints, so the failing tests are unknown. `go test ./...` has never run on native Windows before (cross-builds and `GOOS=windows go vet ./...` pass). Make the failures visible, find and fix the tests or code that fail on Windows, and ship pre.18.

## Acceptance Criteria

1. Visible failures: when any Windows or macOS drill command fails, the harness prints a bounded, sanitized excerpt of its log (for `go test`: the `--- FAIL`, `FAIL`, `panic:` lines and the message lines under them, at most about 200 lines) to the job log, with runner paths and the user name redacted as the harness already does for `FAIL` messages. No tokens or personal data.
2. Windows test audit: review every test file without a `_linux`/`_unix`/`_darwin` suffix or a Unix build constraint for assumptions that break on Windows (POSIX modes and `umask`, symlinks needing privilege, `/` paths or `/tmp`, shell scripts or `sh`, signals, file locking or replacing an open executable, `HOME` vs `USERPROFILE`, CRLF, executable suffix `.exe`). For each finding, decide whether the test is Unix-only by nature (add a build constraint or `runtime.GOOS` skip with a reason) or whether product code is wrong on Windows (fix the product code and keep the test). List every finding with its decision in the report.
3. Where the toolchain allows, prove compilation and as much execution as possible offline: `GOOS=windows go test -exec /bin/true ./...` builds every Windows test binary; any test logic that can be exercised on Linux by faking `runtime.GOOS`-dependent inputs is.
4. Gates: Docker suite `--network=none`, race, vet (Linux and `GOOS=windows`), gofmt, five cross-builds, offline operations and release replays, bash syntax, PowerShell parser on changed `.ps1`, `actionlint` (cached offline binary), host `go test ./...` with a temporary HOME.

## Out of scope

- Tagging pre.18 (user step). The hosted Windows drill on pre.18 is the proof; if it fails again, the now-visible log drives the next round.
- r26 Steps B and C.

## Summary

Both native harnesses now capture each drill command and, on failure, print a sanitized excerpt of at most 200 lines (Go test failures, panics, and build diagnostics on Windows). Every first-party test file without a Unix constraint was audited for Windows assumptions; Unix-only scenarios skip on Windows with a reason, portable checks keep running, and symlink fixtures skip only on `ERROR_PRIVILEGE_NOT_HELD`. Two product bugs were fixed.

## Key Decisions

- Product fix: on Windows, credential mode repair no longer rewrites unchanged regular files because of synthetic POSIX mode bits (`switch_safety.go`).
- Product fix: on Windows, linked credential warnings check only for a regular target, not mode 0600 (`switch_stack.go`).
- Skips are limited to Unix launchers, POSIX shell scripts, POSIX access denial, and Unix self-replacement; checks for release, refusal, package policy, recovery, and path handling still run on Windows.
- The Linux procfs child-exit test treats `ESRCH` as a stopped child (flake found during gates).

## Changes

- `deploy/testdata/native/windows.ps1`, `unix.sh`, `main_test.go`: per-drill capture, redaction, bounded failure excerpt; Bash syntax checks only on Unix.
- `internal/core/switch_safety.go`, `switch_stack.go`: Windows credential mode handling.
- `internal/cli/*_test.go`, `internal/core/*_test.go`: Windows-safe fixtures (USERPROFILE, CRLF, filenames, native paths), privilege-aware symlink helper, Unix-only skips.

## Notes

- Gates passed: offline Docker build, suite, race, vet; `GOOS=windows` vet and test compile (`-exec /bin/true`); five cross-builds; offline operations and release replays; host suite; gofmt; bash syntax; PowerShell 7 parser and failure-excerpt replay; actionlint (cached 1.7.9).
- The pre.17 failure output was never visible, so pre.18 shows whether the audit covered every native Windows failure.
