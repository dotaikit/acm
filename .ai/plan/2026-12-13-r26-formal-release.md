# Round 26 — native drills, O6, O9, first formal release
Date: 2026-12-13
Status: in-progress

## Goal

Close the round 25 gates that block the first formal release `v0.1.0`. The user has no Windows machine, so native drills run on GitHub-hosted `windows-latest` and `macos-latest` runners (free for this public repository; user decision 2026-12-13). Also close O6 (loaded executable identity on macOS and systems without procfs, gap G1) and O9 (combined state-and-binary rollback that can be resumed). Then run the formal-release steps in `AGENTS.md`. `0.1.0-pre.14` is the first signed release and is installed on both of the author's machines.

## Acceptance Criteria

### Step A · Native workflow (Worker A)

1. A new `.github/workflows/native.yml` runs only on `workflow_dispatch`, with input `tag` (a published signed release, default `v0.1.0-pre.14`). It has `permissions: contents: read`, uses no secrets and no `release` environment, and has job timeouts. It uses standard hosted runners only.
2. Windows job (`windows-latest`, Windows PowerShell 5.1 via `powershell.exe -NoProfile`, plus `go test ./...` with Go):
   - `deploy/testdata/operations/windows-walk.ps1` passes.
   - `install.ps1` from the tag installs that release into an isolated profile (temporary `USERPROFILE`/`LOCALAPPDATA`/install dir). The installed `acm version` matches the tag. A tampered `checksums.txt` or signature is refused, with the live executable unchanged.
   - `acm upgrade --check --pre` and `-j` exit as documented.
   - The README Windows manual ZIP install and the binary rollback block run as written (extracted from README, not retyped), including the owner and ACL checks.
   - Scoop is installed in the job, then acm is installed from the release's `scoop-acm.json`, rolled back to an earlier signed release's manifest when one exists (otherwise the step states that), and restored. The PATH-resolved `acm version` is checked after each step.
3. macOS job (`macos-latest`):
   - `install.sh` from the tag installs into an isolated HOME and install dir, the version matches, and a tampered manifest is refused.
   - A local tap built from the release's `acm.rb` installs acm with Homebrew, then rolls back and returns, checking the PATH-resolved version each time.
   - The README Unix rollback block runs as written.
4. Each step prints a clear pass or fail line, and the job writes a summary table to `$GITHUB_STEP_SUMMARY`. A failure stops the job. Logs hold no tokens or personal data.
5. The workflow is linted locally (YAML parses, `actionlint` if available offline). Scripts called by the workflow live under `deploy/testdata/native/`. Anything that can run in Linux Docker (`--network=none`) also runs there. Native-only parts are checked by syntax and review, since they first run when the user dispatches the workflow.

5a. Release-time drills (user decision, 2026-12-13): the native drills run inside `.github/workflows/release.yml` on every tag push, as Windows and macOS jobs after `release` that test the just-published tag with the `deploy/testdata/native/` harness. For a formal tag, `packages` and the Latest marking happen only after both native jobs pass; a failed drill leaves packages and Latest untouched and the run red. For a pre-release, a failed drill turns the run red and the README release runbook says to withdraw it and ship the next pre-release. `native.yml` keeps only `workflow_dispatch` (manual re-test of a published tag once it is on `main`); the `push` trigger is removed. Manual `workflow_dispatch` package retries in `release.yml` keep working. Release fixtures and `actionlint` cover the new job order.

### Step B · O6 and O9 (Worker B, after Step A is committed)

6. O6: when the loaded executable's identity cannot be bound to the path (macOS, or Linux without usable procfs), `acm upgrade` either binds to the loaded executable through an OS facility or refuses replacement with a clear message and exit code. It never accepts a path replaced between exec and initialization. A native-style test replaces the path before initialization and checks zero release requests and that the live and rollback bytes are preserved. On macOS this runs in the native workflow's macOS job.
7. O9: the combined state-and-binary rollback (README Unix and Windows blocks) can be resumed. An interruption at any step (after a state move, after the binary swap, before cleanup) leaves a recorded journal. Rerunning the same block finishes or reverses the rollback without the user editing variables. Linux fixtures inject a failure at each step. The Windows path is added to the native workflow.
8. Gates: Docker suite `--network=none`, race, vet, gofmt, five cross-builds, offline walkthrough replays, host `go test ./...` with a temporary HOME.

### Step C · Release (Orchestrator and user)

9. The user dispatches `native.yml` on the latest signed pre-release after Steps A and B, and both jobs pass. A solo performance run passes and its gate record matches the tag commit.
10. `docs/readiness.md` gets a round 26 History row and re-dated operations evidence. Native drills are recorded as GitHub-hosted runners (admin user, clean VM).
11. Squash-merge per `AGENTS.md`: `dotai snapshot`, archive `archive/v0.1.0`, squash to `main`, delete `dev`. `deploy/withdrawn-versions.txt` lands on `main` with it. The user tags `v0.1.0` and pushes. Afterwards, check Latest, both package jobs, the public tap and bucket, and the public bootstrap from `main`.

## Progress

- Step A done (2026-12-13): `.github/workflows/native.yml` and `deploy/testdata/native/`, checked offline (Docker suite, helper tests, actionlint, PowerShell parser, operations replay). GitHub only dispatches workflows present on `main`, so the drills move into `release.yml` (criterion 5a) and run on the next tag; `main` stays untouched until the squash merge.
- Criterion 5a done (2026-12-13): `release.yml` runs `windows` and `macos` after `release`; a new `latest` job promotes a formal tag only after both pass, and `packages` follows `latest`. Initial formal publication no longer sets Latest. `native.yml` is dispatch-only. Offline release and operations replays, Docker suite, race, vet, gofmt, and actionlint passed (actionlint 1.7.9 does not know `concurrency.queue`; that diagnostic is suppressed). First hosted run: the next pre-release tag.

- Windows drill removed (user decision, 2026-12-15): after pre.15–pre.20 the hosted Windows job never went green, so `release.yml` and `native.yml` drop it, `deploy/testdata/native/windows.ps1` is deleted, and Latest and packages wait only for the macOS drill. Criterion 2 and the Windows parts of 5a, 7, and 9 are dropped; native PowerShell 5.1 and Scoop stay unverified in `docs/readiness.md`. The macOS drill passed on `v0.1.0-pre.20`.
- All native drills removed (user decision, 2026-12-15): `release.yml` drops the macOS job, `native.yml` and `deploy/testdata/native/` are deleted, and Latest follows the release job directly. Criteria 1–5a and 9 are dropped. The operations walks check versions with a small shell script instead of the drill helper.

## Notes

- Hosted rehearsal by a second operator remains open unless the user names one. Record it as the L4 gap and do not block on it (to confirm with the user at Step C).
- Tags, pushes, and workflow dispatches are the user's steps.
