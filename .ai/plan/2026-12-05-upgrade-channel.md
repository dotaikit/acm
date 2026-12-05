# Upgrade channels
Date: 2026-12-05
Status: done

## Summary
`acm upgrade` uses an explicit stable or pre-release channel, and releases published before the first pre-release stay out of both channels.

## Goal
Use an explicit stable or pre-release channel instead of inferring the channel from the running version string.

## Acceptance Criteria
- The default channel is stable and reads GitHub's latest release.
- `acm upgrade --pre` uses the pre-release channel once and does not save it.
- `acm upgrade channel pre` saves the channel, and a later upgrade uses it.
- The pre-release channel selects the highest `vX.Y.Z` or `vX.Y.Z-pre.N`, including a newer stable release.
- A stable release published before the first `vX.Y.Z-pre.N` is not selected.
- Ordering is `v0.1.0-pre.5 < v0.1.0-pre.10 < v0.1.0 < v0.1.1-pre.1`.
- Container tests pass.

## Key Decisions
- The saved channel lives in `~/.acm/update.json`. An empty file means stable.
- Releases older than the first pre-release are the voided line. GitHub still serves `v0.1.20` as latest, and its version is greater than `v0.1.0-pre.N`.

## Changes
- Added `--pre` and `acm upgrade channel`.
- Selected the pre-release channel by version, across at most three pages.
- Rejected a stable latest release published before the pre-release epoch.
- Saved the pre-release channel from `install.sh` when `ACM_CHANNEL=pre`.

## Notes
- Verified with `docker build -f Dockerfile.test -t acm-switch-test .` and `docker run --rm --network=none acm-switch-test`.
