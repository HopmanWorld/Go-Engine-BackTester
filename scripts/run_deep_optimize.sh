#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/backtester" \
  -input "$ROOT/NQ 06-26.Last.txt" \
  -optimize \
  -search-mode random \
  -search-profile broad \
  -samples 30000 \
  -report "$ROOT/reports/optimization_deep.csv" \
  -top-report "$ROOT/reports/optimization_deep_top.md" \
  -preset-out "$ROOT/reports/best_preset_deep.json" \
  "$@"
