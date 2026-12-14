#!/usr/bin/env bash
set -euo pipefail

tag="${GITHUB_REF_NAME:-dev}"
version="${tag#v}"
commit="${GITHUB_SHA}"
epoch="${SOURCE_DATE_EPOCH:?release commit timestamp required}"
build_date="$(date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ)"
ldflags="-s -w -X acm/internal/core.Version=${version} -X acm/internal/core.Commit=${commit} -X acm/internal/core.BuildDate=${build_date}"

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

  if [[ "${goos}" == "darwin" ]]; then
    go run ./deploy/check-macho-uuid "${out_dir}/${binary}"
  fi

  cp README.md "${out_dir}/README.md"

  if [[ "${goos}" == "windows" ]]; then
    go run ./deploy/releasearchive "${out_dir}" "dist/${name}.zip" "$epoch"
  else
    go run ./deploy/releasearchive "${out_dir}" "dist/${name}.tar.gz" "$epoch"
  fi

  rm -rf "${out_dir}"
done

(
  cd dist
  printf '# acm-version %s\n' "$tag"
  sha256sum *.tar.gz *.zip
) > dist/checksums.txt

cp install.sh dist/install.sh
cp install.ps1 dist/install.ps1
bash deploy/generate-packages.sh "$tag" dist
(cd dist && sha256sum acm.rb scoop-acm.json install.sh install.ps1) >> dist/checksums.txt

source deploy/release-policy.sh
if [[ "$tag" =~ $formal_tag ]]; then
  bash deploy/check-performance-gate.sh "$tag"
  cp performance-gate.txt dist/
  (cd dist && sha256sum performance-gate.txt) >> dist/checksums.txt
fi
