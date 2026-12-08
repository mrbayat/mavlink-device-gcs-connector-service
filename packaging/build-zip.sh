#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

version="$(tr -d '[:space:]' < VERSION)"
if [[ -z "$version" ]]; then
  echo "packaging: VERSION is empty" >&2
  exit 1
fi

./packaging/build-binary-windows.sh

if ! command -v zip >/dev/null 2>&1; then
  echo "packaging: zip not found in PATH" >&2
  exit 1
fi

mkdir -p dist
zip_path="dist/mavlink-device-gcs-connector_${version}_windows_amd64.zip"
stage="$(mktemp -d "${TMPDIR:-/tmp}/gcs-connector-zip.XXXXXX")"
cleanup() { rm -rf "$stage"; }
trap cleanup EXIT

cp dist/mavlink-device-gcs-connector.exe "$stage/"
cp packaging/connector.yaml.example "$stage/"
cp packaging/connector-video.yaml.example "$stage/"
cp packaging/MISSION-PLANNER-VIDEO.md "$stage/"
cp packaging/scripts/install.ps1 "$stage/"
cp packaging/scripts/uninstall.ps1 "$stage/"
cp packaging/OPS.md "$stage/"

rm -f "$zip_path"
(
  cd "$stage"
  zip -X "$root/$zip_path" \
    mavlink-device-gcs-connector.exe \
    connector.yaml.example \
    connector-video.yaml.example \
    MISSION-PLANNER-VIDEO.md \
    install.ps1 \
    uninstall.ps1 \
    OPS.md
)

ls -lh "$zip_path"
unzip -l "$zip_path"
