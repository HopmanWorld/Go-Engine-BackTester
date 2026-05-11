#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/backtester" \
  -input "$ROOT/NQ 06-26.Last.txt" \
  -optimize \
  -search-mode refine \
  -samples 6000 \
  -refine-from "$ROOT/reports/optimization.csv" \
  -report "$ROOT/reports/optimization_refined.csv" \
  -top-report "$ROOT/reports/optimization_refined_top.md" \
  -preset-out "$ROOT/reports/best_preset_refined.json" \
  "$@"
