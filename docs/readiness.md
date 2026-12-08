# acm maturity scorecard

Last updated 2026-12-09 (round 9 readiness refresh). Confirmed on 2026-12-06: the target for all seven dimensions is L4.

The product as a whole is L1. All seven dimensions are L1. No level rose this round.

## Round 9 environment

| Item | Value |
| --- | --- |
| Machine | development machine, x86_64 Linux |
| Branch | `dev` at HEAD, 2026-12-08 23:00:00 +0800, subject "Redesign the command line" |
| Installed binary | `acm version` exited 0 and printed `acm 0.1.0-pre.1 (commit 82d6a9850e55de1e093ac13be68caf896397d57a, built 2026-12-08T09:25:11Z)`. It is not a build of HEAD. Host `acm help` exited 0. Its command list is the grammar from before the redesign. |
| Test image | `acm-switch-test`, id `sha256:5f0625a6e17eb037ff7b0be4ed4b37ce63f004e0bbdeec508cd441603a913a78`, created 2026-12-09T01:20:23+08:00, Go 1.22.12 linux/amd64, image `HOME=/home/acm` |
| Docker | `docker build --network=none -f Dockerfile.test -t acm-switch-test` from a copy of `Dockerfile.test`, `go.mod`, `go.sum`, `cmd/`, `internal/`, and `vendor/` |
| SHA-256 | 115 `.go` files and `go.mod` in the image match the same paths at HEAD. Method: SHA-256 of each HEAD blob, compared with SHA-256 of the same relative path in the image. Missing 0, extra 0, mismatch 0. The copied paths had no worktree changes. |
| Recorded timer run | 2026-12-09T01:32:03+08:00 to 2026-12-09T01:33:40+08:00, 97 s, exit 0. Host load average at start 39.65, 41.83, 43.67. At end 39.52, 41.33, 43.32. |
| Second solo timer run | 2026-12-09T01:33:40+08:00 to 2026-12-09T01:35:16+08:00, 96 s, exit 0. Start load 39.52, 41.33, 43.32. End load 39.76, 41.06, 43.04. |

The timer command was `docker run --rm --init --network=none --entrypoint go acm-switch-test run ./internal/performance`. The two runs were sequential. No other container from this image was running during either run. Containers already on the host were left running.

The test container has no network. Command walks used a temporary HOME inside the container. The host `~/.acm` and client directories were not mounted, read, or modified. The installed binary was not replaced.

## Round 9 workspace

`dev` is at the HEAD named above. When the image was built, `go.mod`, `go.sum`, `cmd/`, `internal/`, `vendor/`, and `Dockerfile.test` had no staged or unstaged changes. The image was built from those paths. The Dockerfile does not copy the round plan or `.ai/skills/`.

## Level definitions

| Level | Meaning |
| --- | --- |
| L1 | Prototype. Only the happy path, and it has been verified |
| L2 | Usable on the author's machine. The main failure modes are known and written down |
| L3 | Another user can complete the core path. Automated tests cover the core path. Known gaps are written down. The original definition's "a proxy address on a lab network" is outside acm |
| L4 | Shippable as a commercial product. Failure modes are handled and measured against written targets. Someone other than the author can operate it |
| L5 | Mature. Measured continuously, regressions are caught automatically, and capacity and cost are planned |

A level is recorded only when every applicable check for that level has evidence from the same day. A check with no evidence is written as not measured. Do not estimate a number. A planned `acm ui` is not a reason to raise features or ux.

## features

**Current L1. Target L4, confirmed on 2026-12-06.**

The core path includes installing acm, installing Codex, Claude, Gemini, and Grok into `~/.acm/clients`, creating or importing a config, overlaying it on the live files, showing and editing it, renaming it, adopting older state with `client migrate`, announcing a new version without installing it, turning client self-update off, upgrading on an explicit channel, and handing the terminal back after exit and suspend.

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | Image tests cover client install staying inside the acm prefix, create leaving live files unchanged, an overlay keeping fields the config does not set, show not printing a planted key, a newer version announced and not installed, client self-update turned off at launch, `--pre` not writing the channel file, and the terminal putting echo back after exit and suspend | Met. `TestManagedClientInstallStaysInsideAcmPrefix`, `TestSwitchCreateWritesAccountWithoutTouchingLive`, `TestStackSwitchOverlaysSetFieldsAndRestoresBase`, `TestSwitchShowHidesSecrets`, `TestClientPromptReportsNewerVersionWithoutInstalling`, `TestManagedLaunchDisablesClientSelfUpdate`, `TestUpgradeChannelFlagDoesNotSave`, `TestRunAttachedRestoresEchoAndModes`, `TestRunAttachedRestoresTerminalWhileClientIsStopped`. All passed in the image |
| L1 | The CLI reports `acm ui` as an unknown command | Met. Inside the container, `acm ui` exited 2. stderr was `acm: error: unknown command "ui".`, then `Usage: acm`, then `Run 'acm help' for details.` |
| L2 | The author, with the acm installed on this machine, installs a client, creates or imports a config, switches, views, and edits | Not measured. The installed binary is not a build of HEAD |
| L3 | Automated tests cover the core path above and the gaps are in this file; another user completes the same path independently | Tests partly met. Another user not measured. L3 not met |
| L4 | Failure modes are handled against written targets, and someone other than the author can operate it | Not met |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met |

Evidence added since round 6:

| Behaviour | Evidence |
| --- | --- |
| Adoption of older state and `client migrate` | `TestStackAdoptsLegacyActiveRecord`, `TestMigrateSavesLiveWithoutChangingIt`, `TestMigrateRecordsLiveAsCurrent`, and `TestClientMigratePromptsAndFlags` passed. A TTY migrate was not walked |
| `config rename` | `acm config rename codex work renamed` exited 0. `acm config show codex renamed` exited 0. `acm config show codex work` then exited 1: `acm: error: no codex config named "work". Run 'acm config list codex'.` `TestRenameLeavesStoredSuccess` and `TestSwitchMoveRenamesConfig` passed |

Gaps:

- There is no Web UI. Boundaries that are confirmed and not implemented are at the end of this file.
- The host core path was not rerun, and the installed binary is not the source tree in the image.
- A real client download was not run. The install test uses a stand-in fetch.
- There is no record of a second user.

## quality

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | After `config use`, fields the config sets become the selected config, and fields it does not set stay on the live files | Met. In the container, a planted `sandbox_mode = "read-only"` line was saved to base, then `acm config use codex other` exited 0. The sandbox line remained, and the model line was `model = "other-model"`. `TestStackSwitchOverlaysSetFieldsAndRestoresBase`, `TestSwitchKeepsDotaiFrameworkFields`, `TestSwitchGeminiKeepsFrameworkAndReplacesAccount`, and `TestSwitchGrokKeepsPermissionAndReplacesAuth` passed |
| L1 | Creating a config does not change live files; incomplete input is refused; an incompatible Codex switch is refused before any write | Met. `TestSwitchCreateWritesAccountWithoutTouchingLive`, `TestSwitchCreateRejectsIncompleteInput`, and `TestCodexSwitchRejectsIncompatibleBeforeWriting` passed. `acm config create` with no client exited 2 and named `<client>`. `acm config create codex` exited 2 and named `<name>` |
| L1 | show output does not contain the planted key, and it shows whether a key is set | Met. `TestSwitchShowHidesSecrets` passed. `acm config show codex work` exited 0 and printed `key: set`. The planted key was absent from show, status, list, diff, and doctor |
| L1 | Claude is compared by identity. A sparse patch does not match live files that have a key. Several configs with the same identity are disambiguated by the active record | Met. `TestClaudeIdentityIgnoresSparsePatch`, `TestClaudeAPIKeyHelperIsIdentity`, and `TestDuplicateAccountUsesActiveRecord` passed |
| L1 | A Claude switch follows `settings.json` in the saved config and rewrites a conflicting old patch first | Met. `TestClaudeSwitchRewritesConflictingPatchFromSettings` passed |
| L1 | Compare the target, the last applied record, and the live files. On a conflict, stop before writing. A cancelled switch writes nothing | Met. `TestBaselineStaysWhenSnapshotChanges`, `TestThreeWaySwitchKeepsLiveOrStops`, `TestSwitchDiffApplyAndConflictConfirm`, and `TestStackEditStopsWhenLiveAlsoChanged` passed. With an unsaved model edit, `acm config use codex work` exited 2, said nothing was changed, and named `--save` or `--discard` |
| L2 | One real switch on the author's machine matches the rules above | Not measured |
| L3 | Core correctness has automated tests, known gaps are written down, and another user gets the same result | Tests partly met. Another user not measured |
| L4 | Failure modes are handled and measured against written targets | Not met. There is no written quality target beyond the tests |
| L5 | Measured continuously, regressions caught automatically | Not met |

Evidence added since round 6:

| Behaviour | Evidence |
| --- | --- |
| Config stack with base and overlay | The container transcript in the first L1 row, and `TestStackSwitchOverlaysSetFieldsAndRestoresBase` |
| Unsaved-edit detection, `save --to`, and `discard` | `acm config save codex` exited 2 and named `--to`. `acm config save codex --to base --yes` exited 0. `acm config discard codex` exited 2 and named `--yes`. `acm config discard codex --yes` exited 0. `TestStackSaveAndEditRequireSeen` and `TestRemoveCurrentChecksUnsavedChangesFirst` passed |

Gaps include a real switch, import, and edit on the host.

## reliability

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | `docker run --rm --network=none acm-switch-test` exits 0 | Met. `acm/internal/cli` 32.486s, `acm/internal/core` 23.316s. `acm/cmd/acm` and `acm/internal/performance` have no test files. Duration 47 s |
| L1 | `go test -race ./...` in the same image exits 0 | Met. cli 33.528s, core 74.274s, duration 94 s. The output did not report a data race |
| L1 | `go vet ./...` exits 0 and `gofmt -l internal` is empty | Met. vet duration 14 s, empty output. gofmt listed no files |
| L1 | The terminal puts echo back after the child exits; while the child is suspended, acm hands the terminal back | Met. `TestRunAttachedRestoresEchoAndModes`, `TestRunAttachedRestoresTerminalWhileClientIsStopped` |
| L1 | Upgrade refuses to write on a checksum mismatch; a failed schema fetch keeps the last usable copy; a backup is written only when the record cannot rebuild the content; the newest 20 switch backups are kept | Met. `TestUpgradeRejectsChecksumMismatch`, `TestSchemaUpdateKeepsLastGoodCopyWhenFetchFails`, `TestSwitchBacksUpOnlyWhatTheRecordCannotRebuild`, `TestSwitchBackupsArePrunedToTwenty`, `TestStackRestoreBacksUpLive`. The older tests that required a backup before every switch are gone. These tests are the current names |
| L1 | When a Claude config file is damaged or unreadable, status and switch both fail and do not write the active record | Met by `TestAccountReadErrorsFailWithoutActiveRecord`. A damaged-file walk was not repeated in the container this round |
| L1 | When a Codex switch fails on a later write, it puts the live files back | Met. `TestCodexSwitchRestoresFilesAfterAuthWrite` |
| L1 | When the target lacks a whole file, only the session credential file is removed, and only after a backup | Met. `TestGeminiSwitchKeepsRemovedOAuthInBackup`, `TestSwitchRemovesOnlySessionCredentialsWhenFileIsAbsent` |
| L2 | On the author's machine, a failed upgrade or client update leaves a previous copy that can still be used | Not measured |
| L2 | After a restart, use can continue without a manual repair | Not measured |
| L3 | The core path has automated tests, known gaps are written down, and another user can reproduce them | Tests partly met. Restart and real failure recovery not measured |
| L4 | Failure modes are handled against written targets, and someone other than the author can operate it | Not met |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met. `-race` was run once this round |

Evidence added since round 6:

| Behaviour | Evidence |
| --- | --- |
| Backups only when needed, 20 kept, and `config backups` | The two backup tests above passed. Before any backup, `acm config backups` and `acm config backups --json` exited 0, and the JSON object had an empty list. After a removal, `acm config backups codex` exited 0 and printed one `switch` row and one `removed` row |
| Lock-free reads showing `busy` | `TestReadCommandsDoNotWaitOnALock` passed. A lock was not held in the container walk |
| Versioned shims | After `client list`, the Codex shim began `#!/bin/sh` and `# generated by acm 0.1.0-dev; protocol 2`. The walk binary was built without version ldflags, so that version string is the default. `TestClientCommandsRewriteOldShims` passed |
| Schema fetch decoupled from other commands | `acm schema list` and `acm schema show codex` exited 0. `acm schema update codex` with the network off exited 1 and said the stored schema and its source were not changed. The call failed at once; the 15 s bound was not timed. `TestSchemaFetchIsOnlySchemaUpdate` passed |
| Interrupted switch | `TestStackInterruptedSwitchHasOneWayOut` passed. It was not walked in the container |

`acm client update --check` with the network off exited 0 and printed `unknown` for each planted client. A failed lookup did not fail the command.

Gaps:

- `ReadUpdateChannel` still reads `~/.acm/update.json` with `os.ReadFile` and no size cap. A FIFO was not measured.
- `client update --check` exits 0 when the latest version cannot be read.
- No boot-time start test, no real upgrade rollback, and no log sample after a crash. The default image command does not include `-race`; this round ran it once extra.
- Carried and not re-run: a notice write under stderr backpressure; a failed refresh write that starts another refresh; the window while acm replaces its own binary; a checksum match that is not an executable for this platform; the timer keeping child output in memory.

## security

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | show, status, list, diff, and doctor do not contain the planted key, and show reports whether a key is set | Met. `TestSwitchShowHidesSecrets` and `TestSwitchDiffListsTrackedAndUntrackedWithoutSecrets` passed. In the container, show, status, list, diff, and doctor, including `--json`, did not contain the planted key. show printed `key: set`. JSON show had `"key_set": true`. The older current-command redaction tests are gone; status and doctor were checked in their place |
| L1 | Upgrade refuses to install on a checksum mismatch, and a failed upgrade does not print the fixture URL | Met. `TestUpgradeRejectsChecksumMismatch` and `TestRunUpgradeFailureStagesPreserveBinaryAndRedactURLs` passed |
| L1 | Client install writes under the acm prefix, and npm arguments do not include a global install | Met. `TestManagedClientInstallStaysInsideAcmPrefix`, `TestNPMPrefixArgsStayInsideAcmPrefix` |
| L1 | Client self-update is turned off, and a newer version only prints a notice | Met. `TestManagedLaunchDisablesClientSelfUpdate`, `TestClientPromptReportsNewerVersionWithoutInstalling` |
| L2 | On the author's machine, permissions of saved config files and the channel file have been checked, and the check record does not contain config bodies | Not measured. In the container, the saved and live credential files were mode 600 and the config directory was mode 700. That is not the author's machine |
| L3 | Core security paths have automated tests, and known gaps are written down | Tests partly met. Signatures, host permissions, and an independent operator not measured |
| L4 | Updates are signed, and someone other than the author can follow the written steps without pasting a key into a conversation | Not met. The release workflow writes SHA-256 checksums. This round found no signature step in that workflow |
| L5 | Measured continuously, regressions caught automatically | Not met |

There is no Web UI, so there is no Web login, CSRF, or listen address to measure.

Gaps include update signatures and host file permissions. The output scope checked this round is the tests named above and the container walk. Some test failure branches still print captured stdout and stderr; that was not re-audited line by line.

## ux

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | An unknown command gives one sentence and points at `acm help`; `acm help` exits 0 | Met. `acm ui` exited 2 and pointed at `acm help`. `acm help`, `acm help config`, and `acm help config use` exited 0. `acm config`, `acm client`, and `acm schema` exited 0 and printed that noun's help |
| L1 | Non-interactive create exits 1 when the client is not installed and says it is not installed; interactive create asks for the missing fields; color is applied only to terminal output | Met. `TestSwitchCreateRequiresInstalledClient`, `TestSwitchCreatePromptsForAccountFields`, and `TestRunListColorsOnlyForTerminal` passed. The timer's create-missing-client cases completed, so those assertions held. A TTY prompt was not walked |
| L1 | After an interactive client exits or is suspended, terminal echo comes back | Met. See the two terminal tests under reliability |
| L1 | Exit codes are 0, 1, and 2. Without a TTY, a missing answer exits 2 and names the flag | Met for the commands walked. Successes exited 0. After rename, `acm config show codex work` exited 1. Missing arguments and `acm ui` exited 2. `acm config save` without `--to`, and `acm config discard` without `--yes`, exited 2 and named the flag. `TestErrorLinesHaveTheShape`, `TestFailuresHaveErrorShape`, `TestArgumentErrorsNameTheArgument`, and `TestClientMigratePromptsAndFlags` passed |
| L1 | Read commands accept `--json` | Met. `acm version --json`, `acm doctor --json`, `acm client list --json`, `acm config list --json`, `acm config status --json`, `acm config diff --json`, `acm config show codex work --json`, and `acm schema list --json` exited 0. `TestJSONShapesArePinned` passed |
| L2 | The author completes the core path on this machine without reading source, and the main unclear errors are listed | Not measured. Host help is the pre-redesign grammar |
| L3 | Another user completes the CLI core path without asking the author; gaps are written down | Not measured |
| L4 | Someone other than the author can operate it, and the next step on failure is plain language | Not met. The error lines that were walked name a next command. There is no Web UI and no narrow screen |
| L5 | Measured continuously, regressions caught automatically | Not met |

`TestStatusAndListWords` passed. The words it checks are `not configured`, `unknown`, `not imported`, `not installed`, `detached`, and a current config with no extra word. `TestCommandTableMeetsGrammar` passed.

## performance

**Current L1. Target L4, confirmed on 2026-12-06.**

Recorded on 2026-12-09 01:32:03–01:33:40 (+08:00), the first of two solo runs. Development machine, x86_64 Linux. Container has no network. Go 1.22.12 linux/amd64. Image `acm-switch-test` as named in the environment table. Host load average at start 39.65, 41.83, 43.67. At end 39.52, 41.33, 43.32. Duration 97 s. Exit 0.

The second solo run, 01:33:40–01:35:16, duration 96 s, start load 39.52, 41.33, 43.32, end load 39.76, 41.06, 43.04, also exited 0. Every case met. The table is the first solo run. Targets are unchanged.

The timer builds acm at synthetic version `0.1.0`, with a temporary HOME, stand-in clients, and an HTTPS fixture inside the container. 25 serial samples unless the table says otherwise. Numbers are milliseconds. p95 is nearest rank, as printed by the timer.

| Case | n | median | p95 | Target | Verdict |
| --- | ---: | ---: | ---: | --- | --- |
| version | 25 | 1.151 | 2.961 | p95 ≤ 100 | met |
| config diff | 25 | 1.768 | 3.466 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| config list | 25 | 3.044 | 6.008 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| codex config show | 25 | 1.440 | 3.421 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| codex config use | 25 | 27.438 | 39.497 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex unsaved edits | 25 | 1.624 | 3.450 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex create | 25 | 23.908 | 25.852 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex create missing client | 25 | 1.162 | 2.559 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude config show | 25 | 1.362 | 2.596 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| claude config use | 25 | 21.876 | 28.698 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude unsaved edits | 25 | 1.699 | 3.848 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude create | 25 | 18.109 | 23.547 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude create missing client | 25 | 1.186 | 2.455 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini config show | 25 | 1.381 | 3.335 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| gemini config use | 25 | 24.617 | 26.905 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini unsaved edits | 25 | 1.596 | 3.121 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini create | 25 | 18.210 | 21.268 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini create missing client | 25 | 1.202 | 2.483 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok config show | 25 | 1.448 | 4.691 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| grok config use | 25 | 22.077 | 27.896 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok unsaved edits | 25 | 1.548 | 3.512 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok create | 25 | 12.871 | 25.102 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok create missing client | 25 | 1.188 | 1.441 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated config list | 25 | 7.704 | 10.708 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated codex config diff | 25 | 1.936 | 3.601 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated codex config use | 25 | 27.501 | 31.587 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated claude config diff | 25 | 1.993 | 4.478 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated claude config use | 25 | 23.033 | 35.369 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated gemini config diff | 25 | 1.969 | 3.066 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated gemini config use | 25 | 25.154 | 28.050 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated grok config diff | 25 | 2.016 | 3.236 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated grok config use | 25 | 22.367 | 25.667 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| shim slow registry entry overhead | 2 | 8.307 | 12.124 | median ≤ 20, p95 ≤ 50 | met |
| shim unavailable registry entry overhead | 2 | 4.397 | 5.396 | median ≤ 20, p95 ≤ 50 | met |
| shim recovered registry entry overhead | 2 | 4.271 | 6.121 | median ≤ 20, p95 ≤ 50 | met |
| codex bin missing entry overhead | 100 | 5.525 | 7.968 | median ≤ 20, p95 ≤ 50 | met |
| codex bin missing handback overhead | 100 | 2.565 | 5.072 | median ≤ 20, p95 ≤ 50 | met |
| codex bin expired entry overhead | 100 | 5.572 | 12.334 | median ≤ 20, p95 ≤ 50 | met |
| codex bin expired handback overhead | 100 | 2.640 | 6.178 | median ≤ 20, p95 ≤ 50 | met |
| codex bin fresh entry overhead | 100 | 4.024 | 6.987 | median ≤ 10, p95 ≤ 25 | met |
| codex bin fresh handback overhead | 100 | 2.502 | 3.849 | median ≤ 10, p95 ≤ 25 | met |
| claude bin missing entry overhead | 100 | 5.148 | 10.159 | median ≤ 20, p95 ≤ 50 | met |
| claude bin missing handback overhead | 100 | 2.609 | 5.120 | median ≤ 20, p95 ≤ 50 | met |
| claude bin expired entry overhead | 100 | 5.066 | 8.182 | median ≤ 20, p95 ≤ 50 | met |
| claude bin expired handback overhead | 100 | 2.629 | 6.461 | median ≤ 20, p95 ≤ 50 | met |
| claude bin fresh entry overhead | 100 | 4.560 | 7.138 | median ≤ 10, p95 ≤ 25 | met |
| claude bin fresh handback overhead | 100 | 2.469 | 4.120 | median ≤ 10, p95 ≤ 25 | met |
| gemini bin missing entry overhead | 100 | 5.326 | 8.426 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin missing handback overhead | 100 | 2.655 | 5.058 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin expired entry overhead | 100 | 5.338 | 8.751 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin expired handback overhead | 100 | 2.415 | 5.905 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin fresh entry overhead | 100 | 4.047 | 6.632 | median ≤ 10, p95 ≤ 25 | met |
| gemini bin fresh handback overhead | 100 | 2.394 | 3.640 | median ≤ 10, p95 ≤ 25 | met |
| grok bin missing entry overhead | 100 | 5.158 | 9.004 | median ≤ 20, p95 ≤ 50 | met |
| grok bin missing handback overhead | 100 | 2.799 | 6.204 | median ≤ 20, p95 ≤ 50 | met |
| grok bin expired entry overhead | 100 | 6.179 | 10.551 | median ≤ 20, p95 ≤ 50 | met |
| grok bin expired handback overhead | 100 | 2.551 | 5.331 | median ≤ 20, p95 ≤ 50 | met |
| grok bin fresh entry overhead | 100 | 4.300 | 6.925 | median ≤ 10, p95 ≤ 25 | met |
| grok bin fresh handback overhead | 100 | 2.210 | 4.051 | median ≤ 10, p95 ≤ 25 | met |
| upgrade check | 25 | 13.769 | 17.391 | p95 ≤ 1000 | met |
| upgrade checksum mismatch | 25 | 14.898 | 21.782 | p95 ≤ 300 | met |
| upgrade stall later page total | 1 | 10008.933 | 10008.933 | p95 ≤ 11000 | met |
| upgrade stall later page first output | 1 | 1002.080 | 1002.080 | p95 ≤ 1500 | met |
| upgrade stall latest total | 1 | 10010.103 | 10010.103 | p95 ≤ 11000 | met |
| upgrade stall latest first output | 1 | 1001.386 | 1001.386 | p95 ≤ 1500 | met |
| upgrade stall checksum body total | 1 | 5015.764 | 5015.764 | p95 ≤ 6000 | met |
| upgrade stall checksum body first output | 1 | 10.910 | 10.910 | p95 ≤ 1000 | met |
| upgrade stall archive body total | 1 | 6028.439 | 6028.439 | p95 ≤ 7000 | met |
| upgrade stall archive body first output | 1 | 25.891 | 25.891 | p95 ≤ 1000 | met |

Batched directory sync: `TestBatchDirSyncsDefersAndClears` passed. On the recorded run, `config use` medians were 27.438 (codex), 21.876 (claude), 24.617 (gemini), and 22.077 (grok). Populated `config use` medians were 27.501, 23.033, 25.154, and 22.367. p95 values are in the table. The second solo run's `config use` medians were 27.623, 22.041, 25.047, and 23.036.

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | In the stated container and fixtures, sample each core command at least 20 times. Read p95 ≤ 100 ms. Switch and non-interactive create p95 ≤ 300 ms. Local upgrade check p95 ≤ 1,000 ms. Fixture p95 ≤ 50 ms for the applicable switch, list, diff, show, and create cases in both HOMEs | Met. 25 runs each on the recorded run. The second solo run also met every case |
| L2 | The author remeasures with the acm installed on this machine. Read p95 ≤ 100 ms. Switch, create, create when not installed, and checksum failure p95 ≤ 300 ms | Not measured |
| L3 | An independent operator remeasures, at least 20 times per core command and at least 100 pairs per managed client's `~/.acm/bin` entry and cache state. Fresh cache median ≤ 10 ms and p95 ≤ 25 ms. Missing and expired cache median ≤ 20 ms and p95 ≤ 50 ms | Container fixtures met. Independent operator not measured |
| L4 | An independent operator checks failures. An upgrade query with no response prompts within ≤ 1.5 s and exits within ≤ 11 s. A download cancels after 5 s with no progress. Not installed, checksum failure, and unsaved-edit cancel meet their p95 caps | Container fixtures met. Independent operator and a real release source not measured |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met. The release workflow's test step is `go test ./...`. It does not run this timer |

Gaps:

- The installed version on the author's machine, a real client, and an independent operator are not measured.
- Release artifacts have no separate signature check.
- Carried and not re-run: the window while acm replaces its own binary; install and batch update have no shared cancel boundary; time from switch until a real client is usable; artifact URL scheme; the timer keeping child output in memory.

## operations

**Current L1. Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | The acm installed on this machine can answer `version` and `help` | Met. Both exited 0. The version line is in the environment table. Help does not match HEAD |
| L1 | Image tests cover: install only when the checksum is correct, refuse a bad checksum, require confirmation, a package-manager install only prints the package-manager command, the channel is saved only by an explicit `upgrade channel`, and Windows self-update returns unsupported | Met. `TestUpgradeInstallsVerifiedArchive`, `TestUpgradeRejectsChecksumMismatch`, `TestRunUpgradeRequiresConfirmation`, `TestRunUpgradePackageManagedInstallPrintsCommand`, `TestUpgradeChannelFlagDoesNotSave`, `TestUpgradeWindowsUnsupportedForInstall` |
| L2 | The author completes one upgrade on this machine on the saved channel, and the old binary still runs if it fails | Not measured |
| L2 | Uninstall, whether a process starts at boot, and how a bad binary is rolled back have all been done on this machine | Not measured |
| L3 | Install, upgrade, and rollback have automated tests, and another user can finish them from the docs | Stand-in server tests of the upgrade logic met. A real install, uninstall, and a second user are not measured |
| L4 | Publish, checksum, and channel rules can be operated by someone other than the author against the written targets | Not met. `.github/workflows/release.yml` builds, runs `go test ./...`, writes SHA-256, and distinguishes a pre-release tag from a formal tag. Nothing was published this round. The generated formula description does not use the current word for a client |
| L5 | Measured continuously, capacity and cost planned | Not met |

Gaps: acm replacing itself on Windows is tested as unsupported; real client packages were not downloaded; the rollback script was not run; there is no evidence of release signatures.

## Web boundaries recorded and not implemented this round

- The command is `acm ui`. It listens only on `127.0.0.1`, and the service disappears when the command exits.
- There is no background resident process, and shell startup files are not changed.
- Pages only do what existing commands already do: status, switch, import, and create. Keys are entered only at create time, are not echoed, and do not enter the address bar.
- Permissions, hooks, and sandbox are not edited. Upgrade only prompts, and installs only after confirmation.

`acm ui` is an unknown command, exit 2. These sentences are boundaries, not verified behavior.

## Next round

Operations. Every dimension is L1. Operations is the one that blocks the core path: the installed binary is not a build of HEAD, and its help is the pre-redesign grammar, so the author cannot complete the current core path on this machine.

Open gaps that round would take:

- Replace the installed binary only after the user approves it. Then record `acm version` and `acm help` against HEAD.
- One upgrade on the saved channel, with the old binary still runnable if it fails.
- Uninstall, and rollback of a bad binary, written down and tried.
- The release workflow runs `go test ./...` and does not run the timer.
- No signature step was found in the release workflow.
- The generated formula description does not use the current word for a client.

What it would measure: those host steps, and the workflow text against the written release rules. It would leave these reliability gaps open: `ReadUpdateChannel` reads the channel file with no size cap, and `client update --check` exits 0 and prints `unknown` when the latest version cannot be read.

Do not start that round. Reaching L2 on any dimension still requires an update of the installed binary, and that needs the user's go-ahead.

## History

| Date | Round | Source state | Result |
| --- | --- | --- | --- |
| 2026-12-06 | r0-readiness | First scorecard plan | First scorecard. Six dimensions at L1, performance not measured, product as a whole not rated. Confirmed: the target for all seven dimensions is L4. |
| 2026-12-06 | r1-quality | Plan dated 2026-12-06, status done | Switched to identity comparison. Default container tests passed. The host list command at that time was not yet this code, so quality is L1. |
| 2026-12-06 | r2-quality-evidence | Plan dated 2026-12-06, status done | Identity files inside the image matched the workspace at that time. Default and race tests passed. The host was briefly replaced with the local build of that moment; later the rule became commit first and update only after that was allowed. |
| 2026-12-06 | r3-quality-fixes | Plan dated 2026-12-06, status done | Claude rewrites a conflicting patch from `settings.json`. Codex puts live files back when a later write fails. Related failure assertions hide fixture keys. Default container tests passed. |
| 2026-12-06 | r4-config-merge | Plan dated 2026-12-06, status done | Added config snapshots, a baseline, and a three-way merge by key. On conflict the whole switch writes nothing to the live files. Default container tests passed. |
| 2026-12-06 | r5-readiness-refresh | Measured that day | Rebuilt the image. 82 files match HEAD one by one. Default and race tests passed. Filled in evidence for rounds 1–4. Six dimensions stay L1, performance not measured, product as a whole not rated. |
| 2026-12-06 | r6-performance | After the second review's fixes | PTY, local commands, and upgrade failure probes met the container targets. Performance and the product as a whole are L1. The author's machine and an independent operator are not measured. Three independent reviews in all. The last review recomputed every verdict, and performance stays L1. Remaining issues were deferred. |
| 2026-12-06 | r7-list-display | Plan dated 2026-12-06, status done | The list view is again one line per client, marked only with "(modified)". Change details appear only in the diff and the include and recovery previews of that round, one line each, with a field label and old value to new value, and without TOML source. Clashing labels gain a source. The recovery preview states the direction and the config name. The include preview lists only options that change. Tests compare real output byte for byte. Container tests passed. One ux review concluded the result could ship. The user chose to fix three review items, then ship. |
| 2026-12-06 | r8-client-state | Plan dated 2026-12-06, status done | State Codex maintains itself is one summary line and cannot be included in the saved config. When that is the only such state, the list view no longer marks the config modified, and the include preview no longer offers an include choice. Switching and recovery leave these keys unchanged. Container gofmt, vet, and tests passed. |
| 2026-12-07 | config-stack | Plan dated 2026-12-07, status done | Switching is a stack. Base is the client directory. A config overlays only the fields it has set. In-use edits are popped first. Config fields can be merged into the current config, and the rest can be written to base. When an edit of the current config conflicts with the live value, the choice is made on the spot. Tests passed. The installed binary was not replaced. |
| 2026-12-07 | stack-review-fixes | Plan dated 2026-12-07, status done | All six review problems were reproduced with a failing test, then fixed. Deleting the current config, a missing applied record, and custom field changes no longer lose data or leave leftover state. TOML is edited by key, and comments and comment-only files are kept. A whole-file credential replacement is announced before it is written. Tests passed in Docker. The installed binary was not replaced. |
| 2026-12-07 | config-review-fixes | Plan dated 2026-12-07, status done | The second review's 4 blocking items and 7 notes that would cause data problems were reproduced with tests, then fixed. A single entry point handles an unfinished switch log, then accepts a credential refresh for the same config. JSON is edited in place by bytes. After a crash there is one way out. Tests passed in Docker. A separate check ran 4393 random edits of the JSON editor in a copy of the repository, and every result was correct. The installed binary was not replaced. |
| 2026-12-07 | config-audit-fixes | Plan dated 2026-12-07, status done | Five blocking items and five notes from the third reliability review were reproduced with tests, then fixed. An emptied TOML table is deleted together with its header. An upgrade from pre.6 adopts the current config from the older record. Codex compares the user identifier inside the token. Every state file is written atomically. Each client has a process lock. Crash recovery decides per file. Codex config fields are an allowlist. Field tracking accepts only a leaf field. Cancel exits 1. Tests passed in Docker with the network off. An end-to-end run of 16 scenarios on the old and new versions passed. No real client was run, and the installed binary was not replaced. |
| 2026-12-07 | config-audit2-fixes | Plan dated 2026-12-07, status done | The fourth review's 5 blocking items and the notes in that plan were reproduced with tests, then fixed. The Codex allowlist includes the endpoint key, and a config that does not set an endpoint clears it on switch-in. Deleting a config adopted from pre.6 keeps the live files. Create, import, and field tracking finish the log first, and replaying a delete log does not touch a same-named config created later. An inline table faced with a standard table is expanded, the conflicting side yields to the value being written, and the written TOML parses. Deleting an empty table does not take comments at the end of the previous section. Leftover temporary files are cleaned. The list view isolates errors per client. Older profile tables no longer refuse a switch. Field tracking refuses framework fields and prompts for a missing field. The README matches. Tests passed in Docker with the network off. The blocking reproductions were rerun. |
| 2026-12-07 | config-audit3-fixes | Plan dated 2026-12-07, status done | Three blocking items and the notes from the fifth review were fixed. go-toml v2.2.2 is vendored and used only to read and check. Writes stay byte edits. Shape conflicts are refused. Every TOML write path compares with the parser first and refuses if any key other than the written keys would change. Multi-key writes compute every edit before writing. A blank line is inserted before an appended table and taken away with the table, so a trailing comment is kept. A damaged journal has a manual way out. Writes keep the file mode. An interrupted removal sets the base-was-modified mark. Also done: `go.sum` is complete and `go mod verify` passes; older profile commands use the same pre-write check and atomic write when they edit Codex `config.toml`; TOML from create is parsed before it is saved; Claude `settings.json` is edited in place. Tests passed in Docker with the network off. The three blocking reproductions were rerun under a temporary HOME. |
| 2026-12-08 | pre8-adopt-and-rename | Plan dated 2026-12-08, status done | When adopting pre.6 state, a field whose live value differs from the saved config is recorded as an unsaved edit of the current config. A rename command was added. Every command's output is English, and success text is generated at runtime. |
| 2026-12-08 | cli-audit | Plan dated 2026-12-08, status done | Stage 1 produced a 1,334-line inventory from the dispatch code and Docker runs with the network off, a temporary HOME, and stub clients. Stage 2 reviews, each blind to the redesign plan and the other review, both met the criteria. Stage 3 merged them; the user decided the conflicts and the redesign plan was rewritten. |
| 2026-12-08 | cli-redesign | Plan dated 2026-12-08, status done | Done in three steps plus two revisions. One command table and one parser. Terms, typed status, the output and error contract, JSON reads, and prompts. Backups, speed, shims, the applied record, the README, and a full end-to-end pass. Every core failure uses the error shape. Tests, vet, gofmt, and the performance timer passed in Docker with the network off. |
| 2026-12-09 | r9-readiness-refresh | HEAD named in the environment table | Rebuilt the image. 115 `.go` files and `go.mod` match HEAD. Default tests, race, vet, and gofmt passed. Two solo timer runs exited 0 and met every written target. All seven dimensions stay L1. The installed binary is not a build of HEAD. No Go code changed. |

Conclusions for rounds 0–6 follow the previous scorecard, with identifiers removed. Conclusions for the later rounds follow each plan's Summary. Nothing beyond those summaries is inferred. Round 9 follows this round's measurements.
