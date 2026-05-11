#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/periodopt" \
  -input "${INPUT:-$ROOT/NQ_databento_2015_2026.Last.txt}" \
  -timeframe "${TIMEFRAME:-2}" \
  -workers "${WORKERS:-8}" \
  -samples "${SAMPLES:-20}" \
  -search-mode "${SEARCH_MODE:-refine}" \
  -train-start "${TRAIN_START:-2015-01-01}" \
  -train-end "${TRAIN_END:-2020-01-01}" \
  -report "${REPORT:-$ROOT/reports/nq_precovid_periodopt.md}" \
  -preset-out "${PRESET_OUT:-$ROOT/reports/nq_precovid_periodopt_best.json}" \
  "$@"
