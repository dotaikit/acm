# Agent client and config design
Date: 2026-12-04
Status: done

## Summary
The design is confirmed. Config switching is implemented in `.ai/plan/2026-12-04-switch-parity.md` and `.ai/plan/2026-12-04-switch-add-remove.md`. Install and proactive update remain later phases.

---

## Goal
Design acm as one manager for agent clients and their configs. Over time it covers client install, a proactive update after a new version is found, and saving and switching several configs per client. Phase 1 only implements the same config switching Codex and Claude already have.

## Acceptance Criteria
- The design records a two-layer model: client and config. A client id stays the same across phases.
- The design records the three decisions the user confirmed: a switch copies files over the live path; the canonical config is imported under `~/.acm/configs/<client>/<name>/`; phase 1 adds `acm switch`, and the existing `acm use` stays as it is.
- Phase 1 commands, import sources, the Codex and Claude live files, success and failure output, and exit codes are written down so implementation does not need another product choice.
- Install, proactive update, adding a config, Gemini, Grok, and whether the old commands stay are boundaries only. They are not an implementation.
- This file records the design only. Implementation follows `.ai/plan/2026-12-04-switch-parity.md`.
- Tests run only in a Docker container. Do not run a switch or a test against a real config on the host.

## Key Decisions
- A switch copies the selected config's files onto the live path the client is reading. A bare `codex` or `claude` then reads the new config.
- The canonical config is `~/.acm/configs/<client>/<name>/`. Existing profile files under `~/.codex` and `~/.claude` are a one-time import source. After import they are not written back and not deleted.
- The phase 1 command is `acm switch`. `acm use` and its symlink behavior stay as they are.
- A config name comes from the directory after import. It is not hard-coded in the switch command. Phase 1 import sources are the profile files already used for Codex and Claude.
- State is the comparison of the live files with the canonical copy. `~/.acm/active.json` records only the last successful switch. When the content disagrees, it is not treated as the current config.
- A Codex switch also writes `~/.codex/.mode`, so an existing status check can still read the name. acm's own status does not trust that mark by itself.
- Before a Claude switch, the live `settings.json` is backed up under `~/.claude/backups/switch/`. A Codex switch does not make a separate backup, matching the existing switch behavior.
- Do not retarget existing shell aliases to acm. Retargeting aliases is a later decision.
- Do not reproduce the one-time seed from an old auth backup. Those profile files already exist.
- The user confirmed the design on 2026-12-04, and added this requirement: do not test directly on the host; test in a Docker container. Verification runs only inside the container. The container does not mount or copy the host `~/.codex`, `~/.claude`, or `~/.acm`.

## Changes
- Added this design plan. No code changes.

## Notes

### Target model

A client has one stable id. A config belongs to one client. The name is how the user recognizes it, for example `apikey`, `chatgpt`, or `relay`. Only one config is active per client at a time.

```
~/.acm/configs/<client>/<name>/<files the client declares>
~/.acm/active.json
```

`active.json` looks like:

```json
{"codex":"apikey","claude":"relay"}
```

Directory mode `0700`, config file mode `0600`. Status and switch output print only names and paths, not file contents.

Each client is declared by one adapter:

- The live directory and the live files
- Which files one config contains
- How to tell whether the live files are exactly one canonical copy
- Backup and refusal rules on switch
- Install and update methods, filled in later

Phase 1 implements only the Codex and Claude adapters. Gemini and Grok later add an adapter on the same interface. They do not add a second switch command.

### Phase 1 commands

```
acm switch
acm switch <client>
acm switch <client> <name>
acm switch <client> status
acm switch import
```

- `acm switch`: print the current config name for Codex and Claude. When nothing has been imported, print `not imported`. Do not enter an interactive prompt.
- `acm switch <client>`: interactive choice on a terminal. With no name and no terminal, print usage on stderr and exit 2.
- `acm switch <client> <name>`: copy that canonical config onto the live files.
- `acm switch <client> status`: query only.
- `status` and `import` are reserved words and cannot be config names.
- When a client's canonical directory does not exist, `switch <client>` and `switch <client> status` import that client once, then continue.
- Exit codes: success, cancel, already the target config, and status are 0. A failed switch or import is 1. A usage error is 2.

The interactive format follows the existing switch prompts. Enter, or input that cannot be recognized, prints `Cancelled` and exits 0.

Codex:

```
Current mode: apikey

  1) apikey   (relay.example relay)
  2) chatgpt  (ChatGPT account)

Choose a mode [1/2]:
```

Claude:

```
Current config: relay

  1) claude    (Claude official account config)
  2) relay     (relay.example relay config)
  3) work      (example provider config)

Choose a config [1/2/3, Enter to cancel]:
```

The description is stored in the `meta.json` written at import. It is not hard-coded in the switch logic. Phase 1 import writes:

| Client | Name | Description |
| --- | --- | --- |
| codex | apikey | relay.example relay |
| codex | chatgpt | ChatGPT account |
| claude | claude | Claude official account config |
| claude | relay | relay.example relay config |
| claude | work | example provider config |

### Import

`acm switch import` only fills in a missing canonical config. It does not overwrite an existing one, and it does not delete the old files beside the live directory.

Codex sources:

- `~/.codex/auth.json.profile.apikey` and `config.toml.profile.apikey`
- `~/.codex/auth.json.profile.chatgpt` and `config.toml.profile.chatgpt`

Both files must be present. If one is missing, skip that name and report it. Do not import `.v1` or `.bak`.

Claude sources:

- `~/.claude/settings.claude.json`
- `~/.claude/settings.relay.json`
- `~/.claude/settings.work.json`

Import checks that the file is one JSON object. If it is not valid, skip that name and report it.

After import, the previous switch still reads the files beside itself. acm reads `~/.acm`. The two sides are not synced after that.

### Codex switch

The live files are `~/.codex/auth.json` and `~/.codex/config.toml`. Both are copied together. Then write `~/.codex/.mode` and update `active.json`.

Success output keeps the existing wording:

- `→ Switched to apikey mode (relay.example relay)`
- `→ Switched to ChatGPT account mode`

Status prints `Current mode: <name>`. When both live files match one canonical copy, that name is the current config. When they match none, print `Current mode: custom or modified`. When the live directory or a file is missing, print `Current mode: not configured`.

A symlink left by `acm use` is replaced by this copy with an ordinary file, the same way the existing switch copies.

### Claude switch

The live file is `~/.claude/settings.json`.

- The canonical copy must be one JSON object. Check it with Go. Do not depend on `jq`. On failure, print `Error: <canonical path> must contain one valid JSON object; the current config was not changed.` and exit 1.
- When the live file is a symlink or not a regular file, print `Error: settings.json is a symlink or not a regular file. Confirm what it is for before continuing.` Change nothing, and exit 1.
- When the canonical copy does not exist, print `Error: config file does not exist: <path>` and exit 1.
- When the live content already matches the target canonical copy, print `Already <name>. No switch needed.` and exit 0.
- Otherwise, first back up the live file to `~/.claude/backups/switch/settings.json.bak.<YYYYMMDD-HHMMSS>.<random suffix>`, directory `0700`, backup file `0600`, and print `Backed up: <path>`.
- Then write `settings.json` with mode `0600`. Print `→ Switched to <name>. Restart Claude Code to use the new config.`

Status:

- Matches a canonical copy: `Current config: <name>`
- Live file does not exist: `Current config: not configured (settings.json does not exist)`
- Matches none of the three imported copies: `Current config: custom or modified (does not exactly match any of the three config files)`

That last sentence matches the existing switch for phase 1. When the number of configs changes later, this sentence has to change. Leave that to the phase that adds a config.

### Relation to the existing acm

Phase 1 only adds `switch`. `use`, `import`, `new`, `env`, `run`, `shell`, `shim`, `backup`, and `restore` keep their current behavior. Existing tests must keep passing.

`acm use` manages live files with symlinks. `acm switch` copies. A Claude switch stops when it sees a symlink. A user who runs `use` and then `switch claude` sees the refusal, and the live file stays put.

### Phase boundaries

These phases only set boundaries. After this design is confirmed, the next step implements phase 1 only.

1. Config switching. Match the two switches. This design writes that phase in full.
2. Add or delete one config for an existing client. The new API is a new directory under `~/.acm/configs/<client>/<name>/`. Do not add a new switch command.
3. Client install and proactive update. Reserved commands: `acm client list`, `acm client install <id>`, `acm client update`. Whether a newly found version is installed immediately or only after a prompt is decided in that phase.
4. Gemini and Grok adapters. Read their real config and login first, then fill in the adapter.
5. Whether the existing `use`, shim, env, and import stay. Phase 1 does not touch them.

### Verification at implementation time

The implementation plan covers: import under a temporary `HOME`, both switches, status, the Claude backup, symlink refusal, invalid JSON, already the target config, a missing name with no terminal, and both Codex files required.

These tests run only in a Docker container. The container uses an empty HOME inside the image and fixtures the tests create. It does not mount or copy the host `~/.codex`, `~/.claude`, or `~/.acm`. Do not run `go test`, `go run`, or `acm switch` on the host. If Docker is unavailable, stop and report. Do not switch the tests onto the host.

### Branch before commit

`dev` is ahead of `main`, and an earlier plan with `Status: done` has not been snapshotted yet. This design is committed to `dev` together with the config-switch implementation. The next snapshot absorbs it.
