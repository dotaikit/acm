$ErrorActionPreference = "Stop"

$Repo = if ($env:ACM_REPO) { $env:ACM_REPO } else { "dotaikit/acm" }
$InstallDir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$VersionInput = if ($env:ACM_VERSION) { $env:ACM_VERSION } else { "latest" }
$Preview = $env:ACM_CHANNEL -eq "pre"
$ArchiveLimit = 64MB
$ChecksumLimit = 1MB
$ExpansionLimit = 96MB
$Headers = @{}

if ($env:GITHUB_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GITHUB_TOKEN"
} elseif ($env:GH_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GH_TOKEN"
}

function Fail($Message) {
    throw "acm install: $Message"
}

function Copy-Limited($InputStream, $OutFile, [long]$Limit) {
    $OutputStream = [IO.File]::Open($OutFile, [IO.FileMode]::Create)
    try {
        $Buffer = [byte[]]::new(32768)
        $Total = 0L
        while (($Read = $InputStream.Read($Buffer, 0, $Buffer.Length)) -gt 0) {
            $Total += $Read
            if ($Total -gt $Limit) { Fail "download or expansion exceeds its size limit" }
            $OutputStream.Write($Buffer, 0, $Read)
        }
    } finally {
        $OutputStream.Dispose()
    }
}

function Download([uri]$Url, $OutFile, [long]$Limit) {
    $Origin = $Url.GetLeftPart([UriPartial]::Authority)
    for ($Redirects = 0; $Redirects -le 10; $Redirects++) {
        if ($Url.Scheme -ne "https" -or $Url.UserInfo) { Fail "release downloads require HTTPS" }
        $Request = [Net.HttpWebRequest]::Create($Url)
        $Request.AllowAutoRedirect = $false
        $Request.Timeout = 15000
        $Request.ReadWriteTimeout = 10000
        if ($Headers.ContainsKey("Authorization") -and $Url.GetLeftPart([UriPartial]::Authority) -eq $Origin) {
            $Request.Headers["Authorization"] = $Headers["Authorization"]
        }
        try {
            $Response = $Request.GetResponse()
        } catch {
            Fail "the release download failed"
        }
        try {
            if ([int]$Response.StatusCode -ge 300 -and [int]$Response.StatusCode -lt 400 -and $Response.Headers["Location"]) {
                $Url = [uri]::new($Url, $Response.Headers["Location"])
                continue
            }
            if ($Response.ContentLength -gt $Limit) { Fail "download exceeds its size limit" }
            $Stream = $Response.GetResponseStream()
            try {
                Copy-Limited $Stream $OutFile $Limit
            } finally {
                $Stream.Dispose()
            }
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
    $Start.Arguments = "release download $Tag -R $Repo -p $Name --output -"
    $Start.UseShellExecute = $false
    $Start.RedirectStandardOutput = $true
    $Start.RedirectStandardError = $true
    $Native = [Diagnostics.Process]::Start($Start)
    try {
        $Drain = $Native.StandardError.BaseStream.CopyToAsync([IO.Stream]::Null)
        Copy-Limited $Native.StandardOutput.BaseStream $OutFile $Limit
        return $Native.WaitForExit(10000) -and $Native.ExitCode -eq 0
    } finally {
        if (-not $Native.HasExited) { $Native.Kill() }
        $Native.Dispose()
    }
}

function Release-Rank($Tag, $Prerelease) {
    if ($Tag -notmatch '^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.([1-9][0-9]*))?$') { return "" }
    $IsPre = $Matches.ContainsKey(4)
    if ($Prerelease -ne $IsPre) { return "" }
    $Rank = "v"
    foreach ($Index in 1..3) { $Rank += "{0:D6}{1}" -f $Matches[$Index].Length, $Matches[$Index] }
    if ($IsPre) { return $Rank + ("0{0:D6}{1}" -f $Matches[4].Length, $Matches[4]) }
    return $Rank + "1"
}

function Replace-File($Candidate, $Target) {
    if (Test-Path -LiteralPath $Target -PathType Leaf) {
        [IO.File]::Replace($Candidate, $Target, [NullString]::Value)
    } else {
        [IO.File]::Move($Candidate, $Target)
    }
}

function New-PrivateStateDirectory($Path) {
    if (Test-Path -LiteralPath $Path -PathType Container) { return }
    $Private = "$Path.install-$([guid]::NewGuid().ToString('N'))"
    [void][IO.Directory]::CreateDirectory($Private)
    try {
        $Security = [Security.AccessControl.DirectorySecurity]::new()
        $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
        $Security.SetOwner($Identity)
        $Security.SetAccessRuleProtection($true, $false)
        $Rule = [Security.AccessControl.FileSystemAccessRule]::new(
            $Identity, "FullControl", "ContainerInherit, ObjectInherit", "None", "Allow")
        $Security.AddAccessRule($Rule)
        Set-Acl -LiteralPath $Private -AclObject $Security
        [IO.Directory]::Move($Private, $Path)
    } finally {
        if ([IO.Directory]::Exists($Private)) { [IO.Directory]::Delete($Private) }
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

if ($VersionInput -eq "latest" -or [string]::IsNullOrWhiteSpace($VersionInput)) {
    $Api = "https://api.github.com/repos/$Repo/releases"
    if ($Preview) {
        $Tag = ""
        $Best = ""
        for ($Page = 1; $Page -le 3; $Page++) {
            $Releases = Invoke-RestMethod -Headers $Headers -TimeoutSec 15 -Uri "$($Api)?per_page=100&page=$Page"
            foreach ($Release in $Releases) {
                if ($Release.draft) { continue }
                $Rank = Release-Rank $Release.tag_name $Release.prerelease
                if ([string]::CompareOrdinal($Rank, $Best) -gt 0) {
                    $Best = $Rank
                    $Tag = $Release.tag_name
                }
            }
            if ($Releases.Count -lt 100) { break }
        }
        if (-not $Tag) { Fail "no release available on the pre channel" }
    } else {
        try {
            $Release = Invoke-RestMethod -Headers $Headers -TimeoutSec 15 -Uri "$Api/latest"
        } catch {
            Fail "could not fetch a formal release; set ACM_CHANNEL to pre if no formal release exists yet"
        }
        if ($Release.draft -or -not (Release-Rank $Release.tag_name $false)) { Fail "invalid formal release" }
        $Tag = $Release.tag_name
    }
} elseif ($VersionInput.StartsWith("v")) {
    $Tag = $VersionInput
} else {
    $Tag = "v$VersionInput"
}
if ($Tag -notmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-pre\.[1-9][0-9]*)?$') { Fail "invalid release version" }

$Version = $Tag.TrimStart("v")
$Archive = "acm_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("acm-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null
$Stage = $null
$ChannelTemp = $null

try {
    $ArchivePath = Join-Path $Tmp $Archive
    $ChecksumsPath = Join-Path $Tmp "checksums.txt"
    $Gh = Get-Command gh -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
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
        Download "$BaseUrl/checksums.txt" $ChecksumsPath $ChecksumLimit
        Download "$BaseUrl/$Archive" $ArchivePath $ArchiveLimit
    }

    $ChecksumLine = Select-String -Path $ChecksumsPath -Pattern ([regex]::Escape($Archive) + "$") | Select-Object -First 1
    if (-not $ChecksumLine) {
        Fail "checksum for $Archive not found"
    }

    $Expected = ($ChecksumLine.Line -split "\s+")[0].ToLowerInvariant()
    $Actual = (Get-FileHash -Algorithm SHA256 $ArchivePath).Hash.ToLowerInvariant()
    if ($Expected -ne $Actual) {
        Fail "checksum mismatch for $Archive"
    }

    [void][IO.Directory]::CreateDirectory($InstallDir)
    $Target = Join-Path $InstallDir "acm.exe"
    $Stage = Join-Path $InstallDir (".acm-install-" + [guid]::NewGuid().ToString("N"))
    [void][IO.Directory]::CreateDirectory($Stage)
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
    $Previous = Join-Path $Stage "previous.exe"
    if (Test-Path -LiteralPath $Target -PathType Leaf) {
        Copy-Item -LiteralPath $Target -Destination $Previous
    }

    if ($Preview) {
        $StateDir = Join-Path $HOME ".acm"
        New-PrivateStateDirectory $StateDir
        $Channel = Join-Path $StateDir "update.json"
        $ChannelTemp = "$Channel.install-$([guid]::NewGuid().ToString('N'))"
        [IO.File]::WriteAllText($ChannelTemp, '{"channel":"pre"}')
    }
    Replace-File $Candidate $Target
    if ($Preview) {
        try {
            Replace-File $ChannelTemp $Channel
        } catch {
            try {
                if ([IO.File]::Exists($Previous)) { Replace-File $Previous $Target }
                else { [IO.File]::Move($Target, $Candidate) }
            } catch {
                $Stage = $null
                Fail "could not save the pre channel or restore the previous installation; inspect $Previous"
            }
            Fail "could not save the pre channel; the previous installation was restored"
        }
    }
    if ([IO.File]::Exists($Previous)) {
        try {
            Replace-File $Previous (Join-Path $InstallDir "acm.old")
        } catch {
            $Stage = $null
            Fail "installed the new executable but could not publish acm.old; recover the previous executable from $Previous"
        }
    }

    Write-Host "installed acm $Version to $Target"

    $PathEntries = $env:Path -split ";"
    if ($PathEntries -notcontains $InstallDir) {
        Write-Host "add this directory to PATH if acm is not found:"
        Write-Host "  $InstallDir"
    }
} finally {
    if ($Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force -ErrorAction SilentlyContinue }
    if ($ChannelTemp) { Remove-Item -LiteralPath $ChannelTemp -Force -ErrorAction SilentlyContinue }
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
