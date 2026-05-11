#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null

exec "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/finalistsui" \
  -index "$ROOT/reports/finalists_index.json" \
  -out "$ROOT/reports/finalists_dashboard.html" \
  "$@"
