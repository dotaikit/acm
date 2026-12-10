# Round 13 second review findings
Date: 2026-12-10
Status: done

## Goal

The second five-reviewer review of round 13 agreed that features, quality, security, ux, and performance are L2 on the author's machine, and reported fourteen major and seven minor findings. The user chose to rate first and fix the findings in this round with one Worker (2026-12-10). Fix every finding marked fix below so the next host pass and review start from a clean list. Dispositions: R6 warn only (user), R7 reinstall hint plus a security L3 gap (user), R13 rebutted.

Prior art to follow, not reinvent:
- `.env`: Gemini CLI loads `.env` with the `dotenv` package (v17). Its `LINE` regular expression defines where an assignment starts and ends, including quoted values that start after a newline and a leading BOM. Validation must use those boundaries.
- Redirects: Go `net/http` `CheckRedirect` and `Request.Header` (remove `Referer`, compare the scheme of `via[0]` and the new request).
- Directory sync after rename or remove: the same `fsync` of the parent directory acm already does after renames.

## Acceptance Criteria

### `.env` handling

1. R1: The `.env` check reads assignment boundaries the way `dotenv` 17 does. A quoted value whose quote opens on the line after `=`, and a BOM before the first assignment, are recognised. Any file whose reading by acm and by dotenv could differ is refused before anything is written, for live files and for saved configs, with a message that names the file and line. Tests cover both cases on switch, create, import, and save.
2. R2: Restored assignments are placed relative to surviving neighbour lines, not absolute line indexes. Tests: three- and four-step switch sequences across configs with different key sets, and a user inserting a comment line between switches, each ending with the expected line order and byte-identical round trips where the inputs are identical.

### Schema and output

3. R3: The `version` taken from a schema response becomes one safe filename component (or a digest) and the file is created inside the client's schema cache directory. Values with `/`, `\`, `..`, NUL, drive letters, or reserved Windows names are refused or mapped. Tests on each.
4. R4: URL redaction covers every output string: free-text fields such as `description`, URLs inside JSON arrays and nested objects, and query strings joined with `&`. Tests use a marker credential and assert it never appears in text or `--json` output.
5. R5: Schema fetch redirects drop `Referer` and refuse an HTTPS → HTTP downgrade. A credential-bearing schema source can be given on stdin or from a file so it does not appear in argv; help and README say so. Tests on a loopback server.

### Managed executables

6. R6: The installers (`install.sh`, `install.ps1`) and `acm upgrade` report every group- or other-writable ancestor of the executable directory up to HOME, each with the path and a `chmod` command. They warn and continue (user decision: do not refuse). Tests with a 0775 ancestor; nothing outside HOME is named.
7. R7: `acm upgrade` lists the client versions whose package trees had group- or other-writable entries before repair and prints the reinstall command for each. Content verification is not attempted (security L3 gap in the scorecard).
8. R8: `client run` and the shim fallback stop on any tree validation error, not only ownership errors, with a message naming the path and the repair command. Fixture tests for each error kind.
9. R9: The full mode repair of package trees runs at `acm upgrade` and at client activation (install, update, pin). `client list` and `client run` check only the selected client's active tree, without walking other clients; one broken client does not block the others. The performance harness gains cases with realistic npm package trees (thousands of files) for `client list` and `client run` startup, with targets in the harness's existing style.

### Switch record recovery

10. R10: A rollback or rename that fails while publishing the record keeps its journal until the whole record, including `name`, is published; the next command finishes it. Fault-injection tests run the recovery in a fresh process.
11. R11: After removing files or directories in a switch, removal, or recovery, the parent directory is synced. A sync error keeps the journal and fails the command. Injected sync failure tests.
12. R12: An interrupted `config remove` points to a command that finishes or reverts the removal; `config discard` either handles removal journals or is no longer suggested for them. Test.
13. R14: When a record publication fails, the message says recovery is pending and which command finishes it. README documents `config status [--json]` and what it does on a pending recovery.

### Minor findings

14. r1: A switch backup becomes visible to `config backups` only after all its files are complete (temporary name plus rename).
15. r2: `config diff --json=true` and other explicit boolean forms produce the same output as `--json`; the JSON decision comes from the parsed flag. Test.
16. r3: A missing `npm` gets the npm install remedy only; the pin/unpin hint appears only for version resolution failures. Test.
17. r4: The README empty-home path adds a launch step (`acm client run <client>`) and a PATH check for the shim directory.

### Docs and gates

18. R13 (rebutted): the performance README or help states that the `--binary` network guard detects accidental traffic from a trusted candidate and is not a sandbox.
19. Gates in an image rebuilt from the workspace with `--pull=false --network=none`, no new image pulls: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin, Windows, and Linux arm64 cross-builds, and one solo performance run in default and `--binary` modes meeting every target.
20. No host changes: do not touch the installed acm, `~/.acm`, client directories, or shell startup files; no real clients; no network; no git operations. `docs/readiness.md` is not changed by the Worker.

## Summary

All second-review findings marked fix are closed. `.env` validation follows dotenv 17's assignment boundaries and refuses next-line quotes and BOM-hidden assignments before any write; returning assignments are placed against unique surviving neighbours, and records store only key names and line digests. Schema cache names are one safe component, redirects drop `Referer` and refuse downgrades, and sources can come from a file or stdin. Redaction covers free text and nested JSON. Installers and upgrade warn about writable ancestors and list formerly exposed client versions with a reinstall command. Launch paths fail closed and check only the selected client; full mode repair runs at upgrade and activation. Record recovery keeps its journal until the whole record is published, directories are synced once per write phase, and removal recovery has its own guidance. Docker gates passed; both timer modes met all 76 targets with realistic npm trees.

## Key Decisions

- Validation REVISE 1 (Orchestrator, approved by the user): ambiguous anchors such as repeated blank lines placed restored lines next to the wrong group; anchors had copied comment text into the switch record; populated Codex switch p95 had risen to 48 ms against the 50 ms cap. Fixed with unique-anchor matching, line digests, and one directory sync per write phase (seven syncs down to four; p95 35–38 ms).
- R6 warns and continues; R7 reports and leaves content verification to security L3 (user decisions on 2026-12-10).
- R13 rebutted and documented as a detector, not a sandbox.

## Changes

- `.env`: `internal/core/keydoc_env.go`, `keydoc.go`.
- Schema and output: `internal/core/schema.go`, `redact_url.go`, `internal/cli/schema.go`, `jsonout.go`.
- Managed executables: `internal/core/client.go`, `client_fetch.go`, `list_surface.go`, `upgrade.go`, `internal/cli/command_run.go`, `install.sh`, `install.ps1`.
- Recovery: `internal/core/switch.go`, `switch_detail.go`, `switch_safety.go`, `switch_stack.go`, `internal/cli/cli.go`, `command.go`.
- Docs: `README.md` (schema source input, `config status`, launch step and PATH check, timer guard limit).
- Performance harness: `internal/performance/main.go` (npm-shaped package trees, three new targets).
- Tests: `internal/core/review_fixes_test.go`, `internal/cli/review_fixes_linux_test.go`, and updates to existing tests.

## Notes

- Out of scope: r5 (shim and launcher paths in the fresh install record) and the reliability restart drill, for the next host pass.
- The Windows installer's ACL warning is not verified natively; the offline image has no PowerShell.
- Findings source: the round 13 second review; dispositions recorded in `.ai/plan/2026-12-09-r13-host-l2.md`.
