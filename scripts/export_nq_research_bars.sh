#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$ROOT/scripts/bootstrap_go.sh" >/dev/null
mkdir -p "$ROOT/reports"

INPUT="${INPUT:-$ROOT/NQ_databento_2015_2026.Last.txt}"
OUTPUT="${OUTPUT:-$ROOT/reports/nq_2015_2026_ha2m_research.csv}"
INSPECT_OUT="${INSPECT_OUT:-$ROOT/reports/nq_2015_2026_ha2m_research_inspection.md}"
TIMEFRAME="${TIMEFRAME:-2}"
Z_WINDOWS="${Z_WINDOWS:-500,1000}"

exec env GOCACHE="${GOCACHE:-/tmp/go-build}" "$ROOT/.tools/go/bin/go" run "$ROOT/cmd/exportbars" \
  -input "$INPUT" \
  -output "$OUTPUT" \
  -inspect-out "$INSPECT_OUT" \
  -timeframe "$TIMEFRAME" \
  -z-windows "$Z_WINDOWS" \
  "$@"
