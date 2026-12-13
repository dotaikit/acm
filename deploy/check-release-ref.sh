#!/bin/sh
set -eu
tag=${1:?release tag required}
ref=${2:-$tag}
case "$tag" in
    *[!v0-9.pre-]*) echo 'Invalid release tag' >&2; exit 1 ;;
esac
if ! printf '%s\n' "$tag" | LC_ALL=C grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-pre\.[1-9][0-9]*)?$'; then
    echo 'Invalid release tag' >&2
    exit 1
fi
case "$tag" in
    *-pre.*)
        if git merge-base --is-ancestor "$ref^{commit}" refs/remotes/origin/dev ||
           git merge-base --is-ancestor "$ref^{commit}" refs/remotes/origin/main; then
            exit 0
        fi
        echo 'Preview release must be contained in dev or main' >&2
        exit 1 ;;
esac
if ! git merge-base --is-ancestor "$ref^{commit}" refs/remotes/origin/main; then
    echo 'Formal release must be contained in main' >&2
    exit 1
fi
if ! workflow=$(git show "$ref^{commit}:.github/workflows/release.yml") ||
   ! printf '%s\n' "$workflow" | grep -Eq '^[[:space:]]+run: bash deploy/check-performance-gate[.]sh ' ||
   ! printf '%s\n' "$workflow" | grep -Eq '^[[:space:]]+run: go run ./deploy/release-sign sign$' ||
   ! printf '%s\n' "$workflow" | grep -Eq '^[[:space:]]+run: bash deploy/publish-release[.]sh "\$GITHUB_REF_NAME"$'; then
    echo 'Formal release must contain the gated, signed release workflow' >&2
    exit 1
fi
