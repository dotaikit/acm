# Round 26 — O6, O9, first formal release
Date: 2026-12-13
Status: in-progress

## Goal

Close the round 25 gates that block the first formal release `v0.1.0`. Close O6 (loaded executable identity on macOS and systems without procfs, gap G1) and O9 (combined state-and-binary rollback that can be resumed). Then run the formal-release steps in `AGENTS.md`. `0.1.0-pre.14` is the first signed release and is installed on both of the author's machines.

## Acceptance Criteria

### Step A · Native drills — dropped

The hosted native drills were built, then removed on 2026-12-15 (user decision); see Progress.

### Step B · O6 and O9 (Worker B)

6. O6: when the loaded executable's identity cannot be bound to the path (macOS, or Linux without usable procfs), `acm upgrade` either binds to the loaded executable through an OS facility or refuses replacement with a clear message and exit code. It never accepts a path replaced between exec and initialization. A native-style test replaces the path before initialization and checks zero release requests and that the live and rollback bytes are preserved.
7. O9: the combined state-and-binary rollback (README Unix and Windows blocks) can be resumed. An interruption at any step (after a state move, after the binary swap, before cleanup) leaves a recorded journal. Rerunning the same block finishes or reverses the rollback without the user editing variables. Linux fixtures inject a failure at each step.
8. Gates: Docker suite `--network=none`, race, vet, gofmt, five cross-builds, offline walkthrough replays, host `go test ./...` with a temporary HOME.

### Step C · Release (Orchestrator and user)

9. A solo performance run passes and its gate record matches the tag commit.
10. `docs/readiness.md` gets a round 26 History row and re-dated operations evidence. Native installs, Homebrew, and Scoop stay recorded as unverified.
11. Squash-merge per `AGENTS.md`: `dotai snapshot`, archive `archive/v0.1.0`, squash to `main`, delete `dev`. The user tags `v0.1.0` and pushes. Afterwards, check Latest, both package jobs, the public tap and bucket, and the public bootstrap from `main`.

## Progress

- Step A done (2026-12-13): `.github/workflows/native.yml` and `deploy/testdata/native/`, checked offline (Docker suite, helper tests, actionlint, PowerShell parser, operations replay). GitHub only dispatches workflows present on `main`, so the drills move into `release.yml` (criterion 5a) and run on the next tag; `main` stays untouched until the squash merge.
- Criterion 5a done (2026-12-13): `release.yml` runs `windows` and `macos` after `release`; a new `latest` job promotes a formal tag only after both pass, and `packages` follows `latest`. Initial formal publication no longer sets Latest. `native.yml` is dispatch-only. Offline release and operations replays, Docker suite, race, vet, gofmt, and actionlint passed (actionlint 1.7.9 does not know `concurrency.queue`; that diagnostic is suppressed). First hosted run: the next pre-release tag.

- Windows drill removed (user decision, 2026-12-15): after pre.15–pre.20 the hosted Windows job never went green, so `release.yml` and `native.yml` drop it, `deploy/testdata/native/windows.ps1` is deleted, and Latest and packages wait only for the macOS drill. Criterion 2 and the Windows parts of 5a, 7, and 9 are dropped; native PowerShell 5.1 and Scoop stay unverified in `docs/readiness.md`. The macOS drill passed on `v0.1.0-pre.20`.
- All native drills removed (user decision, 2026-12-15): `release.yml` drops the macOS job, `native.yml` and `deploy/testdata/native/` are deleted, and Latest follows the release job directly. Criteria 1–5a and 9 are dropped. The operations walks check versions with a small shell script instead of the drill helper.

## Notes

- Hosted rehearsal by a second operator remains open unless the user names one. Record it as the L4 gap and do not block on it (to confirm with the user at Step C).
- Tags, pushes, and workflow dispatches are the user's steps.
