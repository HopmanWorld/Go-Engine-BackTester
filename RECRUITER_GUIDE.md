# Recruiter Guide

This repository packages a Go-based futures backtesting engine used to:

- load raw OHLCV market data
- aggregate bars to strategy timeframes
- transform them into Heiken Ashi bars
- run rule-based backtests
- perform randomized parameter searches
- compare train/test and walk-forward results
- export research-ready datasets

## What To Check First

If you only want a quick signal that the project is real and runnable:

1. Read [README.md](README.md)
2. Run `go test ./...`
3. Run a single backtest
4. Run a small optimization

## Minimal Run Path

If Go 1.22+ is already installed:

```bash
go test ./...

go run ./cmd/backtester \
  -input ./sample_data/NQ_sample.Last.txt \
  -report ./reports/default_trades.csv

go run ./cmd/backtester \
  -input ./sample_data/NQ_sample.Last.txt \
  -optimize \
  -search-mode random \
  -search-profile starter \
  -samples 100 \
  -report ./reports/optimization.csv \
  -top-report ./reports/optimization_top.md
```

If Go is not installed, use the project bootstrap:

```bash
./scripts/bootstrap_go.sh
env GOCACHE="$(pwd)/.cache/go-build" ./.tools/go/bin/go test ./...
```

## Main Entry Points

- `cmd/backtester`: single-run backtests and parameter optimization
- `cmd/validate`: train/test split plus rolling walk-forward validation
- `cmd/walkforward`: blocked year-based walk-forward research
- `cmd/exportbars`: export transformed Heiken Ashi research datasets
- `cmd/instrumentcompare`: compare instrument-level performance

## Data Note

Raw market data files are intentionally not included in the public package. The loader accepts semicolon-delimited or comma-delimited OHLCV files with a timestamp-first layout.

Accepted timestamp layouts:

- `20060102 150405`
- `2006-01-02 15:04:05`
- `2006/01/02 15:04:05`
- RFC3339

## What This Repo Demonstrates

- practical Go CLI design
- reproducible research workflows
- parameter sweep and refinement tooling
- walk-forward evaluation
- time-series feature export for downstream ML work
