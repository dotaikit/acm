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

case "${ACM_CHANNEL:-}" in
	""|stable|pre) ;;
	*) fail "ACM_CHANNEL must be stable or pre" ;;
esac

# Replace this placeholder with the allowed signer line from release-sign keygen.
acm_release_signer='acm-release ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ21lZzT5PgE+o0qhJMqLdL8q0loSuHplzxGeppG5sdc'

acm_probe() (
	trap - EXIT
	# Keep descendants from holding the caller's output pipe open.
	probe_dir=$(mktemp -d "${TMPDIR:-/tmp}/acm-probe.XXXXXXXX") || exit 1
	unset GH_TOKEN GITHUB_TOKEN
	if [ "$1" = --legacy-lock ]; then
		shift
		"$@" <&3 > "$probe_dir/out" 2> "$probe_dir/err" 3<&- &
	else
		"$@" <&3 > "$probe_dir/out" 2> "$probe_dir/err" 3<&- 9>&- &
	fi
	probe_pid=$!
	(
		sleep 5 &
		timer=$!
		trap 'kill "$timer" 2>/dev/null || :; exit 0' TERM
		wait "$timer" || exit
		kill -KILL "$probe_pid" 2>/dev/null || :
	) </dev/null >/dev/null 2>&1 3<&- 9>&- &
	watchdog=$!
	# Only the process that reads the output should remove it.
	trap 'rm -rf "$probe_dir"' EXIT
	probe_status=0
	wait "$probe_pid" || probe_status=$?
	kill "$watchdog" 2>/dev/null || :
	wait "$watchdog" 2>/dev/null || :
	cat "$probe_dir/out" || exit 1
	cat "$probe_dir/err" >&2 || exit 1
	exit "$probe_status"
) 3<&0

command -v curl >/dev/null 2>&1 || fail "curl is required to download acm"
curl_version=$(acm_probe curl -q --version) || fail "could not read the curl version"
if ! printf '%s\n' "$curl_version" | awk 'NR == 1 {
	split($2, v, ".")
	exit !(v[1] > 7 || (v[1] == 7 && v[2] >= 83))
} END { if (NR == 0) exit 1 }'; then
	fail "curl 7.83.0 or newer is required; update curl or use the manual release download in the README"
fi
printf '%s\n' "$repo" | LC_ALL=C grep -Eq '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' ||
	fail "invalid GitHub repository"
tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/acm-install.XXXXXXXX")
stage=
tmp_channel=
lock_dir=

cleanup() {
	rm -rf "$tmp_dir"
	[ -z "$stage" ] || rm -rf "$stage"
	[ -z "$tmp_channel" ] || rm -f "$tmp_channel"
	if [ -n "$lock_dir" ]; then
		rm -f "$lock_dir/pid"
		rmdir "$lock_dir"
	fi
}
trap cleanup EXIT
trap 'exit 1' INT TERM

fetch() (
	url="$1"
	out="$2"
	limit="${3:-4194304}"
	kind="$4"
	transport="$5"

	ulimit -f "$((limit / 512 + 1))" || exit
	case "$kind" in
		metadata) accept=application/vnd.github+json; deadline=15 ;;
		policy) accept=application/vnd.github.raw+json; deadline=15 ;;
		asset) accept=application/octet-stream; deadline=3600 ;;
		*) exit 1 ;;
	esac
	set -- -q -fsS --proto '=https' --proto-redir '=https' --connect-timeout 10 \
		--speed-limit 1 --speed-time 10 --max-time "$deadline" --max-filesize "$limit" -H "Accept: $accept"
	if [ "$kind" = policy ]; then set -- "$@" --no-fail -H 'Cache-Control: no-cache'; fi
	case "$transport" in
		api)
			case "$url" in https://api.github.com/repos/"$repo"/releases*|https://api.github.com/repos/"$repo"/contents/deploy/withdrawn-versions.txt\?ref=main) ;; *) exit 1 ;; esac
			if [ -n "$token" ]; then set -- "$@" -H "@$tmp_dir/headers"; fi
			if ! response=$(curl "$@" -w '%{http_code} %{redirect_url}' "$url" -o "$out"); then
				if [ "$kind" != policy ] && [ "$response" = '404 ' ]; then exit 44; fi
				exit 1
			fi
			case "$response" in
				'200 ') ;;
				'404 ')
					if [ "$kind" = policy ]; then [ "$(wc -c < "$out")" -le "$limit" ] || exit 1; fi
					exit 44 ;;
				30[12378]\ https://*)
					[ "$accept" = application/octet-stream ] || exit 1
					redirect="${response#* }"
					case "$redirect" in *[[:space:]]*|*\"*|*\\*) exit 1 ;; esac
					# Start a fresh unauthenticated request and keep the signed URL out of argv.
					fetch "$redirect" "$out" "$limit" "$kind" signed || exit
					;;
				*) exit 1 ;;
			esac ;;
		signed)
			printf 'url = "%s"\n' "$url" | curl "$@" -L -K - -o "$out" || exit ;;
		public)
			curl "$@" -L "$url" -o "$out" || exit ;;
		*) exit 1 ;;
	esac
	[ "$(wc -c < "$out")" -le "$limit" ]
)

os="$(acm_probe uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
darwin | linux) ;;
*) fail "unsupported OS: $os" ;;
esac

# uname -m reports x86_64 in a Rosetta shell. Apple Silicon can run the
# native arm64 build even then: hw.optional.arm64 is 1 on those machines.
arch=
if [ "$os" = darwin ]; then
	if [ "$(acm_probe sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
		arch=arm64
	fi
fi
if [ -z "$arch" ]; then
	machine="$(acm_probe uname -m)"
	case "$machine" in
	x86_64 | amd64) arch="amd64" ;;
	arm64 | aarch64) arch="arm64" ;;
	*) fail "unsupported architecture: $machine" ;;
	esac
fi

formal_version='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
release_version="$formal_version(-pre\.[1-9][0-9]*)?"

read_release_json() {
	# Assign release and asset roles only to objects at their expected paths.
	LC_ALL=C ACM_RELEASE_VERSION_PATTERN="^v?$release_version$" awk \
		-v mode="$1" -v wanted="${3:-}" -v policy="$tmp_dir/withdrawn" '
		function string_token(    start, char, escape, hex, code, i) {
			start = cursor
			while (cursor <= line_end) {
				char = substr(line, cursor++, 1)
				if (char == "\"") {
					value = value substr(line, start, cursor - start - 1)
					return "string"
				}
				if (char ~ /[\001-\037]/) exit 1
				if (char != "\\") continue
				value = value substr(line, start, cursor - start - 1)
				escape = substr(line, cursor++, 1)
				if (escape == "u") {
					hex = tolower(substr(line, cursor, 4))
					if (length(hex) != 4 || hex ~ /[^0-9a-f]/) exit 1
					cursor += 4
					code = 0
					for (i = 1; i <= 4; i++) {
						code = 16 * code + index("0123456789abcdef", substr(hex, i, 1)) - 1
					}
					# The fields and identifiers we use are ASCII. Keep
					# other code points as escapes so they cannot match.
					value = value (code > 0 && code < 128 ? sprintf("%c", code) : "\\u" hex)
				} else if (escape in escapes) {
					value = value escapes[escape]
				} else {
					exit 1
				}
				start = cursor
			}
			exit 1
		}
		function next_token(    char, start, status) {
			value = ""
			while (1) {
				if (cursor > line_end) {
					status = getline line
					if (status < 0) exit 1
					if (status == 0) { token = "eof"; return }
					cursor = 1
					line_end = length(line)
					continue
				}
				char = substr(line, cursor++, 1)
				if (char !~ /[ \t\r]/) break
			}
			if (char == "\"") {
				token = string_token()
			} else if (index("{}[],:", char)) {
				token = char
			} else {
				start = cursor - 1
				while (cursor <= line_end && substr(line, cursor, 1) ~ /[0-9A-Za-z.+-]/) cursor++
				value = substr(line, start, cursor - start)
				if (value == "true" || value == "false" || value == "null") token = value
				else if (value ~ /^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$/) token = "number"
				else exit 1
			}
		}
		function number_rank(number) {
			return sprintf("%07d%s", length(number), number)
		}
		function emit_release(    version, pre, parts, rank) {
			sub(/^[[:space:]]+/, "", tag)
			sub(/[[:space:]]+$/, "", tag)
			pre = tag ~ /-pre\./
			version = tag
			sub(/^v/, "", version)
			if (mode != "stable" && withdrawn[version]) return
			if (mode == "formal-list" && pre) return
			if (draft || pre != prerelease || tag !~ version_pattern) return
			if (mode == "stable") {
				if (!pre) print tag, (raw == 1 && sshsig == 1 ? "signed" : "unsigned")
				return
			}
			if (raw != 1 || sshsig != 1) return
			split(version, parts, /[.-]/)
			rank = number_rank(parts[1]) number_rank(parts[2]) number_rank(parts[3])
			rank = rank (pre ? "0" number_rank(parts[5]) : "1")
			print rank, tag
		}
		function object(role, depth,    field, child, seen_draft, seen_pre, seen_tag) {
			if (role == "release") { tag = ""; draft = prerelease = raw = sshsig = 0 }
			if (role == "asset") { name = id = "" }
			next_token()
			if (token != "}") {
				while (1) {
					if (token != "string") exit 1
					field = value
					next_token()
					if (token != ":") exit 1
					next_token()
					child = ""
					if (role == "release") {
						if (field == "tag_name") {
							if (mode == "stable" && (seen_tag++ || token != "string")) exit 1
							if (token == "string") tag = value
							else if (token != "null") exit 1
						} else if (field == "draft" || field == "prerelease") {
							if (mode == "stable" && ((token != "true" && token != "false") ||
								(field == "draft" ? seen_draft++ : seen_pre++))) exit 1
							if (token != "true" && token != "false" && token != "null") exit 1
							if (token != "null") {
								if (field == "draft") draft = token == "true"
								else prerelease = token == "true"
							}
						}
					} else if (role == "asset") {
						if (field == "name" && token == "string") name = value
						if (field == "id" && token == "number" && value ~ /^[0-9]+$/) id = value
					}
					if ((role == "release" || role == "metadata") && field == "assets") {
						child = "asset list"
						if (token != "[" && token != "null") exit 1
					}
					parse_value(child, depth + 1)
					if (token == "}") break
					if (token != ",") exit 1
					next_token()
				}
			}
			if (role == "release") {
				if (mode == "stable" && !(seen_draft && seen_pre && seen_tag)) exit 1
				emit_release()
			}
			if (role == "asset") {
				if (name == "checksums.txt.sig") raw++
				if (name == "checksums.txt.sshsig") sshsig++
				if (name == wanted && id != "" && asset_id == "") asset_id = id
			}
			next_token()
		}
		function array(role, depth,    item) {
			if (role == "release list") item = "release"
			if (role == "asset list") item = "asset"
			next_token()
			if (token != "]") {
				while (1) {
					if (item != "" && token != "{" && token != "null") exit 1
					if (item == "release" && ++count > 100) exit 1
					parse_value(item, depth + 1)
					if (token == "]") break
					if (token != ",") exit 1
					next_token()
				}
			}
			next_token()
		}
		function parse_value(role, depth) {
			if (depth > 64) exit 1
			if (token == "{") object(role, depth)
			else if (token == "[") array(role, depth)
			else if (token ~ /^(string|number|true|false|null)$/) next_token()
			else exit 1
		}
		BEGIN {
			escapes["\""] = "\""; escapes["\\"] = "\\"; escapes["/"] = "/"
			escapes["b"] = "\b"; escapes["f"] = "\f"; escapes["n"] = "\n"
			escapes["r"] = "\r"; escapes["t"] = "\t"
			version_pattern = ENVIRON["ACM_RELEASE_VERSION_PATTERN"]
			if (mode == "pre" || mode == "formal-list") {
				while ((getline line < policy) > 0) {
					sub(/^v/, "", line)
					withdrawn[line] = 1
				}
				close(policy)
			}
			cursor = 1
			next_token()
			if ((mode == "pre" || mode == "formal-list") && token == "[") parse_value("release list", 0)
			else if (mode == "stable" && token == "{") parse_value("release", 0)
			else if (mode == "assets" && token == "{") parse_value("metadata", 0)
			else exit 1
			if (token != "eof") exit 1
			if (mode == "pre" || mode == "formal-list") print count + 0
			if (mode == "assets" && asset_id != "") print asset_id
			exit
		}
	' "$2"
}

require_legacy_lock() {
	[ "${ACM_ALLOW_LEGACY_UNLOCKED:-}" = 1 ] ||
	fail "the candidate cannot take the legacy lock without flock. Install flock and retry, or confirm no older acm upgrade is running or will start during replacement, then retry with ACM_ALLOW_LEGACY_UNLOCKED=1"
}

secure_install_directory() {
	dir=$1
	(umask 077; mkdir -p "$dir")
	[ -d "$dir" ] && [ ! -L "$dir" ] || fail "managed path $dir must be a directory"
	[ -O "$dir" ] || fail "managed path $dir is owned by another user. Verify its contents, then have an administrator run: sudo chown $(id -u) \"$dir\""
	chmod go-w "$dir" || fail "could not secure managed directory $dir"
}

warn_writable_ancestors() (
	[ -n "${HOME:-}" ] || exit 0
	dir=$1
	while [ ! -d "$dir" ]; do
		dir=$(dirname -- "$dir")
	done
	newline='
'
	seen=$newline
	check_path() {
		home_dir=$1
		path=$2
		case "$path" in
			"$home_dir"|"$home_dir"/*) ;;
			*) return 0 ;;
		esac
		while :; do
			case "$seen" in
				*"$newline$path$newline"*) ;;
				*)
					if [ -n "$(find -H "$path" -prune \( -perm -0020 -o -perm -0002 \) -print)" ]; then
						quoted=$(printf '%s' "$path" | sed "s/'/'\\\\''/g")
						printf "acm install: warning: %s is group- or other-writable. Run chmod go-w '%s'.\n" "$path" "$quoted" >&2
					fi
					seen="$seen$path$newline"
					;;
			esac
			[ "$path" != "$home_dir" ] || break
			path=$(dirname -- "$path")
		done
	}
	logical_home=$(CDPATH= cd -L -- "$HOME" && pwd -L) || exit 0
	logical_dir=$(CDPATH= cd -L -- "$dir" && pwd -L) || exit 0
	physical_home=$(CDPATH= cd -P -- "$HOME" && pwd -P) || exit 0
	physical_dir=$(CDPATH= cd -P -- "$dir" && pwd -P) || exit 0
	check_path "$logical_home" "$logical_dir"
	check_path "$physical_home" "$physical_dir"
)

if [ -z "$token" ] && command -v gh >/dev/null 2>&1; then
	token="$(acm_probe gh auth token --hostname github.com 2>/dev/null || true)"
fi
case "$token" in *[!A-Za-z0-9_.-]*) fail "invalid GitHub token format" ;; esac
(
	umask 077
	if [ -n "$token" ]; then
		printf 'Authorization: Bearer %s\nX-GitHub-Api-Version: 2022-11-28\n' "$token" > "$tmp_dir/headers"
	fi
)

load_withdrawal_policy() {
	policy_status=0
	fetch "https://api.github.com/repos/$repo/contents/deploy/withdrawn-versions.txt?ref=main" \
		"$tmp_dir/policy" 65536 policy api || policy_status=$?
	case "$policy_status" in
		0) ;;
		44) : > "$tmp_dir/withdrawn" || fail "could not fetch the release withdrawal policy"; return ;;
		*) fail "could not fetch the release withdrawal policy" ;;
	esac
	LC_ALL=C awk -v pattern="^v$release_version$" '
		{ sub(/^[[:space:]]+/, ""); sub(/[[:space:]]+$/, "") }
		/^($|#)/ { next }
		$0 !~ pattern { exit 1 }
		{ print }
	' "$tmp_dir/policy" > "$tmp_dir/withdrawn" || fail "invalid release withdrawal policy"
}

is_withdrawn() {
	grep -Fxq "v${1#v}" "$tmp_dir/withdrawn"
}
load_withdrawal_policy

ranked_release() {
	ranks="$tmp_dir/ranks"
	: > "$ranks"
	page=1
	while [ "$page" -le 3 ]; do
		fetch "https://api.github.com/repos/${repo}/releases?per_page=100&page=${page}" "$tmp_dir/page.json" 4194304 metadata api ||
			fail "could not fetch the release list"
		read_release_json "$1" "$tmp_dir/page.json" > "$tmp_dir/page-ranks" ||
			fail "could not read the release list"
		sed '$d' "$tmp_dir/page-ranks" >> "$ranks"
		count=$(tail -n 1 "$tmp_dir/page-ranks")
		[ "$count" -eq 100 ] || break
		page=$((page + 1))
	done
	tag=$(LC_ALL=C sort -r "$ranks" | awk 'NR == 1 { print $2 }')
	printf '%s\n' "$tag"
}

if [ "$version_input" = "latest" ] || [ -z "$version_input" ]; then
	if [ "${ACM_CHANNEL:-}" = "pre" ]; then
		tag=$(ranked_release pre)
		[ -n "$tag" ] || fail "no signed release available on the pre channel; see the README"
	else
		if fetch "https://api.github.com/repos/$repo/releases/latest" "$tmp_dir/latest.json" 4194304 metadata api; then
			metadata=$(read_release_json stable "$tmp_dir/latest.json") || fail "invalid formal release metadata from GitHub"
			tag=${metadata%% *}
			[ -n "$tag" ] || fail "GitHub Latest is not a valid formal release"
			if is_withdrawn "$tag" || [ "${metadata##* }" != signed ]; then
				tag=$(ranked_release formal-list)
				[ -n "$tag" ] || fail "no signed formal release available; see the withdrawal and pinned install instructions in the README"
			fi
		else
			status=$?
			[ "$status" -ne 44 ] ||
				fail "GitHub returned no formal release (HTTP 404). Verify repository access, then use ACM_CHANNEL=pre if only pre-releases exist"
			fail "formal release metadata is unavailable from GitHub; check authentication and the connection, then retry"
		fi
	fi
else
	case "$version_input" in
	v*) tag="$version_input" ;;
	*) tag="v$version_input" ;;
	esac
fi

version="${tag#v}"
printf '%s\n' "$version" | LC_ALL=C grep -Eq "^$release_version$" ||
	fail "invalid release version"
case "$version" in *[!0-9.pre-]*) fail "invalid release version" ;; esac
is_withdrawn "$tag" && fail "release $tag was withdrawn; choose another version"
archive="acm_${version}_${os}_${arch}.tar.gz"
base_url="https://github.com/${repo}/releases/download/${tag}"

fetch_release_asset() {
	name="$1"
	max_bytes="$2"
	if fetch "$base_url/$name" "$tmp_dir/$name" "$max_bytes" asset public; then
		return
	fi
	if [ -n "$token" ]; then
		# Private releases may require the authenticated REST asset URL.
		assets="$tmp_dir/tag-assets.json"
		api="https://api.github.com/repos/$repo/releases"
		if [ ! -s "$assets" ]; then
			fetch "$api/tags/$tag" "$assets" 4194304 metadata api || fail "could not read release metadata"
		fi
		id=$(read_release_json assets "$assets" "$name") || fail "could not read release assets"
		if [ -n "$id" ] && fetch "$api/assets/$id" "$tmp_dir/$name" "$max_bytes" asset api; then
			return
		fi
	fi
	fail "download failed or exceeded the size limit for $name; check the connection and retry"
}

case "$acm_release_signer" in
	acm-release\ ssh-ed25519\ *) ;;
	*) fail "release verification key is not configured" ;;
esac
command -v ssh-keygen >/dev/null 2>&1 || fail "OpenSSH 8.1 or newer with ssh-keygen -Y verify is required"
verifier_help=$(LC_ALL=C acm_probe ssh-keygen -Y verify -n acm-release </dev/null 2>&1) || :
case "$verifier_help" in
	'Too few arguments for verify:'*) ;;
	*) fail "OpenSSH 8.1 or newer with ssh-keygen -Y verify is required" ;;
esac
fetch_release_asset checksums.txt 1048576
fetch_release_asset checksums.txt.sshsig 4096
printf '%s\n' "$acm_release_signer" > "$tmp_dir/allowed_signers"
acm_probe ssh-keygen -Y verify -f "$tmp_dir/allowed_signers" -I acm-release -n acm-release \
	-s "$tmp_dir/checksums.txt.sshsig" < "$tmp_dir/checksums.txt" ||
	fail "release signature verification failed"
awk -v tag="v$version" '
	/^# acm-version / { count++; if ($0 != "# acm-version " tag) invalid = 1 }
	END { exit(invalid || count != 1) }
' "$tmp_dir/checksums.txt" || fail "signed release version mismatch"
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
		printf '%s: OK\n' "$archive"
	fi
	# Bound the complete gzip expansion before asking tar to scan it.
	(gzip -dc "$archive" || printf 'failed\n' > gzip.failed) | head -c 100663297 > expanded.tar
	[ "$(wc -c < expanded.tar)" -le 100663296 ] || fail "expanded archive exceeds 96 MiB"
	[ ! -e gzip.failed ] || fail "invalid compressed archive"
	ulimit -f 131073
	tar -xOf expanded.tar "${archive%.tar.gz}/acm" > acm
	[ -s acm ] && [ "$(wc -c < acm)" -le 67108864 ] || fail "invalid expanded executable size"
)

binary="$tmp_dir/acm"
[ -f "$binary" ] || fail "release archive did not contain acm binary"

warn_writable_ancestors "$install_dir"
secure_install_directory "$install_dir"
[ -w "$install_dir" ] || fail "${install_dir} is not writable"
target="$install_dir/acm"
stage=$(mktemp -d "$install_dir/.acm-install.XXXXXXXX")
cp "$binary" "$stage/acm"
chmod 0755 "$stage/acm"
lock_file="$install_dir/.acm.upgrade.lock"
recovery="$install_dir/.acm.upgrade-recovery"
if [ -e "$recovery" ] || [ -L "$recovery" ]; then
	fail "install recovery is pending in $recovery; see README Rollback before retrying"
fi
(umask 077; mkdir "$lock_file.d") 2>/dev/null ||
	fail "another installer holds the install lock at $lock_file.d; see README Rollback if it was interrupted"
lock_dir="$lock_file.d"
printf '%s\n' "$$" > "$lock_dir/pid"
# Also respect the file lock used by older updaters where flock is available.
if command -v flock >/dev/null 2>&1; then
	exec 9>>"$lock_file"
	acm_probe --legacy-lock flock -n 9 || fail "another installer holds the install lock or the lock is unavailable"
elif [ -e "$target" ] || [ -L "$target" ]; then
	lock_status=2
	if [ -x "$stage/acm" ]; then
		exec 9>>"$lock_file"
		if lock_result=$(acm_probe --legacy-lock "$stage/acm" __install-lock 2>/dev/null); then
			[ "$lock_result" = locked ] || fail "the candidate executable could not confirm the install lock"
			lock_status=0
		else
			lock_status=$?
			[ "$lock_status" -eq 2 ] || fail "another installer holds the install lock or the lock is unavailable"
		fi
	fi
	[ "$lock_status" -eq 0 ] || require_legacy_lock
fi
if [ -e "$recovery" ] || [ -L "$recovery" ]; then
	fail "install recovery is pending in $recovery; see README Rollback before retrying"
fi

reported=$(acm_probe "$stage/acm" version) || fail "the verified executable could not run version"
case "$reported" in
	"acm $version"|"acm $version "*) ;;
	*) fail "the verified executable reported an unexpected version" ;;
esac
[ ! -L "$target" ] && [ ! -d "$target" ] && [ ! -d "$target.old" ] ||
	fail "invalid executable or rollback path"
same_version=no
same_bytes=no
unreadable=no
live_version=
live_withdrawn=no
saved="$recovery/current"
if [ -e "$target" ] || [ -L "$target" ]; then
	[ -f "$target" ] || fail "invalid executable path"
	[ -O "$target" ] || fail "managed executable $target must be owned by the current user"
	mode=$(stat -c '%a' "$target" 2>/dev/null || stat -f '%Lp' "$target") ||
		fail "could not inspect permissions on $target"
	case "$mode" in ""|*[!0-7]*) fail "invalid permissions on $target" ;; esac
	[ "$((0$mode & 022))" -eq 0 ] || fail "managed executable $target grants write access to its group or others"
	if current_version=$(acm_probe "$target" version 2>/dev/null) && [ "${current_version#acm }" != "$current_version" ]; then
		live_version=${current_version#acm }
		live_version=${live_version%% *}
		if printf '%s\n' "$live_version" | LC_ALL=C grep -Eq "^$release_version$"; then
			[ "$live_version" != "$version" ] || same_version=yes
		else
			unreadable=yes
		fi
	else
		unreadable=yes
	fi
	if [ "$same_version" = yes ] || [ "$unreadable" = yes ]; then
		saved="$recovery/repair"
		if [ "$same_version" = yes ] && cmp -s "$stage/acm" "$target"; then same_bytes=yes; fi
	fi
	if [ "$same_bytes" = no ]; then
		ln "$target" "$stage/current"
	fi
fi

if [ "${ACM_CHANNEL:-}" = "pre" ] && [ -n "${HOME:-}" ]; then
	secure_install_directory "${HOME}/.acm"
	tmp_channel=$(mktemp "${HOME}/.acm/.update.XXXXXXXX")
	printf '%s\n' '{"channel":"pre"}' > "$tmp_channel"
	chmod 600 "$tmp_channel"
	[ ! -d "${HOME}/.acm/update.json" ] || fail "update channel path is a directory"
fi

load_withdrawal_policy
is_withdrawn "$tag" && fail "release $tag was withdrawn during installation; current executable and acm.old kept"
if [ -n "$live_version" ] && is_withdrawn "$live_version"; then
	live_withdrawn=yes
	saved="$recovery/repair"
fi

# Moving the copy to a fixed location before promotion keeps it out of
# the exit trap, including a signal delivered immediately after mv.
if [ -f "$stage/current" ]; then
	(umask 077; mkdir "$recovery")
	mv -f "$stage/current" "$saved"
fi
if [ "$same_bytes" = no ]; then
	mv -f "$stage/acm" "$target"
fi
if [ -n "$tmp_channel" ] && ! mv -f "$tmp_channel" "${HOME}/.acm/update.json"; then
	if [ -f "$saved" ]; then
		if mv -f "$saved" "$target"; then
			rmdir "$recovery" || fail "the previous executable was restored but recovery remains in $recovery"
			fail "could not save the pre channel; the previous executable was restored"
		fi
		fail "could not save the pre channel or restore the previous executable; recover it from $saved"
	fi
	if [ "$same_version" = yes ]; then fail "could not save the pre channel; the existing executable was kept"; fi
	fail "could not save the pre channel; the new executable is installed"
fi
if [ -f "$saved" ]; then
	if [ "$unreadable" = yes ] || [ "$live_withdrawn" = yes ]; then
		echo "Replaced an unreadable or withdrawn executable. Its bytes are in $saved. acm.old was preserved. See README Rollback to clear recovery." >&2
	elif [ "$same_version" = yes ]; then
		rm -f "$saved" || fail "the executable was repaired but recovery remains in $recovery"
	else
		mv -f "$saved" "$target.old" ||
			fail "installed the new executable but could not publish acm.old; recover the previous executable from $saved"
	fi
	if [ "$unreadable" = no ] && [ "$live_withdrawn" = no ]; then
		rmdir "$recovery" || fail "the executable was installed but recovery remains in $recovery"
	fi
fi
echo "installed acm ${version} to ${target}"

resolved=$(command -v acm || :)
if [ -n "$resolved" ] && ! [ "$resolved" -ef "$target" ]; then
	echo "Warning: $resolved shadows $target on PATH. Run $target directly or put $install_dir first on PATH." >&2
fi
case ":$PATH:" in
*":$install_dir:"*) ;;
*)
	echo "add this to your shell profile if acm is not found:"
	echo "  export PATH=\"${install_dir}:\$PATH\""
	;;
esac

write_completion_block() (
	rc="$1"
	load="$2"
	begin='# >>> acm completion >>>'
	end='# <<< acm completion <<<'
	links=0
	while [ -L "$rc" ]; do
		links=$((links + 1))
		[ "$links" -le 40 ] || exit 1
		link=$(readlink "$rc") || exit 1
		case "$link" in
			/*) rc="$link" ;;
			*) rc="${rc%/*}/$link" ;;
		esac
	done
	if [ -e "$rc" ]; then
		[ -f "$rc" ] && [ -r "$rc" ] || exit 1
		if grep -Fqx "$begin" "$rc"; then exit 0; fi
		mode=$(stat -c '%a' "$rc" 2>/dev/null) || mode=$(stat -f '%Lp' "$rc") || exit 1
	else
		mode=600
		(umask 077; mkdir -p "${rc%/*}") || exit 1
	fi
	rc_temp=$(mktemp "${rc%/*}/.acm-completion.XXXXXXXX") || exit 1
	trap 'rm -f "$rc_temp"' EXIT
	trap 'exit 1' INT TERM
	suffix='\n'
	if [ -f "$rc" ]; then
		cat "$rc" > "$rc_temp" || exit 1
		if [ -s "$rc_temp" ]; then
			last_byte=$(tail -c 1 "$rc_temp" | od -An -tu1 | tr -d '[:space:]')
			if [ "$last_byte" != 10 ]; then
				# Keep the startup file unterminated after appending the block.
				printf '\n' >> "$rc_temp" || exit 1
				suffix=''
			fi
		fi
	fi
	printf '%s\n%s\n%s%b' "$begin" "$load" "$end" "$suffix" >> "$rc_temp" &&
		chmod "$mode" "$rc_temp" && mv -f "$rc_temp" "$rc"
)

offer_completion() {
	shell="${SHELL:-}"
	shell="${shell##*/}"
	case "$shell" in
		bash) rc="$HOME/.bashrc" ;;
		zsh) rc="$HOME/.zshrc" ;;
		fish) rc="$HOME/.config/fish/config.fish" ;;
		*) return 0 ;;
	esac
	case "$target" in
		/*) completion_binary="$target" ;;
		*) completion_binary="$PWD/$target" ;;
	esac
	if [ "$shell" = fish ]; then
		quoted=$(printf '%s' "$completion_binary" | sed "s/[\\\\']/\\\\&/g")
		load="'$quoted' completion fish | source"
	else
		quoted=$(printf '%s' "$completion_binary" | sed "s/'/'\\\\''/g")
		load="source <('$quoted' completion $shell)"
	fi

	case "${ACM_COMPLETION:-}" in
		yes|no) answer="$ACM_COMPLETION" ;;
		*)
			if ! answer=$( {
				exec 8<>/dev/tty
				printf 'Add tab completion to %s? [y/N] ' "$rc" >&8
				answer=
				IFS= read -r answer <&8 || :
				printf '%s' "$answer"
			} 2>/dev/null ); then
				printf 'To enable tab completion, add this to %s:\n  %s\n' "$rc" "$load"
				return 0
			fi
			;;
	esac
	case "$answer" in
		y|Y|[yY][eE][sS])
			if ! write_completion_block "$rc" "$load" 2>/dev/null; then
				printf 'acm install: warning: could not update %s. Add this line manually:\n  %s\n' "$rc" "$load" >&2
			fi
			;;
	esac
}

offer_completion
