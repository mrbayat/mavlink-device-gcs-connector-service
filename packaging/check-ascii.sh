#!/usr/bin/env bash
# Fail if any .ps1 / .cmd under packaging/ or installer/ contains a byte >= 0x80.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fail=0
while IFS= read -r -d '' f; do
  if python3 - "$f" <<'PY'
import sys
data = open(sys.argv[1], "rb").read()
bad = [i for i, b in enumerate(data) if b >= 0x80]
if bad:
    i = bad[0]
    print(f"{sys.argv[1]}: non-ASCII at offset {i} byte=0x{data[i]:02x}", file=sys.stderr)
    sys.exit(1)
PY
  then
    printf 'ASCII OK: %s\n' "$f"
  else
    fail=1
  fi
done < <(find "${ROOT}" "${ROOT}/../installer" \( -name '*.ps1' -o -name '*.cmd' \) -print0)

if [[ "${fail}" -ne 0 ]]; then
  echo "ASCII check failed" >&2
  exit 1
fi
echo "ASCII check passed"
