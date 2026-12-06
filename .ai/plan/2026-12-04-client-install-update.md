# Client install, switch, and schema
Date: 2026-12-04
Status: done

## Summary
The four clients are installed with npm --prefix into ~/.acm. Switch merges only the account patch. Schema is fetched on install and upgrade.

## Goal
dotai does not call acm and does not know about acm. acm manages client program copies and account patches. Framework config, sessions, and shell aliases stay as they are.

## Acceptance Criteria
- Install results appear only in `~/.acm/clients/<id>/<version>/` and `~/.acm/bin`.
- Do not call `npm install -g`, `brew`, or `apt`, and do not run an install script that writes `~/.local`, `~/.nvm`, or `~/.grok`.
- Do not set `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, or `GROK_HOME`.
- `acm switch` merges only the account patch. Framework fields, links, and session directories are not changed.
- A schema source can be a built-in public channel, a URL or command the user specifies, or a manual file.
- When a fetch fails, the last usable schema is kept. A fetch does not change live config.
- While the current schema is still compatible, the account patch is applied as it is. A named migration runs only when the client rejects the old config.
- Tests use fixtures in Docker. Nothing is installed on the host, and the host's `~/.codex`, `~/.claude`, and `~/.grok` are not read or written.

## Key Decisions
- Program copies belong to acm. A bare command points at that copy only when `~/.acm/bin` is earlier on PATH.
- Config home directories are not moved. dotai keeps writing the original files.
- The framework-field list is a small overlay owned by acm. It is not inferred from a vendor schema. A vendor schema only says whether a field exists, its type, and its version.
- Within one schema version, the account patch is the whole account layer. An account key that is not in the patch is deleted from the live files. A new key the patch has never seen stays in the live files.
- Schema is fetched after `acm client install` and `acm client update` succeed. There is no 24-hour scheduled fetch and no background process of our own.
- `acm schema update` is only for a manual refresh. When there is no public channel, use a specified source or a manual import.
- Grok and Gemini use `npm install --prefix ~/.acm/clients/<id>/<version>`. They do not use `npm install -g`, and they do not run the official install script.
- Client code already in the workspace is only a partial implementation and has no schema subscription yet. Implementation replaces the hard-coded field list according to this file.

## Changes

## Notes

### Directories

```
~/.acm/clients/<id>/<version>/
~/.acm/clients/<id>/current -> <version>
~/.acm/clients/<id>/pin
~/.acm/bin/<id>
~/.acm/schema/<id>/<schema-version>.json
~/.acm/schema/<id>/source.json
~/.acm/schema/overlay.json
~/.acm/configs/<id>/<name>/patch.json
~/.acm/configs/<id>/<name>/auth.json
```

`~/.acm/bin/<id>` is a jump script that points at the program in `current`. The script does not set a home-directory variable. It does not override a same-named file in nvm, Homebrew, or `~/.local/bin`.

### Programs

- `acm client list`: versions acm manages. If PATH has another copy, also report that path. If a shell alias exists, also report the alias. Read only.
- `acm client install <id>`: download into the version directory, switch `current`, and write the jump. Also fetch that version's schema.
- `acm client update`: if there is an update, download the new version and switch `current`. The old version stays. Do not restart a process that is already running.
- `acm client update --check`: compare versions only.
- `acm client pin <id> <version>`: pin the version. `update` no longer leaves this version.
- `acm client run <id> -- ...`: run acm's copy, ignoring PATH.
- `acm client env`: print `export PATH="$HOME/.acm/bin:$PATH"`. Do not change shell rc.

Fetching the files:

- Codex, Claude, Gemini, and Grok all use `npm install --prefix ~/.acm/clients/<id>/<version> <package>@<version>`.
- The package names are `@openai/codex`, `@anthropic-ai/claude-code`, `@google/gemini-cli`, and `@xai-official/grok`.
- Do not use `npm install -g`, do not download the program from a GitHub Release, and do not run the official install script.

### Transparent to dotai

dotai keeps running `codex`, `claude`, and `grok`, and keeps reading and writing `~/.codex`, `~/.claude`, and `~/.grok`. Links and permissions, hooks, sandbox, and writable roots from the local setup do not enter the saved copy. Session directories used by `mine` and `recall` are not moved.

If that client already has a process after a switch, only prompt for a restart. Do not kill existing terminal sessions. Updating the program does not change the command name.

If `claude` is an alias, the PATH jump does not take effect. acm only reports that. It does not change the alias.

### Two schemas

The vendor schema says which fields this version has, their types, and the compatibility range. The source is recorded per client in `source.json`.

The acm overlay lists only framework fields and account environment-variable prefixes. The default includes:

- Claude framework: `permissions`, `hooks`
- Codex framework: `approval_policy`, `sandbox_mode`, `sandbox_workspace_write`, `projects`
- Claude account environment-variable prefixes: `ANTHROPIC_`, `CLAUDE_CODE_OAUTH`
- Codex account tables: `model_providers` and its subkeys

The overlay ships a default file with acm, and it can be replaced by the same subscription or manual import used for the vendor schema. The vendor schema does not distinguish account from framework.

### Subscription

There are four sources:

- `builtin`: a public channel built into acm.
- `url`: HTTP GET, returning schema JSON.
- `command`: the command's standard output is schema JSON.
- `file`: provided by hand, and not part of a scheduled fetch.

Built-in channels:

- Codex: the GitHub Release asset `config-schema.json` for the installed version.
- Claude: `https://json.schemastore.org/claude-code-settings.json`. It is a document that gets updated, and it may lag the latest CLI. A lag does not mean the old config is invalid.
- Grok: there is no stable machine-readable address. The docs are at `https://docs.x.ai/build/settings/reference`. When no source is set, do not fetch.

`source.json` records the kind, the address or command, the last success time, and an etag or content hash. It does not record a scheduled-fetch interval.

Config schema can change only when the client is upgraded. An installed version does not change its own schema. So there is no scheduled fetch, and a switch does not fetch either.

The first install fetches that version's schema, because there is not one yet. After that, fetch again only when `acm client update` moves to a new version. `acm schema update <id>` is only a manual refresh when there is no public channel. acm does not install cron and does not change rc.

On success, write `~/.acm/schema/<id>/<schema-version>.json`. When there is no version number, use the content hash as the version. On failure, keep the last successful file and write the failure reason in the command output. A fetch does not write live config.

After `acm client install` and `acm client update` succeed, fetch schema once for that version. A fetch failure does not roll back a program that is already installed.

Commands:

- `acm schema list`
- `acm schema update [<id>]`
- `acm schema source <id> --url <url>`
- `acm schema source <id> --command <command>`
- `acm schema import <id> --file <path> [--version <version>]`
- `acm schema show <id>`

### Switch

The saved copy is an account patch, not a whole file. `patch.json` contains only account keys, and records the schema version and client version at save time. Codex also saves `auth.json`, the whole file counts as the account, and it carries the same version stamp.

On save, account keys are extracted from the live files using the schema and overlay of that moment. Framework keys do not enter the saved copy. Claude `env` extracts only keys with an account prefix.

On apply:

- Framework keys always stay live. A same-named key that has slipped into the saved copy is discarded.
- The schema at save time is compatible with the current schema: account keys in the saved copy overlay the live files. An account key that the schema had at save time and the saved copy does not have is deleted from the live files. A key the current schema added and the saved copy has never seen stays in the live files.
- Incompatible: if acm has a named migration for that version, migrate first and then apply. With no migration, refuse, do not change the live files, and say to log in again and then save.
- No schema file yet: still apply the patch using the overlay's framework list, and say in the output that schema was not fetched. Do not fail because of that.

Known incompatible boundaries are written as named migrations or refusal rules at implementation time. Do not guess during a switch:

- From Codex 0.134.0, `profile` and `[profiles.*]` in `config.toml` are no longer a selection method.
- Codex `approval_policy = "untrusted"`, and the permission value `none` changing to `deny`, makes an old file fail to load.

Claude's old `settings.json` keeps loading. When the schema document lags the CLI, do not treat the old config as invalid.

After a successful switch, if that client may already have a process, print one restart line. Do not probe or stop the process.

### Verification

Inside the container, a local HTTP fixture serves schema and program archives. Assert that installed files appear only under `.acm` in the temporary `HOME`. Assert that framework fields, links, and session directories are unchanged after a switch. Assert that when a fetch fails the previous schema is still there and the live config is unchanged.
