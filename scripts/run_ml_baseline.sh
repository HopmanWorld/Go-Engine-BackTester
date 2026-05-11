#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/mlbaseline" \
  -input "${INPUT:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  -md-out "${MD_OUT:-$ROOT/reports/nq_ml_baseline_gnb.md}" \
  -model-out "${MODEL_OUT:-$ROOT/reports/nq_ml_baseline_gnb_model.json}" \
  "$@"
