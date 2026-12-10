# Round 15 third review findings
Date: 2026-12-10
Status: done

## Goal

The third five-reviewer review agreed that acm reaches L2 on the author's machines with `0.1.0-pre.6`, and reported nine major and six minor defects that block a commercial release (S1–S9, s1–s6 in the scorecard's Round 15 open gaps). The user chose to fix all of them in this round with one Worker (2026-12-10). Each fix comes with a regression test that fails on pre.6.

Prior art to follow:
- dotenv 17 `LINE` parsing (already mirrored in `keydoc_env.go`): validate the bytes that will be written, not only the inputs.
- mise separates installing a version from selecting it (`mise install` vs `mise use`): a remedy for an inactive version must not change the selected one.
- Atomic version switch: publish the new tree under a fresh name, then replace the selector link with a rename, as the active install path already does for new versions.

## Acceptance Criteria

### Switch and `.env`

1. S1a: The projected `.env` is validated with the same dotenv boundaries before anything is written. If the projection would change how dotenv reads any line (for example removing a key between an empty assignment and a line starting with a quote), the switch is refused with the file and line, and neither live files nor the journal change. Test with that layout.
2. S1b: Placement survives sparse intermediate configs: with tracked assignments A, B, C in order, the sequence settings-only → B-only → settings-only → A/B/C restores A, B, C in the original order and the file round-trips byte-identical. Repeated neighbour lines plus an unrelated inserted comment keep the restored line in its gap. Tests for both.

### Launch

3. S2: `client run` and the generated shim fallback validate the shared `libexec` directory and the managed ancestors before using them; a rejected path stops the launch with the path and the repair command, and is never placed on the child's PATH. Shim refresh failures that make launch unsafe are fatal for launch. Tests in an isolated home for both entry points with a rejected `libexec` and an unsafe ancestor, asserting a stub launcher is not reached.

### Redaction and schema sources

4. S3: Redaction removes credential-bearing fragments with or without a query, splits URLs at commas and other delimiters so each URL is redacted on its own, redacts URL-shaped JSON property names used as diff labels, and removes user info and credentials in paths where the scorecard's rules call them credentials. Marker tests in text and `--json` for `config show`, `config diff`, `schema show`, descriptions, nested values, and errors.
5. S8: A schema source carrying credentials (user info, query, or fragment) must use HTTPS; plain HTTP is refused before any request. Tests assert the plain listener receives zero requests; an HTTPS fixture succeeds, strips `Referer`, refuses a downgrade, and keeps the last good cache on rejection.

### Client packages and upgrade

6. S4a: The package exposure check and repair run in the binary that is being installed: the incoming binary's post-upgrade handoff (`__refresh-shims` or its successor) runs them, so the first upgrade into this release reports. A pre.5-style tree upgraded by the candidate in a fixture reports both active and inactive exposures on that first upgrade.
7. S4b: The remedy for an exposed inactive version keeps `current` and the pin, for example removing that version or reinstalling it without activating it; the hint shows a command that does that. The remedy for the active version stays a reinstall. Tests assert `current` and the pin are unchanged after following each hint.
8. S4c: A package repair or report failure (including a damaged inactive tree) is reported but never blocks replacing acm. The check is local and does not depend on release metadata. Test.
9. S5: Reinstalling the active version publishes the new tree beside the old one and switches `current` atomically; an interruption at any point leaves `current` resolving to a complete tree, or the next command recovers it. Fault test with a fresh process at each step.

### Recovery

10. S6: Removal replay always syncs every touched parent directory before retiring the journal, including when a nonempty live file already has the journal's bytes. Fault test with an injected sync failure after the rename.
11. S7: An interrupted removal whose live file conflicts can be finished without the user reconstructing exact bytes: either acm keeps the preimage privately (0600, inside `~/.acm`, removed when the journal retires) or offers a command that finishes or reverts without it. The message names that route. Test.
12. S9: Removal publication failures say that recovery is pending and which command finishes it, with the same wording as switch, rename, and rollback. Test.

### Minor

13. s1: The pin/unpin hint appears only when npm failed to resolve the requested top-level package version, not for any `E404`. Tests for a dependency 404 and a registry error.
14. s2: `install.ps1` treats an unreadable ACL as a warning and reports inherited grants at the directory where they originate, with Windows guidance; Unix checks report writable ancestors on both the given and the resolved path under HOME. Tests (PowerShell by stand-in if `pwsh` is absent; say so in the report).
15. s3: `install.sh` run without a controlling terminal prints the manual completion hint and no shell diagnostic; with a terminal it still asks. Test with no tty.
16. s4: `acm upgrade` reports the duration of release lookup, download, verification, replacement, and post-upgrade work (in `--json` and on stderr with a verbose or timing flag the Worker chooses, documented in help and README).
17. s5: README empty-home walkthrough labels the model and endpoint as values to substitute and shows how to check the bare command resolves to the managed shim; the prompt section limits Enter/`n` cancellation to confirmation and choice prompts; the JSON section documents the named `client list` failure (`problem`, exit 1).

### Gates and scope

18. Gates in an image rebuilt from the workspace with `--pull=false --network=none`, no new image pulls: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin, Windows, and Linux arm64 cross-builds, and solo performance runs in default and `--binary` modes meeting every target.
19. No host changes, no real clients, no network, no git operations. The Worker does not edit `docs/readiness.md`, `AGENTS.md`, or `.ai/plan/`. No personal data in code, tests, or docs.

## Summary

All third-review findings are fixed with regression tests. Gemini switches validate the projected `.env` before writing and keep placement across sparse configs and repeated neighbours. Both launch paths validate `libexec` and managed ancestors and stop before a rejected path reaches the child. Redaction removes user info, query, fragment, and secret-like path segments in text and JSON, keeps ordinary paths, and never merges JSON keys; credential-bearing schema sources require HTTPS. The incoming binary runs the package audit in its post-upgrade handoff; failures warn without blocking the upgrade; inactive versions get `acm client remove`, which keeps the selected version and pin. Active reinstalls publish beside the old tree, switch `current` by rename, and keep at most the previous copy. Removal replay always syncs touched parents; removal conflicts finish through `acm config discard` with a backup; removal publication errors say recovery is pending. Minors: exact npm version-resolution hint, advisory PowerShell ACL checks with grant origin, lexical and resolved ancestor checks, no `/dev/tty` diagnostic off a terminal, `acm upgrade --timing` and `timings_ms`, README substitutions and JSON contract. Docker gates passed; both timer modes met 76 of 76 targets.

## Key Decisions

- Validation REVISE 1 (Orchestrator, approved by the user): the first delivery showed only scheme and host for every URL, which hid endpoint paths in `config show` and `diff`; redacted JSON keys could overwrite each other; active reinstalls kept every previous copy. Fixed by keeping ordinary paths and masking only secret-like segments, suffixing colliding keys, and keeping at most the previous copy.
- Inactive versions are removed rather than reinstalled, following mise's split between installing and selecting a version.
- S7 uses `acm config discard` with a backup of the conflicting files instead of persisting the preimage.

## Changes

- Switch and `.env`: `internal/core/keydoc_env.go`, `keydoc.go`, `switch_stack.go`, `switch_review.go`.
- Launch and packages: `internal/core/client.go`, `client_fetch.go`, `upgrade.go`, `internal/cli/command_run.go`, `cli.go`, `command.go` (`client remove`, `upgrade --timing`).
- Redaction and schema: `internal/core/redact_url.go`, `schema.go`, `internal/cli/schema.go`, `jsonout.go`.
- Installers and docs: `install.sh`, `install.ps1`, `README.md`.
- Harness: `internal/performance/shim_linux.go`.
- Tests: `internal/core/r16_review_fixes_test.go`, `client_reinstall_linux_test.go`, `redact_url_test.go`, and updates to existing CLI and core tests.

## Notes

- Out of scope: s6 host evidence (next host pass), Linux restart, R7 content verification (security L3).
- PowerShell ACL behaviour is tested by source-level stand-in; native Windows is unverified.
