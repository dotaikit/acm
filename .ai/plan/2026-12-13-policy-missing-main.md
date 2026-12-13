# Treat a missing withdrawal policy on main as empty
Date: 2026-12-13
Status: done

## Summary

Every reader of the withdrawal policy on `main` now treats HTTP 404 as an empty list and still fails closed on redirects, transport errors, other statuses, oversized bodies, and invalid lines; tests and walkthroughs cover 404 and failure paths, and all gates pass apart from the native Windows run of `windows-walk.ps1`, which stays a round 26 drill.

---

## Goal

The `v0.1.0-pre.13` release job stopped at `deploy/publish-release.sh` with "Could not read the withdrawal policy on main": `deploy/withdrawn-versions.txt` exists only on `dev` until the first formal release is squash-merged to `main`. The same read fails closed in `acm upgrade` and both installers, so no signed pre-release can be published or installed before the formal release. The user chose (2026-12-13) to treat an HTTP 404 for the policy file as an empty policy instead of committing the file to `main` early; `main` gets the file with the first formal release. Publish the fix as the next pre-release.

## Acceptance Criteria

1. Every reader of `deploy/withdrawn-versions.txt?ref=main` treats an HTTP 404 response as an empty withdrawal list and continues: `deploy/release-policy.sh` (`load_withdrawal_policy`, used by publication, Latest reconciliation, and package jobs), the Go updater (`withdrawnReleaseVersions` in `internal/core/upgrade.go`, including the recheck before promotion), `install.sh` (`load_withdrawal_policy` and its recheck), `install.ps1` (`Read-WithdrawalPolicy`), and the README manual install, rollback, and Scoop blocks (Unix and Windows `Assert-AcmNotWithdrawn`).
2. Only 404 is treated as empty. Any other failure (network error, timeout, 403 or rate limit, 5xx, oversized body, redirect) still fails closed with the existing message, and an invalid line in a present policy is still refused.
3. Tests: Go updater (check and `--yes`, both channels) with 404 selects and installs the signed release; with 403 or 500 it fails as before. Unix installer and README block fixtures cover 404 → continues, 500 → refuses. Release fixtures cover `publish-release.sh` with 404 → publishes and 500 → refuses. `windows-walk.ps1` covers 404 and 500 for `install.ps1` and `Assert-AcmNotWithdrawn`.
4. README: the withdrawal section states that a missing policy on `main` means nothing is withdrawn, and that `main` must carry the file from the first formal release on; withdrawing a version before then requires adding the file to `main`.
5. Gates: Docker suite with `--network=none`, race, vet, gofmt, five cross-builds, both offline walkthrough replays, and host `go test ./...` with a temporary HOME.

## Key Decisions

- User decision (2026-12-13): a missing policy on `main` means nothing is withdrawn, instead of committing the file to `main` ahead of the first formal release.
- Only a direct 200 or 404 is accepted. The policy request no longer follows redirects in Go, and the release script reads the status with bounded curl using the workflow token, because `gh api` cannot tell 404 from other failures.

## Changes

- `deploy/release-policy.sh`, `internal/core/upgrade.go`, `install.sh`, `install.ps1`, `README.md` (withdrawal section and manual blocks).
- Tests: `internal/cli/upgrade_linux_test.go`, `deploy/testdata/operations/{walk.sh,release-walk.sh,release-server.go,gh-standin.sh,windows-walk.ps1}`.

## Notes

- The user reruns or retags; tags and pushes are the user's steps. The failed `v0.1.0-pre.13` stays as is (its draft, if any, is never published); the fix ships as `v0.1.0-pre.14`.
