# Round 5 readiness refresh
Date: 2026-12-06
Status: done

## Goal

Update `docs/readiness.md` from round 0's "round 0 commit plus 19 uncommitted files" to the committed HEAD on `dev`. Add the history and evidence for r1–r4. Adjust levels only from evidence collected in the container this round. Do not change Go code, and do not run acm on the host.

## Acceptance Criteria

- Rebuild the `acm-switch-test` image from the HEAD workspace (`DOCKER_CONFIG` and `HOME` under `/tmp`). `docker run --rm --network=none acm-switch-test` and `go test -race ./...` in the same image both exit 0. Every `.go` file and `go.mod` inside the image has the same SHA-256 as the same path at HEAD. The evidence records the comparison method and the result.
- The environment table and the dev workspace section of `docs/readiness.md` name the HEAD at that time, and no longer list 19 uncommitted files. The installed-binary row records the installed `acm version` output as read (read-only), and states that it is not a build of HEAD.
- Every test name cited in the L1 tables for quality, reliability, and security exists in the HEAD source. A renamed or deleted test is updated to the current name. Each behavior added in r1–r4 gets one evidence row with a test name: account identity comparison and `active.json` disambiguation, a damaged account file failing status and switch, Codex restoring the live files after a write failure, snapshot/baseline/live three-way merge by key with the whole switch writing nothing on conflict, a missing snapshot file deleting only Gemini `oauth_creds.json` and Grok `auth.json` and only after a backup, and failure output that does not print keys.
- A level rises only when every check at that level has evidence from this round. No host switch was run, so host-dependent L2 items stay not measured. Performance stays not measured, and the overall level stays unrated, unless the evidence says otherwise.
- The History table gains five rows: r1-quality, r2-quality-evidence, r3-quality-fixes, r4-config-merge, and r5-readiness-refresh. Conclusions come from the Summary of the matching plan under `.ai/plan/`. Do not infer anything beyond a commit hash.
- The suggested next-round focus at the end of the file is performance (the only unmeasured dimension), listing what L1 would measure and the environment it would use. Do not start measuring.
- Evidence goes to `.ai/tmp/evidence-r5-readiness-refresh.md`: commands, exit codes, durations, and file paths. No keys, tokens, endpoint addresses, or config bodies.
- Do not read or modify the host `~/.acm`, `~/.codex`, `~/.claude`, `~/.gemini`, `~/.grok`, shell startup files, or the rollback directory. Do not replace the installed acm binary. Do not mount those directories into the container. Do not commit, and do not change `.ai/plan/2026-12-06-r0-readiness.md`.

## Notes

- The earlier test-image build method is `Dockerfile.test` and `.ai/tmp/report-r4-config-merge.md`.
- The round 0 evidence format is `.ai/tmp/evidence-r0-readiness.md`.

## Key Decisions

- Align the scorecard to the committed code before opening the next round. The scorecard was still at r0, and choosing a focus from it would pick the wrong one.
- This round does not raise host-related levels. The constraint is to leave the host environment alone until the work is ready, and replacing the installed acm waits for an explicit approval.

## Summary

The scorecard matches the code committed on `dev` (after merge-by-key). The image was rebuilt from HEAD, 82 files match HEAD one by one, and the default tests and the race tests passed in the container. History for r1–r5 is filled in, and all 42 test names cited by the scorecard exist. Six dimensions stay L1, performance is not measured, and the overall level is not rated.

## Changes

- `docs/readiness.md`: environment, dev status, quality/reliability/security evidence, History, and the next-round suggestion updated through round 5.

## Notes

- `internal/cli/switch_test.go` still has a failure branch that prints test-fixture text, for example `TestSwitchDiffApplyAndConflictConfirm`. The scorecard records the scope. It remains a security gap.
- The next performance round measures `acm upgrade --check` against a local stand-in server inside the container, with no network. See `.ai/plan/2026-12-06-r6-performance.md`.
