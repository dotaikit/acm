# Review fixes for switch safety and pre releases
Date: 2026-12-05
Status: done

## Summary
The switch data loss, upgrade channel, and migration entry called out by external review are in place. `go test ./...` passes in Docker.

---

## Goal
Fix the gaps the review already checked: Codex switch validates before writing, backups before a switch and writes back credentials that match the account identity, a pre-release is not upgraded back to an older stable release, and there is a migration entry that does not change live files.

## Acceptance Criteria
- An incompatible Codex config fails before any write. Live `auth.json` keeps its original bytes.
- Before Gemini or Grok clears a live login, the original files stay in `~/.acm/backups/switch`.
- A refresh token for the same Codex account is written back to the saved config before switching away. It is not written back when the account identity does not match.
- When the current version contains `-pre.`, `acm upgrade` selects a newer version only among pre-releases.
- `acm client migrate` stores the live account as a config, does not change live files, does not change aliases, and prints `PATH`.
- npm still allows commands without `-g`, other packages, a pinned version, and `--prefix`. `update -g` of a managed package, and `--location=global`, are blocked.
- Tests run only in Docker.

## Key Decisions
- Credentials are written back only when the JSON has the same secret or the same `account_id`, `user_id`, `email`, or `sub`. Without a stable identity there is no write-back, so another login is not copied over a saved config.
- An npm install with a pinned version stays allowed. That boundary was already set.
- `npm update -g` with no package name stays allowed, so other global packages are not blocked.
- `ACM_CHANNEL=pre` affects only an explicit choice. The `install.sh` default is still GitHub latest.
- `acm use` and `.acmrc` stay as they are.

## Changes
- Backup before switch. Codex runs the compatibility check first.
- Pre-release upgrade channel, migrate command, a narrower upgrade intercept, and an environment-variable notice at launch.

## Notes
- Old profile commands deleting `~/.claude` credentials, and a repo `.acmrc` silently selecting a profile, were not changed this time.
- `curl | sh` uses `install.sh` on `main`. `ACM_CHANNEL` on `dev` reaches a fresh install only after it is on `main`.
