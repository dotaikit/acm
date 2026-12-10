$ErrorActionPreference = "Stop"

$Repo = if ($env:ACM_REPO) { $env:ACM_REPO } else { "dotaikit/acm" }
$InstallDir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$VersionInput = if ($env:ACM_VERSION) { $env:ACM_VERSION } else { "latest" }
$Preview = $env:ACM_CHANNEL -eq "pre"
$ArchiveLimit = 64MB
$ChecksumLimit = 1MB
$ExpansionLimit = 96MB
$MetadataLimit = 4MB
$DownloadDeadline = 3600000
$Headers = @{}

if ($env:GITHUB_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GITHUB_TOKEN"
} elseif ($env:GH_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GH_TOKEN"
}

function Fail($Message) {
    throw "acm install: $Message"
}

function Time-Left($Clock, [int]$Deadline) {
    return [int][Math]::Max(0, $Deadline - $Clock.ElapsedMilliseconds)
}

function Copy-Limited($InputStream, $OutFile, [long]$Limit, $Clock = $null, [int]$Deadline = 0) {
    $OutputStream = [IO.File]::Open($OutFile, [IO.FileMode]::Create)
    try {
        $Buffer = [byte[]]::new(32768)
        $Total = 0L
        while ($true) {
            if ($Clock) {
                $Pending = $InputStream.ReadAsync($Buffer, 0, $Buffer.Length)
                $Remaining = [Math]::Min(10000, (Time-Left $Clock $Deadline))
                if ($Remaining -eq 0 -or -not $Pending.Wait($Remaining)) { Fail "download deadline exceeded" }
                $Read = $Pending.Result
            } else {
                $Read = $InputStream.Read($Buffer, 0, $Buffer.Length)
            }
            if ($Read -eq 0) { break }
            $Total += $Read
            if ($Total -gt $Limit) { Fail "download or expansion exceeds its size limit" }
            $OutputStream.Write($Buffer, 0, $Read)
        }
    } finally {
        $OutputStream.Dispose()
    }
}

function Download([uri]$Url, $OutFile, [long]$Limit, $Accept = "application/octet-stream", [switch]$LatestMetadata) {
    $Authenticated = $Headers.ContainsKey("Authorization") -and
        $Url.GetLeftPart([UriPartial]::Authority) -eq "https://api.github.com"
    $Clock = [Diagnostics.Stopwatch]::StartNew()
    $Deadline = $DownloadDeadline
    if ($Accept -eq "application/vnd.github+json") { $Deadline = 15000 }
    for ($Redirects = 0; $Redirects -le 10; $Redirects++) {
        if ($Url.Scheme -ne "https" -or $Url.UserInfo) { Fail "release downloads require HTTPS" }
        $Request = [Net.HttpWebRequest]::Create($Url)
        $Request.AllowAutoRedirect = $false
        $Request.UserAgent = "acm"
        $Request.Accept = $Accept
        $Remaining = Time-Left $Clock $Deadline
        if ($Remaining -eq 0) { Fail "download deadline exceeded" }
        $Request.Timeout = [Math]::Min(15000, $Remaining)
        $Request.ReadWriteTimeout = 10000
        if ($Authenticated) {
            $Request.Headers["Authorization"] = $Headers["Authorization"]
            $Request.Headers["X-GitHub-Api-Version"] = "2022-11-28"
        }
        try {
            $Response = $Request.GetResponse()
        } catch {
            $ErrorResponse = $_.Exception.GetBaseException().Response
            if ($ErrorResponse) {
                $Status = [int]$ErrorResponse.StatusCode
                $ErrorResponse.Dispose()
                if ($LatestMetadata -and $Status -eq 404) { return $false }
            }
            Fail "the release download failed"
        }
        try {
            if ([int]$Response.StatusCode -ge 300 -and [int]$Response.StatusCode -lt 400 -and $Response.Headers["Location"]) {
                if ($LatestMetadata) { Fail "unexpected redirect for formal release metadata" }
                $Url = [uri]::new($Url, $Response.Headers["Location"])
                if ($Url.GetLeftPart([UriPartial]::Authority) -ne "https://api.github.com") {
                    $Authenticated = $false
                }
                continue
            }
            if ([int]$Response.StatusCode -ne 200) { Fail "unexpected release download response" }
            if ($Response.ContentLength -gt $Limit) { Fail "download exceeds its size limit" }
            $Stream = $Response.GetResponseStream()
            try {
                Copy-Limited $Stream $OutFile $Limit $Clock $Deadline
            } finally {
                $Stream.Dispose()
            }
            if ($LatestMetadata) { return $true }
            return
        } finally {
            $Response.Dispose()
        }
    }
    Fail "too many release download redirects"
}

function Download-WithGh($Command, $Name, $OutFile, [long]$Limit) {
    $Start = [Diagnostics.ProcessStartInfo]::new()
    $Start.FileName = $Command.Source
    # The repository, tag and filename are validated and contain no secrets.
    $Start.Arguments = "release download $Tag -R github.com/$Repo -p $Name --output -"
    $Start.UseShellExecute = $false
    $Start.RedirectStandardOutput = $true
    $Start.RedirectStandardError = $true
    $Deadline = $DownloadDeadline
    $Clock = [Diagnostics.Stopwatch]::StartNew()
    $Native = [Diagnostics.Process]::Start($Start)
    try {
        $Drain = $Native.StandardError.BaseStream.CopyToAsync([IO.Stream]::Null)
        Copy-Limited $Native.StandardOutput.BaseStream $OutFile $Limit $Clock $Deadline
        $Remaining = [Math]::Min(10000, (Time-Left $Clock $Deadline))
        return $Remaining -gt 0 -and $Native.WaitForExit($Remaining) -and $Native.ExitCode -eq 0
    } finally {
        try {
            if (-not $Native.HasExited) { $Native.Kill() }
        } finally {
            $Native.StandardOutput.Dispose()
            $Native.StandardError.Dispose()
            $Native.Dispose()
        }
    }
}

function Read-ReleaseMetadata($Url) {
    $MetadataFile = Join-Path $Tmp "release.json"
    Download $Url $MetadataFile $MetadataLimit "application/vnd.github+json"
    ConvertFrom-Json -InputObject ([IO.File]::ReadAllText($MetadataFile))
}

function Download-ReleaseAsset($Release, $Name, $OutFile, [long]$Limit) {
    $Assets = @($Release.assets | Where-Object { $_.name -ceq $Name })
    if ($Assets.Count -ne 1 -or "$($Assets[0].id)" -cnotmatch '\A[1-9][0-9]*\z') {
        Fail "expected one REST asset ID for $Name"
    }
    Download "$Api/assets/$($Assets[0].id)" $OutFile $Limit
}

function Release-Rank($Tag, $Prerelease) {
    if ($Tag -cnotmatch '^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.([1-9][0-9]*))?\z') { return "" }
    $IsPre = $Matches.ContainsKey(4)
    if ([bool]$Prerelease -ne $IsPre) { return "" }
    $Rank = "v"
    foreach ($Index in 1..3) { $Rank += "{0:D6}{1}" -f $Matches[$Index].Length, $Matches[$Index] }
    if ($IsPre) { return $Rank + ("0{0:D6}{1}" -f $Matches[4].Length, $Matches[4]) }
    return $Rank + "1"
}

function Replace-File($Candidate, $Target) {
    if (-not [IO.File]::Exists($Target)) {
        [IO.File]::Move($Candidate, $Target)
        return
    }

    # Keep a copy independent of ReplaceFileW. Some failure codes can
    # remove the live name before assigning the backup name.
    $Suffix = [guid]::NewGuid().ToString("N")
    $Rescue = "$Target.rescue-$Suffix"
    $SwapBackup = "$Target.replace-$Suffix"
    [IO.File]::Copy($Target, $Rescue)
    $OriginalHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $Rescue).Hash
    try {
        [IO.File]::Replace($Candidate, $Target, $SwapBackup)
    } catch {
        try {
            if ([IO.File]::Exists($Target)) {
                if ((Get-FileHash -Algorithm SHA256 -LiteralPath $Target).Hash -ne $OriginalHash) {
                    [IO.File]::Replace($Rescue, $Target, "$Target.failed-$Suffix")
                }
            } else {
                [IO.File]::Move($Rescue, $Target)
            }
        } catch {
            Fail "replacement and restoration failed. Recover the previous file from $Rescue"
        }
        Remove-Item -LiteralPath $Rescue, $SwapBackup -Force -ErrorAction SilentlyContinue
        Fail "replacement failed. The previous file is available at $Target"
    }
    Remove-Item -LiteralPath $Rescue, $SwapBackup -Force -ErrorAction SilentlyContinue
}

function Write-CompletionBlock([string]$Path, [string]$Load, [string]$Binary) {
    $Begin = '# >>> acm completion >>>'
    $End = '# <<< acm completion <<<'
    $Links = 0
    while ($true) {
        $Item = Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue
        if (!$Item -or $Item.LinkType -ne 'SymbolicLink') { break }
        if (++$Links -gt 40) { throw 'Too many symbolic links' }
        $Link = [string]$Item.Target
        if ([IO.Path]::IsPathRooted($Link)) { $Path = $Link }
        else { $Path = Join-Path $Item.DirectoryName $Link }
    }
    if ($Item -and $Item.PSIsContainer) { throw 'The profile is a directory' }
    $Directory = [IO.Path]::GetDirectoryName($Path)
    [void][IO.Directory]::CreateDirectory($Directory)
    $Bytes = [byte[]]@()
    $Encoding = [Text.Encoding]::Default
    $Prefix = ''
    $Suffix = "`r`n"
    if ($Item) {
        $Bytes = [IO.File]::ReadAllBytes($Path)
        $Reader = [IO.StreamReader]::new([IO.MemoryStream]::new($Bytes), $Encoding, $true)
        try {
            $Text = $Reader.ReadToEnd()
            $Encoding = $Reader.CurrentEncoding
        } finally { $Reader.Dispose() }
        if ($Text -cmatch '(?m)^# >>> acm completion >>>\r?$') { return }
        if ($Text.Length -gt 0 -and !$Text.EndsWith("`n")) {
            $Prefix = "`r`n"
            $Suffix = '' # Keep the profile unterminated after appending the block.
        }
    }
    if ($Encoding.GetString($Encoding.GetBytes($Load)) -cne $Load) {
        $Encoded = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($Binary))
        $Load = "& ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('$Encoded'))) completion powershell | Out-String | Invoke-Expression"
    }
    $Temp = Join-Path $Directory ('.acm-completion-' + [guid]::NewGuid().ToString('N'))
    try {
        $Block = $Encoding.GetBytes("$Prefix$Begin`r`n$Load`r`n$End$Suffix")
        $Stream = [IO.File]::Open($Temp, [IO.FileMode]::CreateNew)
        try {
            $Stream.Write($Bytes, 0, $Bytes.Length)
            $Stream.Write($Block, 0, $Block.Length)
        } finally { $Stream.Dispose() }
        Replace-File $Temp $Path
    } finally {
        Remove-Item -LiteralPath $Temp -Force -ErrorAction SilentlyContinue
    }
}

function Offer-Completion([string]$Path, [string]$Binary) {
    $Path = [IO.Path]::GetFullPath($Path)
    $Binary = [IO.Path]::GetFullPath($Binary)
    $Quoted = $Binary.Replace("'", "''")
    $Load = "& '$Quoted' completion powershell | Out-String | Invoke-Expression"
    $Manual = "Add this line to ${Path}: `n  $Load"
    $Answer = $env:ACM_COMPLETION
    if ($Answer -cnotin @('yes', 'no')) {
        try {
            if ($Host.Name -eq 'ConsoleHost' -and ![Console]::IsInputRedirected) {
                $Answer = Read-Host "Add tab completion to $Path? [y/N]"
            } else {
                Write-Host $Manual
                return
            }
        } catch {
            Write-Host $Manual
            return
        }
    }
    if ($Answer -in @('y', 'yes')) {
        try {
            Write-CompletionBlock $Path $Load $Binary
        } catch {
            Write-Warning "Could not update $Path. $Manual"
        }
    }
}

function Assert-ManagedOwner($Path, $Identity) {
    $Item = Get-Item -LiteralPath $Path -Force
    if ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
        Fail "managed path $Path must not be a junction or symbolic link"
    }
    if ((Get-Acl -LiteralPath $Path).GetOwner([Security.Principal.SecurityIdentifier]) -ne $Identity) {
        Fail "managed path $Path is owned by another user. Verify its contents, then have an administrator run: takeown /F `"$Path`""
    }
}

function New-PrivateStateDirectory($Path) {
    $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Security = [Security.AccessControl.DirectorySecurity]::new()
    $Security.SetOwner($Identity)
    $Security.SetAccessRuleProtection($true, $false)
    $Rule = [Security.AccessControl.FileSystemAccessRule]::new(
        $Identity, "FullControl", "ContainerInherit, ObjectInherit", "None", "Allow")
    $Security.AddAccessRule($Rule)
    if (Test-Path -LiteralPath $Path) {
        Assert-ManagedOwner $Path $Identity
        if (-not [IO.Directory]::Exists($Path)) { Fail "managed path $Path must be a directory" }
        Set-Acl -LiteralPath $Path -AclObject $Security
        return
    }
    $Parent = [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($Path))
    if (-not [IO.Directory]::Exists($Parent)) {
        New-PrivateStateDirectory $Parent
    }
    $Private = "$Path.install-$([guid]::NewGuid().ToString('N'))"
    [void][IO.Directory]::CreateDirectory($Private)
    try {
        Set-Acl -LiteralPath $Private -AclObject $Security
        [IO.Directory]::Move($Private, $Path)
    } finally {
        if ([IO.Directory]::Exists($Private)) { [IO.Directory]::Delete($Private) }
    }
}

function Read-AncestorAccessRules($Path, $Cache) {
    if (-not $Cache.ContainsKey($Path)) {
        try {
            $Cache[$Path] = @((Get-Acl -LiteralPath $Path -ErrorAction Stop).GetAccessRules(
                $true, $true, [Security.Principal.SecurityIdentifier]))
        } catch {
            Write-Warning "Could not inspect the ACL on '$Path'. Review it with icacls before changing permissions."
            $Cache[$Path] = @()
        }
    }
    return $Cache[$Path]
}

function Find-InheritedGrantOrigin($Path, $Rule, $Write, $Cache) {
    $Parent = [IO.Path]::GetDirectoryName($Path)
    $Distance = 1
    while ($Parent) {
        foreach ($AncestorRule in (Read-AncestorAccessRules $Parent $Cache)) {
            if (-not $AncestorRule.IsInherited -and $AncestorRule.AccessControlType -eq 'Allow' -and
                $AncestorRule.IdentityReference.Value -eq $Rule.IdentityReference.Value -and
                ($AncestorRule.FileSystemRights -band $Rule.FileSystemRights -band $Write) -and
                ($AncestorRule.InheritanceFlags -band [Security.AccessControl.InheritanceFlags]::ContainerInherit) -and
                ($Distance -eq 1 -or -not ($AncestorRule.PropagationFlags -band [Security.AccessControl.PropagationFlags]::NoPropagateInherit))) {
                return $Parent
            }
        }
        $Parent = [IO.Path]::GetDirectoryName($Parent)
        $Distance++
    }
    return $null
}

function Warn-WritableAncestors($Path) {
    $HomeDir = [IO.Path]::GetFullPath($HOME).TrimEnd('\', '/')
    $Directory = [IO.Path]::GetFullPath($Path).TrimEnd('\', '/')
    $Comparison = [StringComparison]::OrdinalIgnoreCase
    $Trusted = @([Security.Principal.WindowsIdentity]::GetCurrent().User.Value, 'S-1-5-18', 'S-1-5-32-544')
    $Write = [Security.AccessControl.FileSystemRights]::WriteData -bor
        [Security.AccessControl.FileSystemRights]::AppendData -bor
        [Security.AccessControl.FileSystemRights]::DeleteSubdirectoriesAndFiles -bor
        [Security.AccessControl.FileSystemRights]::Delete -bor
        [Security.AccessControl.FileSystemRights]::ChangePermissions -bor
        [Security.AccessControl.FileSystemRights]::TakeOwnership
    $Parents = @()
    while ($Directory.Equals($HomeDir, $Comparison) -or $Directory.StartsWith("$HomeDir\", $Comparison)) {
        $Parents += $Directory
        if ($Directory.Equals($HomeDir, $Comparison)) { break }
        $Directory = [IO.Path]::GetDirectoryName($Directory)
    }
    [array]::Reverse($Parents)
    $ACLCache = @{}
    $Reported = @{}
    foreach ($Directory in $Parents) {
        try {
            $Item = Get-Item -LiteralPath $Directory -Force -ErrorAction Stop
        } catch [System.Management.Automation.ItemNotFoundException] {
            continue
        } catch {
            Write-Warning "Could not inspect '$Directory'. Review its permissions with icacls."
            continue
        }
        if (-not $Item.PSIsContainer) { continue }
        if ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint) { break }
        $Rules = Read-AncestorAccessRules $Directory $ACLCache
        $Writable = @($Rules | Where-Object {
            $_.IdentityReference.Value -notin $Trusted -and $_.AccessControlType -eq 'Allow' -and
                ($_.FileSystemRights -band $Write) -and -not ($_.PropagationFlags -band [Security.AccessControl.PropagationFlags]::InheritOnly)
        })
        foreach ($Rule in $Writable) {
            $Trustee = $Rule.IdentityReference.Value
            $Origin = $Directory
            if ($Rule.IsInherited) {
                $Origin = Find-InheritedGrantOrigin $Directory $Rule $Write $ACLCache
                if (-not $Origin) {
                    Write-Warning "'$Directory' inherits write access for $Trustee. Use icacls on its parent directories to locate the explicit grant."
                    continue
                }
            }
            $Grant = "$Origin|${Trustee}"
            if ($Reported.ContainsKey($Grant)) { continue }
            $Reported[$Grant] = $true
            $Quoted = $Origin.Replace("'", "''")
            Write-Warning "'$Origin' grants write access to $Trustee. Review the grant with icacls '$Quoted' and remove it there with icacls '$Quoted' /remove:g '*$Trustee' if appropriate."
        }
    }
}

if ($Repo -notmatch '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$') { Fail "invalid GitHub repository" }
Add-Type -AssemblyName System.IO.Compression.FileSystem

$Processor = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($Processor) {
    "AMD64" { $Arch = "amd64" }
    "ARM64" { $Arch = "arm64" }
    default { Fail "unsupported architecture: $Processor" }
}

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("acm-install-" + [System.Guid]::NewGuid().ToString("N"))
New-PrivateStateDirectory $Tmp
$Stage = $null
$ChannelTemp = $null
$InstallLock = $null

try {
    Warn-WritableAncestors $InstallDir
    New-PrivateStateDirectory $InstallDir
    $Target = Join-Path $InstallDir "acm.exe"
    if (Test-Path -LiteralPath $Target) {
        Assert-ManagedOwner $Target ([Security.Principal.WindowsIdentity]::GetCurrent().User)
    }
    # This uses the same exclusive open and path as acm's Windows file lock.
    try {
        $InstallLock = [IO.File]::Open("$InstallDir/.acm.exe.upgrade.lock",
            [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    } catch {
        Fail "another installer holds the install lock or the lock is unavailable"
    }
    $Recovery = Join-Path $InstallDir ".acm.exe.upgrade-recovery"
    if (Test-Path -LiteralPath $Recovery) {
        Fail "install recovery is pending in $Recovery. See README Rollback before retrying"
    }
    $Gh = Get-Command gh -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($Gh -and -not $Headers.ContainsKey("Authorization")) {
        try {
            $Token = & $Gh.Source auth token --hostname github.com 2>$null
            if ($LASTEXITCODE -eq 0 -and $Token -cmatch '\A[A-Za-z0-9_.-]+\z') {
                $Headers["Authorization"] = "Bearer $Token"
            }
        } catch {
            # Public releases can be downloaded without stored credentials.
        }
    }
    $Api = "https://api.github.com/repos/$Repo/releases"
    if ($VersionInput -eq "latest" -or [string]::IsNullOrWhiteSpace($VersionInput)) {
        if ($Preview) {
            $Tag = ""
            $Best = ""
            for ($Page = 1; $Page -le 3; $Page++) {
                $Releases = Read-ReleaseMetadata "$($Api)?per_page=100&page=$Page"
                if ($Releases.Count -gt 100) { Fail "invalid release list" }
                foreach ($Release in $Releases) {
                    if ($Release.draft -isnot [bool] -or $Release.prerelease -isnot [bool] -or $Release.draft) { continue }
                    $Rank = Release-Rank ("$($Release.tag_name)".Trim()) $Release.prerelease
                    if ([string]::CompareOrdinal($Rank, $Best) -gt 0) {
                        $Best = $Rank
                        $Tag = "$($Release.tag_name)".Trim()
                    }
                }
                if ($Releases.Count -lt 100) { break }
            }
            if (-not $Tag) { Fail "no release available on the pre channel" }
        } else {
            $MetadataFile = Join-Path $Tmp "release.json"
            try {
                $Found = Download "$Api/latest" $MetadataFile $MetadataLimit "application/vnd.github+json" -LatestMetadata
            } catch {
                Fail "formal release metadata is unavailable from GitHub. Check authentication and the connection, then retry"
            }
            if (-not $Found) {
                Fail "GitHub returned no formal release (HTTP 404). Verify repository access, then use ACM_CHANNEL=pre if only pre-releases exist"
            }
            $Release = ConvertFrom-Json -InputObject ([IO.File]::ReadAllText($MetadataFile))
            if ($Release.draft -isnot [bool] -or $Release.prerelease -isnot [bool] -or
                $Release.draft -or $Release.prerelease -or -not (Release-Rank ("$($Release.tag_name)".Trim()) $false)) {
                Fail "invalid formal release metadata from GitHub"
            }
            $Tag = "$($Release.tag_name)".Trim()
        }
    } elseif ($VersionInput.StartsWith("v")) {
        $Tag = $VersionInput
    } else {
        $Tag = "v$VersionInput"
    }
    if ($Tag -cnotmatch '^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.[1-9][0-9]*)?\z') { Fail "invalid release version" }

    $Version = $Tag.TrimStart("v")
    $Archive = "acm_${Version}_windows_${Arch}.zip"
    $BaseUrl = "https://github.com/$Repo/releases/download/$Tag"

    $ArchivePath = Join-Path $Tmp $Archive
    $ChecksumsPath = Join-Path $Tmp "checksums.txt"
    $DownloadedWithGh = $false
    if ($Gh) {
        try {
            $DownloadedWithGh = (Download-WithGh $Gh "checksums.txt" $ChecksumsPath $ChecksumLimit) -and
                (Download-WithGh $Gh $Archive $ArchivePath $ArchiveLimit) -and
                (Test-Path -LiteralPath $ArchivePath -PathType Leaf) -and
                (Test-Path -LiteralPath $ChecksumsPath -PathType Leaf) -and
                ((Get-Item -LiteralPath $ArchivePath).Length -gt 0) -and
                ((Get-Item -LiteralPath $ChecksumsPath).Length -gt 0)
        } catch {
            $DownloadedWithGh = $false
        }
    }
    if (-not $DownloadedWithGh) {
        if ($Headers.ContainsKey("Authorization")) {
            $AssetRelease = Read-ReleaseMetadata "$Api/tags/$Tag"
            if ($AssetRelease.tag_name -cne $Tag) { Fail "unexpected release asset metadata" }
            Download-ReleaseAsset $AssetRelease "checksums.txt" $ChecksumsPath $ChecksumLimit
            Download-ReleaseAsset $AssetRelease $Archive $ArchivePath $ArchiveLimit
        } else {
            Download "$BaseUrl/checksums.txt" $ChecksumsPath $ChecksumLimit
            Download "$BaseUrl/$Archive" $ArchivePath $ArchiveLimit
        }
    }

    $ChecksumLines = @(Get-Content -LiteralPath $ChecksumsPath | Where-Object {
        $_ -cmatch ("^\S+[ \t]+\*?" + [regex]::Escape($Archive) + "\z")
    })
    if ($ChecksumLines.Count -ne 1) {
        Fail "expected one valid checksum for $Archive"
    }
    $Checksum = [regex]::Match($ChecksumLines[0], '^([0-9a-fA-F]{64})[ \t]')
    if (-not $Checksum.Success) {
        Fail "expected one valid checksum for $Archive"
    }

    $Expected = $Checksum.Groups[1].Value.ToLowerInvariant()
    $Actual = (Get-FileHash -Algorithm SHA256 $ArchivePath).Hash.ToLowerInvariant()
    if ($Expected -ne $Actual) {
        Fail "checksum mismatch for $Archive"
    }
    Write-Host "Verified SHA-256 for $Archive"

    $Stage = Join-Path $InstallDir (".acm-install-" + [guid]::NewGuid().ToString("N"))
    New-PrivateStateDirectory $Stage
    $Candidate = Join-Path $Stage "acm.exe"
    $Zip = [IO.Compression.ZipFile]::OpenRead($ArchivePath)
    try {
        $Expansion = 0L
        $Entries = @($Zip.Entries | Where-Object { $_.FullName -ceq "acm_${Version}_windows_${Arch}/acm.exe" })
        foreach ($Entry in $Zip.Entries) {
            $Expansion += $Entry.Length
            if ($Expansion -gt $ExpansionLimit) { Fail "expanded archive exceeds its size limit" }
        }
        if ($Entries.Length -ne 1 -or $Entries[0].Length -le 0 -or $Entries[0].Length -gt $ArchiveLimit) {
            Fail "release archive must contain one acm.exe within the binary size limit"
        }
        $Stream = $Entries[0].Open()
        try {
            Copy-Limited $Stream $Candidate $ArchiveLimit
        } finally {
            $Stream.Dispose()
        }
    } finally {
        $Zip.Dispose()
    }
    $Reported = & $Candidate version
    if ($LASTEXITCODE -ne 0 -or "$Reported" -notmatch "^acm $([regex]::Escape($Version))( |$)") {
        Fail "the verified executable reported an unexpected version or could not run"
    }
    $Previous = Join-Path $Recovery "current.exe"
    $Backup = Join-Path $InstallDir "acm.old"
    $PreserveBackup = $false
    $SameBytes = $false
    $Unreadable = $false
    if ([IO.File]::Exists($Target)) {
        try {
            $Current = & $Target version 2>$null
            $ProbeExit = $LASTEXITCODE
            $Probe = [regex]::Match("$Current", '^acm ((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-pre\.[1-9][0-9]*)?)( |$)')
            $Unreadable = $ProbeExit -ne 0 -or -not $Probe.Success
            $SameVersion = -not $Unreadable -and $Probe.Groups[1].Value -ceq $Version
            $SameBytes = $SameVersion -and ((Get-FileHash -Algorithm SHA256 -LiteralPath $Target).Hash -eq
                (Get-FileHash -Algorithm SHA256 -LiteralPath $Candidate).Hash)
        } catch {
            $Unreadable = $true
            $SameVersion = $false
            $SameBytes = $false
        }
        $PreserveBackup = $Unreadable -or $SameVersion
        if ($PreserveBackup) {
            $Previous = Join-Path $Recovery "repair.exe"
        }
    }
    if ([IO.File]::Exists($Target) -and -not $SameBytes) {
        $Saved = Join-Path $Stage "previous.exe"
        [IO.File]::Copy($Target, $Saved)
        New-PrivateStateDirectory $Recovery
        [IO.File]::Move($Saved, $Previous)
    }

    if ($Preview) {
        $StateDir = Join-Path $HOME ".acm"
        New-PrivateStateDirectory $StateDir
        $Channel = Join-Path $StateDir "update.json"
        $ChannelTemp = "$Channel.install-$([guid]::NewGuid().ToString('N'))"
        [IO.File]::WriteAllText($ChannelTemp, '{"channel":"pre"}')
    }
    if (-not $SameBytes) { Replace-File $Candidate $Target }
    $LiveVersion = & $Target version
    if ($LASTEXITCODE -ne 0 -or "$LiveVersion" -cnotmatch "^acm $([regex]::Escape($Version))( |$)") {
        Fail "the installed executable failed its version check. Inspect $Recovery"
    }
    if ($Preview) {
        try {
            Replace-File $ChannelTemp $Channel
        } catch {
            if (-not [IO.File]::Exists($Previous)) {
                Fail "could not save the pre channel. The live executable is available"
            }
            try {
                $RestoreCopy = Join-Path $Stage "restore.exe"
                [IO.File]::Copy($Previous, $RestoreCopy)
                Replace-File $RestoreCopy $Target
                [IO.Directory]::Delete($Recovery, $true)
            } catch {
                Fail "could not save the pre channel or finish recovery. Inspect $Recovery"
            }
            Fail "could not save the pre channel. The previous installation was restored"
        }
    }
    if ([IO.File]::Exists($Previous)) {
        try {
            if (-not $PreserveBackup) {
                $BackupCandidate = Join-Path $Stage "rollback-copy.exe"
                [IO.File]::Copy($Previous, $BackupCandidate)
                Replace-File $BackupCandidate $Backup
            }
        } catch {
            Fail "installed the new executable but could not publish acm.old. Recover the previous executable from $Previous"
        }
        if ($Unreadable) {
            Write-Warning "Replaced an unreadable executable. Its bytes are in $Previous and acm.old was preserved. See README Rollback to clear recovery."
        } else {
            try { [IO.Directory]::Delete($Recovery, $true) } catch {
                Fail "the executable was installed but recovery remains in $Recovery"
            }
        }
    }

    Write-Host "installed acm $Version to $Target"

    $PathEntries = $env:Path -split ";"
    if ($PathEntries -notcontains $InstallDir) {
        Write-Host "add this directory to PATH if acm is not found:"
        Write-Host "  $InstallDir"
    }
    Offer-Completion $PROFILE.CurrentUserCurrentHost $Target
} finally {
    if ($InstallLock) { $InstallLock.Dispose() }
    if ($Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force -ErrorAction SilentlyContinue }
    if ($ChannelTemp) { Remove-Item -LiteralPath $ChannelTemp -Force -ErrorAction SilentlyContinue }
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
