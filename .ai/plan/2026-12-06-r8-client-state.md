# Round 8 client state in diff
Date: 2026-12-06
Status: done

## Goal

`acm switch diff codex` listed 34 lines under "changes not included in this config". Most of them are state Codex maintains itself (`projects.*.trust_level`, `tui.*`, `notice.*`) and are unrelated to the account. Drop those keys from the line-by-line list and replace them with one summary line. They also cannot be "included in this config".

## Acceptance Criteria

- Each client has a prefix table of "state the client maintains itself". Codex: `projects.`, `tui.`, `notice.`. Add a prefix for another client only when code or a test fixture confirms it. Do not guess.
- `untrackedAccountChanges` (`internal/core/switch_review.go`) skips these keys. They do not enter the line-by-line list or the "include" choice of `acm switch apply`. `SaveSwitch(untracked=true)` does not write them into the saved config.
- At the end of "changes not included in this config", when the skipped key count is greater than 0, add one line: `Another N <Client> state entries are maintained by the client (project trust, UI notices, and similar) and stay put across a switch`. Client uses the existing display name (for example Codex). The wording is generated from the prefixes that actually matched. Do not name a category that is not present. When the only untracked changes are self-maintained state, do not print "(none)". Print only this line.
- Switch, apply, and restore do not rewrite these keys in the live files (check how the existing three-way merge treats keys the config does not own; if restore would clear them, keep them, and say so in the report).
- Byte-for-byte tests: diff output (including the summary line), apply choices (no "include" choice when only self-maintained state remains), and these keys left unchanged in the live file after a switch.
- In the container, `gofmt -l`, `go vet ./...`, `go test ./...`, and `go test -race ./...` pass.

## Key Decisions

- Self-maintained state is not shown line by line, and there is no `--all` flag for it. It is not account config, so listing it is noise. To inspect it, read the client's own config file.

## Summary

State Codex maintains itself (project trust, UI notices) no longer appears line by line under "changes not included in this config". It is one summary line, and it cannot be included in the account config. When that is the only such state, `acm list` no longer marks the account modified, and apply no longer offers an "include" choice. Switch and restore leave these keys unchanged. In the container, gofmt, vet, `go test ./...`, and `go test -race ./...` passed.

## Changes

- `internal/core/switch_review.go`: skip untracked changes that match the client's self-maintained prefixes (Codex: `projects`, `tui`, `notice`) and emit a summary line.
- `internal/core/keydoc.go`: print the summary at the end of the "not included" section, and do not print "(none)" when the summary is the only content.
- Tests: byte-for-byte comparison of diff and apply output, and the live file kept byte for byte after switch and restore.
