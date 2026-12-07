# Config status and update intercept
Date: 2026-12-05
Status: done

## Summary
Status keeps the last switched name after account edits. Client self-updates are blocked and reported through acm.

## Goal
Recognize a switched config after a manual account edit, and stop Codex, Claude, Gemini, and Grok from upgrading outside acm.

## Acceptance Criteria
- A matching account config is reported by name.
- An edited account config is reported as that name plus `modified`.
- A newer managed client is announced without being installed.
- `update` and the matching `npm install -g` command are blocked with a pointer to `acm client update`.
- Other npm commands are passed through.
- Container tests pass.

## Key Decisions
- Content match wins over the saved active name.
- The npm wrapper only matches a global install of the managed package or its `@latest` form.

## Changes
- Reordered Codex root keys ahead of tables.
- Added the edited-account status.
- Added the launch prompt and the update intercept.

## Notes
- Verified with `docker build -f Dockerfile.test -t acm-switch-test .` and `docker run --rm --network=none acm-switch-test`.
