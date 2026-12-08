# acm

`acm` is Agent Config Manager: a small command-line tool for saved accounts of Codex, Claude, Gemini, and Grok.

The intended workflow is closer to `nvm` or `uv` than to a desktop settings app. You should be able to list saved accounts, see which one is active, switch an agent to an account, and restore from backups without opening a GUI.

This project is not affiliated with ACM, the Association for Computing Machinery, or AWS Certificate Manager. AWS exposes Certificate Manager under `aws acm ...`; this project intentionally uses a standalone lowercase `acm` binary for local agent configuration.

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

## Accounts

`acm switch` saves an account under `~/.acm/configs/<agent>/<name>/` and applies it to the directory the bare client reads: `~/.codex`, `~/.claude`, `~/.gemini`, or `~/.grok`. `acm list` shows each client's current account and whether that client is installed. `acm client` installs the copies acm manages.

```sh
acm client install codex
acm switch import codex work
acm switch create codex relay --endpoint https://proxy.example/v1
acm switch codex relay
acm list
```

## Backups

acm has no separate backup command. Before `acm switch` changes, removes, restores, or discards anything in a client directory, it copies the files it is about to change to `~/.acm/backups/switch/<agent>/`. Saved configs live in `~/.acm/configs/<agent>/<name>/`, and a saved file is copied to `~/.acm/backups/configs/<agent>/<name>/` before acm replaces it. `acm switch restore <agent>` puts the client directory back to the values last written. Backups made by older versions under `~/.acm/backups/<timestamp>-<agent>` are left in place; copy files back by hand if you need them.

## Command Surface

```sh
acm list [agent]
acm doctor
acm upgrade [--check] [--pre] [--yes]
acm upgrade channel [pre|stable]
acm client [list|install|update|run|env|pin|unpin|migrate]
acm schema [list|update|source|import|show]
acm switch [codex|claude|gemini|grok|import|create|add|rm|show|edit|diff|apply|restore|field|mv]
acm switch <agent> [name|status]
acm switch import <agent> <name> [--description <text>] [--from <dir>]
acm switch create <agent> <name> [--description <text>] [--endpoint <url>] [--model <name>]
acm switch show <agent> [name]
acm switch edit <agent> <name> [--description <text>] [--endpoint <url>] [--model <name>] [--api-key]
acm switch add <agent> <name> [--description <text>] [--from <dir>]
acm switch rm <agent> <name>
acm switch mv <agent> <old> <new>
acm switch diff [<agent> [name]]
acm switch apply [<agent> [name]]
acm switch restore [<agent> [name]]
acm switch field <agent> <add|rm> <file> <key>
```

These commands are implemented.

`acm client` installs Codex, Claude, Gemini, and Grok under `~/.acm/clients` and writes shims in `~/.acm/bin`. It does not change system packages, shell aliases, or dotai's permission and sandbox settings. `acm client env` prints a PATH line and does not edit the shell rc. `acm switch` replaces account fields and leaves dotai's framework fields in place.

`acm switch` overlays a saved Codex, Claude, Gemini, or Grok account on the directory the bare command reads. That directory is the base: a saved config covers only the account fields it sets, and every other field keeps its live value. The applied config, the base values it covers, and the values last written are recorded in `~/.acm/applied/<agent>/stack.json`. Canonical copies live in `~/.acm/configs/<agent>/<name>/`. Gemini accounts are `~/.gemini/settings.json` auth selection, `~/.gemini/.env` API keys, and `~/.gemini/oauth_creds.json`. Grok accounts are `~/.grok/auth.json` plus `~/.grok/config.toml`, where every key is tracked: each key a saved config sets follows the config, including permissions, hooks, and MCP, and a key the config does not set keeps its base value. It is an overlay, like the other clients, not a whole-file replacement. Codex accounts are `~/.codex/auth.json` plus these keys of `~/.codex/config.toml`: `model`, every `model_*` key (including the `[model_providers.<id>]` tables, `model_reasoning_effort`, and `model_verbosity`), `review_model`, `preferred_auth_method`, `forced_login_method`, `forced_chatgpt_workspace_id`, `chatgpt_base_url`, `disable_response_storage`, and `openai_base_url`. A Codex config that does not set `openai_base_url` clears that key when it is applied, so a ChatGPT login does not keep a relay endpoint; the value it replaced is the covered base and comes back if that config is removed. Everything else in the Codex file, including `mcp_servers`, `features`, `profiles`, `hooks`, `approval_policy`, `sandbox_*`, `projects`, `tui`, `notice`, and `sqlite_home`, stays on the live file: it is not saved into a config and a switch does not overwrite it. Discarding unsaved edits, or `acm switch restore`, does write those keys back to the last applied text, so an edit such as `mcp_servers` is reverted. Old `[profiles.*]` blocks in a saved Codex config are ignored and do not block the switch. A Codex config saved by an older version that holds those tables is read the same way; the extra tables are ignored. On Codex and Claude, permissions, hooks, MCP, sandbox, and UI settings stay on the live files. On Grok they live in `config.toml`, where each key a config sets follows that config. `acm switch import` saves the current live account, or a directory given with `--from`; for Codex only the account keys of `config.toml` are saved. `acm switch create` prompts for the description, endpoint, and model, then the API key, and writes a new account without reading or changing the live files. Create, import, add, and switch require the client to already be installed with `acm client install`. A missing client is reported as `not installed` and is not installed or configured by those commands. A flag already given is not asked again. Codex writes a custom endpoint as a `[model_providers.<name>]` table, selects it with `model_provider`, and sets the top-level `disable_response_storage = true`. Claude writes the model to `model` and `ANTHROPIC_MODEL`; a custom endpoint also sets the Opus, Sonnet, and Haiku model aliases. Gemini stores the model in `model.name` and `GEMINI_MODEL`, and the endpoint in `GOOGLE_GEMINI_BASE_URL`. Grok writes the endpoint on the model and in `[endpoints]`. On a pipe, only the API key is read from stdin. `acm switch add` still saves the current live account. `acm switch show` prints the account summary and does not print keys or tokens. `acm switch edit` changes the saved account. When that account is current, the same account fields are written to the live config. `acm switch rm` deletes a saved config. Deleting the current config writes the covered base values back and clears the applied record; it is refused while the directory has unsaved edits. After an upgrade from a version that had no `stack.json`, deleting that current config leaves the live account files in place and the client shows as base modified, instead of deleting them. `acm switch mv <agent> <old> <new>` renames a saved config. The description in `meta.json` stays. The success line is not stored: switch builds it at run time from the new name and the description, for example `→ Switched to desk (kept note)`, and an existing `success` field is ignored. The command does not read or write account files in the client directory. When that config is the current one, `stack.json`, the name record, `active.json` when that file still names it, and Codex `~/.codex/.mode` take the new name. `acm list`, `acm switch <agent> status`, and `acm switch diff` then differ only by the name, and unsaved edits stay. A rename is refused, and nothing is changed, when the new name already exists, either name is illegal, the new name is reserved, the old name does not exist, or the client is not installed. `field` and `mv` are reserved names. A config that already uses one of them still works; a new config cannot be created or renamed to it. There is no `rename` alias. The client lock is taken first and an earlier journal is finished before the rename is journaled. If the command stops after the directory is renamed and before the applied record is written, the next command for that client finishes the rename or puts it back, so the directory and the record are not left on different names.

Edits made in the client directory stay there. `acm switch diff` lists them in two parts: fields of the current config and fields of the base. Secrets are shown only as changed. `acm switch apply` saves the chosen parts: config fields into the saved config, base fields as the new base. An account field added in the directory that the current config does not set counts as base. `acm switch restore` puts the directory back to the values last written, and refuses when no applied record exists. When acm appends a new table at the end of a TOML file, it puts one blank line before the header. When removing keys empties a TOML table, its header goes too, together with the one blank line above it, comment lines inside it, and a comment block attached directly above the header that a blank line separates from the previous section, so a client never reads an empty table such as `[model_providers.<name>]`. Comments that continue the previous section, and a comment block separated from the header by a blank line, such as notes at the end of the file, stay; switching to a config and back gives the same bytes. TOML files are edited in place, line by line, and are never rewritten whole; a TOML parser is used only to check. acm does not convert between TOML shapes. If a key is written in the live file in one shape and the switch needs another, for example the live file has `model_providers = { mine = {...} }` (an inline table) or `model_providers.mine.name = ...` (dotted keys) while the config writes a `[model_providers.relay]` table, or the live file has a `[model_providers.corp]` table while the config writes `model_providers = {...}`, the whole command is refused and no file is written. The message names the file, the key, its shape in the live file, and what to change, such as rewriting `model_providers = { mine = {...} }` as a `[model_providers.mine]` table. A whole key that the same switch deletes, such as Grok `endpoints` going from an inline table to `[endpoints]`, is not a conflict. This check runs for switch, `apply`, `restore`, `edit`, and `rm`. Before any TOML file is written, acm also parses the text before and after: every key other than those being written or deleted must keep the same value at the same full path, each written key must hold the new value, and the result must parse. If not, nothing is written and the keys that would change are named. A live file that cannot be parsed is edited as before, but the result still has to parse. Files acm writes back into the client directory keep their permissions; a file it creates there is 0600. Switching to another config with unsaved edits asks whether to save them or discard them. A prompt that is cancelled, or that cannot be answered because stdin is not a terminal or is closed, changes nothing and exits with status 1; this covers switch, `apply`, `restore`, and an `edit` whose conflict is cancelled or kept as live. Restore and discard copy the files they change to `~/.acm/backups/switch/<agent>/` first, as switch and rm do. `acm list` marks a client whose current config or base has unsaved edits. If one client cannot be locked, its journal is unreadable, or its files cannot be read, that client's line shows the problem and where to look; the other clients are still printed, and the exit code is 0. Fields are compared by key, so other keys and order in `config.toml`, JSON, and `.env` files are kept, as are comments in `config.toml` and `.env`. JSON files must be strict JSON: a comment, a trailing comma, or a BOM makes acm refuse to touch the file, and the message names it. In JSON a changed key is replaced where it is, a new key is added at the end of its object, and untouched values keep their exact text. Auth files (`auth.json`, `oauth_creds.json`) are tracked whole. When the client refreshes one for the same account, the new file is saved into the current config and is not an unsaved edit; a file for another account is. The saved file is copied to `~/.acm/backups/configs/<agent>/<name>/` before it is replaced. For a Codex ChatGPT login, the same account means the same workspace and the same user in the id_token (`chatgpt_user_id`, else `sub`, else `email`); two members of one team workspace are different accounts. A Codex API key login is the same account when the key is the same. A save that would drop keys kept only in the saved config is named before you confirm. `acm switch field` adds or removes a custom tracked field for one client. Only leaf fields can be added, such as `env.HTTPS_PROXY` or `statusLine.command`; a key that names an object or a TOML table in the live file or in a saved config (such as `statusLine` or `mcp_servers.work`) is refused with a leaf to use instead. It also refuses files the client does not use, framework fields that never follow a config (such as Claude `permissions.allow`), fields that overlap tracked ones (such as `env` for Claude), fields that would hide unsaved edits, and a field the current config's saved file already sets (for example a config imported from a whole `settings.json`); switch to another config first. A leaf that is not in the live file or any saved config is still added, with a note that it is not there yet and will not match if an object later appears under that key. Removing a field the current config sets first writes the covered base value back.

Each switch is journaled. If one stops halfway, the next command that reads or writes that client finishes it first: `acm switch`, `acm list`, `create`, `import`, `add`, `diff`, `apply`, `restore`, `edit`, `field`, `mv`, and `rm`. A removal that stopped after staging `.remove-<name>` is finished without renaming a newer config of the same name onto that directory. If the staged directory is already gone and the same name is a different config, the journal is dropped and that config is left in place. Files are judged one by one: as long as each file still holds either its content from before the switch or the content the switch writes, the files not yet written are written and the switch is finished. Only when some file holds neither, because it changed after the switch stopped, do they refuse and name one way out: `acm switch restore <agent>`, which backs up the directory and puts it back to its state before that switch. If the current config's directory was deleted by hand, switching away still checks for unsaved edits, and `acm switch restore` still works. If the journal itself (`~/.acm/applied/<agent>/journal.json`) cannot be read, every command for that client refuses, and `acm list` shows the problem on that client's line. The message names the way out: check the client directory (files replaced by a switch are copied to `~/.acm/backups/switch/<agent>/` first), move the journal aside with `mv journal.json journal.json.broken`, then run `acm switch restore <agent>` to put the directory back to the last recorded state. Commands that write `~/.grok` (switch, edit of the current config, apply, restore, rm of the current config, field rm) refuse while Grok holds `auth.json.lock`.

Every `acm switch` command and `acm list` takes an exclusive lock on `~/.acm/applied/<agent>/lock` before reading or writing that client's directory or record, so two terminals or a script and an interactive session never interleave their writes. A command that finds the lock held waits up to 10 seconds, then stops with an error before changing anything. The lock is released when the process ends, even if it is killed. A prompt does not hold the lock while it waits for an answer; the command checks the directory again when it continues. The applied record (`stack.json`, `name`), `active.json`, saved configs, and backups are written to a temporary file, synced, and renamed into place, so a command killed mid-write leaves the old content whole. The temporary file is removed if the write fails, and its mode is no wider than the file it replaces. The next command that enters a client removes leftover `.acm-*` files in that client's directory and in `~/.acm/applied/<agent>/`.

After upgrading from a version that recorded only `~/.acm/active.json` (v0.1.0-pre.6 and earlier), the first command that reads a client builds its record from the config `active.json` names. An account field that config sets, and a whole tracked file such as `auth.json` or `oauth_creds.json`, is recorded as before when the live value matches the saved config: the field covers nothing, so switching to another config removes it instead of keeping it as base. When the live value differs — the live file has a field the saved config does not, or the saved config has one the live file does not — that difference is an unsaved edit of the current config. `acm switch diff` lists it under the current config's changes, and a secret is shown only as changed. Switching away asks whether to save or discard those edits; if the question cannot be answered, the live files stay as they are and the command exits 1. `acm switch apply` writes the edits into the saved config. A credential file refreshed for the same account follows the existing identity rules and is not an unsaved edit. When the live files already match the saved config, the record is the same as before this fix: the diff is empty, and switching away and back leaves the account field values the same. A blank line moved by that round trip is a known effect of editing the file in place. Deleting that current config does not remove the live account files; the client is shown as base modified so the leftover account is visible. If the config `active.json` names no longer exists, acm cannot tell which fields belong to it and refuses without changing anything; `acm list` shows the client as such. Put the config back, or remove the client's entry from `active.json` to keep the live files as base.

Verify `switch` in Docker:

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

The MVP does not implement local proxying, cloud sync, OAuth token management, desktop GUI behavior, or a provider marketplace. It focuses on local account switching for Codex, Claude, Gemini, and Grok.

## Development

```sh
go test ./...
go run ./cmd/acm help
go run ./cmd/acm doctor
go run ./cmd/acm list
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
