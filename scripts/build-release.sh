#!/usr/bin/env bash
set -euo pipefail

if [ $# -ne 2 ]; then
  echo "usage: scripts/build-release.sh VERSION OUTPUT_FOLDER" >&2
  exit 2
fi

version="$1"
out="$2"
targets="${TARGETS:-darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64}"
root="$(cd "$(dirname "$0")/.." && pwd)"
export COPYFILE_DISABLE=1

mkdir -p "$out"
out="$(cd "$out" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

for target in $targets; do
  goos="${target%/*}"
  goarch="${target#*/}"
  name="synapse_${goos}_${goarch}"
  exe="synapse"
  if [ "$goos" = "windows" ]; then
    exe="synapse.exe"
  fi
  stage="$work/$name"
  mkdir -p "$stage"
  echo "Building $name"
  (cd "$root" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$stage/$exe" .)
  cp "$root/README.md" "$root/LICENSE" "$stage/"
  if [ "$goos" = "windows" ]; then
    rm -f "$out/$name.zip"
    (cd "$stage" && zip -q -X "$out/$name.zip" "$exe" README.md LICENSE)
  else
    tar -C "$stage" -czf "$out/$name.tar.gz" "$exe" README.md LICENSE
  fi
done

cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum synapse_*.tar.gz synapse_*.zip > checksums.txt
else
  shasum -a 256 synapse_*.tar.gz synapse_*.zip > checksums.txt
fi
cat checksums.txt
