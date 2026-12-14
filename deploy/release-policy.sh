#!/usr/bin/env bash
# Source from the release and package entry points.
formal_tag='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
release_tag="${formal_tag%\$}(-pre\.[1-9][0-9]*)?$"

highest_formal_release() {
  local published candidate
  published=$(gh api --paginate 'repos/{owner}/{repo}/releases?per_page=100' \
    --jq '.[] | select(.draft == false and .prerelease == false and .published_at != null) | .tag_name') || return 1
  {
    while IFS= read -r candidate; do
      if [[ "$candidate" =~ $formal_tag ]]; then
        printf '%s\n' "$candidate"
      fi
    done <<< "$published"
  } | LC_ALL=C sort -V | tail -n 1
}
