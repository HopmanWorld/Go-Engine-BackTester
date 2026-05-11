#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/backtester" \
  -input "$ROOT/NQ 06-26.Last.txt" \
  -report "$ROOT/reports/default_trades.csv" \
  "$@"
