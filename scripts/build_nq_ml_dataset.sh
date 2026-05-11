#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
mkdir -p "$ROOT/reports"

exec python3 "$ROOT/scripts/build_ml_dataset.py" \
  --input "${INPUT:-$ROOT/reports/nq_2015_2026_ha2m_research.csv}" \
  --output "${OUTPUT:-$ROOT/reports/nq_2015_2026_ml_features_h5.csv}" \
  --report "${REPORT:-$ROOT/reports/nq_2015_2026_ml_features_h5.md}" \
  --horizon-bars "${HORIZON_BARS:-5}" \
  --label-threshold "${LABEL_THRESHOLD:-0.0005}" \
  --test-start "${TEST_START:-2024-01-01}" \
  --wf-start-year "${WF_START_YEAR:-2019}" \
  "$@"
