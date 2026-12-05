$ErrorActionPreference = "Stop"

$Repo = if ($env:ACM_REPO) { $env:ACM_REPO } else { "dotaikit/acm" }
$InstallDir = if ($env:ACM_INSTALL_DIR) { $env:ACM_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$VersionInput = if ($env:ACM_VERSION) { $env:ACM_VERSION } else { "latest" }
$Headers = @{}

if ($env:GITHUB_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GITHUB_TOKEN"
} elseif ($env:GH_TOKEN) {
    $Headers["Authorization"] = "Bearer $env:GH_TOKEN"
}

function Fail($Message) {
    throw "acm install: $Message"
}

function Download($Url, $OutFile) {
    Invoke-WebRequest -UseBasicParsing -Headers $Headers -Uri $Url -OutFile $OutFile
}

$Processor = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($Processor) {
    "AMD64" { $Arch = "amd64" }
    "ARM64" { $Arch = "arm64" }
    default { Fail "unsupported architecture: $Processor" }
}

if ($VersionInput -eq "latest" -or [string]::IsNullOrWhiteSpace($VersionInput)) {
    $Gh = Get-Command gh -ErrorAction SilentlyContinue
    if ($Gh) {
        try {
            $Tag = (& gh release view -R $Repo --json tagName -q .tagName 2>$null).Trim()
        } catch {
            $Tag = $null
        }
    }
    if ([string]::IsNullOrWhiteSpace($Tag)) {
        $Release = Invoke-RestMethod -Headers $Headers -Uri "https://api.github.com/repos/$Repo/releases/latest"
        $Tag = $Release.tag_name
    }
    if ([string]::IsNullOrWhiteSpace($Tag)) {
        Fail "could not resolve latest release for $Repo"
    }
} elseif ($VersionInput.StartsWith("v")) {
    $Tag = $VersionInput
} else {
    $Tag = "v$VersionInput"
}

$Version = $Tag.TrimStart("v")
$Archive = "acm_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("acm-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
    $ArchivePath = Join-Path $Tmp $Archive
    $ChecksumsPath = Join-Path $Tmp "checksums.txt"
    $Gh = Get-Command gh -ErrorAction SilentlyContinue
    $DownloadedWithGh = $false
    if ($Gh) {
        try {
            & gh release download $Tag -R $Repo -p $Archive -p "checksums.txt" -D $Tmp --clobber | Out-Null
            $DownloadedWithGh = $true
        } catch {
            $DownloadedWithGh = $false
        }
    }
    if (-not $DownloadedWithGh) {
        Download "$BaseUrl/$Archive" $ArchivePath
        Download "$BaseUrl/checksums.txt" $ChecksumsPath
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

    Expand-Archive -Force -Path $ArchivePath -DestinationPath $Tmp
    $Binary = Join-Path $Tmp "acm_${Version}_windows_${Arch}\acm.exe"
    if (-not (Test-Path $Binary)) {
        Fail "release archive did not contain acm.exe"
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir "acm.exe"
    $TmpTarget = "$Target.tmp"
    Copy-Item -Force $Binary $TmpTarget
    Move-Item -Force $TmpTarget $Target

    Write-Host "installed acm $Version to $Target"

    $PathEntries = $env:Path -split ";"
    if ($PathEntries -notcontains $InstallDir) {
        Write-Host "add this directory to PATH if acm is not found:"
        Write-Host "  $InstallDir"
    }
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
