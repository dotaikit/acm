# Stack review fixes
Date: 2026-12-07
Status: done

## Goal

Fix confirmed data loss and overly broad edits from the config-stack review. The switch model stays: base is the client directory, a config overlays only the fields it has set, and state is the name, covered, and seen in `~/.acm/applied/<client>/stack.json`.

For each problem, write a failing test that reproduces it, then fix it. If it cannot be reproduced, say why in the report and do not force a change.

## Acceptance Criteria

### Batch 1: data loss or leftover state

- [x] Deleting the current config (`acm switch rm <client> <name>`, where name equals stack.json's name):
  - When the directory has unsaved edits (config fields or base fields that differ from seen), refuse the delete, exit 1, and say to save or restore first. The config directory, the client directory, and stack.json are all untouched.
  - When there are no unsaved edits, write covered values back to the client directory (delete a field whose covered value is a deletion mark), then delete stack.json, then delete the config directory and clear `active.json`. Writes use the existing log and snapshot mechanism. A failure in the middle does not leave a half-finished state.
  - Deleting a config that is not current keeps today's behavior and does not touch stack.json or the client directory.
- [x] When stack.json is missing, damaged, or has an empty name, `acm switch restore` errors (exit 1, saying there is no record of the last applied values) and does not modify the client directory. `loadStackState` no longer lets the caller treat "could not read" as "empty seen": save, restore, edit, and other paths that depend on seen must tell the two cases apart.
- [x] Custom field add and remove (`acm switch field <client> add|rm`):
  - On rm, clear that field's records in covered and seen. A later switch-away or restore must not write the old covered value back onto this field.
  - On add, if the current config's saved copy has this field set, or the field has unsaved meaning in the live files (for example it was tracked as a whole file), do not record the live value as seen and swallow the difference. Fill in covered under the "field is set" rule, or refuse and say why. Read the code first, confirm which kind of edit would actually be swallowed, and record in the report which handling was chosen and why.
  - On rm, if the field has unsaved edits, refuse and say to save or restore first.

### Batch 2: edits that are too broad

- [x] TOML replace by key: when writing or restoring one key of `config.toml`, other keys in the same table, comments, and order stay unchanged (existing `renderTomlDoc` behavior is defined by tests). The review's "whole table replaced" claim is reproduced with a test first.
- [x] A `config.toml` that has only comments or whitespace is not treated as the whole file being deleted: the parse result is an empty key set, but switch or restore does not delete the file, and comments stay.
- [x] Auth files (Codex and Grok `auth.json`, Gemini `oauth_creds.json`, tracked as a whole file): save must not quietly overwrite keys that are in the saved copy and absent from the live file. Either merge them back into the saved copy by key, or say clearly in `switch diff` / the save confirmation that this is a whole-file replace, and write only after confirmation. Choose one approach that matches the existing interaction, and record it in the report.

### Common

- [x] Each item has a matching test, in an existing test file under `internal/core/` or `internal/cli/`.
- [x] `go test ./...` passes in Docker (the repository's `Dockerfile.test`).
- [x] Do not replace the installed acm binary, do not change the host `~/.acm` or client directories, and do not push.

## Out of scope

- Do not change the switch model (no extra stack layers, and no git repository in the client directory).
- Do not implement `acm ui`.
- Do not implement the three-way merge design in `2026-12-06-record-live-edits.md`.

## Summary

All six problems from the review were reproduced with a failing test, then fixed. Deleting the current config, a missing applied record, and custom field add and remove no longer lose data or leave leftover state. TOML is edited by key, and comments and comment-only files are kept. A whole-file auth replace is announced before it is written. `go test ./...` passes in Docker (`Dockerfile.test`). The installed `acm` binary was not replaced.

## Key Decisions

- Deleting the current config: refuse when there are unsaved edits; otherwise write covered back, delete stack.json, and delete the config directory. The whole process is logged. Running the same delete command again after an interrupt finishes it.
- When stack.json is missing, damaged, or has no name, restore, save, editing the current config, and diff all error and exit 1, and do not touch the directory. When stack.json is valid but seen is empty, it is still treated as "applied, but no live keys are tracked".
- Removing a clean custom field leaves the live value as base and records it in a new `released` field on stack.json. It is not tracked again for the rest of this applied period, so restore does not delete it as a new key. Removing a field that has unsaved edits is refused. Adding a field is refused when the current saved copy already sets it, when it has an unsaved difference in base, or when it is a subkey of a whole-file auth file.
- TOML edits ordinary assignments by qualified key. An inline table is one value. Array-of-tables sections are kept as source text. Covered values recorded as a whole table in the old format can still be restored.
- Auth files are still tracked as a whole file. Diff and the save confirmation list files whose saved-copy keys would be dropped, and the user confirms or cancels. An automatic credential refresh has no confirmation step and skips the write-back when it would drop keys.

## Changes

- `internal/core/switch_stack.go`: reading the applied record returns an error; added the delete-current-config flow, the released field, and old-format TOML compatibility; tidied log writes.
- `internal/core/keydoc_toml.go` (new), `internal/core/keydoc.go`: moved TOML parse and write into the new file and handle them by key.
- `internal/core/switch.go`, `switch_edit.go`, `switch_review.go`, `switch_safety.go`: delete, edit, diff, and automatic refresh all use the new error handling and guards.
- `internal/cli/switch.go`: print the auth-file warning before the save confirmation.
- Tests: `internal/core/switch_stack_test.go`, `internal/cli/switch_test.go`.

## Notes

- Editing an array-of-tables by element is not supported, and neither is editing members inside an inline table.
- The installed acm binary was not replaced, and nothing was pushed.
