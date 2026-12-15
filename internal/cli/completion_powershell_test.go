package cli

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestInstallPowerShellCompletion(t *testing.T) {
	installer := string(mustReadCLI(t, filepath.Join("..", "..", "install.ps1")))
	readme := string(mustReadCLI(t, filepath.Join("..", "..", "README.md")))
	uninstall := sectionCode(t, readme, "### Remove installer-managed tab completion", "powershell")
	crlfReadme := strings.ReplaceAll(strings.ReplaceAll(readme, "\r\n", "\n"), "\n", "\r\n")
	if got := sectionCode(t, crlfReadme, "### Remove installer-managed tab completion", "powershell"); got != uninstall {
		t.Fatal("CRLF changed the extracted PowerShell example")
	}
	_, functions, found := strings.Cut(installer, "function Replace-File")
	functions, _, closed := strings.Cut(functions, "function New-PrivateStateDirectory")
	if !found || !closed {
		t.Fatal("cannot find the PowerShell completion helpers")
	}
	functions = "function Fail($Message) { throw $Message }\nfunction Replace-File" + functions
	if shell, err := exec.LookPath("pwsh"); err == nil {
		testPowerShellProfile(t, shell, functions, uninstall)
		return
	}

	t.Log("pwsh is absent; using a profile and prompt stand-in for the installer contract")
	for _, statement := range []string{
		"Offer-Completion $PROFILE.CurrentUserCurrentHost $Target",
		"$Answer = $env:ACM_COMPLETION",
		"[Console]::IsInputRedirected",
		"Read-Host \"Add tab completion to $Path? [y/N]\"",
		"$Item.LinkType -ne 'SymbolicLink'",
		"Join-Path $Item.DirectoryName $Link",
		"[IO.FileMode]::CreateNew",
		"Replace-File $Temp $Path",
		"Write-Warning \"Could not update $Path. $Manual\"",
		"completion powershell | Out-String | Invoke-Expression",
	} {
		if !strings.Contains(installer, statement) {
			t.Errorf("PowerShell installer lacks %q", statement)
		}
	}
	if !strings.Contains(uninstall, "$PROFILE.CurrentUserCurrentHost") ||
		!strings.Contains(uninstall, "$encoding = $r.CurrentEncoding") ||
		!strings.Contains(uninstall, "[IO.File]::WriteAllText($p, $clean, $encoding)") {
		t.Fatal("README uninstall is missing the profile or the encoding-preserving write")
	}
	begin := powerShellString(t, functions, "Begin")
	end := powerShellString(t, functions, "End")
	if begin != completionBegin || end != completionEnd ||
		!strings.Contains(uninstall, begin) || !strings.Contains(uninstall, end) {
		t.Fatal("PowerShell installer and uninstaller markers differ")
	}
	seen := regexp.MustCompile(powerShellMatch(t, functions, "Text", "-cmatch"))
	remove := regexp.MustCompile(powerShellMatch(t, uninstall, "text", "-creplace"))
	answerRule := regexp.MustCompile(`\$Answer -in @\('([^']+)', '([^']+)'\)`).FindStringSubmatch(functions)
	if len(answerRule) != 3 {
		t.Fatal("PowerShell installer has no affirmative answer rule")
	}
	for _, test := range []struct {
		answer string
		yes    bool
	}{{"yes", true}, {"y", true}, {"Y", true}, {"no", false}, {"", false}, {"other", false}} {
		affirmative := strings.EqualFold(test.answer, answerRule[1]) || strings.EqualFold(test.answer, answerRule[2])
		if affirmative != test.yes {
			t.Errorf("PowerShell answer %q gives %t", test.answer, affirmative)
		}
	}
	for _, original := range []string{"", "# keep\r\n", "# keep\xff\r", "# keep\n"} {
		prefix, suffix := "", "\r\n"
		if original != "" && !strings.HasSuffix(original, "\n") {
			prefix, suffix = "\r\n", ""
		}
		block := begin + "\r\n& 'bin/acm.exe' completion powershell | Out-String | Invoke-Expression\r\n" + end + suffix
		profile := original + prefix + block
		if seen.MatchString(original) || !seen.MatchString(profile) {
			t.Fatalf("the installer does not identify the marker exactly: %q", profile)
		}
		if got, want := remove.ReplaceAllString(profile, ""), original+prefix; got != want {
			t.Errorf("README pattern changed profile bytes: %q != %q", got, want)
		}
	}
}

func TestPowerShellCompletionRemovalPreservesEncoding(t *testing.T) {
	shell := requireCompletionTool(t, "pwsh")
	readme := string(mustReadCLI(t, filepath.Join("..", "..", "README.md")))
	uninstall := sectionCode(t, readme, "### Remove installer-managed tab completion", "powershell")
	for _, test := range []struct {
		name   string
		encode func(string) []byte
	}{
		{"UTF-8", func(s string) []byte { return []byte(s) }},
		{"UTF-8 BOM", func(s string) []byte { return append([]byte{0xef, 0xbb, 0xbf}, s...) }},
		{"UTF-16 LE", func(s string) []byte { return encodeProfileUTF16(s, binary.LittleEndian) }},
		{"UTF-16 BE", func(s string) []byte { return encodeProfileUTF16(s, binary.BigEndian) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			profile := filepath.Join(home, "profile.ps1")
			before := "# café\r\n" + completionBegin + " (another comment)\n"
			after := "# résumé 🎵 漢字\r\n"
			block := completionBegin + "\r\nacm completion powershell\r\n" + completionEnd + "\r\n"
			mustWriteFile(t, profile, string(test.encode(before+block+after)), 0o600)
			runPowerShellRemoval(t, shell, uninstall, home, profile)
			if got, want := mustReadCLI(t, profile), test.encode(before+after); !bytes.Equal(got, want) {
				t.Errorf("profile bytes after removal: %x, want %x", got, want)
			}
		})
	}
}

func TestPowerShellWritableAncestorWarningContract(t *testing.T) {
	// A Windows checkout may convert install.ps1 to CRLF; compare logical lines.
	installer := strings.ReplaceAll(string(mustReadCLI(t, filepath.Join("..", "..", "install.ps1"))), "\r\n", "\n")
	t.Log("checking the PowerShell ACL warning with a source-level stand-in")
	_, helpers, found := strings.Cut(installer, "function Read-AncestorAccessRules")
	helpers, _, closed := strings.Cut(helpers, "Add-Type -AssemblyName")
	if !found || !closed {
		t.Fatal("cannot locate the PowerShell ACL audit")
	}
	for _, statement := range []string{
		"Get-Acl -LiteralPath $Path -ErrorAction Stop",
		"} catch {\n            Write-Warning \"Could not inspect the ACL",
		"$Cache[$Path] = @()",
		"if (-not $AncestorRule.IsInherited",
		"$AncestorRule.IdentityReference.Value -eq $Rule.IdentityReference.Value",
		"::ContainerInherit",
		"return $Parent",
		"$Origin = Find-InheritedGrantOrigin $Directory $Rule $Write $ACLCache",
		"Get-Item -LiteralPath $Directory -Force -ErrorAction Stop",
		"} catch [System.Management.Automation.ItemNotFoundException] {\n            continue\n        } catch {\n            Write-Warning",
		"$Quoted = $Origin.Replace",
		"icacls '$Quoted' /remove:g '*$Trustee'",
	} {
		if !strings.Contains(helpers, statement) {
			t.Errorf("ACL audit lacks %q", statement)
		}
	}
	if strings.Contains(helpers, "[IO.Directory]::Exists($Directory)") {
		t.Fatal("the ancestor audit must distinguish a missing directory from an access failure")
	}
	if strings.Contains(helpers, "chmod") || !strings.Contains(installer, "Warn-WritableAncestors $InstallDir") {
		t.Fatal("the installer must invoke the audit with Windows permission guidance")
	}
}

func encodeProfileUTF16(s string, order binary.ByteOrder) []byte {
	units := append([]uint16{0xfeff}, utf16.Encode([]rune(s))...)
	data := make([]byte, len(units)*2)
	for i, unit := range units {
		order.PutUint16(data[2*i:], unit)
	}
	return data
}

func runPowerShellRemoval(t *testing.T, shell, uninstall, home, profile string) {
	t.Helper()
	// Route the documented command to the disposable CurrentUserCurrentHost fixture.
	pathLiteral := "'" + strings.ReplaceAll(profile, "'", "''") + "'"
	command := strings.ReplaceAll(uninstall, "$PROFILE.CurrentUserCurrentHost", pathLiteral)
	runCompletionFixture(t, home, filepath.Join(home, "bin", "acm"), shell, "-NoProfile", "-NonInteractive", "-Command", command)
}

func powerShellString(t *testing.T, source, variable string) string {
	t.Helper()
	match := regexp.MustCompile(`\$` + variable + ` = '([^']+)'`).FindStringSubmatch(source)
	if len(match) != 2 {
		t.Fatalf("PowerShell helper has no %s string", variable)
	}
	return match[1]
}

func powerShellMatch(t *testing.T, source, variable, operator string) string {
	t.Helper()
	pattern := regexp.MustCompile(`\$` + variable + " " + operator + ` '([^']+)'`).FindStringSubmatch(source)
	if len(pattern) != 2 {
		t.Fatalf("PowerShell helper has no %s %s pattern", variable, operator)
	}
	return pattern[1]
}

func testPowerShellProfile(t *testing.T, shell, functions, uninstall string) {
	t.Helper()
	home := t.TempDir()
	target := filepath.Join(home, "bin with 'quotes'", "acm.exe")
	rc := filepath.Join(home, "Microsoft.PowerShell_profile.ps1")
	linked := filepath.Join(home, "profile-target.ps1")
	original := []byte{0xff, 0xfe, '#', 0, ' ', 0, 'a', 0}
	mustWriteFile(t, linked, string(original), 0o640)
	makeTestSymlink(t, "profile-target.ps1", rc)
	script := filepath.Join(home, "installer-fixture.ps1")
	mustWriteFile(t, script, "param($ProfilePath, $BinaryPath, $Answer)\n$ErrorActionPreference='Stop'\n"+functions+
		"\n$env:ACM_COMPLETION = $Answer\nOffer-Completion $ProfilePath $BinaryPath\n", 0o600)
	run := func(path, answer string) string {
		return runCompletionFixture(t, home, target, shell, "-NoProfile", "-NonInteractive", "-File", script, path, target, answer)
	}
	if out := run(rc, ""); !strings.Contains(out, "Add this line to") {
		t.Fatalf("noninteractive PowerShell omitted manual line: %q", out)
	}
	run(rc, "no")
	if !bytes.Equal(mustReadCLI(t, linked), original) {
		t.Fatal("PowerShell wrote the profile without consent")
	}
	run(rc, "yes")
	installed := mustReadCLI(t, linked)
	if !bytes.HasPrefix(installed, original) || bytes.Equal(installed, original) {
		t.Fatal("PowerShell failed to append the block to the existing file")
	}
	if info, err := os.Lstat(rc); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("PowerShell replaced the profile symlink: %v", err)
	}
	run(rc, "yes")
	if !bytes.Equal(mustReadCLI(t, linked), installed) {
		t.Fatal("PowerShell appended the block twice")
	}
	runPowerShellRemoval(t, shell, uninstall, home, rc)
	if got, want := mustReadCLI(t, linked), append(original, '\r', 0, '\n', 0); !bytes.Equal(got, want) {
		t.Fatalf("PowerShell uninstall changed original bytes beyond the final newline: %x, want %x", got, want)
	}
	blocked := filepath.Join(home, "directory-profile")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if out := run(blocked, "yes"); !strings.Contains(out, "Could not update") || !strings.Contains(out, "completion powershell") {
		t.Fatalf("PowerShell failed to warn with the manual line: %q", out)
	}
}
