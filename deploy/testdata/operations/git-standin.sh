#!/bin/sh
set -eu
case "$1" in
  merge-base)
    printf 'git [stand-in] %s\n' "$*"
    case "$*" in
      'merge-base --is-ancestor v0.1.0^{commit} refs/remotes/origin/main'|\
      'merge-base --is-ancestor v0.2.0^{commit} refs/remotes/origin/main'|\
      'merge-base --is-ancestor v0.4.0^{commit} refs/remotes/origin/main'|\
      'merge-base --is-ancestor v0.3.0-pre.1^{commit} refs/remotes/origin/dev'|\
      'merge-base --is-ancestor v0.3.0-pre.2^{commit} refs/remotes/origin/main') exit 0 ;;
      *) exit 1 ;;
    esac ;;
  show)
    case "$2" in
      'v0.1.0^{commit}:.github/workflows/release.yml')
        printf 'run: gh release create\n' ;;
      'v0.2.0^{commit}:.github/workflows/release.yml'|'v0.4.0^{commit}:.github/workflows/release.yml')
        cat "$FIXTURE_RELEASE_WORKFLOW" ;;
      *) exit 1 ;;
    esac ;;
  rev-parse)
    test "$2" = --verify
    case "$3" in
      v0.4.0\^\{commit\}) printf '%s\n' 4444444444444444444444444444444444444444 ;;
      *) printf '%s\n' "$FIXTURE_COMMIT" ;;
    esac ;;
  clone)
    echo 'git [stand-in] clone package workspace'
    case "$2" in
      https://github.com/dotaikit/homebrew-tap.git) manager=homebrew ;;
      https://github.com/dotaikit/scoop-bucket.git) manager=scoop ;;
      *) exit 99 ;;
    esac
    mkdir "$3"
    printf '%s\n' "$manager" > "$3/manager" ;;
  -C)
    directory=$2
    shift 2
    printf 'git [stand-in] %s\n' "$1"
    case "$1" in
      add) test -s "$directory/$2" ;;
      diff) exit 1 ;;
      -c) exit 0 ;;
      push)
        test "$(cat "$directory/manager")" != "${FIXTURE_FAIL_MANAGER:-}"
        case "$(cat "$directory/manager")" in
          homebrew) cp "$directory/Formula/acm.rb" "$FIXTURE_PUBLISHED/homebrew" ;;
          scoop) cp "$directory/bucket/acm.json" "$FIXTURE_PUBLISHED/scoop" ;;
          *) exit 99 ;;
        esac ;;
      *) exit 99 ;;
    esac ;;
  *) exit 99 ;;
esac
