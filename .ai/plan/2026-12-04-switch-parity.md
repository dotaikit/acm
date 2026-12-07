# Switch parity
Date: 2026-12-04
Status: done

## Summary
`acm switch` is implemented, and `go test ./...` passes inside the Docker container.

## Goal
Implement `acm switch` with the same behavior as the existing local switch scripts. Behavior details follow "Phase 1 commands", "Import", "Codex switch", and "Claude switch" in `.ai/plan/2026-12-04-agent-client-config-design.md`.

## Acceptance Criteria
- Output, exit codes, import sources, backup paths, and refusal rules for `acm switch`, `acm switch <client>`, `acm switch <client> <name>`, `acm switch <client> status`, and `acm switch import` match the design plan.
- Saved copies are written to `~/.acm/configs/<client>/<name>/`. Import does not overwrite an existing saved copy, does not delete old profile files under `~/.codex` or `~/.claude`, and does not write those old files back.
- A Codex switch copies `auth.json` and `config.toml` and writes `~/.codex/.mode`. A Claude switch replaces `settings.json`, takes a backup first, and does not modify a symlink or a non-regular file.
- Existing `acm use` and other existing commands keep their behavior. `go test ./...` passes in the container, including the new switch tests and the existing tests.
- Verification runs only inside the Docker container. Provide `docker build` and `docker run --rm --network=none` commands that can be run from the host. The run mounts no host directory and does not copy the host's `~/.codex`, `~/.claude`, or `~/.acm`. The container `HOME` is an empty directory inside the image.
- Do not run `go test`, `go run`, or `acm switch` on the host. If Docker is unavailable or the container tests fail, stop and write the report. Do not fall back to testing on the host.
- Do not change shell aliases. Do not implement install, update, Gemini, or Grok. Do not commit.

## Key Decisions
- The verification command is `docker build -f Dockerfile.test -t acm-switch-test .` then `docker run --rm --network=none acm-switch-test`. The container mounts no host directory.
- This plan stays `in-progress` until commit, so the not-yet-run v0.1.21 snapshot does not absorb it.

## Changes
- Added `acm switch`: import, status, copy switch, and interactive selection.
- Codex copies `auth.json` and `config.toml` and writes `.mode`. Claude replaces `settings.json`, takes a backup first, and refuses symlinks.
- Saved copies live at `~/.acm/configs/<client>/<name>/`.
- Added `Dockerfile.test` and in-container tests.
- README documents switch usage and the Docker verification command.

## Notes
- Test fixtures are created by the in-container tests. Do not read real host configs to build fixtures.
- The module is `go 1.22`.
- The report goes to `.ai/tmp/report-switch-parity.md` and includes the actual docker command, the exit code, and the conclusion of the container test output.
