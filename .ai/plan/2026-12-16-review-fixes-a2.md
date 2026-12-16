# Review fixes A2 — identity, migrate, JSON paths, TOML arrays, numbers, shape changes
Date: 2026-12-16
Status: done

## Summary

Fixed review findings 4, 5, 7, 9, 10, and 11: conflicting credential identities stay pending review; migrate refuses while the current config directory is missing; JSON paths are stored as unambiguous segments; TOML arrays of tables are filtered (Codex) and tracked (Grok); JSON edits keep untouched number text; conflicting JSON shapes are refused before writing. Worker implementation, Orchestrator rerun of gates and CLI reproductions.

---

## Goal

Fix findings 4, 5, 7, 9, 10, and 11 of the full-product review (`.ai/tmp/eval-full-review.md`, reproductions there). All are pre-existing bugs that overwrite credentials, drop base values, or edit the wrong field.

## Acceptance Criteria

1. (#4) A refreshed credential file is taken into the saved config only when no stable identifier conflicts: if both copies carry a user ID (or equivalent) and they differ, it is not a refresh; it stays an unsaved edit for review. Tests: Grok `auth.json` with same `account_id` and different `user_id`; Gemini `oauth_creds.json` with different user IDs and the same email.
2. (#5) `client migrate` refuses, with nothing changed, while a client has an applied record whose current config directory is missing; the message says how to restore the directory or switch away. The state is rechecked under the lock. Test: the report's Claude sequence keeps `base-value` in `stack.json`.
3. (#7) JSON field paths are stored and applied as unambiguous segments, so a key containing a dot (for example `work.plugin@market`) is diffed, discarded, and saved as that literal key. Legacy records stay readable; when a legacy dotted path is ambiguous, acm refuses rather than guessing. Test asserts the JSON tree after discard.
4. (#9) TOML arrays of tables (`[[...]]`) are handled: Codex import drops them unless the key is on the account allowlist, and Grok tracks and overlays them; if a shape cannot be edited safely, acm refuses with a diagnostic before saving or applying. Tests use `[[hooks.run]]` and `[[mcp_servers]]`.
5. (#10) `config edit` and save never change JSON values they do not edit: integers above 2^53 and other numbers keep their exact text in saved and live files. Test with `9007199254740993` on Gemini and Claude.
6. (#11) A JSON overlay whose path crosses a value of a different shape (scalar vs object, including null and empty objects) either records and restores the displaced value on removal, or refuses with the path named before writing. Tests: the report's Gemini `model` scalar and Claude `model` object cases; removal restores the original file content.
7. No behavior change outside these paths; existing tests keep passing. README is updated only where behavior it describes changes.
8. Gates: Docker suite `--network=none`, `go test -race ./...`, `go vet` (linux, windows, darwin), gofmt, host `go test ./...` with a short temporary HOME.

## Notes

- Owner constraints: minimal changes; prefer refusing an unsupported shape over building new machinery.
- Next round: B/C (findings 12–19).

## Key Decisions

- #4: a refresh is accepted only when no stable identifier (user ID, token subject) conflicts; otherwise the file is an unsaved edit.
- #5: migrate checks every client's record before status can refresh credentials, rechecks under the client locks, and holds them through publication.
- #7: JSON paths quote special member names; the applied record marks the new path format (`jsonPaths`); ambiguous legacy paths are refused.
- #9: Grok tracks each array of tables as one field; Codex filters arrays by the account allowlist; incompatible shapes are refused.
- #10: JSON edits change only the requested members in place.
- #11: refusal option chosen — a JSON shape conflict is named by path and nothing is written.

## Changes

- `internal/core`: `keydoc.go`, `keydoc_json.go`, `keydoc_toml.go`, `toml_semantic.go`, `patch.go`, `switch.go`, `switch_detail.go`, `switch_edit.go`, `switch_migrate.go`, `switch_safety.go`, `switch_stack.go`.
- Tests: `internal/core/switch_overlay_safety_test.go`.
- `README.md`: migration, array tracking, JSON paths and shapes, credential identity.
- Gates: Docker `--network=none`, race, vet (linux, windows, darwin), gofmt, host `go test ./...` with a temporary HOME; CLI reproductions of 4, 7, 10, 11 no longer reproduce.
