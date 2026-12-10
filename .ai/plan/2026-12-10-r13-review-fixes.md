# Fixes from the r13 expert review
Date: 2026-12-10
Status: done

## Goal

The five-reviewer pass on round r13-host-l2 found code gaps that would let the host drill pass while users still hit them: upgrades leave group-writable executable trees, `.env` round trips move or corrupt lines, the switch record can disagree with live files, Grok replay ignores its running guard, endpoints can leak credentials, two CLI contracts are inconsistent, and the performance harness lacks two read cases and network confinement in host mode. Fix them in the workspace so the next pre release can be checked on the host. Dispositions confirmed by the user on 2026-12-10 (fix all listed; startup probe, offline drill, signed provenance deferred; restart still declined).

Prior art from the review: dotenv's parser (quoted multiline values), Homebrew's installer ownership and permission repair, GitHub CLI's JSON and exit-code contracts, npm's logging controls.

## Acceptance Criteria

### Managed tree permissions (T3)

1. `acm upgrade` (including the post-upgrade shim refresh) and every command that refreshes shims leave no group- or other-writable directory along any managed executable path: `~/.acm`, `bin`, `libexec`, `clients`, each client directory, and the active version tree (package and dependency directories). Generated files whose bytes already match are still checked for type and mode. A path owned by another user is refused with an error that names the path and the fix command; nothing is executed from it.
2. `install.sh` (and `install.ps1` where it applies) creates its directories without group or other write regardless of umask, and tightens an existing acm-owned executable directory.
3. Test: seed a pre.4-like home under umask 002 with 0775 directories (including a client version tree and its npm dependency directories) and an identical shim, run only the upgrade path (no `client install` afterwards), and check every path's mode, type, and link target. Repeat for a fresh bootstrap under umask 002.

### `.env` handling (T4, T5)

4. A tracked assignment removed when switching away is restored at its original position with its original line ending when switching back, so the file is byte-identical. Tests: removed key between a comment and an untracked line; removed key as the unterminated last line; the existing layouts still pass.
5. A `.env` the line format cannot round-trip safely — a quoted value spanning lines, or a tracked key assigned more than once — is refused before any write, with an error that names the file and the line and says how to fix it. Tests for both, checking that live files are unchanged.
6. A switch whose projected bytes equal the live bytes does not rewrite the file (inode and mtime unchanged), while the applied record is still established (t1).

### Switch record and recovery (T9, T10)

7. The applied record (`stack.json` and `name`) and the live files always recover to the same side of a switch. A failure injected after `stack.json` is replaced and before `name` is replaced, followed by a fresh acm process, leaves `config status`, `config diff`, the name record, and live hashes in agreement, and the journal is kept until that state is committed.
8. Every journal replay that writes Grok live files (switch, removal, and any read such as `config status` that settles a journal) first applies the Grok running guard. Test: partly applied Grok journal plus the fixture `auth.json.lock`: `status` and `use` leave live hashes and the journal unchanged; after the lock is removed, the next command settles exactly once.

### Secret exposure (T11, t3, t4)

9. Endpoints shown by `config show` (text and JSON), `config diff`, `config status`, and error messages redact URL userinfo and query values. Schema fetch errors do not echo credentials in the source URL, and schema command sources are not printed verbatim. Tests with synthetic markers check stdout, stderr, JSON, and that no marker reaches a process argument acm builds.
10. The HTTP schema reader rejects a response over its cap or with invalid JSON before replacing the cached schema; a command source has a deadline and an output cap. Tests: oversize, invalid, and stalled sources keep the previous schema.
11. Managed npm installs write no npm debug log outside a private temporary location that is removed afterwards. Test with a fake npm that would write a log containing a synthetic marker.

### CLI contracts (T12, T13, t2, t5)

12. `config use <client> --discard` (and `--save`, `--keep-live`, `--take-config`) without a name carries the given choice through the picker: no second question. PTY test compares named and picked invocations.
13. `config status <client>` exits 1 when that client's state is `error` (as `busy` does); `config diff --json` always prints exactly one JSON object on stdout, including on failure, with exit codes as documented. Help and README state the contract. Tests with a damaged tracked JSON file and a held lock, both streams.
14. `client install` rechecks the pin under the publication lock and fails cleanly if it changed during the download; help and README say that a bare install uses the pin or looks up the latest version, and that `client list` is the local check.
15. A failed update of a pinned client names `acm client pin <client> <version>` and `acm client unpin <client>` as the next step instead of only "Check npm".

### README (T2)

16. README's config section gives a create-first path for an empty home and an import path for existing client files, each with show, edit, use, status, and switching back, and matches the binary's help.

### Performance harness (T8, t6)

17. The harness times `config status` and `client list` as read cases (fixture and host read targets as written in the scorecard).
18. In `--binary` mode every proxy variable of the measured children points at the loopback fixture, `NO_PROXY` is cleared, and the run fails if any child request reaches anything other than the fixtures. Test that a request to another host fails the run. The default mode keeps its interface check.

### Gates

19. Image tests, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin and Windows cross-builds, one solo default performance run and one `--binary` run meeting every target, all in Docker with `--network=none` and no image pulls. No host changes, no real clients, no git.

## Summary

Upgrades, installs, and shim refresh now repair the whole managed executable tree: every directory on the launch path loses group and other write, matching generated files are still checked for type and mode, and a path owned by another user is refused with the path and a `chown` command before anything runs from it. Both installers create their directories private regardless of umask (owner-only ACL on Windows). Gemini `.env` keeps every byte through a round trip, including removed keys restored at their original line and ending; multiline quoted values and duplicate tracked keys are refused before any write; identical bytes are not rewritten. The applied record and live files recover to the same side when publishing the name fails, and every Grok journal replay waits for the Grok lock. Endpoints in show, diff, status, and errors drop URL userinfo and query values; schema sources are capped, validated, bounded in time, and never printed or put in argv; npm logs go to a private temporary directory. `config use` keeps conflict flags through the picker, `config status <client>` exits 1 on error, `config diff --json` always prints one object, `client install` rechecks the pin under the lock, and a failed pinned update names `client pin` and `client unpin`. README walks an empty home (create first) and an existing one (import). The performance harness times `config status` and `client list`, and in `--binary` mode routes children through the loopback proxy and blocks other network access with a seccomp user-notification filter.

Gates passed in Docker with networking off: image tests, race, vet, gofmt, shell syntax, four cross-builds, and both performance modes with all 73 targets (populated Codex switch p95 41.2 ms default, 32.6 ms `--binary`; host load average about 60 during the runs). The first `--binary` run failed its network guard on a local Unix socket; the guard was corrected and the rerun passed.

## Key Decisions

- Review dispositions confirmed by the user on 2026-12-10: fix T1-T5, T7-T13 and all minors; defer the client startup probe (reliability L3), outage drills with offline recovery (reliability L3/L4), and signed provenance (security L4, existing gap); restart still declined.
- Legacy trees are repaired in place rather than reinstalled; a path owned by another user is refused instead of trusted.
- The harness enforces host-mode confinement itself (loopback proxy plus seccomp user notification), because user namespaces are not available on the author's machine. No new dependency.
- Endpoint redaction keeps scheme, host, and path visible so users can still tell configs apart.

## Changes

- Permissions: `internal/core/state_dir.go`, `state_dir_unix.go`, `state_dir_other.go`, `client.go`, `upgrade.go`, `install.sh`, `install.ps1`.
- `.env`: `internal/core/keydoc.go`, `keydoc_env.go`, `switch_account.go`.
- Record and recovery: `internal/core/switch_stack.go`, `switch.go`.
- Redaction and schema: `internal/core/redact_url.go`, `switch_detail.go`, `schema.go`, `schema_command.go`, `client_fetch.go`, `client_fetch_unix.go`, `client_fetch_other.go`, `internal/cli/schema.go`, `diag.go`.
- CLI contracts: `internal/cli/cli.go`, `command.go`, `command_run.go`, `jsonout.go`, `switch.go`; README.
- Performance: `internal/performance/main.go`, `network_linux.go`, `proxy_linux.go`, `process_linux.go`, `shim_linux.go`, `upgrade.go`.
- Tests: `internal/core/switch_quality_test.go`, `switch_stack_test.go`, `internal/cli/side_effects_test.go`, `internal/cli/client_install_linux_test.go`, `schema_source_linux_test.go`, `switch_contract_linux_test.go` (new), `internal/performance/proxy_linux_test.go`.

## Notes

- Not verified natively: PowerShell ACLs on Windows; the `--binary` guard on the author's machine (pass 2 of r13-host-l2).
- Deferred, with scorecard gaps: client startup probe before activation (reliability L3), registry and release outage drills with offline recovery on the host (reliability L3/L4), signed release provenance (security L4, existing gap). Host restart stays unmeasured (user declined again, 2026-12-10).
