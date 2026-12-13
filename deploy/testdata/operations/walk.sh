#!/usr/bin/env bash
set -euo pipefail
unset GH_TOKEN GITHUB_TOKEN HTTPS_PROXY HTTP_PROXY ALL_PROXY https_proxy http_proxy all_proxy NO_PROXY no_proxy
export GOTOOLCHAIN=local GOPROXY=off
work=$(mktemp -d /tmp/r25-walk.XXXXXXXX)
export FIXTURE_ROOT="$work" HOME="$work/home"
export PATH="$HOME/.local/bin:/usr/bin:/bin:/usr/local/go/bin" ACM_COMPLETION=no
mkdir -p "$HOME" "$work/no-formal-home" "$work/direct-home"
export FIXTURES="$PWD/deploy/testdata/operations"
source "$FIXTURES/fixture-signer.sh"

expect() {
  wanted=$1
  shift
  printf '\n$ %s\n' "$*"
  if "$@"; then actual=0; else actual=$?; fi
  printf 'exit %s (expected %s)\n' "$actual" "$wanted"
  test "$actual" = "$wanted"
}
check_file() {
  grep -Fx "$1" "$2"
}
refuse() {
  local message=$1
  shift
  expect 1 "$@" > "$work/refusal" 2>&1
  cat "$work/refusal"
  grep -Fq "$message" "$work/refusal"
}
block() {
  awk -v key="$1" '
    /^\x60\x60\x60/ {
      if (open) {
        if (found) { for (i=1;i<=count;i++) print lines[i]; exit }
        open=0; found=0; count=0; next
      }
      open=1; next
    }
    open {lines[++count]=$0; if (index($0,key)) found=1}
    ' README.md
}

go build -buildvcs=false -o "$work/release-sign" ./deploy/release-sign
signer=$("$work/release-sign" keygen -private "$work/fixture.key" -public "$work/fixture.pub")
"$work/release-sign" keygen -private "$work/other.key" -public "$work/other.pub" > /dev/null
write_fixture_installer install.sh "$work/install.sh" "$signer"
printf '%s\n' "$signer" > "$work/allowed_signers"
fixture_key=$(cat "$work/fixture.pub")
printf '\n$ build three Linux fixture releases (go build -buildvcs=false -ldflags ... ./cmd/acm)\n'
for version in 0.1.0 0.2.0 0.3.0-pre.1; do
  mkdir -p "$work/$version"
  go build -buildvcs=false -ldflags="-X acm/internal/core.Version=$version -X acm/internal/releaseauth.publicKey=$fixture_key" -o "$work/$version/acm" ./cmd/acm
  (
    cd "$work/$version"
    archive="acm_${version}_linux_amd64.tar.gz"
    mkdir "${archive%.tar.gz}"
    cp acm "${archive%.tar.gz}/"
    tar -czf "$archive" "${archive%.tar.gz}"
    { printf '# acm-version v%s\n' "$version"; sha256sum "$archive"; } > checksums.txt
    ACM_SIGNING_KEY=$(cat "$work/fixture.key") "$work/release-sign" sign -public "$work/fixture.pub" -sums checksums.txt
    cp checksums.txt other-checksums.txt
    ACM_SIGNING_KEY=$(cat "$work/other.key") "$work/release-sign" sign -public "$work/other.pub" -sums other-checksums.txt
    sed '1c# acm-version v0.0.0' checksums.txt > wrong-version.txt
    ACM_SIGNING_KEY=$(cat "$work/fixture.key") "$work/release-sign" sign -public "$work/fixture.pub" -sums wrong-version.txt
    printf '#!/bin/sh\ntouch "$HOME/candidate-ran"\nprintf "acm %s\n"\n' "$version" > "${archive%.tar.gz}/acm"
    tar -czf substituted.tar.gz "${archive%.tar.gz}"
    digest=$(sha256sum substituted.tar.gz | cut -d' ' -f1)
    printf '# acm-version v%s\n%s  %s\n' "$version" "$digest" "$archive" > substituted.txt
  )
done
printf 'exit 0\n'

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=acm-fixture \
  -addext 'subjectAltName=DNS:github.com,DNS:api.github.com,DNS:raw.githubusercontent.com' \
  -keyout "$work/key.pem" -out "$work/cert.pem" > "$work/openssl.log" 2>&1
export SSL_CERT_FILE="$work/cert.pem" CURL_CA_BUNDLE="$work/cert.pem"
go build -buildvcs=false -o "$work/server" "$FIXTURES/release-server.go"
"$work/server" "$work" > "$work/requests.log" 2>&1 &
server=$!
trap 'kill "$server" 2>/dev/null || :; printf "\nLoopback HTTPS requests\n"; cat "$work/requests.log"; rm -rf "$work"' EXIT
ready=0
for attempt in $(seq 1 20); do
  if curl -q -fsS https://api.github.com/repos/dotaikit/acm/releases/latest > /dev/null 2>&1; then ready=1; break; fi
  sleep 0.2
done
test "$ready" = 1
block 'main/install.sh' > "$work/bootstrap.sh"
block 'acm_probe()' > "$work/probe.sh"
block 'acm_with_install_lock()' > "$work/lock.sh"
block 'uninstall_acm()' > "$work/uninstall.sh"
block 'rollback_acm()' > "$work/rollback.sh"
block 'brew install dotaikit/tap/acm' > "$work/brew-install.sh"
block 'brew extract --force' > "$work/brew-rollback.sh"
block 'rollback_formula=local/' > "$work/brew-return.sh"
for snippet in bootstrap probe lock uninstall rollback brew-install brew-rollback brew-return; do test -s "$work/$snippet.sh"; done
cat "$work/probe.sh" "$work/lock.sh" "$work/rollback.sh" > "$work/readme-rollback.sh"
cat "$work/probe.sh" "$work/lock.sh" "$work/uninstall.sh" > "$work/readme-uninstall.sh"

echo '## Unix installer and README bootstrap'
expect 0 sh "$work/bootstrap.sh"
expect 0 acm version
expect 0 acm upgrade channel
expect 0 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.2.0"'
printf '%s' unsigned-latest > "$work/mode"
expect 0 env HOME="$work/no-formal-home" ACM_INSTALL_DIR="$work/unsigned-latest" sh "$work/install.sh"
expect 0 cmp "$work/unsigned-latest/acm" "$work/0.1.0/acm"
printf '%s' no-formal > "$work/mode"
expect 1 env HOME="$work/no-formal-home" sh "$work/bootstrap.sh"
expect 0 test ! -e "$work/no-formal-home/.local/bin/acm"
printf '%s' bad-checksum > "$work/mode"
expect 1 env ACM_CHANNEL=pre sh "$work/bootstrap.sh"
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.2.0/acm"
expect 0 test ! -e "$HOME/.acm/update.json"
: > "$work/mode"
expect 0 env ACM_CHANNEL=pre sh "$work/bootstrap.sh"
expect 0 acm version
expect 0 acm upgrade channel
expect 0 check_file '{"channel":"pre"}' "$HOME/.acm/update.json"
expect 0 stat -c '%a %n' "$HOME/.acm/update.json"
expect 0 env ACM_VERSION=0.1.0 sh "$work/bootstrap.sh"
expect 0 acm version
expect 0 acm upgrade channel
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.3.0-pre.1/acm"
expect 0 env HOME="$work/direct-home" ACM_VERSION=v0.1.0 sh "$work/install.sh"

echo '## Missing policy permits a signed install, but policy errors block installation'
printf '%s' policy-404 > "$work/mode"
expect 0 env ACM_CHANNEL=pre ACM_INSTALL_DIR="$work/missing-policy-install" sh "$work/install.sh"
expect 0 cmp "$work/missing-policy-install/acm" "$work/0.3.0-pre.1/acm"
for mode in policy-500 policy-redirect policy-oversized; do
  printf '%s' "$mode" > "$work/mode"
  refuse 'could not fetch the release withdrawal policy' env ACM_CHANNEL=pre ACM_INSTALL_DIR="$work/failed-policy-install" sh "$work/install.sh"
  expect 0 test ! -e "$work/failed-policy-install/acm"
done
printf '%s' policy-error-during-archive > "$work/mode"
refuse 'could not fetch the release withdrawal policy' env ACM_INSTALL_DIR="$work/failed-policy-install" sh "$work/install.sh"
expect 0 grep -Fx policy-500 "$work/mode"
expect 0 test ! -e "$work/failed-policy-install/acm"
: > "$work/mode"

echo '## Invalid release and withdrawal policy'
for mode in bad-checksum substituted missing-signature other-key wrong-version; do
  printf '%s' "$mode" > "$work/mode"
  expect 1 env ACM_VERSION=v0.2.0 sh "$work/install.sh"
  expect 1 acm upgrade --yes
  expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
  expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.3.0-pre.1/acm"
  expect 0 test ! -e "$HOME/candidate-ran"
done
printf '%s' other-key > "$work/mode"
refuse 'release signature verification failed' env ACM_VERSION=v0.2.0 sh "$work/install.sh"
if grep -Fq 'OpenSSH 8.1' "$work/refusal"; then exit 1; fi
mkdir "$work/old-ssh"
printf '#!/bin/sh\nprintf "unknown option -- Y\\n" >&2\nexit 1\n' > "$work/old-ssh/ssh-keygen"
chmod 0700 "$work/old-ssh/ssh-keygen"
refuse 'OpenSSH 8.1 or newer' env PATH="$work/old-ssh:$PATH" ACM_VERSION=v0.2.0 sh "$work/install.sh"
: > "$work/mode"
expect 1 env ACM_CHANNEL=PRE sh "$work/install.sh"
printf 'v0.2.0\nv0.3.0-pre.1\n' > "$work/withdrawn"
mkdir "$work/withdrawn-stable" "$work/withdrawn-pre"
expect 0 env HOME="$work/withdrawn-stable" sh "$work/install.sh"
expect 0 cmp "$work/withdrawn-stable/.local/bin/acm" "$work/0.1.0/acm"
expect 0 env HOME="$work/withdrawn-pre" ACM_CHANNEL=pre sh "$work/install.sh"
expect 0 cmp "$work/withdrawn-pre/.local/bin/acm" "$work/0.1.0/acm"
expect 1 env ACM_VERSION=v0.2.0 sh "$work/install.sh"
expect 0 acm upgrade channel stable
refuse 'Installed version was withdrawn' "$work/0.2.0/acm" upgrade --check
grep -Eq 'Replacement version: +0\.1\.0' "$work/refusal"
refuse '"status": "installed version withdrawn"' "$work/0.2.0/acm" upgrade --check --pre --json
grep -Fq '"latest": "0.1.0"' "$work/refusal"
printf '%s' unsigned-history > "$work/mode"
refuse 'no signed release available on the pre channel' env ACM_CHANNEL=pre sh "$work/install.sh"
refuse 'no signed formal release available' sh "$work/install.sh"
refuse '"status": "installed version withdrawn"' "$work/0.2.0/acm" upgrade --check --pre --json
grep -Fq '"latest": ""' "$work/refusal"
printf '%s' list-outage > "$work/mode"
refuse 'Installed version was withdrawn' "$work/0.2.0/acm" upgrade --check
grep -Fq 'release query failed' "$work/refusal"
refuse '"status": "installed version withdrawn"' "$work/0.2.0/acm" upgrade --check --pre --json
grep -Fq '"latest": ""' "$work/refusal"
grep -Fq 'release query failed' "$work/refusal"
: > "$work/mode"
: > "$work/withdrawn"

echo '## Replacing a withdrawn binary preserves a usable offline rollback'
printf 'v0.1.0\n' > "$work/withdrawn"
for method in upgrade installer; do
  dir="$work/preserve-$method"
  mkdir "$dir"
  cp "$work/0.1.0/acm" "$dir/acm"
  cp "$work/0.3.0-pre.1/acm" "$dir/acm.old"
  case "$method" in
    upgrade)
      expect 0 "$dir/acm" upgrade --yes -j > "$work/preserve-upgrade.log"
      cat "$work/preserve-upgrade.log"
      grep -Fq '"rollback": "preserved"' "$work/preserve-upgrade.log" ;;
    installer) expect 0 env ACM_INSTALL_DIR="$dir" sh "$work/install.sh" ;;
  esac
  expect 0 cmp "$dir/acm" "$work/0.2.0/acm"
  expect 0 cmp "$dir/acm.old" "$work/0.3.0-pre.1/acm"
  expect 0 cmp "$dir/.acm.upgrade-recovery/repair" "$work/0.1.0/acm"
  mv "$dir/.acm.upgrade-recovery" "$dir/retained-recovery"
  sed 's/^requested=0.1.0$/requested=0.3.0-pre.1/' "$work/readme-rollback.sh" > "$work/readme-rollback-safe.sh"
  expect 0 env ACM_INSTALL_DIR="$dir" ACM_OFFLINE_POLICY="$work/withdrawn" sh "$work/readme-rollback-safe.sh"
  expect 0 cmp "$dir/acm" "$work/0.3.0-pre.1/acm"
done
: > "$work/withdrawn"

echo '## README manual installation refuses a shared directory and an unsafe live file'
mkdir -m 0777 "$work/shared"
block 'Install directory grants write access' | sed 's/version=FIRST_SIGNED_VERSION/version=0.2.0/' > "$work/manual-body.sh"
test -s "$work/manual-body.sh"
cat "$work/probe.sh" "$work/manual-body.sh" > "$work/manual.sh"
cp "$work/allowed_signers" "$work/0.2.0/"
(
  cd "$work/0.2.0"
  expect 1 env ACM_INSTALL_DIR="$work/shared" sh "$work/manual.sh"
  expect 0 test ! -e "$work/shared/acm"
  mkdir -m 0700 "$work/unsafe-file"
  printf '#!/bin/sh\ntouch "$HOME/unsafe-file-ran"\n' > "$work/unsafe-file/acm"
  chmod 0775 "$work/unsafe-file/acm"
  refuse 'Executable grants write access' env ACM_INSTALL_DIR="$work/unsafe-file" sh "$work/manual.sh"
  expect 0 test ! -e "$HOME/unsafe-file-ran"
  expect 0 test ! -e "$work/unsafe-file/acm.old"
  expect 0 test ! -e "$work/unsafe-file/.acm.upgrade.lock.d"
  refuse 'grants write access to its group or others' env ACM_INSTALL_DIR="$work/unsafe-file" sh "$work/install.sh"
  expect 0 check_file 775 <(stat -c '%a' "$work/unsafe-file/acm")
  cp "$work/0.1.0/acm" "$work/unsafe-file/acm.old"
  refuse 'Executable grants write access' env ACM_INSTALL_DIR="$work/unsafe-file" sh "$work/readme-rollback.sh"
  expect 0 test ! -e "$HOME/unsafe-file-ran"
  printf 'v0.2.0\n' > "$work/withdrawn"
  refuse 'Release v0.2.0 was withdrawn' env ACM_INSTALL_DIR="$work/manual-private" sh "$work/manual.sh"
  expect 0 test ! -e "$work/manual-private/acm"
  : > "$work/withdrawn"
  expect 0 env ACM_INSTALL_DIR="$work/manual-private" ACM_OFFLINE_POLICY="$work/withdrawn" sh "$work/manual.sh"
  printf '%s' policy-404 > "$work/mode"
  expect 0 env ACM_INSTALL_DIR="$work/manual-missing-policy" sh "$work/manual.sh"
  expect 0 cmp "$work/manual-missing-policy/acm" "$work/0.2.0/acm"
  for mode in policy-500 policy-redirect; do
    printf '%s' "$mode" > "$work/mode"
    refuse 'Could not fetch the release withdrawal policy.' env ACM_INSTALL_DIR="$work/manual-failed-policy" sh "$work/manual.sh"
    expect 0 test ! -e "$work/manual-failed-policy/acm"
  done
  : > "$work/mode"
)
expect 0 cmp "$work/manual-private/acm" "$work/0.2.0/acm"

echo '## README rollback accepts a missing policy and refuses a failed read'
mkdir "$work/rollback-policy"
cp "$work/0.2.0/acm" "$work/rollback-policy/acm"
cp "$work/0.1.0/acm" "$work/rollback-policy/acm.old"
printf '%s' policy-500 > "$work/mode"
refuse 'Could not fetch the release withdrawal policy.' env ACM_INSTALL_DIR="$work/rollback-policy" sh "$work/readme-rollback.sh"
expect 0 cmp "$work/rollback-policy/acm" "$work/0.2.0/acm"
printf '%s' policy-404 > "$work/mode"
expect 0 env ACM_INSTALL_DIR="$work/rollback-policy" sh "$work/readme-rollback.sh"
expect 0 cmp "$work/rollback-policy/acm" "$work/0.1.0/acm"
: > "$work/mode"

echo '## Upgrades and recovery'
expect 0 acm upgrade channel stable
expect 0 acm upgrade --check
expect 0 bash -euo pipefail -c 'printf "n\n" | script -eqc "acm upgrade" /dev/null'
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
printf '%s' withdraw-during-archive > "$work/mode"
refuse 'release 0.2.0 was withdrawn' acm upgrade --yes --json
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.3.0-pre.1/acm"
expect 0 test ! -e "$HOME/.local/bin/.acm.upgrade-recovery"
: > "$work/withdrawn"
refuse 'release v0.2.0 was withdrawn during installation' sh "$work/install.sh"
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.3.0-pre.1/acm"
expect 0 test ! -e "$HOME/.local/bin/.acm.upgrade-recovery"
: > "$work/withdrawn"
printf '%s' bad-checksum > "$work/mode"
expect 1 acm upgrade --yes --json
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.1.0/acm"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.3.0-pre.1/acm"
: > "$work/mode"
expect 0 acm upgrade --yes --json
expect 0 "$HOME/.local/bin/acm.old" version
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.1.0/acm"
expect 0 acm upgrade --check --pre --json
expect 0 acm upgrade channel
expect 0 acm upgrade channel pre
printf "%s" bad-checksum > "$work/mode"
expect 1 acm upgrade --yes --json
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.2.0/acm"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.1.0/acm"
: > "$work/mode"
expect 0 acm upgrade --yes --json
expect 0 "$HOME/.local/bin/acm.old" version
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/0.2.0/acm"
expect 0 acm upgrade --check --json

recovery="$HOME/.local/bin/.acm.upgrade-recovery"
mkdir "$recovery"
cp "$work/0.2.0/acm" "$recovery/current"
expect 1 acm upgrade --check --json
expect 1 acm upgrade --yes
expect 1 sh "$work/readme-uninstall.sh"
expect 0 sh -c '. "$1"; acm_probe "$2" version' sh "$work/probe.sh" "$recovery/current"
printf '#!/bin/sh\nsleep 12 &\nwhile :; do :; done\n' > "$recovery/hanging"
chmod 0755 "$recovery/hanging"
expect 0 timeout 8 sh -c '. "$1"; status=0; output=$(acm_probe "$2" version 2>&1) || status=$?; test "$status" = 137' \
  sh "$work/probe.sh" "$recovery/hanging"
expect 0 mv "$HOME/.local/bin/acm.old" "$HOME/saved-acm.old"
expect 0 mv "$recovery/current" "$HOME/.local/bin/acm.old"
expect 0 mv "$recovery" "$HOME/saved-recovery"
expect 0 acm upgrade --check --json

echo '## README binary rollback and uninstall'
mkdir -p "$HOME/.acm/clients/codex/1.0.0" "$HOME/.codex"
printf '#!/bin/sh\nprintf "fixture client\\n"\n' > "$HOME/.acm/clients/codex/1.0.0/codex"
chmod 755 "$HOME/.acm/clients/codex/1.0.0/codex"
ln -s 1.0.0 "$HOME/.acm/clients/codex/current"
printf 'fixture state\n' > "$HOME/.codex/fixture"
printf 'fixture saved data\n' > "$HOME/.acm/fixture"
cp -p "$HOME/.local/bin/acm" "$HOME/pre-repair"
printf '#!/bin/sh\nexit 91\n' > "$HOME/.local/bin/acm"
expect 91 acm version
expect 1 sh "$work/readme-rollback.sh"
expect 91 acm version
sed 's/^requested=0.1.0$/requested=0.2.0/' "$work/readme-rollback.sh" > "$work/readme-rollback-matching.sh"
# Exercise the no-flock recovery path with a live binary that hangs on version.
printf '#!/bin/sh\nwhile :; do :; done\n' > "$HOME/.local/bin/acm"
cp "$HOME/.local/bin/acm.old" "$work/known-good"
mkdir "$work/no-flock"
for command in sh mkdir mktemp cat mv rmdir cmp rm cp sleep readlink grep stat awk curl wc; do
  ln -s "$(command -v "$command")" "$work/no-flock/$command"
done
mkdir "$work/fresh-home"
expect 0 env HOME="$work/fresh-home" sh "$work/install.sh"
expect 0 test ! -e "$work/fresh-home/.local/bin/acm.old"
refuse 'legacy acm file lock was busy' flock -n "$work/fresh-home/.local/bin/.acm.upgrade.lock" \
  timeout 8 env HOME="$work/fresh-home" PATH="$work/no-flock" sh "$work/readme-uninstall.sh"
expect 0 cmp "$work/fresh-home/.local/bin/acm" "$work/0.2.0/acm"
expect 0 timeout 8 env -u ACM_ALLOW_LEGACY_UNLOCKED HOME="$work/fresh-home" PATH="$work/no-flock" sh "$work/readme-uninstall.sh"
expect 0 test ! -e "$work/fresh-home/.local/bin/acm"
expect 0 test ! -e "$work/fresh-home/.local/bin/.acm.upgrade.lock.d"
expect 0 timeout 12 env PATH="$work/no-flock" sh "$work/readme-rollback-matching.sh"
expect 0 test ! -e "$HOME/.local/bin/.acm.upgrade.lock.d"
expect 0 flock -n "$HOME/.local/bin/.acm.upgrade.lock" true
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/known-good"
expect 0 acm version
expect 0 cmp "$HOME/.local/bin/acm" "$HOME/.local/bin/acm.old"
cat > "$HOME/.local/bin/acm" <<'STUB'
#!/bin/sh
case "$1" in
  version)
    [ -z "${GH_TOKEN:-}${GITHUB_TOKEN:-}" ] || touch "$HOME/probe-credential-leak"
    printf 'acm 0.3.0-pre.1\n' ;;
  __install-lock) touch "$HOME/live-lock-ran"; while :; do :; done ;;
  *) exit 2 ;;
esac
STUB
cp "$HOME/.local/bin/acm" "$work/hangs-on-lock"
refuse 'legacy acm file lock was busy' flock -n "$HOME/.local/bin/.acm.upgrade.lock" \
  timeout 8 env PATH="$work/no-flock" sh "$work/readme-rollback-matching.sh"
expect 0 cmp "$HOME/.local/bin/acm" "$work/hangs-on-lock"
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/known-good"
(
  cd "$work/0.2.0"
  expect 0 timeout 12 env ACM_INSTALL_DIR="$HOME/.local/bin" GH_TOKEN=fixture GITHUB_TOKEN=fixture \
    PATH="$work/no-flock:/usr/bin:/bin" bash -c '
      command() { if [ "$*" = "-v flock" ]; then return 1; fi; builtin command "$@"; }
      . "$1"
    ' bash "$work/manual.sh"
)
expect 0 test ! -e "$HOME/live-lock-ran"
expect 0 test ! -e "$HOME/probe-credential-leak"
expect 0 cmp "$HOME/.local/bin/acm" "$work/0.2.0/acm"
cp "$work/known-good" "$HOME/.local/bin/acm.old"
cp "$work/hangs-on-lock" "$HOME/.local/bin/acm"
expect 0 timeout 12 env PATH="$work/no-flock" sh "$work/readme-rollback-matching.sh"
expect 0 test ! -e "$HOME/live-lock-ran"
expect 0 test ! -e "$HOME/.local/bin/.acm.upgrade.lock.d"
expect 0 flock -n "$HOME/.local/bin/.acm.upgrade.lock" true
expect 0 cmp "$HOME/.local/bin/acm.old" "$work/known-good"
expect 0 readlink "$HOME/.acm/clients/codex/current"
expect 0 check_file 'fixture saved data' "$HOME/.acm/fixture"
mkdir "$work/custom"
mv "$HOME/.local/bin/acm" "$HOME/.local/bin/acm.old" "$work/custom/"
printf 'unrelated standalone binary\n' > "$HOME/.local/bin/acm"
expect 0 env ACM_INSTALL_DIR="$work/custom" sh "$work/readme-uninstall.sh"
expect 0 check_file 'unrelated standalone binary' "$HOME/.local/bin/acm"
rm "$HOME/.local/bin/acm"
expect 127 sh -c 'acm version'
expect 0 bash -euo pipefail -c 'test ! -e "$HOME/.acm" && test ! -e "$HOME/.local/bin/acm.old"'
expect 0 bash -euo pipefail -c 'test -z "$(command -v codex claude gemini grok npm)"'
expect 0 check_file 'fixture state' "$HOME/.codex/fixture"
expect 0 bash -euo pipefail -c 'set -- "$HOME"/acm-uninstall.*; "$1/acm" version; cmp "$1/acm" "$1/acm.old" && grep -Fx "fixture saved data" "$1/.acm/fixture"'

echo '## Package-manager stand-ins'
bash "$FIXTURES/package-walk.sh" "$work"
