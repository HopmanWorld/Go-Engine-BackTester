#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-$ROOT/.venv-ml/bin/python}"

exec "$PYTHON" "$ROOT/scripts/train_xgboost_baseline.py" \
  --input "${INPUT:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  --model-out "${MODEL_OUT:-$ROOT/reports/nq_tree_baseline.joblib}" \
  --report "${REPORT:-$ROOT/reports/nq_xgboost_baseline.md}" \
  --max-train-rows "${MAX_TRAIN_ROWS:-750000}" \
  --max-test-rows "${MAX_TEST_ROWS:-250000}" \
  --n-estimators "${N_ESTIMATORS:-350}" \
  --max-depth "${MAX_DEPTH:-4}" \
  --learning-rate "${LEARNING_RATE:-0.05}" \
  "$@"
