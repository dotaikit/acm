#!/usr/bin/env bash
set -euo pipefail
cd /src
unformatted=$(gofmt -l cmd deploy internal)
if [ -n "$unformatted" ]; then
  printf 'Unformatted Go files:\n%s\n' "$unformatted" >&2
  exit 1
fi
sh -n install.sh
for script in deploy/*.sh deploy/testdata/operations/*.sh; do
  bash -n "$script"
done
bash deploy/testdata/operations/walk.sh
bash deploy/testdata/operations/release-walk.sh

echo '## Replay from source provisioned with an independent key'
configured=$(mktemp -d)
trap 'rm -rf "$configured"' EXIT
cp -R go.mod go.sum cmd deploy docs internal vendor .github install.sh install.ps1 README.md "$configured/"
source deploy/testdata/operations/fixture-signer.sh
configured_signer=$(go run -buildvcs=false ./deploy/release-sign keygen \
  -private "$configured/configured.key" -public "$configured/internal/releaseauth/configured.pub")
mv "$configured/internal/releaseauth/configured.pub" "$configured/internal/releaseauth/release.pub"
for installer in install.sh install.ps1; do
  write_fixture_installer "$installer" "$configured/$installer" "$configured_signer"
done
rm "$configured/configured.key"
cd "$configured"
go test -buildvcs=false ./...
bash deploy/testdata/operations/walk.sh
bash deploy/testdata/operations/release-walk.sh
