#!/usr/bin/env bash
set -euo pipefail

tag=${1:?release tag required}
assets=${2:?asset directory required}
version=${tag#v}
repo=${GITHUB_REPOSITORY:-dotaikit/acm}

checksum() {
  awk -v file="$1" '$2 == file { hash = $1; count++ }
    END { if (count != 1 || length(hash) != 64 || hash ~ /[^0-9a-f]/) exit 1; print hash }' "$assets/checksums.txt"
}

darwin_amd64_sha="$(checksum "acm_${version}_darwin_amd64.tar.gz")"
darwin_arm64_sha="$(checksum "acm_${version}_darwin_arm64.tar.gz")"
linux_amd64_sha="$(checksum "acm_${version}_linux_amd64.tar.gz")"
linux_arm64_sha="$(checksum "acm_${version}_linux_arm64.tar.gz")"
windows_amd64_sha="$(checksum "acm_${version}_windows_amd64.zip")"
windows_arm64_sha="$(checksum "acm_${version}_windows_arm64.zip")"

cat > "$assets/acm.rb" <<EOF
class Acm < Formula
  desc "Install AI coding clients and switch their saved configs"
  homepage "https://github.com/${repo}"
  version "${version}"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/${repo}/releases/download/v${version}/acm_${version}_darwin_arm64.tar.gz"
      sha256 "${darwin_arm64_sha}"
    else
      url "https://github.com/${repo}/releases/download/v${version}/acm_${version}_darwin_amd64.tar.gz"
      sha256 "${darwin_amd64_sha}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/${repo}/releases/download/v${version}/acm_${version}_linux_arm64.tar.gz"
      sha256 "${linux_arm64_sha}"
    else
      url "https://github.com/${repo}/releases/download/v${version}/acm_${version}_linux_amd64.tar.gz"
      sha256 "${linux_amd64_sha}"
    end
  end

  def install
    binary = File.exist?("acm") ? "acm" : Dir["acm_*/acm"].first
    odie "acm binary not found" if binary.nil?
    bin.install binary => "acm"
  end

  test do
    assert_match "acm", shell_output("#{bin}/acm version")
  end
end
EOF

sed -i 's/^          //' "$assets/acm.rb"

cat > "$assets/scoop-acm.json" <<EOF
{
  "version": "${version}",
  "description": "Install AI coding clients and switch their saved configs",
  "homepage": "https://github.com/${repo}",
  "architecture": {
    "64bit": {
      "url": "https://github.com/${repo}/releases/download/v${version}/acm_${version}_windows_amd64.zip",
      "hash": "${windows_amd64_sha}",
      "extract_dir": "acm_${version}_windows_amd64"
    },
    "arm64": {
      "url": "https://github.com/${repo}/releases/download/v${version}/acm_${version}_windows_arm64.zip",
      "hash": "${windows_arm64_sha}",
      "extract_dir": "acm_${version}_windows_arm64"
    }
  },
  "bin": "acm.exe"
}
EOF

sed -i 's/^          //' "$assets/scoop-acm.json"
