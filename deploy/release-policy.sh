#!/usr/bin/env bash
# Source from the release and package entry points.
formal_tag='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
release_tag="${formal_tag%\$}(-pre\.[1-9][0-9]*)?$"

fetch_withdrawal_policy() (
  local repository=${GH_REPO:-${GITHUB_REPOSITORY:-}} token=${GH_TOKEN:-${GITHUB_TOKEN:-}}
  local policy_dir status size
  [[ ${GH_HOST:-github.com} == github.com ]] || return 1
  if [[ -z "$repository" ]]; then
    repository=$(gh repo view --json nameWithOwner --jq .nameWithOwner) || return 1
  fi
  repository=${repository#github.com/}
  [[ "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || return 1
  if [[ -z "$token" ]]; then
    token=$(gh auth token --hostname github.com) || return 1
  fi
  [[ "$token" =~ ^[A-Za-z0-9_.-]+$ ]] || return 1

  policy_dir=$(mktemp -d) || return 1
  trap 'rm -rf "$policy_dir"' EXIT
  ulimit -f 128 || return 1
  status=$(printf 'Authorization: Bearer %s\n' "$token" |
    curl -q --silent --show-error --proto '=https' --max-time 15 --max-filesize 65536 \
      -H @- -H 'Accept: application/vnd.github.raw+json' -H 'Cache-Control: no-cache' \
      -w '%{http_code}' -o "$policy_dir/policy" \
      "https://api.github.com/repos/$repository/contents/deploy/withdrawn-versions.txt?ref=main") || return 1
  size=$(wc -c < "$policy_dir/policy") || return 1
  [[ "$size" -le 65536 ]] || return 1
  case "$status" in
    200) cat "$policy_dir/policy" ;;
    404) return 0 ;;
    *) return 1 ;;
  esac
)

load_withdrawal_policy() {
  local policy line
  policy=$(fetch_withdrawal_policy) || {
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
