#!/usr/bin/env bash
set -euo pipefail
umask 077

work=$(mktemp -d "${RUNNER_TEMP:?}/acm-native.XXXXXXXX")
summary=${GITHUB_STEP_SUMMARY:?}
active=
printf '### macOS native drills\n\n| Check | Result |\n| --- | --- |\n' >> "$summary"
trap 'status=$?; if [ "$status" -ne 0 ] && [ -n "$active" ]; then
  printf "FAIL %s\n" "$active" >&2
  printf "| %s | FAIL |\n" "$active" >> "$summary"
fi' EXIT

start() {
  active=$1
  printf 'RUN  %s\n' "$active"
}

pass() {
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
  "$@" > "$work/command.log" 2>&1 || fail "$label failed"
}

version_is() {
  local binary=$1 expected=$2 reported
  reported=$("$binary" version 2>"$work/version.log") || fail 'acm version failed'
  [ "$reported" = "acm $expected" ] || fail "Expected acm version $expected"
}

start 'Verify the published release inputs'
export HOME="$work/home" TMPDIR="$work/tmp" ACM_INSTALL_DIR="$work/home/standalone"
export ACM_COMPLETION=no ACM_REPO="$GITHUB_REPOSITORY" ACM_VERSION="$ACM_NATIVE_TAG"
export ACM_NATIVE_RELEASE="$work/release"
unset GH_TOKEN GITHUB_TOKEN ACM_CHANNEL
mkdir -p "$HOME" "$TMPDIR"
quiet 'Build the drill helper' go build -o "$work/native" ./deploy/testdata/native
if ! "$work/native" prepare "$work"; then fail 'Release preparation failed'; fi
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
PATH="$work/tamper:$PATH" sh "$ACM_NATIVE_RELEASE/install.sh" > "$work/tamper.log" 2>&1 || status=$?
[ "$status" -eq 1 ] && [ -f "$ACM_NATIVE_RELEASE/tamper-served" ] &&
  grep -Fq 'release signature verification failed' "$work/tamper.log" ||
  fail 'The installer did not reject the supplied manifest at signature verification'
cmp -s "$work/before" "$live" || fail 'The live binary changed'
version_is "$live" "$version"
pass

start 'Run the README Unix binary rollback'
# Supply a retained build even when the selected tag is the first signed release.
mkdir "$work/retained"
quiet 'Build the local rollback executable' go build -ldflags='-X acm/internal/core.Version=0.0.0' -o "$work/retained/acm" ./cmd/acm
cp -p "$work/retained/acm" "$ACM_INSTALL_DIR/acm.old"
export ACM_OFFLINE_POLICY="$work/policy"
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
  printf 'No earlier signed release is eligible. Using the local 0.0.0 fixture for the link swap.\n'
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
