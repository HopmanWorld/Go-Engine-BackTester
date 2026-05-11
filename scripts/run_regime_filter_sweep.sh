#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/regimefilter" \
  -input "${INPUT:-$ROOT/NQ_databento_2015_2026.Last.txt}" \
  -timeframe "${TIMEFRAME:-2}" \
  -train-start "${TRAIN_START:-2015-01-01}" \
  -train-end "${TRAIN_END:-2020-01-01}" \
  -window "${WINDOW:-500}" \
  -thresholds "${THRESHOLDS:-0,0.00005,0.000075,0.00010,0.000125,0.00015,0.000175,0.00020,0.00025}" \
  -md-out "${MD_OUT:-$ROOT/reports/nq_regime_filter_sweep.md}" \
  -csv-out "${CSV_OUT:-$ROOT/reports/nq_regime_filter_sweep.csv}" \
  -preset-out "${PRESET_OUT:-$ROOT/reports/nq_regime_filter_candidate.json}" \
  "$@"
