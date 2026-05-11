#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

START="${START:-2015-01-01}"
END="${END:-2026-04-01}"
SYMBOL="${SYMBOL:-NQ.v.0}"

exec "$ROOT/scripts/pull_databento_nq.sh" \
  --symbol "$SYMBOL" \
  --start "$START" \
  --end "$END" \
  --estimate-cost \
  "$@"
