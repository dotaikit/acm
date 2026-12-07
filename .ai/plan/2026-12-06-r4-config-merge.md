# Round 4 config merge
Date: 2026-12-06
Status: done

## Goal

Implement the designed config snapshot and three-way merge. Live edits are visible, and they can be saved or restored in one step. A switch merges by key, and stops when both sides changed a key. Do not replace the installed `acm` binary.

The full design is `.ai/plan/2026-12-06-record-live-edits.md`. That design is the scope. Do not invent a second set of rules.

## Acceptance Criteria

- [x] After a successful switch or save, the baseline is written under `~/.acm/applied/<client>/`. If the saved config is edited later, the baseline remains the content that was written to the live files.
- [x] The comparison unit is a key or a table in a file. Codex: `config.toml`, `auth.json`. Claude: `settings.json`. Gemini: `settings.json`, `.env`, `oauth_creds.json`. Grok: `config.toml`, `auth.json`.
- [x] A switch does not change a key that is absent from the snapshot. When the snapshot has no `settings.json`, `.env`, or `config.toml` at all, the live file is kept. Only Gemini `oauth_creds.json` and Grok `auth.json` are deleted from the live directory when the snapshot has no such file. Initial import and create still do not take in the framework keys listed in the design. A key saved later is owned by that config.
- [x] `acm list` prints the change count when the account is modified. A small number of changes is listed directly. Keys and tokens are written only as "replaced", and their contents are not printed. An untracked key does not by itself mark the state modified.
- [x] `acm switch diff [client] [name]` does not accept a field argument. The output has two sections: changes in this config, and changes not included. When there is no previously selected config, do not guess a comparison target.
- [x] Running `acm switch <client>` in a terminal, when the current config is modified or has untracked changes, offers three leading choices: view the changes, save the live changes, and restore the saved config.
- [x] `acm switch apply [client] [name]` prints both diff sections first. Confirmation accepts by group: one group for tracked changes, one group for untracked changes. Accepting an untracked key puts that key into the snapshot. Leaving it unaccepted keeps it on the live files.
- [x] Restore changes only keys owned by this snapshot. It first shows the live changes that would be discarded, and writes only after confirmation.
- [x] Switching again to the current config while it is modified does not silently overwrite the live files. It enters view, save, or restore first.
- [x] Switching from A to B: if live equals the baseline, apply B; if B equals the baseline, keep live; if live already equals B, write nothing; if both differ from the baseline and from each other, the whole switch writes nothing to the live files.
- [x] A conflict shows both values by group. The choices are keep all live values, take the new config entirely, or choose by group. The user is not required to type field names.
- [x] A live key that is in neither B's snapshot nor A's baseline stays unchanged.
- [x] A non-terminal reads confirmation from stdin. Do not add field flags such as `--model`.
- [x] `go test ./...` inside `docker run --rm --network=none acm-switch-test` exits 0. Failure output does not print keys or a whole config.
- [x] Do not replace the installed acm binary. Do not change `~/.acm`, the shell, the rollback directory, or live client config. The Docker build does not write its cache into the host home.

## Not in scope

- Do not create a git repository inside a live client directory.
- Do not implement `acm ui`.
- Do not push, and do not replace the installed binary.

## Summary

Saved config and live files are three-way merged by key: snapshot, baseline `~/.acm/applied/<client>/`, and live. On conflict the whole switch writes nothing to the live files. The choices are keep all, take all, or pick by number. `acm list` prints the changes. `acm switch diff`, `apply`, and `restore` do not accept a field argument. `go test ./...` passed in the container. The installed `acm` binary was not replaced.

## Key Decisions

- Accepted: do not create a git repository in the live client directory. The three copies live under `~/.acm`. Design: `.ai/plan/2026-12-06-record-live-edits.md`.
- Accepted: a config owns the keys that appear in its snapshot. Initial import does not take framework keys. A key saved later belongs to that config.
- Accepted: when the snapshot has no whole file, only Gemini `oauth_creds.json` and Grok `auth.json` are deleted from the live directory, and only after a backup.

## Changes

- Added key comparison, baseline records, three-way switch, conflict selection, diff/apply/restore, the `acm list` change summary, and the matching container tests.
