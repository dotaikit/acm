# acm

`acm` is Agent Config Manager, a command-line tool for local agent configuration.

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

## Terminal restore

Launching a managed client on a terminal restores that terminal when the client exits or is suspended. The alternate screen is left only when the terminal reports that it is on, and the mode reply is read before the shell prompt returns.

## Clients

`acm client` installs Codex, Claude, Gemini, and Grok under `~/.acm/clients` and writes shims in `~/.acm/bin`. It does not change system packages or shell rc files. `acm client env` prints a PATH line. `acm client run` launches the managed copy and restores the terminal when the client exits.

```sh
acm client install codex
acm client list
acm client update --check
acm client env
```

## Config documents

JSON and TOML account files are edited by key. Untouched JSON values keep their text. TOML is edited in place, line by line, and a TOML parser checks the result before it is kept. Comments in TOML and `.env` files stay.

## Commands

```sh
acm list [agent]
acm doctor
acm upgrade [--check] [--pre] [--yes]
acm upgrade channel [pre|stable]
acm client [list|install|update|run|env|pin|unpin]
acm schema [list|update|source|import|show]
acm switch [codex|claude|gemini|grok|import|create|add|rm|show|edit|diff|apply|restore|field]
```

`acm schema` stores client config schemas under `~/.acm/schema`. Installing or updating a managed client fetches that client's schema and keeps the last good copy when a fetch fails.

`acm switch` overlays a saved account on the client directory. The client directory is the base: a saved config covers only the account fields it sets. The applied config, the covered base, and the values last written are recorded under `~/.acm/applied/<agent>/`. `acm switch import` saves the current live account. `acm switch create` prompts for the description, endpoint, and model, then the API key, and writes a new account without changing the live files. `acm switch show` prints the account summary and does not print keys or tokens. `acm switch edit` changes the saved account. `acm switch diff` lists unsaved edits. `acm switch apply` saves them. `acm switch restore` puts the client directory back to the values last written. `acm switch field` adds or removes one custom tracked field. `acm switch rm` deletes a saved config.

`acm list` prints Codex, Claude, Gemini, and Grok. Each line says `not installed` until a later command records a client install. Saved account names under `~/.acm/configs/<agent>/<name>/` are listed under that client. `acm doctor` checks the ACM root and each agent's default config directory.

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

## Non-goals

The installers and the release workflow do not implement local proxying, cloud sync, OAuth token management, desktop GUI behavior, or a provider marketplace.

