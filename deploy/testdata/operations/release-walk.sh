#!/usr/bin/env bash
set -euo pipefail
unset GH_TOKEN GITHUB_TOKEN
export HOME=$(mktemp -d /tmp/acm-release-test.XXXXXXXX)
trap 'rm -rf "$HOME"' EXIT
export GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-buildvcs=false
export FIXTURE_REMOTE="$HOME/remote" FIXTURE_PUBLISHED="$HOME/published"
export FIXTURE_COMMIT=1111111111111111111111111111111111111111
source_dir=$PWD
export FIXTURE_RELEASE_WORKFLOW="$source_dir/.github/workflows/release.yml"
fixtures="$source_dir/deploy/testdata/operations"
source "$fixtures/fixture-signer.sh"
mkdir -p "$HOME/commands" "$FIXTURE_REMOTE/assets" "$FIXTURE_PUBLISHED" "$HOME/source"
export PATH="$HOME/commands:$PATH"
ln -s "$fixtures/gh-standin.sh" "$HOME/commands/gh"
ln -s "$fixtures/git-standin.sh" "$HOME/commands/git"
cp -R go.mod go.sum cmd deploy internal vendor README.md "$HOME/source/"
cd "$HOME/source"
export GITHUB_REF_NAME=v0.2.0 GITHUB_SHA=$FIXTURE_COMMIT SOURCE_DATE_EPOCH=1700000000
export GITHUB_OUTPUT="$HOME/action-output"
export GH_TOKEN=fixture GITHUB_REPOSITORY=dotaikit/acm
unset GH_REPO GH_HOST

curl() {
  local output status
  [[ $1 == -q && $* == *'--max-time 15 --max-filesize 65536'* &&
    $* == *'https://api.github.com/repos/dotaikit/acm/contents/deploy/withdrawn-versions.txt?ref=main'* ]] || return 99
  while [[ $# -gt 0 ]]; do
    case "$1" in
      -L|--location) return 99 ;;
      -o) output=$2; shift ;;
    esac
    shift
  done
  [[ $(cat) == 'Authorization: Bearer fixture' ]] || return 99
  status=${FIXTURE_POLICY_STATUS:-200}
  case "$status" in
    200) cat "$FIXTURE_REMOTE/withdrawn" > "$output" ;;
    302|404|500) printf 'fixture HTTP %s\n' "$status" > "$output" ;;
    oversized) head -c 65537 /dev/zero > "$output"; status=200 ;;
    transport) printf 404; return 28 ;;
    *) return 99 ;;
  esac
  printf '%s' "$status"
}
export -f curl

run() {
  expected=$1
  shift
  printf '\n$ %s\n' "$*"
  if "$@"; then actual=0; else actual=$?; fi
  printf 'exit %s (expected %s)\n' "$actual" "$expected"
  test "$actual" = "$expected"
}

refuse() {
  local message=$1
  shift
  local output="$HOME/refusal" before after
  before=$(wc -l < "$FIXTURE_REMOTE/mutations")
  local status=0
  "$@" > "$output" 2>&1 || status=$?
  cat "$output"
  test "$status" -eq 1
  grep -Fq "$message" "$output"
  after=$(wc -l < "$FIXTURE_REMOTE/mutations")
  test "$before" -eq "$after"
}

run 0 sh deploy/check-release-ref.sh v0.2.0
run 1 sh deploy/check-release-ref.sh v0.1.0
run 1 sh deploy/check-release-ref.sh v0.3.0
run 0 sh deploy/check-release-ref.sh v0.3.0-pre.1
run 0 sh deploy/check-release-ref.sh v0.3.0-pre.2
run 1 sh deploy/check-release-ref.sh v0.3.0-pre.3
run 1 sh deploy/check-release-ref.sh v0.3.0-pre.0

: > "$FIXTURE_REMOTE/withdrawn"
: > "$FIXTURE_REMOTE/mutations"
: > "$FIXTURE_REMOTE/published"
printf 'commit=%s\nresult=pass\n' "$FIXTURE_COMMIT" > performance-gate.txt

echo '## Signed build, draft repair, and flag read-back'
signer=$(go run ./deploy/release-sign keygen -private "$HOME/fixture.key" -public "$HOME/fixture.pub")
cp "$HOME/fixture.pub" internal/releaseauth/release.pub
for installer in install.sh install.ps1; do
  write_fixture_installer "$source_dir/$installer" "$installer" "$signer"
done
run 0 bash deploy/build-release.sh
ACM_SIGNING_KEY=$(cat "$HOME/fixture.key") go run ./deploy/release-sign sign
printf '%s\n' "$signer" > "$HOME/allowed_signers"
ssh-keygen -Y verify -f "$HOME/allowed_signers" -I acm-release -n acm-release \
  -s dist/checksums.txt.sshsig < dist/checksums.txt
run 0 bash -euo pipefail -c 'cd dist && sha256sum -c checksums.txt'

echo '## Bind formal publication to the exact passing record with complete signed assets'
mv performance-gate.txt "$HOME/passing"
gate_message="Formal publication requires a passing performance gate for $FIXTURE_COMMIT."
refuse "$gate_message" bash deploy/publish-release.sh v0.2.0
printf 'commit=%s\nresult=fail\n' "$FIXTURE_COMMIT" > performance-gate.txt
refuse "$gate_message" bash deploy/publish-release.sh v0.2.0
printf 'commit=%s\nresult=pass\n' 2222222222222222222222222222222222222222 > performance-gate.txt
refuse "$gate_message" bash deploy/publish-release.sh v0.2.0
mv "$HOME/passing" performance-gate.txt

echo '## Missing withdrawal policy permits publication, but other failures block it'
for status in 302 500 oversized transport; do
  refuse 'Could not read the withdrawal policy on main.' env FIXTURE_POLICY_STATUS="$status" bash deploy/publish-release.sh v0.2.0
done
printf 'invalid fixture policy\n' > "$FIXTURE_REMOTE/withdrawn"
refuse 'Invalid withdrawn release tag on main.' bash deploy/publish-release.sh v0.2.0
: > "$FIXTURE_REMOTE/withdrawn"
run 0 env FIXTURE_POLICY_STATUS=404 bash deploy/publish-release.sh v0.2.0
run 0 grep -F 'release create v0.2.0 --verify-tag --draft' "$FIXTURE_REMOTE/mutations"
run 0 grep -Fx false "$FIXTURE_REMOTE/draft"
run 0 test ! -e "$FIXTURE_REMOTE/latest"
run 0 grep -Fx 'release edit v0.2.0 --draft=false --prerelease=false --latest=false' "$FIXTURE_REMOTE/mutations"
printf 'v0.1.0\n' > "$FIXTURE_REMOTE/published"
printf 'v0.1.0\n' > "$FIXTURE_REMOTE/latest"
printf 'true\n' > "$FIXTURE_REMOTE/draft"
printf 'true\n' > "$FIXTURE_REMOTE/prerelease"
: > "$FIXTURE_REMOTE/assets/checksums.txt"
printf 'truncated\n' > "$FIXTURE_REMOTE/assets/acm.rb"
cp dist/acm_0.2.0_linux_amd64.tar.gz "$FIXTURE_REMOTE/assets/"
run 0 bash deploy/publish-release.sh v0.2.0
run 0 grep -Fx false "$FIXTURE_REMOTE/draft"
run 0 grep -Fx false "$FIXTURE_REMOTE/prerelease"
run 0 grep -Fx v0.1.0 "$FIXTURE_REMOTE/latest"
run 0 test ! -e "$GITHUB_OUTPUT"

echo '## Promote only after the native jobs and permit a safe rerun'
printf 'v0.2.0\n' >> "$FIXTURE_REMOTE/published"
run 1 env PACKAGE_TOKEN=fixture bash deploy/publish-package.sh scoop v0.2.0
run 0 test ! -e "$FIXTURE_PUBLISHED/scoop"
run 0 bash deploy/publish-release.sh --promote-latest v0.2.0
run 0 grep -Fx latest=true "$GITHUB_OUTPUT"
run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"
run 0 bash deploy/publish-release.sh v0.2.0
run 0 bash deploy/publish-release.sh --promote-latest v0.2.0
run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"
run 0 test "$(grep -Fc -- '--latest=true' "$FIXTURE_REMOTE/mutations")" = 1

echo '## Previews stay off Latest'
mv dist "$HOME/formal-dist"
(
  export FIXTURE_REMOTE="$HOME/preview"
  mkdir -p "$FIXTURE_REMOTE/assets"
  : > "$FIXTURE_REMOTE/withdrawn"
  : > "$FIXTURE_REMOTE/mutations"
  printf 'v0.2.0\n' > "$FIXTURE_REMOTE/latest"
  export GITHUB_REF_NAME=v0.3.0-pre.1
  run 0 bash deploy/build-release.sh
  ACM_SIGNING_KEY=$(cat "$HOME/fixture.key") go run ./deploy/release-sign sign
  run 0 bash deploy/publish-release.sh "$GITHUB_REF_NAME"
  run 0 grep -Fx false "$FIXTURE_REMOTE/draft"
  run 0 grep -Fx true "$FIXTURE_REMOTE/prerelease"
  run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"
  run 1 grep -F -- '--latest=true' "$FIXTURE_REMOTE/mutations"
  refuse 'Latest requires a formal release tag.' bash deploy/publish-release.sh --promote-latest "$GITHUB_REF_NAME"
)
mv dist "$HOME/preview-dist"
mv "$HOME/formal-dist" dist

echo '## Independent package status, missing credentials, and artifact-free retry'
: > "$GITHUB_OUTPUT"
run 1 env ACM_PACKAGE_AUTOMATIC=true bash deploy/publish-package.sh scoop v0.2.0
run 0 test ! -e "$FIXTURE_PUBLISHED/scoop"
run 0 env ACM_PACKAGE_AUTOMATIC=true PACKAGE_TOKEN=fixture bash deploy/publish-package.sh homebrew v0.2.0
run 0 grep -Fx publication=published "$GITHUB_OUTPUT"
run 0 cmp dist/acm.rb "$FIXTURE_PUBLISHED/homebrew"
run 1 env ACM_PACKAGE_AUTOMATIC=true PACKAGE_TOKEN=fixture FIXTURE_FAIL_MANAGER=scoop bash deploy/publish-package.sh scoop v0.2.0
run 0 test ! -e "$FIXTURE_PUBLISHED/scoop"
# The gh stand-in implements no Actions artifact endpoints.
(
  printf '#!/bin/bash\necho "Changed package template" >&2\nexit 71\n' > deploy/generate-packages.sh
  run 0 env PACKAGE_TOKEN=fixture bash deploy/publish-package.sh scoop v0.2.0
  run 0 cmp dist/scoop-acm.json "$FIXTURE_PUBLISHED/scoop"
)

printf '!' | dd of="$FIXTURE_REMOTE/assets/scoop-acm.json" bs=1 conv=notrunc status=none
run 1 env PACKAGE_TOKEN=fixture bash deploy/publish-package.sh scoop v0.2.0
run 0 cmp dist/scoop-acm.json "$FIXTURE_PUBLISHED/scoop"
run 1 bash deploy/publish-release.sh v0.2.0
cp dist/scoop-acm.json "$FIXTURE_REMOTE/assets/"

echo '## Withdrawal and Latest reconciliation'
printf 'v0.3.0\nv0.3.0-pre.1\n' > "$FIXTURE_REMOTE/withdrawn"
printf 'v0.1.0\nv0.2.0\nv0.3.0\n' > "$FIXTURE_REMOTE/published"
printf 'v0.3.0\n' > "$FIXTURE_REMOTE/latest"
(
  mv dist "$HOME/retained-dist"
  mv performance-gate.txt "$HOME/retained-gate"
  mv deploy/build-release.sh "$HOME/disabled-build"
  mv "$FIXTURE_REMOTE/assets/performance-gate.txt" "$HOME/published-gate"
  printf 'commit=%s\nresult=pass\n' 2222222222222222222222222222222222222222 > "$FIXTURE_REMOTE/assets/performance-gate.txt"
  refuse "$gate_message" bash deploy/publish-release.sh --reconcile-latest v0.2.0
  mv "$HOME/published-gate" "$FIXTURE_REMOTE/assets/performance-gate.txt"
  printf '!' | dd of="$FIXTURE_REMOTE/assets/scoop-acm.json" bs=1 conv=notrunc status=none
  refuse "Invalid or unsigned release asset scoop-acm.json" bash deploy/publish-release.sh --reconcile-latest v0.2.0
  cp "$HOME/retained-dist/scoop-acm.json" "$FIXTURE_REMOTE/assets/"
  run 0 bash deploy/publish-release.sh --reconcile-latest v0.2.0
  mv "$HOME/retained-dist" dist
  mv "$HOME/retained-gate" performance-gate.txt
  mv "$HOME/disabled-build" deploy/build-release.sh
)
run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"
refuse "v0.3.0 is withdrawn and cannot be published" bash deploy/publish-release.sh v0.3.0
refuse "v0.3.0-pre.1 is withdrawn and cannot be published" bash deploy/publish-release.sh v0.3.0-pre.1
refuse "v0.3.0 is withdrawn and cannot be published to scoop" env PACKAGE_TOKEN=fixture bash deploy/publish-package.sh scoop v0.3.0
refuse "v0.3.0 is withdrawn and cannot be published to homebrew" env PACKAGE_TOKEN=fixture bash deploy/publish-package.sh homebrew v0.3.0
run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"

echo '## A lower tag cannot promote an undrilled higher tag'
mkdir "$FIXTURE_REMOTE/higher"
for file in dist/acm_0.2.0_* dist/{install.sh,install.ps1,acm.rb,scoop-acm.json}; do
  name=${file##*/}
  cp "$file" "$FIXTURE_REMOTE/higher/${name/acm_0.2.0_/acm_0.4.0_}"
done
printf 'v0.4.0\n' >> "$FIXTURE_REMOTE/published"
before=$(wc -l < "$FIXTURE_REMOTE/mutations")
: > "$GITHUB_OUTPUT"
run 0 bash deploy/publish-release.sh v0.2.0
run 0 bash deploy/publish-release.sh --promote-latest v0.2.0
run 0 grep -Fx latest=false "$GITHUB_OUTPUT"
run 0 grep -Fx v0.2.0 "$FIXTURE_REMOTE/latest"
run 0 test "$(wc -l < "$FIXTURE_REMOTE/mutations")" -eq "$before"
refuse 'v0.2.0 must be the highest eligible published formal release.' bash deploy/publish-release.sh --reconcile-latest v0.2.0

echo '## Promoting the higher tag requires its own signed passing gate and verified assets'
refuse "Formal publication requires a passing performance gate for 4444" bash deploy/publish-release.sh --promote-latest v0.4.0
printf 'commit=%s\nresult=pass\n' "$FIXTURE_COMMIT" > "$FIXTURE_REMOTE/higher/performance-gate.txt"
refuse "Formal publication requires a passing performance gate for 4444" bash deploy/publish-release.sh --promote-latest v0.4.0
printf 'commit=%s\nresult=pass\n' 4444444444444444444444444444444444444444 > "$FIXTURE_REMOTE/higher/performance-gate.txt"
(
  cd "$FIXTURE_REMOTE/higher"
  printf '# acm-version v0.4.0\n'
  sha256sum acm_0.4.0_* acm.rb scoop-acm.json install.sh install.ps1 performance-gate.txt
) > "$FIXTURE_REMOTE/higher/checksums.txt"
ACM_SIGNING_KEY=$(cat "$HOME/fixture.key") go run ./deploy/release-sign sign -sums "$FIXTURE_REMOTE/higher/checksums.txt"
mv "$FIXTURE_REMOTE/higher/checksums.txt.sig" "$HOME/higher.sig"
cp dist/checksums.txt.sig "$FIXTURE_REMOTE/higher/"
refuse "invalid release manifest signature" bash deploy/publish-release.sh --promote-latest v0.4.0
mv "$HOME/higher.sig" "$FIXTURE_REMOTE/higher/checksums.txt.sig"
printf '!' | dd of="$FIXTURE_REMOTE/higher/acm.rb" bs=1 conv=notrunc status=none
refuse "Invalid or unsigned release asset acm.rb for v0.4.0" bash deploy/publish-release.sh --promote-latest v0.4.0
cp dist/acm.rb "$FIXTURE_REMOTE/higher/"
run 0 bash deploy/publish-release.sh --promote-latest v0.4.0
run 0 grep -Fx v0.4.0 "$FIXTURE_REMOTE/latest"

run 0 grep -F 'environment: release' "$source_dir/.github/workflows/release.yml"
run 0 grep -F 'fail-fast: false' "$source_dir/.github/workflows/release.yml"
run 0 grep -F 'GITHUB_STEP_SUMMARY' "$source_dir/.github/workflows/release.yml"

echo '## Native jobs gate tag publication and manual Latest reconciliation'
job() {
  awk -v job="$1:" '$0 == "  " job { found = 1; next } found && /^  [^ ]/ { exit } found' \
    "$FIXTURE_RELEASE_WORKFLOW"
}
for name in windows macos; do
  native=$(job "$name")
  run 0 grep -Fx '    needs: release' <<< "$native"
  run 0 grep -F "needs.release.result == 'success'" <<< "$native"
  run 0 grep -F "github.event_name == 'workflow_dispatch' && inputs.reconcile_latest" <<< "$native"
  run 0 grep -F 'github.ref_name || inputs.release_tag' <<< "$native"
  run 1 grep -E 'continue-on-error:|secrets\.|environment:' <<< "$native"
done
latest_job=$(job latest)
run 0 grep -Fx '    needs: [windows, macos]' <<< "$latest_job"
run 0 grep -F "needs.windows.result == 'success' && needs.macos.result == 'success'" <<< "$latest_job"
run 0 grep -F "startsWith(github.ref, 'refs/tags/') && !contains(github.ref_name, '-pre.') && !inputs.reconcile_latest" <<< "$latest_job"
run 0 grep -F -- '--promote-latest "$GITHUB_REF_NAME"' <<< "$latest_job"
run 0 grep -F -- '--reconcile-latest "$RELEASE_TAG"' <<< "$latest_job"
packages=$(job packages)
run 0 grep -Fx '    needs: latest' <<< "$packages"
run 0 grep -F "needs.latest.result == 'success' && needs.latest.outputs.latest == 'true'" <<< "$packages"
run 0 grep -F "needs.latest.result == 'success' && github.ref_name || inputs.release_tag" <<< "$packages"
run 0 grep -F "github.event_name == 'workflow_dispatch' && (inputs.package == 'homebrew' || inputs.package == 'scoop')" <<< "$packages"
run 0 grep -Fx '  workflow_dispatch:' "$source_dir/.github/workflows/native.yml"
run 1 grep -Fx '  push:' "$source_dir/.github/workflows/native.yml"
