#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-$ROOT/.venv-ml/bin/python}"

exec "$PYTHON" "$ROOT/scripts/evaluate_tree_overlay_stress.py" \
  --features "${FEATURES:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  --trades "${TRADES:-$ROOT/reports/nq_databento_default_trades.csv}" \
  --model "${MODEL:-$ROOT/reports/nq_tree_baseline.joblib}" \
  --report "${REPORT:-$ROOT/reports/nq_tree_overlay_stress.md}" \
  --csv-out "${CSV_OUT:-$ROOT/reports/nq_tree_overlay_stress.csv}" \
  --signal-lag-minutes "${SIGNAL_LAG_MINUTES:-2}" \
  --threshold "${THRESHOLD:-0.40}" \
  --aligned-mult "${ALIGNED_MULT:-1.5}" \
  --neutral-mult "${NEUTRAL_MULT:-1.0}" \
  --contrary-mult "${CONTRARY_MULT:-0.25}" \
  "$@"
