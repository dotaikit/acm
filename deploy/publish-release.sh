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

if draft=$(gh release view "$tag" --json isDraft --jq .isDraft); then
  if [[ "$draft" != true ]]; then
    echo "Release $tag is already published. Its assets were left alone." >&2
    exit 1
  fi
else
  # A failed lookup cannot authorize modifications to an existing release.
  # Creating a draft fails if the tag already has a release.
  gh release create "$tag" --verify-tag --draft --title "$tag" --generate-notes
fi

uploaded=$(gh release view "$tag" --json assets --jq '.assets[].name')
for file in "${files[@]}"; do
  if ! grep -Fxq "${file##*/}" <<< "$uploaded"; then
    gh release upload "$tag" "$file"
  fi
done

verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
gh release download "$tag" --dir "$verify_dir"
if ! diff -u <(printf '%s\n' "${files[@]##*/}" | LC_ALL=C sort) \
    <(find "$verify_dir" -mindepth 1 -maxdepth 1 -printf '%f\n' | LC_ALL=C sort); then
  echo "Draft asset inventory does not match this build." >&2
  exit 1
fi
for file in "${files[@]}"; do
  if ! cmp -s "$file" "$verify_dir/${file##*/}"; then
    echo "Draft asset ${file##*/} differs from this build. Inspect the draft before retrying." >&2
    exit 1
  fi
done

case "$tag" in
  *-pre.*) gh release edit "$tag" --draft=false --prerelease --latest=false ;;
  *) gh release edit "$tag" --draft=false --latest ;;
esac
