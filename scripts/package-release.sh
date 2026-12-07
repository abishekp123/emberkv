#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: $0 TAG GOOS GOARCH OUTPUT_DIRECTORY" >&2
  exit 2
fi
tag="$1"
if [[ ! "$tag" =~ ^v0\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
  echo "expected a pre-1.0 version tag, got: $tag" >&2
  exit 2
fi
case "$2/$3" in
  darwin/arm64|darwin/amd64|linux/arm64|linux/amd64) ;;
  *) echo "unsupported release target: $2/$3" >&2; exit 2 ;;
esac

mkdir -p -- "$4"
output="$(cd -- "$4" && pwd)"
repo="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
name="emberkv-${tag}-$2-$3"
mkdir "$work/$name"

cd "$repo"
export CGO_ENABLED=0 GOOS="$2" GOARCH="$3"
go build -trimpath -o "$work/$name/emberkv" ./cmd/emberkv
go build -trimpath -o "$work/$name/emberkv-studio" ./cmd/emberkv-studio
COPYFILE_DISABLE=1 tar -czf "$output/$name.tar.gz" -C "$work" "$name"
