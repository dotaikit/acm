# Config audit fixes
Date: 2026-12-07
Status: done

## Goal

Fix the 5 Blocking items and the Notes that would mislead a user from the third reliability review (`.ai/tmp/report-config-audit.md`, Verdict FAIL), so config switching can be handed to a real user. The switch model stays the same: the base is the client directory, and a config overwrites only the account fields it set.

For each problem, write a failing test that reproduces it (the review report has the command sequence), then fix it. If it cannot be reproduced, say so in the report and do not force a change.

## Acceptance Criteria

### Blocking

- [x] B1 empty tables: after a key delete, if a TOML table has no keys left and no subtables, delete the header too. If the comments immediately around that header belong only to it, delete those too. Switching from base to a Codex config created with `--endpoint` and back, deleting the current config, choosing "do not save", and restore leave `config.toml` byte-for-byte identical to before the switch (the README flow). The same for Grok. When a whole table added on the live file is discarded, the header does not remain.
- [x] B2 upgrade from pre.6: when `active.json` (or an old name record) exists and `stack.json` does not, before the first switch command, record the config that active.json points at: the name is that config, every account field it set is covered as "did not exist before", and seen is the live value. Switching away then deletes those fields (the same effect as pre.6's whole-file replace), and they do not remain as base residue. If the config active.json points at no longer exists, prompt and refuse. Do not guess. Both review reproductions, Codex (`model_provider`, `base_url`) and Claude (`ANTHROPIC_MODEL` and the rest), become tests.
- [x] B3 Codex identity: when deciding it is the same account, a ChatGPT login must compare the user identifier inside the id_token (`chatgpt_user_id`, otherwise `sub`, otherwise `email`). Comparing only the workspace `account_id` is not enough. Different users in the same workspace count as an account change (unsaved edits) and are not absorbed. An API-key login is still compared by key. Back up the saved copy before rewriting it to absorb a refresh.
- [x] B4 atomic writes: `stack.json`, `active.json`, the name record, and the other acm state files are written with a temp file plus rename, and fsync before rename. If the process is killed mid-write, the old content stays intact.
- [x] B5 process lock: every command that writes a client directory or acm state (switch, apply, restore, edit, rm, field, create/import/add when they write current state, and read-only entry points that absorb credentials or finish a journal) takes an exclusive file lock for that client (`~/.acm/applied/<client>/lock`, flock). If the lock is not available, wait a short time, then exit with an error and leave no partial state. A 40-way concurrent switch reproduction all ends consistent.

### Notes

- [x] Crash recovery is per file: while finishing the journal, a file that matches either the pre-switch or the post-switch content can be completed, and the remaining files are written. Only a file that matches neither is "inconsistent", and the prompt is to restore. The README matches this.
- [x] Codex account-field scope: only account-related keys in `config.toml` travel with the config (model, `model_provider`, `model_providers.*`, `model_reasoning_effort`, and other keys tied directly to the account, endpoint, or model, plus auth-related keys). `mcp_servers`, `features`, `profiles`, `hooks`, and the already excluded `approval_policy`, `sandbox_*`, `projects`, `tui`, and `notice` stay on the live file. They are not part of the config and are not overwritten by a switch. `acm switch import codex` no longer stores them in the config. An old config that already stored them ignores them on switch. The final list, and the basis for it, is in the report.
- [x] `field add` for an object field: either every leaf under the object takes effect together (tracked by that object as a prefix), or the command refuses and says only a leaf field can be added. Pick one, cover it with a test, and update the README.
- [x] Cancel returns non-zero: unsaved changes with no way to interact, the user cancels, or `apply` / `restore` / `edit` cancels on a conflict. The exit code is non-zero (use 1 everywhere, or a separate code documented in the README), and the output says the change did not take effect.
- [x] README corrections: Codex account-field scope, the `field add` rule, where `disable_response_storage` is actually written, crash recovery, upgrade behavior, and the lock.

### General

- [x] Each item has a test in an existing test file under `internal/core/` or `internal/cli/`. If a concurrency or crash test is hard to write as a unit test, the report at least includes the reproduction script actually run in Docker and its result.
- [x] `go test ./...` passes in Docker (`Dockerfile.test`).
- [x] Do not replace the installed acm binary. Do not change the host `~/.acm` or client directories. Do not push. Do not call a real client such as codex to make any network request.

## Not in scope

- Do not change the switch model, and do not implement `acm ui`.
- Still not doing: putting a deleted key back at the end of its table on TOML restore, a blank line before an appended new key, clearing `.mode` after removing the current codex config, recording the old name when settle finds a config with the same content, a timeout when stdin is a pipe that never closes, the diff wording after `codex logout`, and the `acm list` hint when the current config directory has been deleted.

## Summary

The 5 Blocking items and 5 Notes from the third reliability review were reproduced with tests, then fixed. An emptied TOML table is deleted together with its header. An upgrade from pre.6 adopts the current config from `active.json` or the name record. Codex compares the user identifier inside the id_token. Every state file is written atomically. Each client has a process lock. Crash recovery decides per file. Codex account fields are an allowlist. `field add` accepts only a leaf field. Cancel exits 1. `go test ./...` passed in Docker with the network off. An end-to-end run of 16 scenarios on the old and new versions all passed. No real client was run, and the installed `acm` binary was not replaced.

## Key Decisions

- Codex account-field allowlist: `model`, `model_*`, `review_model`, `preferred_auth_method`, `forced_login_method`, `forced_chatgpt_workspace_id`, `chatgpt_base_url`, `disable_response_storage`. The basis is keys acm itself writes, plus Codex keys that decide the model, the endpoint, or the login method. Everything else (`mcp_servers`, `features`, `profiles`, `hooks`, and the rest) stays in the directory. import and add save only allowlisted keys. Extra keys in an old config are ignored on read.
- Upgrade from pre.6: when there is no stack.json but there is a name or `active.json`, adopt it, and record the base of every overwritten field as "did not exist before". If the config recorded by the old version no longer exists, refuse, and the message offers two ways out.
- Codex identity: it is the same account only when `account_id` matches and the user identifier (taken in order from `chatgpt_user_id`, `sub`, `email`) also matches. If neither side has a user identifier, it counts as an account change. Before absorbing refreshed credentials, back up the saved copy under `~/.acm/backups/configs/`.
- Lock: one flock per client, reentrant in the same process. The lock is taken per internal call, not for the whole command. It is not held while waiting for user input, and the state is checked again after the input arrives. If the lock is unavailable, wait at most 10 seconds, then exit with an error and change nothing.
- Atomic write: write a temp file, fsync, rename, then fsync the directory. The cost is core tests going from about 1 second to about 24 seconds, and one apply going from 2 ms to 6 ms.
- `field add` refuses an object field. It does not track the whole object by prefix.
- Cancel always prints "Cancelled. Nothing was changed." and exits 1. It still returns 0 when there is nothing to restore or save.

## Changes

- `internal/core/keydoc_toml.go`: record each table's range, and delete an emptied table plus the comments attached to it.
- `internal/core/switch_stack.go`: `stackAdoptLegacy`, per-file switch journal handling, `codexAccountFields`, `refuseObjectField`.
- `internal/core/switch_safety.go`: `sameCodexIdentity` compares the user identifier, added `backupConfigFile`, and `writeFileAtomic` fsyncs.
- `internal/core/switch_lock*.go` (new): flock, plus the Windows and other-platform lock implementations.
- `internal/core/switch.go`, `switch_create.go`, `switch_detail.go`, `switch_edit.go`, `switch_migrate.go`, `switch_review.go`, `keydoc.go`: each entry point takes the lock, adopts on upgrade, and uses the Codex allowlist.
- `internal/core/alias.go`, `defaults.go`, `env_overlay.go`, `local.go`, `remove_profile.go`, `upgrade.go`: state files are written atomically.
- `internal/cli/switch.go`: one cancel message and exit code.
- `README.md`: Codex field scope, upgrade, lock, atomic write, crash recovery, `field add`, and exit codes.
- Tests: `internal/core/switch_stack_test.go`, `switch_safety_test.go`, `internal/cli/switch_test.go`.

## Notes

- The process was not actually killed at the instant of a state-file write (strace cannot be installed in the container). B4 is covered by a test hook and by the "temp file + fsync + rename" write.
- A real Codex binary was not run to check the new `config.toml`. After B1 switches back, the file matches the original byte for byte.
- The Windows lock was only confirmed to compile.
- Grok's `config.toml` is still tracked as a whole file, so its `mcp_servers` and similar keys follow the config on switch. Left for later.
- `writeBaselineFromConfig`, `planAccountMerge`, and `switchAccountNames` look unused and were left alone.
