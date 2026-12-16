# Review fixes A1 — invalid saved files, Codex endpoint, import during recovery
Date: 2026-12-16
Status: done

## Summary

Fixed review findings 1, 2, 3, and 8: unreadable TOML and credential JSON are refused before any write on import, use, and recovery; a Codex config without `openai_base_url` keeps it cleared on every path, including reselect and base save; import settles a pending journal first. Worker implementation, Orchestrator rerun of gates and CLI reproductions.

---

## Goal

Fix findings 1, 2, 3, and 8 of the full-product review (`.ai/tmp/eval-full-review.md`, reproductions included there). All four are pre-existing bugs that can lose base values or credentials or apply the wrong values.

## Acceptance Criteria

1. (#1, #8) Import, `config use`, and recovery refuse a whole account file acm cannot read as its documented type, before writing anything: TOML that does not parse (Grok and Codex `config.toml`) and credential JSON that is not one JSON object (Codex `auth.json`, Gemini `oauth_creds.json`, plus the files already checked). The error names the file and says nothing was changed. A saved config that already holds such a file is refused at `use` without touching the live files. Regression tests reproduce the report's Grok sequence (base saved, then switch to the broken config, then back: base value survives) and the Codex/Gemini malformed-credential imports.
2. (#2) A Codex config that does not set `openai_base_url` keeps it cleared on every path: a repeated `config use` of the current config ("Already on ...") does not write it back and keeps it in `covered`; a base save of a new `openai_base_url` while that config is current records the new value as the covered base, so `config remove` restores the new value, not the old one. Regression tests cover both sequences from the report.
3. (#3) `config import` (live, and `--from`) finishes a pending switch journal under the client lock before reading any source bytes or custom field registrations. Regression test: a partially applied multi-file switch followed directly by a live import saves one consistent config.
4. No behavior change outside these paths; existing tests keep passing. README is updated only where it describes the changed behavior.
5. Gates: Docker suite `--network=none`, `go test -race ./...`, `go vet` (linux, windows, darwin), gofmt, host `go test ./...` with a short temporary HOME.

## Notes

- Later rounds: A2 (findings 4, 5, 7, 9, 10, 11) and B/C (12–19, docs).
- Owner constraints: minimal changes; no new mechanisms beyond what each fix needs.

## Key Decisions

- One validator (`validateAccountFile`) for whole account files: `config.toml` must parse as TOML; `auth.json`, `oauth_creds.json`, `settings.json` must be one JSON object. It runs on import, before `use` (saved and live directories), on journal replay, and on recovery.
- The Codex implicit `openai_base_url` deletion is part of the overlay (`stackOverlayFields`), so apply and reselect agree. A base save of a new URL records it as covered and then clears the live copy.
- Import calls `settleStackJournal` before reading sources; adoption and token refresh run after validation (`stackAfterRecovery`).

## Changes

- `internal/core/switch_account.go`: `validateAccountFile`, `validateAccountDir`.
- `internal/core/switch.go`: import settles the journal first and validates every file.
- `internal/core/switch_stack.go`: overlay endpoint deletion, base-save endpoint handling, journal and whole-file validation.
- Tests: `internal/core/switch_account_validation_test.go`; plain-text fixtures in existing tests converted to valid JSON/TOML.
- `README.md`: validation, endpoint handling, import ordering.
- Gates: Docker `--network=none`, race, vet (linux, windows, darwin), gofmt, host `go test ./...` with a temporary HOME; CLI reproductions of 1, 2, 8 no longer reproduce.
