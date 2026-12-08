# Round 9 readiness refresh
Date: 2026-12-09
Status: done

## Goal

`docs/readiness.md` was last updated at round 6 (2026-12-06). Since then the list display (r7), client state (r8), the config stack and its audits, adoption and rename, and the CLI redesign changed commands, terms, tests, and behaviour, and none of it is in the scorecard. Bring the scorecard back to the code at HEAD on `dev`: re-gather evidence for all seven dimensions in Docker, fix stale statements, and add the missing History rows. Change no Go code and no behaviour. Follow the product skill (`.ai/skills/product/SKILL.md`), refresh round.

## Acceptance Criteria

- Rebuild `acm-switch-test` from the HEAD workspace. `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, and `go vet ./...` in the same image exit 0, and `gofmt -l internal` is empty. Every `.go` file and `go.mod` in the image has the same SHA-256 as the same path at HEAD; the evidence records the method and the result.
- `go run ./internal/performance` in the image is run at least twice; the scorecard's performance section records the medians and p95s per case from one recorded environment (image, Go version, host load average, date). Targets are not changed.
- The environment and workspace sections name HEAD and the image. The installed-binary row records the host `acm version` output, read-only, and whether it is a build of HEAD.
- Terms and commands match the binary: no `account` for a saved config, no removed command forms (`acm list`, `acm switch …`, `apply`, `restore`, `add`). Every command cited in the scorecard runs in the container under a temporary HOME with the cited exit code.
- Every test name cited anywhere in the scorecard exists in the HEAD source; renamed or deleted tests are replaced by the current name or the statement is marked not measured.
- Each behaviour added since r6 gets at least one evidence row (test name or container transcript) in the dimension it belongs to, at minimum: config stack with base and overlay, unsaved-edit detection and `save --to` / `discard`, adoption of older state and `client migrate`, `config rename`, the R12 error shape and exit codes 0/1/2, `--json` on reads, prompts with flag equivalents and no-TTY exit 2, backups only when needed with 20 kept and `config backups`, lock-free reads showing `busy`, versioned shims, schema fetch decoupled with timeouts, and the batched directory sync with its `config use` numbers.
- A level changes only when every check at that level has evidence from this round. Host-dependent L2 items stay not measured unless the user approves a host run. A regression found against a previously met statement lowers that dimension now.
- History gains one row per plan completed after r6, in date order (r7-list-display, r8-client-state, config-stack, stack-review-fixes, config-review-fixes, config-audit-fixes, config-audit2-fixes, config-audit3-fixes, pre8-adopt-and-rename, cli-audit, cli-redesign), plus r9-readiness-refresh. Conclusions come from each plan's Summary; nothing beyond it is inferred. No commit hashes and no temporary working paths in the scorecard.
- `## Next round` names the suggested focus from this round's evidence (lowest level; ties broken by what blocks the core path), with the open gaps it would take and what it would measure. Do not start that round.
- Evidence goes to a temporary working file, discarded after the round: commands, exit codes, durations, file paths. No keys, tokens, real config names, relay names, or endpoints.
- Do not read or modify the host `~/.acm`, `~/.codex`, `~/.claude`, `~/.gemini`, `~/.grok`, or shell startup files; do not mount them; do not run real clients; do not replace the installed acm. No git operations. Only `docs/readiness.md` and the evidence file change.

## Summary

`docs/readiness.md` now matches HEAD after the CLI redesign: terms and commands follow the binary, every cited test exists, each behaviour added since round 6 has evidence, and History gains twelve rows (r7 through r9). Image tests, race, vet, and gofmt pass; two solo performance runs meet every target. All seven dimensions and the product stay L1; the suggested next round is operations.

## Key Decisions

- No level changed: every re-run L1 check passed, and the host L2 checks need an installed build of HEAD, which needs the user's go-ahead.
- The scorecard's performance table uses a solo run. An earlier pair that overlapped with other containers missed some `config use` p95 targets; it is kept in the round's evidence, not in the scorecard. Targets were not changed.
- The retired statement that every switch writes a backup was replaced by the current contract (back up only what the record cannot rebuild); reliability stays L1.
- No expert review: this was a refresh with no proposed level rise.

## Changes

- `docs/readiness.md`: environment and workspace sections, every dimension's checks and evidence, performance table, gaps, `## Next round`, and History.

## Notes

- New gaps recorded: `client update --check` exits 0 with `unknown` when offline; `ReadUpdateChannel` has no size cap; the release workflow has no signature step and does not run the timer; the generated formula description uses an old word for a client.
- Not walked in the container this round (tests only): a damaged Claude config file, a held lock shown as `busy`, interactive TTY prompts, the 15 s schema-fetch bound.
- Found during validation: `acm ui` (unknown command) prints `Usage: acm` instead of a full usage line; left for a later round.
- Refresh round: no expert review unless a level is proposed to rise; the user decides after seeing the refreshed scorecard.
- `.ai/skills/product/SKILL.md` stays untracked on purpose.
