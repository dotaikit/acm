#!/usr/bin/env bash
set -euo pipefail

tag="${GITHUB_REF_NAME:-dev}"
version="${tag#v}"
commit="${GITHUB_SHA}"
epoch="${SOURCE_DATE_EPOCH:?release commit timestamp required}"
build_date="$(date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ)"
ldflags="-s -w -X acm/internal/core.Version=${version} -X acm/internal/core.Commit=${commit} -X acm/internal/core.BuildDate=${build_date}"
repo="${GITHUB_REPOSITORY:-dotaikit/acm}"

mkdir -p dist

targets=(
  "linux amd64"
  "linux arm64"
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
  "windows arm64"
)

for target in "${targets[@]}"; do
  read -r goos goarch <<< "${target}"
  name="acm_${version}_${goos}_${goarch}"
  out_dir="dist/${name}"
  mkdir -p "${out_dir}"

  binary="acm"
  if [[ "${goos}" == "windows" ]]; then
    binary="acm.exe"
  fi

  GOOS="${goos}" GOARCH="${goarch}" CGO_ENABLED=0 go build \
    -trimpath -buildvcs=false \
    -ldflags "${ldflags}" \
    -o "${out_dir}/${binary}" \
    ./cmd/acm

  cp README.md "${out_dir}/README.md"

  if [[ "${goos}" == "windows" ]]; then
    go run ./deploy/releasearchive "${out_dir}" "dist/${name}.zip" "$epoch"
  else
    go run ./deploy/releasearchive "${out_dir}" "dist/${name}.tar.gz" "$epoch"
  fi

  rm -rf "${out_dir}"
done

(cd dist && sha256sum *.tar.gz *.zip > checksums.txt)

cp install.sh dist/install.sh
cp install.ps1 dist/install.ps1

checksum() {
  awk -v file="$1" '$2 == file { print $1 }' dist/checksums.txt
}

darwin_amd64_sha="$(checksum "acm_${version}_darwin_amd64.tar.gz")"
darwin_arm64_sha="$(checksum "acm_${version}_darwin_arm64.tar.gz")"
linux_amd64_sha="$(checksum "acm_${version}_linux_amd64.tar.gz")"
linux_arm64_sha="$(checksum "acm_${version}_linux_arm64.tar.gz")"
windows_amd64_sha="$(checksum "acm_${version}_windows_amd64.zip")"
windows_arm64_sha="$(checksum "acm_${version}_windows_arm64.zip")"

cat > dist/acm.rb <<EOF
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

sed -i 's/^          //' dist/acm.rb

cat > dist/scoop-acm.json <<EOF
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

sed -i 's/^          //' dist/scoop-acm.json
