# Remove an outside project name
Date: 2026-12-11
Status: done

## Goal

The name of an unrelated project was written into code comments, docs, plan files, and a commit subject, against the rule that the repository holds no personal data. Remove it from every tracked file with a new commit; the user decides separately whether to rewrite the published history (2026-12-11).

## Acceptance Criteria

1. No tracked file names the outside project or its paths.
2. The plan file for the upgrade output work is renamed and worded neutrally.
3. Build, vet, gofmt, and plan lint pass.

## Summary

The name is gone from code comments in `internal/cli/cli.go`, `internal/core/upgrade.go`, `internal/cliout/output.go`, and an upgrade test, from `docs/readiness.md`, and from the r12, r20, and r21 plans. The upgrade output plan is renamed to `2026-12-11-upgrade-output.md` and worded neutrally. A case-insensitive search of tracked files finds no match; build, vet, gofmt, and plan lint pass.

## Key Decisions

- Fix with a new commit first; rewriting the published `dev` history and the pre-release tags is left to the user.

## Changes

- Code comments: `internal/cli/cli.go`, `internal/cli/upgrade_linux_test.go`, `internal/cliout/output.go`, `internal/core/upgrade.go`.
- Docs: `docs/readiness.md`.
- Plans: `2026-12-09-r12-completion.md`, `2026-12-10-r20-host-l2.md`, `2026-12-10-r21-review-fixes.md`, and `2026-12-11-upgrade-output.md` (renamed).
