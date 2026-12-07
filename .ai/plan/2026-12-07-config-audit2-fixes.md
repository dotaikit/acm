# Config audit2 fixes
Date: 2026-12-07
Status: done

## Goal

Fix the 5 Blocking items and the Notes that lose data, hang, or mislead from the fourth reliability review (`.ai/tmp/report-config-audit2.md`, Verdict FAIL), so config switching can ship as pre.7. The switch model stays: base is the client directory, and a config overlays only the account fields it has set.

For each problem, write a failing test from the command sequence in the review report, then fix it. If it cannot be reproduced, say so in the report and do not force a change.

## Acceptance Criteria

### Blocking

- [x] B1 `openai_base_url`: add it to the Codex account-field allowlist. Check every key acm itself writes into `config.toml` (`new_profile.go`, `env_detect.go`, create `--endpoint` / `--model`, and so on). All of them are on the allowlist, and the report lists the check. Import from live files that have `openai_base_url` saves the endpoint. Switching to a config that does not set an endpoint (such as an official login) does not leave the endpoint in the live files. The review report's relay/chat reproduction is a test.
- [x] B2 delete the current config after upgrade: when `switch rm` deletes the current config, it does not delete live account files and fields, including fields recorded at adoption as "originally absent". `auth.json`, the model, and the rest stay as they are, matching pre.6. After the delete, the client is in "base modified" or an equivalent visible state, and nothing is dropped quietly. rm of the current config outside adoption keeps its existing behavior (fields written back to base). The README upgrade section says this clearly.
- [x] B3 delete log: create, import, add, and every other entry that writes `~/.acm/configs/<client>` or applied state first finishes that client's switch or delete log (through `stackEnter`, or the same flow as the other entries). Before replaying a delete log, check: the staging directory `.remove-<name>` does not exist, and a same-named config that is not the one the log recorded (for example one created later) is not deleted. Only the log is voided. The review report's two reproductions (`file exists` hang; a newly created same-named config deleted by `acm list`) are tests.
- [x] B4 TOML shape conflict: when merging by key, if the target key is an inline table, a scalar, or an array in the live file and the write is a `[table]` (or the reverse), do not write a duplicate definition. Either rewrite the inline table as a standard table, or refuse and say why. Pick one, and write it in the report. The written `config.toml` must parse with a TOML parser (the test uses an independent parse check, not only keydoc's own parser). The review report's `model_providers = { relay = {...} }` reproduction is a test. When Grok is tracked as a whole file, the write is still legal TOML.
- [x] B5 deleting a table and comments: when deleting a table that has become empty, delete only what acm itself added (the header, the keys, and blank separator lines acm added). Do not delete comments that belong to the previous section, including comments at the end of the file and commented-out config blocks. The review report's reproduction (`[projects."/data/x"]` followed by two comment lines) is byte-for-byte identical after switching away and back. The round 3 B1 case is still byte-for-byte identical.

### Notes

- [x] Temporary files: `writeFileAtomic` deletes its temporary file when the write fails. Each entry to `stackEnter` (after the lock is held) cleans leftover `.acm-*` temporary files in that client directory and in `~/.acm/applied/<client>/` (only files under acm's own naming). Temporary-file permissions are no wider than the target file.
- [x] `acm list` stays up: when one client cannot take the lock, has a bad log, or fails to read, only that client's line shows the problem and the way out. Other clients and profiles still print, and the exit code is 0.
- [x] pre.6 `[profiles.*]`: once `profiles` no longer follows the config, `codexPatchIncompatible` no longer refuses a switch because of profiles in an old config. An old config can be switched in.
- [x] `field add` of a field that has no effect: a field excluded as framework (such as Claude `permissions.allow`) is refused on add, with the reason. A field that is not yet in the live files or the saved copy prompts "not present now; once an object appears, only the leaf can be tracked", or the prompt appears when the object appears. Pick one.
- [x] README corrections: Grok `config.toml` is in fact tracked as a whole file; non-account keys such as `mcp_servers` are restored on "do not save" or restore (say so as it is); every write command finishes the log first; behavior of deleting the current config after upgrade; how inline tables are handled.

### Common

- [x] Each item has a matching test, in an existing test file under `internal/core/` or `internal/cli/`. A kill scenario that is hard to write as a unit test at least has, in the report, a reproduction script actually run in Docker and its result.
- [x] `go test ./...` passes in Docker (`Dockerfile.test`, `--network=none`), and `go vet ./...` is clean.
- [x] Run the review report's 5 Blocking reproductions end to end in Docker or a temporary HOME. All of them pass. Fixes already confirmed in round 4 (round 3 B1–B5, and the cancel exit code) do not regress.
- [x] Do not replace the installed acm binary, do not change the host `~/.acm` or client directories, do not push, and do not write to git. Do not call real clients such as codex, claude, gemini, or grok. Do not run apt-get in the container.

## Out of scope

- Do not change the switch model, do not implement `acm ui`, and do not add a third-party dependency.
- Symlinks (`auth.json` / `config.toml` links created by `acm use` being replaced with regular files).
- Swallowing unsaved edits from before the upgrade at adoption time.
- Leftover `model_provider` / `[model_providers.proxy]` values from pre.6.
- Changing Grok `config.toml` to per-key tracking (only illegal TOML is fixed; the README says what the code does).
- Still out of scope: a deleted key put back at the end of the table on TOML restore, no blank line before an appended new key, a new top-level key inserted before the first table header, extra blank lines, `.mode` not cleared after rm of the current Codex config, settle recording the old name when configs have the same content, no timeout when stdin is a pipe that stays open, diff wording after `codex logout`, and the `acm list` hint when the current config directory was deleted.

## Summary

The fourth review's 5 Blocking items and the Notes in this plan were reproduced with tests, then fixed. The Codex allowlist adds `openai_base_url`, and a config that does not set an endpoint clears it on switch-in. Deleting a config adopted from pre.6 keeps the live account. create, import, and add finish the log first, and replaying a delete log does not touch a same-named config created later. An inline table faced with `[table]` is expanded into a standard table, the side that conflicts yields to the value being written this time, and the written TOML parses. Deleting an empty table does not take comments at the end of the previous section. Leftover temporary files are cleaned, `acm list` isolates errors per client, pre.6 `[profiles.*]` no longer refuses a switch, `field add` refuses framework fields and prompts for a missing field, and the README matches. `go test ./...` passes in Docker with the network off. The B1, B2, B4, and B5 reproductions were rerun with the old and new binaries in a temporary HOME. B3 was reproduced from two hand-built leftover log states. All of them passed.

## Key Decisions

- `openai_base_url` is the only account field that is cleared from the live files when the target config has not set it, so an official login does not keep a relay endpoint. The original value is recorded in covered and written back when that config is deleted.
- `sqlite_home` is not an account field: it is Codex's local data directory, and switching it with the config would replace local data. It stays in the live files.
- A record adopted from pre.6 is marked `adopted`. Deleting such a current config does not write "originally absent" back to the live files. After the delete it is marked `detached` and shown as "base modified".
- The delete log carries a hash of the config directory. On replay, a directory that does not match only voids the log and does not delete the directory.
- A TOML shape conflict is rewritten rather than refused: an inline table expands into a standard table, and a table-versus-scalar conflict keeps the side being written this time.
- Deleting an empty table takes only the comment block separated from the previous section by a blank line.
- `field add` of a missing field adds it and prompts immediately. A framework field is refused.

## Changes

- `internal/core/switch_stack.go`: allowlist adds `openai_base_url`, the clear logic, `adopted` / `detached`, the delete-log hash and replay check, and temporary-file cleanup.
- `internal/core/keydoc_toml.go`: inline-table expansion, shape-conflict handling, and which comments belong where when a table is deleted.
- `internal/core/switch.go`, `switch_create.go`: create, import, and add go through `stackEnter`. `SwitchOverview` isolates errors per client.
- `internal/core/switch_safety.go`: temporary files get their permissions first.
- `internal/core/patch.go`: `codexPatchIncompatible` no longer refuses because of profiles.
- `internal/cli/cli.go`, `internal/cli/switch.go`: one client failing does not stop `acm list`. `field add` prompts.
- `README.md`: the behavior above is documented.
- Tests: `internal/core/switch_stack_test.go`, `switch_safety_test.go`, `keydoc_toml_test.go` (new, including an independent TOML shape check), `internal/cli/switch_test.go`.

## Notes

- A 200-run kill stress of B3 never landed in the delete-log window. The unit test and the hand-built states are the confirmation.
- `independentTOML` checks only duplicate definitions and shape conflicts. It is not a full TOML parser. Acceptance also parsed with Python `tomllib`.
- Switching back to a base that contains an inline table drops one blank line. Parsing is unaffected.
- If the process is killed while deleting the current config, the next run shows "current config is not determined" and needs one more switch.
- `codexPatchIncompatible` now always returns empty, and is left for a later deletion.
