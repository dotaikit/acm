# pre.8: adoption keeps live edits, switch mv, English output
Date: 2026-12-08
Status: done

## Goal

Fix the adoption defect found while upgrading to pre.7, and add a rename command.

1. Adoption drops edits: on upgrade from pre.6 (an `active.json` or a name record exists, and `stack.json` does not), `stackAdoptLegacy` (`internal/core/switch_stack.go`) treats the live files as the saved state of the current config. When a live account field differs from the saved config, the difference is not an unsaved edit and there is no prompt on switch-away, so the edit is dropped quietly. Reproduced case: the saved codex config `apikey` is `model = "gpt-test-a"` and `model_reasoning_effort = "xhigh"`, and the live file is `gpt-test-b` and `high`. After upgrade, switching to `chatgpt` and back restores the old values and leaves a run of blank lines.
2. Rename: today the only path is `switch import <new name>` → `switch <agent> <new name>` → `switch rm <agent> <old name>`, which requires knowing the order and re-entering the description. Add `acm switch mv <agent> <old name> <new name>`.
3. One output language: acm output mixes English and Chinese (help is English; prompts, errors, success text, and diff field names are Chinese). Every command's output becomes English.

## Acceptance Criteria

### Adoption keeps live edits

- [x] On adoption, compare each account field the current config set. A live value that matches the saved config is recorded as before. A mismatch (including a field present on the live file and absent from the saved config, or the reverse) is recorded as an unsaved edit of the current config. After adoption, `acm switch diff <agent>` lists those fields under "changes in the current config" (a secret only shows that it changed). Switching to another config asks whether to save or discard, as usual, and a non-interactive switch refuses and exits 1. `acm switch apply` can store them in the saved config.
- [x] Files tracked as a whole (`auth.json`, `oauth_creds.json`, and the rest) are handled the same way: a live file that differs from the saved config is an unsaved edit. A Codex credential refresh for the same account follows the existing identity rule and is not an edit.
- [x] When the live file and the saved config match completely, adoption matches pre.7 (diff is empty, and field values match after switching away and back). Do not store an extra live snapshot for byte-for-byte identity. A blank line moving on the first switch after adoption is a known behavior, recorded in Notes.
- [x] Test the reproduced case: the saved config has the old model, the live file has the new model, `active.json` exists, and `stack.json` does not. After adoption, diff lists `model` and `model_reasoning_effort`. A non-interactive switch-away refuses and leaves the file unchanged. After choosing save, switching away and back leaves the live `config.toml` field values as they were before adoption. After choosing discard, switching back yields the saved config. One matching test each for Claude and Gemini.
- [x] The README upgrade paragraph describes the real behavior (edits that were on the live file before upgrade show up as unsaved edits).

### `acm switch mv`

- [x] `acm switch mv <agent> <old name> <new name>` renames `~/.acm/configs/<agent>/<old name>` to the new name. It does not read or write the client directory. The description in `meta.json` is kept as written. The success text is generated at runtime from the new name (see "English output"). It does not rewrite a prompt stored in `meta.json`. Delete the success-text rewrite added last round (`replaceConfigName` and the rest).
- [x] When the renamed config is the current one: `stack.json`, the name record, `active.json` (if it is still there), and Codex `~/.codex/.mode` all take the new name. Before and after, `acm list`, `acm switch <agent> status`, and `acm switch diff` differ only in the name. Unsaved edits stay.
- [x] Refuse and change nothing: the new name already exists, the new or old name is illegal, the new name is reserved, the old name does not exist, or the client is not installed. Add `field` and `mv` to the reserved list (`reservedSwitchName`). An existing config with one of those names is left alone. It just cannot be created or renamed to that name.
- [x] Same as the other write commands: take the client lock first, and finish the journal first. The rename itself is journaled. If the process is killed midway, the next command finishes it or rolls it back, and does not leave a half-renamed state (config directory and stack record disagreeing). Tests cover: not the current config, the current config (including Codex `.mode`), each refusal, and a kill after the directory rename and before the stack write.
- [x] Add `mv` to the switch usage and examples in `acm help`, and to the README command list and description. Do not add a `rename` alias.

### English output

- [x] User-facing output of every command (switch, client, schema, list, doctor, upgrade, and the prompts in `cli.go`) is English: interactive questions, errors, refusal text, success text, and the titles and field names of diff, status, and show (for example "model", "reasoning effort", "changes in the current config", "replaced", "not installed"). Use short plain English, and the same word for the same concept throughout. Do not change text the user wrote (config descriptions), client file contents, or the secret-redaction rules.
- [x] Success text is no longer stored in `meta.json`: import, add, create, and edit do not write a `success` field. On read, an existing `success` value is ignored (including an existing Chinese success string). On switch, the text is generated at runtime from the client, the config name, and the description, for example `→ Switched to apikey (relay.example relay)`. The "please restart" prompt for Claude, Gemini, and Grok becomes English too. Built-in default configs for codex and claude are generated at runtime the same way. An old `meta.json` does not need to be rewritten. A leftover `success` field still reads.
- [x] Interactive choices still accept the existing numbers and y/n. If a Chinese answer was accepted before, accept the English equivalent instead.
- [x] Test assertions on Chinese output become assertions on the English text. Output quoted in the README (for example `not installed`, `switched to work`) becomes the new English text. Code comments do not have to change.
- [x] After the change, `grep -rP '\p{Han}' internal cmd --include='*.go'` finds only simulated user content in test data (for example a Chinese description) and comments. The report lists every remaining hit and why it stays.

### General

- [x] `go test ./...` passes in Docker (`Dockerfile.test`, `--network=none`), and `go vet ./...` is clean.
- [x] End to end under a temporary HOME: build a pre.6 state (saved config differs from live), and run adoption, diff, save, and switch away and back. Run `mv` on the current config and on a config that is not current. The report gives the commands and the results.
- [x] Do not replace the installed acm binary. Do not change the host `~/.acm` or client directories. Do not push, and do not write to git. Do not invoke a real client. When copying a client directory for an experiment, copy only account files, not the whole live client directory.

## Not in scope

- Do not change the switch model or the behavior of other commands.
- Do not add a config copy (`cp`) command.
- Other items listed under "Not in scope" in earlier rounds stay out of scope.

## Summary

When adopting pre.6 state, an account field whose live value differs from the saved config is recorded as an unsaved edit of the current config. `acm switch mv` is added. Every command's output is English, and success text is generated at runtime.

## Key Decisions

- Adoption guarantees field values, and does not store an extra live snapshot (user's choice).
- Success text is no longer stored in `meta.json`. On switch it is generated from the name and the description. A `success` field in an old file is ignored, so `mv` does not rewrite the prompt (user's choice).
- English output covers every command. A description the user wrote is not translated. The description of a built-in default config becomes English.
- The restart prompt for every client is one extra line: `Restart <client> if it is running.`
- `mv` has no `rename` alias. `field` and `mv` are reserved names.

## Changes

- `internal/core/switch_stack.go`: adoption compares fields, plus `SwitchMove` and the rename journal.
- `internal/core/switch.go`, `switch_review.go`: success text is generated at runtime and `success` is no longer written.
- `internal/cli/switch.go`, `internal/core/core.go`: the `mv` subcommand, usage, and examples.
- `internal/**`: user-facing output is English, and test assertions match.
- `README.md`: the upgrade description, `mv`, and the English output text.

## Notes

- The first switch away and back after adoption moves a blank line in between the two model keys in `config.toml`. The field values do not change.
- Strings in `internal/performance` are English, but that package is not executed by the tests.
- The only Chinese left in the source is two comments in `keydoc.go` and test data (a user description, and an old-format success prompt).
