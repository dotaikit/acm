# Round 2 quality evidence
Date: 2026-12-06
Status: done

## Goal

Exercise the account-identity checks that are already written, with container tests as the evidence. An external review is separate. This round does not change the identity logic.

## Acceptance Criteria

- Rebuild `acm-switch-test` from the current workspace, then run `go test ./...` with `docker run --rm --network=none`. Exit code 0.
- In the same image, run `go test -race ./...`. If that cannot run, record why in the evidence. Do not fall back to a host `go test`.
- Do not run `go test`, `go run`, or `acm switch` on the host.
- Before replacing the installed acm binary, copy the existing binary aside under a rollback name.
- Build the new binary with `go build`. The version string stays `0.1.0-pre.5`. The recorded revision is the source used for that build. The build time is the actual UTC time.
- After install, the recorded checksum matches the new binary, and the rollback notes mention the replacement.
- Write the `acm version` and `acm list` output into the evidence. The evidence and the report contain no keys, tokens, endpoint URLs, or config bodies.
- Do not change Go source, `docs/readiness.md`, or plan files, and do not run git.

## Summary

Identity files inside the image match the workspace. `go test ./...` and `go test -race ./...` both passed. The installed binary was replaced with that build. Later rounds update the installed binary only after a commit and an explicit approval.

## Changes

- No Go source changes. Evidence was in `.ai/tmp/evidence-r2-quality-evidence.md`.

## Notes

- The rollback checksum was updated to the binary that was installed. Later commits do not include a new host install.

## Key Decisions
