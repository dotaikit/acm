# Round 17 fourth review findings
Date: 2026-12-10
Status: done

## Goal

The fourth five-reviewer review kept every dimension at L2 on `0.1.0-pre.7` and reported U1–U9 and minors (scorecard: Round 17 open gaps) that block a commercial release. The user chose to fix all of them in this round with one Worker (2026-12-10). Each fix comes with a regression test that fails on pre.7. Deferred: signed updates and provenance, package content verification, independent operators, outage drills, Linux restart.

## Acceptance Criteria

### Client packages, upgrade, and launch

1. U1: A binary rollback to an older acm (the README rollback path) leaves every managed client launchable. Either the selected tree keeps a name older releases accept, or the active selector is normalised before the old binary can run (for example when publishing `acm.old`), and README states what rollback preserves. Fixture: a tree after an active reinstall is resolved by the pre.6 resolver rules (`safeManagedVersionDir`, generated shim fallback) and launches a stub.
2. U2: In the post-upgrade handoff the shim refresh runs first and always completes; the package audit runs after it with its own bounded budget and a non-blocking lock attempt, and a busy or failed audit only warns. Test with a held client lock: shims are refreshed and the upgrade exits 0 within the deadline.
3. U5: The child's PATH gains only validated acm wrappers: a directory that contains nothing but the validated npm wrapper, or every entry of `libexec` is validated before it is added. Test with an extra unvalidated executable in `libexec` that must not be reachable from the child.

### Redaction and schema transport

4. U3a: Redaction masks a path segment that follows a credential keyword segment (`token`, `key`, `api-key`, `apikey`, `secret`, `auth`, `password`, case-insensitive), path parameters (`;name=value`), and query parts containing braces; the URL matcher does not stop early inside a query. Marker tests in text and JSON for `config show`, `config diff`, `schema show`, and errors.
5. U3b: Every non-loopback schema source must use HTTPS; loopback HTTP stays allowed for fixtures. Test that a plain non-loopback listener receives zero requests.

### Switch, removal, and recovery

6. U4: Replaying any removal or switch journal (including one written by pre.6) validates the projected `.env` before writing and before settling; an unsafe projection is refused with a route that keeps the live bytes. Legacy-journal fixture, including one where another live file already has its projected bytes.
7. U6: When a backup or config directory chain is created, every new directory is synced before the destructive publication and before the journal retires. Fault tests with injected sync failures at each new ancestor, replayed in a fresh process.
8. U7: Credential files (Codex `auth.json`, Claude credentials, Gemini `.env` and `oauth_creds.json`, Grok `auth.json`) are written 0600 regardless of the existing mode; the temporary file is created 0600. Test with an existing 0644 file.
9. U8: A sync failure after the removal journal is published returns the common pending-recovery message naming `acm config status <client>`. Test.
10. U9: Placement survives A/B/C → B/C → C → settings-only → A/B/C and the other successive-drop orders; the file round-trips byte-identical. Tests.

### Minor

11. u1: When the applied record names a saved config that no longer exists, `config status <client>` says so, names the recovery command, and exits 1; `--json` reports a distinct state. Test.
12. u2: README Status and Prompts give the same removal conflict route (`acm config discard <client>`).
13. u3: `acm upgrade --json` on a failed lookup, download, or verification still writes one JSON object with the error and the completed phase timings. Test.
14. u4: `install.ps1` tells an access-denied directory apart from a missing one and warns; `acm client remove` of an absent version exits 1 with a clear message. Tests (PowerShell by stand-in if `pwsh` is absent).
15. u5: `config create` and `config edit` accept the endpoint from stdin or a file (`--endpoint-stdin`, `--endpoint-file`); the interactive prompt does not echo an endpoint containing credentials. Help and README updated. Tests.
16. u7: Profile populated Codex `config use` and `codex create`; restore at least 10 ms headroom under the 50 ms fixture cap in both timer modes, or report why not with measurements.

### Gates and scope

17. Gates in an image rebuilt from the workspace with `--pull=false --network=none`, no new image pulls: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin, Windows, and Linux arm64 cross-builds, and solo performance runs in default and `--binary` modes meeting every target.
18. No host changes, no real clients, no network, no git operations. The Worker does not edit `docs/readiness.md`, `AGENTS.md`, or `.ai/plan/`. No personal data in code, tests, or docs.

## Summary

All fourth-review findings are fixed with regression tests. Reinstalled clients publish under `<version>._acm-<generation>`, which older launchers accept; `acm __prepare-rollback` rewrites a pre.7 `~` selector before the README Unix rollback swaps the binary. The post-upgrade handoff refreshes shims first, then audits packages in a separate step with a 3 s budget and a non-blocking lock; a busy or failed audit only warns. The child PATH gains only `libexec/npm-bin`, checked by both launch paths to hold just the generated npm wrapper. Redaction masks values after credential path segments, path parameters, and brace-bearing queries; non-loopback schema sources require HTTPS. Journal replay validates the projected `.env`; new backup and config ancestors sync before publication; credential files publish 0600; removal sync failures give the pending-recovery message; Gemini placement survives every successive-drop order. Minors: missing applied config status, README discard route, `upgrade --json` on failure, install.ps1 access-denied warning, absent `client remove` exits 1, `--endpoint-stdin`/`--endpoint-file` with no echo. Docker suite, race, vet, gofmt, and cross-builds passed; both timer modes met 77 of 77 targets, populated Codex use 34.1/35.9 ms and create 23.3/22.3 ms p95.

## Key Decisions

- The rollback-compatible generation separator is `._acm-`; pre.7 `~` names stay readable, and new names are preferred when selecting and pruning.
- The package audit runs as a separate `__audit-client-packages` handoff after the shim refresh so a held client lock cannot delay shims.
- Validation APPROVE (user, 2026-12-10): two of three solo default timer runs each missed one switch target by a few ms (Grok 53.7 ms, Codex 62.9 ms) before a 77/77 run; accepted as machine noise.

## Changes

- Packages, upgrade, launch: `internal/core/client.go`, `upgrade.go`, `internal/cli/cli.go`, `command.go`, `command_run.go`, `jsonout.go`.
- Redaction and schema: `internal/core/redact_url.go`, `schema.go`.
- Switch, removal, recovery: `internal/core/switch.go`, `switch_create.go`, `switch_safety.go`, `switch_stack.go`, `switch_status.go`, `keydoc_env.go`, `secret_unix.go`, `secret_other.go`, `secret_windows.go`, `internal/cli/switch.go`.
- Installers and docs: `install.ps1`, `README.md`.
- Harness: `internal/performance/main.go`, `shim_linux.go`.
- Tests: `internal/core/r18_review_fixes_linux_test.go`, `internal/cli/r18_review_fixes_linux_test.go`, and updates to existing CLI and core tests.

## Notes

- Reviewer detail with file and line references: the five round 17 review outputs and the triage in `.ai/tmp/`.
- u6 (hardware details in the scorecard) was fixed in the r17-host-l2 commit.
- Follow-up: the Windows README rollback has no `__prepare-rollback` step; check whether Windows reinstalls can leave a `~` selector.
- PowerShell behaviour is tested by source-level stand-in; native Windows is unverified.
