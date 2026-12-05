#!/bin/sh
set -eu

repo="${ACM_REPO:-dotaikit/acm}"
install_dir="${ACM_INSTALL_DIR:-${HOME}/.local/bin}"
version_input="${ACM_VERSION:-latest}"
token="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
tmp_dir="${TMPDIR:-/tmp}/acm-install.$$"

cleanup() {
	rm -rf "$tmp_dir"
}
trap cleanup EXIT INT TERM

fail() {
	echo "acm install: $*" >&2
	exit 1
}

fetch() {
	url="$1"
	out="$2"

	if command -v curl >/dev/null 2>&1; then
		if [ -n "$token" ]; then
			curl -fsSL \
				-H "Authorization: Bearer $token" \
				-H "X-GitHub-Api-Version: 2022-11-28" \
				"$url" -o "$out"
		else
			curl -fsSL "$url" -o "$out"
		fi
		return
	fi

	if command -v wget >/dev/null 2>&1; then
		if [ -n "$token" ]; then
			wget -q \
				--header="Authorization: Bearer $token" \
				--header="X-GitHub-Api-Version: 2022-11-28" \
				-O "$out" "$url"
		else
			wget -q -O "$out" "$url"
		fi
		return
	fi

	fail "curl or wget is required"
}

mkdir -p "$tmp_dir"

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
	if command -v gh >/dev/null 2>&1; then
		tag="$(gh release view -R "$repo" --json tagName -q .tagName 2>/dev/null || true)"
	else
		tag=""
	fi
	if [ -z "$tag" ]; then
		release_json="$tmp_dir/release.json"
		fetch "https://api.github.com/repos/${repo}/releases/latest" "$release_json"
		tag="$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$release_json" | head -n 1)"
	fi
	[ -n "$tag" ] || fail "could not resolve latest release for ${repo}"
else
	case "$version_input" in
	v*) tag="$version_input" ;;
	*) tag="v$version_input" ;;
	esac
fi

version="${tag#v}"
archive="acm_${version}_${os}_${arch}.tar.gz"
base_url="https://github.com/${repo}/releases/download/${tag}"

if command -v gh >/dev/null 2>&1; then
	if ! gh release download "$tag" -R "$repo" -p "$archive" -p checksums.txt -D "$tmp_dir" --clobber >/dev/null 2>&1; then
		fetch "${base_url}/${archive}" "$tmp_dir/$archive"
		fetch "${base_url}/checksums.txt" "$tmp_dir/checksums.txt"
	fi
else
	fetch "${base_url}/${archive}" "$tmp_dir/$archive"
	fetch "${base_url}/checksums.txt" "$tmp_dir/checksums.txt"
fi

(
	cd "$tmp_dir"
	grep "[[:space:]]${archive}$" checksums.txt > checksums.one || fail "checksum for ${archive} not found"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -c checksums.one
	else
		expected="$(awk '{print $1}' checksums.one)"
		actual="$(shasum -a 256 "$archive" | awk '{print $1}')"
		[ "$expected" = "$actual" ] || fail "checksum mismatch for ${archive}"
	fi
	tar -xzf "$archive"
)

binary="$tmp_dir/acm_${version}_${os}_${arch}/acm"
[ -f "$binary" ] || fail "release archive did not contain acm binary"

mkdir -p "$install_dir"
[ -w "$install_dir" ] || fail "${install_dir} is not writable"

target="$install_dir/acm"
tmp_target="${target}.tmp.$$"
cp "$binary" "$tmp_target"
chmod 0755 "$tmp_target"
mv "$tmp_target" "$target"

echo "installed acm ${version} to ${target}"

case ":$PATH:" in
*":$install_dir:"*) ;;
*)
	echo "add this to your shell profile if acm is not found:"
	echo "  export PATH=\"${install_dir}:\$PATH\""
	;;
esac
