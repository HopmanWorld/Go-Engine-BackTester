#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/walkforward" \
  -input "$ROOT/NQ_databento_2015_2026.Last.txt" \
  -timeframe 2 \
  -workers "${WORKERS:-8}" \
  -samples "${SAMPLES:-250}" \
  -search-mode "${SEARCH_MODE:-refine}" \
  -train-years "${TRAIN_YEARS:-4}" \
  -test-years "${TEST_YEARS:-1}" \
  -start-year "${START_YEAR:-2015}" \
  -end-year "${END_YEAR:-2026}" \
  -report "$ROOT/reports/nq_databento_walkforward.md" \
  -preset-out "$ROOT/reports/nq_databento_walkforward_best.json" \
  "$@"
