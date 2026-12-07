# Config stack
Date: 2026-12-07
Status: done

## Goal

Implement config switching as the stack already decided. Base is the client's own directory. A config overlays only the account fields it has set. In-use edits sit on top of the stack and are popped before a switch. When acm edits the current config and that conflicts with the live value, the choice is made on the spot. Do not replace the installed `acm` binary.

## Acceptance Criteria

- [x] The current config is the record in `~/.acm/applied/<client>/`. `active.json` is only a copy. Do not guess from directory contents.
- [x] A switch overlays the fields this config has set onto the client directory. Fields it has not set stay at base. Switching away first handles in-use edits, writes the covered base values back, then overlays the next config.
- [x] In-use edits are split by field: fields the config has set count as the current config, and the rest count as base. Codex `projects`, `tui`, and `notice` are not recorded as edits, and a switch does not touch them.
- [x] `acm list` marks only "current config modified" and "base modified". `acm switch diff` splits into those two sections. A secret is written only as "replaced".
- [x] On save, edits to the current config are written back to that config, and base edits stay in the directory. Restore returns the directory to the last applied values.
- [x] When `acm switch edit` changes the current config, a named field with no unsaved edit is written to both the saved copy and the directory. An unsaved edit with a different value stops and either keeps the live value or takes the new value. When the edit is not the current config, the directory is not touched.
- [x] Non-overlapping custom fields can be added or removed per client.
- [x] Writes land in the log first. A crash does not automatically overwrite the directory.
- [x] `go test ./internal/core/ ./internal/cli/` passes. The installed acm binary is not replaced.

## Summary

Switching is now a stack. Base is the client directory. A config overlays only the account fields it has set. In-use edits are popped first. Config fields can be merged into the current config, and the rest can be written to base. When acm edits the current config and that conflicts with the live value, the choice is made on the spot. `go test ./...` passes. The installed `acm` binary was not replaced.

## Out of scope

- Do not create a git repository in the client directory.
- Do not implement `acm ui`.
- Do not push, and do not replace the installed binary.
- Do not decide a merge based on whether a session is running.
