# Round 25 — operations review before the formal release
Date: 2026-12-12
Status: done

## Summary

Three five-reviewer operations reviews drove signed releases, a withdrawal policy, an exact-commit performance-gate record, formal-only Homebrew and Scoop packages, bounded installer probes, and a committed offline walkthrough harness; all gates pass, operations stays L2, and O6, O9, the hosted second-operator rehearsal, and the native PowerShell, Homebrew, and Scoop drills move to the round 26 formal release.

---

## Goal

Product-loop round (`.ai/skills/product`) on the `operations` dimension (current L2, target L4), chosen by the user on 2026-12-12 as the step before the first formal release. Gather fresh evidence for install, upgrade, channels, rollback of a bad binary, uninstall, package-manager installs, and the release workflow on the current `dev`; run the five-reviewer expert review; triage with the user; fix the confirmed issues; update `docs/readiness.md`, including the missing round 24 History rows.

## Acceptance Criteria

1. Evidence: an evidence file (kept in `.ai/tmp/`, not cited) records, from the current `dev` build in Docker with `--network=none` and a temporary HOME: the Unix installer and README bootstrap against loopback or fixture assets (checksum accept and refuse, channel selection), `acm upgrade` on both channels including refusal and recovery paths, rollback from `acm.old` and the README rollback, uninstall, Homebrew and Scoop stand-in paths, and the release workflow fixtures (draft repair, formal-tag ancestry, package jobs). Each item has the command, output, and exit code. Also the state of each operations open gap (G1–G5, G7, A20, R15) as evidence shows it today, Docker suite / race / vet / gofmt results, and host load. No personal data.
2. Comparable tools: the closest CLIs that switch AI coding client configs or providers, how they install, update, roll back, and release, with URLs. No invented facts.
3. Review: five fresh read-only Codex reviewers (market, engineering, reliability, security, ux) on the operations focus per the skill template; `git status` unchanged before and after; a reviewer with no structured output is rerun.
4. Triage: every issue has a proposed disposition (fix / rebut / defer) presented to the user; only user-confirmed dispositions are acted on; at most three reviews this round.
5. Fixes: each confirmed fix has its own acceptance criterion added to this plan and is verified in Docker; gates pass (Docker suite with `--network=none`, race, vet, gofmt, five cross-builds, host `go test ./...` with a temporary HOME).
6. Scorecard: `docs/readiness.md` gets the round 24 History rows (Mac verification of pre.12 and its fixes), the round 25 History row, operations criteria re-dated with this round's evidence, deferred issues as gaps with target rounds, and an updated `## Next round`. A level rises only when every criterion of the new level has evidence dated this round.

### Review 1 dispositions (confirmed by the user, 2026-12-12)

All five reviewers judged operations to block launch. Fixes:

7. O1 · Package-managed previews. Homebrew and Scoop ship formal releases only (user rule). On a package-managed install, `upgrade --pre` and a saved `pre` channel never look up or announce a preview; text and `-j` say the install method gets formal releases only, show the formal status and the manager command, and point to the standalone installer for previews. README states the rule. Tests for both managers, one-shot and saved `pre`.
8. O2 · Package publication. A formal package job fails when its credential is missing; the release run reports publication status per manager; a manual retry can rebuild and verify the package metadata from the tag's release assets without the original Actions artifact. Fixture tests for missing credential, one manager failing, and retry without the artifact.
9. O3 · Gate binding. Formal publication refuses unless a passing performance-gate record exists for the exact tagged commit; README documents how the record is produced. Fixture tests: missing, failing, and other-commit records block; a passing record publishes.
10. O4 · Withdrawal. A committed withdrawn-version list is honoured by Latest reconciliation, both updater channels, the installers, and package publication; a rerun cannot re-promote a withdrawn release. README withdrawal runbook covers both channels, both package feeds, and the first formal release with no predecessor (pinned fallback). Fixture tests for reconciliation, selection on both channels, and installer selection.
11. O5 · Bounded probes. Every executable probe in `install.sh`, `install.ps1`, and the README rollback and lock helpers has a deadline; recovery can take the lock and restore from `acm.old` when the live binary hangs. Docker test with a live binary whose `version` never returns: bounded completion, lock released, restored binary runs, backup bytes kept.
12. O7 · Signed releases. Ed25519 release key: public key embedded in acm and in both installers, private key in the Actions secret `ACM_SIGNING_KEY` (generated by the user). The workflow signs the checksum manifest twice: a raw signature verified by the updater with Go's standard library, and an SSHSIG signature verified by the Unix installer with `ssh-keygen -Y verify` (OpenSSH 8.1+). The PowerShell installer verifies with a method available on supported Windows (checked and recorded). Order everywhere: signature, version bound in the signed manifest, checksum, then execution. A missing or invalid signature fails closed and changes nothing. Tests use a fixture key: genuine release passes; corrupt bytes, a substituted archive with a matching substituted manifest, a missing signature, and a signature from another key are refused before execution with the live binary and `acm.old` unchanged. README documents the trust root and a manual verification path.
13. O8 · Committed harness. The offline installer, README walkthrough, and release fixtures used for this round's evidence become committed tests that stop on the first failure and assert empty `gofmt -l`.
14. O10 · Manual installs. The Unix manual-install block checks the destination's owner and mode before executing the candidate; the Windows manual block documents the ACL check. Fixture test for a shared Unix directory.
15. Minors m1–m8: selected-channel version and pinned-install pointer when the installed preview is newer than the saved stable; uninstall covers `acm@<version>`, `acm-rollback`, and a state-only block for package installs; custom-path uninstall honours `ACM_INSTALL_DIR`; Windows uninstall takes the install lock; invalid `ACM_CHANNEL` fails early with the same accepted values on both installers; formal draft promotion sets `--prerelease=false` and reads back draft, pre-release, and Latest; README offline entry for the Windows manual install and a Homebrew path that current Homebrew accepts; the upgrade prompt shows the executable path and rollback destination.
16. Gates and second review: Docker suite with `--network=none`, race, vet, gofmt, five cross-builds, host `go test ./...` with a temporary HOME; then review 2 by five fresh reviewers with the disposition table.

Deferred (user, 2026-12-12): O6 executable identity on macOS and systems without procfs (gap G1) and O9 resumable combined state-and-binary rollback, to round 26. Hosted rehearsal by a second operator and native PowerShell, Homebrew, and Scoop drills go to the round 26 formal release. p1 (Gemini populated `config use` p95 50.799 ms) is host load; re-measure solo before the formal tag.

User steps: generate the release key and set `ACM_SIGNING_KEY` (public key to the Orchestrator); remove the stale `0.1.20` manifest from the public Scoop bucket and check the tap.

### Review 2 dispositions (confirmed by the user, 2026-12-12)

Review 2: all five still judged operations to block launch. O1, O3, O7, and m1–m8 were judged resolved by most reviewers; the O6, O9, and drill deferrals were accepted; O2, O4, O5, O8, and O10 were judged incomplete; the p1 rebuttal was rejected. Fixes:

17. N1 · Fixture trust root. Offline fixtures and tests inject the fixture signer through a test-only override that does not depend on the committed key's value; a test runs the harness with a non-placeholder committed key.
18. N3 · Stale public feeds. The release runbook checks the public tap and bucket before the first formal tag and gives a recovery path when a feed version sorts above the release. The user cleans both feeds.
19. N4 · Package retry. Package metadata is generated at release time, covered by the signed manifest, and attached to the release; retry republishes those exact verified bytes, independent of the current generator.
20. N5 · Withdrawal timing. The updater and both installers recheck the withdrawal policy immediately before promotion; `upgrade --check` reports an installed withdrawn version with a non-zero exit and the safe version.
21. N6 · Lock without the live binary. Installers and README helpers use a lock that never executes the live binary when `flock` is absent; every probe in install, rollback, and interrupted-recovery steps is bounded. Fixture where `version` succeeds but the lock step hangs.
22. N7 · File-level checks. Manual Unix and Windows blocks check the existing executable's owner and write permissions before executing it; fixture.
23. N8 · Signing authority. The signing job uses the `release` GitHub Environment holding `ACM_SIGNING_KEY` (no deployment tag restriction); preview tags must also descend from `dev` or `main`. No required reviewer and no tag ruleset: only the owner has write access to the repository (user decision, 2026-12-13). README documents the setup, that assumption as the residual risk, and how to add approval, a tag ruleset, or offline signing later.
24. N9 · Reconciliation. Latest reconciliation promotes only tags with a passing gate record and verified signed assets; negative fixtures assert the specific refusal.
25. N10 · Scoop rollback. The README Scoop rollback verifies the manifest against the signed release metadata before `scoop install`.
26. N11 · Examples. Pinned and manual examples name the first signed release as a placeholder and state that unsigned releases cannot use the signed path.
27. N12 · Shadowed PATH. The withdrawal runbook covers package-installed binaries; installers warn when another acm earlier on PATH shadows the installed one.
28. N13 · Global Scoop. A global Scoop install is told `scoop update -g acm`; test.
29. N14–N16 · Minors. `docs/cli.md` documents `requested_channel`, `release_policy`, and `no formal release` (output contract test); package walk uses pipefail and the Scoop stand-in matches real Scoop exit behaviour; installers distinguish missing OpenSSH support from an invalid signature.
30. p1 accepted: re-measure the performance harness solo; if populated Gemini `config use` p95 still exceeds 50 ms, find and fix the cause in this round.
31. Gates as in 16, then review 3 (the last of this round).

N2 (untracked harness) is rebutted: it is committed with this round. User steps add: create the `release` environment with `ACM_SIGNING_KEY`; clean both the tap and the bucket.

### Review 3 follow-up (2026-12-13)

Review 3 was the last of the round. All five still judged operations to block launch, first on the untracked release inputs (closed by this round's commit) and the stale public feeds (cleaned by the Orchestrator on the user's authorization, 2026-12-13). The owner generated the production release key and stored `ACM_SIGNING_KEY` in the `release` environment; the public key replaces the placeholders. The user chose to fix the concrete defects found in review 3 in this round without a fourth review, verified by tests:

32. P1 · Signed candidates only. Channel selection in the updater and both installers skips releases without the signature assets; a known withdrawn installed version stays reported when the later lookup fails.
33. P2 · Rollback copy. Replacing a withdrawn live binary never publishes it as `acm.old`; the existing good backup is kept (updater and both installers).
34. P3 · PowerShell 5.1 arrays. Release metadata parsing enumerates JSON arrays correctly under Windows PowerShell 5.1.
35. P4 · Old executable checks. Before executing an existing binary, the Windows installer refuses explicit write grants to other principals and the Unix installer and README refuse (not repair) group- or world-writable files.
36. P5 · Gate bypass on old ancestors. A formal tag must contain the gated release workflow; tags on ancestors without it are refused.
37. P6 · Homebrew install command uses the fully qualified `dotaikit/tap/acm`.
38. P7 · Scoop. Detection honours configured `root_path` and `global_path`; printed commands refresh the bucket before the scoped update.
39. P8 · Withdrawal in manual paths. Manual install and the Scoop rollback check the withdrawal policy.
40. P9 · Withdrawal recovery. Promoting an already-published predecessor reuses its recorded gate and signed assets without a fresh measurement or rebuild.
41. P10 · First-install uninstall. Uninstall after a fresh standalone install without `flock` or `acm.old` needs no legacy override.
42. Gates as in 16.

## Key Decisions

- Homebrew and Scoop ship formal releases only (user, 2026-12-12).
- Release signing: Ed25519, with a raw signature for the Go updater and an SSHSIG signature for the installers over the same `checksums.txt`. The private key is the `ACM_SIGNING_KEY` secret in the `release` environment; the owner generated it and the public key is embedded in acm and both installers.
- No required reviewer, tag ruleset, or environment tag restriction: only the owner has write access. The README records this as the residual risk (user, 2026-12-13). P5 (a direct tag on a commit before the gated workflow) rests on the same assumption.
- Deferred to round 26: O6, O9, the hosted second-operator rehearsal, and native drills. N2 was rebutted because the harness is committed with this round. p1 was re-measured solo and passed 77 of 77.
- After review 3, the user chose to fix P1–P10 without a fourth review. The stale public tap and bucket entries were removed on the user's authorization.

## Changes

- Signing: `internal/releaseauth/` (manifest and SSHSIG verification, embedded `release.pub`), `deploy/release-sign/`, `.github/workflows/release.yml`.
- Policy and gates: `deploy/withdrawn-versions.txt`, `deploy/release-policy.sh`, `deploy/check-performance-gate.sh`, `deploy/generate-packages.sh`, and the other `deploy/` publish and check scripts.
- Updater and CLI: `internal/core/upgrade.go`, `internal/cli/{cli,command,jsonout}.go`, `internal/performance/`.
- Installers and docs: `install.sh`, `install.ps1`, `README.md`, `docs/cli.md`, `docs/readiness.md`.
- Tests: `internal/releasetest/`, `deploy/testdata/operations/`, upgrade, install, and output contract tests, `Dockerfile.test`.

## Notes

- Host: read-only `acm version` / `acm help` only. Never touch the real `~/.acm` or client directories, never run real clients; replacing the installed acm needs the user's go-ahead.
- Publishing pre.13, tags, pushes, and the hosted formal release are the user's steps and run outside this plan.
