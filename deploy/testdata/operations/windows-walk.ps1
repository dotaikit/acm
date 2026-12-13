$ErrorActionPreference = "Stop"

# Run with Windows PowerShell 5.1 on NTFS. All HTTP inputs are local stand-ins.
$Source = Join-Path $PSScriptRoot "../../.."
$Tokens = $null
$Errors = $null
$Installer = [Management.Automation.Language.Parser]::ParseFile(
    (Join-Path $Source "install.ps1"), [ref]$Tokens, [ref]$Errors)
if ($Errors.Count) { throw ($Errors -join "`n") }
$Functions = @("Fail", "Read-ReleaseMetadata", "Test-SignatureAssets", "Release-Rank",
    "Get-RankedRelease", "Assert-ManagedOwner", "Assert-PrivateExecutable", "Read-WithdrawalPolicy",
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

public sealed class AcmPolicyResponse : WebResponse {
    private readonly byte[] body = Encoding.UTF8.GetBytes("v0.1.0\n");
    public AcmPolicyResponse(int status) { StatusCode = status; }
    public int StatusCode { get; private set; }
    public override long ContentLength { get { return body.Length; } }
    public override Stream GetResponseStream() { return new MemoryStream(body); }
    public override void Close() {}
}

public sealed class AcmPolicyRequest : WebRequest, IWebRequestCreate {
    public static int Status;
    public bool AllowAutoRedirect { get; set; }
    public string UserAgent { get; set; }
    public string Accept { get; set; }
    public int ReadWriteTimeout { get; set; }
    public override int Timeout { get; set; }
    public override WebHeaderCollection Headers { get; set; }

    public AcmPolicyRequest() { Headers = new WebHeaderCollection(); }
    WebRequest IWebRequestCreate.Create(Uri uri) { return new AcmPolicyRequest(); }
    public override WebResponse GetResponse() {
        if (AllowAutoRedirect || Accept != "application/vnd.github.raw+json" || Headers["Cache-Control"] != "no-cache")
            throw new InvalidOperationException("Unexpected policy request options");
        var response = new AcmPolicyResponse(Status);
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
    $PolicyUrl = "https://api.github.com/repos/$Repo/contents/deploy/withdrawn-versions.txt"
    if (-not [Net.WebRequest]::RegisterPrefix($PolicyUrl, [AcmPolicyRequest]::new())) { throw "Could not register policy fixture" }
    [AcmPolicyRequest]::Status = 200
    if (-not (Read-WithdrawalPolicy).ContainsKey("v0.1.0")) { throw "Installer missed the fixture withdrawal" }
    [AcmPolicyRequest]::Status = 404
    if ((Read-WithdrawalPolicy).Count -ne 0) { throw "Installer did not clear its policy after HTTP 404" }
    [AcmPolicyRequest]::Status = 500
    $Refused = $false
    try {
        [void](Read-WithdrawalPolicy)
    } catch {
        if ("$_" -notlike "*the release download failed*") { throw }
        $Refused = $true
    }
    if (-not $Refused) { throw "Installer accepted policy HTTP 500" }

    $Api = "https://api.github.com/repos/$Repo/releases"
    $MetadataLimit = 4MB
    $Withdrawn = @{ "v6.0.0" = $true }
    $SignedAssets = @(@{ name = "checksums.txt.sig" }, @{ name = "checksums.txt.sshsig" })
    $Page = @(
        @{ tag_name = "v7.0.0-pre.1"; draft = $false; prerelease = $true; assets = @() }
        @{ tag_name = "v6.0.0"; draft = $false; prerelease = $false; assets = $SignedAssets }
        @{ tag_name = "v5.0.0"; draft = $true; prerelease = $false; assets = $SignedAssets }
        @{ tag_name = "v4.0.0-pre.2"; draft = $false; prerelease = $true; assets = $SignedAssets }
        @{ tag_name = "v3.0.0"; draft = $false; prerelease = $false; assets = $SignedAssets }
    )
    function Download($Url, $Path, $Limit, $Accept) {
        if ($Url -cne "$Api`?per_page=100&page=1") { throw "Unexpected metadata URL: $Url" }
        [IO.File]::WriteAllText($Path, (ConvertTo-Json -InputObject $Page -Depth 8))
    }
    if ((Get-RankedRelease $true) -cne "v4.0.0-pre.2") { throw "Unexpected pre candidate" }
    if ((Get-RankedRelease $false) -cne "v3.0.0") { throw "Unexpected stable candidate" }
    $Page = @($Page[4])
    if ((Get-RankedRelease $false) -cne "v3.0.0") { throw "Unexpected single-entry result" }
    $Page = @()
    if ((Get-RankedRelease $true) -ne "") { throw "Unexpected empty-page result" }

    $Binary = Join-Path $Tmp "acm.exe"
    [IO.File]::WriteAllText($Binary, "fixture executable")
    $Identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $Acl = [Security.AccessControl.FileSecurity]::new()
    $Acl.SetOwner($Identity)
    $Acl.SetAccessRuleProtection($true, $false)
    $Acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($Identity, "FullControl", "Allow"))
    Set-Acl -LiteralPath $Binary -AclObject $Acl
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

    $Readme = [IO.File]::ReadAllText((Join-Path $Source "README.md"))
    $Blocks = [regex]::Matches($Readme, '(?ms)^```powershell\r?\n(.*?)^```')
    $Helpers = $Blocks | Where-Object { $_.Groups[1].Value.Contains("function Assert-AcmNotWithdrawn") }
    $Rollback = $Blocks | Where-Object { $_.Groups[1].Value.Contains('scoop install .\acm-rollback.json') }
    Invoke-Expression $Helpers.Groups[1].Value
    function Assert-AcmSignedAsset($Tag, $Asset) {
        if ($Tag -cne "v0.1.0" -or $Asset -cne "scoop-acm.json") { throw "Unexpected signed asset request" }
    }
    function Invoke-WebRequest {
        if ($PolicyStatus -ne 200) {
            throw [Net.WebException]::new("fixture HTTP $PolicyStatus", $null,
                [Net.WebExceptionStatus]::ProtocolError, [AcmPolicyResponse]::new($PolicyStatus))
        }
        return @{ StatusCode = 200; RawContentLength = 7; Content = "v0.1.0`n" }
    }
    $PolicyStatus = 404
    Assert-AcmNotWithdrawn "v0.1.0"
    $PolicyStatus = 500
    $Refused = $false
    try {
        Assert-AcmNotWithdrawn "v0.1.0"
    } catch {
        if ("$_" -notlike "*fixture HTTP 500*") { throw }
        $Refused = $true
    }
    if (-not $Refused) { throw "README accepted policy HTTP 500" }
    $PolicyStatus = 200
    function scoop { throw "A withdrawn release reached Scoop" }
    Push-Location $Tmp
    try {
        [IO.File]::WriteAllText((Join-Path $Tmp "scoop-acm.json"), '{"version":"0.1.0","bin":"acm.exe"}')
        $Refused = $false
        try {
            Invoke-Expression $Rollback.Groups[1].Value
        } catch {
            if ("$_" -notlike "*Release v0.1.0 was withdrawn*") { throw }
            $Refused = $true
        }
        if (-not $Refused) { throw "Scoop rollback accepted a withdrawn release" }
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item -LiteralPath $Tmp -Recurse -Force
}
