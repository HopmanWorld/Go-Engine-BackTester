#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

START="${START:-2015-01-01}"
END="${END:-2026-04-01}"
SYMBOL="${SYMBOL:-NQ.v.0}"
OUT="${OUT:-$ROOT/NQ_databento_2015_2026.Last.txt}"

exec "$ROOT/scripts/pull_databento_nq.sh" \
  --symbol "$SYMBOL" \
  --start "$START" \
  --end "$END" \
  --out "$OUT" \
  "$@"
