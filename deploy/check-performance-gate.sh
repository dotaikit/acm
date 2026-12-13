#!/usr/bin/env bash
set -euo pipefail

tag=${1:?release tag required}
record=${2:-performance-gate.txt}
case "$tag" in *-pre.*) exit 0 ;; esac
commit=$(git rev-parse --verify "$tag^{commit}")
if [[ ! "$commit" =~ ^[0-9a-f]{40}$ ]] ||
    ! cmp -s "$record" <(printf 'commit=%s\nresult=pass\n' "$commit"); then
  echo "Formal publication requires a passing performance gate for $commit." >&2
  exit 1
fi
