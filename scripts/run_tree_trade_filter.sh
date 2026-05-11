#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-$ROOT/.venv-ml/bin/python}"

exec "$PYTHON" "$ROOT/scripts/evaluate_tree_trade_filter.py" \
  --features "${FEATURES:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  --trades "${TRADES:-$ROOT/reports/nq_databento_default_trades.csv}" \
  --model "${MODEL:-$ROOT/reports/nq_tree_baseline.joblib}" \
  --report "${REPORT:-$ROOT/reports/nq_tree_trade_filter.md}" \
  --csv-out "${CSV_OUT:-$ROOT/reports/nq_tree_trade_filter.csv}" \
  --signal-lag-minutes "${SIGNAL_LAG_MINUTES:-2}" \
  --thresholds "${THRESHOLDS:-0.34,0.40,0.45,0.50,0.55,0.60,0.70,0.80}" \
  "$@"
