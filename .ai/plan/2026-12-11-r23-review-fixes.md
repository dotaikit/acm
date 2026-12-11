# Round 22 review findings and Codex launch time
Date: 2026-12-11
Status: done

## Goal

The sixth review kept every dimension at L2 on `0.1.0-pre.11` and all five reviewers held the first formal release. The user chose to fix every finding (2026-12-11), including strict handling of packages that were once writable. The author also reports a short delay when Codex starts on the Mac; Codex's own update check is already off, so find where the time goes and cut acm's share. Each fix comes with a regression test that fails on pre.11. The first formal release moves to r24.

## Acceptance Criteria

### Major findings

1. R1 terminal probe: keep the terminal queries and the restore they serve (revision, user decision 2026-12-11). They exist because `CSI ? 1049 l` is not idempotent (sent outside the alternate screen it erases one-line output such as `codex --version`), kitty flags are restored to the value observed at launch and never popped, replies must be read so they do not show up as typed text, and a silent terminal must not block (plans `2026-12-05-terminal-restore`, `2026-12-05-alt-screen-restore`, `2026-12-05-terminal-query-and-prompt`, `2026-12-10-r19-launch-query-fix`). Follow each query with a DA1 query (`CSI c`) so a terminal that does not support the mode returns at once instead of waiting the 80 ms budget; read both replies completely; keep the budget as the bound for slow terminals; keep skipping the query when input is already pending; bytes read during the window that are not part of a reply are put back with `TIOCSTI` where the OS allows it, and the report states the remaining window where it does not. PTY tests: supporting, non-supporting, and slow terminals; one-line output kept; kitty flags restored to the observed value after a client that changes them and is killed; keystrokes injected after the query reach the client or shell; launch bounded and flags restored on Linux (macOS by the author).
2. R2 launcher refresh: an upgrade interrupted after any single rename leaves every PATH shim launchable with `acm` absent from `PATH` (keep the old wrapper usable until all shims that embed it are replaced, or publish a compatible set). A recognised `.acm-*` staging file left in `npm-bin` by an earlier release is cleaned up by refresh and by `client run`; any other extra entry is still refused. Tests with two acm versions killed after each rename, and with seeded legacy debris.
3. R3 endpoint redaction and schema sources: a known API word in a credential position (for example after a key marker) is masked; loopback HTTP schema sources accept only an explicit fixture path set, reject `localhost.` and dotted opaque final segments, and dial loopback directly with no proxy. Text and JSON tests for show, diff, list, and schema output, and a counting proxy that sees zero requests.
4. R4 diff redaction: credentials inside structured values (inline TOML tables such as MCP `http_headers`, JSON objects and arrays) never appear in diff, save, or discard previews in text or JSON; a value whose structure cannot be classified is suppressed. Canary tests.
5. R5 confirmation binding: remove and discard confirm against the state read under the client lock after journal recovery; if the target becomes current or the live files change between preview and answer, nothing is changed and the command says why. `--yes` is still required where the preview would have required it. Tests with a pending switch to the target and with a live edit made during the prompt.
6. Dropped by the user (2026-12-11); keep the pre.11 edit and save publication. Was — R6 edit and save atomicity: `config edit` on the current config and `config save` (including `--to all` with a deleted field that restores a base value) journal saved and live preimages, the intended writes, and the next applied record before the first publish; a fresh process recovers to a complete old or new state and a retry converges. Fault tests: a live write error and a kill after each rename and before the record.
7. R7 activation probe: install, update, and reinstall run a bounded, client-appropriate version probe on the candidate in isolated state before changing `current`; a launcher that hangs, fails to start, or reports the wrong version leaves `current`, the pin, and the shim untouched. (The offline `client rollback` command was dropped by the user, 2026-12-11.) Tests with stand-in launchers.
8. R8 release metadata: release lookups (stable and preview) require HTTPS on the expected API origin, including after redirects; asset and checksum URLs must be HTTPS on the release download origins, including redirects. Fixture tests with HTTP and foreign HTTPS redirects: no request to the forbidden destination, no candidate execution, installed and rollback files unchanged.
9. Dropped by the user (2026-12-11); keep the pre.11 package audit (no verification receipts, no quarantine markers). Was — R9 once-writable packages: a package generation found group- or other-writable, or with a record that an earlier acm repaired its modes, is quarantined; other existing generations get their verification record on the first run of the new acm and keep working (revision, 2026-12-11) (not reused, not launched by `client run` or the standalone shim) until a fresh verified install; the error names the reinstall command and the pin is kept. Generations repaired by earlier releases are covered. Tests with a modified launcher in a formerly writable fixture tree.
10. R10 save result: `config save` reports what the chosen destination received; when it received nothing it says so, names the `--to` value that holds the pending changes, and exits 0 without claiming a save. Tests for base-only and config-only edits against both destinations.
11. R11 upgrade confirmation: interactive `upgrade -j` / `--json` prints the same version record on stderr as text mode before asking; stdout stays one JSON document. Tests capture stderr at the first read, including a native reinstall and a decline.
12. R12 JSON failures: every command that accepts `--json` writes one JSON document on failure (for example `config show <client> <missing> -j`); an already-current upgrade with a shim refresh failure reports the shim failure and error, and a post-install shim failure includes `error`. Tests on both upgrade branches and missing configs with both spellings.
13. R13 rollback: the README rollback works with a broken live binary, a `~` selector, and a pre.1–pre.6 candidate, and takes the shared lock or stops with a clear offline choice when `flock` is absent. The README block test covers these cases.
14. R14 targets and harness: `docs/readiness.md` targets match the accepted behaviour (first feedback of a stalled release check within the 10 s lookup bound, 45 s download idle limit); the harness prints the threshold that decided each verdict (the Gemini row shows its 50 ms fixture cap) and labels single-sample rows as single samples.

### Minor findings

15. Node engine ranges follow npm semantics, including `~>`; table widths use maintained East Asian Width data (U+2705 is wide); discard previews and the standalone shim escape control characters in paths; duplicate checksum records and oversized or trailing release metadata are refused; `docs/cli.md` documents the exit status of mixed client update batches; the README same-config section mentions the credential mode repair; symlinked credential files get the same mode rule or a named warning; `client migrate` refreshes shims only after the answer, or the cancel message says what ran; `client install -h` explains public version lookup versus npm's download registry and the exact-version remedy; README examples use the current labels and JSON field names; the quick start shows `--endpoint-stdin`; the npm lookup failure names the exact-version workaround.
16. Host findings: a network failure names the host and says TLS or proxy when that is the cause (for example a reset from the configured proxy); `config diff` section headings use sentence case; stderr notices follow one style (`docs/cli.md` states it) for backups, hints, and next steps.

16a. Client install and update progress (author, 2026-12-11): `acm client update` and `client install` print step lines on stderr while they work, in the same style as `acm upgrade` — `Checking latest versions`, then per client `Installing <client> <version>` (on a terminal the line redraws with elapsed seconds; off a terminal one line per step), with `Verifying` and `Activating` when those steps run. The stdout result is one table with every client, `updated` rows included (no separate outcome lines above a partial table). Text and `-j` tests; JSON unchanged except that stderr carries the steps.

16b. `config list` text output (author, 2026-12-11): the round 21 flat table (client repeated on every row, mostly empty Status and Description columns, no colour) is a regression. Restore the pre.10 layout from `formatConfigList` at `dd84f10:internal/cli/cli.go`: each client as a coloured heading (with the edit marks or the state word only when the `->` line cannot show it), its configs indented under it, `->` and the highlight on the current one, other names dimmed, a blank line between clients; add the description after the name, dimmed, only when set. Width-aware alignment and control-character replacement still apply; `-j` unchanged. Update the output contract test, README, and `docs/cli.md` (grouped lists are allowed where a table would repeat the group). Check `client list`, `config status`, and `config backups` for the same regression against their pre.10 text and report any difference.

### Codex launch time

17. Measure the launch chain (shim, `acm client run`, the package's Node launcher, the native binary) with `--version` in the performance harness and from the author's Mac. The package's Node launcher stays in the chain (user decision, 2026-12-11); reduce only acm's own share (shim and `client run` work before exec, such as the terminal probe, shim refresh, and tree checks) and report the before and after numbers per step.

### Gates and scope

18. Gates in an image rebuilt with `--pull=false --network=none`: default suite, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, five cross-builds, and solo performance runs in default and `--binary` modes.
19. No host changes, no real clients, no network, no git operations. The Worker does not edit `docs/readiness.md` beyond criterion 14, `AGENTS.md`, or `.ai/plan/`. No personal data in code, tests, or docs. No new dependencies unless the user approves one (for example width data).

## Summary

Sixth-review findings are fixed with regression tests, except R6 and R9 and the offline `client rollback` command, which the user dropped. Terminal queries are kept: each is followed by DA1, so a terminal without the mode answers at once (DA1-only launch 203.5 → 48.0 ms on the Linux PTY fixture; answering terminals unchanged). Unread bytes are replayed with `TIOCSTI` where allowed. The query write now completes a short write within the 80 ms budget. Shims publish versioned wrappers so an interrupted refresh stays launchable. Redaction covers credential positions and structured values. Remove and discard confirm against state read under the lock. Candidates get a bounded version probe before activation, and release URLs are pinned to HTTPS origins. Other changes: save results tell the truth, `-j` failures are JSON, upgrade JSON shows its record on stderr, and the README rollback is hardened. The harness prints thresholds. `client install`/`update` print progress on stderr and show one table. `config list` is grouped again as in pre.10. CLI tests no longer read the host's `~/.acm` or run a host acm through the shims. Docker suite, race, vet, gofmt, and five cross-builds pass. `--binary` passed 77/77; default runs pass 92/93 with p95 tails under host load 15–18.

## Key Decisions

- R1 (revised by the user): keep the kitty flags and DECRQM queries and add DA1 rather than removing them; `CSI ? 1049 l` is not idempotent, and the restore depends on the replies.
- R6 and R9 and `client rollback` were dropped by the user (2026-12-11): pre.11 edit/save publication and the pre.11 package audit (repair modes and warn) stay.
- Criterion 17: the package's Node launcher stays in the chain (user decision); only acm's own share was measured and reduced.
- `client list`, `config status`, and `config backups` keep the round 21 headed tables; only `config list` was a regression from a grouped layout.
- The cli test package sets HOME to a temporary directory when HOME is the account's real home; helper subprocesses get their own temporary HOME and keep it.

## Changes

- Docs: `README.md`, `docs/cli.md`, criterion 14 rows in `docs/readiness.md`.
- Output: `internal/cliout/output.go`, new `internal/cliout/east_asian_width.go` and `deploy/generate-width.pl`; `internal/cli/{cli,command,command_run,diag,jsonout,schema,switch}.go`, new `internal/cli/client_progress.go`.
- Core: `internal/core/{client,client_node,keydoc,redact_url,schema,switch,switch_review,switch_safety,switch_stack,terminal,terminal_unix,terminal_linux,terminal_darwin,terminal_other_unix,upgrade}.go`, new `terminal_query_unix.go` and `client_probe.go`.
- Harness: `internal/performance/{main,shim_linux,upgrade}.go`, new `launch_linux.go`.
- Tests: new `r23_*` tests, `internal/cli/main_test.go`, harness render and launch tests, and updates to existing tests.

## Notes


- Out of scope: the formal distribution gate (GitHub Latest, package jobs, native installers, independent walkthrough) is the r24 release round.
- Criterion 17 macOS timing stays with the author. The cause of the reported Codex start delay on iTerm2 is still unknown; iTerm2 answers both queries, so the probes are not it.
- Rebutted or deferred: none beyond the user's drops above. Reviewer detail: the five round 22 review outputs and the triage in `.ai/tmp/`.
