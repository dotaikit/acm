# acm

`acm` is a small command-line tool for saved configs of Codex, Claude, Gemini, and Grok.

The intended workflow is closer to `nvm` or `uv` than to a desktop settings app. You should be able to list saved configs, see which one is active, switch a client to a config, and restore from backups without opening a GUI.

This project is not affiliated with ACM, the Association for Computing Machinery, or AWS Certificate Manager. AWS exposes Certificate Manager under `aws acm ...`; this project intentionally uses a standalone lowercase `acm` binary for local client configuration.

## Installation

Until the first formal release is published, install on the `pre` channel. Stable selects formal releases. The `pre` channel selects the newest version from both pre-releases and formal releases.

### macOS and Linux

Set `ACM_CHANNEL=pre` to install the latest version on the pre channel and save that channel for upgrades. Leave it unset to select a stable artifact. The installer preserves any saved channel. To move future updates to stable, run `acm upgrade channel stable`. To pin a release, set `ACM_VERSION` to its version, using the published tag of the first signed release or a later signed release. Set `ACM_INSTALL_DIR` to override `~/.local/bin`.

```sh
(
  set -eu
  installer=$(mktemp)
  trap 'rm -f "$installer"' EXIT
  url=https://raw.githubusercontent.com/dotaikit/acm/main/install.sh
  curl -q -fsSL --proto '=https' --proto-redir '=https' --max-time 60 "$url" -o "$installer"
  sh "$installer"
)
```

Export the variables before running the block. The installer requires curl 7.83.0 or newer and OpenSSH 8.1 or newer. It verifies the release signature and the archive checksum before running acm. The manual install below also supports retained release files. On macOS, installs and upgrades use the native arm64 build on Apple Silicon, including from a Rosetta shell.

### Windows

The Windows installer installs the acm CLI. Config switching requires an acm-managed client, so switching configs for separately installed Windows clients is currently unsupported. Managed client installation, updates, and launch shims require macOS or Linux.

Set `$env:ACM_CHANNEL = "pre"` to install from the pre channel and save that channel for upgrades. Leave it unset to select a stable artifact. The installer preserves any saved channel. To move future updates to stable, run `acm upgrade channel stable`. To pin a release, set `$env:ACM_VERSION` to its version, using the published tag of the first signed release or a later signed release.

```powershell
& {
    $ErrorActionPreference = "Stop"
    $Installer = Join-Path ([IO.Path]::GetTempPath()) ("acm-install-" + [guid]::NewGuid() + ".ps1")
    try {
        $Url = "https://raw.githubusercontent.com/dotaikit/acm/main/install.ps1"
        Invoke-WebRequest -UseBasicParsing -TimeoutSec 60 -Uri $Url -OutFile $Installer
        powershell.exe -NoProfile -ExecutionPolicy Bypass -File $Installer
        if ($LASTEXITCODE -ne 0) { throw "The installer failed with exit code $LASTEXITCODE" }
    } finally {
        if (Test-Path -LiteralPath $Installer) { Remove-Item -LiteralPath $Installer }
    }
}
```

The execution policy option applies to the child process. If your organization enforces a policy that blocks scripts, follow the Windows manual install below or use an approved Scoop installation.

The PowerShell installer uses `ssh-keygen.exe -Y verify` from OpenSSH Client 8.1 or newer, then verifies the SHA-256 checksum of the ZIP. It installs `acm.exe` into `%USERPROFILE%\.local\bin`. Set `$env:ACM_INSTALL_DIR` to use a different directory.

Enable OpenSSH Client in Windows Optional Features. From PowerShell, run `ssh-keygen.exe -Y verify -n acm-release` to check whether the installed version recognizes the operation. A message about missing arguments confirms support. If Windows ships an older build, install a current [Win32-OpenSSH release](https://github.com/PowerShell/Win32-OpenSSH/releases) and ensure its client tools come first on PATH. [Microsoft OpenSSH Client installation](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_install_firstuse)

Homebrew and Scoop receive formal releases only. Use the standalone installer for previews.

### Homebrew

Install from the ACM tap:

```sh
brew tap dotaikit/tap
brew install dotaikit/tap/acm
```

Upgrade with Homebrew:

```sh
brew update
brew upgrade acm
```

To install an older formal version from the tap history, use the Homebrew procedure under Rollback.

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

For a global installation, run `scoop update` followed by `scoop update -g acm` from an elevated PowerShell session.

### Release verification

The Go updater embeds the Ed25519 release public key. The Unix and PowerShell installers embed the same key in OpenSSH allowed signers format. The installers come from the current main branch, including for pinned installs, so they use current trust and withdrawal policy. The signed installation path requires a release that includes both signature assets. Unsigned historical releases require their original installation procedure. Bootstrap trusts the repository and HTTPS for the installer script itself. For independent verification, obtain the `acm-release ssh-ed25519 …` line from a trusted copy of the installer or directly from the release maintainer. Save it as `allowed_signers` in a private directory. Never take the trust key from the release files you are verifying.

The manifest's raw Ed25519 signature is `checksums.txt.sig`. Its OpenSSH signature is `checksums.txt.sshsig`, with principal and namespace `acm-release`. After verifying the signature, confirm that the manifest has exactly one `# acm-version v<version>` line for the requested tag, then verify your archive's SHA-256 checksum. The manual install blocks below perform these checks. Consult the current withdrawal list in `deploy/withdrawn-versions.txt` before using retained files offline.

Paste these helpers into your shell before running the Unix manual install or rollback blocks. The mkdir lock coordinates with current acm versions. The file lock also covers older updaters. Without `flock`, the helper can take the file lock through a private staged or retained executable. If you lack such a copy or it predates lock support, stop all older updaters and prevent them from starting before setting `ACM_ALLOW_LEGACY_UNLOCKED=1`.

```sh
acm_probe() (
  trap - EXIT
  # Keep descendants from holding the caller's output pipe open.
  probe_dir=$(mktemp -d "${TMPDIR:-/tmp}/acm-probe.XXXXXXXX") || exit 1
  unset GH_TOKEN GITHUB_TOKEN
  if [ "$1" = --legacy-lock ]; then
    shift
    "$@" <&3 > "$probe_dir/out" 2> "$probe_dir/err" 3<&- &
  else
    "$@" <&3 > "$probe_dir/out" 2> "$probe_dir/err" 3<&- 9>&- &
  fi
  probe_pid=$!
  (
    sleep 5 &
    timer=$!
    trap 'kill "$timer" 2>/dev/null || :; exit 0' TERM
    wait "$timer" || exit
    kill -KILL "$probe_pid" 2>/dev/null || :
  ) </dev/null >/dev/null 2>&1 3<&- 9>&- &
  watchdog=$!
  # Only the process that reads the output should remove it.
  trap 'rm -rf "$probe_dir"' EXIT
  probe_status=0
  wait "$probe_pid" || probe_status=$?
  kill "$watchdog" 2>/dev/null || :
  wait "$watchdog" 2>/dev/null || :
  cat "$probe_dir/out" || exit 1
  cat "$probe_dir/err" >&2 || exit 1
  exit "$probe_status"
) 3<&0

acm_check_executable() (
  path=$1
  [ -f "$path" ] && [ ! -L "$path" ] && [ -O "$path" ] || {
    printf 'Executable must be a regular file owned by the current user: %s\n' "$path" >&2
    exit 1
  }
  mode=$(stat -c '%a' "$path" 2>/dev/null || stat -f '%Lp' "$path") || exit 1
  case "$mode" in ""|*[!0-7]*) exit 1 ;; esac
  if [ "$((0$mode & 022))" -ne 0 ]; then
    printf 'Executable grants write access to its group or others: %s\n' "$path" >&2
    exit 1
  fi
)

acm_check_withdrawal() (
  set -eu
  tag="v${1#v}"
  policy_dir=$(mktemp -d "${TMPDIR:-/tmp}/acm-policy.XXXXXXXX")
  trap 'rm -rf "$policy_dir"' EXIT
  if [ -n "${ACM_OFFLINE_POLICY:-}" ]; then
    policy=$ACM_OFFLINE_POLICY
  else
    policy="$policy_dir/withdrawn-versions.txt"
    curl_status=0
    status=$(ulimit -f 128 && curl -q --fail --silent --show-error --proto '=https' --max-time 10 --max-filesize 65536 \
      -H 'Accept: application/vnd.github.raw+json' -H 'Cache-Control: no-cache' \
      -w '%{http_code}' 'https://api.github.com/repos/dotaikit/acm/contents/deploy/withdrawn-versions.txt?ref=main' \
      -o "$policy" 2> "$policy_dir/curl-error") || curl_status=$?
    case "$curl_status:$status" in
      0:200) [ "$(wc -c < "$policy")" -le 65536 ] || exit 1 ;;
      22:404) : > "$policy" ;;
      *) cat "$policy_dir/curl-error" >&2; printf 'Could not fetch the release withdrawal policy.\n' >&2; exit 1 ;;
    esac
  fi
  LC_ALL=C awk -v tag="$tag" '
    BEGIN { version = "^v(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)(-pre[.][1-9][0-9]*)?$" }
    { sub(/^[[:space:]]+/, ""); sub(/[[:space:]]+$/, "") }
    /^($|#)/ { next }
    $0 !~ version { invalid = 1 }
    $0 == tag { withdrawn = 1 }
    END {
      if (invalid || tag !~ version) { print "Invalid release withdrawal policy or tag." > "/dev/stderr"; exit 1 }
      if (withdrawn) { print "Release " tag " was withdrawn." > "/dev/stderr"; exit 1 }
    }
  ' "$policy"
)

acm_take_legacy_lock() {
  if command -v flock >/dev/null 2>&1; then
    exec 9>>"$lock_file"
    acm_probe --legacy-lock flock -n 9 && return 0
  elif [ ! -e "$acm_dir/acm" ] && [ ! -L "$acm_dir/acm" ]; then
    return 0
  else
    lock_status=2
    if { [ -e "$1" ] || [ -L "$1" ]; } && ! [ "$1" -ef "$acm_dir/acm" ]; then
      acm_check_executable "$1" || return 1
      exec 9>>"$lock_file"
      if lock_result=$(acm_probe --legacy-lock "$1" __install-lock 2>/dev/null); then
        if [ "$lock_result" = locked ]; then return 0; fi
        lock_status=1
      else
        lock_status=$?
      fi
    fi
    if [ "$lock_status" -eq 2 ]; then
      if [ "${ACM_ALLOW_LEGACY_UNLOCKED:-}" = 1 ]; then return 0; fi
      printf 'Install flock or stop all older upgrades before retrying with ACM_ALLOW_LEGACY_UNLOCKED=1.\n' >&2
      return 1
    fi
  fi
  printf 'The legacy acm file lock was busy or unavailable.\n' >&2
  return 1
}
```

Paste this equivalent helper into PowerShell before running the Windows manual install or rollback blocks:

```powershell
function Invoke-AcmProbe([string]$File, [string]$Arguments, [string]$InputFile = "") {
    $Start = [Diagnostics.ProcessStartInfo]::new($File, $Arguments)
    $Start.UseShellExecute = $false
    $Start.CreateNoWindow = $true
    $Start.RedirectStandardOutput = $true
    $Start.RedirectStandardError = $true
    $Start.RedirectStandardInput = [bool]$InputFile
    $Start.EnvironmentVariables.Remove("GH_TOKEN")
    $Start.EnvironmentVariables.Remove("GITHUB_TOKEN")
    $Clock = [Diagnostics.Stopwatch]::StartNew()
    $Native = [Diagnostics.Process]::Start($Start)
    try {
        $Output = $Native.StandardOutput.ReadToEndAsync()
        $Errors = $Native.StandardError.BaseStream.CopyToAsync([IO.Stream]::Null)
        if ($InputFile) {
            $InputStream = [IO.File]::OpenRead($InputFile)
            try {
                $Writing = $InputStream.CopyToAsync($Native.StandardInput.BaseStream)
                if (-not $Writing.Wait([Math]::Max(0, 5000 - [int]$Clock.ElapsedMilliseconds))) {
                    throw "Executable probe timed out: $File"
                }
            } finally {
                $InputStream.Dispose()
            }
            $Native.StandardInput.BaseStream.Close()
        }
        if (-not $Native.WaitForExit([Math]::Max(0, 5000 - [int]$Clock.ElapsedMilliseconds)) -or
            -not [Threading.Tasks.Task]::WaitAll([Threading.Tasks.Task[]]@($Output, $Errors), [Math]::Max(0, 5000 - [int]$Clock.ElapsedMilliseconds))) {
            throw "Executable probe timed out: $File"
        }
        if ($Native.ExitCode -ne 0) { throw "Executable probe failed: $File (exit $($Native.ExitCode))" }
        return $Output.Result.TrimEnd([char[]]"`r`n")
    } finally {
        try {
            if (-not $Native.HasExited) { $Native.Kill() }
        } finally {
            $Native.Dispose()
        }
    }
}

function Assert-AcmPrivateExecutable([string]$Path) {
    $Item = Get-Item -LiteralPath $Path -Force
    if ($Item.PSIsContainer -or ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Executable must be a regular file: $Path"
    }
    $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Acl = Get-Acl -LiteralPath $Path
    if ($Acl.GetOwner([Security.Principal.SecurityIdentifier]) -ne $Identity) {
        throw "Executable must be owned by the current user: $Path"
    }
    $Trusted = @($Identity.Value, "S-1-5-18", "S-1-5-32-544")
    $Write = [Security.AccessControl.FileSystemRights](
        "WriteData, AppendData, WriteAttributes, WriteExtendedAttributes, Delete, ChangePermissions, TakeOwnership")
    $Rules = $Acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])
    foreach ($Rule in $Rules) {
        if ($Rule.AccessControlType -eq "Allow" -and $Rule.IdentityReference.Value -notin $Trusted -and
                ($Rule.FileSystemRights -band $Write) -and
                -not ($Rule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)) {
            throw "Executable grants write access to $($Rule.IdentityReference.Value): $Path"
        }
    }
}

function Assert-AcmSignedAsset([string]$Tag, [string]$Asset) {
    $SignerFile = (Get-Item -LiteralPath .\allowed_signers).FullName
    $Signature = (Get-Item -LiteralPath .\checksums.txt.sshsig).FullName
    $Checksums = (Get-Item -LiteralPath .\checksums.txt).FullName
    $SshKeygen = (Get-Command ssh-keygen.exe -CommandType Application -ErrorAction Stop).Source
    [void](Invoke-AcmProbe $SshKeygen ('-Y verify -f "{0}" -I acm-release -n acm-release -s "{1}"' -f $SignerFile, $Signature) $Checksums)
    $Lines = [IO.File]::ReadAllLines($Checksums)
    $VersionLines = @($Lines | Where-Object { $_.StartsWith("# acm-version ") })
    if ($VersionLines.Count -ne 1 -or $VersionLines[0] -cne "# acm-version $Tag") { throw "Signed release version mismatch" }
    $Entries = @($Lines | Where-Object { $_ -cmatch ('^\S+[ \t]+\*?' + [regex]::Escape($Asset) + '\z') })
    if ($Entries.Count -ne 1) { throw "Expected one checksum for $Asset" }
    $Hash = [regex]::Match($Entries[0], '^([0-9a-fA-F]{64})[ \t]')
    if (-not $Hash.Success -or (Get-FileHash -LiteralPath $Asset -Algorithm SHA256).Hash -ne $Hash.Groups[1].Value) {
        throw "Invalid or mismatched checksum for $Asset"
    }
}

function Assert-AcmNotWithdrawn([string]$Tag, [string]$OfflinePolicy = "") {
    $Pattern = '\Av(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-pre\.[1-9][0-9]*)?\z'
    if ($Tag -cnotmatch $Pattern) { throw "Invalid release tag: $Tag" }
    if ($OfflinePolicy) {
        $Lines = [IO.File]::ReadAllLines((Get-Item -LiteralPath $OfflinePolicy -ErrorAction Stop).FullName)
    } else {
        try {
            $Response = Invoke-WebRequest -UseBasicParsing -TimeoutSec 10 -MaximumRedirection 0 -ErrorAction Stop `
                -Uri 'https://api.github.com/repos/dotaikit/acm/contents/deploy/withdrawn-versions.txt?ref=main' `
                -Headers @{ Accept = 'application/vnd.github.raw+json'; 'Cache-Control' = 'no-cache' }
        } catch {
            $ErrorResponse = $_.Exception.GetBaseException().Response
            if ($ErrorResponse -and [int]$ErrorResponse.StatusCode -eq 404) { return }
            throw
        }
        if ([int]$Response.StatusCode -ne 200) { throw "Unexpected release withdrawal policy response" }
        if ($Response.RawContentLength -gt 64KB) { throw "Release withdrawal policy exceeds its size limit" }
        $Content = $Response.Content
        if ($Content -is [byte[]]) { $Content = [Text.Encoding]::UTF8.GetString($Content) }
        $Lines = $Content -split '\r?\n'
    }
    foreach ($Line in $Lines) {
        $Entry = $Line.Trim()
        if (-not $Entry -or $Entry.StartsWith("#")) { continue }
        if ($Entry -cnotmatch $Pattern) { throw "Invalid release withdrawal policy" }
        if ($Entry -ceq $Tag) { throw "Release $Tag was withdrawn" }
    }
}

```

### GitHub CLI

For a manual install on macOS or Linux, use a fresh directory for the pinned release assets. For private repositories, authenticate `gh` first. Use the exact tag reported by `acm upgrade --check` or `acm upgrade --check --pre`. Replace `FIRST_SIGNED_VERSION` with the version of the first signed release or a later signed release. The example uses Linux amd64.

```sh
version=FIRST_SIGNED_VERSION
gh release download "v$version" -R github.com/dotaikit/acm \
  -p "acm_${version}_linux_amd64.tar.gz" -p checksums.txt -p checksums.txt.sshsig
```

Set the same version in this block and run it in the private directory containing the archive, manifest, signature, and trusted `allowed_signers` file. With retained files and no network, set `ACM_OFFLINE_POLICY` to a trusted copy of the withdrawal list and record when you obtained it from main. An older copy cannot reflect withdrawals announced since that date.

```sh
(
  set -eu
  version=FIRST_SIGNED_VERSION
  if [ "$version" = FIRST_SIGNED_VERSION ]; then
    printf 'Set version to a published signed release.\n' >&2
    exit 1
  fi
  platform=linux_amd64
  release="acm_${version}_${platform}"
  archive="$release.tar.gz"
  acm_dir=${ACM_INSTALL_DIR:-"$HOME/.local/bin"}
  acm_probe ssh-keygen -Y verify -f allowed_signers -I acm-release -n acm-release \
    -s checksums.txt.sshsig < checksums.txt
  awk -v tag="v$version" '
    /^# acm-version / { count++; if ($0 != "# acm-version " tag) invalid = 1 }
    END { exit(invalid || count != 1) }
  ' checksums.txt
  awk -v name="$archive" '$2 == name { print; count++ } END { exit(count != 1) }' \
    checksums.txt > checksums.one
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c checksums.one
  else
    shasum -a 256 -c checksums.one
  fi
  acm_check_withdrawal "$version"
  (umask 077; mkdir -p "$acm_dir")
  if [ ! -d "$acm_dir" ] || [ -L "$acm_dir" ] || [ ! -O "$acm_dir" ]; then
    printf 'Install directory must be owned by the current user and must be a real directory.\n' >&2
    exit 1
  fi
  mode=$(stat -c '%a' "$acm_dir" 2>/dev/null || stat -f '%Lp' "$acm_dir")
  case "$mode" in ""|*[!0-7]*) exit 1 ;; esac
  if [ "$((0$mode & 022))" -ne 0 ]; then
    printf 'Install directory grants write access to its group or others. Choose a private directory.\n' >&2
    exit 1
  fi
  lock_file="$acm_dir/.acm.upgrade.lock"
  recovery="$acm_dir/.acm.upgrade-recovery"
  if [ -e "$recovery" ] || [ -L "$recovery" ]; then
    printf 'Recovery is pending at %s. See Rollback.\n' "$recovery" >&2
    exit 1
  fi
  (umask 077; mkdir "$lock_file.d") || {
    printf 'Install lock is held at %s. See Rollback if the process was interrupted.\n' "$lock_file.d" >&2
    exit 1
  }
  stage=
  trap 'if [ -n "$stage" ]; then rm -rf "$stage"; fi; rm -f "$lock_file.d/pid"; rmdir "$lock_file.d"' EXIT
  trap 'exit 1' INT TERM
  sh -c 'printf "%s\n" "$PPID"' > "$lock_file.d/pid"
  if [ -e "$acm_dir/acm" ] || [ -L "$acm_dir/acm" ]; then
    acm_check_executable "$acm_dir/acm"
  fi
  stage=$(mktemp -d "$acm_dir/.acm-install.XXXXXXXX")
  tar -xOzf "$archive" "$release/acm" > "$stage/acm"
  chmod 0755 "$stage/acm"
  acm_check_withdrawal "$version"
  acm_take_legacy_lock "$stage/acm"
  if [ -e "$recovery" ] || [ -L "$recovery" ]; then
    printf 'Recovery is pending at %s. See Rollback.\n' "$recovery" >&2
    exit 1
  fi
  staged_version=$(acm_probe "$stage/acm" version)
  case "$staged_version" in
    "acm $version"|"acm $version "*) ;;
    *) printf 'Unexpected executable version: %s\n' "$staged_version" >&2; exit 1 ;;
  esac
  if [ -L "$acm_dir/acm" ] || [ -d "$acm_dir/acm" ] || [ -d "$acm_dir/acm.old" ]; then
    printf 'Invalid executable or rollback path.\n' >&2
    exit 1
  fi
  saved="$recovery/current"
  unreadable=no
  if [ -f "$acm_dir/acm" ]; then
    if current_version=$(acm_probe "$acm_dir/acm" version 2>/dev/null) && [ "${current_version#acm }" != "$current_version" ]; then
      live_version=${current_version#acm }
      live_version=${live_version%% *}
      release_version='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-pre\.[1-9][0-9]*)?'
      if ! printf '%s\n' "$live_version" | LC_ALL=C grep -Eq "^$release_version$"; then
        unreadable=yes
      elif [ "$live_version" = "$version" ]; then
        if cmp -s "$stage/acm" "$acm_dir/acm"; then printf '%s\n' "$current_version"; exit 0; fi
        saved="$recovery/repair"
      fi
    else
      unreadable=yes
    fi
    if [ "$unreadable" = yes ]; then saved="$recovery/repair"; fi
  fi
  acm_check_withdrawal "$version"
  if [ -f "$acm_dir/acm" ]; then
    (umask 077; mkdir "$recovery")
    ln "$acm_dir/acm" "$saved"
  fi
  mv -f "$stage/acm" "$acm_dir/acm"
  test "$(acm_probe "$acm_dir/acm" version)" = "$staged_version"
  if [ -f "$saved" ]; then
    if [ "$unreadable" = yes ]; then
      printf 'Replaced an unreadable executable. Its bytes are in %s. acm.old was preserved. See Rollback.\n' "$saved" >&2
    else
      if [ "$saved" = "$recovery/repair" ]; then rm "$saved"; else mv -f "$saved" "$acm_dir/acm.old"; fi
      rmdir "$recovery"
    fi
  fi
  printf '%s\n' "$staged_version"
)
```

Use the matching archive for your platform:

- `acm_<version>_darwin_amd64.tar.gz`
- `acm_<version>_darwin_arm64.tar.gz`
- `acm_<version>_linux_amd64.tar.gz`
- `acm_<version>_linux_arm64.tar.gz`
- `acm_<version>_windows_amd64.zip`
- `acm_<version>_windows_arm64.zip`

On Apple Silicon, use the darwin_arm64 archive, including from a Rosetta shell.

### Windows manual install

Close acm. In a private download directory, set `$Requested` to the pinned version and `$Arch` to `amd64` or `arm64`. Place the trusted `allowed_signers` file there. Set `$OfflinePolicy` to a trusted copy of the withdrawal list if you already have the matching ZIP, `checksums.txt`, and `checksums.txt.sshsig` and are working offline. Record when you obtained that list from main. Authenticate `gh` to GitHub.com first for an online download from a private repository.

Use a private NTFS install directory. Before running the block, create the destination if needed and inspect it and its parents with `Get-Acl -LiteralPath $Path | Format-List Owner,AccessToString` and `Get-Item -Force -LiteralPath $Path | Format-List Attributes`. Use a directory you own whose ACL grants write, modify, or full control only to your account, SYSTEM, and Administrators. Check inherited grants, including Everyone, Users, and Authenticated Users. The destination and the path leading to it must have no reparse points or parent ACLs that let another account replace the destination. The staging directory inherits the destination ACL.

```powershell
& {
    $ErrorActionPreference = "Stop"
    $Requested = "FIRST_SIGNED_VERSION"
    if ($Requested -ceq "FIRST_SIGNED_VERSION") { throw "Set Requested to a published signed release." }
    $Arch = "amd64"
    $Tag = "v$Requested"
    $Release = "acm_${Requested}_windows_$Arch"
    $Archive = "$Release.zip"
    $OfflinePolicy = ""
    if (-not $OfflinePolicy) {
        gh release download $Tag -R github.com/dotaikit/acm -p $Archive -p checksums.txt -p checksums.txt.sshsig
        if ($LASTEXITCODE -ne 0) { throw "Release download failed" }
    }
    Assert-AcmSignedAsset $Tag $Archive
    Assert-AcmNotWithdrawn $Tag $OfflinePolicy

    $Acmdir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
    [void][IO.Directory]::CreateDirectory($Acmdir)
    $Lock = [IO.File]::Open((Join-Path $Acmdir ".acm.exe.upgrade.lock"),
        [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    $Stage = Join-Path $Acmdir (".acm-install-" + [guid]::NewGuid())
    try {
        $Recovery = Join-Path $Acmdir ".acm.exe.upgrade-recovery"
        if (Test-Path -LiteralPath $Recovery) { throw "Install recovery is pending at $Recovery. See Rollback." }
        $Live = Join-Path $Acmdir "acm.exe"
        $Existing = Get-ChildItem -LiteralPath $Acmdir -Force -Filter acm.exe
        if ($Existing) { Assert-AcmPrivateExecutable $Live }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [void][IO.Directory]::CreateDirectory($Stage)
        $Candidate = Join-Path $Stage "acm.exe"
        $Zip = [IO.Compression.ZipFile]::OpenRead((Get-Item -LiteralPath $Archive).FullName)
        try {
            $Entries = @($Zip.Entries | Where-Object { $_.FullName -ceq "$Release/acm.exe" })
            if ($Entries.Count -ne 1 -or $Entries[0].Length -le 0 -or $Entries[0].Length -gt 64MB) {
                throw "Expected one acm.exe within the executable size limit"
            }
            [IO.Compression.ZipFileExtensions]::ExtractToFile($Entries[0], $Candidate)
        } finally {
            $Zip.Dispose()
        }
        $Expected = '^acm ' + [regex]::Escape($Requested) + '( |$)'
        Assert-AcmNotWithdrawn $Tag $OfflinePolicy
        $Reported = Invoke-AcmProbe $Candidate "version"
        if ("$Reported" -cnotmatch $Expected) { throw "Unexpected candidate version" }
        if ([IO.File]::Exists($Live)) {
            try {
                $Current = Invoke-AcmProbe $Live "version" 2>$null
                $Unreadable = "$Current" -cnotmatch '^acm (0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-pre\.[1-9][0-9]*)?( |$)'
            } catch {
                $Unreadable = $true
            }
            $SameVersion = -not $Unreadable -and "$Current" -cmatch $Expected
            $Repair = $Unreadable -or $SameVersion
            if ($SameVersion -and (Get-FileHash -LiteralPath $Live).Hash -eq (Get-FileHash -LiteralPath $Candidate).Hash) {
                $Reported
                return
            }
            $Saved = Join-Path $Stage "prior.exe"
            [IO.File]::Copy($Live, $Saved)
            Assert-AcmNotWithdrawn $Tag $OfflinePolicy
            [void][IO.Directory]::CreateDirectory($Recovery)
            $Previous = Join-Path $Recovery $(if ($Repair) { "repair.exe" } else { "current.exe" })
            [IO.File]::Move($Saved, $Previous)
            $NativeBackup = Join-Path $Recovery "replace.exe"
            try {
                [IO.File]::Replace($Candidate, $Live, $NativeBackup)
            } catch {
                if (-not [IO.File]::Exists($Live)) { [IO.File]::Copy($Previous, $Live) }
                throw "Replacement failed. Check the saved executable at $Previous."
            }
        } else {
            Assert-AcmNotWithdrawn $Tag $OfflinePolicy
            [IO.File]::Move($Candidate, $Live)
        }
        Assert-AcmPrivateExecutable $Live
        $Reported = Invoke-AcmProbe $Live "version"
        if ("$Reported" -cnotmatch $Expected) { throw "Live check failed. Inspect $Recovery." }
        if (Test-Path -LiteralPath $Recovery) {
            if (-not $Repair) {
                $Backup = Join-Path $Acmdir "acm.old"
                if ([IO.File]::Exists($Backup)) {
                    [IO.File]::Replace($Previous, $Backup, (Join-Path $Recovery "previous.old"))
                } else {
                    [IO.File]::Move($Previous, $Backup)
                }
            }
            if ($Unreadable) {
                Write-Warning "Replaced an unreadable executable. acm.old was preserved. See Rollback to clear $Recovery."
            } else {
                [IO.Directory]::Delete($Recovery, $true)
            }
        }
        $Reported
    } finally {
        try {
            if ([IO.Directory]::Exists($Stage)) { [IO.Directory]::Delete($Stage, $true) }
        } finally {
            $Lock.Dispose()
        }
    }
}
```

Add the install directory to PATH if necessary and verify `acm version`. To save the pre channel, run `acm upgrade channel pre`.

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

## Tab completion

After installing, the shell installers ask `Add tab completion to <rc file>? [y/N]`. Set `ACM_COMPLETION=yes` to opt in or `ACM_COMPLETION=no` to decline without a prompt. In PowerShell, set `$env:ACM_COMPLETION = 'yes'` or `'no'`. Without a terminal or a preset answer, the installer prints the line to add manually.

Add the line for your shell if you enable completion manually. Use the full path to the installed executable if acm is outside PATH.

| Shell | Startup file | Load line |
| --- | --- | --- |
| Bash | `~/.bashrc` | `source <(acm completion bash)` |
| Zsh | `~/.zshrc` | `source <(acm completion zsh)` |
| Fish | `~/.config/fish/config.fish` | `acm completion fish \| source` |
| PowerShell | `$PROFILE` (CurrentUserCurrentHost) | `acm completion powershell \| Out-String \| Invoke-Expression` |

Each new shell generates the script from the installed binary, so `acm upgrade` keeps the completion current.

## Uninstall

If you installed with Homebrew or Scoop, remove the binary with the same package manager.

```sh
brew uninstall acm
# If you installed a versioned rollback formula, remove that keg too.
brew uninstall local/acm-rollback/acm@0.1.0
```

```powershell
scoop uninstall acm
# If you used the side-by-side rollback, remove its separate app too.
scoop uninstall acm-rollback
```

After removing a package-managed installation, move only the acm data directory. Keep the backup private because the directory can contain credentials.

```sh
(umask 077; backup=$(mktemp -d "$HOME/acm-uninstall.XXXXXXXX") && mv "$HOME/.acm" "$backup/" && printf '%s\n' "$backup")
```

```powershell
$Backup = Join-Path $HOME ("acm-uninstall-" + [guid]::NewGuid())
[void][IO.Directory]::CreateDirectory($Backup)
Move-Item -LiteralPath (Join-Path $HOME ".acm") -Destination $Backup -ErrorAction Stop
$Backup
```

On macOS and Linux, paste the probe helper from Release verification and these two helpers into the shell you use for uninstall, rollback, or state restore. A fresh standalone uninstall without `flock` or `acm.old` takes the legacy lock through a private copy of the checked executable. Set `ACM_INSTALL_DIR` to the directory containing the manual installation if you used a custom path.

```sh
acm_with_install_lock() (
  set -eu
  acm_dir=${ACM_INSTALL_DIR:-"$HOME/.local/bin"}
  mkdir -p "$acm_dir"
  acm_install_path=$(cd -L -- "$acm_dir" && pwd -L)
  acm_dir=$(cd -P -- "$acm_dir" && pwd -P)
  lock_file="$acm_dir/.acm.upgrade.lock"
  recovery="$acm_dir/.acm.upgrade-recovery"
  (umask 077; mkdir "$lock_file.d") || {
    printf 'Install lock is held at %s. See Rollback if the process was interrupted.\n' "$lock_file.d" >&2
    exit 1
  }
  trap 'rm -f "$lock_file.d/pid" "$lock_file.d/acm"; rmdir "$lock_file.d"' EXIT
  trap 'exit 1' INT TERM
  sh -c 'printf "%s\n" "$PPID"' > "$lock_file.d/pid"
  if [ -e "$recovery" ] || [ -L "$recovery" ]; then
    printf 'Recovery is pending at %s. See Rollback.\n' "$recovery" >&2
    exit 1
  fi
  lock_candidate=${candidate:-"$acm_dir/acm.old"}
  if [ "$1" = uninstall_acm ] && ! command -v flock >/dev/null 2>&1 &&
     [ ! -e "$lock_candidate" ] && [ ! -L "$lock_candidate" ] &&
     { [ -e "$acm_dir/acm" ] || [ -L "$acm_dir/acm" ]; }; then
    acm_check_executable "$acm_dir/acm"
    lock_candidate="$lock_file.d/acm"
    cp -p "$acm_dir/acm" "$lock_candidate"
  fi
  acm_take_legacy_lock "$lock_candidate"
  "$@"
)

acm_check_state_layout() (
  acm_home=$(cd -P -- "$HOME" && pwd -P) || exit
  for entry in .acm .codex .claude .gemini .grok; do
    for path in "$acm_dir" "$acm_install_path"; do
      case "$path" in
        "$acm_home/$entry"|"$acm_home/$entry/"*|"$HOME/$entry"|"$HOME/$entry/"*)
          printf 'Install directory %s is inside state root %s. Select an install directory outside the state roots before moving state.\n' "$path" "$acm_home/$entry" >&2
          exit 1 ;;
      esac
    done
  done
)
```

For a manual install, move the binary and any rollback copy out of the install directory. The standalone uninstall also moves acm's data directory. That directory holds saved configs, backups, managed clients, and shims. Keep the moved directory private because it can contain credentials.

```sh
uninstall_acm() (
  set -eu
  acm_check_state_layout
  uninstall_backup=$(mktemp -d "$HOME/acm-uninstall.XXXXXXXX")
  printf 'Moving acm files to %s\n' "$uninstall_backup"
  for path in "$acm_dir/acm" "$acm_dir/acm.old" "$HOME/.acm"; do
    if [ -e "$path" ] || [ -L "$path" ]; then
      mv "$path" "$uninstall_backup/" || exit
    else
      printf 'Skipped absent path %s\n' "$path"
    fi
  done
)
acm_with_install_lock uninstall_acm
```

For a Windows manual install, close acm, set `$env:ACM_INSTALL_DIR` if you chose a custom path, and run this block in your private user profile. It takes the same exclusive lock as an install.

```powershell
$ErrorActionPreference = "Stop"
$Acmdir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$Lock = [IO.File]::Open((Join-Path $Acmdir ".acm.exe.upgrade.lock"),
    [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
try {
    if (Test-Path -LiteralPath (Join-Path $Acmdir ".acm.exe.upgrade-recovery")) {
        throw "Install recovery is pending. See Rollback."
    }
    $Backup = Join-Path $HOME ("acm-uninstall-" + [guid]::NewGuid())
    [void][IO.Directory]::CreateDirectory($Backup)
    foreach ($Path in @((Join-Path $Acmdir "acm.exe"), (Join-Path $Acmdir "acm.old"), (Join-Path $HOME ".acm"))) {
        if (Test-Path -LiteralPath $Path) { Move-Item -LiteralPath $Path -Destination $Backup }
    }
    $Backup
} finally {
    $Lock.Dispose()
}
```

### Remove installer-managed tab completion

Run the command for your shell. A startup file that originally lacked a final newline may gain one.

#### Bash

```sh
sh -c '[ -f "$1" ] || exit 0; t=$(mktemp) || exit; trap "rm -f \"\$t\"" 0; LC_ALL=C sed "/^# >>> acm completion >>>[[:space:]]*$/,/^# <<< acm completion <<<[[:space:]]*$/d" "$1" >"$t" && cat "$t" >"$1"' sh "$HOME/.bashrc"
```

#### Zsh

```sh
sh -c '[ -f "$1" ] || exit 0; t=$(mktemp) || exit; trap "rm -f \"\$t\"" 0; LC_ALL=C sed "/^# >>> acm completion >>>[[:space:]]*$/,/^# <<< acm completion <<<[[:space:]]*$/d" "$1" >"$t" && cat "$t" >"$1"' sh "$HOME/.zshrc"
```

#### Fish

```sh
sh -c '[ -f "$1" ] || exit 0; t=$(mktemp) || exit; trap "rm -f \"\$t\"" 0; LC_ALL=C sed "/^# >>> acm completion >>>[[:space:]]*$/,/^# <<< acm completion <<<[[:space:]]*$/d" "$1" >"$t" && cat "$t" >"$1"' sh "$HOME/.config/fish/config.fish"
```

#### PowerShell

Run this in the host where you enabled completion. It preserves UTF-8 and BOM-marked UTF-16 profiles.

```powershell
$p = $PROFILE.CurrentUserCurrentHost; if ([IO.File]::Exists($p)) {
    $r = [IO.StreamReader]::new($p, [Text.Encoding]::GetEncoding('iso-8859-1')); try { $text = $r.ReadToEnd(); $encoding = $r.CurrentEncoding } finally { $r.Dispose() }
    $clean = $text -creplace '(?ms)^# >>> acm completion >>>\r?\n.*?^# <<< acm completion <<<(?:\r?\n|\z)', ''
    if ($clean -cne $text) { [IO.File]::WriteAllText($p, $clean, $encoding) }
}
```

## Rollback

On macOS and Linux, `acm upgrade` leaves the previous executable as `acm.old` beside the new one. A binary-only rollback preserves the selected client packages, pins, saved configs, and live files. For a package reinstalled by pre.7, the block prepares a selector that older launchers can read before replacing the executable. Paste the Unix lock helpers from Uninstall into this shell first. Set `requested` to the version you intend to restore. If you also need to restore saved state, define the restore functions below and set `ACM_STATE_BACKUP` to the backup directory before running the rollback block. The block checks for pending recovery and verifies the rollback executable before moving any state. The install directory must be outside the state roots for a combined rollback.

```sh
requested=0.1.0
prepare_legacy_selector() (
  set -eu
  client_dir=$1
  selected=$2
  base=${selected%%~*}
  generation=${selected#*~}
  case "$base" in ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*|*..*|*.) exit 1 ;; esac
  case "$generation" in ""|*[!0-9]*) exit 1 ;; esac
  if command -v flock >/dev/null 2>&1; then
    exec 8>>"$client_dir/.install.lock"
    acm_probe --legacy-lock flock -n 8 || exit 1
  fi
  test -d "$client_dir/$selected" && test ! -L "$client_dir/$selected" &&
    test -f "$client_dir/$selected/${client_dir##*/}" && test -x "$client_dir/$selected/${client_dir##*/}" || exit 1
  work=$(mktemp -d "$client_dir/.acm-rollback.XXXXXXXX")
  trap 'rm -rf "$work"' EXIT
  trap 'exit 1' INT TERM
  compatible="$base._acm-$generation"
  while [ -e "$client_dir/$compatible" ] || [ -L "$client_dir/$compatible" ]; do compatible="${compatible}0"; done
  cp -RPp "$client_dir/$selected" "$work/package" || exit 1
  ln -s "$compatible" "$work/current" || exit 1
  mv "$work/package" "$client_dir/$compatible" || exit 1
  if ! mv -fT "$work/current" "$client_dir/current" 2>/dev/null; then
    mv -fh "$work/current" "$client_dir/current"
  fi
)
rollback_acm() (
  set -eu
  if [ -n "${ACM_STATE_BACKUP:-}" ]; then acm_check_state_layout; fi
  candidate=${candidate:-"$acm_dir/acm.old"}
  stage=$(mktemp -d "$acm_dir/.acm-rollback.XXXXXXXX")
  trap 'rm -rf "$stage"' EXIT
  trap 'exit 1' INT TERM
  acm_check_executable "$candidate"
  cp -p "$candidate" "$stage/acm"
  expected=$(acm_probe "$stage/acm" version)
  case "$expected" in
    "acm $requested"|"acm $requested "*) printf 'Rollback candidate: %s\n' "$expected" ;;
    *) printf 'Expected rollback candidate acm %s, got %s.\n' "$requested" "$expected" >&2; exit 1 ;;
  esac
  acm_check_withdrawal "$requested"
  rollback_backup=$(mktemp -d "$HOME/acm-rollback.XXXXXXXX")
  if [ -e "$acm_dir/acm" ] || [ -L "$acm_dir/acm" ]; then
    acm_check_executable "$acm_dir/acm"
    cp -p "$acm_dir/acm" "$rollback_backup/acm"
  fi
  printf 'Saved the replaced executable in %s\n' "$rollback_backup"
  if [ -n "${ACM_STATE_BACKUP:-}" ]; then
    restore_acm_state_locked "$ACM_STATE_BACKUP"
  else
    for client in codex claude gemini grok; do
      selected=$(readlink "$HOME/.acm/clients/$client/current" 2>/dev/null || :)
      case "$selected" in
        *~*)
          if acm_probe "$stage/acm" __prepare-rollback >/dev/null 2>&1; then
            :
          elif [ -f "$acm_dir/acm" ] && acm_probe "$acm_dir/acm" version >/dev/null 2>&1 &&
               acm_probe "$acm_dir/acm" __prepare-rollback; then
            :
          else
            case "$requested" in
              0.1.0-pre.[1-6])
                prepare_legacy_selector "$HOME/.acm/clients/$client" "$selected" || {
                  printf 'Could not prepare the legacy selector for %s. Keep the staged and saved packages and check the selected directory.\n' "$client" >&2
                  exit 1
                }
                continue ;;
              *)
                printf 'Warning: kept the existing client selectors. acm %s accepts the ~ selector.\n' "$requested" >&2 ;;
            esac
          fi
          break ;;
      esac
    done
  fi
  mv -f "$stage/acm" "$acm_dir/acm"
  reported=$(acm_probe "$acm_dir/acm" version)
  test "$reported" = "$expected" || { printf 'Unexpected live version. Check the saved executable and state.\n' >&2; exit 1; }
  printf '%s\n' "$reported"
)
(acm_check_withdrawal "$requested" && acm_with_install_lock rollback_acm)
```

If you saved a separate copy, set `candidate` to its path. For a manual Windows install, paste the PowerShell probe helper from Release verification, close acm, and set `$Requested` to the rollback version. Define the Windows restore functions below first if you also need to restore state. Set `$StateBackup` to its directory or leave it empty for a binary-only rollback.

```powershell
$ErrorActionPreference = "Stop"
$Acmdir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$Requested = "0.1.0"
$StateBackup = ""
$OfflinePolicy = ""
Assert-AcmNotWithdrawn "v$Requested" $OfflinePolicy
$Lock = [IO.File]::Open((Join-Path $Acmdir ".acm.exe.upgrade.lock"),
    [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
try {
    $Recovery = Join-Path $Acmdir ".acm.exe.upgrade-recovery"
    if (Test-Path -LiteralPath $Recovery) { throw "Install recovery is pending. Follow the recovery instructions below." }
    $Live = Join-Path $Acmdir "acm.exe"
    $Stage = Join-Path $Acmdir (".acm-rollback-" + [guid]::NewGuid())
    [void][IO.Directory]::CreateDirectory($Stage)
    $Candidate = Join-Path $Stage "acm.exe"
    $Previous = Join-Path $Stage "replaced.exe"
    $Rollback = Join-Path $Acmdir "acm.old"
    Assert-AcmPrivateExecutable $Rollback
    if (Get-ChildItem -LiteralPath $Acmdir -Force -Filter acm.exe) { Assert-AcmPrivateExecutable $Live }
    Copy-Item -LiteralPath $Rollback -Destination $Candidate
    $Expected = Invoke-AcmProbe $Candidate "version"
    $VersionPattern = '^acm ' + [regex]::Escape($Requested) + '( |$)'
    if ("$Expected" -cnotmatch $VersionPattern) { throw "Expected rollback candidate acm $Requested" }
    Assert-AcmNotWithdrawn "v$Requested" $OfflinePolicy
    if ([IO.File]::Exists($Live)) {
        $Saved = Join-Path $Stage "saved.exe"
        [IO.File]::Copy($Live, $Saved)
        Write-Host "Saved the replaced executable in $Saved"
    }
    if ($StateBackup) { Restore-AcmStateUnderLock $StateBackup $Acmdir }
    if ([IO.File]::Exists($Live)) {
        try {
            [IO.File]::Replace($Candidate, $Live, $Previous)
        } catch {
            if (-not [IO.File]::Exists($Live)) { [IO.File]::Move($Saved, $Live) }
            throw "Rollback replacement failed. The original executable was saved in $Stage"
        }
    } else {
        [IO.File]::Move($Candidate, $Live)
    }
    Assert-AcmPrivateExecutable $Live
    $Reported = Invoke-AcmProbe $Live "version"
    if ("$Reported" -cne "$Expected") {
        throw "The installed executable failed its version check. Check $Stage and the printed state directory for the saved copies."
    }
    $Reported
} finally {
    $Lock.Dispose()
}
```

If an install or upgrade was interrupted, wait for it to exit. Look beside the installed executable for `.acm.upgrade-recovery` or `.acm.exe.upgrade-recovery` on Windows. For a custom executable filename, use that filename in the directory name. Pass absolute paths to the helpers from Release verification. On macOS and Linux, run `acm_check_executable "$path"` before `acm_probe "$path" version` for the live file or a recovery copy. On Windows, run `Assert-AcmPrivateExecutable $Path` before `Invoke-AcmProbe $Path "version"`. Keep files that fail the permission check or time out for inspection.

- Before promotion, the live executable matches `current` byte for byte, the recovery directory is empty, or it contains only `previous` and `cmp -s previous acm.old` (using their full paths) confirms the existing rollback copy is still in place. Keep the live executable and the existing `acm.old`. Move the recovery directory aside before retrying.
- After promotion, `current` still holds the executable you were running and the live file contains the new version. Check the file's permissions, version, and withdrawal status. If its version is allowed, save any existing `acm.old` in a private location, then move `current` to `acm.old` beside the live executable. On Windows move `current.exe` to `acm.old`.
- After publishing the backup, `current` is absent and `acm.old` holds the executable you were running. If `previous` exists and differs from `acm.old`, it is the older backup. Compare bytes with `cmp -s` on Unix or `Get-FileHash` on Windows when two executables report the same version.
- A repair saves an unreadable or withdrawn build as `repair` on Unix or `repair.exe` on Windows and preserves `acm.old`. Verify the live build and move the recovery directory aside. If the live name is vacant, use a known-good rollback or a signed replacement. Check the withdrawal policy for the version you intend to restore. With no network, supply a trusted dated policy copy via `ACM_OFFLINE_POLICY` on Unix or `$OfflinePolicy` in the Windows rollback block.
- If Windows has no live `acm.exe`, check the recovery copy's ACL, version, and withdrawal status. Restore an allowed `current.exe` to the vacant live path through a private temporary file. Retain the recovery copy until the live executable has been checked.

To finish or to discard the pending recovery after checking the files, move the recovery directory out of the install directory. Keep it in a private location until you have verified the version you intend to run. On macOS or Linux, an interrupted process can also leave `.acm.upgrade.lock.d`. Check the PID in its `pid` file and confirm the installer or updater has exited before moving the lock directory aside. If there is no PID file, confirm no installation or update is running. The sibling `.acm.upgrade.lock` file can remain in place. For an interrupted pre-channel installer, use the same probe helper with the verified executable and the arguments `upgrade channel` to check the saved channel, or `upgrade channel pre` to save it.

For Homebrew, paste the Unix probe helper from Release verification and set `requested` to an older version in the tap history. The block stages the extracted formula and verifies it before switching the link.

```sh
(
  set -eu
  requested=0.1.0
  formula="local/acm-rollback/acm@$requested"
  brew tap | grep -Fxq local/acm-rollback || brew tap-new local/acm-rollback
  brew extract --force --version="$requested" dotaikit/tap/acm local/acm-rollback
  HOMEBREW_NO_INSTALL_CLEANUP=1 brew install --skip-link "$formula"
  candidate="$(brew --prefix "$formula")/bin/acm"
  expected=$(acm_probe "$candidate" version)
  case "$expected" in
    "acm $requested"|"acm $requested "*) ;;
    *) printf 'Expected acm %s from the staged keg, got %s.\n' "$requested" "$expected" >&2; exit 1 ;;
  esac
  brew unlink acm
  hash -r
  if brew link --force "$formula" && test "$(command -v acm)" -ef "$candidate" &&
      reported=$(acm_probe acm version) && test "$reported" = "$expected"; then
    printf '%s\n' "$reported"
  else
    brew unlink "$formula"
    brew link acm
    hash -r
    acm_probe acm version
    printf 'Rollback link or PATH check failed. Check command -v acm.\n' >&2
    exit 1
  fi
)
```

Homebrew stores the extracted formula under `Cellar/acm@0.1.0/`. To return, set `rollback_formula` to the linked versioned formula and `requested` to the expected unversioned release. `brew install --skip-link` installs or upgrades the unversioned formula while the rollback keg remains linked.

```sh
(
  set -eu
  rollback_formula=local/acm-rollback/acm@0.1.0
  requested=0.2.0
  brew update
  unset HOMEBREW_NO_INSTALL_UPGRADE
  HOMEBREW_NO_INSTALL_CLEANUP=1 brew install --skip-link dotaikit/tap/acm
  candidate="$(brew --prefix acm)/bin/acm"
  expected=$(acm_probe "$candidate" version)
  case "$expected" in
    "acm $requested"|"acm $requested "*) ;;
    *) printf 'Expected acm %s from the staged keg, got %s.\n' "$requested" "$expected" >&2; exit 1 ;;
  esac
  brew unlink "$rollback_formula"
  hash -r
  if brew link acm && test "$(command -v acm)" -ef "$candidate" &&
      reported=$(acm_probe acm version) && test "$reported" = "$expected"; then
    printf '%s\n' "$reported"
  else
    brew unlink acm
    brew link --force "$rollback_formula"
    hash -r
    acm_probe acm version
    printf 'Return link or PATH check failed. Check command -v acm.\n' >&2
    exit 1
  fi
)
```

For Scoop, paste the PowerShell probe helper from Release verification and reset to an older version that remains installed:

```powershell
$Requested = "0.1.0"
Assert-AcmNotWithdrawn "v$Requested"
scoop reset "acm@$Requested"
if ($LASTEXITCODE -ne 0) { throw "Scoop reset failed" }
$Reported = Invoke-AcmProbe (Get-Command acm -CommandType Application | Select-Object -First 1).Source "version"
$Expected = '^acm ' + [regex]::Escape($Requested) + '( |$)'
if ("$Reported" -cnotmatch $Expected) {
    throw "Expected acm $Requested. Check Get-Command acm -All, or use the side-by-side procedure if Scoop cleaned up that version."
}
$Reported
```

If that version was cleaned up, download its `scoop-acm.json`, `checksums.txt`, and `checksums.txt.sshsig` from the signed tag into a private directory. Place the trusted `allowed_signers` file there and paste the PowerShell helpers from Release verification. Install it as a separate app with its own shim, then select it for the current PowerShell session. Your usual Scoop app remains available in new sessions. To replace an existing `acm-rollback`, first use a fresh PowerShell session and verify that the standard `acm version` works, then run `scoop uninstall acm-rollback` and repeat this block with the new manifest. To return to the standard app, restore `$env:Path = $SavedPath` or open a fresh session, and verify `acm version`.

```powershell
$Requested = "0.1.0"
$ErrorActionPreference = "Stop"
Assert-AcmSignedAsset "v$Requested" "scoop-acm.json"
$Manifest = Get-Content -Raw -LiteralPath .\scoop-acm.json | ConvertFrom-Json
if ("$($Manifest.version)" -cne $Requested) { throw "Expected a manifest for acm $Requested" }
$Manifest.bin = @(,@("acm.exe", "acm-rollback"))
$Manifest | ConvertTo-Json -Depth 16 | Set-Content -Encoding ASCII .\acm-rollback.json
Assert-AcmNotWithdrawn "v$Requested"
scoop install .\acm-rollback.json
if ($LASTEXITCODE -ne 0) { throw "Scoop rollback install failed" }
$RollbackDir = (scoop prefix acm-rollback).Trim()
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath (Join-Path $RollbackDir "acm.exe"))) {
    throw "Could not locate the rollback executable"
}
$Reported = Invoke-AcmProbe (Join-Path $RollbackDir "acm.exe") "version"
$Expected = '^acm ' + [regex]::Escape($Requested) + '( |$)'
if ("$Reported" -notmatch $Expected) { throw "Unexpected rollback version" }
$SavedPath = $env:Path
$env:Path = "$RollbackDir;$SavedPath"
$Reported = Invoke-AcmProbe (Get-Command acm -CommandType Application | Select-Object -First 1).Source "version"
if ("$Reported" -cnotmatch $Expected) {
    $env:Path = $SavedPath
    throw "The shell resolved a different acm version. Check Get-Command acm -All."
}
$Reported
```

Homebrew and Scoop were checked with offline stand-ins. Native package-manager execution remains unverified.

Changing the binary leaves the state in `~/.acm` at its current format. An older binary may display different config status, fail to read newer state, or refresh shims to its own format.

### Back up and restore state

Before upgrading, record `acm version` alongside the backup so you can identify the matching executable. Exit acm and all four clients so the config files stay still during the backup. The state and client directories can contain credentials. Store the archive privately. On macOS or Linux:

```sh
(
  set -eu
  umask 077
  backup=$(mktemp -d "$HOME/acm-state.XXXXXXXX")
  set --
  for entry in .acm .codex .claude .gemini .grok; do
    if [ -e "$HOME/$entry" ]; then set -- "$@" "$entry"; fi
  done
  test "$#" -gt 0
  tar -cf "$backup/state.tar" -C "$HOME" "$@"
  cd "$backup"
  shasum -a 256 state.tar > state.sha256
  shasum -a 256 -c state.sha256
  printf 'Saved state in %s\n' "$backup"
)
```

To restore alongside a binary rollback, exit the clients and acm again. Paste the Unix lock helpers from Uninstall and the functions below into your shell. Set `ACM_STATE_BACKUP` to the directory containing `state.tar` and `state.sha256`. If you only need to restore state, run `restore_acm_state "/path/to/backup" 0.1.0` with the version that matches the backup. Both paths hold the install lock from version verification through the final state move. These blocks assume the state roots are real directories. If you use a symlink for one, back up and restore its target separately.

```sh
stage_acm_state() (
  set -eu
  cd "$1"
  if ! awk 'NR != 1 || length($1) != 64 || $1 ~ /[^0-9a-fA-F]/ ||
      $0 !~ /^[0-9a-fA-F]+ [ *]state\.tar$/ {exit 1}
      END {if (NR != 1) exit 1}' state.sha256; then
    printf 'Expected exactly one SHA-256 entry for state.tar.\n' >&2
    exit 1
  fi
  shasum -a 256 -c state.sha256
  stage=$2
  tar -tf state.tar > "$stage/members"
  awk -F / '
    $1 !~ /^\.(acm|codex|claude|gemini|grok)$/ || /(^|\/)\.\.(\/|$)/ {exit 1}
    END {if (NR == 0) exit 1}
  ' "$stage/members"
  mkdir "$stage/state"
  tar -xf state.tar -C "$stage/state"
  for entry in .acm .codex .claude .gemini .grok; do
    if grep -Eq "^[.]${entry#.}(/|$)" "$stage/members"; then
      test -d "$stage/state/$entry"
      test ! -L "$stage/state/$entry"
    fi
  done
)

restore_acm_state_locked() (
  set -eu
  acm_check_state_layout
  stage=$(mktemp -d "$HOME/acm-state-staging.XXXXXXXX")
  retain=no
  trap 'if [ "$retain" = no ]; then rm -rf "$stage"; fi' EXIT
  stage_acm_state "$1" "$stage"
  for entry in .acm .codex .claude .gemini .grok; do
    if [ -e "$HOME/$entry" ] || [ -L "$HOME/$entry" ]; then
      test -d "$HOME/$entry"
      test ! -L "$HOME/$entry"
    fi
  done
  current=$(mktemp -d "$HOME/acm-state-before-restore.XXXXXXXX")
  printf 'Moving current state to %s\n' "$current"
  printf 'Restoring staged state from %s\n' "$stage/state"
  move_failed() {
    printf 'Move failed for %s during %s.\n' "$entry" "$1" >&2
    printf 'Keep %s and %s. Use the completed moves above and the recovery steps below to continue or reverse the restore.\n' "$current" "$stage/state" >&2
    exit 1
  }
  retain=yes
  for entry in .acm .codex .claude .gemini .grok; do
    if [ -d "$HOME/$entry" ]; then
      mv "$HOME/$entry" "$current/" || move_failed 'saving live state'
      printf 'Saved %s in %s\n' "$entry" "$current"
    fi
    if [ -d "$stage/state/$entry" ]; then
      mv "$stage/state/$entry" "$HOME/" || move_failed 'restoring archive state'
      printf 'Restored %s from the archive\n' "$entry"
    fi
  done
)

restore_acm_state_current() (
  set -eu
  requested=$2
  acm_check_executable "$acm_dir/acm"
  reported=$(acm_probe "$acm_dir/acm" version)
  case "$reported" in
    "acm $requested"|"acm $requested "*) restore_acm_state_locked "$1" ;;
    *) printf 'Expected installed acm %s for this state backup.\n' "$requested" >&2; exit 1 ;;
  esac
)

restore_acm_state() {
  acm_with_install_lock restore_acm_state_current "$1" "$2"
}

verify_acm_state_restore() (
  set -eu
  check=$(mktemp -d "$HOME/acm-state-verify.XXXXXXXX")
  trap 'rm -rf "$check"' EXIT
  stage_acm_state "$1" "$check"
  compare_tree() {
    find "$1/$3" -exec sh -ec '
      from=$1; to=$2; shift 2
      for path do
        other=$to${path#"$from"}
        if [ -L "$path" ]; then
          [ -L "$other" ] && [ "$(readlink "$path")" = "$(readlink "$other")" ] || exit 1
        elif [ -d "$path" ]; then
          [ -d "$other" ] && [ ! -L "$other" ] || exit 1
        else
          [ -f "$path" ] && [ -f "$other" ] && [ ! -L "$other" ] && cmp -s "$path" "$other" || exit 1
        fi
      done
    ' sh "$1" "$2" {} +
  }
  for entry in .acm .codex .claude .gemini .grok; do
    if [ -d "$check/state/$entry" ]; then
      if ! compare_tree "$check/state" "$HOME" "$entry" || ! compare_tree "$HOME" "$check/state" "$entry"; then
        printf 'Restored %s differs from the archive. Keep the saved state and resolve it before rolling back the binary.\n' "$entry" >&2
        exit 1
      fi
    elif [ -e "$HOME/$entry" ] || [ -L "$HOME/$entry" ]; then
      printf 'Unexpected live state at %s. Keep the saved state and resolve it before rolling back the binary.\n' "$HOME/$entry" >&2
      exit 1
    fi
  done
)
```

Each `Saved` line identifies an original directory moved to the before-restore directory. Each `Restored` line identifies an archived directory now in your home directory. If a move fails, check the three locations printed by the block before trying it again.

- To continue, start with the failed entry. For each remaining entry, move the original from your home directory into the before-restore directory if it has yet to be saved. Move the corresponding staged directory into your home directory only with that home path vacant. The archive can omit entries.
- To reverse, move every `Restored` directory back into the staging directory first, keeping its original name. Then move every `Saved` directory from the before-restore directory back into your home directory. Resolve any occupied destination before moving a directory.

After continuing the state moves, use this block in the same shell with the `requested` version from the rollback block. State verification and the binary-only rollback share the install lock.

```sh
finish_acm_state_rollback() (
  set -eu
  verify_acm_state_restore "${ACM_STATE_BACKUP:?set the original state backup directory}"
  unset ACM_STATE_BACKUP
  rollback_acm
  path=$(command -v acm)
  acm_check_executable "$path"
  reported=$(acm_probe "$path" version)
  case "$reported" in
    "acm $requested"|"acm $requested "*) printf 'Verified on PATH: %s\n' "$reported" ;;
    *) printf 'Expected acm %s on PATH, got %s. Keep the before-restore state.\n' "$requested" "$reported" >&2; exit 1 ;;
  esac
)
acm_with_install_lock finish_acm_state_rollback
state_rollback_exit=$?
if [ "$state_rollback_exit" -eq 0 ]; then unset ACM_STATE_BACKUP; fi
test "$state_rollback_exit" -eq 0
```

Keep the before-restore directory until both checks pass.

On Windows, close acm and the clients and define the PowerShell probe helper from Release verification and the functions below. Use an NTFS volume. Set `$Backup` to a new directory and run `New-AcmPrivateStateDirectory $Backup` before copying the state directories you use (`.acm`, `.codex`, `.claude`, `.gemini`, and `.grok`) into it with `Copy-Item -Recurse -Force`. Then run `Protect-AcmState $Backup` and `Get-AcmStateManifest $Backup | Set-Content -LiteralPath (Join-Path $Backup "state.manifest") -Encoding UTF8`. Staging and restored state grant access to the current Windows user. For a rollback later, define the same functions in that PowerShell session and set `$StateBackup` in the Windows rollback block. For a state-only restore, run `Restore-AcmState $Backup "0.1.0"` with the version that matches the backup.

```powershell
function Set-AcmPrivateAcl($Path, [bool]$Directory) {
    $User = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Acl = if ($Directory) {
        [Security.AccessControl.DirectorySecurity]::new()
    } else {
        [Security.AccessControl.FileSecurity]::new()
    }
    $Acl.SetOwner($User)
    $Acl.SetAccessRuleProtection($true, $false)
    $Inheritance = if ($Directory) { "ContainerInherit, ObjectInherit" } else { "None" }
    $Acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
        $User, "FullControl", $Inheritance, "None", "Allow"))
    Set-Acl -LiteralPath $Path -AclObject $Acl -ErrorAction Stop
}

function Assert-AcmPrivateAcl($Path) {
    $Sid = [Security.Principal.SecurityIdentifier]
    $User = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Acl = Get-Acl -LiteralPath $Path -ErrorAction Stop
    $Rules = @($Acl.GetAccessRules($true, $true, $Sid))
    if (-not $Acl.AreAccessRulesProtected -or $Acl.GetOwner($Sid) -ne $User -or
        $Rules.Count -ne 1 -or $Rules[0].IdentityReference -ne $User -or
        $Rules[0].AccessControlType -ne "Allow" -or $Rules[0].FileSystemRights -ne "FullControl") {
        throw "Expected a private state ACL at $Path"
    }
}

function New-AcmPrivateStateDirectory($Path) {
    if (Test-Path -LiteralPath $Path) { throw "Expected a new private directory at $Path" }
    New-Item -ItemType Directory -Path $Path -ErrorAction Stop | Out-Null
    Set-AcmPrivateAcl $Path $true
    Assert-AcmPrivateAcl $Path
}

function Protect-AcmState($Root, [switch]$VerifyOnly) {
    foreach ($Name in ".acm", ".codex", ".claude", ".gemini", ".grok") {
        $Path = Join-Path $Root $Name
        if (-not (Test-Path -LiteralPath $Path)) { continue }
        $Items = @(Get-Item -Force -LiteralPath $Path) + @(Get-ChildItem -Force -Recurse -LiteralPath $Path)
        foreach ($Item in $Items) {
            if ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Back up the link target separately: $($Item.FullName)" }
            if (-not $VerifyOnly) { Set-AcmPrivateAcl $Item.FullName $Item.PSIsContainer }
            Assert-AcmPrivateAcl $Item.FullName
        }
    }
}

function Get-AcmStateManifest($Root) {
    $Names = ".acm", ".codex", ".claude", ".gemini", ".grok"
    $Root = [IO.Path]::GetFullPath($Root).TrimEnd('\')
    $Records = foreach ($Name in $Names) {
        $Path = Join-Path $Root $Name
        if (-not (Test-Path -LiteralPath $Path)) { continue }
        $Top = Get-Item -Force -LiteralPath $Path
        if (-not $Top.PSIsContainer -or ($Top.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Expected a real directory at $Path"
        }
        "directory $Name"
        foreach ($Item in (Get-ChildItem -Force -Recurse -LiteralPath $Path)) {
            $Relative = $Item.FullName.Substring($Root.Length + 1)
            if ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Back up the link target separately: $Relative" }
            if ($Item.PSIsContainer) {
                "directory $Relative"
            } else {
                $Hash = (Get-FileHash -LiteralPath $Item.FullName -Algorithm SHA256).Hash
                "$Hash $Relative"
            }
        }
    }
    $Records | Sort-Object -CaseSensitive
}

function Restore-AcmStateUnderLock($Backup, $InstallDir) {
    $ErrorActionPreference = "Stop"
    $Names = ".acm", ".codex", ".claude", ".gemini", ".grok"
    $InstallPath = [IO.Path]::GetFullPath($InstallDir).TrimEnd('\', '/')
    foreach ($Name in $Names) {
        $StateRoot = [IO.Path]::GetFullPath((Join-Path $HOME $Name))
        if ($InstallPath -ieq $StateRoot -or $InstallPath.StartsWith("$StateRoot\", [StringComparison]::OrdinalIgnoreCase)) {
            throw "Select an install directory outside the state roots before moving state."
        }
    }
    $ExpectedState = @(Get-Content -LiteralPath (Join-Path $Backup "state.manifest"))
    if ($ExpectedState.Count -eq 0) { throw "The backup manifest is empty" }
    $Staging = Join-Path $HOME ("acm-state-staging-" + [guid]::NewGuid())
    $Reversal = Join-Path $HOME ("acm-state-before-restore-" + [guid]::NewGuid())
    New-AcmPrivateStateDirectory $Staging
    Write-Host "Staging the saved state in $Staging"
    foreach ($Name in $Names) {
        $Source = Join-Path $Backup $Name
        if (Test-Path -LiteralPath $Source) {
            Copy-Item -LiteralPath $Source -Destination (Join-Path $Staging $Name) -Recurse -Force
        }
        $Live = Join-Path $HOME $Name
        if (Test-Path -LiteralPath $Live) {
            $Item = Get-Item -Force -LiteralPath $Live
            if (-not $Item.PSIsContainer -or ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
                throw "Expected a real directory at $Live"
            }
        }
    }
    $ActualState = @(Get-AcmStateManifest $Staging)
    if ($ActualState.Count -eq 0 -or (Compare-Object $ExpectedState $ActualState -CaseSensitive)) {
        throw "The staged state differs from the backup manifest"
    }
    Protect-AcmState $Staging
    New-AcmPrivateStateDirectory $Reversal
    Write-Host "Saving current state in $Reversal"
    foreach ($Name in $Names) {
        $Live = Join-Path $HOME $Name
        $Staged = Join-Path $Staging $Name
        try {
            if ([IO.Directory]::Exists($Live)) {
                [IO.Directory]::Move($Live, (Join-Path $Reversal $Name))
                Write-Host "Saved $Name in $Reversal"
            }
            if ([IO.Directory]::Exists($Staged)) {
                [IO.Directory]::Move($Staged, $Live)
                Write-Host "Restored $Name from $Staging"
            }
        } catch {
            throw "Move failed for $Name. Keep $Reversal and $Staging and follow the recovery steps below."
        }
    }
    Protect-AcmState $HOME -VerifyOnly
    $LiveState = @(Get-AcmStateManifest $HOME)
    if ($LiveState.Count -eq 0 -or (Compare-Object $ExpectedState $LiveState -CaseSensitive)) {
        throw "Live state differs from the verified manifest. Keep $Reversal and $Staging."
    }
    Write-Host "Verified live state. Keep $Reversal and $Staging until acm version and the restored state have been checked."
}

function Restore-AcmState($Backup, [string]$Requested) {
    $ErrorActionPreference = "Stop"
    if (-not $Requested) { throw "Specify the acm version that matches this backup" }
    $Acmdir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
    $Lock = [IO.File]::Open((Join-Path $Acmdir ".acm.exe.upgrade.lock"),
        [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    try {
        $Recovery = Join-Path $Acmdir ".acm.exe.upgrade-recovery"
        if (Test-Path -LiteralPath $Recovery) { throw "Install recovery is pending at $Recovery. See Rollback." }
        $Live = Join-Path $Acmdir "acm.exe"
        Assert-AcmPrivateExecutable $Live
        $Reported = Invoke-AcmProbe $Live "version"
        $Expected = '^acm ' + [regex]::Escape($Requested) + '( |$)'
        if ("$Reported" -cnotmatch $Expected) { throw "Expected installed acm $Requested for this backup" }
        Restore-AcmStateUnderLock $Backup $Acmdir
    } finally {
        $Lock.Dispose()
    }
}
```

If a move fails, use the printed `Saved` and `Restored` lines and inspect the home, staging, and before-restore directories.

- To continue, move any unsaved live directory for the failed entry into the before-restore directory. Move the staged entry into the vacant home path if the backup contains it. Repeat for the remaining entries. Run `Protect-AcmState $HOME -VerifyOnly` and compare `Get-AcmStateManifest $HOME` with the saved manifest. Resume the binary rollback with `$StateBackup` empty after both checks pass.
- To reverse, move each restored directory into its vacant staging path, then move each saved directory from the before-restore directory into its vacant home path. Keep both saved locations until you have checked the state and the intended executable.

## Configs

`acm config create` and `acm config import` save configs under `~/.acm/configs/<client>/<name>/`. First install the managed client with npm on PATH. `acm config use` applies a saved config to the directory the client reads. Each `config status` below shows which config is current. After a successful switch, close and relaunch the client if it was already running so it reads the newly selected config.

### Set up an empty home

Replace `gpt-test` with your model name. For the relay example, enter your endpoint when prompted to keep it out of shell history and command arguments. Answer the prompts for any fields you did not supply. Enter the API key at the hidden prompt.

```sh
acm client install codex
acm config create codex work --model gpt-test
acm config show codex work
acm config edit codex work --description "Work account"
acm config use codex work
acm config status codex
acm config create codex relay --endpoint-stdin --model gpt-test
acm config use codex relay
acm config status codex
acm config use codex work
acm config status codex
acm client run codex
```

To launch by typing `codex` in a POSIX shell, check that `command -v codex` prints `$HOME/.acm/bin/codex`. If it prints a different path, run `acm client shell` and add its PATH line before trying again.

### Keep an existing client's settings

Import the live Codex files as `work`, then create and try a second config. To import a different directory, add `--from <dir>`.

```sh
acm client install codex
acm config import codex work
acm config show codex work
acm config edit codex work --description "Imported account"
acm config use codex work
acm config status codex
acm config create codex relay --endpoint https://relay.example/v1 --model gpt-test
acm config use codex relay
acm config status codex
acm config use codex work
acm config status codex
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
  acm client list [client] [--json]              List installed clients.
  acm client remove <client> <version>          Remove an inactive package directory.
  acm client install <client> [--version <version>] [--reinstall]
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
  acm config create <client> [name] [--description <text>] [--endpoint <url> | --endpoint-stdin | --endpoint-file <path>] [--model <name>] [--api-key-stdin]
      Create a config from an API key.
  acm config import <client> <name> [--description <text>] [--from <dir>]
      Import a config from the live files or a directory.
  acm config edit <client> <name> [--description <text>] [--endpoint <url> | --endpoint-stdin | --endpoint-file <path>] [--model <name>] [--api-key-stdin] [--keep-live | --take-config]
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
  acm schema source <client> --url <url> | --url-file <path> | --url-stdin | --command <command>
      Set where a schema is fetched from.
  acm schema import <client> --file <path> [--version <version>]
      Import a schema from a file.

Clients:
  codex, claude, gemini, grok

Run 'acm schema <verb> -h' for details.
```

`acm config field -h` lists `acm config field list <client> [--json]`, `acm config field add <client> <file> <key>`, and `acm config field remove <client> <file> <key>`. `acm upgrade -h` lists `acm upgrade [--check] [--pre] [--timing] [-y|--yes] [--json]` and `acm upgrade channel [pre|stable]`.

The commands of earlier versions (`acm list`, `acm switch ...`, `apply`, `restore`, `mv`, `rm`, `add`, `client env`) exit 2 with one `acm: error:` line that names the new form. Commands named `acm __<name>` are internal: shims and acm itself call them, and they are not a stable interface.

### Status

`acm config status [client] [--json]` tries to finish pending switches, renames, and removals before reporting the current state. If publication failed, fix the problem named in the diagnostic and rerun `acm config status <client>`. If an interrupted removal reports a conflicting live file, run `acm config discard <client>` to back it up and finish the removal. If replay reports an unsafe Gemini `.env` projection, move the journal named in the diagnostic aside to keep the live files.

`acm config status` lists one row per client. Name a client to see its result on a single label and value row.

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
| `saved config <name> is missing` | The applied record still names that config. Restore the saved directory or switch with `acm config use <client> <name>`. Naming that client exits 1. |
| `error: <text>` | The state could not be read; the text says why and what to run. |

```text
$ acm config status
Client  Current config
codex   work (edited)
claude  unknown
gemini  not imported
grok    not installed
```

`acm config list` groups saved configs under each client. The `->` marker identifies the current config, and the heading shows any `edited` or `base edited` marks. When there is no current-config row, the heading shows the client's state. Descriptions appear beside the names when present. On a terminal, acm colors the heading, highlights the current config, and dims the other names and the descriptions.

```text
$ acm config list
codex  (edited)
     relay  Relay account
  -> work   Work account

claude  unknown
     work

gemini  not imported

grok  not installed
```

See [CLI output and exit status](docs/cli.md) for output formats, JSON fields, and confirmation rules.

`acm config remove` never deletes a config: the directory moves to `~/.acm/backups/configs/<client>/<name>/<UTC timestamp>-removed/` and the path is printed. Removing a config that is not current does not ask.

For an endpoint containing credentials, use `--endpoint-file <path>` or `--endpoint-stdin` on `config create` or `config edit` to keep it out of the command arguments. When using both `--endpoint-stdin` and `--api-key-stdin`, give the endpoint first and the API key on the next line.

On macOS and Linux, `acm client` installs Codex, Claude, Gemini, and Grok under `~/.acm/clients` and writes shims in `~/.acm/bin`. Managed client installation, update, and launch shims on Windows are pending. `acm client shell` prints a PATH line. `acm client list` starts no shell and uses no network. `acm doctor` checks shell aliases with one `$SHELL -ic alias` call (bash or zsh, 3-second limit). Each shim and `~/.acm/libexec/npm` start with `# generated by acm <version>; protocol <n>`. A shim runs `acm client run <client>` whenever `acm` is on PATH. Otherwise it runs the validated managed launcher directly. `acm client update --check` is read-only. Other `acm client` commands can refresh generated launchers, and `acm upgrade` refreshes them after replacing the binary. Pins require exact versions such as `1.2.3` or `1.2.3-rc.1`. To repair a saved selector, use `acm client unpin <client>` or pin an exact version. `acm config use` replaces config fields and leaves dotai's framework fields in place.

A bare `acm client install <client>` uses its saved pin or looks up the latest version on the public npm registry. Unpinned updates use that same public lookup. Package downloads through npm respect its configured registry. Use a pin or `--version` when the package must come from a registry with a different set of versions. acm checks the selected package's Node.js requirement before activation. Use `acm client list` to check what is installed locally.

`acm schema update` fetches schemas. HTTP schema downloads and command sources have a 15-second deadline and a 16 MiB output limit. A failed fetch leaves the cached schema and `source.json` unchanged. acm announces when it runs a command source. In text and JSON, acm displays endpoint schemes, hosts, ports, and the fixed API path segments `v1`, `v1beta`, `v2`, `api`, `openai`, `anthropic`, `gemini`, `chat`, `completions`, `messages`, `models`, and `responses`. It replaces other path segments and parameters with `[redacted]` and marks omitted user information, queries, and fragments with `?[redacted]`. Loopback HTTP schema sources can use these API segments and a plain filename at the end of the path. Other schema URLs require HTTPS.

Use HTTPS for remote schema URLs. Loopback HTTP is allowed for local fixtures without user information, a query, or a fragment. Use `acm schema source <client> --url-file <path>` or pipe the URL into `acm schema source <client> --url-stdin` to keep the URL out of process arguments. acm strips the Referer header on redirects and refuses redirects from HTTPS to HTTP.

`acm config use` overlays a saved Codex, Claude, Gemini, or Grok config on the directory the bare command reads. That directory is the base: a saved config covers only the config fields it sets, and every other field keeps its live value. The applied config, the base values it covers, and the values last written are recorded in `~/.acm/applied/<client>/stack.json`. Canonical copies live in `~/.acm/configs/<client>/<name>/`. Gemini configs are `~/.gemini/settings.json` auth selection, `~/.gemini/.env` API keys, and `~/.gemini/oauth_creds.json`. Grok configs are `~/.grok/config.toml` (plus `~/.grok/auth.json` when a login wrote one; `acm config create grok` writes only `config.toml`), where every key is tracked: each key a saved config sets follows the config, including permissions, hooks, and MCP, and a key the config does not set keeps its base value. It is an overlay, like the other clients, not a whole-file replacement. Codex configs are `~/.codex/auth.json` plus these keys of `~/.codex/config.toml`: `model`, every `model_*` key (including the `[model_providers.<id>]` tables, `model_reasoning_effort`, and `model_verbosity`), `review_model`, `preferred_auth_method`, `forced_login_method`, `forced_chatgpt_workspace_id`, `chatgpt_base_url`, `disable_response_storage`, and `openai_base_url`. A Codex config that does not set `openai_base_url` clears that key when it is applied, so a ChatGPT login does not keep a relay endpoint; the value it replaced is the covered base and comes back if that config is removed. Everything else in the Codex file, including `mcp_servers`, `features`, `profiles`, `hooks`, `approval_policy`, `sandbox_*`, `projects`, `tui`, `notice`, and `sqlite_home`, stays on the live file: it is not saved into a config and a switch does not overwrite it. Discarding unsaved edits, or `acm config discard`, does write those keys back to the last applied text, so an edit such as `mcp_servers` is reverted. Old `[profiles.*]` blocks in a saved Codex config are ignored and do not block the switch. A Codex config saved by an older version that holds those tables is read the same way; the extra tables are ignored. On Codex and Claude, permissions, hooks, MCP, sandbox, and UI settings stay on the live files. On Grok they live in `config.toml`, where each key a config sets follows that config. `acm config import` saves the current live config, or a directory given with `--from`; for Codex only the config keys of `config.toml` are saved. `acm config create` prompts for the name when none is given, then the description, endpoint, and model, then the API key, and writes a new config without reading or changing the live files. Without a terminal, the name is required and the API key needs `--api-key-stdin`. Create, import, and `config use` require the client to already be installed with `acm client install`. A missing client is reported as `not installed` and is not installed or configured by those commands. A flag already given is not asked again. Codex writes a custom endpoint as a `[model_providers.<name>]` table, selects it with `model_provider`, and sets the top-level `disable_response_storage = true`. Claude writes the model to `model` and `ANTHROPIC_MODEL`; a custom endpoint also sets the Opus, Sonnet, and Haiku model aliases. Gemini stores the model in `model.name` and `GEMINI_MODEL`, and the endpoint in `GOOGLE_GEMINI_BASE_URL`. Grok writes the endpoint on the model and in `[endpoints]`. On a terminal the API key is asked with echo off; from a pipe it is read only with `--api-key-stdin`. `acm config import` still saves the current live config. `acm config show` prints the config summary and does not print keys or tokens. `acm config edit` changes the saved config. When that config is current, the same config fields are written to the live config. `acm config remove` moves a saved config to `~/.acm/backups/configs/<client>/<name>/<UTC timestamp>-removed/`; it is never deleted. Removing the current config writes the covered base values back and clears the applied record; it asks first (or takes `--yes`) and is refused while the directory has unsaved edits. After an upgrade from a version that had no `stack.json`, deleting that current config leaves the live config files in place and the client shows as base modified, instead of deleting them. `acm config rename <client> <old> <new>` renames a saved config and prints `renamed <client>/<old> to <new>`. The description in `meta.json` stays. The success line is not stored: switch builds it at run time from the new name and the description, for example `→ Switched to desk (kept note)`, or `→ Switched to desk` without a description, followed by `Restart <client> if it is running.`; an existing `success` field is ignored. Switching to the config that is already current prints `Already on <name>.` acm reads the live files to check for changes and repairs credential file permissions to mode 0600 when needed. When that config is the current one, `stack.json`, the name record, and Codex `~/.codex/.mode` take the new name. `acm config list`, `acm config status <client>`, and `acm config diff` then differ only by the name, and unsaved edits stay. `acm config rename` renames a saved config. It is refused, and nothing is changed, when the new name already exists, either name is illegal (empty, starting with `-` or `.`, or containing `..`), the old name does not exist, or the client is not installed. A config may use a former verb, such as `status` or `field`, as its name. The client lock is taken first and an earlier journal is finished before the rename is journaled. If the command stops after the directory is renamed and before the applied record is written, the next command for that client finishes the rename or puts it back, so the directory and the record are not left on different names.

Edits made in the client directory stay there. `acm config diff` lists them in two parts: fields of the current config and fields of the base. Secrets are shown only as changed. `acm config save` saves the chosen parts: config fields into the saved config, base fields as the new base. A config field added in the directory that the current config does not set counts as base. `acm config discard` puts the directory back to the values last written, and refuses when no applied record exists. When acm appends a new table at the end of a TOML file, it puts one blank line before the header. When removing keys empties a TOML table, its header goes too, together with the one blank line above it, comment lines inside it, and a comment block attached directly above the header that a blank line separates from the previous section, so a client never reads an empty table such as `[model_providers.<name>]`. Comments that continue the previous section, and a comment block separated from the header by a blank line, such as notes at the end of the file, stay; switching to a config and back gives the same bytes. TOML files are edited in place, line by line, and are never rewritten whole; a TOML parser is used only to check. acm does not convert between TOML shapes. If a key is written in the live file in one shape and the switch needs another, for example the live file has `model_providers = { mine = {...} }` (an inline table) or `model_providers.mine.name = ...` (dotted keys) while the config writes a `[model_providers.relay]` table, or the live file has a `[model_providers.corp]` table while the config writes `model_providers = {...}`, the whole command is refused and no file is written. The message names the file, the key, its shape in the live file, and what to change, such as rewriting `model_providers = { mine = {...} }` as a `[model_providers.mine]` table. A whole key that the same switch deletes, such as Grok `endpoints` going from an inline table to `[endpoints]`, is not a conflict. This check runs for `acm config use`, `acm config save`, `acm config discard`, `acm config edit`, and `acm config remove`. Before any TOML file is written, acm also parses the text before and after: every key other than those being written or deleted must keep the same value at the same full path, each written key must hold the new value, and the result must parse. If not, nothing is written and the keys that would change are named. A live file that cannot be parsed is edited as before, but the result still has to parse. Credential files and newly created files in the client directory are written with mode 0600. Other existing files keep their permissions. Switching to another config with unsaved edits asks whether to save them or discard them. Discard copies the files it changes to `~/.acm/backups/switch/<client>/` first. `acm config list` marks a client whose current config or base has unsaved edits. If one client cannot be locked, its journal is unreadable, or its files cannot be read, that client's line shows the problem and where to look; the other clients are still printed, and the exit code is 0. Fields are compared by key, so other keys and order in `config.toml`, JSON, and `.env` files are kept, as are comments in `config.toml` and `.env`. JSON files must be strict JSON: a comment, a trailing comma, or a BOM makes acm refuse to touch the file, and the message names it. In JSON a changed key is replaced where it is, a new key is added at the end of its object, and untouched values keep their exact text. Auth files (`auth.json`, `oauth_creds.json`) are tracked whole. When the client refreshes one for the same config, the new file is saved into the current config and is not an unsaved edit; a file for another config is. The saved file is copied to `~/.acm/backups/configs/<client>/<name>/` before it is replaced. For a Codex ChatGPT login, the same config means the same workspace and the same user in the id_token (`chatgpt_user_id`, else `sub`, else `email`); two members of one team workspace are different configs. A Codex API key login is the same config when the key is the same. A save that would drop keys kept only in the saved config is named before you confirm. `acm config field` adds or removes a custom tracked field for one client. Only leaf fields can be added, such as `env.HTTPS_PROXY` or `statusLine.command`; a key that names an object or a TOML table in the live file or in a saved config (such as `statusLine` or `mcp_servers.work`) is refused with a leaf to use instead. It also refuses files the client does not use, framework fields that never follow a config (such as Claude `permissions.allow`), fields that overlap tracked ones (such as `env` for Claude), fields that would hide unsaved edits, and a field the current config's saved file already sets (for example a config imported from a whole `settings.json`); switch to another config first. A leaf that is not in the live file or any saved config is still added, with a note that it is not there yet and will not match if an object later appears under that key. Removing a field the current config sets first writes the covered base value back.

Each switch is journaled. If one stops halfway, the next command that reads or writes that client finishes it first: `acm config use`, `acm config list`, `acm config create`, `acm config import`, `acm config diff`, `acm config save`, `acm config discard`, `acm config edit`, `acm config field`, `acm config rename`, and `acm config remove`. A removal that stopped after staging `.remove-<name>` is finished without renaming a newer config of the same name onto that directory. If the staged directory is already gone and the same name is a different config, the journal is dropped and that config is left in place. Files are judged one by one: as long as each file still holds either its content from before the switch or the content the switch writes, the files not yet written are written and the switch is finished. Only when some file holds neither, because it changed after the switch stopped, do they refuse and name one way out: `acm config discard <client>`, which backs up the directory and puts it back to its state before that switch. If the current config's directory was deleted by hand, switching away still checks for unsaved edits, and `acm config discard` still works. If the journal itself (`~/.acm/applied/<client>/journal.json`) cannot be read, every command for that client refuses, and `acm config list` shows the problem on that client's line. The message names the way out: check the client directory (when a switch or discard backed up the live files, they are under `~/.acm/backups/switch/<client>/`; `acm config backups <client>` lists them), move the journal aside with `mv journal.json journal.json.broken`, then run `acm config discard <client>` to put the directory back to the last recorded state. Commands that write `~/.grok` (`acm config use`, edit of the current config, `acm config save`, `acm config discard`, remove of the current config, `acm config field remove`) refuse while Grok holds `auth.json.lock`.

Every command that writes a client's directory or record takes an exclusive lock on `~/.acm/applied/<client>/lock` first, so two terminals or a script and an interactive session never interleave their writes. A writer that finds the lock held waits up to 10 seconds, then stops with an error before changing anything. Read commands (`acm config list`, `status`, `show`, and `diff`) do not wait: a client whose lock is held is shown as `busy`, and a read command that named that client exits 1. The lock is released when the process ends, even if it is killed. A prompt does not hold the lock while it waits for an answer; the command checks the directory again when it continues. The applied record (`stack.json`, `name`), saved configs, backups, and shims are written to a temporary file, synced, and renamed into place, so a command killed mid-write leaves the old content whole. The temporary file is removed if the write fails, and its mode is no wider than the file it replaces. The next command that enters a client removes leftover `.acm-*` files in that client's directory and in `~/.acm/applied/<client>/`.

After upgrading from a version that recorded only `~/.acm/active.json` (v0.1.0-pre.6 and earlier), the first command that reads a client builds its record from the config `active.json` names. acm only reads `active.json` to build a missing record and never writes it. Once a client has a record, acm writes the marker `~/.acm/applied/<client>/active-retired` and ignores that client's `active.json` entry from then on, so removing the current config later does not bring a stale entry back. A config field that config sets, and a whole tracked file such as `auth.json` or `oauth_creds.json`, is recorded as before when the live value matches the saved config: the field covers nothing, so switching to another config removes it instead of keeping it as base. When the live value differs — the live file has a field the saved config does not, or the saved config has one the live file does not — that difference is an unsaved edit of the current config. `acm config diff` lists it under the current config's changes, and a secret is shown only as changed. Switching away asks whether to save or discard those edits; if the question cannot be asked because there is no terminal, the live files stay as they are and the command exits 2, naming `--save` and `--discard`. `acm config save` writes the edits into the saved config. A credential file refreshed for the same config follows the existing identity rules and is not an unsaved edit. When the live files already match the saved config, the record is the same as before this fix: the diff is empty, and switching away and back leaves the config field values the same. A removed Gemini .env assignment returns to its original position with its original line ending when switching back. acm refuses a quoted value that spans lines or a duplicate tracked assignment and identifies the file and line to fix. Deleting that current config does not remove the live config files; the client is shown as base modified so the leftover config is visible. If the config `active.json` names no longer exists, acm cannot tell which fields belong to it and refuses without changing anything; `acm config list` shows the client as such. Put the config back, or remove the client's entry from `active.json` to keep the live files as base.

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

GitHub Actions builds release artifacts for `v*` tags pushed to `dotaikit/acm`.

Finish other build, test, and disk-heavy work before running the release gate. Set `tag` to the version you intend to publish. The block measures an image built from the exact commit it tags. Record the commit, host load, and result. If a target misses, record the miss and its cause, then repeat the gate after addressing the cause. The tag workflow repeats the performance run from its checkout. It writes `performance-gate.txt` with the checked-out commit and `result=fail`, then changes the result to `pass` only if the full harness exits successfully. The publication script resolves the tag to its commit and requires a matching passing record for formal publication. The formal release includes the passing record as an asset covered by the signed manifest. Preview publication can proceed even when its performance run fails.

The source-built performance run substitutes a fixture public key for its loopback release server. In `--binary` mode the executable keeps its embedded trust root, so the harness measures refusal of a missing signature and skips the archive-body stall probe. Run `--binary` with trusted candidates only.

```sh
(
  set -eu
  tag=v0.1.0
  release_commit=$(git rev-parse --verify 'HEAD^{commit}')
  git fetch origin --prune
  sh deploy/check-release-ref.sh "$tag" "$release_commit"
  gate_dir=$(mktemp -d)
  trap 'rm -rf "$gate_dir"' EXIT
  git archive --format=tar --output="$gate_dir/context.tar" "$release_commit"
  docker build --network=none --iidfile "$gate_dir/image-id" -f Dockerfile.test - < "$gate_dir/context.tar"
  release_image=$(cat "$gate_dir/image-id")
  printf 'Measuring %s\n' "$release_commit"
  docker run --rm --network=none --entrypoint go "$release_image" run ./internal/performance
  git tag "$tag" "$release_commit"
  git push origin "$tag"
)
```

For a pre-release, set `tag` to a tag such as `v0.1.0-pre.3`. The tagged commit must be in the history of `dev` or `main`. The pre channel can select pre-releases. Stable installs and package managers receive formal releases.

Run the pre-tag check from a current checkout even when selecting an older candidate commit. GitHub runs tag-push workflows from the tagged revision. The preflight refuses older formal candidates that lack the gated workflow. Enforcing that restriction on arbitrary tag pushes requires a repository-side control outside the release scripts.

The release workflow runs the Go suite and the offline installer, README, and publication walkthroughs. To replay the walkthroughs with the pinned Docker base image already cached, run:

```sh
(
  set -eu
  docker build --pull=false --network=none -f Dockerfile.test -t acm-switch-test .
  docker run --rm --pull=never --network=none \
    --add-host api.github.com:127.0.0.1 \
    --add-host github.com:127.0.0.1 \
    --add-host raw.githubusercontent.com:127.0.0.1 \
    acm-switch-test bash deploy/testdata/operations/run.sh
)
```

The workflow builds Linux/macOS/Windows artifacts for amd64 and arm64 and generates the following release files.

- `checksums.txt`, `checksums.txt.sig`, and `checksums.txt.sshsig`
- `install.sh`
- `install.ps1`
- `acm.rb`
- `scoop-acm.json`
- `performance-gate.txt` for formal releases

It uploads the full set to a draft and downloads it again to compare the inventory and bytes before publishing. A rerun replaces incomplete draft assets whose upload state or size differs from the build. If an uploaded asset has the expected size but different bytes, inspect the draft before retrying. If the release job times out or stops, rerun the same tag workflow.

After publication, the release workflow tests the published tag on Windows and macOS. Open both native job summaries to review the results. For a formal tag, both jobs must pass before the workflow can mark it Latest or update Homebrew or Scoop. The Latest job verifies the published signed assets and the performance gate for the tag's commit. If either native job fails, the workflow fails and the existing Latest and package feeds stay in place. A pre-release is available on the pre channel during the drills. If a pre-release drill fails, follow **Withdraw a release** below, fix the issue, and ship the next pre-release tag.

Before the first signed tag, set up signing authority.

In **Settings → Environments**, create `release` and store `ACM_SIGNING_KEY` in it. Generate the Ed25519 key in a private directory outside the repository. If you previously added `ACM_SIGNING_KEY` as a repository secret, remove that copy.

```sh
key_dir=$(mktemp -d)
go run ./deploy/release-sign keygen -private "$key_dir/acm.key" -public "$key_dir/acm.pub"
gh secret set ACM_SIGNING_KEY --env release < "$key_dir/acm.key"
```

Replace the placeholder in `internal/releaseauth/release.pub` with the hex public key from `acm.pub`. Replace the allowed signer placeholder in both `install.sh` and `install.ps1` with the full line printed by `keygen`. Keep the private key offline and out of the repository. Make the current installer scripts available on main before directing users to bootstrap. Older unsigned releases require their historical installation procedure. Signed updates require a release that embeds the public key, or a fresh install with the current installer.

This setup assumes the owner is the only account with repository write access. The tagged revision supplies the workflow and signer code, so a compromised owner account or anyone who gains write access could push a tag that runs code with access to the signing key. Before creating a tag, review the tagged revision and confirm it contains the intended release workflow and signer.

Optional hardening includes requiring reviewer approval with **Prevent self-review**, restricting environment deployments to selected tags such as `v*`, or using a repository ruleset to control who can create, update, and delete those tags. To move signing offline, remove the environment secret, verify the candidate commit and checksums offline, sign the manifest with the offline key, and have the publication job verify those signed assets before publishing.

For package-manager upgrades, create these repositories:

- `dotaikit/homebrew-tap` with formula path `Formula/acm.rb`
- `dotaikit/scoop-bucket` with manifest path `bucket/acm.json`

Then configure repository secrets on `dotaikit/acm`:

- `HOMEBREW_TAP_TOKEN`: token with contents write access to the Homebrew tap
- `SCOOP_BUCKET_TOKEN`: token with contents write access to the Scoop bucket

Optional repository variables can override the target repositories:

- `HOMEBREW_TAP_REPO`, default `dotaikit/homebrew-tap`
- `SCOOP_BUCKET_REPO`, default `dotaikit/scoop-bucket`

Each release tag has its own workflow concurrency group. Formal publication and Latest jobs share a queue, and package jobs queue separately by manager. The highest published, non-withdrawn formal version can be marked Latest after both drills pass. Automatic package updates apply to the formal release marked Latest. Each manager writes its result to the release run summary. A missing token fails that manager's job. To retry independently, use **Actions → Release → Run workflow**, choose `homebrew` or `scoop`, and enter the formal tag marked **Latest**. The retry verifies the tag's signed manifest, archives, and manager metadata, then publishes the exact metadata bytes attached to the release.

### Check the public package feeds before the first formal tag

Inspect the current [Homebrew formula](https://raw.githubusercontent.com/dotaikit/homebrew-tap/HEAD/Formula/acm.rb) and [Scoop manifest](https://raw.githubusercontent.com/dotaikit/scoop-bucket/HEAD/bucket/acm.json), or the equivalent URLs for your configured repositories. Compare each advertised version, download URL, and digest with its GitHub release. The owner removes stale entries in both feeds before tagging. Read back both public paths and check that the stale version is absent in a fresh Homebrew tap and Scoop bucket. An absent acm entry is expected if there has been no formal release. After publication, repeat the checks and install from both feeds in disposable profiles. The resolved executable must report the formal version.

If a stale advertised version sorts above the first formal release, clients may skip an ordinary upgrade. After the feeds serve the corrected metadata, users can preserve their state and install the formal release by running `brew update && brew reinstall dotaikit/tap/acm` or `scoop update`, `scoop uninstall acm`, and `scoop install dotaikit/acm` in order. For a global Scoop install, use `-g` on uninstall and install. Check the resolved executable and version afterwards.

### Withdraw a release

An HTTP 404 for `deploy/withdrawn-versions.txt` on `main` means nothing is withdrawn. Starting with the first formal release, `main` must carry this file. To withdraw a version before the first formal release, add the file to `main` with that version's exact tag.

1. Pause publication or let in-flight release and package jobs finish. Add the exact tag, such as `v0.1.0` or `v0.1.0-pre.3`, to `deploy/withdrawn-versions.txt` on main. The current updater and installers read this file before selecting releases and again before promotion. Stable skips a withdrawn Latest in favor of the highest remaining formal version, and pre skips withdrawn versions across both release types. Pinned installer requests for a withdrawn version fail. Keep the entry on main when rerunning releases or package jobs.
2. If a formal predecessor exists, select **Actions → Release → Run workflow** on `main`, enable **Reconcile Latest**, leave the package selection at `none`, and enter the highest remaining formal tag. The workflow runs the Windows and macOS drills for that tag. After both pass, it verifies the published performance record and signed assets, refreshes withdrawal policy, and reads back Latest. It uses the published release as its input and needs no new performance measurement, release build, or signing key. If the withdrawn release was a preview, Latest can stay on the existing formal release. Remove the withdrawn release from public distribution after preserving its assets for investigation. Keep its tag and policy entry. Users already running it can restore a known-good `acm.old` or install a known-good signed version with `ACM_VERSION`, using the current installer. Publish the exact replacement tag in the incident notice.
3. If a formal predecessor exists, restore its formula in `Formula/acm.rb` and its manifest in `bucket/acm.json` from verified tap and bucket history. Alternatively retry both package jobs for that tag after marking it Latest and confirming that its assets are signed. Verify both feeds resolve to the predecessor. Tell installed users to follow the applicable Homebrew or Scoop rollback instructions.
4. If the first formal release has no predecessor, remove the withdrawn release and remove the acm formula and manifest from both feeds. Confirm Latest returns no formal release and package search no longer offers the withdrawn version. Choose a known-good signed preview, run the pinned standalone install with its exact tag on each supported platform, then provide that tag and the pinned commands in the incident notice. If there is no signed fallback, publish a signed replacement preview before giving install instructions.
5. Users switching from a package manager to the pinned standalone build should leave `~/.acm` and their client directories in place. On Homebrew, run `brew unlink acm` and unlink any acm rollback keg that is currently linked. On Scoop, run `scoop uninstall acm` for the per-user installation or `scoop uninstall -g acm` for the global installation, and remove any `acm-rollback` app or session PATH entry that shadows the fallback. After the pinned install, invoke `"$HOME/.local/bin/acm" version` on Unix or `& (Join-Path $HOME ".local\bin\acm.exe") version` on Windows, substituting the custom install path if used. Put that directory first on PATH, open a fresh shell, then verify with `command -v acm` or `Get-Command acm -All` and confirm `acm version` reports the same replacement.

After the revised installers reach the default branch, smoke-test the public bootstrap from a temporary home or a disposable VM. Leave `ACM_VERSION` unset and use the default-branch installer command from Installation. Use the pre channel if there is only a pre-release. Check the installer output for the selected platform archive and its successful signature and checksum verification, then run the installed binary's `acm version` and `acm upgrade channel`. The installed version must match the verified release and the saved channel must match your selection. Repeat with the Windows bootstrap in a disposable Windows user profile.

## Updates

If installed with the shell installer, PowerShell installer, manual release download, or a copied binary, check the saved channel. The default channel is stable. `acm upgrade --check --pre` checks the pre channel without installing. `--pre` selects that channel for one invocation and leaves the saved channel in effect for subsequent commands.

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

The updater downloads the platform-specific release artifact from `dotaikit/acm`, verifies the Ed25519 signature and version in `checksums.txt`, checks the archive digest, extracts the `acm` binary, and replaces the currently running executable. On Apple Silicon, acm selects the native arm64 build even when running under Rosetta. If the installed version matches the release, `acm upgrade --check` reports a native reinstall and `acm upgrade` offers to install it. With pre.8, rerun the macOS installer from a native arm64 shell and select the release you want, or install its arm64 archive manually. macOS and Linux self-update are supported. On Windows, use `acm upgrade --check --pre` for a one-time preview-channel check, or `acm upgrade --check` to use the saved channel. If it reports an update for a manual install, use the pinned Windows installer with the reported `latest` version. Set `$env:ACM_CHANNEL = "pre"` before running the installer if you also want to save the pre channel.

`acm upgrade` prints each step on stderr: `Checking version`, `Downloading`, `Verifying checksum`, and `Installing`. The download line shows `Downloading: 3.20 / 8.50 MB (38%) · 1.10 MB/s · ETA 5s`; a terminal redraws it in place, other output gets a line per 10 percent or five seconds, and `· waiting for data` is added after ten seconds without data. The download stops after 45 seconds without data or one hour across the manifest, signature, and archive. The checksum file is limited to 1 MiB and the archive to 64 MiB. If the download fails, acm keeps the current executable.

`acm upgrade --timing` prints phase durations in milliseconds to stderr. `acm upgrade --json` includes them under `timings_ms` as `release_lookup`, `download`, `verification`, `replacement`, and `post_upgrade`. On success, a skipped phase has a JSON value of `0`. Failures include only measured phases.

After installing, both text and JSON modes refresh the managed client shims. If the refresh fails, acm keeps the new executable, reports the failure, and exits 1. In JSON the install still has `"status":"updated"` and `shims` is `"refreshed"` or `"failed"`. On a check or any result without an installation, `shims` is empty. Run `acm client list` to retry the refresh. A failed rollback publication also exits 1 and sets `"rollback":"failed"` even if the shims refresh. If acm reports pending recovery, follow the interrupted install steps under Rollback.

After refreshing the shims, the newly installed acm checks local client packages for writable entries. A busy or incomplete check warns and leaves the upgrade successful. Follow the warning to reinstall an active copy or remove an inactive copy with `acm client remove <client> <version>`. Removing an inactive copy preserves the selected version and the pin. Reinstalling an active version keeps the just-replaced copy and prunes older duplicates after switching to the fresh copy.

Homebrew and Scoop installations check the formal channel even with `--pre` or a saved `pre` channel. They report the formal release status, the package-manager command, and the standalone installer option for previews.

```text
Managed by:       homebrew
Upgrade command:  brew update && brew upgrade acm
```

or:

```text
Managed by:       scoop
Upgrade command:  scoop update acm
```

The JSON fields include `managed_by`, `upgrade_command`, `requested_channel`, and `release_policy`. The effective `channel` is `stable`.
