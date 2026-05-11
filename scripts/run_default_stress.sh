#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/stressreport" \
  -input "${INPUT:-$ROOT/NQ_databento_2015_2026.Last.txt}" \
  -timeframe "${TIMEFRAME:-2}" \
  -md-out "${MD_OUT:-$ROOT/reports/nq_databento_default_stress.md}" \
  -csv-out "${CSV_OUT:-$ROOT/reports/nq_databento_default_stress.csv}" \
  "$@"
