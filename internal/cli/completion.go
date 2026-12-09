package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

var completionShells = [...]string{"bash", "zsh", "fish", "powershell"}

const completionHelp = `Add the load line for your shell to its startup file:

  Bash (~/.bashrc)             source <(acm completion bash)
  Zsh (~/.zshrc)               source <(acm completion zsh)
  Fish (config.fish)           acm completion fish | source
  PowerShell ($PROFILE)        acm completion powershell | Out-String | Invoke-Expression`

func runCompletion(stdout, stderr io.Writer, _ Options, call *parsed) int {
	shell := call.arg(0)
	if !slices.Contains(completionShells[:], shell) {
		writeUsageError(stderr, call.node, fmt.Sprintf("unsupported shell %q", shell))
		return 2
	}
	binary, err := os.Executable()
	if err != nil {
		binary = "acm"
	}
	fmt.Fprint(stdout, completionScript(shell, binary))
	return 0
}

func completionScript(shell, binary string) string {
	quoted := "'" + strings.ReplaceAll(binary, "'", "'\\''") + "'"
	switch shell {
	case "bash":
		return strings.ReplaceAll(bashCompletion, "@ACM@", quoted)
	case "zsh":
		return strings.ReplaceAll(zshCompletion, "@ACM@", quoted)
	case "fish":
		quoted = "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(binary) + "'"
		return strings.ReplaceAll(fishCompletion, "@ACM@", quoted)
	case "powershell":
		quoted = "'" + strings.ReplaceAll(binary, "'", "''") + "'"
		return strings.ReplaceAll(powershellCompletion, "@ACM@", quoted)
	}
	return ""
}

const bashCompletion = `_acm_unquote() {
  local word=$1 quote= char i
  REPLY=
  for ((i=0; i<${#word}; i++)); do
    char=${word:i:1}
    case $quote:$char in
      ":'"|':"') quote=$char ;;
      "':'"|'":"') quote= ;;
      ':\'|'":\')
        if (( i + 1 < ${#word} )); then
          char=${word:i+1:1}
          case $quote:$char in
            :*|'":$'|'":'$'\x60'|'":"'|'":\') ((++i)); REPLY+=$char ;;
            *) REPLY+='\' ;;
          esac
        fi ;;
      *) REPLY+=$char ;;
    esac
  done
}

_acm_complete() {
  local -a args
  local i word next line name split= REPLY
  args=()
  COMPREPLY=()
  for ((i=1; i<=COMP_CWORD; i++)); do
    _acm_unquote "${COMP_WORDS[i]-}"
    word=$REPLY
    # Bash normally splits a long assignment around '=' in COMP_WORDS.
    if [[ $word == --* && $word != *=* && ${COMP_WORDS[i+1]-} == = ]] && ((i < COMP_CWORD)); then
      ((++i))
      word+='='
      if (( i < COMP_CWORD )); then
        ((++i))
        _acm_unquote "${COMP_WORDS[i]-}"
        word+=$REPLY
      fi
      split=${word%%=*}=
    else
      split=
    fi
    args+=("$word")
  done
  while IFS= read -r line; do
    case $line in
      :0)
        word=${args[${#args[@]}-1]}
        next=
        if [[ $word == --*=* ]]; then
          next=${word%%=*}=
          word=${word#*=}
        fi
        while IFS= read -r name; do
          COMPREPLY+=("${next#"$split"}$name")
        done < <(compgen -f -- "$word") ;;
      :4) ;;
      *)
        name=${line%%$'\t'*}
        COMPREPLY+=("${name#"$split"}") ;;
    esac
  done < <(command @ACM@ __complete "${args[@]}" 2>/dev/null)
}

complete -o filenames -F _acm_complete acm
`

const zshCompletion = `_acm_complete() {
  local -a args lines names descriptions
  local line name description i
  for ((i=2; i<CURRENT; i++)); do
    args+=("${(Q)words[i]}")
  done
  args+=("${(Q)PREFIX}")
  lines=("${(@f)$(command @ACM@ __complete "${args[@]}" 2>/dev/null)}")
  for line in "${lines[@]}"; do
    case $line in
      :0)
        compset -P '--*='
        _files
        return ;;
      :4|'') continue ;;
    esac
    name=${line%%$'\t'*}
    description=${line#*$'\t'}
    if [[ $description == "$line" ]]; then
      descriptions+=("$name")
    else
      descriptions+=("$name -- $description")
    fi
    names+=("$name")
  done
  (( ${#names} )) && compadd -d descriptions -- "${names[@]}"
}
if (( ! ${+functions[compdef]} )); then
  autoload -Uz compinit
  compinit -i -D
fi
compdef _acm_complete acm
`

const fishCompletion = `function __acm_complete
    set -l words (commandline -opc)
    set -l current (commandline -ct | string collect --allow-empty)
    set -l value (string unescape -- "$current" | string collect --allow-empty)
    if test -n "$current"; and test -z "$value"
        set value (string replace -r '^["\x27]' '' -- "$current")
    end
    set -l lines (command @ACM@ __complete $words[2..-1] "$value" 2>/dev/null)
    for line in $lines
        switch "$line"
            case :0
                if string match -q -- '--*=*' "$current"
                    set -l assignment (string split -m 1 '=' -- "$current")
                    for path in (__fish_complete_path "$assignment[2]")
                        printf '%s=%s\n' "$assignment[1]" "$path"
                    end
                else
                    __fish_complete_path "$current"
                end
            case :4
            case '*'
                printf '%s\n' "$line"
        end
    end
end
complete -c acm -f -a '(__acm_complete)'
`

const powershellCompletion = `Register-ArgumentCompleter -Native -CommandName acm, acm.exe -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $words = @('__complete')
    foreach ($element in ($commandAst.CommandElements | Select-Object -Skip 1)) {
        if ($element.Extent.EndOffset -ge $cursorPosition) { break }
        if ($element -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $words += $element.Value
        } else {
            $words += $element.Extent.Text
        }
    }
    $value = $wordToComplete
    if ($value -match "^'") {
        $value = ($value -replace "^'|'$", '') -replace "''", "'"
    } elseif ($value -match '^"') {
        $value = ($value -replace '^"|"$', '') -replace '\x60(.)', '$1'
    } else {
        $value = $value -replace '\x60(.)', '$1'
    }
    $words += [string]$value

    # Quote native argv explicitly so Windows PowerShell also passes empty
    # words, quotes and trailing backslashes. Decode acm's output as UTF-8.
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = @ACM@
    $start.Arguments = ($words | ForEach-Object {
        '"' + ($_ -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1') + '"'
    }) -join ' '
    $start.UseShellExecute = $false
    $start.RedirectStandardOutput = $true
    $start.StandardOutputEncoding = [Text.Encoding]::UTF8
    try {
        $process = [Diagnostics.Process]::Start($start)
        try {
            $lines = $process.StandardOutput.ReadToEnd() -split '\r?\n'
        } finally {
            $process.Dispose()
        }
    } catch { return }

    # An empty string prevents PowerShell's default filename fallback.
    if ($lines[0] -eq ':4') { return '' }
    foreach ($line in $lines) {
        if ($line -eq ':0') {
            if ($value -match '^(--[^=]+=)(.*)$') {
                $prefix, $path = $Matches[1], $Matches[2]
                foreach ($file in [System.Management.Automation.CompletionCompleters]::CompleteFilename($path)) {
                    [System.Management.Automation.CompletionResult]::new(
                        $prefix + $file.CompletionText, $file.ListItemText, $file.ResultType, $file.ToolTip)
                }
            } else {
                [System.Management.Automation.CompletionCompleters]::CompleteFilename($value)
            }
            continue
        }
        if (!$line -or $line -eq ':4') { continue }
        $name, $description = $line -split '\t', 2
        if (!$description) { $description = $name }
        $text = if ($name -match '^[\p{L}\p{N}_.=+-]+$') { $name } else { "'" + $name.Replace("'", "''") + "'" }
        [System.Management.Automation.CompletionResult]::new($text, $name, 'ParameterValue', $description)
    }
}
`
