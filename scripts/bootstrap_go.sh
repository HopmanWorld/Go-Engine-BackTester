#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO_VERSION="1.26.2"
ARCHIVE="go${GO_VERSION}.darwin-amd64.tar.gz"
URL="https://dl.google.com/go/${ARCHIVE}"
SHA256="bc3f1500d9968c36d705442d90ba91addf9271665033748b82532682e90a7966"

mkdir -p "$ROOT/.cache" "$ROOT/.tools"

if [[ -x "$ROOT/.tools/go/bin/go" ]]; then
  "$ROOT/.tools/go/bin/go" version
  exit 0
fi

if [[ ! -f "$ROOT/.cache/${ARCHIVE}" ]]; then
  curl -L "$URL" -o "$ROOT/.cache/${ARCHIVE}"
fi

ACTUAL_SHA="$(shasum -a 256 "$ROOT/.cache/${ARCHIVE}" | awk '{print $1}')"
if [[ "$ACTUAL_SHA" != "$SHA256" ]]; then
  echo "checksum mismatch for ${ARCHIVE}" >&2
  exit 1
fi

rm -rf "$ROOT/.tools/go"
tar -C "$ROOT/.tools" -xzf "$ROOT/.cache/${ARCHIVE}"
"$ROOT/.tools/go/bin/go" version
