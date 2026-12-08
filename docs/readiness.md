# acm maturity scorecard

Last updated 2026-12-06 (round 6 performance). Confirmed on 2026-12-06: the target for all seven dimensions is L4.

The product as a whole is L1. Performance reached L1 in round 6. The other six dimensions keep the L1 from round 5.

## Round 5 environment

| Item | Value |
| --- | --- |
| Machine | development machine, x86_64 Linux |
| Branch | `dev`, HEAD `6127945` (2026-12-06 12:58:09 +0800, Merge saved configs by key) |
| Installed binary | `acm version` reported `acm 0.1.0-pre.5 (commit 75a5dd8+local, built 2026-12-06T03:29:29Z)`, a local build from round 2, older than HEAD `6127945` |
| Test image | `acm-switch-test`, created 2026-12-06T13:41:01+08:00, Go 1.22.12, image `HOME=/home/acm` |
| Host Go | 1.26.1, version query only |
| Docker | server |

The 81 `.go` files and `go.mod` in the image were checked SHA-256 against the same paths at HEAD. All 82 files match. The test container has no network and uses its own temporary directory and test fixtures.

## Round 5 dev workspace

`dev` points at `6127945`. When the audit started, tracked files had no staged or unstaged changes. The image was built from `Dockerfile.test`, `go.mod`, `cmd/`, and `internal/` exported from that commit, and the matching Go files in the workspace also match HEAD. Round 5 commands and results are in `.ai/tmp/evidence-r5-readiness-refresh.md`.

## Level definitions

| Level | Meaning |
| --- | --- |
| L1 | Prototype. Only the happy path, and it has been verified |
| L2 | Usable on the author's machine. The main failure modes are known and written down |
| L3 | Another user can complete the core path. Automated tests cover the core path. Known gaps are written down. The original definition's "a proxy address on a lab network" does not apply to acm |
| L4 | Shippable as a commercial product. Failure modes are handled and measured against written targets. Someone other than the author can operate it |
| L5 | Mature. Measured continuously, regressions are caught automatically, and capacity and cost are planned |

A level is recorded only when every applicable check for that level has evidence from the same day. A check with no evidence is written as not measured. Do not estimate a number. A planned `acm ui` is not a reason to raise features or ux.

## features

**Current L1. Target L4, confirmed on 2026-12-06.**

The core path includes installing acm, installing Codex, Claude, Gemini, and Grok into `~/.acm/clients`, importing or creating an account, merging saved config by key on switch, and viewing and editing saved accounts. acm announces a new version and blocks client self-update, `acm upgrade` upgrades on an explicit channel, and the interactive shim hands the terminal back after exit and suspend.

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | Image tests cover client install staying inside the acm prefix, account create for all four clients leaving live files unchanged, a switch keeping framework fields that are not in the snapshot (permissions, hooks, sandbox, MCP), show not printing secrets, a new version announced and not installed, client self-update turned off at launch, `--pre` not writing the channel file, and the terminal restoring echo after exit and suspend | Met. Install, create, and channel are `TestManagedClientInstallStaysInsideAcmPrefix`, `TestSwitchCreateWritesAccountWithoutTouchingLive`, and `TestUpgradeChannelFlagDoesNotSave`. The rest are in the quality, security, and reliability tests |
| L1 | The CLI reports `acm ui` as an unknown command | Met. `acm ui` built from HEAD inside the container exits 2 |
| L2 | The author, with the acm installed on this machine, installs a client, imports or creates, switches, views, and edits | Not measured |
| L3 | Automated tests cover the core path above and the gaps are in this file; another user completes the same path independently | Tests partly met. Another user not measured. L3 not met |
| L4 | Failure modes are handled against written targets, and someone other than the author can operate it | Not met |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met |

Gaps:

- There is no Web UI. Boundaries that are confirmed and not implemented this round are at the end of this file.
- The host core path was not rerun this round, and the installed binary is not the source tree in the image.
- A real client download was not run. The install test uses a stand-in fetch function.
- There is no record of a second user.

## quality

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | After a switch, account fields become the selected account, and framework fields not in the snapshot, such as permissions, hooks, sandbox, and MCP, stay on the live files | Met. `TestSwitchKeepsDotaiFrameworkFields`, `TestSwitchGeminiKeepsFrameworkAndReplacesAccount`, `TestSwitchGrokKeepsPermissionAndReplacesAuth` |
| L1 | Creating an account does not change live files; incomplete input is refused; an incompatible Codex switch is refused before any write | Met. `TestSwitchCreateWritesAccountWithoutTouchingLive`, `TestSwitchCreateRejectsIncompleteInput`, `TestCodexSwitchRejectsIncompatibleBeforeWriting` |
| L1 | show output does not contain the secret the test planted, and it shows whether a secret is set | Met. `TestSwitchShowHidesSecrets` |
| L1 | Claude is compared by account identity. A sparse patch does not match live files that have a secret. Several accounts with the same identity are disambiguated with `active.json` | Met. `TestClaudeIdentityIgnoresSparsePatch`, `TestClaudeAPIKeyHelperIsIdentity`, `TestDuplicateAccountUsesActiveRecord` |
| L1 | A Claude switch follows `settings.json` in the snapshot and rewrites a conflicting old patch first | Met. `TestClaudeSwitchRewritesConflictingPatchFromSettings` |
| L1 | Compare the target snapshot, the last applied baseline, and the live files by key. On a conflict, stop first. After cancel, the whole switch writes nothing to the live files | Met. `TestBaselineStaysWhenSnapshotChanges`, `TestThreeWaySwitchKeepsLiveOrStops`, `TestSwitchDiffApplyAndConflictConfirm`. The container Codex fixture also compared SHA-256 of every file before and after cancel |
| L2 | One real switch on the author's machine matches the rules above, and the main failure modes come from that machine | Not measured |
| L3 | Core correctness has automated tests, known gaps are written down, and another user gets the same result | Tests partly met. Another user not measured |
| L4 | Failure modes are handled and measured against written targets | Not met. There is no written quality target |
| L5 | Measured continuously, regressions caught automatically | Not met |

Gaps include real account switch, import, and edit on the host, and `acm list` built from HEAD.

## reliability

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | `docker run --rm --network=none acm-switch-test` exits 0 | Met. `acm/internal/cli` 0.148s, `acm/internal/core` 1.271s, `acm/cmd/acm` has no test files |
| L1 | `go test -race ./...` in the same image exits 0 | Met. cli 1.222s, core 7.463s, no data race reported |
| L1 | The terminal restores echo after the child exits; while the child is suspended, acm hands the terminal back and restores echo for the suspend | Met. `TestRunAttachedRestoresEchoAndModes`, `TestRunAttachedRestoresTerminalWhileClientIsStopped` |
| L1 | Upgrade refuses to write on a checksum mismatch; a failed schema fetch keeps the last usable copy; `use` / `restore` take a safe backup first | Met. `TestUpgradeRejectsChecksumMismatch`, `TestSchemaUpdateKeepsLastGoodCopyWhenFetchFails`, `TestRunUseBacksUpAndReplacesDefault`, `TestRunRestoreBacksUpCurrentAndRestoresBackup` |
| L1 | When a Claude account file is damaged or unreadable, status and switch both fail and do not write `active.json` | Met. `TestAccountReadErrorsFailWithoutActiveRecord`, and a CLI check in the container confirmed both commands exit 1 on damaged JSON |
| L1 | When a Codex switch fails on the config, `.mode`, or `active.json` write path, it restores live `auth.json`, `config.toml`, and `.mode` | Met. `TestCodexSwitchRestoresFilesAfterAuthWrite` |
| L1 | When the target snapshot lacks a whole file, only Gemini `oauth_creds.json` or Grok `auth.json` is removed, and only after a backup | Met. `TestGeminiSwitchKeepsRemovedOAuthInBackup`, `TestSwitchRemovesOnlySessionCredentialsWhenFileIsAbsent`, `TestSwitchGrokKeepsPermissionAndReplacesAuth`. Both temporary configs checked that a failed backup blocks the delete and that a successful backup can recover the original file |
| L2 | On the author's machine, a failed upgrade or client update leaves a previous copy that can still be used | Not measured |
| L2 | After a restart, use can continue without a manual repair | Not measured |
| L3 | The core path has automated tests, known gaps are written down, and another user can reproduce them | Tests partly met. Restart and real failure recovery not measured |
| L4 | Failure modes are handled against written targets, and someone other than the author can operate it | Not met |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met. `-race` was run only once |

Gaps: no boot-time start test, no real upgrade rollback, and no log sample after a crash or power loss. The default image command does not include `-race`; this round ran it once extra.

## security

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | Test output of show and of current / doctor does not contain the planted secret, and only reports set, unset, or a marker such as `<secret>` | Met. `TestSwitchShowHidesSecrets`, `TestCodexEnvOverlayFeedsPlanWithoutPrintingSecrets`, `TestRunCurrentReportsUnmanagedEnvRedacted`, `TestRunDoctorReportsUnmanagedEnvRedacted` |
| L1 | show, edit, diff, and list output related to switch hide secrets. When a damaged config raises an error, status and switch output also hide the fixture secret and the config body | Met. When a secret assertion in `TestSwitchShowAndEditCommands` fails, it reports only the exit code and the field name. `TestSwitchDiffListsTrackedAndUntrackedWithoutSecrets` covers diff and list. The damaged-Claude-config CLI case checked stdout and stderr |
| L1 | Upgrade refuses to install on a checksum mismatch | Met. `TestUpgradeRejectsChecksumMismatch` |
| L1 | Client install writes under the acm prefix, does not change stand-in system binaries, and npm arguments do not include a global install | Met. `TestManagedClientInstallStaysInsideAcmPrefix`, `TestNPMPrefixArgsStayInsideAcmPrefix` |
| L1 | Client self-update is turned off, and a newer version only prints a notice | Met. `TestManagedLaunchDisablesClientSelfUpdate`, `TestClientPromptReportsNewerVersionWithoutInstalling` |
| L2 | On the author's machine, permissions of saved account files, the channel file, and the rollback script have been checked, and the check record does not contain config bodies | Not measured |
| L3 | Core security paths have automated tests, and known gaps are written down | Tests partly met. Signatures, host permissions, and an independent operator not measured |
| L4 | Updates are signed, and someone other than the author can follow the written steps without pasting a secret into a conversation | Not met. Release artifacts have SHA-256, and tests and the install script check the checksum. There is no signature evidence |
| L5 | Measured continuously, regressions caught automatically | Not met |

Account writes use mode `0600`. This round did not record the actual file mode in test output or on the host, so the permission check stays not measured. There is no Web UI, so there is no Web login, CSRF, or listen address to measure.

Gaps include update signatures, host file permissions, and repository history. The output scope that was checked is the container tests in the table above and the damaged-config cases. Some other test failure branches still print captured stdout and stderr.

## ux

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | An unknown command gives one sentence and points at `acm help`; `acm help` exits 0 | Met. Inside the container, `acm ui` exits 2 and stderr says the command is unknown and points at `acm help`. `acm help` exits 0 |
| L1 | Non-interactive create exits 1 when the client is not installed and says it is not installed; interactive create asks for the missing fields; color is applied only to terminal output | Met. `TestSwitchCreateRequiresInstalledClient`, `TestSwitchCreatePromptsForAccountFields`, `TestRunListColorsOnlyForTerminal` |
| L1 | After an interactive client exits or is suspended, terminal echo comes back | Met. See the two terminal tests under reliability |
| L2 | The author completes the core path on this machine without reading source, and the main unclear errors are listed | Not measured |
| L3 | Another user completes the CLI core path without asking the author; gaps are written down | Not measured |
| L4 | Someone other than the author can operate it, the next step on failure is plain language, and desktop and narrow screens are both checked | Not met. There is no Web UI and no narrow screen |
| L5 | Measured continuously, regressions caught automatically | Not met |

The planned pages only do status, switch, import, and create, and that does not raise ux above L1. There was no page to walk this round.

## performance

**Current L1. Target L4, confirmed on 2026-12-06.**

Measured on 2026-12-06 15:38:32–15:40:32 (+08:00), after the second review's fixes in round 6. Development machine, x86_64 Linux, 8 physical cores and 8 logical CPUs. Container CPU set `0-7`, no CPU quota, go1.22.12 linux/amd64. The image was built from `Dockerfile.test` (`082024d73bca`). Timings and tests used the same source (file SHA-256 list `dd6c51c3e61e`). The full image, source checksums, and raw samples are in [round 6 performance evidence](performance/round-6.md).

Rerun with the following commands from the repository root. The timer builds acm at synthetic version `0.1.0`, with a temporary HOME, stand-in clients, and an HTTPS fixture inside the container.

```sh
(
set -e
perf_dir=$(mktemp -d /tmp/acm-performance.XXXXXXXX)
mkdir -p "$perf_dir/docker" "$perf_dir/home" "$perf_dir/context"
cp Dockerfile.test go.mod "$perf_dir/context/"
cp -R cmd internal "$perf_dir/context/"
export DOCKER_CONFIG="$perf_dir/docker" HOME="$perf_dir/home"
docker build --network=none -f "$perf_dir/context/Dockerfile.test" \
  -t acm-r6-performance-fixes2:test "$perf_dir/context"
perf_image=$(docker image inspect --format '{{.Id}}' acm-r6-performance-fixes2:test)
docker run --rm --init --network=none -e HOME=/tmp/acm-home \
  -e DOCKER_CONFIG=/tmp/acm-docker-config --entrypoint bash "$perf_image" -c '
  set -e
  mkdir -p "$HOME" "$DOCKER_CONFIG"
  export GOTOOLCHAIN=local GOPROXY=off
  go run ./internal/performance'
)
```

### Local commands and upgrade

25 serial samples each, from starting the child until it exits and its output is collected. The larger HOME has 20 accounts for each of four clients, and each client was switched 19 times beforehand to build backup history. Outside the timed interval, the active account and the live model, credentials, and framework fields were checked after a switch, the saved model and credentials were checked after create, and the temporary HOME was checked on every conflict cancel and not-installed failure, before and after. Upgrade checksum failure exits 1, gives a staged diagnosis, and checks that the original binary still runs.

The p95 cap for local reads is 100 ms. The user-facing p95 cap for switch, create, and the matching failure paths is 300 ms. The fixture also applies a p95 ≤ 50 ms regression gate to switch, list, diff, show, and create. Numbers and targets in the table are milliseconds. p95 and p99 are nearest rank. The timer exits 1 if any gate is exceeded.

| Path | n | min | median | p95 | p99 | max | Target | Verdict |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |
| acm version | 25 | 0.968 | 1.087 | 3.672 | 7.579 | 7.579 | p95 ≤ 100 | met |
| acm switch diff | 25 | 1.316 | 1.631 | 2.761 | 2.799 | 2.799 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| acm list | 25 | 2.727 | 3.578 | 6.245 | 6.881 | 6.881 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| Codex show | 25 | 1.621 | 1.875 | 5.038 | 5.076 | 5.076 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| Codex switch, no conflict | 25 | 2.312 | 2.671 | 5.874 | 7.701 | 7.701 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Codex conflict cancel | 25 | 1.380 | 1.575 | 4.116 | 4.843 | 4.843 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Codex non-interactive create | 25 | 1.386 | 1.504 | 4.449 | 5.623 | 5.623 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Codex create when not installed | 25 | 0.981 | 1.113 | 2.084 | 5.859 | 5.859 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Claude show | 25 | 1.443 | 1.573 | 3.811 | 4.167 | 4.167 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| Claude switch, no conflict | 25 | 2.036 | 2.216 | 4.997 | 7.359 | 7.359 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Claude conflict cancel | 25 | 1.481 | 1.705 | 3.762 | 4.678 | 4.678 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Claude non-interactive create | 25 | 1.388 | 1.521 | 3.730 | 14.273 | 14.273 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Claude create when not installed | 25 | 1.055 | 1.155 | 2.044 | 3.841 | 3.841 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Gemini show | 25 | 1.586 | 1.787 | 4.422 | 5.831 | 5.831 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| Gemini switch, no conflict | 25 | 2.093 | 2.519 | 5.115 | 7.756 | 7.756 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Gemini conflict cancel | 25 | 1.489 | 1.738 | 5.227 | 6.222 | 6.222 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Gemini non-interactive create | 25 | 1.363 | 1.511 | 2.539 | 2.881 | 2.881 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Gemini create when not installed | 25 | 1.054 | 1.242 | 3.107 | 3.441 | 3.441 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Grok show | 25 | 1.473 | 1.766 | 4.288 | 5.482 | 5.482 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| Grok switch, no conflict | 25 | 1.814 | 1.951 | 3.608 | 3.632 | 3.632 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Grok conflict cancel | 25 | 1.367 | 1.613 | 3.413 | 4.699 | 4.699 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Grok non-interactive create | 25 | 1.306 | 1.541 | 7.430 | 11.235 | 11.235 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| Grok create when not installed | 25 | 1.053 | 1.177 | 1.765 | 3.424 | 3.424 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| larger HOME list | 25 | 15.286 | 18.296 | 24.803 | 38.671 | 38.671 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| larger HOME Codex diff | 25 | 1.579 | 1.655 | 2.097 | 3.746 | 3.746 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| larger HOME Codex switch, no conflict | 25 | 2.733 | 3.002 | 5.257 | 5.894 | 5.894 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| larger HOME Claude diff | 25 | 1.446 | 1.559 | 2.850 | 3.196 | 3.196 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| larger HOME Claude switch, no conflict | 25 | 2.421 | 2.821 | 4.912 | 4.980 | 4.980 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| larger HOME Gemini diff | 25 | 1.510 | 1.707 | 3.151 | 3.287 | 3.287 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| larger HOME Gemini switch, no conflict | 25 | 2.520 | 2.877 | 5.000 | 5.108 | 5.108 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| larger HOME Grok diff | 25 | 1.530 | 1.589 | 1.952 | 3.958 | 3.958 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| larger HOME Grok switch, no conflict | 25 | 2.313 | 2.412 | 3.231 | 3.332 | 3.332 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| acm upgrade --check | 25 | 11.117 | 13.383 | 16.182 | 16.765 | 16.765 | p95 ≤ 1000 | met |
| acm upgrade --yes (checksum mismatch) | 25 | 11.267 | 14.305 | 18.264 | 23.254 | 23.254 | p95 ≤ 300 | met |

### PTY launch

`bin` means the PATH entry that resolves to `~/.acm/bin`, covering the four managed clients. The stand-in checks arguments and PATH inside the client. Claude also checks the self-update environment variables. 100 pairs for each client and cache state. Direct launch and launch through `~/.acm/bin` alternate order, with the same arguments and final client environment.

Entry is measured from the call to the stand-in entry mark. Terminal handback is measured from the stand-in exit mark until the shell receives input and confirms it. Percentiles are of the per-pair difference. A negative value means the direct launch was slower on that pair. Before the shell takes input back, the foreground process group and termios restoration are checked. Fresh-cache entry and terminal handback are both median ≤ 10 ms and p95 ≤ 25 ms. Missing and stale caches are both median ≤ 20 ms and p95 ≤ 50 ms.

The interactive managed shim reads the local notice in the same launch process, saving one CLI call. Codex also starts twice each against an unresponsive stand-in source, an unavailable one, and a recovered one, sharing one direct-launch control. That checks a single request under concurrency, cancel on timeout, backoff after failure, and the notice after recovery. Each cold-start group reaps the notice refresh process outside the timed interval. Ordinary Go tests also cover a bad pin or notice, a symlink and a non-regular lock, version checking, dedup of refresh across 20 stale launches, and recovery after the refresh process ends.

| Path | n | min | median | p95 | p99 | max | Target | Verdict |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |
| Codex source unresponsive · entry | 2 | 4.585 | 4.789 | 4.993 | 4.993 | 4.993 | median ≤ 20, p95 ≤ 50 | met |
| Codex source unavailable · entry | 2 | 4.595 | 7.035 | 9.476 | 9.476 | 9.476 | median ≤ 20, p95 ≤ 50 | met |
| Codex source recovered · entry | 2 | 2.659 | 5.727 | 8.795 | 8.795 | 8.795 | median ≤ 20, p95 ≤ 50 | met |
| Codex `bin` · missing · entry | 100 | 0.832 | 5.236 | 9.164 | 12.151 | 17.880 | median ≤ 20, p95 ≤ 50 | met |
| Codex `bin` · missing · terminal handback | 100 | -2.451 | 2.634 | 6.134 | 8.899 | 10.815 | median ≤ 20, p95 ≤ 50 | met |
| Codex `bin` · stale · entry | 100 | -0.212 | 5.679 | 10.677 | 11.737 | 12.316 | median ≤ 20, p95 ≤ 50 | met |
| Codex `bin` · stale · terminal handback | 100 | -0.740 | 2.708 | 5.671 | 7.320 | 7.708 | median ≤ 20, p95 ≤ 50 | met |
| Codex `bin` · fresh · entry | 100 | -1.434 | 5.035 | 8.859 | 9.485 | 11.628 | median ≤ 10, p95 ≤ 25 | met |
| Codex `bin` · fresh · terminal handback | 100 | -1.734 | 2.715 | 5.100 | 7.451 | 8.191 | median ≤ 10, p95 ≤ 25 | met |
| Claude `bin` · missing · entry | 100 | -7.504 | 6.380 | 12.886 | 22.156 | 22.396 | median ≤ 20, p95 ≤ 50 | met |
| Claude `bin` · missing · terminal handback | 100 | -0.299 | 2.809 | 8.549 | 13.009 | 14.703 | median ≤ 20, p95 ≤ 50 | met |
| Claude `bin` · stale · entry | 100 | 2.232 | 6.868 | 13.889 | 15.163 | 26.311 | median ≤ 20, p95 ≤ 50 | met |
| Claude `bin` · stale · terminal handback | 100 | -8.389 | 2.969 | 7.504 | 13.848 | 18.190 | median ≤ 20, p95 ≤ 50 | met |
| Claude `bin` · fresh · entry | 100 | -0.338 | 4.837 | 10.146 | 12.493 | 13.630 | median ≤ 10, p95 ≤ 25 | met |
| Claude `bin` · fresh · terminal handback | 100 | -3.104 | 2.665 | 5.225 | 6.317 | 6.803 | median ≤ 10, p95 ≤ 25 | met |
| Gemini `bin` · missing · entry | 100 | -0.973 | 5.289 | 10.938 | 12.416 | 12.576 | median ≤ 20, p95 ≤ 50 | met |
| Gemini `bin` · missing · terminal handback | 100 | -3.052 | 2.720 | 5.875 | 6.601 | 8.030 | median ≤ 20, p95 ≤ 50 | met |
| Gemini `bin` · stale · entry | 100 | -0.670 | 5.712 | 10.080 | 12.208 | 13.574 | median ≤ 20, p95 ≤ 50 | met |
| Gemini `bin` · stale · terminal handback | 100 | -3.717 | 2.626 | 5.875 | 8.161 | 8.567 | median ≤ 20, p95 ≤ 50 | met |
| Gemini `bin` · fresh · entry | 100 | -2.865 | 4.621 | 8.362 | 9.115 | 12.404 | median ≤ 10, p95 ≤ 25 | met |
| Gemini `bin` · fresh · terminal handback | 100 | -2.376 | 2.605 | 3.824 | 5.618 | 6.636 | median ≤ 10, p95 ≤ 25 | met |
| Grok `bin` · missing · entry | 100 | -1.660 | 6.478 | 18.429 | 36.338 | 41.520 | median ≤ 20, p95 ≤ 50 | met |
| Grok `bin` · missing · terminal handback | 100 | -3.387 | 3.047 | 7.795 | 14.090 | 17.517 | median ≤ 20, p95 ≤ 50 | met |
| Grok `bin` · stale · entry | 100 | -5.663 | 6.461 | 14.307 | 17.545 | 20.789 | median ≤ 20, p95 ≤ 50 | met |
| Grok `bin` · stale · terminal handback | 100 | -2.221 | 3.018 | 8.499 | 12.565 | 38.894 | median ≤ 20, p95 ≤ 50 | met |
| Grok `bin` · fresh · entry | 100 | 0.643 | 4.570 | 7.524 | 10.515 | 12.115 | median ≤ 10, p95 ≤ 25 | met |
| Grok `bin` · fresh · terminal handback | 100 | -1.536 | 2.632 | 4.729 | 5.949 | 12.865 | median ≤ 10, p95 ≤ 25 | met |

### Upgrade wait probes

The release query shares a 10 s deadline and shows query status on stderr after 1 s. Checksum and archive downloads share a 30 s deadline, and each file exits after 5 s with no progress. A file download in an interactive terminal shows the file name after 1 s. The checksum is capped at 1 MiB. The archive is capped at 64 MiB and written to a temporary file. The unpacked executable is capped at 64 MiB. The tar total unpack read cap is 96 MiB.

The later-page fixture returns 100 records on the first page after 2 s. The archive-body wait probe sends one more chunk 1 s after the first chunk, which checks that the no-progress timer resets. Each of the four probes runs once and checks exit 1, a staged diagnosis, the next step, and that the original binary still runs. The first output of a download probe is the version query result.

| Path | n | min | median | p95 | p99 | max | Target | Verdict |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |
| later page · total | 1 | 10001.810 | 10001.810 | 10001.810 | 10001.810 | 10001.810 | p95 ≤ 11000 | met |
| later page · first output | 1 | 1001.801 | 1001.801 | 1001.801 | 1001.801 | 1001.801 | p95 ≤ 1500 | met |
| latest · total | 1 | 10010.467 | 10010.467 | 10010.467 | 10010.467 | 10010.467 | p95 ≤ 11000 | met |
| latest · first output | 1 | 1001.560 | 1001.560 | 1001.560 | 1001.560 | 1001.560 | p95 ≤ 1500 | met |
| checksum body · total | 1 | 5020.444 | 5020.444 | 5020.444 | 5020.444 | 5020.444 | p95 ≤ 6000 | met |
| checksum body · first output | 1 | 12.835 | 12.835 | 12.835 | 12.835 | 12.835 | p95 ≤ 1000 | met |
| archive body · total | 1 | 6024.520 | 6024.520 | 6024.520 | 6024.520 | 6024.520 | p95 ≤ 7000 | met |
| archive body · first output | 1 | 21.810 | 21.810 | 21.810 | 21.810 | 21.810 | p95 ≤ 1000 | met |

Ordinary Go tests in the same image cover a steady trickle, a checksum response over the cap, a chunked archive over the cap, and an unpacked binary over the cap. The four fixtures took 30.033 s, 0.946 ms, 303.884 ms, and 4.278 ms. Each exited 1, reported the failure stage, and left the original binary runnable. The terminal notice for a slow download that still finishes appeared 1.005 s (checksum) and 2.606 s (archive) after the call, install finished at 3.208 s, and both the new version and the backup were runnable. When the stderr pipe filled, the later-page request was cancelled and the command exited 1 after 10.111 s. Full output is in [test evidence](performance/round-6.md#probe-and-test-output).

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | In the stated container and fixtures, sample each core command at least 20 times. Read p95 ≤ 100 ms, switch and non-interactive create p95 ≤ 300 ms, local upgrade check p95 ≤ 1,000 ms. In both HOMEs, the applicable switch, list, diff, show, and create fixture p95 ≤ 50 ms | Met. 25 runs each |
| L2 | The author remeasures with the acm installed on this machine. Read p95 ≤ 100 ms. Switch, create, create when not installed, and checksum failure p95 ≤ 300 ms. Check that a real client reads the account after the switch, and record total time from switch until it is usable | Not measured |
| L3 | An independent operator remeasures, at least 20 times per core command and at least 100 pairs per managed client's `~/.acm/bin` entry and cache state. Fresh cache median ≤ 10 ms and p95 ≤ 25 ms. Missing and stale cache median ≤ 20 ms and p95 ≤ 50 ms. Record p99 and check terminal handback | Container fixtures and tests met. Independent operator not measured |
| L4 | An independent operator checks failures. An upgrade query with no response prompts within ≤ 1.5 s, and exits within ≤ 11 s with stderr backpressure. A download cancels after 5 s with no progress on one segment, or 30 s total for both files. Not installed, checksum failure, and conflict cancel p95 ≤ 300 ms. Check the original version or the live state | Container fixtures and tests met. Independent operator and a real release source not measured |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met |

### Review gaps

- P8 / Q2 · A fixture regression gate was added. Total time until a real client reads the new account and is usable is an L2 remeasure gap on this machine.
- P9 · The installed version on the author's machine, a real client, and an independent operator are not measured.
- P10 · Release artifacts have no separate signature check.
- P11 · Self-update replace and rollback have a concurrency window. Handling of a failed rollback is still to be checked.
- P14 · Explicit managed-client install and batch update have no shared cancel boundary, and updates run one at a time.
- P15 · Conflict cancel still covers the EOF path. EOF's exit meaning, and prompt and cancel time under a PTY, are still to be checked.
- P17 · Time for a real release source, a real import, a first install, and a successful upgrade is not measured.
- Q8 · Artifact URLs still accept plaintext HTTP. Redirect limits stay with P10 for the security round.
- Q9 · Client install and update have no cancel boundary, batch update is serial, and version `unknown` is not an error. Left for the reliability round.
- R1 · `runUpgrade` reads `~/.acm/update.json` with no size cap before timing. A FIFO hangs with no message, and an oversized file uses memory. The suggested `acm upgrade channel pre` fix would also hang on the same FIFO. Left as the first reliability item next round: cap the size, read only a regular file, and make the fix an atomic replace.
- R2 · With a fresh cache, the update notice writes stderr synchronously, so a paused terminal or backpressure stalls client launch. A pipe on stdin plus a terminal on stderr makes the shim take a separate `acm client prompt` process. Left for the reliability round: a time limit on the notice write, best effort, and a timing of the mixed I/O path.
- R3 · A failed refresh write (for example the notice path is a directory) is ignored, so every later launch starts another refresh process and sends another request. Left for the reliability round. Backoff is separate from publish.
- R4 · An oversized response, a temporary-file or disk write failure, and rate limiting are all treated as a network problem, with the notice "check the network and retry". The retry notice drops `--check` and `--pre`. Left for the ux round. Keep the failure category and the original command intent.
- R5 · `versionLess` compares only `major.minor.patch`, so a user on a pre-release does not get the notice or the update for a stable release. Left for the quality round. Compare by SemVer precedence.
- R6 · The replace window in `replaceExecutable`, same as P11. Left for the reliability round.
- R7 · A checksum match that is not an executable for this platform is still replaced. Left for the security round, together with P10 and Q8.
- R8 · The timer keeps all child output in memory, and in a cold-start pair the direct launch begins before the refresh process is reaped. Left for the next performance round.
- R9 · The release check runs only `go test ./...`. It does not run the timer or its failure probes. Left for the operations round.
- R10 · There is no time from switch until a real client is usable, no data for the installed version on the author's machine, and no remeasure by an independent operator. Same as P9. Left for L2 (after the installed acm binary is updated) and L3.
- R11 · `acm client list` runs `zsh -ic` four times in series with no timeout, and a batch update prints only at the end. Left for the reliability round, with P14 and Q9.

## operations

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-06 |
| --- | --- | --- |
| L1 | The acm installed on this machine can answer `version` and `help` | Host `version` exited 0 this round. See the environment table. The host `help` record is from round 0. Round 5 `help` passed inside the container using HEAD |
| L1 | Image tests cover: install only when the checksum is correct, refuse a bad checksum, require confirmation, a package-manager install only prints the package-manager command, the channel is saved only by an explicit `upgrade channel`, and Windows self-update returns unsupported | Met. `TestUpgradeInstallsVerifiedArchive`, `TestUpgradeRejectsChecksumMismatch`, `TestRunUpgradeRequiresConfirmation`, `TestRunUpgradePackageManagedInstallPrintsCommand`, `TestUpgradeChannelFlagDoesNotSave`, `TestUpgradeWindowsUnsupportedForInstall` |
| L2 | The author completes one upgrade on this machine on the saved channel, and the old binary still runs if it fails | Not measured |
| L2 | Uninstall, whether a process starts at boot, and how a bad binary is rolled back have all been done on this machine | Not measured |
| L3 | Install, upgrade, and rollback have automated tests, and another user can finish them from the docs | Stand-in server tests of the upgrade logic met. A real install, uninstall, and a second user are not measured |
| L4 | Publish, checksum, and channel rules can be operated by someone other than the author against the written targets | Not met. `.github/workflows/release.yml` builds, runs `go test ./...`, writes SHA-256, and distinguishes a pre-release tag from a formal tag. Nothing was published this round |
| L5 | Measured continuously, capacity and cost planned | Not met |

Gaps: acm replacing itself on Windows is tested as unsupported; real client packages were not downloaded; the rollback script was not run; there is no evidence of release signatures.

## Web boundaries recorded and not implemented this round

- The command is `acm ui`. It listens only on `127.0.0.1`, and the service disappears when the command exits.
- There is no background resident process, and shell startup files are not changed.
- Pages only do what existing commands already do: status, switch, import, and create. Secrets are entered only at create time, are not echoed, and do not enter the address bar.
- Permissions, hooks, and sandbox are not edited. Upgrade only prompts, and installs only after confirmation.

These sentences are boundaries, not verified behavior.

## Next round

The next round should be reliability. First R1, R2, and R3, then P11 / R6, then P14 / Q9 / R11.

Reaching L2 on any dimension requires an update of the installed acm binary.

## History

| Date | Round | Source state | Result |
| --- | --- | --- | --- |
| 2026-12-06 | r0-readiness | `75a5dd8` plus the workspace changes at that time | First scorecard. Six dimensions at L1, performance not measured, product as a whole not rated. Confirmed: the target for all seven dimensions is L4. |
| 2026-12-06 | r1-quality | Plan recorded at `eee6d98` | Switched to account-identity comparison. Default container tests passed. The host `acm list` at that time was not yet this code, so quality is L1. |
| 2026-12-06 | r2-quality-evidence | Plan recorded at `eee6d98` | Identity files inside the image matched the workspace at that time. Default and race tests passed. The host was briefly replaced with the local build of that moment; later the rule became commit first and update only after that was allowed. |
| 2026-12-06 | r3-quality-fixes | `eee6d98` | Claude rewrites a conflicting patch from `settings.json`. Codex restores live files when a later write fails. Related failure assertions hide fixture secrets. Default container tests passed. |
| 2026-12-06 | r4-config-merge | `6127945` | Added config snapshots, a baseline, and a three-way merge by key. On conflict the whole switch writes nothing to the live files. Default container tests passed. |
| 2026-12-06 | r5-readiness-refresh | Verified `6127945` | Rebuilt the image. 82 files match HEAD one by one. Default and race tests passed. Filled in evidence for rounds 1–4. Six dimensions stay L1, performance not measured, product as a whole not rated. |
| 2026-12-06 | r6-performance | After the second review's fixes, source list `dd6c51c3e61e` | PTY, local commands, and upgrade failure probes met the container targets. Performance and the product as a whole are L1. The author's machine and an independent operator are not measured. Three independent reviews in all. The last round recomputed every verdict, and performance stays L1. Remaining issues R1–R11 are deferred. See the performance review gaps. |

Conclusions for rounds 1–3 are taken from the `Summary` of the matching plan. Round 4 follows acceptance items already checked in the plan. Rounds 5–6 follow measured evidence from those rounds.
