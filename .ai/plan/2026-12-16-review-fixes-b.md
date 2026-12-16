# Review fixes B — small fixes and doc corrections
Date: 2026-12-16
Status: done

## Goal

Fix findings 12, 13, 14, 16, 17, 19 and correct the docs for findings 6, 15, 18 of the full-product review (`.ai/tmp/eval-full-review.md`, reproductions there).

## Acceptance Criteria

1. (#12) Read commands do not create switch backups for a credential refresh that is then skipped: the eligibility checks run before the backup. Test: the report's Grok sequence with 20 `config status` calls leaves the backup count unchanged.
2. (#13) `config field add` refuses a key whose value is a TOML table (including an inline table) in the live file or any saved config, naming a leaf to use instead, like the existing JSON object refusal. Test with `custom_mode = { keep = "base", speed = 1 }`.
3. (#14) `config edit` with only `--description` runs the same journal recovery as other edits before changing `meta.json`; an unreadable journal refuses with nothing changed. Test with a broken `journal.json`.
4. (#16) `config show` (text and `--json`) shows the Codex top-level `openai_base_url` as the endpoint when no custom provider sets one, with the existing redaction. Test both formats and custom-provider precedence.
5. (#17) Without a terminal, `client run` returns 128 + signal number when the client is killed by a signal, matching the terminal path. Test next to `TestRunPlainKeepsExitCodeWithoutTerminal`.
6. (#19) `acm client shell` prints a PATH line that a POSIX shell does not expand inside the directory name (spaces, `$`, quotes). Test by evaluating the line in `sh` with such a HOME.
7. Docs only:
   - (#6) README no longer promises a backup before `config save` / `config edit` replace a saved file; it states what is backed up (switches, discards, removals, token refreshes).
   - (#15) README export section says a field registered when a config was saved and later removed is not hinted and its value is dropped on import at the destination unless registered there.
   - (#18) `docs/cli.md` states the npm guard's actual blocked exit code (1) and matches the wrapper behavior.
   - `docs/cli.md` lists `config export --json` keys (`client`, `name`, `dir`, `files`).
8. No other behavior change; existing tests keep passing.
9. Gates: Docker suite `--network=none`, `go test -race ./...`, `go vet` (linux, windows, darwin), gofmt, host `go test ./...` with a short temporary HOME.

## Notes

- Owner constraints: minimal changes.
- Out of scope, still open from the export review: symlink edge cases, `config save` removing the last Codex field, Gemini create `.env` validation, lock file on missing-config lookup.

## Summary

Fixed six review findings and corrected three doc inaccuracies; all gates passed.

## Key Decisions

- #12: refresh eligibility checks run before the switch backup; behavior for accepted refreshes is unchanged.
- #13: TOML field registration checks the parsed value type, so inline, nested, and empty tables are refused; the hint names a real leaf.
- #16: the custom provider's `base_url` takes precedence over the top-level `openai_base_url`; malformed files keep the old best-effort summary.
- #17: the non-terminal path maps a signal death to 128 + signal, matching the terminal path.
- #6, #15, #18 fixed in docs only; save/edit backup policy and npm guard codes unchanged.

## Changes

- `internal/core/switch_safety.go`: back up only accepted credential refreshes.
- `internal/core/switch_stack.go`: `objectFieldExample` detects TOML tables via the parsed tree.
- `internal/core/switch_edit.go`: description-only edits settle the journal first.
- `internal/core/switch_detail.go`: Codex endpoint falls back to top-level `openai_base_url`.
- `internal/core/terminal.go`: signalled exits return 128 + signal.
- `internal/core/client.go`: `ClientEnvLine` escapes `\`, `"`, `$`, and backtick in the home path.
- README.md, docs/cli.md: backup scope, export field note, npm guard exit codes, export JSON keys.
- Tests in `internal/cli/switch_test.go`, `side_effects_test.go`, `internal/core/switch_stack_test.go`, `terminal_linux_test.go`.
