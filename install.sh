#!/bin/sh
set -eu

repo="${ACM_REPO:-dotaikit/acm}"
install_dir="${ACM_INSTALL_DIR:-${HOME}/.local/bin}"
version_input="${ACM_VERSION:-latest}"
token="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
fail() {
	echo "acm install: $*" >&2
	exit 1
}

command -v curl >/dev/null 2>&1 || fail "curl is required to download acm"
printf '%s\n' "$repo" | LC_ALL=C grep -Eq '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' ||
	fail "invalid GitHub repository"
tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/acm-install.XXXXXXXX")
stage=
tmp_channel=

cleanup() {
	rm -rf "$tmp_dir"
	[ -z "$stage" ] || rm -rf "$stage"
	[ -z "$tmp_channel" ] || rm -f "$tmp_channel"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

fetch() {
	url="$1"
	out="$2"
	limit="${3:-4194304}"
	accept="${4:-application/vnd.github+json}"

	# The file limit also bounds chunked responses on curl versions that
	# enforce --max-filesize only when Content-Length is present.
	if ! (
		ulimit -f "$((limit / 512 + 1))" || exit
		set -- -q -fsL --proto '=https' --proto-redir '=https' --connect-timeout 10 \
			--speed-limit 1 --speed-time 10 --max-time 3600 --max-filesize "$limit" -H "Accept: $accept"
		if [ -n "$token" ]; then
			set -- "$@" -H "@$tmp_dir/headers"
		fi
		# curl follows redirects internally; signed asset URLs stay out of argv.
		curl "$@" "$url" -o "$out"
	); then
		return 1
	fi
	[ "$(wc -c < "$out")" -le "$limit" ]
}

if [ -z "$token" ] && command -v gh >/dev/null 2>&1; then
	token="$(gh auth token 2>/dev/null || true)"
fi
case "$token" in *[!A-Za-z0-9_.-]*) fail "invalid GitHub token format" ;; esac
(
	umask 077
	if [ -n "$token" ]; then
		printf 'Authorization: Bearer %s\nX-GitHub-Api-Version: 2022-11-28\n' "$token" > "$tmp_dir/headers"
	fi
)

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
darwin | linux) ;;
*) fail "unsupported OS: $os" ;;
esac

machine="$(uname -m)"
case "$machine" in
x86_64 | amd64) arch="amd64" ;;
arm64 | aarch64) arch="arm64" ;;
*) fail "unsupported architecture: $machine" ;;
esac

if [ "$version_input" = "latest" ] || [ -z "$version_input" ]; then
	if [ "${ACM_CHANNEL:-}" = "pre" ]; then
		combined="$tmp_dir/releases.json"
		: > "$combined"
		page=1
		while [ "$page" -le 3 ]; do
			page_json="$tmp_dir/page-${page}.json"
			fetch "https://api.github.com/repos/${repo}/releases?per_page=100&page=${page}" "$page_json" ||
				fail "could not fetch the pre channel release list"
			cat "$page_json" >> "$combined"
			count=$(grep -c '"tag_name"' "$page_json" || true)
			if [ "$count" -lt 100 ]; then
				break
			fi
			page=$((page + 1))
		done
		tag=$(awk '
			function extract(value) {
				sub(/^[^"]*"[^"]*"[[:space:]]*:[[:space:]]*"/, "", value)
				sub(/".*/, "", value)
				return value
			}
			function is_pre(tag) {
				return tag ~ /^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-pre\.[1-9][0-9]*$/
			}
			function is_stable(tag) {
				return tag ~ /^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/
			}
			function number_rank(number) {
				return sprintf("%06d%s", length(number), number)
			}
			function rank(tag,    base, pre, parts, formal) {
				base = tag
				sub(/^v/, "", base)
				formal = 1
				pre = 0
				if (match(base, /-pre\.[1-9][0-9]*$/)) {
					pre = substr(base, RSTART + 5)
					formal = 0
					base = substr(base, 1, RSTART - 1)
				}
				split(base, parts, ".")
				return "v" number_rank(parts[1]) number_rank(parts[2]) number_rank(parts[3]) formal number_rank(pre)
			}
			function finish() {
				if (tag == "") {
					return
				}
				count++
				tags[count] = tag
				pres[count] = preflag
				drafts[count] = draft
				tag = ""
				preflag = ""
				draft = ""
			}
			/"tag_name"/ {
				finish()
				tag = extract($0)
			}
			/"draft":/ {
				draft = ($0 ~ /true/) ? "true" : "false"
			}
			/"prerelease":/ {
				preflag = ($0 ~ /true/) ? "true" : "false"
			}
			END {
				finish()
				best = ""
				best_rank = ""
				for (i = 1; i <= count; i++) {
					if (drafts[i] == "true") {
						continue
					}
					ok = 0
					if (pres[i] == "true" && is_pre(tags[i])) {
						ok = 1
					} else if (pres[i] == "false" && is_stable(tags[i])) {
						ok = 1
					}
					if (!ok) {
						continue
					}
					current_rank = rank(tags[i])
					if (best == "" || current_rank > best_rank) {
						best = tags[i]
						best_rank = current_rank
					}
				}
				if (best != "") {
					print best
				}
			}
		' "$combined")
		[ -n "$tag" ] || fail "could not resolve a pre-release channel release for ${repo}"
	else
		release_json="$tmp_dir/release.json"
		fetch "https://api.github.com/repos/${repo}/releases/latest" "$release_json" ||
			fail "could not fetch a formal release; use ACM_CHANNEL=pre if no formal release exists yet"
		tag="$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$release_json" | head -n 1)"
		[ -n "$tag" ] || fail "could not resolve latest release for ${repo}"
	fi
else
	case "$version_input" in
	v*) tag="$version_input" ;;
	*) tag="v$version_input" ;;
	esac
fi

version="${tag#v}"
case "$version" in ''|*[!A-Za-z0-9.-]*) fail "invalid release version" ;; esac
archive="acm_${version}_${os}_${arch}.tar.gz"
base_url="https://github.com/${repo}/releases/download/${tag}"

fetch_release_asset() {
	name="$1"
	max_bytes="$2"
	if fetch "$base_url/$name" "$tmp_dir/$name" "$max_bytes"; then
		return
	fi
	if [ -n "$token" ]; then
		# Private releases may require the authenticated REST asset URL.
		assets="$tmp_dir/tag-assets.json"
		api="https://api.github.com/repos/$repo/releases"
		if [ ! -s "$assets" ]; then
			fetch "$api/tags/$tag" "$assets" || fail "could not read release metadata"
		fi
		id=$(awk -F '"' -v prefix="$api/assets/" -v name="$name" '
			$2 == "url" {
				id = ""
				if (index($4, prefix) == 1) id = substr($4, length(prefix) + 1)
			}
			$2 == "name" && $4 == name && id ~ /^[0-9]+$/ { print id; exit }
		' "$assets")
		if [ -n "$id" ] && fetch "$api/assets/$id" "$tmp_dir/$name" "$max_bytes" application/octet-stream; then
			return
		fi
	fi
	fail "download failed or exceeded the size limit for $name; check the connection and retry"
}

fetch_release_asset checksums.txt 1048576
fetch_release_asset "$archive" 67108864

(
	cd "$tmp_dir"
	awk -v name="$archive" '$2 == name { print; count++ } END { exit(count != 1) }' \
		checksums.txt > checksums.one || fail "expected one checksum for ${archive}"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -c checksums.one
	else
		expected="$(awk '{print $1}' checksums.one)"
		actual="$(shasum -a 256 "$archive" | awk '{print $1}')"
		[ "$expected" = "$actual" ] || fail "checksum mismatch for ${archive}"
	fi
	ulimit -f 131073
	tar -xOzf "$archive" "${archive%.tar.gz}/acm" > acm
	[ -s acm ] && [ "$(wc -c < acm)" -le 67108864 ] || fail "invalid expanded executable size"
)

binary="$tmp_dir/acm"
[ -f "$binary" ] || fail "release archive did not contain acm binary"

mkdir -p "$install_dir"
[ -w "$install_dir" ] || fail "${install_dir} is not writable"

target="$install_dir/acm"
[ ! -d "$target" ] || fail "install target is a directory"
stage=$(mktemp -d "$install_dir/.acm-install.XXXXXXXX")
cp "$binary" "$stage/acm"
chmod 0755 "$stage/acm"
reported=$("$stage/acm" version) || fail "the verified executable could not run version"
case "$reported" in
	"acm $version"|"acm $version "*) ;;
	*) fail "the verified executable reported an unexpected version" ;;
esac
if [ -e "$target" ]; then
	[ -f "$target" ] && [ ! -d "$target.old" ] || fail "invalid executable or rollback path"
	cp -p "$target" "$stage/current"
fi

if [ "${ACM_CHANNEL:-}" = "pre" ] && [ -n "${HOME:-}" ]; then
	(umask 077; mkdir -p "${HOME}/.acm")
	tmp_channel=$(mktemp "${HOME}/.acm/.update.XXXXXXXX")
	printf '%s\n' '{"channel":"pre"}' > "$tmp_channel"
	chmod 600 "$tmp_channel"
	[ ! -d "${HOME}/.acm/update.json" ] || fail "update channel path is a directory"
fi
mv -f "$stage/acm" "$target"
if [ -n "$tmp_channel" ] && ! mv -f "$tmp_channel" "${HOME}/.acm/update.json"; then
	if [ -f "$stage/current" ]; then
		if mv -f "$stage/current" "$target"; then
			fail "could not save the pre channel; the previous executable was restored"
		fi
		recovery=$stage
		stage=
		fail "could not save the pre channel or restore the previous executable; recover it from $recovery/current"
	fi
	if mv -f "$target" "$stage/acm"; then
		fail "could not save the pre channel; the new executable was removed"
	fi
	fail "could not save the pre channel or move the newly installed executable"
fi
if [ -f "$stage/current" ] && ! mv -f "$stage/current" "$target.old"; then
	recovery=$stage
	stage=
	fail "installed the new executable but could not publish acm.old; recover the previous executable from $recovery/current"
fi
echo "installed acm ${version} to ${target}"

case ":$PATH:" in
*":$install_dir:"*) ;;
*)
	echo "add this to your shell profile if acm is not found:"
	echo "  export PATH=\"${install_dir}:\$PATH\""
	;;
esac
