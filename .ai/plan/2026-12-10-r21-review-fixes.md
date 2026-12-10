# Round 20 review findings and CLI output standard
Date: 2026-12-10
Status: done

## Goal

The fifth review kept every dimension at L2 on `0.1.0-pre.9` and four of five reviewers held the first formal release for W1–W8 (scorecard: Round 20 open gaps). The user chose to fix W1–W15 in this round with one Worker and to standardise CLI output on the model of marlo (`~/work/ai/marlo/docs/cli.md`, `internal/cliout/output.go`, `internal/cli/output_contract_test.go`) before the formal release (2026-12-10). Each fix comes with a regression test that fails on pre.9.

## Acceptance Criteria

### Review findings

1. W1: Endpoints in `config show`, `config diff`, `config list`, schema output, errors, and JSON show scheme and host plus only path segments from a fixed API vocabulary (for example `v1`, `v1beta`, `v2`, `api`, `openai`, `anthropic`, `gemini`, `chat`, `completions`, `messages`, `models`, `responses`); every other segment, path parameter, query, and fragment is `[redacted]`. Loopback HTTP schema sources are refused when the path carries anything beyond the vocabulary or a file name. README states the rule. Marker tests in text and JSON for an unlabeled short opaque segment.
2. W2: Every live file that can hold a credential is published 0600 (temporary file created 0600): Grok `config.toml`, Codex `config.toml`, and the existing credential files. A switch repairs the mode of such a file even when its bytes do not change. Test with existing 0644 files for Grok and Codex, including a byte-identical case.
3. W3: When a switch, save, discard, edit, or removal creates `applied/<client>` (or any new journal ancestor), the new directory and its parent are synced before the first live write. Fault test with an injected sync failure, replayed in a fresh process.
4. W4: The terminal query write and read share one budget; a terminal whose output is stopped (flow control) or not writable in time is not queried and the client still launches within the budget. Input that is not part of the reply is not lost: either the query is skipped when input is already pending, or non-reply bytes are restored. Pty tests for stopped output and for pending typed input.
5. W5: The npm wrapper is staged outside `npm-bin` and renamed in; both launch paths require `npm-bin/npm` to be an executable regular file owned by the user and matching the generated content. A refresh killed before rename leaves every client launchable. Tests.
6. W6: Install, update, and reinstall read the package's `engines.node` and the resolved `node --version`; an unsupported or missing Node refuses activation with a message naming the required version, and the prior selection stays. The new-version path syncs the package tree before activation as active reinstall does. Tests with stub `node`.
7. W7: The README Unix rollback never fails because the live binary is unusable: the prepare step uses the live binary if it runs, otherwise the candidate if it understands the selector, otherwise warns and continues for candidates that accept `~`. A preset `candidate` is honoured. Test the block under a stand-in home with a broken live binary and with `acm.old` absent.
8. W8: On darwin, when the running binary's architecture differs from the selected asset (Rosetta amd64 on Apple Silicon), `acm upgrade` offers the same-version reinstall of the native build instead of `up-to-date`; `--check` and `--json` report it. README tells pre.8 users how to move. Test through the injectable probe.
9. W9: Gemini placement records written by pre.7 (duplicate or legacy indices) are normalised on read so restore keeps origin order. Fixture from a pre.7 record.
10. W10: `acm upgrade --json` writes one JSON object on every exit path, including the unsupported Windows self-update and a non-interactive run that needs confirmation. Tests.
11. W11–W15: status help lists `missing config` among exit-1 states; endpoint validation errors name the flag the user chose; hidden input restores echo on SIGINT and SIGTERM; the npm wrapper removes both `libexec` and `libexec/npm-bin` from the PATH it passes on; the unsafe `.env` recovery message and the npm registry note are accurate; README says whether Windows supports switching without managed installs and when to relaunch a running client. Tests where behaviour changes.

### CLI output standard (after marlo)

12. O1: `docs/cli.md` states the output rules: stdout for results, stderr for progress, warnings, questions, and errors; aligned label and value rows for records; tables for lists; a sentence-case outcome for actions and empty results; `--json` (`-j`) gives one indented JSON document with stable field names and the same redaction; special formats (completion, `__complete`, shim and `client run` pass-through, shell statements) listed; confirmation rules; and an exit status table for every command. README links to it instead of repeating it.
13. O2–O4: Lists (`client list`, `config list`, `config status`, `config backups`, and every other list) use one helper that pads columns by terminal display width (CJK and emoji line up). Records (`config show`, `upgrade`, `doctor`, and other single-record outputs) use aligned label and value rows. Action results are sentence-case outcome lines.
14. O5: Declining or cancelling a confirmation exits 0 with `Cancelled. Nothing was changed.` on stderr; README, help, and tests updated.
15. O6–O7: `-j` is accepted wherever `--json` is; completion offers it. User-supplied names, descriptions, and other free text have control characters replaced before they reach a terminal.
16. O8: One output contract test runs every command (table-driven from the command table) in text and JSON under a temporary home with stub clients, checks stream placement, the shape rules above, redaction markers, and exit codes, and fails when a new command has no case.

### Gates and scope

17. Gates in an image rebuilt from the workspace with `--pull=false --network=none`, no new image pulls: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...`, `gofmt -l internal` empty, Darwin, Windows, and Linux arm64 cross-builds, and solo performance runs in default and `--binary` modes.
18. No host changes, no real clients, no network, no git operations. The Worker does not edit `docs/readiness.md`, `AGENTS.md`, or `.ai/plan/`. No personal data in code, tests, or docs. No new dependencies.

## Summary

All fifth-review findings W1–W15 are fixed with regression tests, and CLI output follows a marlo-style standard. Endpoints show scheme, host, and only known API path words; credential-bearing Codex and Grok TOML is published 0600 even when unchanged; new journal ancestors sync before live writes; the terminal query shares one budget for write and read, skips when input is pending, and keeps typed input; the npm wrapper is staged outside `npm-bin`; installs check the package's Node engine; the README rollback survives a broken live binary; a Rosetta install at the latest version is offered the native reinstall; pre.7 placement indices are normalised; `upgrade --json` writes one object on every path. `docs/cli.md` states the output rules and exit codes; lists and records use one display-width formatter; outcomes are sentence case; cancelling exits 0; `-j` works everywhere; control characters in user text are replaced; one contract test walks the command table. Docker suite, race, vet, gofmt, five cross-builds, and both timer modes (77 of 77) passed.

## Key Decisions

- W4: the query now sets `O_NONBLOCK` with `fcntl` on the caller's descriptor for the query window and restores it, so the write cannot block; it skips the query when input is pending. A process killed inside the window can leave the descriptor nonblocking, the same exposure the temporary termios change already has (accepted at validation).
- W6 applies to package layouts with an npm manifest; legacy direct executables are not checked.
- The README states Windows switching needs an acm-managed client, which Windows does not have yet.

## Changes

- Docs: `README.md`, new `docs/cli.md`.
- Output: new `internal/cliout/output.go`; `internal/cli/{cli,command,command_run,complete,diag,jsonout,prompt,switch}.go`.
- Core: `internal/core/{redact_url,schema,keydoc,keydoc_env,switch,switch_create,switch_detail,switch_review,switch_safety,switch_stack,client,client_node,secret_unix,terminal_unix,terminal_linux,terminal_darwin,terminal_other_unix,upgrade}.go`.
- Harness: `internal/performance/{main,upgrade}.go`.
- Tests: `internal/cli/r21_output_contract_linux_test.go`, `internal/core/r21_regressions_linux_test.go`, and updates to existing tests.

## Notes

- Reviewer detail with file and line references: the five round 20 review outputs and the triage in `.ai/tmp/`.
- Rebutted or deferred: distribution gate (r22), native macOS launch (confirmed by the author), Rosetta → arm64 on a real upgrade (next pre-release on the Mac), and the audit skipped on a pre.7 → next upgrade (runs on the following `acm upgrade`; documented under W11–W15 only if wording changes).
