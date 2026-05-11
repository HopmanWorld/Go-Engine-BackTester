#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/mltradefilter" \
  -features "${FEATURES:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  -trades "${TRADES:-$ROOT/reports/nq_databento_default_trades.csv}" \
  -md-out "${MD_OUT:-$ROOT/reports/nq_ml_trade_filter.md}" \
  -csv-out "${CSV_OUT:-$ROOT/reports/nq_ml_trade_filter.csv}" \
  -signal-lag-minutes "${SIGNAL_LAG_MINUTES:-2}" \
  -thresholds "${THRESHOLDS:-0,0.5,1,2,3,5,8,13,21}" \
  "$@"
