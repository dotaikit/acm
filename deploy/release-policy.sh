#!/usr/bin/env bash
# Source from the release and package entry points.
formal_tag='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
release_tag="${formal_tag%\$}(-pre\.[1-9][0-9]*)?$"

load_withdrawal_policy() {
  local policy line
  policy=$(gh api -H 'Accept: application/vnd.github.raw+json' -H 'Cache-Control: no-cache' \
    'repos/{owner}/{repo}/contents/deploy/withdrawn-versions.txt?ref=main') || {
    echo "Could not read the withdrawal policy on main." >&2
    return 1
  }
  withdrawn=()
  while IFS= read -r line; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    [[ -n "$line" && "$line" != \#* ]] || continue
    if [[ ! "$line" =~ $release_tag ]]; then
      echo "Invalid withdrawn release tag on main." >&2
      return 1
    fi
    withdrawn+=("$line")
  done <<< "$policy"
}

is_withdrawn() {
  local entry
  for entry in "${withdrawn[@]}"; do
    [[ "$1" != "$entry" ]] || return 0
  done
  return 1
}

highest_formal_release() {
  local published candidate
  published=$(gh api --paginate 'repos/{owner}/{repo}/releases?per_page=100' \
    --jq '.[] | select(.draft == false and .prerelease == false and .published_at != null) | .tag_name') || return 1
  {
    while IFS= read -r candidate; do
      if [[ "$candidate" =~ $formal_tag ]] && ! is_withdrawn "$candidate"; then
        printf '%s\n' "$candidate"
      fi
    done <<< "$published"
    if [[ -n "${1:-}" ]] && ! is_withdrawn "$1"; then printf '%s\n' "$1"; fi
  } | LC_ALL=C sort -V | tail -n 1
}
