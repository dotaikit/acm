#!/usr/bin/env bash
set -euo pipefail

manager=${1:?package manager required}
tag=${2:?release tag required}
source deploy/release-policy.sh
if [[ ! "$tag" =~ $formal_tag ]]; then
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
  echo "The $manager publication token is unset." >&2
  exit 1
fi

record_status() {
  if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
    printf 'publication=%s\n' "$1" >> "$GITHUB_OUTPUT"
  fi
}

load_withdrawal_policy
if is_withdrawn "$tag"; then
  echo "$tag is withdrawn and cannot be published to $manager." >&2
  exit 1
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
    record_status superseded
    exit 0
  fi
  echo "Update package metadata from the latest formal release." >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh release download "$tag" --dir "$work" --pattern 'checksums.txt' --pattern 'checksums.txt.sig' \
  --pattern "$asset" --pattern "acm_${tag#v}_*.tar.gz" --pattern "acm_${tag#v}_*.zip"
go run ./deploy/release-sign verify -tag "$tag" -sums "$work/checksums.txt"
# Verify the historical metadata and its release archives against the same signed manifest.
(
  cd "$work"
  for platform in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64 windows_amd64 windows_arm64; do
    case "$platform" in windows_*) suffix=zip ;; *) suffix=tar.gz ;; esac
    name="acm_${tag#v}_${platform}.$suffix"
    awk -v name="$name" '$2 == name { print; count++ } END { exit(count != 1) }' checksums.txt | sha256sum --status -c -
  done
  awk -v name="$asset" '$2 == name { print; count++ } END { exit(count != 1) }' checksums.txt | sha256sum --status -c -
)

# Recheck after verification so a retry cannot publish a withdrawn or superseded tag.
load_withdrawal_policy
if is_withdrawn "$tag" || [[ "$(gh release view --json tagName --jq .tagName)" != "$tag" ]]; then
  echo "$tag ceased to be eligible for package publication." >&2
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
  record_status "already current"
  exit 0
fi
git -C "$work/package" -c user.name=github-actions[bot] \
  -c user.email=41898282+github-actions[bot]@users.noreply.github.com commit -m "acm $tag"
git -C "$work/package" push
record_status published
