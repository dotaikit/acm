#!/usr/bin/env bash
set -euo pipefail

manager=${1:?package manager required}
tag=${2:?release tag required}
if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "Package publication requires a formal release tag." >&2
  exit 1
fi

case "$manager" in
  homebrew)
    repo=${PACKAGE_REPO:-dotaikit/homebrew-tap}
    asset=acm.rb
    target=Formula/acm.rb
    ;;
  scoop)
    repo=${PACKAGE_REPO:-dotaikit/scoop-bucket}
    asset=scoop-acm.json
    target=bucket/acm.json
    ;;
  *) exit 2 ;;
esac

if [[ -z "${PACKAGE_TOKEN:-}" ]]; then
  echo "The $manager publication token is unset. Skipping package publication."
  exit 0
fi

published=$(gh release view "$tag" --json isDraft,isPrerelease --jq '(.isDraft or .isPrerelease) | not')
if [[ "$published" != true ]]; then
  echo "Publish the formal GitHub release before updating $manager." >&2
  exit 1
fi
if ! latest=$(gh release view --json tagName --jq .tagName) || [[ ! "$latest" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "Could not determine the latest formal release for $manager." >&2
  exit 1
fi
if [[ "$latest" != "$tag" ]]; then
  if [[ "${ACM_PACKAGE_AUTOMATIC:-}" == true ]]; then
    echo "$tag is no longer Latest. The newer release publishes $manager metadata."
    exit 0
  fi
  echo "Update package metadata from the latest formal release." >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if [[ "${ACM_PACKAGE_AUTOMATIC:-}" == true ]]; then
  release_run=${GITHUB_RUN_ID:?release workflow run ID required}
else
  release_run=$(gh run list --workflow release.yml --branch "$tag" --event push --limit 100 \
    --json databaseId,headBranch --jq "[.[] | select(.headBranch == \"$tag\")][0].databaseId // empty")
fi
if [[ ! "$release_run" =~ ^[1-9][0-9]*$ ]] ||
    ! gh run download "$release_run" --name acm-verified-package-hashes --dir "$work/verified"; then
  echo "Verified package hashes are unavailable for $tag. Rerun its release workflow, then retry $manager." >&2
  exit 1
fi
gh release download "$tag" --pattern "$asset" --dir "$work"
if ! expected=$(awk -v name="$asset" '$2 == name { hash = $1; count++ }
    END { if (count != 1 || length(hash) != 64 || hash ~ /[^0-9a-f]/) exit 1; print hash }' \
    "$work/verified/verified-package-hashes.txt") ||
    ! (cd "$work" && printf '%s  %s\n' "$expected" "$asset" | sha256sum --status -c -); then
  echo "The $asset download does not match the verified release build for $tag." >&2
  exit 1
fi

# Environment-based config is inherited by Git without storing credentials
# in the clone's remote URL, on disk, or in the process arguments.
credential=$(printf 'x-access-token:%s' "$PACKAGE_TOKEN" | base64 -w 0)
unset PACKAGE_TOKEN
if [[ "${GITHUB_ACTIONS:-}" = true ]]; then
  printf '::add-mask::%s\n' "$credential"
fi
export GIT_CONFIG_COUNT=1
export GIT_CONFIG_KEY_0=http.https://github.com/.extraheader
export GIT_CONFIG_VALUE_0="AUTHORIZATION: basic $credential"
unset credential
git clone "https://github.com/$repo.git" "$work/package"
mkdir -p "$work/package/${target%/*}"
cp "$work/$asset" "$work/package/$target"
git -C "$work/package" add "$target"
if git -C "$work/package" diff --cached --quiet; then
  echo "The $manager metadata is already up to date."
  exit 0
fi
git -C "$work/package" -c user.name=github-actions[bot] \
  -c user.email=41898282+github-actions[bot]@users.noreply.github.com commit -m "acm $tag"
git -C "$work/package" push
