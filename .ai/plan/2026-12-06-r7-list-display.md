# Round 7 list display
Date: 2026-12-06
Status: done

## Goal

Make `acm list` a one-glance overview again. Change details appear only in `acm switch diff`, and they are written so a person can read them.

## Acceptance Criteria

- `acm list` prints one line per client, in the same shape as before the change, for example `codex  apikey (modified)`, followed by the account list. It does not show a change count or detail lines.
- `acm switch diff` prints one line per change: a field label (the key name when there is no label, written once), then old value → new value, for example `Model  gpt-test-a → gpt-test-b`. It does not print TOML source such as `key = "value"`, and it does not repeat the field name. A secret is written only as "replaced". The `apply` and `restore` previews use the same format.
- Tests assert that real output text, not only that a substring is present. `go test ./...` and `go test -race ./...` pass in the container.
- Evidence `.ai/tmp/evidence-r7-list-display.md`: in a container, with a temporary HOME, build a "Codex model and reasoning effort changed" case, and paste the full terminal output of `acm list`, `acm switch diff`, and the `acm switch apply` preview, before and after the change. No secrets.
- Do not change merge logic or other commands. Do not run acm, go, or go test on the host. Do not change the host `~/.acm` or the installed acm binary. Do not commit.

## Key Decisions

- On 2026-12-06 the user rejected the r4 design that put details into `list`. List is only an overview. Details go to diff.
- This round used one independent ux review, reading the real output in the evidence. The other four reviews were not run.

## Review fixes

The ux review is `.ai/tmp/review-r7-ux.md`. The user chose B: fix the three items below, then commit.

- M2: when the same label appears twice in one block, add the source, for example `Model (settings)` and `Model (environment)`. Do not add a source when there is no clash.
- M3: the `restore` preview states the direction. The title names the config, and the column or the arrow says "current value → after restore".
- m2: `apply` lists only the option groups that have changes. When "not included" is "(none)", the include choice is not shown.
- Each item has a byte-for-byte test. The evidence adds real output for the restore preview and for a Claude same-label case.
- Deferred: M1, display of TOML inline tables, arrays, and multiline strings; m1, the current account repeated in list. That repeated line is the previous format the user asked to keep.

## Summary

`acm list` is again one line per client, marked only with "(modified)". Change details appear only in `acm switch diff`, `apply`, and `restore`, one line each, with a field label and old value → new value, and without TOML source. Clashing labels gain a source. Restore states the direction and the config name. Apply lists only options that change. Tests compare real output byte for byte. `go test ./...` and `go test -race ./...` both passed in the container. One ux review concluded the result could ship. The user chose B: fix the three review items, then ship.

## Changes

- `internal/cli/cli.go`: list no longer prints a change count or detail lines.
- `internal/core/keydoc.go`: change-line rendering, field labels, values, and a source on clashing labels.
- `internal/core/switch_review.go`, `internal/cli/switch.go`: restore title, apply option list, `SwitchDiffCounts`.
- Tests: byte-for-byte comparison of list, diff, apply, restore, and the conflict prompt.
- After a display check: alignment uses only labels of width ≤ 20 columns, and a longer label is followed by two fixed spaces. "Model" is used only for the top-level model key. Keys such as `profiles.<x>.model` show the key name.

## Notes

- Deferred: TOML inline tables, arrays, and multiline strings still show their source text (ux M1).
- When user-visible output changes, the evidence must be the real terminal output.

## Host check fixes

`acm switch diff codex` exposed two problems: alignment was stretched past seventy columns by long keys such as `projects."…".trust_level`, and `model_providers.one.name` was labeled "Model".

- Alignment is computed only from labels whose display width is ≤ 20. A longer label is followed by two fixed spaces and does not shift the other rows.
- Only a top-level `model` (and Claude `model`, `env.ANTHROPIC_MODEL`, and Gemini `GEMINI_MODEL`) is called "Model". Other keys, including `model_providers.<x>.name`, show the key name.
- Both have byte-for-byte tests. `go test ./...` and `go test -race ./...` passed in the container.
