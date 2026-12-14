# Remove the release withdrawal mechanism
Date: 2026-12-14
Status: done

## Goal

Remove the release withdrawal mechanism added in round 25 (`deploy/withdrawn-versions.txt` and every reader of it). Nobody but the author installs acm. The mechanism protects no one, adds a network dependency on `main` to every install, upgrade, and publish, and broke every install of pre.14 until the 404 fix (user decision 2026-12-14). A bad release is now handled by shipping the next one. The mechanism can be designed again once acm has outside users.

## Acceptance Criteria

1. `deploy/withdrawn-versions.txt` is deleted. No code, script, workflow, test, or doc reads, mentions, or fetches it, and nothing fetches `contents/...?ref=main` for policy. `grep -rni withdraw` over the repo (excluding `.git` and `.ai`) returns only unrelated words (for example the syscall comment in `internal/performance/network_linux.go`).
2. Installers: `install.sh` and `install.ps1` drop the policy fetch, the withdrawn checks during selection, pinned install, and the recheck before promotion, and the "unreadable or withdrawn" live-executable handling becomes "unreadable" only. Signature, checksum, version-line, lock, and rollback behavior is otherwise unchanged. The `install.sh` URL allowlist drops the policy URL.
3. Go updater (`internal/core/upgrade.go`, `internal/cli/`): remove `WithdrawnVersions`, `CurrentWithdrawn`, the policy fetch and recheck, the withdrawn status, help text, `recovery` preservation that exists only for withdrawn builds, and the `upgrade --check` help mention. Upgrade check statuses and exit codes are otherwise unchanged; the JSON output contract and its tests are updated accordingly. If a field (for example `recovery`) is still produced by another path, keep it.
4. Release tooling: `deploy/release-policy.sh` loses `fetch_withdrawal_policy`, `load_withdrawal_policy`, and `is_withdrawn`; `publish-release.sh` and `publish-package.sh` drop their withdrawal checks. `highest_formal_release` keeps working without the filter. Workflows still pass `actionlint`.
5. Test harnesses: `deploy/testdata/operations/` (walk, release-walk, package-walk, windows-walk.ps1, release-server.go, gh-standin), `deploy/testdata/native/`, and `internal/performance/upgrade.go` drop withdrawal fixtures and steps. Tests that only covered withdrawal are deleted; tests that covered other behavior through a withdrawal path are kept and rewritten without it.
6. Docs: README (manual install blocks, Unix and Windows rollback blocks, `ACM_OFFLINE_POLICY` / `$OfflinePolicy`, the release runbook's withdraw-then-ship step becomes "ship the next pre-release"), `docs/cli.md`, and `docs/readiness.md` (current-state text only; history rows stay as written). README code blocks that the native harness extracts still extract and run.
7. Compatibility: released builds up to pre.15 already treat a 404 on the policy as empty. Never add the file back to `main`. Record this in the README release notes section or a code comment only if needed to stop someone re-adding it; no new mechanism.
8. Gates: Docker suite `--network=none`, `go test -race ./...`, `go vet ./...`, gofmt, five cross-builds, offline operations and release walkthrough replays, PowerShell parser check on changed `.ps1` and README PowerShell blocks, `actionlint`, host `go test ./...` with a temporary HOME.

## Out of scope

- The pre.15 macOS drill failure (cause unknown; handled separately once the log is available).
- r26 Steps B and C.

## Summary

Removed `deploy/withdrawn-versions.txt` and every reader: both installers, the Go updater and CLI, the release and package scripts, the operations and native harnesses, the performance fixture, README, `docs/cli.md`, and current-state text in `docs/readiness.md`.

## Key Decisions

- A bad release is handled by shipping the next one; no replacement mechanism.
- The withdrawn-build backup preservation path in the updater was removed with it; `recovery` stays for pending recovery and backup or cleanup failures.
- The r25 History row in `docs/readiness.md` stays as written.

## Changes

- `install.sh`, `install.ps1`: no policy fetch, allowlist entry, or withdrawn checks; unreadable live executables still go to recovery.
- `internal/core/upgrade.go`, `internal/cli/`: dropped `WithdrawnVersions`, `CurrentWithdrawn`, the policy fetch and recheck, and the withdrawn status and help.
- `deploy/release-policy.sh`, `publish-release.sh`, `publish-package.sh`: dropped policy helpers and checks.
- Harnesses, README blocks, and docs updated; README release runbook now says to ship the next pre-release after a failed preview drill.

## Notes

- Gates passed: Docker suite offline, race, vet, gofmt, five cross-builds, offline operations and release replays, PowerShell parser, actionlint (cached 1.7.9, `concurrency.queue` suppressed), host `go test ./...`.
- pre.14 and pre.15 treat a missing policy as empty; pre.13 fails on the 404 and needs a pinned reinstall. Never add the file back to `main`.
- Windows ACL steps are covered by syntax checks only until the next hosted Windows drill.
