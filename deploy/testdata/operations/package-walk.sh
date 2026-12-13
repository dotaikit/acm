#!/usr/bin/env bash
set -euo pipefail
work=$1
export PKG_ROOT="$work/pkgs"
export PATH="$PKG_ROOT/commands:$PKG_ROOT/bin:$PATH"
mkdir -p "$PKG_ROOT/commands" "$PKG_ROOT/bin" "$PKG_ROOT/Cellar/acm/0.2.0/bin" "$PKG_ROOT/Cellar/acm@0.1.0/0.1.0/bin"
cp "$work/0.2.0/acm" "$PKG_ROOT/Cellar/acm/0.2.0/bin/"
cp "$work/0.1.0/acm" "$PKG_ROOT/Cellar/acm@0.1.0/0.1.0/bin/"
cat > "$PKG_ROOT/commands/brew" <<'STUB'
#!/bin/sh
set -eu
printf 'brew %s\n' "$*" >&2
case "$*" in
  'tap') printf 'local/acm-rollback\n' ;;
  'tap dotaikit/tap'|'extract --force --version=0.1.0 dotaikit/tap/acm local/acm-rollback'|'install --skip-link local/acm-rollback/acm@0.1.0'|'update'|'install --skip-link dotaikit/tap/acm') ;;
  'install dotaikit/tap/acm') ln -s "$PKG_ROOT/Cellar/acm/0.2.0/bin/acm" "$PKG_ROOT/bin/acm" ;;
  '--prefix acm'|'link acm')
    keg="$PKG_ROOT/Cellar/acm/0.2.0"
    if [ "$1" = link ]; then ln -s "$keg/bin/acm" "$PKG_ROOT/bin/acm"; else printf '%s\n' "$keg"; fi ;;
  '--prefix local/acm-rollback/acm@0.1.0'|'link --force local/acm-rollback/acm@0.1.0')
    keg="$PKG_ROOT/Cellar/acm@0.1.0/0.1.0"
    if [ "$1" = link ]; then ln -s "$keg/bin/acm" "$PKG_ROOT/bin/acm"; else printf '%s\n' "$keg"; fi ;;
  'unlink acm'|'unlink local/acm-rollback/acm@0.1.0') rm "$PKG_ROOT/bin/acm" ;;
  *) exit 99 ;;
esac
STUB
cat > "$PKG_ROOT/commands/scoop" <<'STUB'
#!/bin/sh
set -eu
printf 'scoop %s\n' "$*" >&2
case "$*" in
  'install acm-rollback.json')
    mkdir -p "$SCOOP/apps/acm-rollback/0.1.0"
    cp "$FIXTURE_ROOT/0.1.0/acm" "$SCOOP/apps/acm-rollback/0.1.0/acm" ;;
  'prefix acm-rollback') printf '%s\n' "$SCOOP/apps/acm-rollback/0.1.0" ;;
  'reset acm@0.1.0'|'reset acm@0.2.0')
    version=${2#acm@}
    if [ ! -x "$SCOOP/apps/acm/$version/acm" ]; then
      printf "'acm (%s)' isn't installed\n" "$version" >&2
      exit 0
    fi
    ln -sf "$SCOOP/apps/acm/$version/acm" "$SCOOP/shims/acm" ;;
  *) exit 99 ;;
esac
STUB
chmod +x "$PKG_ROOT/commands/brew" "$PKG_ROOT/commands/scoop"
run() {
  expected=$1
  shift
  printf '\n$ %s\n' "$*"
  if "$@"; then status=0; else status=$?; fi
  printf 'exit %s (expected %s)\n' "$status" "$expected"
  test "$status" = "$expected"
}
run 0 sh "$work/brew-install.sh"
run 0 acm version
run 0 acm upgrade --pre --yes
cat "$work/probe.sh" "$work/brew-rollback.sh" > "$work/probed-brew-rollback.sh"
run 0 sh "$work/probed-brew-rollback.sh"
run 0 acm version
run 0 acm upgrade --pre --yes
cat "$work/probe.sh" "$work/brew-return.sh" > "$work/probed-brew-return.sh"
run 0 sh "$work/probed-brew-return.sh"
run 0 acm version
run 0 brew unlink acm

# Portable model of the PowerShell steps using Linux builds and links.
export SCOOP="$PKG_ROOT/scoop"
export PATH="$SCOOP/shims:$PATH"
mkdir -p "$SCOOP/shims" "$SCOOP/apps/acm/0.1.0" "$SCOOP/apps/acm/0.2.0"
cp "$work/0.1.0/acm" "$SCOOP/apps/acm/0.1.0/"
cp "$work/0.2.0/acm" "$SCOOP/apps/acm/0.2.0/"
run 0 scoop reset acm@0.2.0
run 0 acm version
run 0 acm upgrade --pre --yes
run 0 scoop reset acm@0.1.0
run 0 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.1.0"'
run 0 scoop reset acm@0.2.0
mv "$SCOOP/apps/acm/0.1.0" "$PKG_ROOT/cleaned"
run 0 scoop reset acm@0.1.0
run 0 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.2.0"'
run 1 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.1.0"'
run 0 scoop install acm-rollback.json
run 0 scoop prefix acm-rollback
rollback_dir=$(scoop prefix acm-rollback)
run 0 env PATH="$rollback_dir:$PATH" bash -euo pipefail -c 'acm version | grep -Fx "acm 0.1.0"'
run 0 env PATH="$rollback_dir:$PATH" acm upgrade --pre --yes
run 0 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.2.0"'

echo '## First formal withdrawal with a package-manager binary on PATH'
printf 'v0.2.0\n' > "$work/withdrawn"
printf 'no-formal' > "$work/mode"
standalone="$PKG_ROOT/standalone"
run 0 env ACM_INSTALL_DIR="$standalone" ACM_VERSION=v0.3.0-pre.1 sh "$work/install.sh" > "$work/shadowed" 2>&1
cat "$work/shadowed"
grep -Fq "$SCOOP/shims/acm shadows $standalone/acm" "$work/shadowed"
run 0 bash -euo pipefail -c 'acm version | grep -Fx "acm 0.2.0"'
run 0 bash -euo pipefail -c '"$1/acm" version | grep -Fx "acm 0.3.0-pre.1"' bash "$standalone"
run 0 env PATH="$standalone:$PATH" bash -euo pipefail -c 'acm version | grep -Fx "acm 0.3.0-pre.1"'
