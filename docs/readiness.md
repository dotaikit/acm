# acm maturity scorecard

Last updated 2026-12-13 (round 25 operations). Confirmed on 2026-12-06: the target for all seven dimensions is L4.

The product as a whole is L2: all seven dimensions are L2. Reliability rose in round 15, when a restart drill on the author's macOS machine met the restart check (the author accepted a macOS restart as that evidence; a Linux restart is not measured). Round 13 and round 15 evidence comes from the published `0.1.0-pre.5` and `0.1.0-pre.6` installed on the author's machines on 2026-12-10; operations keeps its dated 2026-12-09 uninstall and rollback drill. No client was started, and evidence records hold no config bodies, names, endpoints, or keys. Round 17 rechecked the levels on the published `0.1.0-pre.7`. The fourth expert review agreed that every dimension stays L2 and found the defects listed under Round 17 open gaps, which block a commercial release. Rounds 18 and 19 fixed them and a macOS launch hang, and round 20 rechecked the levels on the published `0.1.0-pre.9`. The fifth expert review agreed that every dimension stays L2 and found the defects listed under Round 20 open gaps, which block the first formal release. Round 21 fixed them and set the CLI output standard, and round 22 rechecked the levels on the published `0.1.0-pre.11`. The sixth expert review agreed that every dimension stays L2 and found the defects listed under Round 22 open gaps; round 23 fixed them, and the first formal release moves to round 24. Round 24 verified `0.1.0-pre.12` on the author's Mac and fixed its three findings. Round 25 reviewed operations three times; every dimension stays L2, the findings were fixed or deferred as listed under Round 25 open gaps, and the first formal release moves to round 26.

## Round 22 environment

| Item | Value |
| --- | --- |
| Linux host | Author's Linux machine. Upgraded pre.10 → pre.11 with `acm upgrade --pre`. The first attempt failed at `checksums.txt` because the shell's local HTTP proxy reset TLS to the release download host; the error did not name TLS, the proxy, or the host (fixed in round 23). The second attempt, with the proxy bypassed, succeeded. `acm.old` is pre.10. Executable SHA-256 `cc7832251976ac47695ae9442ee4209a80e0611d3a261b54b52f9140804a3113` |
| Read-only checks | `config status` and `config show` exit 0 with sentence-case labels, `Key: set`, and endpoints shown as scheme and host plus known API words (W1). Live credential files and Codex and Grok `config.toml` are 0600 (W2). `npm-bin` holds only `npm` (W5). `doctor` exits 0. `upgrade --check --pre` reports already up to date |
| macOS | After the author's upgrade, `file "$(command -v acm)"` reports arm64; the earlier install was x86_64 under Rosetta (W8 confirmed on a real upgrade) |
| Host timer | `go run ./internal/performance --binary ~/.local/bin/acm` at the pre.11 commit, exit 0, 77 of 77 targets, load average 8.5–11 |
| Docker | At pre.11: default suite, race, vet, gofmt, and five cross-builds passed. Solo timer 77 of 77 at load about 10; one rerun at load 21–24 missed `gemini config use` p95 by 0.4 ms. End-to-end walk under a temporary HOME with stand-in clients, text and `-j`, with no fixture key in any output |

## Round 20 environment

| Item | Value |
| --- | --- |
| Linux host | Author's Linux machine, load average about 2.6–3.1. Self-updated pre.7 → pre.8 (105.0 s, download 102.1 s) and pre.8 → pre.9 (98.5 s, download 98.0 s, post upgrade 43.7 ms) on the saved `pre` channel with `acm upgrade --yes --timing`; `acm.old` is pre.8; shims rewritten by pre.9. Executable SHA-256 `7ffb07e5018b00e676b2f93394d4b334f2df958fe1eb0e6269c3e8017fcbaef2` |
| macOS | The author confirmed that an interactive shim launch starts without a key press on pre.9 |
| Backups | As in round 13, before each upgrade; manifest compared after the pass, nothing restored |
| Host timer | `go run ./internal/performance --binary ~/.local/bin/acm` at the pre.9 commit, exit 0, 77 of 77 targets |
| Docker | Round 18 and round 19 gates: default suite, race, vet, gofmt, five cross-builds, and both timer modes with no failing target |

## Round 17 environment

| Item | Value |
| --- | --- |
| Linux host | Author's Linux machine, umask 002, load average about 4.6. `0.1.0-pre.7` self-updated from pre.6 on the saved `pre` channel with `acm upgrade --yes` in 23.0 s; `acm.old` is pre.6; shims rewritten by pre.7. Executable SHA-256 `c519efd3d7d5ea71e2e0d9aea3c3a234d78804b9b642c0298d6f2d6060948e41` |
| Backups | As in round 13; manifest verified after the pass |
| Host timer | `go run ./internal/performance --binary ~/.local/bin/acm` at the pre.7 commit, 78 s, exit 0, 76 of 76 targets |
| Docker | Round 16 gates on the pre.7 workspace: default suite, race, vet, gofmt, five cross-builds, and both timer modes met all 76 targets |

## Round 15 environment

| Item | Value |
| --- | --- |
| Linux host | Author's Linux machine, umask 002, load average about 2. `0.1.0-pre.6` self-updated from pre.5 on the saved `pre` channel with `acm upgrade --yes` (113.8 s; the cause of the slowdown from 12.3 s is not isolated). `acm.old` is pre.5. Executable SHA-256 `d6cb18e03ab2080d59dd30d6b7c39c6fed92bb677fef339208e18a177566090a` |
| macOS host | Author's Mac, current macOS, Node and npm installed. Fresh install of `0.1.0-pre.6` from the pinned installer (5.5 s, checksum verified), `client install gemini` (18.7 s), two placeholder configs with fake keys, then a machine restart |
| Backups | Linux: as in round 13, manifest verified after the pass. macOS: the existing client config files, restored afterwards |
| Host timer | `go run ./internal/performance --binary ~/.local/bin/acm` at the pre.6 commit, Go 1.26.1, 75 s, exit 0, 76 of 76 targets |
| Docker | Round 14 gates on the pre.6 workspace: default suite, race, vet, gofmt, five cross-builds, and both timer modes met all 76 targets |

## Round 13 environment

| Item | Value |
| --- | --- |
| Host | Author's Linux machine, umask 002, load average about 60 during every measurement |
| Installed binary | `0.1.0-pre.5`, self-updated from `0.1.0-pre.4` on the saved `pre` channel with `acm upgrade --yes` (12.3 s). `acm.old` is the backed-up pre.4. Executable SHA-256 `bbd2d76d0c286bd04ab52d56151cd0552f8f173990a9d41b95805d7f7642607c` |
| Backups | Before each pass: `~/.acm` without client version directories, the tracked client config files, `acm`, and `acm.old`, with SHA-256 manifests; directory 0700, files 0600 |
| Host timer | `go run ./internal/performance --binary ~/.local/bin/acm` (Go 1.26.1, harness at the pre.5 commit): a staged copy of the installed binary, loopback fixtures, temporary homes, 25 samples per core case, exit 0, 73 of 73 targets |
| Docker | `acm-switch-test` rebuilt from the pre.5 workspace with `--pull=false --network=none`; default suite, race, vet, gofmt, four cross-builds, and both timer modes (default and `--binary`) met all 73 targets |

## Round 10 environment

| Item | Value |
| --- | --- |
| Host | Author's Linux machine |
| Branch | `dev` at the release tagged `v0.1.0-pre.2`, with round 10 workspace changes pending commit |
| Installed binary | `0.1.0-pre.2`, installed manually from the published Linux archive after SHA-256 verification. The saved channel is `pre`. `acm.old` is `0.1.0-pre.1`. `acm version` and `acm help` exited 0, and help shows the redesigned grammar. |
| Test image | `acm-switch-test`, final review rebuild, image ID `sha256:5d3ba02607fa87fe9399f5eb56c376990d1edf59fcee5dd148b1ecb26d76cfaf`, Go 1.22.12 linux/amd64 |
| Docker build | `docker build --pull=false --network=none -f Dockerfile.test -t acm-switch-test .`, with the cached base image |
| Final solo performance run | 2026-12-09, exit 0, all 69 cases met. Host load averages at start were 46.05, 47.36, and 47.49. Codex config-switch p95 was 30.503 ms against 50 ms. Upgrade-check p95 was 16.430 ms against 1,000 ms. |

The final measurement used `docker run --rm --network=none --entrypoint go acm-switch-test run ./internal/performance` after the other Docker work finished. Docker walkthroughs used temporary homes and stand-in clients. The installed-binary drill ran separately on the host.

## Round 10 workspace

The published `0.1.0-pre.2` binary provides the host evidence. The final Docker evidence comes from the workspace with the round changes pending commit. The rebuilt image includes `go.mod`, `go.sum`, `cmd/`, `internal/`, `deploy/`, and `vendor/`. Installer and README walkthroughs used the workspace files with temporary homes. Both release builds used the same fixture source and commit metadata.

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

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

The core path includes installing acm, installing Codex, Claude, Gemini, and Grok into `~/.acm/clients`, creating or importing a config, overlaying it on the live files, showing and editing it, renaming it, adopting older state with `client migrate`, announcing a new version without installing it, turning client self-update off, upgrading on an explicit channel, and handing the terminal back after exit and suspend.

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | Image tests cover client install staying inside the acm prefix, create leaving live files unchanged, an overlay keeping fields the config does not set, show not printing a planted key, a newer version announced and not installed, client self-update turned off at launch, `--pre` not writing the channel file, and the terminal putting echo back after exit and suspend | Met. `TestManagedClientInstallStaysInsideAcmPrefix`, `TestSwitchCreateWritesAccountWithoutTouchingLive`, `TestStackSwitchOverlaysSetFieldsAndRestoresBase`, `TestSwitchShowHidesSecrets`, `TestClientPromptReportsNewerVersionWithoutInstalling`, `TestManagedLaunchDisablesClientSelfUpdate`, `TestUpgradeChannelFlagDoesNotSave`, `TestRunAttachedRestoresEchoAndModes`, `TestRunAttachedRestoresTerminalWhileClientIsStopped`. All passed in the image |
| L1 | The CLI reports `acm ui` as an unknown command | Met. Inside the container, `acm ui` exited 2. stderr was `acm: error: unknown command "ui".`, then `Usage: acm`, then `Run 'acm help' for details.` |
| L2 | The author, with the acm installed on this machine, installs a client, creates or imports a config, switches, views, and edits | **Met on 2026-12-10.** In a disposable HOME with no `.acm`, installed `0.1.0-pre.5` ran `client install gemini` (exit 0, 17.3 s, a real npm fetch; `current` points at the installed version; new directories 0700). Following the README empty-home path: `config create` (with `--api-key-stdin`), `show`, `edit --description`, `use`, `status`, a second config with an endpoint, `use` it, `use` back, `import`, `show`, and `diff` all exited 0 in 6–50 ms. On the live home, `config import`, `use`, `status`, `diff`, `use` back, and `remove` exited 0. |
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
- The host read path ran on the published `0.1.0-pre.2`. The Gemini and Grok round trip stayed unmeasured because each had one saved config.
- A real client download ran only on the author's machine (2026-12-10); image tests use a stand-in fetch.
- There is no record of a second user.

## quality

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | After `config use`, fields the config sets become the selected config, and fields it does not set stay on the live files | Met. In the container, a planted `sandbox_mode = "read-only"` line was saved to base, then `acm config use codex other` exited 0. The sandbox line remained, and the model line was `model = "other-model"`. `TestStackSwitchOverlaysSetFieldsAndRestoresBase`, `TestSwitchKeepsDotaiFrameworkFields`, `TestSwitchGeminiKeepsFrameworkAndReplacesAccount`, and `TestSwitchGrokKeepsPermissionAndReplacesAuth` passed |
| L1 | Creating a config does not change live files; incomplete input is refused; an incompatible Codex switch is refused before any write | Met. `TestSwitchCreateWritesAccountWithoutTouchingLive`, `TestSwitchCreateRejectsIncompleteInput`, and `TestCodexSwitchRejectsIncompatibleBeforeWriting` passed. `acm config create` with no client exited 2 and named `<client>`. `acm config create codex` exited 2 and named `<name>` |
| L1 | show output does not contain the planted key, and it shows whether a key is set | Met. `TestSwitchShowHidesSecrets` passed. `acm config show codex work` exited 0 and printed `key: set`. The planted key was absent from show, status, list, diff, and doctor |
| L1 | Claude is compared by identity. A sparse patch does not match live files that have a key. Several configs with the same identity are disambiguated by the active record | Met. `TestClaudeIdentityIgnoresSparsePatch`, `TestClaudeAPIKeyHelperIsIdentity`, and `TestDuplicateAccountUsesActiveRecord` passed |
| L1 | A Claude switch follows `settings.json` in the saved config and rewrites a conflicting old patch first | Met. `TestClaudeSwitchRewritesConflictingPatchFromSettings` passed |
| L1 | Compare the target, the last applied record, and the live files. On a conflict, stop before writing. A cancelled switch writes nothing | Met. `TestBaselineStaysWhenSnapshotChanges`, `TestThreeWaySwitchKeepsLiveOrStops`, `TestSwitchDiffApplyAndConflictConfirm`, and `TestStackEditStopsWhenLiveAlsoChanged` passed. With an unsaved model edit, `acm config use codex work` exited 2, said nothing was changed, and named `--save` or `--discard` |
| L2 | One real switch on the author's machine matches the rules above | **Met on 2026-12-10.** On the live Gemini files with installed pre.5: the first switch to an imported copy of the live config wrote nothing (no backup line; `.env` inode and mtime unchanged). Switching to a second config changed exactly the tracked fields (`GEMINI_API_KEY`, `GEMINI_MODEL` added, `GOOGLE_GEMINI_BASE_URL` removed, `model.name`) and nothing else. Switching back left `.env` and `settings.json` byte-identical to the starting hashes without repair, and `config diff` showed no changes. On pre.4 the same round trip had added a blank line; that was fixed in round 13. Repeated on installed pre.6 and again on pre.7 with a placeholder config: `.env` changed exactly `GEMINI_API_KEY`, `GEMINI_MODEL` (added), and `GOOGLE_GEMINI_BASE_URL` (removed), `settings.json` changed only `model.name`, and switching back was byte-identical with no key text in the switch record. On pre.9 a placeholder Codex config created with `--endpoint-file` and `--api-key-stdin` switched in and back in 33–34 ms with `auth.json` and `config.toml` byte-identical afterwards. |
| L3 | Core correctness has automated tests, known gaps are written down, and another user gets the same result | Tests partly met. Another user not measured |
| L4 | Failure modes are handled and measured against written targets | Not met. There is no written quality target beyond the tests |
| L5 | Measured continuously, regressions caught automatically | Not met |

Evidence added since round 6:

| Behaviour | Evidence |
| --- | --- |
| Config stack with base and overlay | The container transcript in the first L1 row, and `TestStackSwitchOverlaysSetFieldsAndRestoresBase` |
| Unsaved-edit detection, `save --to`, and `discard` | `acm config save codex` exited 2 and named `--to`. `acm config save codex --to base --yes` exited 0. `acm config discard codex` exited 2 and named `--yes`. `acm config discard codex --yes` exited 0. `TestStackSaveAndEditRequireSeen` and `TestRemoveCurrentChecksUnsavedChangesFirst` passed |

Gaps: `.env` input the line editor cannot read the way Gemini's dotenv does (a quote opening on the next line, a BOM before the first assignment) and restoring removed assignments after several switches or a user comment edit are open as R1 and R2 (round 14).

## reliability

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | `docker run --rm --network=none acm-switch-test` exits 0 | Met on the final rebuild. CLI 36.228 s, core 25.503 s. |
| L1 | `go test -race ./...` in the same image exits 0 | Met on the final rebuild. CLI 38.331 s, core 76.372 s. |
| L1 | `go vet ./...` exits 0 and `gofmt -l internal` is empty | Met on the final rebuild. Vet exited 0 and gofmt listed no files in `internal` or `deploy`. |
| L1 | The terminal puts echo back after the child exits; while the child is suspended, acm hands the terminal back | Met. `TestRunAttachedRestoresEchoAndModes`, `TestRunAttachedRestoresTerminalWhileClientIsStopped` |
| L1 | Upgrade refuses to write on a checksum mismatch; a failed schema fetch keeps the last usable copy; a backup is written only when the record cannot rebuild the content; the newest 20 switch backups are kept | Met. `TestUpgradeRejectsChecksumMismatch`, `TestSchemaUpdateKeepsLastGoodCopyWhenFetchFails`, `TestSwitchBacksUpOnlyWhatTheRecordCannotRebuild`, `TestSwitchBackupsArePrunedToTwenty`, `TestStackRestoreBacksUpLive`. The older tests that required a backup before every switch are gone. These tests are the current names |
| L1 | When a Claude config file is damaged or unreadable, status and switch both fail and do not write the active record | Met by `TestAccountReadErrorsFailWithoutActiveRecord`. A damaged-file walk was not repeated in the container this round |
| L1 | When a Codex switch fails on a later write, it puts the live files back | Met. `TestCodexSwitchRestoresFilesAfterAuthWrite` |
| L1 | When the target lacks a whole file, only the session credential file is removed, and only after a backup | Met. `TestGeminiSwitchKeepsRemovedOAuthInBackup`, `TestSwitchRemovesOnlySessionCredentialsWhenFileIsAbsent` |
| L2 | On the author's machine, a failed upgrade or client update leaves a previous copy that can still be used | **Met on 2026-12-10.** A Gemini update pinned to a version npm does not have exited 1 in 585 ms, kept the `current` link, shim bytes, and version directories, and the launcher still resolved inside the prefix; the message names `client pin` and `client unpin`. The host timer rejected 25 checksum-mismatched upgrades of a staged copy of installed pre.5; after each, the copy's digest was unchanged and `acm version` ran from it. The same check passed again on installed pre.6 (p95 9.0 ms). |
| L2 | After a restart, use can continue without a manual repair | **Met on 2026-12-10 on the author's macOS machine** (pre.6). Before the restart Gemini had two placeholder configs and had switched three times. The first acm command after boot found the same live file digests, `current` link, shim, binary, file modes, and active config, with no recovery pending. Two switches after the restart exited 0 (100 and 74 ms) and left the live files byte-identical. A Linux restart is not measured; the author declined it on 2026-12-09 and 2026-12-10. |
| L3 | The core path has automated tests, known gaps are written down, and another user can reproduce them | Tests partly met. A host binary rollback and restore were completed. Restart (macOS) and client-update failure were measured for L2 on 2026-12-10; independent reproduction and the round 15 recovery gaps (S5–S7) remain. |
| L4 | Failure modes are handled against written targets, and someone other than the author can operate it | Not met |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met. The final Docker verification included a race run. |

Evidence added since round 6:

| Behaviour | Evidence |
| --- | --- |
| Backups only when needed, 20 kept, and `config backups` | The two backup tests above passed. Before any backup, `acm config backups` and `acm config backups --json` exited 0, and the JSON object had an empty list. After a removal, `acm config backups codex` exited 0 and printed one `switch` row and one `removed` row |
| Lock-free reads showing `busy` | `TestReadCommandsDoNotWaitOnALock` passed. A lock was not held in the container walk |
| Versioned shims | After `client list`, the Codex shim began `#!/bin/sh` and `# generated by acm 0.1.0-dev; protocol 2`. The walk binary was built without version ldflags, so that version string is the default. `TestClientCommandsRewriteOldShims` passed |
| Schema fetch decoupled from other commands | `acm schema list` and `acm schema show codex` exited 0. `acm schema update codex` with the network off exited 1 and said the stored schema and its source were not changed. The call failed at once; the 15 s bound was not timed. `TestSchemaFetchIsOnlySchemaUpdate` passed |
| Interrupted switch | `TestStackInterruptedSwitchHasOneWayOut` passed. It was not walked in the container |
| Upgrade download and replacement, 2026-12-09 | Docker exercised a steady archive transfer beyond 30 s, a five-second idle stall, a shared checksum-and-archive budget, blocked output, competing upgrades, and process termination before promotion, after promotion, and after publishing `.old`. The live executable remained runnable at each kill point. See G1 for remaining interruption and retry cases. |
| Installer recovery, 2026-12-09 | The shell fixture verified that a wrong staged version or failed promotion or channel write preserved the existing executable, rollback copy, and channel. PowerShell limits and fallback ordering were checked by source inspection and a stand-in. |
| Saved channel, 2026-12-09 | `ReadUpdateChannel` now reads a regular file of at most 4 KiB. `TestReadUpdateChannelRejectsOversizeAndPipe` covered an oversized file and a FIFO. |

`acm client update --check` with the network off exited 0 and printed `unknown` for each planted client. A failed lookup did not fail the command.

Gaps:

- `client update --check` exits 0 when the latest version cannot be read. Client-update and npm failure recovery are G7.
- The host rollback drill switched between runnable binaries. Boot integration was inspected read-only. Recovery across a reboot and host logs after an interrupted replacement remain unmeasured.
- Carried separately: client notice writes under stderr backpressure, a failed client refresh write that starts another refresh, and the performance timer keeping child output in memory.

## security

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | show, status, list, diff, and doctor do not contain the planted key, and show reports whether a key is set | Met. `TestSwitchShowHidesSecrets` and `TestSwitchDiffListsTrackedAndUntrackedWithoutSecrets` passed. In the container, show, status, list, diff, and doctor, including `--json`, did not contain the planted key. show printed `key: set`. JSON show had `"key_set": true`. The older current-command redaction tests are gone; status and doctor were checked in their place |
| L1 | Upgrade refuses a bad checksum and a plaintext asset or redirect, and a failed upgrade does not print the fixture URL | Met. `TestUpgradeRejectsChecksumMismatch`, `TestUpgradeRejectsNonHTTPSAssetAndRedirect`, and `TestRunUpgradeFailureStagesPreserveBinaryAndRedactURLs` passed. A loopback curl walkthrough also rejected a downgrade to HTTP. |
| L1 | Client install writes under the acm prefix, and npm arguments do not include a global install | Met. `TestManagedClientInstallStaysInsideAcmPrefix`, `TestNPMPrefixArgsStayInsideAcmPrefix` |
| L1 | Client self-update is turned off, and a newer version only prints a notice | Met. `TestManagedLaunchDisablesClientSelfUpdate`, `TestClientPromptReportsNewerVersionWithoutInstalling` |
| L2 | On the author's machine, permissions of saved config files and the channel file have been checked, and the check record does not contain config bodies | **Met on 2026-12-10.** `~/.acm/configs`: 13 directories 0700, 25 files 0600; `applied`: directories 0700, files 0600; `backups` 0700; `update.json` 0600; the live credential files of all four clients 0600. The record holds modes and counts only. After the pre.5 upgrade alone, `~/.acm`, `bin`, `clients`, and `libexec` went from 0775 to 0755 and the four active client version trees had no group- or other-writable entry (2,138 such entries before). Older inactive version trees kept their old modes until round 14: on pre.6 an `acm upgrade` repaired them (1,069 entries) and named the four exposed versions. `update.json` 0600 again on pre.6 and pre.7 (pre.7: configs 13 directories 0700 and 25 files 0600, applied 5 and 13, live credential files 0600); the macOS pre.6 drill found `~/.acm` 0700, configs and applied directories 0700 and files 0600. On pre.9 the Codex `auth.json` stayed 0600 through a placeholder switch and back; `libexec/npm-bin` is 0700 and holds only the generated wrapper; `config show` text and JSON print `key: set` and endpoint path shape only. |
| L3 | Core security paths have automated tests, and known gaps are written down | Tests partly met. Signatures, host permissions, and an independent operator not measured |
| L4 | Updates are signed, and someone other than the author can follow the written steps without pasting a key into a conversation | Not met. The workflow verifies the draft assets before publishing and ships SHA-256 checksums. Signed provenance remains G5. |
| L5 | Measured continuously, regressions caught automatically | Not met |

There is no Web UI, so there is no Web login, CSRF, or listen address to measure.

The 2026-12-09 installer fixtures checked private staging and channel file permissions. Curl receives authorization from a private file. The release package-script fixture checked the token-free remote and arguments and the Actions mask command for the derived credential. Windows state-directory ACL and byte limits were checked by source inspection and a stand-in. G2 covers remaining installer issues and G5 covers provenance. Host credential-file permissions were measured on 2026-12-10 (L2 row). Round 15 review gaps S2–S4 and S8 are listed under Round 15 open gaps.

## ux

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | An unknown command gives one sentence and points at `acm help`; `acm help` exits 0 | Met. `acm ui` exited 2 and pointed at `acm help`. `acm help`, `acm help config`, and `acm help config use` exited 0. `acm config`, `acm client`, and `acm schema` exited 0 and printed that noun's help |
| L1 | Non-interactive create exits 1 when the client is not installed and says it is not installed; interactive create asks for the missing fields; color is applied only to terminal output | Met. `TestSwitchCreateRequiresInstalledClient`, `TestSwitchCreatePromptsForAccountFields`, and `TestRunListColorsOnlyForTerminal` passed. The timer's create-missing-client cases completed, so those assertions held. A TTY prompt was not walked |
| L1 | After an interactive client exits or is suspended, terminal echo comes back | Met. See the two terminal tests under reliability |
| L1 | Exit codes are 0, 1, and 2. Without a TTY, a missing answer exits 2 and names the flag | Met for the commands walked. Successes exited 0. After rename, `acm config show codex work` exited 1. Missing arguments and `acm ui` exited 2. `acm config save` without `--to`, and `acm config discard` without `--yes`, exited 2 and named the flag. `TestErrorLinesHaveTheShape`, `TestFailuresHaveErrorShape`, `TestArgumentErrorsNameTheArgument`, and `TestClientMigratePromptsAndFlags` passed |
| L1 | Read commands accept `--json` | Met. `acm version --json`, `acm doctor --json`, `acm client list --json`, `acm config list --json`, `acm config status --json`, `acm config diff --json`, `acm config show codex work --json`, and `acm schema list --json` exited 0. `TestJSONShapesArePinned` passed |
| L2 | The author completes the core path on this machine without reading source, and the main unclear errors are listed | **Met on 2026-12-10.** The README empty-home path, done with Gemini on installed pre.5 in a disposable HOME, completed from install to switching back and import. The only error met: `config create` off a terminal without a key exited 2 with "the API key needs an answer. Nothing was changed. Run again on a terminal or with --api-key-stdin.", and the retry with that flag succeeded. Unclear messages found on pre.4 (a backup line on an identical first switch, "installed" for an already installed client) were fixed and rechecked on pre.5; `acm upgrade` off a terminal names `--yes`. Not walked: the literal Codex example and the hidden key prompt on a terminal. |
| L3 | Another user completes the CLI core path without asking the author; gaps are written down | Not measured |
| L4 | Someone other than the author can operate it, and the next step on failure is plain language | Not met. The error lines that were walked name a next command. There is no Web UI and no narrow screen |
| L5 | Measured continuously, regressions caught automatically | Not met |

`TestStatusAndListWords` passed. The words it checks are `not configured`, `unknown`, `not imported`, `not installed`, `detached`, and a current config with no extra word. `TestCommandTableMeetsGrammar` passed.

On 2026-12-09, the revised upgrade fixtures verified that network failure hints preserve `--check` and `--pre`. JSON and text report the result of shim refresh. A failed refresh exits 1 and leaves the updated executable in place. Windows reports up-to-date as success and gives the unsupported self-update instruction before any confirmation for an install. The README recovery commands were walked with offline fixtures.

## performance

**Current L2 (2026-12-10). Target L4, confirmed on 2026-12-06.**

The final solo run on 2026-12-09 used the image and load averages in the environment table. It exited 0. The table uses all 69 results from that run.

The timer builds acm at synthetic version `0.1.0`, with a temporary HOME, stand-in clients, and an HTTPS fixture inside the container. Values are in milliseconds, and p95 is the nearest rank printed by the timer.

| Case | n | median | p95 | Target | Verdict |
| --- | ---: | ---: | ---: | --- | --- |
| version | 25 | 1.209 | 2.691 | p95 ≤ 100 | met |
| config diff | 25 | 1.679 | 3.764 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| config list | 25 | 3.145 | 5.715 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| codex config show | 25 | 1.388 | 3.442 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| codex config use | 25 | 27.872 | 30.503 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex unsaved edits | 25 | 1.617 | 3.552 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex create | 25 | 24.343 | 33.636 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| codex create missing client | 25 | 1.241 | 3.846 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude config show | 25 | 1.435 | 3.481 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| claude config use | 25 | 22.071 | 29.902 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude unsaved edits | 25 | 1.638 | 4.303 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude create | 25 | 18.916 | 22.730 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| claude create missing client | 25 | 1.185 | 4.386 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini config show | 25 | 1.372 | 3.085 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| gemini config use | 25 | 25.079 | 26.875 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini unsaved edits | 25 | 1.675 | 2.962 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini create | 25 | 18.733 | 21.468 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| gemini create missing client | 25 | 1.208 | 3.950 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok config show | 25 | 1.394 | 2.839 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| grok config use | 25 | 22.114 | 23.764 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok unsaved edits | 25 | 1.608 | 1.951 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok create | 25 | 13.184 | 14.316 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| grok create missing client | 25 | 1.150 | 1.969 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated config list | 25 | 7.534 | 10.567 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated codex config diff | 25 | 1.947 | 3.206 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated codex config use | 25 | 29.843 | 38.639 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated claude config diff | 25 | 2.243 | 5.503 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated claude config use | 25 | 22.730 | 28.716 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated gemini config diff | 25 | 2.151 | 4.751 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated gemini config use | 25 | 25.969 | 29.363 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| populated grok config diff | 25 | 1.967 | 3.477 | p95 ≤ 100, fixture p95 ≤ 50 | met |
| populated grok config use | 25 | 22.764 | 31.017 | p95 ≤ 300, fixture p95 ≤ 50 | met |
| shim slow registry entry overhead | 2 | 6.677 | 7.406 | median ≤ 20, p95 ≤ 50 | met |
| shim unavailable registry entry overhead | 2 | 5.043 | 5.382 | median ≤ 20, p95 ≤ 50 | met |
| shim recovered registry entry overhead | 2 | 5.653 | 6.390 | median ≤ 20, p95 ≤ 50 | met |
| codex bin missing entry overhead | 100 | 5.494 | 11.171 | median ≤ 20, p95 ≤ 50 | met |
| codex bin missing handback overhead | 100 | 2.515 | 5.839 | median ≤ 20, p95 ≤ 50 | met |
| codex bin expired entry overhead | 100 | 5.788 | 11.373 | median ≤ 20, p95 ≤ 50 | met |
| codex bin expired handback overhead | 100 | 2.716 | 5.841 | median ≤ 20, p95 ≤ 50 | met |
| codex bin fresh entry overhead | 100 | 3.805 | 7.087 | median ≤ 10, p95 ≤ 25 | met |
| codex bin fresh handback overhead | 100 | 1.552 | 5.172 | median ≤ 10, p95 ≤ 25 | met |
| claude bin missing entry overhead | 100 | 5.536 | 10.113 | median ≤ 20, p95 ≤ 50 | met |
| claude bin missing handback overhead | 100 | 2.608 | 6.152 | median ≤ 20, p95 ≤ 50 | met |
| claude bin expired entry overhead | 100 | 5.744 | 9.626 | median ≤ 20, p95 ≤ 50 | met |
| claude bin expired handback overhead | 100 | 2.776 | 5.417 | median ≤ 20, p95 ≤ 50 | met |
| claude bin fresh entry overhead | 100 | 4.191 | 7.419 | median ≤ 10, p95 ≤ 25 | met |
| claude bin fresh handback overhead | 100 | 1.052 | 3.341 | median ≤ 10, p95 ≤ 25 | met |
| gemini bin missing entry overhead | 100 | 5.529 | 9.250 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin missing handback overhead | 100 | 2.709 | 5.688 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin expired entry overhead | 100 | 5.412 | 8.504 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin expired handback overhead | 100 | 2.626 | 5.563 | median ≤ 20, p95 ≤ 50 | met |
| gemini bin fresh entry overhead | 100 | 4.667 | 8.221 | median ≤ 10, p95 ≤ 25 | met |
| gemini bin fresh handback overhead | 100 | 2.462 | 3.918 | median ≤ 10, p95 ≤ 25 | met |
| grok bin missing entry overhead | 100 | 5.328 | 9.987 | median ≤ 20, p95 ≤ 50 | met |
| grok bin missing handback overhead | 100 | 2.654 | 6.989 | median ≤ 20, p95 ≤ 50 | met |
| grok bin expired entry overhead | 100 | 5.482 | 9.243 | median ≤ 20, p95 ≤ 50 | met |
| grok bin expired handback overhead | 100 | 2.560 | 6.421 | median ≤ 20, p95 ≤ 50 | met |
| grok bin fresh entry overhead | 100 | 4.462 | 8.631 | median ≤ 10, p95 ≤ 25 | met |
| grok bin fresh handback overhead | 100 | 1.457 | 4.044 | median ≤ 10, p95 ≤ 25 | met |
| upgrade check | 25 | 12.349 | 16.430 | p95 ≤ 1000 | met |
| upgrade checksum mismatch | 25 | 16.396 | 30.923 | p95 ≤ 300 | met |
| upgrade stall later page total | 1 | 10009.842 | 10009.842 | p95 ≤ 11000 | met |
| upgrade stall later page first output | 1 | 1001.204 | 1001.204 | p95 ≤ 1500 | met |
| upgrade stall latest total | 1 | 10010.804 | 10010.804 | p95 ≤ 11000 | met |
| upgrade stall latest first output | 1 | 1002.066 | 1002.066 | p95 ≤ 1500 | met |
| upgrade stall checksum body total | 1 | 5023.948 | 5023.948 | p95 ≤ 6000 | met |
| upgrade stall checksum body first output | 1 | 18.244 | 18.244 | p95 ≤ 1000 | met |
| upgrade stall archive body total | 1 | 6022.888 | 6022.888 | p95 ≤ 7000 | met |
| upgrade stall archive body first output | 1 | 19.584 | 19.584 | p95 ≤ 1000 | met |

`TestBatchDirSyncsDefersAndClears` passed in the rebuilt image.

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | In the stated container and fixtures, sample each core command at least 20 times. Read p95 ≤ 100 ms. Switch and non-interactive create p95 ≤ 300 ms. Local upgrade check p95 ≤ 1,000 ms. Fixture p95 ≤ 50 ms for the applicable switch, list, diff, show, and create cases in both HOMEs | Met. The final solo run used 25 samples for those cases and passed every target. |
| L2 | The author remeasures with the acm installed on this machine. Read p95 ≤ 100 ms. Switch, create, create when not installed, and checksum failure p95 ≤ 300 ms | **Met on 2026-12-10.** Host timer on a staged copy of installed pre.5 (see Round 13 environment), load average 59.9 to 60.3: highest read p95 9.7 ms (populated config list; config status 5.1, client list 5.3); highest switch or create p95 32.7 ms (populated Gemini config use); create when not installed 7.2 ms; upgrade checksum mismatch 18.8 ms. All 73 targets met, including the 50 ms fixture caps. Installed pre.6 at load about 2: 76 of 76 targets; highest read p95 5.2 ms; switch 40.7 ms (Codex, under the 50 ms cap); create 26.3 ms; create when not installed 2.1 ms; checksum mismatch 9.0 ms; `client run` with an npm-sized tree 11.1 ms. Installed pre.7 at load about 4.6: 76 of 76; read p95 5.9 ms; switch 45.2 ms and create 46.2 ms (under the 50 ms cap with little headroom); create when not installed 2.0 ms; checksum mismatch 12.3 ms. Installed pre.9 at load about 2.6–3.1: 77 of 77; read p95 4.9 ms; switch 41.7 ms (populated Gemini); create 25.4 ms; create when not installed 1.8 ms; checksum mismatch 9.0 ms; shim registry overhead 5.2 ms. |
| L3 | An independent operator remeasures, at least 20 times per core command and at least 100 pairs per managed client's `~/.acm/bin` entry and cache state. Fresh cache median ≤ 10 ms and p95 ≤ 25 ms. Missing and expired cache median ≤ 20 ms and p95 ≤ 50 ms | Container fixtures met the targets. Independent operation remains unmeasured. |
| L4 | An independent operator checks failures. A stalled release check reports the error when the 10 s lookup deadline expires. A download cancels after 45 s without receiving data. Not installed, checksum failure, and unsaved-edit cancel meet their p95 caps | Container fixtures met the targets. Independent operation and the fixed updater against a real release remain unmeasured. |
| L5 | Measured continuously, regressions caught automatically, capacity and cost planned | Not met. The revised release workflow logs an advisory performance run in Docker after the tests. The README requires a passing solo measurement on the release candidate before publishing. |

Gaps:

- Performance with the installed version was measured on 2026-12-10. A real client, real npm dependency trees for `client list` (R9), and an independent operator remain unmeasured.
- Shared-source archive checksums and signed provenance are G5.
- Carried: install and batch update have no shared cancel boundary, time to usable output from a real client after a switch, and the timer keeping child output in memory.

## operations

**Current L2. Target L4, confirmed on 2026-12-06.** The round 10 host drill met the uninstall, rollback, and boot-integration criterion. On 2026-12-09 the host completed a saved-channel self-update from `0.1.0-pre.3` to `0.1.0-pre.4`, which closed G6 and met the second L2 check. On 2026-12-10 the same channel self-updated to `0.1.0-pre.5` with `acm upgrade --yes` in 12.3 s; `acm.old` is the backed-up pre.4. Round 11 used the workspace build in Docker. Round 25 (2026-12-13) re-ran the operations paths on the workspace build in offline Docker, added signed releases, the withdrawal policy, the performance-gate record, and the committed walkthrough harness. Operations stays L2: L3 still needs another user to finish install, upgrade, and rollback from the docs, and L4 needs hosted operation by someone other than the author.

| Level | Checkable statement | 2026-12-09 |
| --- | --- | --- |
| L1 | The acm installed on this machine answers `version` and `help` | Met. Both exited 0 on the manually installed `0.1.0-pre.2`. Help shows the redesigned grammar. |
| L1 | Image tests cover verified installation, checksum refusal, confirmation, package-managed installs, explicit channel selection and persistence, and Windows check and self-update behavior | Met; rechecked 2026-12-13, when the round 25 Docker suite with signature refusal, withdrawal, and package-managed formal-only cases passed. The final round 11 Docker suite passed. It covered checksum acceptance and refusal, confirmation and a competing install, package-manager instructions, stable and pre selection, one-shot `--pre`, and Windows up-to-date and unsupported paths. |
| L2 | The author completes one upgrade on the saved channel, and the old binary still runs if it fails | **Met on 2026-12-09.** `0.1.0-pre.3`, the first release with the fixed updater, was installed by the README pinned bootstrap with `ACM_CHANNEL=pre` (94 s, checksum verified, `acm.old` byte-identical to the previous build). After `0.1.0-pre.4` was published, `acm upgrade --check` on the saved `pre` channel selected it, and `acm upgrade --yes --json` exited 0 in 95 s with `status: updated`, `shims: refreshed`, and `rollback: published`. `acm.old` was byte-identical to the pre.3 backup and reported pre.3; shims and the npm wrapper carried the pre.4 header; the channel stayed `pre`; no recovery directory remained; a second check reported `up-to-date`. In round 10 the old updater's three failed attempts left the previous executable runnable. |
| L2 | Uninstall, rollback, and boot integration are checked on the author's machine | **Met.** Restored pre1 from `acm.old` and confirmed its version. Pre1 still listed managed clients and lacked the newer `config list` command. Restored pre2, moved the uninstall files to backup, and confirmed acm and its shims were absent from PATH. Read-only before and after scans found no acm-owned systemd, cron, launch-agent, or shell startup entries. The pre2 restore matched all 7,008 file checksums and the recorded modes and link targets. Boot evidence is the registration scan. |
| L3 | Install, upgrade, and rollback have automated tests, and another user can finish them from the docs | Partly met. The author completed manual install, uninstall, and rollback on the host in round 10. Round 11 offline fixtures exercised the revised instructions. Independent operation and the committed installer harness remain open. On 2026-12-13 the offline installer, README, package, and release walkthroughs were committed under `deploy/testdata/operations` and passed in Docker; independent operation remains open. |
| L4 | Publishing, checksum, and channel rules can be operated by someone other than the author against the written targets | Open. The published `v0.1.0-pre.2` predates the revised workflow. Round 11 fixtures covered draft repair, published-release reconciliation, package hash verification, and independent retry paths. Hosted publication, native package managers, and independent operation remain open. On 2026-12-13 release fixtures covered signing, the exact-commit gate record, withdrawal, signed-only Latest reconciliation, and package retry from signed release assets; hosted and independent operation remain open. |
| L5 | Measured continuously, capacity and cost planned | Open. The workflow includes an advisory measurement and the release instructions include an operator gate. |

| Round 10 evidence | 2026-12-09 result |
| --- | --- |
| Pre1 backup and channel | The initial source comparison found live Grok writes. A fresh backup after Grok exited matched 7,004 files and the directory layout. The host channel was recorded before and after setting `pre`. |
| Release and manual installation | `v0.1.0-pre.2` was published with all 11 assets: six platform archives, `checksums.txt`, both installers, the Homebrew formula, and the Scoop manifest. The Linux archive took 106.815 s to download and passed its SHA-256 check before installation. Pre1 became `acm.old`. |
| First host commands and migration | `client list` rewrote four client shims and the npm wrapper with the pre2 generator header. Reads added `active-retired` markers for Codex, Claude, and Gemini. The live Codex and Claude config fingerprints were unchanged. |
| Host reads and switch coverage | Help, client and config lists, status for all four clients, diff for the three applied configs, backups for all four, doctor, and the pre2 upgrade check exited 0. Doctor skipped the shell-alias probe to avoid interactive startup. The final check reported `up-to-date` on `pre`. Gemini and Grok each had one saved config, so the round trip stayed unmeasured and their live files matched pre1. |
| Download and replacement in the workspace | The updater allows one hour for the checksum and archive together, with a five-second idle timeout and 1 MiB checksum and 64 MiB archive caps. Offline tests installed a steady archive that took more than 30 s, exercised stalls and blocked output, verified snapshot identity before confirmation, and tested interrupted promotion and rollback publication. |
| Installers and recovery in the workspace | Linux fixtures covered curl-only HTTPS, connect and idle bounds, size limits, release selection, checksum refusal, staged version checks, and recovery from failed promotion or channel write. The README walkthroughs covered staged state restore, rollback, and uninstall. PowerShell's 1 MiB checksum, 64 MiB archive, and 96 MiB expansion caps were checked by source inspection and a stand-in. Homebrew and Scoop commands used stand-ins. |
| Release workflow in the workspace | Two builds with the same fixture commit metadata produced 11 byte-identical outputs. Fixtures verified the draft asset set before publishing, refused to change a published release, and retried package metadata independently. Both package descriptions use current client terminology. The workflow logs an advisory Docker performance measurement. |
| Final review and verification | Five reviewers participated in each of three reviews. All five judged operations to block launch in the final review. The final cached-base Docker rebuild, default suite, race suite, vet, formatting check, and one solo run all passed. |

### Round 11 evidence

| Gap | Verified on 2026-12-09 |
| --- | --- |
| G1 · Updater edges | `TestUpgradeRefusesReplacementBeforeQuery` verified on Linux with procfs that replacing the executable at its install path before the CLI snapshot caused exit 1 with zero release requests. The competing executable stayed live and the seeded `acm.old` was preserved byte for byte. `TestUpgradeReplacementSurvivesProcessKill` covered three SIGKILL points with built executables and checked that both CLI restart forms reported recovery, including after `acm.old` publication and when the new binary was already current. The README describes each layout and how to finish or discard recovery. `TestUpgradeJSONReportsFailedRollbackWithRefreshedShims` verified `rollback: failed` with `shims: refreshed`. `TestUpgradeReportsRetainedRecoveryWhenCleanupFails` verified that a later check still reports retained recovery. `TestUpgradeStableCheckReportsVersionOlderThanLocalPre` confirmed that text and JSON name the formal Latest and report that the installed pre-release is newer. |
| G2 · Installers | Debian and BusyBox fixtures verified the shared updater lock, the no-`flock` compatibility path, bounded REST release selection from compact and reordered JSON, strict release flags, and the curl 7.83.0 minimum. The Unix installer preserved a runnable live binary and rollback in all 28 TERM and INT cases. A real-curl loopback TLS fixture verified a 32 s steady archive transfer and preservation of both binaries after an 11 s stall. Installer and manual-install fixtures repaired an unreadable live executable while keeping the runnable `acm.old`. The README fixture surfaced script download failure before execution, used the release-attached installer for pins, and walked the default-branch bootstrap against loopback assets. PowerShell stand-ins checked exclusive locking, recovery order, a held native stdout pipe and its deadline, the 4 MiB metadata cap, private REST asset downloads with scoped credentials, and pinned ZIP verification and extraction. |
| G3 · Rollback and uninstall | The Unix README walkthrough refused an invalid rollback binary or archive manifest before moving state. An injected failure on the second directory move exercised continuation and reversal with retained copies. Standalone restore and uninstall exercised the shared lock and pending recovery checks. PowerShell stand-ins modeled restore into vacant directories, continuation and reversal, and private staging and restore ACLs. The Windows instructions name `acm.old` and use `acm upgrade --check --pre` before a pinned install. Homebrew and Scoop stand-ins verified the PATH-resolved version, including Scoop's side-by-side path that retains the working app. `TestDetectPackageManagerInstall` and `TestDetectPackageManagerInstallScoopRoots` covered versioned Homebrew and regular, custom, global, and rollback Scoop paths. |
| G4 · Release | GitHub CLI fixtures verified draft repair for empty, truncated, or incomplete assets, rerun after publication followed by runner failure, and reconciliation of the highest published formal release after out-of-order publication or Latest pointer drift. Workflow checks covered per-tag runs, the formal publication queue, separate package queues, and job deadlines. Fixtures verified independent Homebrew and Scoop publication and refusal of same-size substituted package metadata on automatic jobs and manual retries. README command stand-ins verified that the solo performance gate measures the exact candidate commit and that failed measurement or formal ancestry checks stop before tagging or pushing. |
| G7 · Client update and usage | `TestClientUpdateCheckWithNetworkDisabled` and the offline CLI walkthrough verified `latest unreadable` in text and JSON and exit 1 when no client could be checked. `TestClientUpdateCheckPreservesLaunchersAndRetryScope` verified read-only checks and retry flags. With fake npm, `TestClientFailedNPMKeepsPreviousExecutableAndShim`, `TestClientInterruptStopsNPMAndRemovesStaging`, and `TestManagedNPMTimeoutKillsProcessGroup` covered exit 42, SIGINT, and deadline handling while preserving the prior runnable shim. The failure test checked both streams for suppression of a credential-shaped fixture marker. `TestClientUpdateReportsActiveVersionWhenLauncherWritesFail` verified the prior active shim after launcher write failures. `TestManagedClientExecutionChecksContainment` covered client execution and both shim paths. Tests also covered exact SemVer targets and per-client invalid-pin results. `TestRemovedCommandsMatchUnknownErrors` verified exit 2 and the full `Usage: acm <command>` line. |

On 2026-12-09 the final `acm-switch-test` rebuild used the cached pinned base and Go 1.22.12 on Linux amd64. The build used `--network=none --pull=false`, and the containers used `--network=none --pull=never`. The default suite, `go test -race ./...`, and `go vet ./...` exited 0. `gofmt -l internal` was empty. Darwin and Windows cross-builds passed for amd64 and arm64 with CGO disabled. Shell syntax checks passed for the installer and publication scripts.

The solo `go run ./internal/performance` run started after the other checks finished. It exited 0 with empty stderr and met all 69 targets. Host load averages over 1, 5, and 15 minutes were 59.17, 54.86, and 51.26 at the start and 51.85, 53.98, and 51.34 at the finish.

| Solo case | p95 (ms) |
| --- | ---: |
| Config list | 3.918 |
| Codex config use | 29.060 |
| Upgrade check | 19.994 |
| Upgrade checksum mismatch | 20.297 |
| Upgrade stall on Latest, total | 10013.871 |
| Upgrade stall on archive body, total | 6024.993 |

### Round 25 evidence

| Area | Verified on 2026-12-13 |
| --- | --- |
| Signed releases | The release workflow signs `checksums.txt` with Ed25519 twice: a raw signature checked by the updater and an SSHSIG signature checked by both installers with `ssh-keygen -Y verify`. The signed manifest binds the version. Every path checks signature, version, and checksum before running a candidate, and fails closed. Fixtures refused corrupt bytes, a substituted archive with a matching manifest, a missing signature, and another key, with the live binary and `acm.old` unchanged. Selection skips releases without signature assets. |
| Withdrawal | `deploy/withdrawn-versions.txt` is honoured by Latest reconciliation, both updater channels, both installers, manual installs, the Scoop rollback, and package publication, and is rechecked immediately before promotion. A withdrawn live binary is never kept as `acm.old`. `upgrade --check` reports an installed withdrawn version with exit 1 and the safe version. |
| Release gates | Formal publication requires a passing performance-gate record for the exact tagged commit; Latest reconciliation promotes only gated tags with verified signed assets. Formal and preview tags must descend from `main` or `dev`. The signing key lives in the `release` environment; only the owner can push. |
| Packages | Homebrew and Scoop ship formal releases only; package-managed installs never announce a preview. Package metadata is generated at release, covered by the signature, and attached to the release; a retry republishes those bytes without the Actions artifact. A missing credential fails its job. The stale public tap and bucket entries were removed. |
| Installers and recovery | Every executable probe is bounded at 5 s; a mkdir lock never runs the live binary. Recovery restored `acm.old` when the live binary hung. Installers and manual blocks refuse group- or world-writable existing executables before running them. |
| Gates | Docker suite with `--network=none`, race, vet, gofmt, five cross-builds, both walkthrough replays, and host `go test ./...` with a temporary HOME passed. A solo performance run met 77 of 77 targets. The Windows PowerShell 5.1 fixture has not yet run natively. |

### Open gaps

| Gap | Open work | Target |
| --- | --- | --- |
| G1 · B1 · Loaded executable identity | On macOS and systems without usable procfs, a pathname snapshot can accept a replacement made between exec and Go package initialization. | Round 26 (O6). Bind self-update to the loaded executable or refuse replacement when its identity is unavailable. In a native test, replace the path before initialization and verify zero release requests and preservation of the live and rollback bytes. |
| G2 · A20 · Installer fixture harness | Closed in round 25: the offline walkthroughs are committed under `deploy/testdata/operations`. | — |
| G2/G3 · Native PowerShell | Installer and restore evidence comes from stand-ins. Native PowerShell, NTFS ACL enforcement, and the Restricted-policy instructions remain unverified. | Windows operations drill. Walk the installer, manual ZIP path, and state restore under native PowerShell, including timeout, interrupted replacement, and ACL checks in an isolated home. |
| G3 · Native Homebrew | Rollback and return to the current version were exercised with a command stand-in. | Native macOS package drill. Perform rollback and return using Homebrew and verify the PATH-resolved version after each step. |
| G3 · Native Scoop | Rollback, side-by-side installation, and version verification were exercised with stand-ins. | Native Windows package drill. Walk retained-version and cleaned-up-version rollback paths and verify the PATH-resolved version and availability of the working app. |
| G4 · Hosted Actions and public bootstrap | GitHub CLI fixtures and workflow checks covered scheduling and publication logic. The isolated bootstrap used loopback assets. | First formal release. Exercise hosted queues, reruns, and package publication, then run the isolated public bootstrap after the revised installers reach the default branch. Verify checksum, installed version, and effective channel. |
| G5 · Provenance | Closed in round 25: Ed25519-signed checksum manifests are verified by the updater and both installers. Signing authority rests on owner-only write access; approval, a tag ruleset, or offline signing can be added later. | — |
| G7 · B16 · Native Windows managed clients | Managed client install, update, and launch still need Windows-aware npm invocation, executable validation, and native shims. | Windows managed-client feature round. Use fixture packages in an isolated home to verify native install, `client run`, PATH shim launch, and prior-version preservation on failed update. |

### Round 25 open gaps

From the round 25 operations review (three reviews, 2026-12-12 to 2026-12-13). All five reviewers judged operations to block launch in each review. Round 25 fixed O1–O5, O7, O8, O10, N1, N3–N16, P1–P10, and the minors in the workspace; N2 closes with the round's commit. The user deferred the rows below.

| Gap | Open work | Target |
| --- | --- | --- |
| O6 · G1 · Loaded executable identity | See G1 above | Round 26 |
| O9 · Combined rollback | Rollback of state and binary is not resumable as one step | Round 26 |
| P5 · Direct tag on an old commit | A tag pushed on a commit before the gated workflow runs that commit's own workflow; this relies on owner-only write access | Accepted risk; documented in the README |
| Hosted rehearsal | A second operator runs the release, withdrawal, and package retry on hosted Actions | Round 26 formal release gate |
| Native drills | Native PowerShell 5.1 (including `deploy/testdata/operations/windows-walk.ps1`), Homebrew, and Scoop walkthroughs | Round 26 formal release gate |
| Signed pre-release | No published release is signed yet; the next pre-release is the first that signed installers and the updater accept | Round 26 |

### Round 22 open gaps

From the sixth expert review (2026-12-11). Round 21 closed W1–W15 and O1–O8 apart from the follow-ups below. The user chose to fix the findings in round 23, apart from R6 and R9, which the user dropped (pre.11 edit and save publication and the pre.11 package audit stay). Status after round 23: R1–R5, R7, R8, R10–R14, and the minors closed in the workspace; R15 carries to round 24. Round 23 also closed C6 (launcher start probe).

| Gap | Open work |
| --- | --- |
| R1 · Terminal probe | Keystrokes typed after the query are read as part of the reply window (W4 follow-up) |
| R2 · Shim refresh | An interrupted refresh across versions strands fallback shims; legacy `.acm-*` files in `npm-bin` block launch (W5 follow-up) |
| R3 · Redaction and schema sources | A known API word in a credential position is shown; loopback schema sources accept dotted final segments and `localhost.` and go through a proxy (W1 follow-up) |
| R4 · Structured values | A credential nested in an inline TOML or JSON value reaches diff and previews |
| R5 · Confirmation binding | Remove and discard confirm against state read before the lock and journal replay |
| R6 · Edit and save atomicity | Dropped by the user (2026-12-11) |
| R7 · Activation probe | Activation can select a package that cannot start (C6) |
| R8 · Release origins | Release metadata follows redirects to HTTP; asset URLs are not pinned to release origins |
| R9 · Once-writable packages | Dropped by the user (2026-12-11); repaired packages keep the pre.11 audit |
| R10–R12 · Output truth | `config save` claims a save the destination did not receive; interactive `upgrade -j` asks without the version record; some `-j` failures print no JSON |
| R13 · README rollback | Rollback to pre.1–pre.6 with a broken live binary and a `~` selector stops |
| R14 · Targets and harness | Scorecard targets differ from the harness bounds; thresholds and single samples are mislabelled |
| R15 · Distribution gate | Hosted Latest, package jobs, native installs, and an independent walkthrough (round 24) |
| Minor | Node `~>` ranges, East Asian Width data, control characters in previews and the standalone shim, checksum and metadata limits, mixed-batch exit status, credential mode wording and symlinks, migrate cancel, install help, README labels and `--endpoint-stdin`, network error naming TLS, proxy, and host, diff heading case, stderr notice style |

### Round 20 open gaps

From the fifth expert review (2026-12-10). Rounds 18 and 19 closed U2, U4, U6, U8, and most of the round 17 minors; the rest of U1, U3, U5, U7, and U9 carries into the rows below. The user chose to fix all of these in round 21, together with a CLI output standard. Status after round 22: all closed on pre.11 (W8 confirmed on a real upgrade); W1, W4, and W5 continue as R3, R1, and R2.

| Gap | Open work |
| --- | --- |
| W1 · Endpoint display | Short opaque path segments that a relay uses as credentials reach `config show`, `diff`, and schema output; loopback HTTP schema sources accept path credentials. Decision: show only known API path words, mask the rest |
| W2 · Credential TOML mode | Grok `config.toml` (API key) and Codex `config.toml` (credential endpoint) keep 0644; byte-identical credential files skip mode repair |
| W3 · First-switch durability | A new `applied/<client>` directory entry is not synced before the first live write |
| W4 · Terminal query write | The query write blocks before the deadline starts; typed input during the probe is consumed |
| W5 · Wrapper staging | Refresh stages temporary files inside `npm-bin`; an interrupted refresh blocks every managed launch |
| W6 · Node engine | Install and activation do not check the Node version a client requires |
| W7 · Rollback block | The README rollback needs the live binary for `__prepare-rollback`; a broken live binary blocks rollback; `candidate` is overwritten |
| W8 · Rosetta at latest | An amd64 install already at the latest version never moves to arm64 |
| W9–W15 · Minor | pre.7 placement indices, `upgrade --json` silent branches, help and message wording, echo restore on SIGINT, wrapper PATH loop, recovery and registry wording, Windows switching and relaunch docs |
| O1–O8 · Output standard | `docs/cli.md`, display-width rows, aligned records, sentence-case outcomes, cancel exits 0, `-j`, control-character sanitising, output contract test |
| Deferred | Distribution gate for the formal release (r22); Rosetta → arm64 on a real upgrade (next pre-release on the Mac); items under Open gaps and the round 17 deferrals |

### Round 17 open gaps

From the fourth expert review (2026-12-10). Round 16 closed the round 15 gaps S1–S9 and their minors apart from the follow-ups below. The user chose to fix all of these in round 18. Status after round 20: U2, U4, U6, U8 closed; U1, U3, U5, U7, U9 continue as W7, W1, W5, W2, W9.

| Gap | Open work |
| --- | --- |
| U1 · Rollback after reinstall | An active reinstall names the selected tree `<version>~<generation>`, which pre.6 rejects, so the documented binary rollback can leave the client unable to launch |
| U2 · Upgrade handoff | The package audit runs before the shim refresh under one 10 s deadline; a busy client lock can starve the refresh |
| U3 · Redaction and schema transport | Short opaque path credentials, path parameters, and brace-delimited query parts can reach output; the schema HTTPS rule ignores path credentials |
| U4 · Legacy removal replay | A removal journal written by pre.6 replays without the projected `.env` check |
| U5 · Launch PATH | The whole `libexec` directory is put on PATH, while only the npm wrapper is validated |
| U6 · Backup durability | Newly created backup ancestor directories are not synced before destructive publication |
| U7 · Credential file mode | A switch keeps an existing 0644 mode on a credential file |
| U8–U9 · Recovery and placement | A removal journal sync failure returns a raw error; a sparse A/B/C → B/C → C sequence can reorder `.env` |
| Minor | A record naming a missing saved config reports success; README status and prompt sections disagree; `upgrade --json` loses timings on failure; PowerShell treats access denial as a missing directory; `client remove` reports success for an absent version; `--endpoint` in argv; switch and create headroom under the 50 ms cap |
| Deferred | Signed updates and provenance (G5) and content verification of formerly writable packages (security L3/L4); an independent operator and outage drills (L3/L4); Linux restart |

## Web boundaries recorded and not implemented this round

- The command is `acm ui`. It listens only on `127.0.0.1`, and the service disappears when the command exits.
- There is no background resident process. The installers add a shell completion block to the selected startup file only on an explicit yes.
- Pages only do what existing commands already do: status, switch, import, and create. Keys are entered only at create time, are not echoed, and do not enter the address bar.
- Permissions, hooks, and sandbox are not edited. Upgrade only prompts, and installs only after confirmation.

`acm ui` is an unknown command, exit 2. These sentences are boundaries, not verified behavior.

## Next round

**r26 · First formal release.**

- Publish the round 25 work as the first signed pre-release and upgrade to it on the author's machines.
- Gates before the formal tag: a solo performance run with a passing gate record for the tagged commit, the native PowerShell 5.1, Homebrew, and Scoop drills, and a hosted rehearsal by a second operator.
- Close O6 and O9, then squash-merge to `main` and publish the first formal release. Record the hosted Latest marking, both package jobs, and the public bootstrap from the default branch.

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
| 2026-12-09 | r9-readiness-refresh | Workspace before round 10 | Rebuilt the image. 115 `.go` files and `go.mod` match HEAD. Default tests, race, vet, and gofmt passed. Two solo timer runs exited 0 and met every written target. All seven dimensions stay L1. The installed binary is not a build of HEAD. No Go code changed. |
| 2026-12-09 | r10-operations | Published `0.1.0-pre.2` and the final round 10 workspace | The old updater timed out on the slow link. Verified manual installation completed, and host rollback, uninstall, boot-integration scans, and restore passed. Revised updater, installers, release workflow, and recovery docs passed the Docker checks. The final solo performance run met all 69 targets. Operations stayed L1 after three reviews. G1–G7 record the remaining work. |
| 2026-12-09 | r11-operations | Final round 11 workspace in offline Docker | Three expert reviews returned “blocks launch” from all five reviewers in each review. Implemented fixes A1–A19, B2–B15/B17–B29, and C1–C5/C7–C26, with B1, B16, A20, and C6 deferred. The final image checks passed and the solo run met all 69 targets. Operations stayed L1 pending the G6 saved-channel upgrade. |
| 2026-12-09 | r12-completion | Workspace in offline Docker | Added tab completion for Bash, Zsh, Fish, and PowerShell and an opt-in installer startup block. No level changed. |
| 2026-12-09 | r13-host-fixes | Plan dated 2026-12-09, status done | Fixed the first host pass findings: `.env` round trip, private directory modes regardless of umask, no backup on an identical first switch, an "already installed" message, and `performance --binary`. Docker gates passed. |
| 2026-12-10 | r13-review-fixes | Plan dated 2026-12-10, status done | Fixed the first review's findings: managed tree permissions and foreign owners, `.env` placement and unsafe layouts, record recovery and the Grok replay guard, endpoint redaction and schema limits, CLI exit contracts, README paths, and timer read cases and network guard. Docker gates passed with 73 targets. |
| 2026-12-10 | r13-host-l2 | Published `0.1.0-pre.3`, `0.1.0-pre.4`, and `0.1.0-pre.5` on the author's host | The saved `pre` channel self-updated pre.3 → pre.4 (G6 closed, operations L2) and pre.4 → pre.5. Two host passes and two five-reviewer reviews. Features, quality, security, ux, and performance rise to L2; reliability stays L1 (restart not measured). Second-review findings R1–R14 go to round 14. |
| 2026-12-10 | r14-review-fixes | Plan dated 2026-12-10, status done | Fixed the second review's findings R1–R12 and R14 and its minors; one validation revision (unique `.env` anchors, digests instead of line text, batched directory syncs). Docker gates passed with 76 targets. Published as `0.1.0-pre.6`. |
| 2026-12-10 | r15-host-l2 | Published `0.1.0-pre.6` on the author's Linux and macOS machines | Linux self-update, host checks, and timer; macOS fresh install and restart drill. Reliability rises to L2 and the product to L2. The third review found S1–S9 for round 16. |
| 2026-12-10 | r16-review-fixes | Plan dated 2026-12-10, status done | Fixed the third review's findings S1–S9 and its minors; one validation revision (URL paths kept with secret-like segments masked, lossless JSON keys, bounded reinstall copies). Docker gates passed with 76 targets. Published as `0.1.0-pre.7`. |
| 2026-12-10 | r17-host-l2 | Published `0.1.0-pre.7` on the author's Linux machine | Self-update in 23 s, phase timings, inactive version removal, endpoint display, a changed-content switch, modes, launch paths, and the host timer. All dimensions stay L2. The fourth review found U1–U9 for round 18. |
| 2026-12-10 | r18-review-fixes | Plan dated 2026-12-10, status done | Fixed U1–U9 and the minors. Docker gates passed; both timer modes 77 of 77. Published as `0.1.0-pre.8`. |
| 2026-12-10 | r19-launch-query-fix | Plan dated 2026-12-10, status done | Fixed a macOS hang before every interactive launch (terminal query read on a shared descriptor) and the Rosetta architecture choice in the installer and updater. Docker gates passed. Published as `0.1.0-pre.9`. |
| 2026-12-10 | r20-host-l2 | Published `0.1.0-pre.9` on the author's Linux machine; launch confirmed on macOS | Self-update pre.7 → pre.8 → pre.9, launch paths, endpoint display, credential mode round trip, and the host timer (77 of 77). All dimensions stay L2. The fifth review found W1–W15 for round 21, with the output standard. |
| 2026-12-11 | r21-review-fixes | Plan dated 2026-12-10, status done | Fixed W1–W15 and set the CLI output standard (`docs/cli.md`, aligned rows and records, `-j`, cancel exits 0, control-character replacement, output contract test). Upgrade output gained step labels, an in-place download line, and a 45 s download idle limit. Docker gates passed; both timer modes 77 of 77. Published as `0.1.0-pre.11`. |
| 2026-12-11 | r22-host-l2 | Published `0.1.0-pre.11` on the author's Linux machine and Mac | Upgrade pre.10 → pre.11, read-only checks, Rosetta → arm64 on the Mac, end-to-end walk, and the host timer (77 of 77). All dimensions stay L2. The sixth review found R1–R15 for round 23. |
| 2026-12-11 | r23-review-fixes | Plan dated 2026-12-11, status done | Fixed R1–R5, R7, R8, R10–R14, and the minors; R6 and R9 dropped by the user. Terminal queries are followed by DA1; `client install` and `client update` show progress; `config list` is grouped again. Docker gates passed; `--binary` 77 of 77, default 92 of 93 under host load. Not yet published. |
| 2026-12-11 | r24-mac-verify | Plan dated 2026-12-11, status done | Published `0.1.0-pre.12` checked on the author's Mac: upgrade, read-only listings, install progress, and interactive launch pass. Three findings: darwin temp-path test failures, contradicting npm network errors, and shim overhead of about 46 ms. |
| 2026-12-12 | r24-mac-fixes | Plan dated 2026-12-12, status done | Fixed all three: tests compare resolved temp paths, a failed install prints one error naming the cause, and the shim skips its path audit when acm is outside the managed tree. |
| 2026-12-13 | r25-operations | Plan dated 2026-12-12, status done | Three five-reviewer operations reviews. Added signed releases, the withdrawal policy, the exact-commit gate record, formal-only packages, bounded probes, and the committed walkthrough harness; closed G2 · A20 and G5. Operations stays L2; the first formal release moves to round 26. |

Conclusions through round 9 follow the earlier scorecard and plan summaries. Round 10 follows its host and Docker evidence. Round 11 follows its offline Docker evidence and review dispositions.
