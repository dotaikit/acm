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
if [[ "$(gh release view --json tagName --jq .tagName)" != "$tag" ]]; then
  echo "Update package metadata from the latest formal release." >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh release download "$tag" --pattern "$asset" --dir "$work"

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
