#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

version="$(tr -d '[:space:]' < VERSION)"
if [[ -z "$version" ]]; then
  echo "packaging: VERSION is empty" >&2
  exit 1
fi

mkdir -p dist
out="dist/mavlink-device-gcs-connector.exe"

echo "building ${out} (windows/amd64, version ${version})"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o "$out" ./cmd/gcs-connector

ls -lh "$out"
if command -v file >/dev/null 2>&1; then
  file "$out"
fi
