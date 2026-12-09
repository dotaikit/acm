#!/usr/bin/env bash
set -euo pipefail

tag=${1:?release tag required}
version=${tag#v}
files=(dist/checksums.txt dist/install.sh dist/install.ps1 dist/acm.rb dist/scoop-acm.json)
for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  files+=("dist/acm_${version}_${platform}.tar.gz")
done
for platform in windows_amd64 windows_arm64; do
  files+=("dist/acm_${version}_${platform}.zip")
done
for file in "${files[@]}"; do
  test -s "$file"
done
(cd dist && sha256sum -c checksums.txt)

if ! draft=$(gh release view "$tag" --json isDraft --jq .isDraft); then
  # A failed lookup cannot authorize modifications to an existing release.
  # Creating a draft fails if the tag already has a release.
  gh release create "$tag" --verify-tag --draft --title "$tag" --generate-notes
  draft=true
elif [[ "$draft" != true && "$draft" != false ]]; then
  echo "Could not determine publication state for $tag." >&2
  exit 1
fi

if [[ "$draft" == true ]]; then
  uploaded=$(gh release view "$tag" --json assets --jq '.assets[] | [.name, .state, .size] | @tsv')
  for file in "${files[@]}"; do
    name=${file##*/}
    asset=$(awk -F '\t' -v name="$name" '$1 == name { print; exit }' <<< "$uploaded")
    if [[ -z "$asset" ]]; then
      gh release upload "$tag" "$file"
    else
      IFS=$'\t' read -r _ state size <<< "$asset"
      if [[ "$state" != uploaded || "$size" != "$(wc -c < "$file")" ]]; then
        echo "Replacing incomplete draft asset $name."
        gh release upload "$tag" "$file" --clobber
      fi
    fi
  done
fi

verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
gh release download "$tag" --dir "$verify_dir"
if ! diff -u <(printf '%s\n' "${files[@]##*/}" | LC_ALL=C sort) \
    <(find "$verify_dir" -mindepth 1 -maxdepth 1 -printf '%f\n' | LC_ALL=C sort); then
  echo "Release asset inventory does not match this build." >&2
  exit 1
fi
for file in "${files[@]}"; do
  if ! cmp -s "$file" "$verify_dir/${file##*/}"; then
    echo "Release asset ${file##*/} differs from this build. Inspect the release before retrying." >&2
    exit 1
  fi
done

case "$tag" in
  *-pre.*) expected_pre=true ;;
  *) expected_pre=false ;;
esac
if [[ "$draft" == false ]]; then
  prerelease=$(gh release view "$tag" --json isPrerelease --jq .isPrerelease)
  if [[ "$prerelease" != "$expected_pre" ]]; then
    echo "Published release $tag has an unexpected pre-release setting." >&2
    exit 1
  fi
fi

latest=false
if [[ "$expected_pre" == true ]]; then
  if [[ "$draft" == true ]]; then
    gh release edit "$tag" --draft=false --prerelease --latest=false
  fi
else
  formal='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
  [[ "$tag" =~ $formal ]]
  published=$(gh api --paginate 'repos/{owner}/{repo}/releases?per_page=100' \
    --jq '.[] | select(.draft == false and .prerelease == false and .published_at != null) | .tag_name')
  highest=$(
    printf '%s\n' "$published" "$tag" |
      grep -E "$formal" | LC_ALL=C sort -V | tail -n 1
  )
  if [[ "$tag" == "$highest" ]]; then latest=true; fi
  if [[ "$draft" == true ]]; then
    gh release edit "$tag" --draft=false "--latest=$latest"
  fi
  # A rerun or out-of-order publication also repairs drift in GitHub's Latest pointer.
  designated=$(gh release view --json tagName --jq .tagName) || designated=
  if [[ "$designated" != "$highest" ]]; then
    gh release edit "$highest" --latest=true
  fi
fi
echo "Verified the published assets for $tag (Latest: $latest)."
(cd dist && sha256sum acm.rb scoop-acm.json) > verified-package-hashes.txt
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  printf 'latest=%s\n' "$latest" >> "$GITHUB_OUTPUT"
fi
