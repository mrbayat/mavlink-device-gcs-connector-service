#!/usr/bin/env bash
# Build dist/mavlink-device-gcs-connector-<VERSION>.zip: one exe (MAVLink and
# video are the same program) plus the installer that ships with it.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

version="$(tr -d '[:space:]' < VERSION)"
[[ -n "$version" ]] || { echo "packaging: VERSION is empty" >&2; exit 1; }
for cmd in go zip unzip; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "packaging: $cmd not found in PATH" >&2; exit 1; }
done

# macOS has shasum, Linux has sha256sum.
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@" | awk '{print $1}'
  else
    shasum -a 256 "$@" | awk '{print $1}'
  fi
}

exe_name="mavlink-device-gcs-connector.exe"
zip_name="mavlink-device-gcs-connector-${version}.zip"
zip_path="$root/dist/$zip_name"

stage="$(mktemp -d "${TMPDIR:-/tmp}/gcs-connector-dist.XXXXXX")"
cleanup() { rm -rf "$stage"; }
trap cleanup EXIT

mkdir -p dist "$stage/installer"
echo "building $exe_name (windows/amd64, version $version)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
  -o "$stage/$exe_name" ./cmd/gcs-connector

cp installer/install.ps1 "$stage/installer/install.ps1"
printf '%s\n' "$version" > "$stage/installer/VERSION"
cp packaging/MISSION-PLANNER-VIDEO.md "$stage/MISSION-PLANNER-VIDEO.md"

rm -f "$zip_path"
# -X: no extra file attributes (no macOS metadata); explicit file list, no directory walk.
(cd "$stage" && zip -X -q "$zip_path" \
  "$exe_name" installer/install.ps1 installer/VERSION MISSION-PLANNER-VIDEO.md)

listing="$(unzip -Z1 "$zip_path")"
expected="$(printf '%s\n' "$exe_name" installer/install.ps1 installer/VERSION MISSION-PLANNER-VIDEO.md)"
if [[ "$(sort <<<"$listing")" != "$(sort <<<"$expected")" ]]; then
  echo "packaging: unexpected zip contents:" >&2
  echo "$listing" >&2
  exit 1
fi

# The zipped installer must be the source file, byte for byte.
src_hash="$(sha256 installer/install.ps1)"
zip_hash="$(unzip -p "$zip_path" installer/install.ps1 | sha256)"
if [[ "$src_hash" != "$zip_hash" ]]; then
  echo "packaging: zipped installer differs from installer/install.ps1" >&2
  exit 1
fi

size="$(wc -c < "$zip_path" | tr -d '[:space:]')"
echo "wrote dist/$zip_name"
echo "size_bytes=$size"
echo "sha256=$(sha256 "$zip_path")"
echo "installer_sha256=$src_hash"
