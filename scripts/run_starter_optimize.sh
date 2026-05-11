#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/backtester" \
  -input "$ROOT/NQ 06-26.Last.txt" \
  -optimize \
  -search-mode grid \
  -stop-ticks "40:60:10" \
  -target-ticks "400:800:200" \
  -bb-dev "2.5:3.1:0.3" \
  -report "$ROOT/reports/optimization_starter.csv" \
  "$@"
