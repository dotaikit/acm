# Config export
Date: 2026-12-16
Status: done

## Summary

Added `acm config export <client> <name> --to <dir> [--json]`; all four clients round-trip through export and `import --from`. An evaluator review (REVISE) led to Revision 1 (criteria 9–14), implemented by a Worker; every gate passed. Findings #4, #5, #7, #8, #10 stay open outside this plan.

---

## Goal

Add `acm config export <client> <name> --to <dir> [--json]`, the counterpart of `acm config import --from <dir>`. It writes a saved config's native client files into a directory, in the layout that import reads, so the config can move to another machine.

## Acceptance Criteria

1. Export writes each account file the saved config holds (Codex `auth.json`, `config.toml`; Claude `settings.json`; Gemini `settings.json`, `.env`, `oauth_creds.json`; Grok `auth.json`, `config.toml`) and nothing else (`meta.json`, `patch.json` stay behind).
2. The target is staged as a sibling directory (0700, files 0600) and published by one rename, so it is either complete or unchanged.
3. The target must be new or empty (an empty one is replaced by the staged directory). A non-empty directory, a file, or a symlink is refused with nothing changed. There is no `--force` (user decision, 2026-12-16: in-place overwrite cannot guarantee a complete directory).
4. stderr always warns that the directory holds credentials, including with `--json`.
5. `--json` prints `{client, name, dir, files}`; the shape is pinned in the contract test. Failures print `{error}`.
6. Unknown config, unknown client, and invalid names fail in the R12 shape and change nothing.
7. Tests: round trip for all four clients (export from one temp HOME, import into a fresh temp HOME, saved files byte-identical); modes; non-empty refusal; non-directory target; a failed write leaves nothing behind; JSON shape.
8. Gates: Docker suite `--network=none`, race, vet, gofmt; host `go test ./...` with a temporary HOME.

## Revision 1 · Evaluator findings (2026-12-16)

Source: `.ai/tmp/eval-config-export.md` (REVISE). Numbers refer to that report.

9. (#1) An existing empty target is never deleted first. Move it aside to a sibling name, check that what was moved is still an empty directory (otherwise move it back and fail with nothing changed), rename the staged directory into place, and only then remove the moved-aside directory. If publishing fails, move the original back so its identity and mode are unchanged. A failed removal of the moved-aside empty directory after a successful publish is not an error (user decision, 2026-12-16). Regression tests: a file swapped in at the target during staging survives; a failed final rename leaves the original empty directory with its original mode.
10. (#9) The parent of `--to` must already exist; export does not create missing parents. A missing parent fails with nothing changed. A write failure after staging begins (use the existing atomic-write hook) leaves no stage and no target.
11. (#6) `config export ... --to` followed by another flag token (for example `--to --json`) is a usage error, while `--to=--json` and `./--json` stay valid paths; JSON selection is kept on parse errors as `config diff` does. `config import ... --from ""` (present but empty) is a usage error; an omitted `--from` still imports the live files. Test both flag orders.
12. (#3) When the client has custom tracked fields, export prints on stderr the `acm config field add <client> <file> <key>` commands to run on the destination before import. README documents the prerequisite. A test checks the hint and that running those commands before import in a fresh HOME keeps the custom value.
13. (#11) `config export` completes saved config names like `config show`.
14. (#2) README states that on Windows the exported directory's access follows the parent directory's ACL (the 0700/0600 modes apply on Unix only); help text is worded to match. No ACL code.

Not in scope (owner decision pending or declined): #4, #5 (symlink edge cases), #7 (save removing the last Codex field), #8 (Gemini create validation), #10 (lock file on a missing-config lookup).

## Notes

- Export reads under the non-blocking client lock, like `config show`, and reads the saved files as stored. A token the client refreshed since the last acm command is not taken in first (user decision, 2026-12-16: a stale token is acceptable). Live unsaved edits are not exported.
- The README and help list the new command.

## Key Decisions

- No `--force`: only a new or empty target, published by one rename, so the result is never partial.
- Empty target: move aside, publish, then delete; never delete first (user decision, 2026-12-16). A failed delete of the moved-aside directory is not an error.
- No pre-export settle (`stackEnter`): export stays read-only on acm state; a stale refreshed token is accepted.
- The parser's `--to config|base|all` check now applies only to `config save`.

## Changes

- `internal/core/switch_export.go`: `SwitchExport` (staged sibling directory published by one rename; an empty target is moved aside, rechecked, replaced, then removed; on failure it is moved back, and if the name is taken again both entries are kept and the error names the recovery path). The parent of `--to` must exist. Custom tracked field names are returned for a destination hint.
- `internal/cli`: export prints `acm config field add` commands on stderr for custom fields; `--to` followed by a flag token is a usage error and `--json` is kept on parse errors; `--from ""` is a usage error; export completes saved config names.
- `internal/cli`: command entry, `runConfigExport`, `configExportJSON`, contract fixtures, `config_export_test.go`; `internal/core/switch_export_test.go`.
- `README.md`, `docs/cli.md`: the new command.
- Gates (Worker and Orchestrator rerun): Docker suite `--network=none`, host `go test ./...` and `go test -race ./...` with a temporary HOME, vet (linux, windows, darwin), gofmt. Windows and macOS runtime behavior is unverified (vet only).
