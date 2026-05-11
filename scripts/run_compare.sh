#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports/finalists"

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/reportcompare" \
  -pattern "$ROOT/reports/optimization*.csv" \
  -out "$ROOT/reports/finalists_summary.md" \
  -preset-dir "$ROOT/reports/finalists" \
  -index-out "$ROOT/reports/finalists_index.json" \
  "$@"
