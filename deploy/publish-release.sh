#!/usr/bin/env bash
set -euo pipefail

mode=publish
if [[ "${1:-}" == --reconcile-latest ]]; then
  mode=reconcile
  shift
fi
tag=${1:?release tag required}
source deploy/release-policy.sh
[[ "$tag" =~ $release_tag ]] || { echo "Invalid release tag." >&2; exit 1; }
load_withdrawal_policy
if is_withdrawn "$tag"; then
  echo "$tag is withdrawn and cannot be published." >&2
  exit 1
fi
verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT

release_files() {
  local version=${1#v}
  printf '%s\n' checksums.txt checksums.txt.sig checksums.txt.sshsig install.sh install.ps1 acm.rb scoop-acm.json \
    "acm_${version}"_{linux_amd64,linux_arm64,darwin_amd64,darwin_arm64}.tar.gz \
    "acm_${version}"_{windows_amd64,windows_arm64}.zip
  if [[ "$1" =~ $formal_tag ]]; then printf '%s\n' performance-gate.txt; fi
}

verify_release_assets() {
  local candidate=$1 dir=$2 signer file
  if [[ "$candidate" =~ $formal_tag ]]; then
    bash deploy/check-performance-gate.sh "$candidate" "$dir/performance-gate.txt" || return 1
  fi
  signer=$(go run ./deploy/release-sign verify -tag "$candidate" -sums "$dir/checksums.txt" -print-signer) || return 1
  if ! grep -Fxq "acm_release_signer='$signer'" "$dir/install.sh" ||
     ! grep -Fxq "\$AcmReleaseSigner = '$signer'" "$dir/install.ps1"; then
    echo "The installers must embed the same release public key as acm." >&2
    return 1
  fi
  printf '%s\n' "$signer" > "$verify_dir/allowed_signers"
  ssh-keygen -Y verify -f "$verify_dir/allowed_signers" -I acm-release -n acm-release \
    -s "$dir/checksums.txt.sshsig" < "$dir/checksums.txt" || return 1
  (
    cd "$dir" || exit 1
    while IFS= read -r file; do
      case "$file" in checksums.txt|checksums.txt.sig|checksums.txt.sshsig) continue ;; esac
      if ! awk -v name="$file" '$2 == name { print; count++ } END { exit(count != 1) }' checksums.txt |
           sha256sum -c -; then
        echo "Invalid or unsigned release asset $file for $candidate." >&2
        exit 1
      fi
    done < <(release_files "$candidate")
  )
}

if [[ "$mode" == reconcile ]]; then
  if [[ ! "$tag" =~ $formal_tag ]]; then
    echo "Latest reconciliation requires a formal release tag." >&2
    exit 1
  fi
  sh deploy/check-release-ref.sh "$tag"
  if [[ "$(highest_formal_release)" != "$tag" ||
        "$(gh release view "$tag" --json isDraft,isPrerelease --jq '.isDraft == false and .isPrerelease == false')" != true ]]; then
    echo "$tag must be the highest eligible published formal release." >&2
    exit 1
  fi
  mkdir "$verify_dir/assets"
  gh release download "$tag" --dir "$verify_dir/assets"
  verify_release_assets "$tag" "$verify_dir/assets"
  load_withdrawal_policy
  if is_withdrawn "$tag" || [[ "$(highest_formal_release)" != "$tag" ]]; then
    echo "Release eligibility changed during Latest reconciliation." >&2
    exit 1
  fi
  designated=$(gh release view --json tagName --jq .tagName) || designated=
  if [[ "$designated" != "$tag" ]]; then
    gh release edit "$tag" --latest=true
  fi
  [[ "$(gh release view --json tagName --jq .tagName)" == "$tag" ]]
  [[ "$(gh release view "$tag" --json isDraft,isPrerelease --jq '.isDraft == false and .isPrerelease == false')" == true ]]
  echo "Verified published assets for $tag and confirmed it is Latest."
  exit 0
fi

sh deploy/check-release-ref.sh "$tag"
bash deploy/check-performance-gate.sh "$tag"
mapfile -t names < <(release_files "$tag")
files=("${names[@]/#/dist/}")
verify_release_assets "$tag" dist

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

release_assets="$verify_dir/assets"
mkdir "$release_assets"
gh release download "$tag" --dir "$release_assets"
if ! diff -u <(printf '%s\n' "${files[@]##*/}" | LC_ALL=C sort) \
    <(find "$release_assets" -mindepth 1 -maxdepth 1 -printf '%f\n' | LC_ALL=C sort); then
  echo "Release asset inventory does not match this build." >&2
  exit 1
fi
for file in "${files[@]}"; do
  if ! cmp -s "$file" "$release_assets/${file##*/}"; then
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

# Read policy again after upload and before promotion.
load_withdrawal_policy
if is_withdrawn "$tag"; then
  echo "$tag was withdrawn during publication." >&2
  exit 1
fi

latest=false
if [[ "$expected_pre" == true ]]; then
  if [[ "$draft" == true ]]; then
    gh release edit "$tag" --draft=false --prerelease=true --latest=false
  fi
else
  highest=$(highest_formal_release "$tag")
  if [[ "$tag" == "$highest" ]]; then latest=true; fi
  designated=$(gh release view --json tagName --jq .tagName) || designated=
  reconcile=false
  if [[ "$highest" != "$tag" && "$designated" != "$highest" ]]; then
    candidate_assets="$verify_dir/candidate"
    mkdir "$candidate_assets"
    if ! gh release download "$highest" --dir "$candidate_assets" ||
       ! verify_release_assets "$highest" "$candidate_assets"; then
      echo "Cannot mark $highest Latest without its passing gate and verified signed assets. Run publication for $highest." >&2
      exit 1
    fi
    load_withdrawal_policy
    if is_withdrawn "$highest" || is_withdrawn "$tag"; then
      echo "Release eligibility changed during Latest reconciliation. Retry publication." >&2
      exit 1
    fi
    reconcile=true
  fi
  if [[ "$draft" == true ]]; then
    gh release edit "$tag" --draft=false --prerelease=false "--latest=$latest"
  fi
  designated=$(gh release view --json tagName --jq .tagName) || designated=
  if [[ "$designated" != "$highest" && ( "$highest" == "$tag" || "$reconcile" == true ) ]]; then
    gh release edit "$highest" --latest=true
  fi
fi

[[ "$(gh release view "$tag" --json isDraft --jq .isDraft)" == false ]]
[[ "$(gh release view "$tag" --json isPrerelease --jq .isPrerelease)" == "$expected_pre" ]]
if [[ "$expected_pre" == false ]]; then
  [[ "$(gh release view --json tagName --jq .tagName)" == "$highest" ]]
elif designated=$(gh release view --json tagName --jq .tagName 2>/dev/null); then
  [[ "$designated" != "$tag" ]]
fi
echo "Verified the published assets for $tag (Latest: $latest)."
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  printf 'latest=%s\n' "$latest" >> "$GITHUB_OUTPUT"
fi
