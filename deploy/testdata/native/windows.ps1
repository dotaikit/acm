param([switch]$RunInstaller)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
if ($RunInstaller) {
    try {
        Set-Variable -Name HOME -Value $env:USERPROFILE -Force
        & $env:ACM_NATIVE_INSTALLER
        exit 0
    } catch {
        [Console]::Error.WriteLine($_.Exception.Message)
        exit 1
    }
}

$WindowsPowerShell = Join-Path $PSHOME "powershell.exe"
$Work = Join-Path $env:RUNNER_TEMP ("acm-native-" + [guid]::NewGuid().ToString("N"))
$Summary = $env:GITHUB_STEP_SUMMARY
$Active = "Initialize the Windows drills"
$Log = Join-Path $Work "command.log"
$FailureLogs = @()
$RedactPaths = @($Work, $env:GITHUB_WORKSPACE, $env:RUNNER_TEMP, $env:USERPROFILE,
    $env:LOCALAPPDATA, $env:APPDATA, $env:HOME, $env:TEMP, $env:TMP, $env:RUNNER_TOOL_CACHE, $env:GOCACHE, $env:GOROOT)
$RedactNames = @($env:USERNAME, $env:RUNNER_NAME)
$SecretValues = @(Get-ChildItem Env: | Where-Object {
    $_.Value -and $_.Name -match 'TOKEN|PASSWORD|PASSPHRASE|SECRET|CREDENTIAL|API[_-]?KEY|ACCESS[_-]?KEY|PRIVATE[_-]?KEY|AUTHORIZATION|COOKIE'
} | Sort-Object { $_.Value.Length } -Descending | ForEach-Object { $_.Value })
# Hold the workflow token outside the environment; only the release-list
# query receives it.
$GitHubToken = $env:GH_TOKEN
Remove-Item Env:GH_TOKEN, Env:GITHUB_TOKEN -ErrorAction SilentlyContinue

function Protect-LogLine([string]$Line) {
    $Line = $Line -replace '\x1b\[[0-?]*[ -/]*[@-~]', '' -replace '[\x00-\x08\x0a-\x1f\x7f]', ' '
    # Control characters mark replacements until every value is redacted,
    # so a later value such as a runner name cannot rewrite a placeholder.
    $Runner, $Redacted, $Url, $Email = [string][char]1, [string][char]2, [string][char]3, [string][char]4
    foreach ($Value in $SecretValues) {
        $Line = $Line.Replace($Value, $Redacted)
    }
    $Line = $Line -replace '(?i)\b(?:https?|file)://[^\s]+', $Url
    foreach ($Path in $RedactPaths) {
        if ($Path) {
            foreach ($Spelling in @($Path, $Path.Replace('\', '/'), $Path.Replace('\', '\\'))) {
                $Line = $Line -ireplace [regex]::Escape($Spelling), $Runner
            }
        }
    }
    foreach ($Name in $RedactNames) {
        if ($Name) { $Line = $Line -ireplace [regex]::Escape($Name), $Runner }
    }
    $Line = $Line -replace '(?i)[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}', $Email
    $Line = $Line.Replace($Runner, '[runner]').Replace($Redacted, '[redacted]').Replace($Url, '[URL]').Replace($Email, '[email]')
    if ($Line -match '(?i)(token|password|passphrase|secret|credential|api[_-]?key|access[_-]?key|private[_-]?key|authorization|cookie)["'']?\s*[:=]|\b(bearer|basic)\s+\S+|-----.*PRIVATE KEY-----|\b(gh[pousr]_|github_pat_|sk-|xox[baprs]-|AIza|eyJ)[A-Za-z0-9_.-]+') {
        return '[credential data redacted]'
    }
    if ($Line.Length -gt 1000) { return $Line.Substring(0, 1000) + " ..." }
    return $Line
}

function Write-FailureExcerpt {
    $Count = 0
    $PrivateKey = $false
    foreach ($Path in $script:FailureLogs) {
        if (-not [IO.File]::Exists($Path)) { continue }
        $GoOutput = [IO.Path]::GetFileName($Path) -eq "go-test.out"
        $Failure = -not $GoOutput
        foreach ($Line in [IO.File]::ReadLines($Path)) {
            if ($GoOutput) {
                if ($Line -match '^\s*(?:--- FAIL:|FAIL(?:\s|$)|panic:|fatal error:|# |go: )') { $Failure = $true }
                elseif ($Line -match '^(?:ok|\?|PASS)(?:\s|$)') { $Failure = $false }
            }
            if ($Line -match '-----BEGIN .*PRIVATE KEY-----') { $PrivateKey = $true }
            if ($PrivateKey) {
                if ($Line -match '-----END .*PRIVATE KEY-----') { $PrivateKey = $false }
                continue
            }
            if (-not $Failure -or -not $Line.Trim()) { continue }
            if ($Count -eq 200) {
                [Console]::Error.WriteLine("  | Further command output omitted")
                return
            }
            [Console]::Error.WriteLine("  | " + (Protect-LogLine $Line))
            $Count++
        }
    }
}

function Start-Drill([string]$Name) {
    $script:Active = $Name
    $script:FailureLogs = @()
    Write-Host "RUN  $Name"
}

function Complete-Drill([string]$Result = "PASS") {
    Write-Host "$Result $script:Active"
    [IO.File]::AppendAllText($Summary, "| $script:Active | $Result |`n")
    $script:Active = ""
}

function Set-PrivateDirectory([string]$Path) {
    [void][IO.Directory]::CreateDirectory($Path)
    $Acl = [Security.AccessControl.DirectorySecurity]::new()
    $Acl.SetOwner($Identity)
    $Acl.SetAccessRuleProtection($true, $false)
    $Rule = [Security.AccessControl.FileSystemAccessRule]::new(
        $Identity, "FullControl", "ContainerInherit, ObjectInherit", "None", "Allow")
    $Acl.AddAccessRule($Rule)
    Set-Acl -LiteralPath $Path -AclObject $Acl
}

function Assert-PrivateInstallDirectory([string]$Path) {
    $Trusted = @($Identity.Value, "S-1-5-18", "S-1-5-32-544")
    $Write = [Security.AccessControl.FileSystemRights](
        "WriteData, AppendData, WriteAttributes, WriteExtendedAttributes, Delete, DeleteSubdirectoriesAndFiles, ChangePermissions, TakeOwnership")
    while ($Path) {
        $Item = Get-Item -LiteralPath $Path -Force
        if (-not $Item.PSIsContainer -or ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "The README install path contains a reparse point or a non-directory"
        }
        $Acl = Get-Acl -LiteralPath $Path
        $Owner = $Acl.GetOwner([Security.Principal.SecurityIdentifier])
        if ($Path -ieq $env:ACM_INSTALL_DIR -and $Owner -ne $Identity) {
            throw "The README install directory is not owned by the current user"
        }
        $Rules = $Acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])
        foreach ($Rule in $Rules) {
            if ($Rule.AccessControlType -ne "Allow" -or $Rule.IdentityReference.Value -in $Trusted -or
                ($Rule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)) { continue }
            # Ancestors need to protect the existing child from deletion or ACL changes.
            $Relevant = $Write
            if ($Path -ine $env:ACM_INSTALL_DIR) {
                $Relevant = [Security.AccessControl.FileSystemRights](
                    "Delete, DeleteSubdirectoriesAndFiles, ChangePermissions, TakeOwnership")
            }
            if ($Rule.FileSystemRights -band $Relevant) {
                throw "The README install directory or a parent grants unsafe access"
            }
        }
        $Path = if ($Item.Parent) { $Item.Parent.FullName } else { "" }
    }
}

function Assert-Version([string]$Binary, [string]$Expected) {
    if ((Invoke-Captured $Native "version-is `"$Binary`" $Expected" "version") -ne 0) {
        throw "Expected acm version $Expected"
    }
}

function Invoke-PublishedInstaller {
    return Invoke-Captured $WindowsPowerShell "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$PSCommandPath`" -RunInstaller" "installer"
}

function Invoke-Captured([string]$Binary, [string]$Arguments, [string]$Name) {
    $OutputLog = Join-Path $Work "$Name.out"
    $ErrorLog = Join-Path $Work "$Name.err"
    [IO.File]::Delete($OutputLog)
    [IO.File]::Delete($ErrorLog)
    $script:FailureLogs = @($OutputLog, $ErrorLog)
    $Process = Start-Process $Binary -ArgumentList $Arguments -Wait -PassThru -NoNewWindow `
        -RedirectStandardOutput $OutputLog -RedirectStandardError $ErrorLog
    return $Process.ExitCode
}

function Invoke-Scoop([string]$Command, [string]$Manifest = "") {
    $Target = if ($Manifest) { $Manifest } else { "acm" }
    $Arguments = "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$ScoopCommand`" $Command `"$Target`""
    if ((Invoke-Captured $WindowsPowerShell $Arguments "scoop") -ne 0) { throw "Scoop $Command failed" }
}

function Assert-ScoopVersion([string]$Expected) {
    $Resolved = (Get-Command acm -CommandType Application).Source
    if ((Split-Path -Parent $Resolved) -ine $ShimDirectory) { throw "PATH did not resolve the Scoop shim" }
    Assert-Version $Resolved $Expected
}

try {
    [void][IO.Directory]::CreateDirectory($Work)
    [IO.File]::AppendAllText($Summary, "### Windows native drills`n`n| Check | Result |`n| --- | --- |`n")
    Start-Drill "Isolate the profile and run Go tests"
    if ($PSVersionTable.PSEdition -ne "Desktop" -or $PSVersionTable.PSVersion.ToString() -notlike "5.1.*") {
        throw "The drills require Windows PowerShell 5.1"
    }
    $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
    Set-PrivateDirectory $Work
    $env:USERPROFILE = Join-Path $Work "profile"
    $env:LOCALAPPDATA = Join-Path $env:USERPROFILE "Local"
    $env:APPDATA = Join-Path $env:USERPROFILE "Roaming"
    $env:TEMP = Join-Path $Work "tmp"
    $env:TMP = $env:TEMP
    Set-Variable -Name HOME -Value $env:USERPROFILE -Force
    foreach ($Folder in @($env:USERPROFILE, $env:LOCALAPPDATA, $env:APPDATA, $env:TEMP)) {
        Set-PrivateDirectory $Folder
    }
    Remove-Item Env:ACM_CHANNEL -ErrorAction SilentlyContinue
    $Go = (Get-Command go -CommandType Application | Select-Object -First 1).Source
    if ((Invoke-Captured $Go "test ./..." "go-test") -ne 0) { throw "go test ./... failed" }
    Complete-Drill

    Start-Drill "Run the existing Windows operations walkthrough"
    if ((Invoke-Captured $WindowsPowerShell "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File deploy/testdata/operations/windows-walk.ps1" "windows-walk") -ne 0) {
        throw "windows-walk.ps1 failed"
    }
    Complete-Drill

    Start-Drill "Verify the published release inputs"
    $Native = Join-Path $Work "native.exe"
    if ((Invoke-Captured $Go "build -o `"$Native`" ./deploy/testdata/native" "go-build") -ne 0) {
        throw "Could not build the drill helper"
    }
    $env:GH_TOKEN = $GitHubToken
    try {
        $PrepareExit = Invoke-Captured $Native "prepare `"$Work`"" "prepare"
    } finally {
        Remove-Item Env:GH_TOKEN -ErrorAction SilentlyContinue
    }
    if ($PrepareExit -ne 0) { throw "Release preparation failed" }
    if ((Invoke-Captured $Native "readme `"$Work`"" "readme") -ne 0) { throw "Could not extract the README blocks" }
    $Version = $env:ACM_NATIVE_TAG.Substring(1)
    $Older = [IO.File]::ReadAllText((Join-Path $Work "older-tag"))
    $env:ACM_REPO = $env:GITHUB_REPOSITORY
    $env:ACM_VERSION = $env:ACM_NATIVE_TAG
    $env:ACM_COMPLETION = "no"
    $env:ACM_NATIVE_RELEASE = Join-Path $Work "release"
    $env:ACM_NATIVE_INSTALLER = Join-Path $env:ACM_NATIVE_RELEASE "install.ps1"
    $env:ACM_INSTALL_DIR = Join-Path $env:USERPROFILE "standalone"
    Complete-Drill

    Start-Drill "Install the pinned release with install.ps1"
    if ((Invoke-PublishedInstaller) -ne 0) { throw "The published PowerShell installer failed" }
    $Live = Join-Path $env:ACM_INSTALL_DIR "acm.exe"
    Assert-Version $Live $Version
    $LiveHash = (Get-FileHash -LiteralPath $Live).Hash
    Complete-Drill

    Start-Drill "Refuse the changed manifest and preserve the live executable"
    $Tamper = Join-Path $Work "tamper"
    Set-PrivateDirectory $Tamper
    Copy-Item -LiteralPath $Native -Destination (Join-Path $Tamper "gh.exe")
    $SavedPath = $env:Path
    try {
        $env:Path = "$Tamper;$SavedPath"
        $Code = Invoke-PublishedInstaller
    } finally { $env:Path = $SavedPath }
    $InstallerError = [IO.File]::ReadAllText((Join-Path $Work "installer.err"))
    if ($Code -ne 1 -or $InstallerError -cnotlike "*release signature verification failed*" -or
        -not (Test-Path -LiteralPath (Join-Path $env:ACM_NATIVE_RELEASE "tamper-served"))) {
        throw "The installer did not reject the supplied manifest at signature verification"
    }
    if ((Get-FileHash -LiteralPath $Live).Hash -ne $LiveHash) { throw "The live executable changed" }
    Assert-Version $Live $Version
    Complete-Drill

    Start-Drill "Check the preview channel in text and JSON"
    $Code = Invoke-Captured $Live "upgrade --check --pre" "upgrade-text"
    $Text = [IO.File]::ReadAllText((Join-Path $Work "upgrade-text.out"))
    if ($Code -ne 0 -or $Text -cnotmatch "(?m)^Current version: +$([regex]::Escape($Version))\r?$") {
        throw "The preview check did not report the installed version and exit 0"
    }
    if ((Invoke-Captured $Live "upgrade --check --pre -j" "upgrade-json") -ne 0) {
        throw "The JSON preview check did not exit 0"
    }
    $JsonText = [IO.File]::ReadAllText((Join-Path $Work "upgrade-json.out"))
    $Result = $JsonText | ConvertFrom-Json
    if ($Result.current -cne $Version -or $Result.channel -cne "pre" -or -not $Result.latest -or
        $Result.status -cnotin @("up-to-date", "installed version is newer", "update available", "native reinstall available") -or $Result.error) {
        throw "The JSON preview check did not report a successful pre-channel lookup"
    }
    if ((Get-FileHash -LiteralPath $Live).Hash -ne $LiveHash) { throw "The check changed the live executable" }
    Complete-Drill

    Start-Drill "Run the README Windows manual ZIP install and owner checks"
    $FailureLogs = @($Log)
    . (Join-Path $Work "probe.ps1") *> $Log
    $env:ACM_INSTALL_DIR = Join-Path $env:USERPROFILE "manual"
    Set-PrivateDirectory $env:ACM_INSTALL_DIR
    Assert-PrivateInstallDirectory $env:ACM_INSTALL_DIR
    $Manual = Join-Path $env:ACM_INSTALL_DIR "acm.exe"
    $FixtureFlags = "-X acm/internal/core.Version=0.0.0 -X acm/internal/core.Commit=1111111111111111111111111111111111111111 -X acm/internal/core.BuildDate=2023-11-14T22:13:20Z"
    if ((Invoke-Captured $Go "build -ldflags=`"$FixtureFlags`" -o `"$Manual`" ./cmd/acm" "go-build-fixture") -ne 0) {
        throw "Could not build the local rollback executable"
    }
    Assert-AcmPrivateExecutable $Manual
    Assert-Version $Manual "0.0.0"
    $FixtureHash = (Get-FileHash -LiteralPath $Manual).Hash
    Push-Location $env:ACM_NATIVE_RELEASE
    $FailureLogs = @($Log)
    try {
        & (Join-Path $Work "manual.ps1") *> $Log
    } finally { Pop-Location }
    Assert-Version $Manual $Version
    Assert-AcmPrivateExecutable $Manual
    if ((Get-FileHash -LiteralPath $Manual).Hash -ne $LiveHash) { throw "The manual install bytes differ from the published installer result" }
    Complete-Drill

    Start-Drill "Run the README Windows binary rollback and ACL checks"
    $Old = Join-Path $env:ACM_INSTALL_DIR "acm.old"
    if ((Get-FileHash -LiteralPath $Old).Hash -ne $FixtureHash) { throw "The manual installer did not retain the fixture" }
    Assert-AcmPrivateExecutable $Old
    $OriginalAcl = Get-Acl -LiteralPath $Old
    $WritableAcl = Get-Acl -LiteralPath $Old
    $Users = [Security.Principal.SecurityIdentifier]::new("S-1-5-32-545")
    $WritableAcl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($Users, "WriteData", "Allow"))
    Set-Acl -LiteralPath $Old -AclObject $WritableAcl
    $Refused = $false
    $FailureLogs = @($Log)
    try {
        & (Join-Path $Work "rollback.ps1") *> $Log
    } catch {
        if ($_.Exception.Message -notlike "*grants write access*") { throw }
        $Refused = $true
    } finally { Set-Acl -LiteralPath $Old -AclObject $OriginalAcl }
    if (-not $Refused -or (Get-FileHash -LiteralPath $Manual).Hash -ne $LiveHash) {
        throw "The rollback did not leave the live executable in place after the unsafe ACL"
    }
    & (Join-Path $Work "rollback.ps1") *> $Log
    Assert-Version $Manual "0.0.0"
    Assert-AcmPrivateExecutable $Manual
    if ((Get-FileHash -LiteralPath $Manual).Hash -ne $FixtureHash) { throw "The retained bytes were not restored" }
    $Saved = @(Get-ChildItem -LiteralPath $env:ACM_INSTALL_DIR -Directory -Filter ".acm-rollback-*" |
        ForEach-Object { Get-ChildItem -LiteralPath $_.FullName -Filter "saved.exe" })
    if ($Saved.Count -ne 1 -or (Get-FileHash -LiteralPath $Saved[0].FullName).Hash -ne $LiveHash) {
        throw "Rollback did not save the replaced executable"
    }
    Complete-Drill

    Start-Drill "Install Scoop and the signed manifest"
    $env:SCOOP = Join-Path $env:USERPROFILE "scoop"
    $env:XDG_CONFIG_HOME = Join-Path $env:USERPROFILE ".config"
    $ScoopInstaller = Join-Path $Work "install-scoop.ps1"
    Invoke-WebRequest -UseBasicParsing -TimeoutSec 60 -Uri "https://get.scoop.sh" -OutFile $ScoopInstaller
    $Arguments = "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$ScoopInstaller`" -RunAsAdmin -ScoopDir `"$env:SCOOP`""
    $Code = Invoke-Captured $WindowsPowerShell $Arguments "scoop-bootstrap"
    $ShimDirectory = Join-Path $env:SCOOP "shims"
    $ScoopCommand = Join-Path $ShimDirectory "scoop.ps1"
    if ($Code -ne 0 -or -not (Test-Path -LiteralPath $ScoopCommand)) { throw "Scoop bootstrap failed" }
    $env:Path = "$ShimDirectory;$SavedPath"
    $Manifest = Join-Path $env:ACM_NATIVE_RELEASE "acm.json"
    Copy-Item -LiteralPath (Join-Path $env:ACM_NATIVE_RELEASE "scoop-acm.json") -Destination $Manifest
    Invoke-Scoop install $Manifest
    Assert-ScoopVersion $Version
    Complete-Drill

    Start-Drill "Roll back Scoop to an earlier signed manifest and restore"
    if ($Older) {
        $PriorManifest = Join-Path $Work "older/acm.json"
        Copy-Item -LiteralPath (Join-Path $Work "older/scoop-acm.json") -Destination $PriorManifest
        Invoke-Scoop uninstall
        Invoke-Scoop install $PriorManifest
        Assert-ScoopVersion $Older.Substring(1)
        Invoke-Scoop uninstall
        Invoke-Scoop install $Manifest
        Assert-ScoopVersion $Version
        Complete-Drill
    } else {
        Write-Host "No earlier signed release is eligible. The selected Scoop release is still installed."
        Assert-ScoopVersion $Version
        Complete-Drill "SKIP (no eligible earlier signed release)"
    }
} catch {
    $Detail = Protect-LogLine $_.Exception.Message
    [Console]::Error.WriteLine("FAIL ${Active}: $Detail")
    try {
        Write-FailureExcerpt
    } catch {
        [Console]::Error.WriteLine("  | Could not read the command log")
    }
    try {
        [IO.File]::AppendAllText($Summary, "| $Active | FAIL |`n")
    } catch {
        [Console]::Error.WriteLine("  | Could not write the drill summary")
    }
    exit 1
}
exit 0
