# acm

`acm` is a small command-line tool for saved configs of Codex, Claude, Gemini, and Grok.

The intended workflow is closer to `nvm` or `uv` than to a desktop settings app. You should be able to list saved configs, see which one is active, switch a client to a config, and restore from backups without opening a GUI.

This project is not affiliated with ACM, the Association for Computing Machinery, or AWS Certificate Manager. AWS exposes Certificate Manager under `aws acm ...`; this project intentionally uses a standalone lowercase `acm` binary for local client configuration.

## Installation

### macOS and Linux

Install the latest release into `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/dotaikit/acm/main/install.sh | sh
```

Install a pinned version:

```sh
curl -fsSL https://raw.githubusercontent.com/dotaikit/acm/main/install.sh | env ACM_VERSION=0.1.0 sh
```

`releases/latest` is the stable channel. `ACM_CHANNEL=pre` installs from the pre-release channel and saves that channel for later `acm upgrade` runs:

```sh
curl -fsSL https://raw.githubusercontent.com/dotaikit/acm/main/install.sh | env ACM_CHANNEL=pre sh
curl -fsSL https://raw.githubusercontent.com/dotaikit/acm/main/install.sh | env ACM_VERSION=v0.1.0-pre.2 sh
```

Install somewhere else:

```sh
curl -fsSL https://raw.githubusercontent.com/dotaikit/acm/main/install.sh | env ACM_INSTALL_DIR=/usr/local/bin sh
```

The script detects `darwin`/`linux` and `amd64`/`arm64`, downloads the matching GitHub Release artifact, verifies it against `checksums.txt`, and installs the `acm` binary.

### Windows

Install the latest release into `%USERPROFILE%\.local\bin`:

```powershell
irm https://raw.githubusercontent.com/dotaikit/acm/main/install.ps1 | iex
```

Install a pinned version:

```powershell
$env:ACM_VERSION = "0.1.0"; irm https://raw.githubusercontent.com/dotaikit/acm/main/install.ps1 | iex
```

The PowerShell installer downloads the matching `windows_amd64` or `windows_arm64` zip, verifies its SHA-256 checksum, and installs `acm.exe`.

### Homebrew

Install from the ACM tap:

```sh
brew tap dotaikit/tap
brew install acm
```

Upgrade with Homebrew:

```sh
brew update
brew upgrade acm
```

You can also install a generated release formula directly when testing a specific release:

```sh
brew install --formula https://github.com/dotaikit/acm/releases/download/v0.1.0/acm.rb
```

### Scoop

Install from the ACM bucket:

```powershell
scoop bucket add dotaikit https://github.com/dotaikit/scoop-bucket
scoop install acm
```

Upgrade with Scoop:

```powershell
scoop update
scoop update acm
```

You can also install a generated release manifest directly when testing a specific release:

```powershell
scoop install https://github.com/dotaikit/acm/releases/download/v0.1.0/scoop-acm.json
```

### GitHub CLI

For private repositories or locked-down environments, use `gh` with your authenticated GitHub session:

```sh
gh release download v0.1.0 -R dotaikit/acm \
  -p acm_0.1.0_darwin_arm64.tar.gz \
  -p checksums.txt
```

Then verify and install manually:

```sh
grep 'acm_0.1.0_darwin_arm64.tar.gz$' checksums.txt > checksums.one
shasum -a 256 -c checksums.one
tar -xzf acm_0.1.0_darwin_arm64.tar.gz
install -m 0755 acm_0.1.0_darwin_arm64/acm ~/.local/bin/acm
```

Use the matching archive for your platform:

- `acm_<version>_darwin_amd64.tar.gz`
- `acm_<version>_darwin_arm64.tar.gz`
- `acm_<version>_linux_amd64.tar.gz`
- `acm_<version>_linux_arm64.tar.gz`
- `acm_<version>_windows_amd64.zip`
- `acm_<version>_windows_arm64.zip`

### Source Build

Source builds are intended for development:

```sh
go build \
  -trimpath \
  -ldflags "-X acm/internal/core.Version=0.1.0 -X acm/internal/core.Commit=$(git rev-parse HEAD) -X acm/internal/core.BuildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  -o ~/.local/bin/acm \
  ./cmd/acm
```

Verify the installation:

```sh
acm version
acm doctor
```

## Configs

`acm config use` saves a config under `~/.acm/configs/<client>/<name>/` and applies it to the directory the bare client reads: `~/.codex`, `~/.claude`, `~/.gemini`, or `~/.grok`. `acm config list` shows each client's current config and whether that client is installed. `acm client` installs the copies acm manages.

```sh
acm client install codex
acm config import codex work
acm config create codex relay --endpoint https://proxy.example/v1
acm config use codex relay
acm config list
```

## Backups

acm has no separate backup command. A switch copies the live files to `~/.acm/backups/switch/<client>/<UTC timestamp>/` only when they hold content the applied record cannot rebuild: the first switch for a client that has no record yet (after an import, or after adopting a record from an older version), unsaved edits that a switch discards, `acm config discard` over live edits, the recovery of an interrupted switch, and a refreshed credential before it is written back into the saved config. When the live files match the record, no backup is written and nothing is printed. When a backup is written, the line `backed up: <path>` goes to stderr. acm keeps the newest 20 switch backups per client and deletes older ones after writing a new one; there is no setting.

`acm config remove` never deletes a config: the directory moves to `~/.acm/backups/configs/<client>/<name>/<UTC timestamp>-removed/`. A saved file is copied to `~/.acm/backups/configs/<client>/<name>/` before acm replaces it. Removed configs are never pruned.

`acm config backups [client]` lists switch backups and removed configs, newest first, with the client, time, reason (`switch` or `removed`), and path. Restoring is a manual copy. acm writes nothing under `~/.claude/backups/`; files that older versions left there, and backups under `~/.acm/backups/<timestamp>-<client>`, are left in place.

## Command Surface

Every command has the form `acm <noun> <verb> [client] [name] [flags]`. The nouns are `client`, `config`, and `schema`; `help`, `version`, `doctor`, and `upgrade` are about acm itself. `-h`, `--help`, and `acm help <noun> [verb]` print help at every level. A bare noun prints its help.

```text
$ acm help
acm

Usage:
  acm <command> [args]

Commands:
  help     Show help for a command.
  version  Print the acm version.
  doctor   Check acm paths, client config directories, and shell aliases.
  upgrade  Check for or install an acm release.
  client   Install and update the clients acm manages.
  config   Save configs and overlay one on the live files.
  schema   Fetch and store client config schemas.

Examples:
  acm config list
  acm client install codex
  acm config use codex work
  acm config diff
  acm upgrade --check

Run 'acm <command> -h' for details.
```

```text
$ acm client -h
Install and update the clients acm manages.

Usage:
  acm client list [--json]                       List installed clients.
  acm client install <client>                    Install a client under ~/.acm.
  acm client update [client] [--check] [--json]  Update an installed client, or every installed client.
  acm client pin <client> <version>              Pin a client to a version.
  acm client unpin <client>                      Remove a client's pin.
  acm client run <client> [-- args]              Run the managed client binary.
  acm client shell                               Print a PATH line for the shell.
  acm client migrate [-y|--yes]                  Save live files as configs.

Clients:
  codex, claude, gemini, grok

Run 'acm client <verb> -h' for details.
```

```text
$ acm config -h
Save configs and overlay one on the live files.

Usage:
  acm config list [client] [--json]
      List saved configs.
  acm config status [client] [--json]
      Show the current config.
  acm config use <client> [name] [--save | --discard] [--keep-live | --take-config]
      Overlay a saved config on the live files.
  acm config show <client> <name> [--json]
      Show a saved config.
  acm config create <client> [name] [--description <text>] [--endpoint <url>] [--model <name>] [--api-key-stdin]
      Create a config from an API key.
  acm config import <client> <name> [--description <text>] [--from <dir>]
      Import a config from the live files or a directory.
  acm config edit <client> <name> [--description <text>] [--endpoint <url>] [--model <name>] [--api-key-stdin] [--keep-live | --take-config]
      Change a saved config.
  acm config rename <client> <old> <new>
      Rename a saved config.
  acm config remove <client> <name> [-y|--yes]
      Remove a saved config.
  acm config diff [client] [--json]
      Show unsaved changes.
  acm config save <client> [--to <config|base|all>] [-y|--yes]
      Write unsaved changes into the config or the base.
  acm config discard <client> [-y|--yes]
      Put the live files back to the last written values.
  acm config backups [client] [--json]
      List switch backups and removed configs.
  acm config field
      Track extra fields.

Clients:
  codex, claude, gemini, grok

Run 'acm config <verb> -h' for details.
```

```text
$ acm schema -h
Fetch and store client config schemas.

Usage:
  acm schema list [--json]
      List stored schemas.
  acm schema show <client> [--json]
      Show one client's schema.
  acm schema update [client]
      Fetch schemas.
  acm schema source <client> --url <url> | --command <command>
      Set where a schema is fetched from.
  acm schema import <client> --file <path> [--version <version>]
      Import a schema from a file.

Clients:
  codex, claude, gemini, grok

Run 'acm schema <verb> -h' for details.
```

`acm config field -h` lists `acm config field list <client> [--json]`, `acm config field add <client> <file> <key>`, and `acm config field remove <client> <file> <key>`. `acm upgrade -h` lists `acm upgrade [--check] [--pre] [-y|--yes] [--json]` and `acm upgrade channel [pre|stable]`.

The commands of earlier versions (`acm list`, `acm switch ...`, `apply`, `restore`, `mv`, `rm`, `add`, `client env`) exit 2 with one `acm: error:` line that names the new form. Commands named `acm __<name>` are internal: shims and acm itself call them, and they are not a stable interface.

### Status

`acm config status` prints one line per client, `<client>  <word>`; with a client it prints `current config: <word>`. The words are:

| Word | Meaning |
|------|---------|
| `<name>` | The saved config `<name>` is current and the live files match it. |
| `<name> (edited)` | The live files carry unsaved edits to that config's fields. |
| `<name> (base edited)` | The live files carry unsaved edits to the base. |
| `<name> (edited, base edited)` | Both. |
| `unknown` | Configs are saved, but no record says which one is current. |
| `not imported` | No config is saved for the client. |
| `not configured` | Configs are saved, but the live files are missing. |
| `detached` | The current config was removed and its values stayed in the live files as the base. |
| `not installed` | acm does not manage an installed copy of the client. |
| `busy` | Another acm command holds the client's lock. Read commands do not wait for it; naming that client exits 1. |
| `error: <text>` | The state could not be read; the text says why and what to run. |

```text
$ acm config status
codex   work (edited)
claude  unknown
gemini  not imported
grok    not installed
```

`acm config list` prints each client as a heading followed by its configs, with `->` on the current one. The heading shows `(edited)`, `(base edited)`, or a state word only when the `->` line cannot show it.

### Prompts

acm asks only when stdin and stderr are terminals. Prompts, the diff shown before them, and `Cancelled. Nothing was changed.` go to stderr. Enter and `n` cancel, and cancelling exits 1. Every prompt has a flag; without a terminal, a missing answer exits 2, names the flag, and nothing is read from stdin.

| Command | Prompt | Flags |
|---------|--------|-------|
| `config use` from a config with unsaved edits | `Save, discard, or cancel? [s/d/C]` | `--save`, `--discard` |
| `config use` / `config edit` when a live value conflicts | `[k/t/C]` | `--keep-live`, `--take-config` |
| `config save` | `[y/N]`, or a choice of parts without `--to` | `--to config\|base\|all`, `--yes` |
| `config discard` | `[y/N]` | `--yes` |
| `config remove` of the current config | `[y/N]`, naming the backup directory | `--yes` |
| `config create` / `config edit` API key | `API key: ` with echo off | `--api-key-stdin` |
| `client migrate` when it saves new configs | `[y/N]` | `--yes` |
| `upgrade` | `This replaces <path> (<old>) with <new>. The current binary is kept as <path>.old. Continue? [y/N]` | `--yes` |

`acm config remove` never deletes a config: the directory moves to `~/.acm/backups/configs/<client>/<name>/<UTC timestamp>-removed/` and the path is printed. Removing a config that is not current does not ask.

### Exit codes

`0` success; `1` the operation failed or was cancelled; `2` the invocation is wrong (unknown command, flag, or client, a missing argument, or a prompt that needs a flag). `acm doctor` exits 1 when any row is `error`; a `missing` path is exit 0. `acm client run` passes the client's exit code through; it exits 127 when the client binary is missing and 126 when it is not executable.

### JSON output

Each read command with `--json` prints one JSON object on stdout, with no color and no arrows. Every key is always present: strings are `""` when empty and lists are `[]`.

`acm version --json`

```json
{"version": "0.1.0", "commit": "", "build_date": ""}
```

`acm doctor --json` (`status` is `ok`, `missing`, `warning`, `skipped`, or `error`; a `<client> alias` row is `warning` when a shell alias would run instead of the acm shim, and one `shell aliases` row is `skipped` when the shell is not bash or zsh or does not answer within 3 seconds)

```json
{"checks": [{"name": "codex config", "status": "ok", "detail": "/home/me/.codex"}]}
```

`acm upgrade --json` (`status` is `up-to-date`, `update available`, or `updated`; `asset` is empty when up to date, `executable` is set only when updated, `managed_by` and `upgrade_command` only for a package-managed install)

```json
{"current": "0.1.0", "channel": "stable", "latest": "0.2.0", "status": "update available", "asset": "acm_0.2.0_linux_amd64.tar.gz", "managed_by": "", "upgrade_command": "", "executable": ""}
```

`acm client list --json`

```json
{"clients": [{"client": "codex", "installed": true, "version": "1.0.0", "path": ""}]}
```

`acm client update --json` (`state` is `current`, `pinned`, `update`, `updated`, `unknown`, or `not installed`)

```json
{"clients": [{"client": "codex", "state": "update", "current": "1.0.0", "target": "1.1.0"}]}
```

`acm config status --json` (`state` is `current`, `unknown`, `not imported`, `not configured`, `detached`, `not installed`, `busy`, or `error`; `config` is set only when `state` is `current`)

```json
{"clients": [{"client": "codex", "state": "current", "config": "work", "edited": true, "base_edited": false, "problem": ""}]}
```

`acm config list --json` (the status keys, plus the saved configs)

```json
{"clients": [{"client": "codex", "state": "current", "config": "work", "edited": false, "base_edited": false, "problem": "",
  "configs": [{"name": "work", "description": "relay.example", "current": true}]}]}
```

`acm config show <client> <name> --json` (keys and tokens are never printed; `key_set` and `credentials` say whether they exist; `login` is the client's login kind, such as `apikey`, `chatgpt`, `api`, `oauth`, or `not set`)

```json
{"client": "codex", "name": "work", "description": "relay.example", "login": "apikey", "identity": "", "endpoint": "https://relay.example/v1", "model": "gpt-test", "key_set": true, "credentials": false, "current": true}
```

`acm config diff --json` (clients with no current config are left out; a client whose lock is held has `"busy": true` and no changes; a secret has `"secret": true` and `from` / `to` read `changed`)

```json
{"clients": [{"client": "codex", "config": "work", "busy": false,
  "config_changes": [{"file": "config.toml", "key": "model", "label": "model", "from": "gpt-a", "to": "gpt-b", "secret": false}],
  "base_changes": [], "warnings": []}]}
```

`acm config backups --json` (`reason` is `switch` or `removed`)

```json
{"backups": [{"client": "codex", "time": "20261208T120000Z", "reason": "removed", "path": "/home/me/.acm/backups/configs/codex/work/20261208T120000Z-removed"}]}
```

`acm config field list <client> --json` (`scope` is `whole file`, `every key`, or `field`)

```json
{"client": "codex", "fields": [{"file": "config.toml", "key": "model", "scope": "field", "custom": false}]}
```

`acm schema list --json` lists objects shaped like `acm schema show <client> --json` (`kind` is `builtin`, `url`, `command`, or `file`):

```json
{"schemas": [{"client": "codex", "kind": "builtin", "location": "https://example.invalid/schema.json", "version": "", "fetched_at": "", "error": ""}]}
```

`acm client` installs Codex, Claude, Gemini, and Grok under `~/.acm/clients` and writes shims in `~/.acm/bin`. It does not change system packages, shell aliases, or dotai's permission and sandbox settings. `acm client shell` prints a PATH line and does not edit the shell rc. `acm client list` starts no shell and uses no network; `acm doctor` checks shell aliases with one `$SHELL -ic alias` call (bash or zsh, 3-second limit). Each shim and `~/.acm/libexec/npm` start with `# generated by acm <version>; protocol <n>`. A shim runs `acm client run <client>` whenever `acm` is on PATH, and runs the client binary directly only when `acm` is missing. Every `acm client` command rewrites a shim or the npm wrapper that differs from what the running acm generates, and `acm upgrade` does the same with the new binary after replacing it. `acm config use` replaces config fields and leaves dotai's framework fields in place.

`acm schema update` is the only command that fetches schemas; `acm client install` and `acm client update` do not. Every HTTP request has a timeout: 15 seconds for npm version lookups and schema downloads. A failed fetch leaves `source.json` unchanged. A `--command` source prints `acm: running schema command: <command>` on stderr before running it.

`acm config use` overlays a saved Codex, Claude, Gemini, or Grok config on the directory the bare command reads. That directory is the base: a saved config covers only the config fields it sets, and every other field keeps its live value. The applied config, the base values it covers, and the values last written are recorded in `~/.acm/applied/<client>/stack.json`. Canonical copies live in `~/.acm/configs/<client>/<name>/`. Gemini configs are `~/.gemini/settings.json` auth selection, `~/.gemini/.env` API keys, and `~/.gemini/oauth_creds.json`. Grok configs are `~/.grok/config.toml` (plus `~/.grok/auth.json` when a login wrote one; `acm config create grok` writes only `config.toml`), where every key is tracked: each key a saved config sets follows the config, including permissions, hooks, and MCP, and a key the config does not set keeps its base value. It is an overlay, like the other clients, not a whole-file replacement. Codex configs are `~/.codex/auth.json` plus these keys of `~/.codex/config.toml`: `model`, every `model_*` key (including the `[model_providers.<id>]` tables, `model_reasoning_effort`, and `model_verbosity`), `review_model`, `preferred_auth_method`, `forced_login_method`, `forced_chatgpt_workspace_id`, `chatgpt_base_url`, `disable_response_storage`, and `openai_base_url`. A Codex config that does not set `openai_base_url` clears that key when it is applied, so a ChatGPT login does not keep a relay endpoint; the value it replaced is the covered base and comes back if that config is removed. Everything else in the Codex file, including `mcp_servers`, `features`, `profiles`, `hooks`, `approval_policy`, `sandbox_*`, `projects`, `tui`, `notice`, and `sqlite_home`, stays on the live file: it is not saved into a config and a switch does not overwrite it. Discarding unsaved edits, or `acm config discard`, does write those keys back to the last applied text, so an edit such as `mcp_servers` is reverted. Old `[profiles.*]` blocks in a saved Codex config are ignored and do not block the switch. A Codex config saved by an older version that holds those tables is read the same way; the extra tables are ignored. On Codex and Claude, permissions, hooks, MCP, sandbox, and UI settings stay on the live files. On Grok they live in `config.toml`, where each key a config sets follows that config. `acm config import` saves the current live config, or a directory given with `--from`; for Codex only the config keys of `config.toml` are saved. `acm config create` prompts for the name when none is given, then the description, endpoint, and model, then the API key, and writes a new config without reading or changing the live files. Without a terminal, the name is required and the API key needs `--api-key-stdin`. Create, import, and `config use` require the client to already be installed with `acm client install`. A missing client is reported as `not installed` and is not installed or configured by those commands. A flag already given is not asked again. Codex writes a custom endpoint as a `[model_providers.<name>]` table, selects it with `model_provider`, and sets the top-level `disable_response_storage = true`. Claude writes the model to `model` and `ANTHROPIC_MODEL`; a custom endpoint also sets the Opus, Sonnet, and Haiku model aliases. Gemini stores the model in `model.name` and `GEMINI_MODEL`, and the endpoint in `GOOGLE_GEMINI_BASE_URL`. Grok writes the endpoint on the model and in `[endpoints]`. On a terminal the API key is asked with echo off; from a pipe it is read only with `--api-key-stdin`. `acm config import` still saves the current live config. `acm config show` prints the config summary and does not print keys or tokens. `acm config edit` changes the saved config. When that config is current, the same config fields are written to the live config. `acm config remove` moves a saved config to `~/.acm/backups/configs/<client>/<name>/<UTC timestamp>-removed/`; it is never deleted. Removing the current config writes the covered base values back and clears the applied record; it asks first (or takes `--yes`) and is refused while the directory has unsaved edits. After an upgrade from a version that had no `stack.json`, deleting that current config leaves the live config files in place and the client shows as base modified, instead of deleting them. `acm config rename <client> <old> <new>` renames a saved config and prints `renamed <client>/<old> to <new>`. The description in `meta.json` stays. The success line is not stored: switch builds it at run time from the new name and the description, for example `→ Switched to desk (kept note)`, or `→ Switched to desk` without a description, followed by `Restart <client> if it is running.`; an existing `success` field is ignored. Switching to the config that is already current prints `Already on <name>.` The command does not read or write config files in the client directory. When that config is the current one, `stack.json`, the name record, and Codex `~/.codex/.mode` take the new name. `acm config list`, `acm config status <client>`, and `acm config diff` then differ only by the name, and unsaved edits stay. `acm config rename` renames a saved config. It is refused, and nothing is changed, when the new name already exists, either name is illegal (empty, starting with `-` or `.`, or containing `..`), the old name does not exist, or the client is not installed. A config may use a former verb, such as `status` or `field`, as its name. The client lock is taken first and an earlier journal is finished before the rename is journaled. If the command stops after the directory is renamed and before the applied record is written, the next command for that client finishes the rename or puts it back, so the directory and the record are not left on different names.

Edits made in the client directory stay there. `acm config diff` lists them in two parts: fields of the current config and fields of the base. Secrets are shown only as changed. `acm config save` saves the chosen parts: config fields into the saved config, base fields as the new base. A config field added in the directory that the current config does not set counts as base. `acm config discard` puts the directory back to the values last written, and refuses when no applied record exists. When acm appends a new table at the end of a TOML file, it puts one blank line before the header. When removing keys empties a TOML table, its header goes too, together with the one blank line above it, comment lines inside it, and a comment block attached directly above the header that a blank line separates from the previous section, so a client never reads an empty table such as `[model_providers.<name>]`. Comments that continue the previous section, and a comment block separated from the header by a blank line, such as notes at the end of the file, stay; switching to a config and back gives the same bytes. TOML files are edited in place, line by line, and are never rewritten whole; a TOML parser is used only to check. acm does not convert between TOML shapes. If a key is written in the live file in one shape and the switch needs another, for example the live file has `model_providers = { mine = {...} }` (an inline table) or `model_providers.mine.name = ...` (dotted keys) while the config writes a `[model_providers.relay]` table, or the live file has a `[model_providers.corp]` table while the config writes `model_providers = {...}`, the whole command is refused and no file is written. The message names the file, the key, its shape in the live file, and what to change, such as rewriting `model_providers = { mine = {...} }` as a `[model_providers.mine]` table. A whole key that the same switch deletes, such as Grok `endpoints` going from an inline table to `[endpoints]`, is not a conflict. This check runs for `acm config use`, `acm config save`, `acm config discard`, `acm config edit`, and `acm config remove`. Before any TOML file is written, acm also parses the text before and after: every key other than those being written or deleted must keep the same value at the same full path, each written key must hold the new value, and the result must parse. If not, nothing is written and the keys that would change are named. A live file that cannot be parsed is edited as before, but the result still has to parse. Files acm writes back into the client directory keep their permissions; a file it creates there is 0600. Switching to another config with unsaved edits asks whether to save them or discard them. A prompt that is cancelled changes nothing and exits with status 1; one that cannot be asked because stdin or stderr is not a terminal changes nothing and exits with status 2, naming the flag that answers it. This covers `acm config use`, `acm config save`, `acm config discard`, and an `acm config edit` whose conflict is cancelled or kept as live. Discard copies the files it changes to `~/.acm/backups/switch/<client>/` first. `acm config list` marks a client whose current config or base has unsaved edits. If one client cannot be locked, its journal is unreadable, or its files cannot be read, that client's line shows the problem and where to look; the other clients are still printed, and the exit code is 0. Fields are compared by key, so other keys and order in `config.toml`, JSON, and `.env` files are kept, as are comments in `config.toml` and `.env`. JSON files must be strict JSON: a comment, a trailing comma, or a BOM makes acm refuse to touch the file, and the message names it. In JSON a changed key is replaced where it is, a new key is added at the end of its object, and untouched values keep their exact text. Auth files (`auth.json`, `oauth_creds.json`) are tracked whole. When the client refreshes one for the same config, the new file is saved into the current config and is not an unsaved edit; a file for another config is. The saved file is copied to `~/.acm/backups/configs/<client>/<name>/` before it is replaced. For a Codex ChatGPT login, the same config means the same workspace and the same user in the id_token (`chatgpt_user_id`, else `sub`, else `email`); two members of one team workspace are different configs. A Codex API key login is the same config when the key is the same. A save that would drop keys kept only in the saved config is named before you confirm. `acm config field` adds or removes a custom tracked field for one client. Only leaf fields can be added, such as `env.HTTPS_PROXY` or `statusLine.command`; a key that names an object or a TOML table in the live file or in a saved config (such as `statusLine` or `mcp_servers.work`) is refused with a leaf to use instead. It also refuses files the client does not use, framework fields that never follow a config (such as Claude `permissions.allow`), fields that overlap tracked ones (such as `env` for Claude), fields that would hide unsaved edits, and a field the current config's saved file already sets (for example a config imported from a whole `settings.json`); switch to another config first. A leaf that is not in the live file or any saved config is still added, with a note that it is not there yet and will not match if an object later appears under that key. Removing a field the current config sets first writes the covered base value back.

Each switch is journaled. If one stops halfway, the next command that reads or writes that client finishes it first: `acm config use`, `acm config list`, `acm config create`, `acm config import`, `acm config diff`, `acm config save`, `acm config discard`, `acm config edit`, `acm config field`, `acm config rename`, and `acm config remove`. A removal that stopped after staging `.remove-<name>` is finished without renaming a newer config of the same name onto that directory. If the staged directory is already gone and the same name is a different config, the journal is dropped and that config is left in place. Files are judged one by one: as long as each file still holds either its content from before the switch or the content the switch writes, the files not yet written are written and the switch is finished. Only when some file holds neither, because it changed after the switch stopped, do they refuse and name one way out: `acm config discard <client>`, which backs up the directory and puts it back to its state before that switch. If the current config's directory was deleted by hand, switching away still checks for unsaved edits, and `acm config discard` still works. If the journal itself (`~/.acm/applied/<client>/journal.json`) cannot be read, every command for that client refuses, and `acm config list` shows the problem on that client's line. The message names the way out: check the client directory (when a switch or discard backed up the live files, they are under `~/.acm/backups/switch/<client>/`; `acm config backups <client>` lists them), move the journal aside with `mv journal.json journal.json.broken`, then run `acm config discard <client>` to put the directory back to the last recorded state. Commands that write `~/.grok` (`acm config use`, edit of the current config, `acm config save`, `acm config discard`, remove of the current config, `acm config field remove`) refuse while Grok holds `auth.json.lock`.

Every command that writes a client's directory or record takes an exclusive lock on `~/.acm/applied/<client>/lock` first, so two terminals or a script and an interactive session never interleave their writes. A writer that finds the lock held waits up to 10 seconds, then stops with an error before changing anything. Read commands (`acm config list`, `status`, `show`, and `diff`) do not wait: a client whose lock is held is shown as `busy`, and a read command that named that client exits 1. The lock is released when the process ends, even if it is killed. A prompt does not hold the lock while it waits for an answer; the command checks the directory again when it continues. The applied record (`stack.json`, `name`), saved configs, backups, and shims are written to a temporary file, synced, and renamed into place, so a command killed mid-write leaves the old content whole. The temporary file is removed if the write fails, and its mode is no wider than the file it replaces. The next command that enters a client removes leftover `.acm-*` files in that client's directory and in `~/.acm/applied/<client>/`.

After upgrading from a version that recorded only `~/.acm/active.json` (v0.1.0-pre.6 and earlier), the first command that reads a client builds its record from the config `active.json` names. acm only reads `active.json` to build a missing record and never writes it. Once a client has a record, acm writes the marker `~/.acm/applied/<client>/active-retired` and ignores that client's `active.json` entry from then on, so removing the current config later does not bring a stale entry back. A config field that config sets, and a whole tracked file such as `auth.json` or `oauth_creds.json`, is recorded as before when the live value matches the saved config: the field covers nothing, so switching to another config removes it instead of keeping it as base. When the live value differs — the live file has a field the saved config does not, or the saved config has one the live file does not — that difference is an unsaved edit of the current config. `acm config diff` lists it under the current config's changes, and a secret is shown only as changed. Switching away asks whether to save or discard those edits; if the question cannot be asked because there is no terminal, the live files stay as they are and the command exits 2, naming `--save` and `--discard`. `acm config save` writes the edits into the saved config. A credential file refreshed for the same config follows the existing identity rules and is not an unsaved edit. When the live files already match the saved config, the record is the same as before this fix: the diff is empty, and switching away and back leaves the config field values the same. A blank line moved by that round trip is a known effect of editing the file in place. Deleting that current config does not remove the live config files; the client is shown as base modified so the leftover config is visible. If the config `active.json` names no longer exists, acm cannot tell which fields belong to it and refuses without changing anything; `acm config list` shows the client as such. Put the config back, or remove the client's entry from `active.json` to keep the live files as base.

Run the tests in Docker:

```sh
docker build -f Dockerfile.test -t acm-switch-test .
docker run --rm --network=none acm-switch-test
```

## Design

- `cmd/acm` is the thin executable entrypoint.
- `internal/cli` owns argument dispatch and terminal output.
- `internal/core` owns command specs and planning logic that a future API or Web UI can reuse.

A later `acm serve` can build on `internal/core` instead of reimplementing command behavior for a browser UI.

## Non-goals

The MVP does not implement local proxying, cloud sync, OAuth token management, desktop GUI behavior, or a provider marketplace. It focuses on local config switching for Codex, Claude, Gemini, and Grok.

## Development

```sh
go test ./...
go run ./cmd/acm help
go run ./cmd/acm doctor
go run ./cmd/acm config list
go run ./cmd/acm upgrade --check
```

## Releases

GitHub Actions builds release artifacts when a `v*` tag is pushed to `git@github.com:dotaikit/acm.git`:

```sh
git remote add origin git@github.com:dotaikit/acm.git
git tag v0.1.0
git push origin v0.1.0
```

The release workflow runs `go test ./...`, builds Linux/macOS/Windows artifacts for amd64 and arm64, uploads archives to the GitHub Release, and generates:

- `checksums.txt`
- `install.sh`
- `install.ps1`
- `acm.rb`
- `scoop-acm.json`

For package-manager upgrades, create these repositories:

- `dotaikit/homebrew-tap` with formula path `Formula/acm.rb`
- `dotaikit/scoop-bucket` with manifest path `bucket/acm.json`

Then configure repository secrets on `dotaikit/acm`:

- `HOMEBREW_TAP_TOKEN`: token with contents write access to the Homebrew tap
- `SCOOP_BUCKET_TOKEN`: token with contents write access to the Scoop bucket

Optional repository variables can override the target repositories:

- `HOMEBREW_TAP_REPO`, default `dotaikit/homebrew-tap`
- `SCOOP_BUCKET_REPO`, default `dotaikit/scoop-bucket`

When a tag is published, the workflow updates the tap and bucket after the GitHub Release is created. If either token is missing, that package-manager update is skipped without failing the release.

## Updates

If installed with the shell installer, PowerShell installer, manual release download, or a copied binary, check the saved channel. The default channel is stable. `acm upgrade --pre` checks the pre-release channel once and does not change the saved channel.

```sh
acm upgrade --check
acm upgrade --pre --check
acm upgrade channel pre
```

Install the selected release over the currently running binary:

```sh
acm upgrade
acm upgrade --pre
```

`upgrade` asks for confirmation before replacing the current `acm` binary. Use `--yes` or `-y` for intentional scripts:

```sh
acm upgrade --yes
```

The updater downloads the platform-specific release artifact from `dotaikit/acm`, verifies it against `checksums.txt`, extracts the `acm` binary, and replaces the currently running executable. macOS and Linux self-update are supported. On Windows, `acm upgrade --check` works, but self-update currently reports that manual download is required.

If `acm` detects that the running binary is managed by Homebrew or Scoop, it does not replace the binary itself. It prints the package-manager command instead:

```text
managed-by: homebrew
upgrade-command: brew update && brew upgrade acm
```

or:

```text
managed-by: scoop
upgrade-command: scoop update acm
```
