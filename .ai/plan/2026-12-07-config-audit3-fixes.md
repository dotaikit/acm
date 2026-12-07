# Config audit3 fixes
Date: 2026-12-07
Status: done

## Goal

Fix the 3 Blocking items and the Notes from the fifth reliability review (`.ai/tmp/report-config-audit3.md`, Verdict FAIL). Direction (option C, selected by the user): bring in a mature TOML parser, and use it only to read and check. Writes stay byte edits and keep the user's formatting. A shape conflict is refused. There is no shape conversion. The aim is that any undiscovered hole in the byte editor fails closed: the worst result is a refused switch, not a silently damaged config.

The switch model stays the same: the base is the client directory, and a config overwrites only the account fields it set. For each problem, write a failing test from the review's reproduction, then fix it.

## Acceptance Criteria

### Dependency

- [x] Add `github.com/pelletier/go-toml/v2` at v2.2.2, compatible with `go 1.22`. If another library is used, explain why in the report. `go mod vendor` puts the source in `vendor/`, and `go.sum` is committed with it. `Dockerfile.test` copies both `go.sum` and `vendor/`, and can build and test with `--network=none`. The build and test in `.github/workflows/release.yml` still work (read the workflow to confirm; it does not need to be run).

### Blocking

- [x] B1 / B2, refuse every shape conflict: delete the inline-table expansion added last round (`expandInlineToml`) and the branch that deletes a conflicting table (`resolveTomlShapes`). Instead, use the parser to decide whether each key about to be written is defined on the live file in the form the writer needs. If the live value is an inline table, a dotted key, a scalar, or an array, and the writer needs a standard table (or the reverse), refuse the whole operation, write no file, and name the file, the key, the live form, and how to change it (for example, change `model_providers = {...}` into a `[model_providers.<id>]` table). switch, apply, restore, edit, and rm all run this check when they write the base back. Grok's whole-file tracking does the same. The review reproductions become tests: A (a top-level inline table followed by `approval_policy` and `sandbox_mode`), B (`mine` and `other` inside a section), and Blocking 2 (an inline write deleting `[model_providers.corp]`). The live file is unchanged byte for byte, and the error is specific.
- [x] Semantic check before write: before every TOML write, parse the text before the write and the text about to be written. Except for keys this operation explicitly writes or deletes, every other key's value and ownership (full path) must be identical. On a mismatch, do not write, report which keys would change, and leave the file as it was. A parse failure of the text about to be written is always a refusal. A parse failure of the file before the write follows the existing logic, and the report says what that logic is. This check is on every TOML write path, not only switch. The test builds a render that would change an unrelated key and confirms it is blocked.
- [x] B3 trailing comments: when acm appends a new table at the end of a file, insert a blank line first if the previous line is not blank. When deleting an emptied table, do not delete the user's comments, including a comment stuck to the end of the previous section and a comment block separated by a blank line that sits above a header acm appended (record the range acm appended, or distinguish it another way, and say which in the report). The review reproduction (`# my notes` / `# model_provider = "old"`), switched away and back, matches byte for byte. The round 4 B5 and round 3 B1 cases still match byte for byte.

### Notes

- [x] Damaged journal: when `journal.json` cannot be parsed, the message offers a way out (where the backup is, and how to move the damaged journal aside by hand and then run `acm switch restore <agent>`, or have `restore` handle a damaged journal directly; pick one). Update the README. Remove the doubled ".." at the end of the `acm list` hint.
- [x] File mode: when writing a client file back, keep the original mode. A newly created file uses 0600.
- [x] Interrupted removal: in the `recoverStackRemoval` branch that returns early, a journal entry with `KeepLive` also gets the `detached` mark. Reproduce it with a test.
- [x] README: describe Grok `config.toml` as it actually behaves (overlay: a key the target config did not set keeps the base value); refusing a shape conflict and how to change the file; the semantic check before write. The dependency does not need to be in the README.

### Tests

- [x] Add content-comparison tests: for keydoc's TOML rendering, compare the content before and after a write with the parser. Cover inline tables, dotted keys, comments, blank lines, array tables, and interleaved tables, and confirm that everything except the written keys is unchanged or that the write is refused. Include at least one test that generates a random key set and write order with a fixed seed.
- [x] Every new behavior has a test in an existing test file under `internal/core/` or `internal/cli/`.
- [x] `go test ./...` passes in Docker (`Dockerfile.test`, `--network=none`), and `go vet ./...` is clean.
- [x] Under a temporary HOME, rerun the three Blocking reproductions from the review end to end. Each becomes "refused and the file is unchanged" or "byte-for-byte identical". Fixes already confirmed last round do not regress.

### Red lines

- [x] Do not replace the installed acm binary. Do not change the host `~/.acm` or client directories. Do not push, and do not write to git. Do not invoke real clients such as codex, claude, gemini, or grok. Do not run apt-get in the container. `go get` and `go mod vendor` may run on the host, and may write only the Go module cache and the in-repo `go.mod`, `go.sum`, and `vendor/`.

## Not in scope

- Do not convert TOML shapes (inline table versus standard table). A conversion command can be added later if it is needed.
- Do not change the switch model, and do not implement `acm ui`.
- Do not rewrite a whole file with the parser. Writes stay byte edits and keep the user's formatting.
- Items listed under "Not in scope" in earlier rounds stay out of scope.

## Summary

The 3 Blocking items and the Notes from the fifth review are fixed under option C. `go-toml/v2` v2.2.2 is vendored and used only to read and check. Writes stay byte edits. Last round's shape conversion is deleted, and every shape conflict is refused. Every TOML write path compares with the parser first, and refuses if any key other than the written keys would change. Multi-key writes such as restore and apply compute every edit before writing. acm inserts a blank line before an appended table and takes that blank line away when the table is deleted, so a user's trailing comment is no longer deleted. A damaged journal has a manual way out. Writes keep the file mode. An interrupted removal sets the "base was modified" mark. Also done at acceptance: `go.sum` is complete and `go mod verify` passes; the old profile commands (`acm new` / `acm env`) use the same pre-write check and atomic write when they edit Codex `config.toml`; TOML generated by `switch create` is parsed before it is saved; Claude `settings.json` is edited in place, so the user's key order and formatting stay. `go test ./...` passed in Docker with the network off. The three blocking reproductions were rerun under a temporary HOME, and a TOML parse confirmed that unrelated keys did not change.

## Key Decisions

- Option C: the parser reads and does not write. Byte edits keep the user's formatting. The parser decides the form and checks before the write. Any undiscovered edit hole fails closed as a refused switch.
- A shape conflict (an inline table, a dotted key, a scalar, or an array mixed with a standard table) is always refused, naming the key, the live form, and how to change it. There is no shape conversion.
- Semantic check before write: paths that are not the written or deleted key, and not an ancestor or descendant of one, must keep the same value. A written key must land in the right place.
- acm always inserts a blank line before a header it appends, and takes that blank line away when the table is deleted. That blank line separates acm's content from user comments. The range is not recorded separately.
- A damaged journal only offers the manual way out (move it aside, then `acm switch restore`). `restore` does not guess the journal type.
- `go.sum` was completed through a module proxy. Verification still uses the official checksum database `sum.golang.org`.

## Changes

- `go.mod`, `go.sum`, `vendor/`: add `github.com/pelletier/go-toml/v2` v2.2.2.
- `Dockerfile.test`: copy `go.sum` and `vendor/`.
- `internal/core/toml_semantic.go` (new): shape check `tomlShapeConflicts`, pre-write checks `checkTomlRender` / `checkTomlEdit`, `tomlWriteFailure`.
- `internal/core/keydoc_toml.go`, `keydoc.go`: delete shape conversion; `renderTomlDoc` returns an error; a blank line before an appended table, and that blank line is removed with the table.
- `internal/core/switch_stack.go`, `switch.go`, `switch_review.go`, `switch_edit.go`: the checks are wired in; `stackWriteValues` writes only if every edit succeeds; the damaged-journal message; an interrupted removal sets `detached`.
- `internal/core/switch_safety.go`: `clientFileMode` / `writeClientFile` keep the mode.
- `internal/core/env_merge.go`: the Codex merge uses the pre-write check and an atomic write; Claude `settings.json` is edited in place and checked.
- `internal/core/switch_create.go`: a generated `config.toml` is parsed before it is saved.
- `README.md`: shape conflicts, the pre-write check, the blank line, file mode, the damaged-journal way out, and Grok overlay behavior.
- Tests: `internal/core/keydoc_toml_test.go`, `switch_stack_test.go`, `env_test.go`.

## Notes

- A table appended by an unpublished dev build, with no blank line in front of it, still takes a comment with it on delete if the user later writes that comment directly above the table. pre.6 does not produce that kind of table. It only affects an environment that tried a dev build.
- When the original file ends with a blank line, appending a table leaves two blank lines in between, and switching back restores that.
- A new top-level key is still inserted before the first table header. That is a known behavior listed under "Not in scope" in earlier rounds.
