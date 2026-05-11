#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/instrumentcompare" \
  -nq "$ROOT/reports/finalists_index.json" \
  -es "$ROOT/reports/es_finalists_index.json" \
  -md-out "$ROOT/reports/nq_vs_es_summary.md" \
  -html-out "$ROOT/reports/nq_vs_es_dashboard.html" \
  "$@"
