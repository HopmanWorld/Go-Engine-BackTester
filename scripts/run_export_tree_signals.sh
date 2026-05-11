#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-$ROOT/.venv-ml/bin/python}"

exec "$PYTHON" "$ROOT/scripts/export_tree_signals.py" \
  --features "${FEATURES:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  --model "${MODEL:-$ROOT/reports/nq_tree_baseline.joblib}" \
  --output "${OUTPUT:-$ROOT/reports/nq_tree_overlay_signals.csv}" \
  --threshold "${THRESHOLD:-0.40}" \
  --base-contracts "${BASE_CONTRACTS:-4}" \
  --aligned-mult "${ALIGNED_MULT:-1.5}" \
  --neutral-mult "${NEUTRAL_MULT:-1.0}" \
  --contrary-mult "${CONTRARY_MULT:-0.25}" \
  "$@"
