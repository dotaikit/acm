# Round 11 operations gaps
Date: 2026-12-09
Status: done

## Goal

Round 10 left operations at L1 with open gaps G1-G7 in `docs/readiness.md`. The user asked to fix everything that can be fixed without publishing a release. This round closes G1-G4 and G7, plus the incomplete `Usage: acm` line for an unknown command found in round 9. G5 (signed provenance) stays a user decision. G6 (a live self-update with the fixed updater, the revised workflow run live, an independent operator) needs two new releases and stays open. No release, tag, or push. Follow the product skill (`.ai/skills/product/SKILL.md`), focus `operations`.

## Acceptance Criteria

### G1 updater edges

- The identity check ties the executable at the install path to the version this process runs: if another install replaced it before the first snapshot, `acm upgrade` stops without replacing anything (test with a replacement before the query).
- A restart after a kill just after promotion reports the retained recovery state, even when the installed version is already current, and says how to finish or discard it (test per kill point through the public CLI path).
- README recovery text matches each kill point, including a backup already published as `acm.old`.
- JSON distinguishes a failed rollback-copy publication from a clean update even when the shim refresh succeeds (field and test).
- On the stable channel, `acm upgrade --check` names the latest formal release as `latest` when a newer local pre-release is installed, and says the installed version is newer (test).

### G2 installers

- `install.sh` and `install.ps1` take the same install lock as the updater; a TERM or Ctrl-C at any point leaves a runnable `acm` and the previous copy as `acm.old` or in a named recovery place (shell test with a signal at each step; PowerShell by stand-in).
- `install.ps1`: the native `gh` download has a working deadline even when the child keeps stdout open; release metadata responses are size-capped (stand-in checks, not run under PowerShell).
- `install.sh` reads release JSON without depending on line breaks or key order, and applies the same stable and pre tag rules as Go and PowerShell (fixtures with compact and reordered JSON).
- `install.sh` checks a minimum curl version that supports the flags it uses and says what to do otherwise.
- README install commands fail visibly when the script download fails (no `curl | sh` that runs an empty script), and pinned installs run the installer attached to that release, not the one on `main`. Walked in Docker.

### G3 rollback docs

- State restore verifies the archive before the binary is touched; a failed per-directory move prints what was moved and how to continue or reverse it. Walked in Docker with a failure injected after the first move.
- Scoop: the cleaned-up-version path keeps the working version until the old one is installed and verified, and every Scoop path checks `acm version` afterwards. Homebrew extract/link instructions match how acm detects a Homebrew install (check against `DetectPackageManagerInstall`). Native package managers are not run; say so.
- Windows uninstall and rollback name `acm.old`; Windows `--pre` guidance matches what `acm upgrade` does on Windows.

### G4 release

- `deploy/publish-release.sh` detects an empty or incomplete draft asset (size or state) and re-uploads it (fixture).
- A failed Homebrew update does not skip the Scoop update; each reports its own result (fixture).
- The workflow's Latest marking and concurrency are correct when two formal tags are pushed close together, and README states the rule.
- README release steps put the solo performance measurement on the exact commit before the tag push.

### G7 client update and the round 9 usage line

- `acm client update --check` reports an unreadable latest version distinctly in text and `--json` and exits 1 when no client could be checked; the exit code rule is in README (tests with the network off).
- A failed npm install or update leaves the previous managed client version runnable and the shim pointing at it (test with a fake npm that fails).
- An unknown command prints the full `Usage: acm <command>` line (test).

### Verification and scorecard

- In an image rebuilt from the workspace: `docker run --rm --network=none acm-switch-test`, `go test -race ./...`, `go vet ./...` pass, `gofmt -l internal` is empty, and one solo `go run ./internal/performance` meets every target. No new image pulls.
- Run the product skill's five reviewers (at most three reviews), triage, and record accepted and rejected points here.
- `docs/readiness.md`: gaps closed with dated evidence, anything still open listed with its target, operations level unchanged unless every L2 check has evidence from this round (the saved-channel upgrade still needs G6), `## Next round`, r11 History row. No temporary paths, commit hashes, or personal data.
- No host changes: the installed acm stays `0.1.0-pre.2`; do not touch `~/.acm`, `~/.codex`, `~/.claude`, `~/.gemini`, `~/.grok`, or shell startup files; no real clients. No git operations, tags, or pushes.

## Summary

Round 11 closed the fixable parts of operations gaps G1-G4 and G7 and the `Usage: acm` line without a release. The updater ties its identity to the running executable on Linux, reports retained recovery and failed rollback publication, and names the formal release on stable. Both installers share the updater's lock, survive interruption, bound every download with separate metadata and asset budgets, keep `acm.old` on repair, and bind GitHub access to github.com. The rollback, state restore, and uninstall runbooks check the binary and lock before moving state. Releases repair incomplete drafts, resume after a lost publish response, compute Latest from the published formal releases, and publish package metadata only with verified hashes. `client update` reports unreadable versions and exits 1, stages npm privately with a deadline and process-group cleanup, keeps npm output out of diagnostics, accepts exact SemVer only, and checks launcher containment at install and launch. Three five-reviewer reviews all returned "blocks launch"; the final offline image checks passed and the solo run met all 69 targets. Operations stays L1 pending G6.

## Key Decisions

- Review 1 (A1-A20): fixed A1-A19 (token scope and curl floor, startup identity snapshot, private npm staging, Scoop version checks, per-tag concurrency, `client update` exit rule, lock before selection, locked README blocks, named PowerShell backup, Windows bootstrap policy, exact `state.tar` manifest, measuring the tagged commit, kill-layout text, recovery JSON, Homebrew docs, directory fsync, mkdir lock without `flock`, PowerShell total deadline, doc fixes). Deferred A20 (committed installer harness).
- Review 2 (B1-B29): fixed B2-B15 and B17-B29 (legacy lock refusal without `flock`, authenticated REST Latest, launcher writes before the `current` commit, resumable publication, npm deadline, launcher containment, package lookup failures, Homebrew and state-restore runbooks, gh host binding, byte-identical no-op, Windows manual install, read-only `--check`, release ancestry gate, safe `Replace-File`, and the minor items). Deferred B1 (macOS and no-procfs loaded-image identity; needs libproc or a raw syscall) and B16 (native Windows managed clients, a separate feature).
- Review 3 (C1-C26, last allowed): fixed C1-C5 and C7-C26, including the regression from B3 that gave public assets the 15 s metadata deadline, `acm.old` loss on repair of an unrunnable binary, npm stderr in public diagnostics, leftover npm descendants, and symbolic pins. Deferred C6 (start probe of the launcher before activation), because it means running the real client at install time. No fourth review; the C fixes were accepted on tests and Orchestrator spot checks.
- Rejected adding Perl to `install.sh`; release JSON is parsed with a POSIX awk tokenizer.
- Operations stays L1: the L2 saved-channel upgrade needs the live G6 drill.

## Changes

- `internal/core/upgrade.go`, `internal/core/client.go`, `internal/core/client_fetch.go`, new `internal/core/client_fetch_unix.go`, `client_fetch_other.go`, `client_version.go`, and `switch_lock_*.go`: identity snapshot, recovery, rollback JSON, install lock, npm staging and process control, SemVer pins, launcher containment.
- `internal/cli/cli.go`, `command.go`, `command_run.go`, `diag.go`, `jsonout.go`: usage line, recovery and rollback output, client update exit rule, retry advice, read-only `--check`.
- `install.sh`, `install.ps1`: shared lock, interruption safety, release selection, bounded downloads, repair handling, host binding.
- `deploy/publish-release.sh`, `deploy/publish-package.sh`, `.github/workflows/release.yml`: draft repair, resumable publication, Latest from inventory, verified package hashes, per-tag queues, job deadlines.
- `README.md`: install, rollback, restore, uninstall, package-manager, release, and JSON contract text.
- `internal/performance/upgrade.go` and tests in `internal/cli` and `internal/core`, including new `client_update_linux_test.go` and `client_fetch_linux_test.go`.
- `docs/readiness.md`: round 11 evidence, open gaps with targets, `## Next round`, r11 History row.

## Notes

- Out of scope: G5 (signed provenance, user decision) and G6 (needs two releases).
- Deferred with targets in the scorecard: B1, B16, C6, A20. PowerShell, Homebrew, Scoop, and hosted Actions were checked with stand-ins only.
- The first launch of review 2 hit API rate limits; it was rerun.
- `.ai/skills/` stays untracked on purpose.
