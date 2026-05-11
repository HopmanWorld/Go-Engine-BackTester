# Sovereign Engine Backtester

Go-native backtesting and research engine for futures trading strategies. The project loads raw OHLCV files, aggregates them to a target timeframe, converts them to Heiken Ashi bars, and then runs strategy simulation, optimization, validation, and research export workflows.

## What’s In Here

- `cmd/backtester`
  Single-run backtests and parameter optimization for the CQG-style engine.
- `cmd/validate`
  Train/test split and rolling validation workflow.
- `cmd/walkforward`
  Blocked walk-forward evaluation across longer historical periods.
- `cmd/exportbars`
  Export transformed 2-minute Heiken Ashi research CSVs for ML or external analysis.
- `cmd/instrumentcompare`
  Instrument-level comparison workflow.
- `internal/data`
  OHLCV loading, aggregation, and Heiken Ashi transformation.
- `internal/engine`
  Optimizer and evaluation orchestration.
- `internal/strategy`
  Strategy parameter sets and simulation logic.
- `pkg/indicators`
  Shared math helpers.

## Recruiter-Friendly Quick Start

See [RECRUITER_GUIDE.md](RECRUITER_GUIDE.md) for the shortest verification path.

## Requirements

- Go `1.22+`

If Go is not already installed, the repo includes a bootstrap script that downloads a pinned local toolchain into `.tools/go`.

## Setup

With system Go:

```bash
go test ./...
```

With the bundled bootstrap flow:

```bash
./scripts/bootstrap_go.sh
env GOCACHE="$(pwd)/.cache/go-build" ./.tools/go/bin/go test ./...
```

## Input Data Format

The loader accepts semicolon-delimited or comma-delimited OHLCV rows with this shape:

```text
timestamp,open,high,low,close,volume
```

Supported timestamps:

- `20060102 150405`
- `2006-01-02 15:04:05`
- `2006/01/02 15:04:05`
- RFC3339

Raw data files are intentionally excluded from the public package.

## Core Commands

### 1. Single Backtest

```bash
go run ./cmd/backtester \
  -input ./sample_data/NQ_sample.Last.txt \
  -report ./reports/default_trades.csv
```

Useful flags:

- `-timeframe 2`
- `-report ./reports/default_trades.csv`

### 2. Randomized Optimization

```bash
go run ./cmd/backtester \
  -input ./sample_data/NQ_sample.Last.txt \
  -optimize \
  -search-mode random \
  -search-profile broad \
  -samples 1000 \
  -workers 8 \
  -report ./reports/optimization.csv \
  -top-report ./reports/optimization_top.md \
  -preset-out ./reports/best_preset.json
```

### 3. Train/Test Validation

```bash
go run ./cmd/validate \
  -input ./sample_data/NQ_sample.Last.txt \
  -report ./reports/validation.md \
  -preset-out ./reports/validation_best.json
```

### 4. Walk-Forward Validation

```bash
go run ./cmd/walkforward \
  -input ./sample_data/NQ_sample.Last.txt \
  -samples 250 \
  -report ./reports/walkforward.md \
  -preset-out ./reports/walkforward_best.json
```

### 5. Export Research Bars

```bash
go run ./cmd/exportbars \
  -input ./sample_data/NQ_sample.Last.txt \
  -output ./reports/ha2m_research.csv \
  -inspect-out ./reports/ha2m_research_inspection.md
```

## Wrapper Scripts

The `scripts/` folder includes thin wrappers for the main workflows, for example:

- `scripts/run_backtest.sh`
- `scripts/run_optimize.sh`
- `scripts/run_refine.sh`
- `scripts/run_validate.sh`
- `scripts/export_nq_research_bars.sh`

These scripts:

- bootstrap a local Go toolchain if needed
- create report folders
- provide sensible defaults for the original research workflow

## Public Repo Packaging Notes

This repo is intentionally packaged as code and workflow only:

- no raw market data
- no generated reports
- no local virtual environments or tool caches
- no platform-specific live-trading files in the public package

That keeps the repository small, reproducible, and reviewable.

## Verification

Recommended verification path:

```bash
go test ./...
env GOCACHE="$(pwd)/.cache/go-build" go run ./cmd/backtester -h
env GOCACHE="$(pwd)/.cache/go-build" go run ./cmd/validate -h
env GOCACHE="$(pwd)/.cache/go-build" go run ./cmd/walkforward -h
```

## Current Scope

This repository is focused on the Go research and backtesting engine. Live-trading platform integrations and raw proprietary datasets are deliberately kept out of the public package.
