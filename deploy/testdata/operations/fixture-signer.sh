#!/usr/bin/env bash
# Override trust only in a fixture copy. No installer environment variable selects a key.
write_fixture_installer() {
  local source=$1 output=$2 signer=$3 prefix
  case "${source##*/}" in
    install.sh) prefix='acm_release_signer=' ;;
    install.ps1) prefix='$AcmReleaseSigner = ' ;;
    *) return 2 ;;
  esac
  awk -v prefix="$prefix" -v signer="$signer" -v quote="'" '
    index($0, prefix) == 1 { print prefix quote signer quote; count++; next }
    { print }
    END { exit(count != 1) }
  ' "$source" > "$output" || return 1
  grep -Fxq "$prefix'$signer'" "$output"
}
