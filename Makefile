GO=./.tools/go/bin/go
APP=backtester

.PHONY: build run optimize

build:
	$(GO) build -o $(APP) ./cmd/backtester

run:
	$(GO) run ./cmd/backtester -input "NQ 06-26.Last.txt" -report "reports/default_trades.csv"

optimize:
	$(GO) run ./cmd/backtester -input "NQ 06-26.Last.txt" -optimize -stop-ticks "40:60:10" -target-ticks "400:800:200" -bb-dev "2.5:3.1:0.3" -report "reports/optimization.csv"
