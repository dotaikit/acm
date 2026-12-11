# Copy marlo's upgrade output and record labels
Date: 2026-12-11
Status: done

## Goal

On `0.1.0-pre.10` the upgrade confirmation was one long sentence, the download reported raw byte counts every five seconds, and record labels were lowercase. The user asked for marlo's output to be copied rather than reinvented (2026-12-11): marlo's `cmd/marlo/upgrade_confirm.go`, `cmd/marlo/upgrade_progress.go`, `internal/update/update.go`, `internal/update/github.go`, and its sentence-case record labels.

## Acceptance Criteria

1. Confirmation questions are one short line; the facts they rest on are printed before them as an aligned record (upgrade, migrate, remove current config). `docs/cli.md` states the rule and a contract assertion checks it.
2. `acm upgrade` prints marlo's step labels (`Checking version`, `Downloading`, `Verifying checksum`, `Installing`) and marlo's download line `Downloading: X / Y MB (P%) · R MB/s · ETA Ns`, redrawn in place on a terminal at most every 250 ms and once per 10 percent or 5 seconds otherwise, with `· waiting for data` after 10 seconds without data. The download stops after 45 seconds without data, checked once a second.
3. The upgrade confirmation and `--check` text follow marlo: `Current version`, `New version` (with `(pre-release)` or `(native build)`), `Upgrade now? [y/N]`, and `Already up to date.`; JSON is unchanged.
4. Every record label and interactive field prompt is sentence case.
5. Docker suite, race, vet, gofmt, five cross-builds, and the solo performance run pass.

## Summary

Confirmation questions are short, with their facts in a record above. `acm upgrade` copies marlo's step labels, in-place download line with size, percent, rate, and ETA, the waiting marker, and the 45-second idle limit with a once-a-second monitor; the total size comes from the release asset. The confirmation and `--check` text copy marlo's Current and New version rows, `Upgrade now?`, and `Already up to date.`. `cliout.Record` puts labels in sentence case, and field prompts match. Docker suite, race, vet, gofmt, five cross-builds, and the performance run (77 of 77) passed.

## Key Decisions

- Copied marlo instead of designing new output (user decision).
- Additions beyond marlo: a terminal download line is closed before an error, late download reports after the download are dropped, and package-manager hints go through the asynchronous stderr writer to avoid a data race.
- `upgrade --check` no longer prints a pending-query notice, as in marlo. The performance harness allows 60 seconds per command for the 45-second idle cases.

## Changes

- Output: `internal/cliout/output.go`, `internal/cli/{cli,command_run,switch}.go`.
- Upgrade: `internal/core/upgrade.go`.
- Harness: `internal/performance/{process_linux,upgrade}.go`.
- Docs: `README.md`, `docs/cli.md`.
- Tests: updated CLI, core, and contract tests.
