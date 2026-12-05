#!/bin/sh
set -eu
tag=${1:?release tag required}
case "$tag" in
    *[!v0-9.pre-]*) echo 'Invalid release tag' >&2; exit 1 ;;
esac
if ! printf '%s\n' "$tag" | LC_ALL=C grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-pre\.[1-9][0-9]*)?$'; then
    echo 'Invalid release tag' >&2
    exit 1
fi
case "$tag" in
    *-pre.*) exit 0 ;;
esac
if ! git merge-base --is-ancestor "$tag^{commit}" refs/remotes/origin/main; then
    echo 'Formal release must be contained in main' >&2
    exit 1
fi
