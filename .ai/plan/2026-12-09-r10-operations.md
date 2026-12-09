# Round 10 operations
Date: 2026-12-09
Status: done

## Goal

Operations is the bottleneck: every dimension is L1, and the installed acm on this machine is `0.1.0-pre.1`, a build from before the CLI redesign. The user has tagged `v0.1.0-pre.2` on HEAD. This round upgrades the installed `0.1.0-pre.1` to `0.1.0-pre.2` with `acm upgrade` on the saved channel, runs the current core path on this machine, tries rollback and uninstall here, and leaves `0.1.0-pre.2` installed. It also writes uninstall and rollback down and closes the release-workflow gaps that need no new dependency. Follow the product skill (`.ai/skills/product/SKILL.md`), focus `operations`.

The user approved, for this round only: upgrading and replacing `~/.local/bin/acm`, letting `0.1.0-pre.2` migrate the real `~/.acm`, read-only acm commands against it, one `config use` round trip on Gemini or Grok, uninstalling acm on this machine, and restoring from the round's backups. Codex and Claude live files are not switched.

## Acceptance Criteria

### Host backup

- Before any host write, copy `~/.local/bin/acm`, `~/.acm`, `~/.gemini`, and `~/.grok` with `cp -a` into one directory outside the repository (`~/acm-r10-backup-<UTC timestamp>/pre1/`) with a SHA-256 manifest of every file (kept in the backup directory, not in the repository or the evidence). Compare the copy against the source with the manifest.
- Record the saved upgrade channel as `0.1.0-pre.1` reports it, read-only.

### Upgrade on the saved channel

- Wait until the `v0.1.0-pre.2` release is published with every asset and `checksums.txt`; record the asset names. If the release job failed, stop and report.
- If the saved channel is stable, run `acm upgrade channel pre` first and record that the channel was changed. Then the installed `0.1.0-pre.1` runs `acm upgrade --check`, then `acm upgrade --yes`, each with exit code and output.
- After the upgrade: `acm version` prints `0.1.0-pre.2` with commit `0884fd5826b6b31d95f53c8033159b81afc81fba`; `~/.local/bin/acm.old` exists and `acm.old version` prints `0.1.0-pre.1`; the shims under `~/.acm/bin` and `~/.acm/libexec/npm` carry the new generator line.
- If `acm upgrade` cannot finish on this network, record each attempt (exit code, stage reached, the installed binary unchanged against the backup), then install `0.1.0-pre.2` by the README's manual download steps: download the Linux archive and `checksums.txt`, verify the SHA-256, keep `0.1.0-pre.1` as `~/.local/bin/acm.old`, put the new binary in place, and run one `acm client list` so the shims are rewritten. Record that the upgrade check is not met this round and why.
- Record what the first commands migrated under `~/.acm` (file names that appeared or changed, no contents).

### Host core path

- Read-only, each recorded with its exit code: `acm help`, `acm client list`, `acm config list`, `acm config status <client>` for each installed client, `acm config diff <client>` where a config is applied, `acm config backups <client>`, `acm doctor`, `acm upgrade --check`. Any non-zero exit or unexpected output is root-caused before the round continues.
- Round trip on Gemini or Grok, whichever has at least two saved configs: `config use <other>`, `config status`, `config use <original>`, `config status`. Compare the live files with the pre1 manifest and list any difference. If neither client has two saved configs, record the round trip as not measured; do not create configs on the host.
- No real client is started. `~/.codex`, `~/.claude`, and shell startup files are not written.

### Rollback and uninstall on the host

- Take a second backup (`~/acm-r10-backup-<timestamp>/pre2/`, same four paths, with a manifest) of the upgraded state.
- Roll back the binary with `acm.old`: `0.1.0-pre.1` is in place, `acm version` confirms it, and `acm config list` and `acm client list` under it are recorded (it now reads migrated state; record what happens, do not fix anything on the host). Then put `0.1.0-pre.2` back and confirm.
- Uninstall `0.1.0-pre.2` by following the README uninstall section written this round. Data directories the steps remove are moved under the backup directory, never deleted. Afterwards `acm` is not on PATH and no acm shim answers. Check read-only for acm-owned systemd units, cron entries, launch agents, or shell startup lines (expected: none).
- Restore the pre2 backup. The SHA-256 manifest matches for every file and `acm version` prints `0.1.0-pre.2`. Any mismatch stops the round and is reported to the user. The round ends with `0.1.0-pre.2` installed and the pre2 state in place.

### Repository changes

- README: an uninstall section (binary, `acm.old`, shims, `~/.acm`, PATH line, package-manager uninstalls) and a rollback section (`acm.old` after `acm upgrade`, restoring a copied binary, what an older binary does with migrated state). Every command in both sections is walked in the container under a temporary HOME after `install.sh` from the workspace and one fake client install; nothing acm wrote is left afterwards.
- The generated Homebrew formula and Scoop manifest descriptions use the current word for a client, shown by a test or a dry run of the generation step in the container.
- `release.yml` runs `go run ./internal/performance` after the tests and records its output in the job log. A missed target does not fail the release job; the step's text says the gate is the local and container measurement.
- `acm upgrade` downloads finish on a slow link: the fixed 30 s total download limit is replaced so that a transfer that keeps making progress is not cut off (the 5 s no-progress timeout and the size caps stay; any remaining total limit is generous enough for the largest archive at 20 KB/s). A long download shows that it is still progressing. Tests cover a slow but steady stand-in server that finishes after the old limit, a stalled server that still fails after the no-progress timeout, and the old binary left in place on failure. README and the error text match.
### Review fixes (first review, dispositions confirmed by the user)

- Download progress never blocks the transfer: progress reports are best-effort or coalesced, and diagnostics shutdown is bounded when stderr stops draining. A test with a terminal that stops reading during a stalled download shows the command exits within the stall bound and the old binary is intact. A test with a short injected total limit shows the checksum and the archive share one budget.
- Replacing the executable leaves a runnable `acm` at the install path at every step: the replacement is staged in the same directory and validated, the previous executable is kept as `acm.old` before the live path is swapped atomically, concurrent upgrades are serialized, and a failed restore is reported as it happened. Tests inject a failure at each step. The README rollback block has no window without `acm` either.
- `acm upgrade --yes --json` does the same post-install shim refresh as text mode and reports a refresh failure without breaking the JSON object.
- The README manual install is fail-closed: extraction and installation run only after the checksum matches, the current executable is kept as `acm.old`, and the installed version is checked. The download failure message points to it. Walked in Docker with a matching and a mismatched checksum.
- README states how to back up `~/.acm` and the client config files before an upgrade and how to restore them, and gives the Homebrew and Scoop rollback commands. The uninstall block prints where it moved files and how to check nothing acm-managed is left on PATH.
- `release.yml`: the release is built as a draft, the full asset set is verified, then published; an already published release is never overwritten (no `--clobber`); the tap and bucket updates can be retried on their own. Tokens are not placed in URLs or command arguments. The performance step's label no longer calls it a gate, and README's release section states which measurement gates a release and when a rerun counts.
- `install.sh`: private `mktemp -d` workspace, connect and low-speed bounds on downloads, size caps on the archive and the checksum file, auth headers not in argv, and the channel file written atomically. `install.ps1` checks the `gh` exit code and both files before skipping the direct download.
- The updater accepts only HTTPS asset and redirect URLs (tests use an HTTPS stand-in or an explicit test seam). `ReadUpdateChannel` reads only a small regular file (tests: oversize file and a named pipe). The `upgrade --check` failure hint keeps `--check` and `--pre`. On Windows, `acm upgrade` reports that self-update is unsupported before any confirmation prompt.
- Rebutted: installer and updater stable-release rules (stable takes formal releases, pre takes pre-releases; the older-formal-release filter only applies to formal releases older than the first pre-release, and none exist). Deferred: a real self-update with the fixed updater and an independent operator drill (r11; `0.1.0-pre.2` still has the 30 s limit, so the first measurable self-update is from the next release to the one after), `client update --check` offline result (reliability), release provenance and signatures (user decision).

### Review fixes (second review, dispositions confirmed by the user)

- The updater records the live executable's identity before the release query and the prompt, and re-checks it under the install lock; a competing install during the prompt is refused and the newer binary and its `.old` survive (test). The staged binary is promoted before `.old` is replaced, so a kill at any point leaves a runnable `acm` and the previous rollback copy recoverable; the error names where it is (tests per kill point).
- A shim refresh failure after a successful replacement is reported in JSON (a refresh result field) and in text, and exits 1; the new executable stays. README states this.
- Release builds are reproducible: build date from the commit time, `-trimpath`, and archives with fixed times, owners, and order. Two builds of the same commit are byte-identical (test in Docker), so a rerun can resume a draft.
- `install.sh` uses curl only (wget branch removed, clear error when curl is missing); every request is HTTPS-only with time and size bounds; no signed URLs or tokens in argv. Both installers stage the binary, check its version, keep the previous one as `acm.old`, write the channel before reporting success, and create `~/.acm` as 0700. `install.ps1` has download and expansion size caps (stand-in check; not run under PowerShell).
- Stable means formal releases, pre means the newest of pre-releases and formal releases: the publication-date filter is removed so the installers and the updater apply the same rule (tests). README says that until the first formal release, install with the pre channel.
- README: Homebrew rollback installs the old version before unlinking the current one; Scoop uses `scoop reset acm@<version>` when kept, else uninstalls and installs the old manifest (documented as not run on native package managers). State restore extracts to a staging directory and verifies it before swapping; uninstall and restore print the destination before the first move. Package retry docs say the tag must be the current Latest.
- On Windows, an up-to-date install reports up to date (exit 0) before the unsupported-self-update path (test). The core download progress callback is non-blocking for every caller, and status writes cannot block the transfer (test). The derived Git credential is masked in Actions logs.
- Rebutted: untracked helper scripts (committed with the round). Deferred: shared-source checksums (provenance and signatures, user decision), live operator evidence (r11).

- Release signatures are not added (a new dependency and a key-management decision); recorded as a gap for the user.
- In an image rebuilt from the round's workspace: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...` pass, `gofmt -l internal` is empty, and `go run ./internal/performance` meets every target.

### Review and scorecard

- Run the product skill's five reviewers on the round (at most three reviews), triage every issue, and record accepted and rejected points in this plan.
- `docs/readiness.md`: environment rows name the installed `0.1.0-pre.2`; operations evidence rows dated this round for every item above; operations rises to L2 only if both L2 statements have evidence from this round; gaps updated; `## Next round`; the r10 History row.
- Evidence goes to a temporary working file, discarded after the round: commands, exit codes, file names. No keys, tokens, real config names, relay names, endpoints, hostnames, or usernames; real config names are written as `config-a`, `config-b`.
- No git operations, no tags, no pushes. Nothing under the host home is deleted; the backup directories stay for the user to remove.

## Notes

- `v0.1.0-pre.2` is HEAD at the start of the round; the README and workflow changes of this round ship in a later release.
- Out of scope: testing `0.1.0-pre.2`'s own updater on this machine (needs a later release), release signatures, `client update --check` exiting 0 offline, the `ReadUpdateChannel` size cap, `acm ui` printing an incomplete usage line.

## Summary

`0.1.0-pre.2` is installed on this machine by a checksum-verified manual install after the released updater could not finish a download on a slow link; uninstall, rollback, boot checks, and restore were done here. The updater, installers, README recovery steps, and release workflow were reworked over three reviews: no fixed 30 s download limit, safe executable replacement, reproducible draft-first releases, and curl-only bounded installers. Operations stays L1: the saved-channel upgrade is not met until a release with the fixed updater upgrades to the one after it (r11). Gaps G1-G7 are in the scorecard.

## Key Decisions

- The user tagged `v0.1.0-pre.2` on HEAD before the round started, so the plan moved from a local build to upgrading the installed `0.1.0-pre.1` for real.
- The upgrade needed a local proxy for github.com and a direct path to the asset host, set per command only. With that, the released updater still hit its fixed 30 s total download limit (about 40 KB/s, a 3 MB archive). The user approved a manual install for this round and a fix in code.
- The 30 s total limit was set without a slow-link case; the 5 s no-progress timeout already stops hangs. Replaced by a one-hour shared limit plus progress reports.
- The first pre1 backup did not match the live files because a Grok session was writing `~/.grok`; the user exited Grok and a fresh backup matched.
- Review 1 (19 items): fixed T1-T9, T11, T12 (HTTPS), T15-T19. Rejected T10 (stable means formal releases, pre means pre-releases; no older formal releases exist). Deferred T13 (live self-update with the fixed updater, independent operator) to r11, T14 to reliability, signatures to the user.
- Review 2 (17 items): fixed R1-R7, R9, R10, R13-R17. Shim refresh failure exits 1 with a JSON field; the wget branch was removed (curl only); the publication-date release filter was removed so installers and updater share one rule. Rejected R8 (untracked helpers are committed with the round). Deferred R11 (shared-source checksums, with signatures) and R12 (live evidence, r11).
- Review 3 was the last allowed review; every open point became scorecard gaps G1-G7.
- The Gemini and Grok round trip was not measured: each has one saved config, and no configs were created on the host.

## Changes

- `internal/core/upgrade.go`, `internal/cli/cli.go`, `internal/cli/jsonout.go`, `internal/performance/upgrade.go`: shared one-hour download limit with the 5 s idle timeout, non-blocking progress, HTTPS-only asset URLs and redirects, identity snapshot before the query and lock-checked replacement that keeps a runnable `acm` and `.old`, shim refresh result in text and JSON, bounded channel file read, retry hints that keep `--check` and `--pre`, Windows up-to-date before unsupported, one release-selection rule.
- Tests: `internal/core/upgrade_test.go`, `internal/core/upgrade_linux_test.go`, `internal/cli/upgrade_test.go`, `internal/cli/upgrade_linux_test.go`, `internal/cli/cli_test.go`, `internal/cli/output_contract_test.go`.
- `install.sh`, `install.ps1`: curl only, private workspace, time and size bounds, staged version check, `acm.old` kept, channel written before success, private state; PowerShell checks `gh` exit status and caps sizes.
- `.github/workflows/release.yml`, `deploy/build-release.sh`, `deploy/releasearchive/`, `deploy/publish-release.sh`, `deploy/publish-package.sh`, `Dockerfile.test`: reproducible builds, draft-first publishing that never overwrites a published release, independent package retries with masked credentials, advisory performance step, current package descriptions.
- `README.md`: uninstall, rollback, state backup and restore, manual install that stops on a checksum mismatch, package-manager rollback, pre channel until the first formal release, release measurement rule.
- `docs/readiness.md`: environment, operations evidence and gaps G1-G7, Next round r11, History.

## Notes

- Host backups from this round are kept in the user's home directory for the user to remove.
- `install.ps1` and native Homebrew and Scoop commands were checked with stand-ins, not run.
- `0.1.0-pre.2` still has the 30 s download limit, so the first self-update that can show the fix is from the next release to the one after it.
- The public installer on `main` stays the old script until the next merge into `main`.
