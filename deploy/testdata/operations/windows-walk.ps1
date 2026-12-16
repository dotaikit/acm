$ErrorActionPreference = "Stop"

# Run with Windows PowerShell 5.1 on NTFS. All HTTP inputs are local stand-ins.
$Source = Join-Path $PSScriptRoot "../../.."
$Tokens = $null
$Errors = $null
$Installer = [Management.Automation.Language.Parser]::ParseFile(
    (Join-Path $Source "install.ps1"), [ref]$Tokens, [ref]$Errors)
if ($Errors.Count) { throw ($Errors -join "`n") }
$Functions = @("Fail", "Read-ReleaseMetadata", "Test-SignatureAssets", "Release-Rank",
    "Get-RankedRelease", "Assert-ManagedOwner", "Assert-PrivateExecutable",
    "Download", "Copy-Limited", "Time-Left")
foreach ($Name in $Functions) {
    $Definition = $Installer.Find({
        param($Node)
        $Node -is [Management.Automation.Language.FunctionDefinitionAst] -and $Node.Name -ceq $Name
    }, $true)
    if (-not $Definition) { throw "Missing installer function $Name" }
    Invoke-Expression $Definition.Extent.Text
}

Add-Type -TypeDefinition @'
using System;
using System.IO;
using System.Net;
using System.Text;

public sealed class AcmMetadataResponse : WebResponse {
    private readonly byte[] body = Encoding.UTF8.GetBytes("{\"tag_name\":\"v0.1.0\"}");
    public AcmMetadataResponse(int status) { StatusCode = status; }
    public int StatusCode { get; private set; }
    public override long ContentLength { get { return body.Length; } }
    public override Stream GetResponseStream() { return new MemoryStream(body); }
    public override void Close() {}
}

public sealed class AcmMetadataRequest : WebRequest, IWebRequestCreate {
    public static int Status;
    public bool AllowAutoRedirect { get; set; }
    public string UserAgent { get; set; }
    public string Accept { get; set; }
    public int ReadWriteTimeout { get; set; }
    public override int Timeout { get; set; }
    public override WebHeaderCollection Headers { get; set; }

    public AcmMetadataRequest() { Headers = new WebHeaderCollection(); }
    WebRequest IWebRequestCreate.Create(Uri uri) { return new AcmMetadataRequest(); }
    public override WebResponse GetResponse() {
        if (AllowAutoRedirect || Accept != "application/vnd.github+json")
            throw new InvalidOperationException("Unexpected release metadata request options");
        var response = new AcmMetadataResponse(Status);
        if (Status == 200) return response;
        throw new WebException("fixture HTTP " + Status, null, WebExceptionStatus.ProtocolError, response);
    }
}
'@

$Tmp = Join-Path ([IO.Path]::GetTempPath()) ("acm-windows-fixture-" + [guid]::NewGuid())
[void][IO.Directory]::CreateDirectory($Tmp)
try {
    $Repo = "fixture/acm"
    $Headers = @{}
    $DownloadDeadline = 3600000
    $Api = "https://api.github.com/repos/$Repo/releases"
    $MetadataLimit = 4MB
    $LatestUrl = "$Api/latest"
    $LatestPath = Join-Path $Tmp "latest.json"
    if (-not [Net.WebRequest]::RegisterPrefix($LatestUrl, [AcmMetadataRequest]::new())) { throw "Could not register the metadata fixture" }
    [AcmMetadataRequest]::Status = 200
    if (-not (Download $LatestUrl $LatestPath $MetadataLimit "application/vnd.github+json" -LatestMetadata)) {
        throw "Installer rejected HTTP 200 for Latest"
    }
    if ((ConvertFrom-Json -InputObject ([IO.File]::ReadAllText($LatestPath))).tag_name -cne "v0.1.0") {
        throw "Installer did not save the Latest response"
    }
    [AcmMetadataRequest]::Status = 404
    if (Download $LatestUrl $LatestPath $MetadataLimit "application/vnd.github+json" -LatestMetadata) {
        throw "Installer treated HTTP 404 as a formal release"
    }
    [AcmMetadataRequest]::Status = 500
    $Refused = $false
    try {
        [void](Download $LatestUrl $LatestPath $MetadataLimit "application/vnd.github+json" -LatestMetadata)
    } catch {
        if ("$_" -notlike "*the release download failed*") { throw }
        $Refused = $true
    }
    if (-not $Refused) { throw "Installer accepted HTTP 500 for Latest" }

    $SignedAssets = @(@{ name = "checksums.txt.sig" }, @{ name = "checksums.txt.sshsig" })
    $FixtureReleases = @(
        @{ tag_name = "v7.0.0-pre.1"; draft = $false; prerelease = $true; assets = @() }
        @{ tag_name = "v6.0.0"; draft = $false; prerelease = $false; assets = @() }
        @{ tag_name = "v5.0.0"; draft = $true; prerelease = $false; assets = $SignedAssets }
        @{ tag_name = "v4.0.0-pre.2"; draft = $false; prerelease = $true; assets = $SignedAssets }
        @{ tag_name = "v3.0.0"; draft = $false; prerelease = $false; assets = $SignedAssets }
    )
    function Download($Url, $Path, $Limit, $Accept) {
        if ($Url -cne "$Api`?per_page=100&page=1") { throw "Unexpected metadata URL: $Url" }
        [IO.File]::WriteAllText($Path, (ConvertTo-Json -InputObject $FixtureReleases -Depth 8))
    }
    if ((Get-RankedRelease $true) -cne "v4.0.0-pre.2") { throw "Unexpected pre candidate" }
    if ((Get-RankedRelease $false) -cne "v3.0.0") { throw "Unexpected stable candidate" }
    $FixtureReleases = @($FixtureReleases[4])
    if ((Get-RankedRelease $false) -cne "v3.0.0") { throw "Unexpected single-entry result" }
    $FixtureReleases = @()
    if ((Get-RankedRelease $true) -ne "") { throw "Unexpected empty-page result" }

    $Binary = Join-Path $Tmp "acm.exe"
    $StagedBinary = Join-Path $Tmp "acm.exe.tmp"
    [IO.File]::WriteAllText($StagedBinary, "fixture executable")
    $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Acl = [Security.AccessControl.FileSecurity]::new()
    $Acl.SetOwner($Identity)
    $Acl.SetAccessRuleProtection($true, $false)
    $Acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($Identity, "FullControl", "Allow"))
    Set-Acl -LiteralPath $StagedBinary -AclObject $Acl
    [IO.File]::Move($StagedBinary, $Binary)
    Assert-PrivateExecutable $Binary
    $Users = [Security.Principal.SecurityIdentifier]::new("S-1-5-32-545")
    $Acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($Users, "WriteData", "Allow"))
    Set-Acl -LiteralPath $Binary -AclObject $Acl
    $Refused = $false
    try {
        Assert-PrivateExecutable $Binary
    } catch {
        if ("$_" -notlike "*grants write access*") { throw }
        $Refused = $true
    }
    if (-not $Refused) { throw "Installer accepted an explicit write grant to Users" }
} finally {
    Remove-Item -LiteralPath $Tmp -Recurse -Force
}
