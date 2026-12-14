# Fix native drill version checks and Windows exit status
Date: 2026-12-14
Status: done

## Goal

The pre.16 release run (49258063820) proved the Go 1.26 macOS binary launches, but the macOS drill failed at "Install the pinned release with install.sh" with `Expected acm version 0.1.0-pre.16`. A release build prints `acm <version> (commit <sha>, built <date>)`, and `version_is` in `deploy/testdata/native/unix.sh` requires exactly `acm <version>`. `Assert-Version` in `deploy/testdata/native/windows.ps1` makes the same exact comparison, yet the Windows job was green on pre.15 and pre.16. So the Windows step most likely swallows the script's failure exit, and its passes cannot be trusted. Offline checks missed both because local fixture builds carry no commit or build date. Fix all three and ship pre.17.

## Acceptance Criteria

1. Version checks in both native harnesses accept `acm <version>` optionally followed by ` (commit …, built …)` in the exact `core.VersionText` format, and reject any other version or trailing text. Apply this to every place either harness checks a version (live binary, README manual install, rollback, Homebrew, Scoop, PATH-resolved).
2. Windows exit status: find out from the workflow and harness code why a failing `windows.ps1` can leave the "Run the Windows drills" step green under `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "& '{0}'"`, state the cause in the report, and fix it so any non-zero exit of the harness fails the step (for example by running the harness with `powershell.exe -File` and exiting with its code). Apply the same review to `native.yml`.
3. Self-check: before the drills, the Windows job runs a step that proves a deliberately failing PowerShell script launched the same way as the harness yields a non-zero exit, and fails the job if it does not. It must not depend on network or secrets.
4. Offline coverage: the Linux-runnable parts of the harness tests and the operations walkthroughs use binaries built with release-style `-X` values for `Commit` and `BuildDate`, so a strict-format bug like this one fails offline. A test feeds the version-check logic both forms and a wrong version.
5. Gates: Docker suite `--network=none`, race, vet, gofmt, five cross-builds, offline operations and release replays, bash syntax, PowerShell parser on changed `.ps1` and workflow scripts, `actionlint` (cached offline binary), host `go test ./...` with a temporary HOME.

## Out of scope

- Product code changes; pre.16 binaries are correct.
- Tagging pre.17 (user step). The hosted macOS and Windows drills on pre.17 are the final proof.

## Summary

Both native harnesses now check versions through a `version-is` command in the drill helper that accepts `acm <version>` with or without the release suffix `(commit <hex>, built <UTC>)`. The Windows jobs in `release.yml` and `native.yml` use the recognized `powershell` shell with `-File`, launch the harness with `-File`, and first prove that a probe exiting 17 propagates. Rollback fixtures and the operations walkthroughs build release-stamped binaries.

## Key Decisions

- Root cause of the false Windows green: the custom shell started with `powershell.exe`, which the Actions runner does not map to a `.ps1` extension, so `-Command "& '{0}'"` ran an extensionless step file that Windows PowerShell could hand off without running the harness. The Windows drills on pre.15 and pre.16 most likely never ran.
- Version matching lives in the Go helper so macOS, Windows, and Linux replays share one tested rule.

## Changes

- `deploy/testdata/native/main.go`, `main_test.go`: `version-is` command and `TestVersionMatches`.
- `deploy/testdata/native/unix.sh`, `windows.ps1`: use `version-is`; release-stamped rollback fixtures; exact `Current version` line check on Windows.
- `.github/workflows/release.yml`, `native.yml`: Windows shell, exit-status probe step, `-File` harness launch.
- `deploy/testdata/operations/walk.sh`, `package-walk.sh`: release-stamped fixtures checked with `version-is`.

## Notes

- Gates passed: offline Docker build, suite, race, vet; five cross-builds; offline operations and release replays; gofmt; bash syntax; PowerShell 7 parser and launch replay with the runner preamble and epilogue; actionlint (cached 1.7.9); host suite.
- pre.17 is the first hosted run expected to execute the Windows drills, so new Windows findings are possible.
