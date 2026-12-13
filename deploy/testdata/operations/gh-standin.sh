#!/usr/bin/env bash
set -euo pipefail
printf 'gh [stand-in] %s\n' "$*" >&2
case "$1 $2" in
  'release create'|'release upload'|'release edit') printf '%s\n' "$*" >> "$FIXTURE_REMOTE/mutations" ;;
esac
case "$1 $2" in
  'release view')
    case "$*" in
      *'--json isDraft,isPrerelease'*) [[ $(cat "$FIXTURE_REMOTE/draft") == false && $(cat "$FIXTURE_REMOTE/prerelease") == false ]] && echo true || echo false ;;
      *'--json isDraft'*) cat "$FIXTURE_REMOTE/draft" ;;
      *'--json isPrerelease'*) cat "$FIXTURE_REMOTE/prerelease" ;;
      *'--json tagName'*) cat "$FIXTURE_REMOTE/latest" ;;
      *'--json assets'*)
        for file in "$FIXTURE_REMOTE/assets/"*; do
          state=uploaded
          if [[ ! -s "$file" ]]; then state=new; fi
          printf '%s\t%s\t%s\n' "${file##*/}" "$state" "$(wc -c < "$file")"
        done ;;
      *) exit 99 ;;
    esac ;;
  'release create')
    test ! -e "$FIXTURE_REMOTE/draft"
    printf 'true\n' > "$FIXTURE_REMOTE/draft"
    printf 'false\n' > "$FIXTURE_REMOTE/prerelease" ;;
  'release upload') cp "$4" "$FIXTURE_REMOTE/assets/" ;;
  'release download')
    assets="$FIXTURE_REMOTE/assets"
    if [[ "$3" == v0.4.0 ]]; then assets="$FIXTURE_REMOTE/higher"; fi
    shift 3
    patterns=()
    while [[ $# -gt 0 ]]; do
      case "$1" in --pattern) patterns+=("$2") ;; --dir) target=$2 ;; *) exit 99 ;; esac
      shift 2
    done
    if [[ ${#patterns[@]} == 0 ]]; then patterns=('*'); fi
    for file in "$assets/"*; do
      [[ -f "$file" ]] || continue
      for pattern in "${patterns[@]}"; do
        if [[ ${file##*/} == $pattern ]]; then cp "$file" "$target/"; break; fi
      done
    done ;;
  'release edit')
    for arg in "$@"; do
      case "$arg" in
        --draft=false) printf 'false\n' > "$FIXTURE_REMOTE/draft" ;;
        --latest=true) printf '%s\n' "$3" > "$FIXTURE_REMOTE/latest" ;;
        --prerelease=*) printf '%s\n' "${arg#*=}" > "$FIXTURE_REMOTE/prerelease" ;;
      esac
    done ;;
  'api --paginate') cat "$FIXTURE_REMOTE/published" ;;
  'api -H') cat "$FIXTURE_REMOTE/withdrawn" ;;
  *) exit 99 ;;
esac
