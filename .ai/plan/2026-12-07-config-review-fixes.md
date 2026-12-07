# Config review fixes
Date: 2026-12-07
Status: done

## Goal

Fix the data loss, file corruption, and invariant problems confirmed by the second config-management review (`.ai/tmp/report-config-review.md`, Verdict FAIL). The switch model stays: base is the client directory, a config overlays only the fields it has set, and state is in `~/.acm/applied/<client>/stack.json`.

For each problem, write a failing test that reproduces it first (the review report has command sequences, and `/tmp/acmrev/` has reproduction scripts to consult), then fix it. If it cannot be reproduced, say so in the report and do not force a change.

## Acceptance Criteria

### Blocking

- [x] B1 credential refresh: a whole-file tracked auth file (Codex and Grok `auth.json`, Gemini `oauth_creds.json`) that the client refreshes for the same identity is not an unsaved edit, and is not written back to the old value by "do not save" or restore. The refreshed content is written back to the current config's saved copy and seen is updated before unsaved edits are checked. A different identity (a different account) is still an unsaved edit. `acm list` no longer stays on "modified" because a token was refreshed.
- [x] B2 unfinished switch log: diff, apply, restore, edit, field, list, and other entries that read seen settle an unfinished switch log first. If it cannot be settled, refuse to run and give an actionable hint. Never save the next config's values into the current config.
- [x] B3 JSON fidelity: when rewriting a JSON file, untouched values are kept byte for byte (large integers do not lose precision, key order stays, and `&`, `<`, and `>` are not escaped). A changed key is replaced in place. A new key is appended at the end of its object. The README sentence "other keys, comments, and order ... are kept" holds for JSON.
- [x] B4 remove a covered custom field: if the current config overlays this field, `field rm` first writes the covered original value back to the directory (through the log and snapshot), then clears the record. After that, switching away or switching to a config that does not set it leaves the base original value in the directory. A field with unsaved edits is still refused.

### Notes that would cause data problems

- [x] A way out after a crash: when the switch log does not match the live files, switch and rm errors give the same actionable way out (for example run `acm switch restore <client>`, or a clear restore command), and no longer point at each other. Restore being able to get out of the stuck state is an intentional design with a test, not an accident.
- [x] Restore and "do not save" back up to `backups/switch` before overwriting live files, the same as switch and rm.
- [x] `field add` refuses a field that overlaps a tracked field (including the built-in list, such as `env` and `env.ANTHROPIC_*`), and refuses a file that is not in that client's file list.
- [x] `switch edit` conflict, choosing "keep live": the saved-copy directory (including the description in `meta.json` and `patch.json`) returns fully to its pre-edit state. Choosing "take the new value" in `ApplySwitchEditAdopt` writes the description too.
- [x] The Grok run lock (`auth.json.lock`) is checked on every command that writes `~/.grok`: edit of the current config, apply, restore, rm of the current config, and field rm write-back.
- [x] After a crash, rm of the config that was about to be switched to: refuse, and say to finish or restore the switch first. Settle does not point stack.json at a config that no longer exists.
- [x] The current config directory was deleted by hand: switch still checks unsaved edits in the directory. The case of overwriting with no prompt no longer happens.

### Common

- [x] Each item has a matching test, in an existing test file under `internal/core/` or `internal/cli/`.
- [x] The README `acm switch` section matches the fixed behavior (adjust the README changes already in the workspace).
- [x] `go test ./...` passes in Docker (`Dockerfile.test`).
- [x] Do not replace the installed acm binary, do not change the host `~/.acm` or client directories, and do not push.

## Out of scope

- Do not change the switch model, and do not implement `acm ui`.
- Small items in the review Notes are left for later: empty table headers left behind by switching TOML back and forth, a commented Gemini `settings.json` being refused, `.mode` not cleared after rm of the current Codex config, settle recording the old name when configs have the same content, save and edit not writing a log, and a newly added live account field always counting as base (explain that only in the README; do not change the behavior).

## Summary

The second review's 4 Blocking items and 7 Notes that would cause data problems were reproduced with tests, then fixed. A single entry point, `stackEnter`, was added: every command that reads seen first handles an unfinished switch log, then accepts a credential refresh for the same account. JSON is edited in place by bytes. After a crash there is one way out, `acm switch restore <client>`. `go test ./...` passes in Docker. A separate check ran 4393 random edits of the JSON editor in a copy of the repository, and every result was correct. The installed `acm` binary was not replaced.

## Key Decisions

- Credential refresh: a whole auth file refreshed for the same account (Codex by `sameCodexIdentity`, Grok by account fields, Gemini also comparing the id_token `sub` and `email`) is written back to the current config's saved copy and then seen is updated. It is not an unsaved edit. A different account, or a refresh that drops a key the saved copy had, is still an edit.
- Unfinished switch log: every entry tries to handle it first. If it cannot, the error is the same and says to run `acm switch restore <client>`. `acm list` does not fail as a whole; it puts the hint on that client's line. The log gains `before`, which saves file contents from before the switch, and restore uses it to return to that point. A log written by an older version has no `before`, and is written back key by key from seen.
- JSON: a new byte-level editor (`keydoc_json.go`). A changed value is replaced in place, a new key is appended at the end of its object and follows that object's indent, and deleting the last key of an object deletes parent objects up the chain. Every other byte is left alone. Written values are not HTML-escaped. Numbers are parsed with UseNumber.
- Removing a covered custom field uses a snapshot and a backup, then writes the original value back. This step does not write a log, the same as save and edit (those two do not write a log either; that is in "Out of scope").
- The built-in field list is one table, `builtinFieldPatterns`. The list itself and the `field add` overlap check both read that table, so the two sides no longer disagree.
- Restore and "do not save" back up to `~/.acm/backups/switch/<client>/<ts>/` before writing.

## Changes

- `internal/core/keydoc_json.go` (new), `keydoc.go`: edit JSON by bytes, and parse with UseNumber.
- `internal/core/switch_stack.go`: `stackEnter`, log `before`, `stackWriteChanges` (backup then write), write-back of the original value when a field is removed, handling of deleting the switch target, and the check when the current config directory was deleted.
- `internal/core/switch_safety.go`: `stackAbsorbRefresh`, `sameIDTokenSubject`, `refuseGrokRunning`.
- `internal/core/switch.go`, `switch_edit.go`, `switch_review.go`: each entry calls `stackEnter`, checks the Grok lock, and rolls an edit back (the snapshot includes `meta.json` and `patch.json`).
- `README.md`: the `acm switch` section describes the overlay model, and adds the way out after a crash, backups, credential refresh, field rules, and the Grok lock.
- Tests: `internal/core/switch_stack_test.go`, `switch_create_test.go`, `internal/cli/switch_test.go`.

## Notes

- Places that still use `json.MarshalIndent` (old-format import, `absorbClaudeExtras`, `editClaudeAccount`, and so on) write only acm's own saved copies under `~/.acm/configs`, not client files.
- On TOML restore, a deleted key is put back at the end of its table, not at its original position. That behavior was already there, and it is in "Out of scope".
- The review report's other small items are in "Out of scope".
