package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/engine"
	"sovereign-engine/internal/strategy"
)

type stepResult struct {
	Step          int
	TrainStart    time.Time
	TrainEnd      time.Time
	TestStart     time.Time
	TestEnd       time.Time
	TrainBars     int
	TestBars      int
	TrainBest     strategy.Result
	TestResult    strategy.Result
	DefaultResult strategy.Result
}

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input OHLCV file")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes")
	workers := flag.Int("workers", 8, "optimizer workers")
	samples := flag.Int("samples", 250, "random parameter samples per walk-forward step")
	searchMode := flag.String("search-mode", "refine", "search mode: refine or broad")
	seed := flag.Int64("seed", 42, "base random seed")
	trainYears := flag.Int("train-years", 4, "rolling training window in years")
	testYears := flag.Int("test-years", 1, "test window in years")
	startYear := flag.Int("start-year", 2015, "first training year")
	endYear := flag.Int("end-year", 2026, "last test year boundary")
	report := flag.String("report", "reports/nq_databento_walkforward.md", "markdown report output")
	presetOut := flag.String("preset-out", "reports/nq_databento_walkforward_best.json", "best overall preset output")
	flag.Parse()

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	if len(bars) < 1000 {
		log.Fatalf("not enough bars: %d", len(bars))
	}

	steps := runWalkForward(bars, *trainYears, *testYears, *startYear, *endYear, *samples, *searchMode, *seed, *workers)
	if len(steps) == 0 {
		log.Fatal("no walk-forward steps produced")
	}

	if err := os.MkdirAll(filepath.Dir(*report), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*report, []byte(buildReport(*input, bars, steps, *samples)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}

	best := bestStepByTestNet(steps)
	raw, err := json.MarshalIndent(best.TrainBest.Params, "", "  ")
	if err != nil {
		log.Fatalf("marshal preset: %v", err)
	}
	if err := os.WriteFile(*presetOut, raw, 0o644); err != nil {
		log.Fatalf("write preset: %v", err)
	}

	aggTest := aggregateResults(steps, false)
	aggDefault := aggregateResults(steps, true)
	fmt.Printf("Walk-forward report written to %s\n", *report)
	fmt.Printf("Best preset written to %s\n", *presetOut)
	fmt.Printf("Optimized OOS net=$%.2f pf=%.2f dd=$%.2f trades=%d\n",
		aggTest.NetProfit, aggTest.ProfitFactor, aggTest.MaxDrawdown, aggTest.Trades)
	fmt.Printf("Default OOS net=$%.2f pf=%.2f dd=$%.2f trades=%d\n",
		aggDefault.NetProfit, aggDefault.ProfitFactor, aggDefault.MaxDrawdown, aggDefault.Trades)
}

func runWalkForward(bars []data.Bar, trainYears, testYears, startYear, endYear, samples int, searchMode string, seed int64, workers int) []stepResult {
	steps := []stepResult{}
	base := strategy.DefaultParams()
	stepNo := 1
	for trainStartYear := startYear; trainStartYear+trainYears+testYears <= endYear; trainStartYear += testYears {
		trainStart := time.Date(trainStartYear, 1, 1, 0, 0, 0, 0, time.UTC)
		trainEnd := time.Date(trainStartYear+trainYears, 1, 1, 0, 0, 0, 0, time.UTC)
		testStart := trainEnd
		testEnd := time.Date(trainStartYear+trainYears+testYears, 1, 1, 0, 0, 0, 0, time.UTC)

		train := sliceByTime(bars, trainStart, trainEnd)
		test := sliceByTime(bars, testStart, testEnd)
		if len(train) < 1000 || len(test) < 100 {
			continue
		}

		params := buildParamSpace(base, samples, searchMode, seed+int64(stepNo))
		results := engine.Optimize(train, params, workers)
		sort.Slice(results, func(i, j int) bool {
			if results[i].NetProfit == results[j].NetProfit {
				return results[i].ProfitFactor > results[j].ProfitFactor
			}
			return results[i].NetProfit > results[j].NetProfit
		})

		best := results[0]
		testResult := strategy.RunTest(test, best.Params)
		defaultResult := strategy.RunTest(test, base)
		steps = append(steps, stepResult{
			Step:          stepNo,
			TrainStart:    train[0].Time,
			TrainEnd:      train[len(train)-1].Time,
			TestStart:     test[0].Time,
			TestEnd:       test[len(test)-1].Time,
			TrainBars:     len(train),
			TestBars:      len(test),
			TrainBest:     best,
			TestResult:    testResult,
			DefaultResult: defaultResult,
		})
		stepNo++
	}
	return steps
}

func buildParamSpace(base strategy.Params, samples int, searchMode string, seed int64) []strategy.Params {
	switch searchMode {
	case "broad":
		return strategy.BuildRandomParamSpace(base, samples, seed, "broad")
	case "refine":
		return strategy.BuildRefinedParamSpace(base, samples, seed)
	default:
		log.Fatalf("unsupported search mode: %s", searchMode)
		return nil
	}
}

func sliceByTime(bars []data.Bar, start, end time.Time) []data.Bar {
	startIdx := sort.Search(len(bars), func(i int) bool {
		return !bars[i].Time.Before(start)
	})
	endIdx := sort.Search(len(bars), func(i int) bool {
		return !bars[i].Time.Before(end)
	})
	if startIdx >= endIdx {
		return nil
	}
	return bars[startIdx:endIdx]
}

func buildReport(input string, bars []data.Bar, steps []stepResult, samples int) string {
	var b bytes.Buffer
	aggTest := aggregateResults(steps, false)
	aggDefault := aggregateResults(steps, true)

	b.WriteString("# Blocked Walk-Forward Report\n\n")
	b.WriteString("## Dataset\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Bars: %d\n", len(bars)))
	b.WriteString(fmt.Sprintf("- Coverage: %s to %s\n", bars[0].Time.Format("2006-01-02 15:04"), bars[len(bars)-1].Time.Format("2006-01-02 15:04")))
	b.WriteString(fmt.Sprintf("- Samples per step: %d\n\n", samples))

	b.WriteString("## Aggregate OOS\n\n")
	b.WriteString(fmt.Sprintf("- Optimized: net $%.2f | PF %.2f | DD $%.2f | trades %d | win %.2f%%\n",
		aggTest.NetProfit, aggTest.ProfitFactor, aggTest.MaxDrawdown, aggTest.Trades, aggTest.WinRate*100))
	b.WriteString(fmt.Sprintf("- Current default: net $%.2f | PF %.2f | DD $%.2f | trades %d | win %.2f%%\n\n",
		aggDefault.NetProfit, aggDefault.ProfitFactor, aggDefault.MaxDrawdown, aggDefault.Trades, aggDefault.WinRate*100))

	b.WriteString("## Steps\n\n")
	b.WriteString("| Step | Train | Test | Train Bars | Test Bars | Train Best Net | Optimized OOS | Default OOS | Opt PF | Default PF | Opt DD | Default DD |\n")
	b.WriteString("|---:|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, step := range steps {
		b.WriteString(fmt.Sprintf("| %d | %s to %s | %s to %s | %d | %d | $%.2f | $%.2f | $%.2f | %.2f | %.2f | $%.2f | $%.2f |\n",
			step.Step,
			step.TrainStart.Format("2006-01-02"), step.TrainEnd.Format("2006-01-02"),
			step.TestStart.Format("2006-01-02"), step.TestEnd.Format("2006-01-02"),
			step.TrainBars, step.TestBars,
			step.TrainBest.NetProfit,
			step.TestResult.NetProfit,
			step.DefaultResult.NetProfit,
			step.TestResult.ProfitFactor,
			step.DefaultResult.ProfitFactor,
			step.TestResult.MaxDrawdown,
			step.DefaultResult.MaxDrawdown,
		))
	}
	return b.String()
}

func aggregateResults(steps []stepResult, useDefault bool) strategy.Result {
	trades := []strategy.Trade{}
	params := strategy.DefaultParams()
	for _, step := range steps {
		if useDefault {
			trades = append(trades, step.DefaultResult.TradeLog...)
		} else {
			trades = append(trades, step.TestResult.TradeLog...)
			params = step.TrainBest.Params
		}
	}
	return strategy.SummarizeTrades(params, trades)
}

func bestStepByTestNet(steps []stepResult) stepResult {
	best := steps[0]
	for _, step := range steps[1:] {
		if step.TestResult.NetProfit > best.TestResult.NetProfit {
			best = step
		}
	}
	return best
}
