#!/usr/bin/env bash
set -euo pipefail
umask 077
# Hold the workflow token outside the environment; only the release-list
# query receives it.
gh_token=${GH_TOKEN:-} github_token=${GITHUB_TOKEN:-}
unset GH_TOKEN GITHUB_TOKEN

if ! work=$(mktemp -d "${RUNNER_TEMP:?}/acm-native.XXXXXXXX" 2>/dev/null); then
  printf 'FAIL Could not create the private drill directory\n' >&2
  exit 1
fi
summary=${GITHUB_STEP_SUMMARY:?}
log="$work/command.log"
active=
export ACM_DRILL_ORIGINAL_HOME="${HOME:-}" ACM_DRILL_ORIGINAL_TMPDIR="${TMPDIR:-}"
# Keep the job streams available while capturing every command in a drill.
exec 3>&1 4>&2
if ! printf '### macOS native drills\n\n| Check | Result |\n| --- | --- |\n' 2>/dev/null >> "$summary"; then
  printf 'FAIL Could not write the drill summary\n' >&2
  exit 1
fi

failure_excerpt() {
  ACM_DRILL_WORK="$work" GH_TOKEN="$gh_token" GITHUB_TOKEN="$github_token" LC_ALL=C /usr/bin/awk '
    function redact(line, value, label,    rest, result, at) {
      if (value == "") return line
      rest = line
      while ((at = index(rest, value)) != 0) {
        result = result substr(rest, 1, at - 1) label
        rest = substr(rest, at + length(value))
      }
      return result rest
    }
    BEGIN {
      count = split("ACM_DRILL_WORK GITHUB_WORKSPACE RUNNER_TEMP ACM_DRILL_ORIGINAL_HOME ACM_DRILL_ORIGINAL_TMPDIR HOME TMPDIR RUNNER_TOOL_CACHE GOROOT GOCACHE USER LOGNAME RUNNER_NAME", names)
      for (name in ENVIRON)
        if (toupper(name) ~ /TOKEN|PASSWORD|PASSPHRASE|SECRET|CREDENTIAL|API[_-]?KEY|ACCESS[_-]?KEY|PRIVATE[_-]?KEY|AUTHORIZATION|COOKIE/)
          secrets[name] = ENVIRON[name]
    }
    /-----BEGIN .*PRIVATE KEY-----/ { private_key = 1 }
    private_key {
      if (/-----END .*PRIVATE KEY-----/) private_key = 0
      next
    }
    /[^[:space:]]/ {
      if (printed == 200) {
        print "  | Further command output omitted"
        exit
      }
      line = $0
      gsub(/\033\[[0-?]*[ -\/]*[@-~]/, "", line)
      gsub(/[[:cntrl:]]/, " ", line)
      # Control characters mark replacements until every value is redacted,
      # so a later value such as LOGNAME=runner cannot rewrite a placeholder.
      for (name in secrets) line = redact(line, secrets[name], "\002")
      gsub(/([Hh][Tt][Tt][Pp][Ss]?|[Ff][Ii][Ll][Ee]):\/\/[^[:space:]]+/, "\003", line)
      for (i = 1; i <= count; i++) {
        path = ENVIRON[names[i]]
        if (path ~ /^\/var\//) line = redact(line, "/private" path, "\001")
        line = redact(line, path, "\001")
      }
      gsub(/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z][A-Za-z]+/, "\004", line)
      line = redact(redact(redact(redact(line, "\001", "[runner]"), "\002", "[redacted]"), "\003", "[URL]"), "\004", "[email]")
      if (tolower(line) ~ /(token|password|passphrase|secret|credential|api[_-]?key|access[_-]?key|private[_-]?key|authorization|cookie)["\047]?[[:space:]]*[:=]|(^|[^[:alnum:]_])(bearer|basic)[[:space:]]+[^[:space:]]|(^|[^[:alnum:]_])(gh[pousr]_|github_pat_|sk-|xox[baprs]-|aiza|eyj)[a-z0-9_.-]+/)
        line = "[credential data redacted]"
      if (length(line) > 1000) line = substr(line, 1, 1000) " ..."
      print "  | " line
      printed++
    }
  ' "$log"
}

finish() {
  local status=$?
  if [ "$status" -ne 0 ] && [ -n "$active" ]; then
    printf 'FAIL %s\n' "$active" >&4
    failure_excerpt >&4 2>/dev/null || printf '  | Could not read the command log\n' >&4
    printf '| %s | FAIL |\n' "$active" 2>/dev/null >> "$summary" ||
      printf '  | Could not write the drill summary\n' >&4
  fi
}
trap finish EXIT

start() {
  active=$1
  printf 'RUN  %s\n' "$active" >&3
  exec > "$log" 2>&1
}

pass() {
  exec >&3 2>&4
  printf 'PASS %s\n' "$active"
  printf '| %s | %s |\n' "$active" "${1:-PASS}" >> "$summary"
  active=
}

fail() {
  printf '%s\n' "$1" >&2
  exit 1
}

quiet() {
  local label=$1
  shift
  "$@" || fail "$label failed"
}

version_is() {
  "$work/native" version-is "$1" "$2"
}

start 'Verify the published release inputs'
export HOME="$work/home" TMPDIR="$work/tmp" ACM_INSTALL_DIR="$work/home/standalone"
export ACM_COMPLETION=no ACM_REPO="$GITHUB_REPOSITORY" ACM_VERSION="$ACM_NATIVE_TAG"
export ACM_NATIVE_RELEASE="$work/release"
unset ACM_CHANNEL
mkdir -p "$HOME" "$TMPDIR"
quiet 'Build the drill helper' go build -o "$work/native" ./deploy/testdata/native
# Installers stay anonymous.
if ! GH_TOKEN="$gh_token" "$work/native" prepare "$work"; then fail 'Release preparation failed'; fi
quiet 'Extract the README blocks' "$work/native" readme "$work"
version=${ACM_NATIVE_TAG#v}
older=$(cat "$work/older-tag")
pass

start 'Install the pinned release with install.sh'
quiet 'The published Unix installer' sh "$ACM_NATIVE_RELEASE/install.sh"
live="$ACM_INSTALL_DIR/acm"
version_is "$live" "$version"
pass

start 'Refuse the changed manifest and preserve the live binary'
cp -p "$live" "$work/before"
export ACM_NATIVE_REAL_CURL
ACM_NATIVE_REAL_CURL=$(command -v curl)
mkdir "$work/tamper"
cp "$work/native" "$work/tamper/curl"
status=0
PATH="$work/tamper:$PATH" sh "$ACM_NATIVE_RELEASE/install.sh" || status=$?
[ "$status" -eq 1 ] && [ -f "$ACM_NATIVE_RELEASE/tamper-served" ] &&
  grep -Fq 'release signature verification failed' "$log" ||
  fail 'The installer did not reject the supplied manifest at signature verification'
cmp -s "$work/before" "$live" || fail 'The live binary changed'
version_is "$live" "$version"
pass

start 'Run the README Unix binary rollback'
# Supply a retained build even when the selected tag is the first signed release.
mkdir "$work/retained"
quiet 'Build the local rollback executable' go build \
  -ldflags='-X acm/internal/core.Version=0.0.0 -X acm/internal/core.Commit=1111111111111111111111111111111111111111 -X acm/internal/core.BuildDate=2023-11-14T22:13:20Z' \
  -o "$work/retained/acm" ./cmd/acm
cp -p "$work/retained/acm" "$ACM_INSTALL_DIR/acm.old"
quiet 'The extracted README rollback' bash -e -c '. "$1/probe.sh"; . "$1/lock.sh"; . "$1/rollback.sh"' _ "$work"
version_is "$live" 0.0.0
cmp -s "$live" "$ACM_INSTALL_DIR/acm.old" || fail 'Rollback did not promote the retained bytes'
shopt -s nullglob
saved=("$HOME"/acm-rollback.*/acm)
[ "${#saved[@]}" -eq 1 ] && cmp -s "${saved[0]}" "$work/before" || fail 'Rollback did not save the replaced executable'
pass

start 'Install the signed formula from a local Homebrew tap'
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ANALYTICS=1
export HOMEBREW_CACHE="$work/brew-cache" HOMEBREW_LOGS="$work/brew-logs"
tap="$work/homebrew-native"
mkdir -p "$tap/Formula"
cp "$ACM_NATIVE_RELEASE/acm.rb" "$tap/Formula/acm.rb"
quiet 'Initialize the local tap' git -C "$tap" init --initial-branch=main
quiet 'Stage the signed formula' git -C "$tap" add .
quiet 'Commit the local tap contents' git -C "$tap" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm 'Add native drill formula'
quiet 'Register the local tap' brew tap acm-drill/native "$tap"
formula=acm-drill/native/acm
rollback_formula=acm-drill/native/acm-rollback
tap=$(brew --repository acm-drill/native)
brew_bin="$(brew --prefix)/bin"
export PATH="$brew_bin:$PATH"
quiet 'Install the signed formula' brew install "$formula"

check_link() {
  local keg resolved
  keg=$(brew --prefix "$1")
  resolved=$(command -v acm) || fail 'acm did not resolve on PATH'
  [ "$resolved" = "$brew_bin/acm" ] && [ "$resolved" -ef "$keg/bin/acm" ] ||
    fail 'PATH did not resolve to the selected Homebrew keg'
  version_is "$resolved" "$2"
}

check_link "$formula" "$version"
pass

start 'Switch Homebrew to the rollback keg'
rollback_path="$tap/Formula/acm-rollback.rb"
if [ -n "$older" ]; then
  rollback_version=${older#v}
  sed 's/^class Acm < Formula$/class AcmRollback < Formula/' "$work/older/acm.rb" > "$rollback_path"
  rollback_note="PASS ($older)"
else
  printf 'No earlier signed release is eligible. Using the local 0.0.0 fixture for the link swap.\n' >&3
  rollback_version=0.0.0
  quiet 'Archive the local fixture' tar -C "$work/retained" -czf "$work/rollback.tar.gz" acm
  digest=$(shasum -a 256 "$work/rollback.tar.gz")
  cat > "$rollback_path" <<FORMULA
class AcmRollback < Formula
  desc "Local executable for the acm rollback drill"
  homepage "https://example.invalid"
  url "file://$work/rollback.tar.gz"
  version "0.0.0"
  sha256 "${digest%% *}"

  def install
    bin.install "acm"
  end
end
FORMULA
  rollback_note='PASS (local fixture)'
fi
quiet 'Stage the rollback keg' brew install --skip-link "$rollback_formula"
quiet 'Unlink the current keg' brew unlink "$formula"
quiet 'Link the rollback keg' brew link "$rollback_formula"
check_link "$rollback_formula" "$rollback_version"
pass "$rollback_note"

start 'Restore the original Homebrew link'
quiet 'Unlink the rollback keg' brew unlink "$rollback_formula"
quiet 'Relink the original keg' brew link "$formula"
check_link "$formula" "$version"
pass
