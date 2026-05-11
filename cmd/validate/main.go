package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/engine"
	"sovereign-engine/internal/strategy"
)

type walkForwardStep struct {
	Step       int
	TrainStart time.Time
	TrainEnd   time.Time
	TestStart  time.Time
	TestEnd    time.Time
	TrainBest  strategy.Result
	TestResult strategy.Result
}

func main() {
	input := flag.String("input", "", "path to source file")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes")
	workers := flag.Int("workers", 8, "optimizer workers")
	samples := flag.Int("samples", 8000, "parameter samples for optimization")
	seed := flag.Int64("seed", 42, "random seed")
	splitRatio := flag.Float64("split-ratio", 0.7, "train/test split ratio")
	wfTrainRatio := flag.Float64("wf-train-ratio", 0.6, "walk-forward train ratio")
	wfTestRatio := flag.Float64("wf-test-ratio", 0.2, "walk-forward test ratio")
	wfSteps := flag.Int("wf-steps", 3, "max walk-forward steps")
	report := flag.String("report", "", "markdown validation report output")
	bestPreset := flag.String("preset-out", "", "best train/test preset output")
	flag.Parse()

	if *input == "" {
		fail(fmt.Errorf("missing -input"))
	}

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		fail(err)
	}
	if len(bars) < 500 {
		fail(fmt.Errorf("not enough bars for validation: %d", len(bars)))
	}

	params := strategy.BuildRandomParamSpace(strategy.DefaultParams(), *samples, *seed, "broad")

	trainRes, testRes, splitIdx := runTrainTest(bars, params, *splitRatio, *workers)
	steps := runWalkForward(bars, params, *wfTrainRatio, *wfTestRatio, *wfSteps, *workers)

	if *report != "" {
		if err := os.MkdirAll(filepath.Dir(*report), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(*report, []byte(buildReport(*input, bars, splitIdx, trainRes, testRes, steps)), 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("Validation report written to %s\n", *report)
	}
	if *bestPreset != "" {
		raw, err := json.MarshalIndent(trainRes.Params, "", "  ")
		if err != nil {
			fail(err)
		}
		if err := os.WriteFile(*bestPreset, raw, 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("Validation preset written to %s\n", *bestPreset)
	}

	fmt.Printf("Train/Test winner train net=$%.2f test net=$%.2f test pf=%.2f test dd=$%.2f\n",
		trainRes.NetProfit, testRes.NetProfit, testRes.ProfitFactor, testRes.MaxDrawdown)
	if len(steps) > 0 {
		aggTrades := []strategy.Trade{}
		for _, step := range steps {
			aggTrades = append(aggTrades, step.TestResult.TradeLog...)
		}
		wfAgg := strategy.SummarizeTrades(trainRes.Params, aggTrades)
		fmt.Printf("Walk-forward OOS aggregate net=$%.2f pf=%.2f dd=$%.2f trades=%d\n",
			wfAgg.NetProfit, wfAgg.ProfitFactor, wfAgg.MaxDrawdown, wfAgg.Trades)
	}
}

func runTrainTest(bars []data.Bar, params []strategy.Params, ratio float64, workers int) (strategy.Result, strategy.Result, int) {
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.7
	}
	split := int(float64(len(bars)) * ratio)
	if split < 300 {
		split = 300
	}
	if split > len(bars)-200 {
		split = len(bars) - 200
	}
	train := bars[:split]
	test := bars[split:]

	results := engine.Optimize(train, params, workers)
	sort.Slice(results, func(i, j int) bool {
		if results[i].NetProfit == results[j].NetProfit {
			return results[i].ProfitFactor > results[j].ProfitFactor
		}
		return results[i].NetProfit > results[j].NetProfit
	})
	bestTrain := results[0]
	testResult := strategy.RunTest(test, bestTrain.Params)
	return bestTrain, testResult, split
}

func runWalkForward(bars []data.Bar, params []strategy.Params, trainRatio, testRatio float64, maxSteps, workers int) []walkForwardStep {
	if trainRatio <= 0 {
		trainRatio = 0.6
	}
	if testRatio <= 0 {
		testRatio = 0.2
	}
	trainBars := int(float64(len(bars)) * trainRatio)
	testBars := int(float64(len(bars)) * testRatio)
	if trainBars < 400 || testBars < 100 {
		return nil
	}

	steps := []walkForwardStep{}
	start := 0
	for step := 0; step < maxSteps; step++ {
		trainEnd := start + trainBars
		testEnd := trainEnd + testBars
		if testEnd > len(bars) {
			break
		}
		train := bars[start:trainEnd]
		test := bars[trainEnd:testEnd]
		results := engine.Optimize(train, params, workers)
		sort.Slice(results, func(i, j int) bool {
			if results[i].NetProfit == results[j].NetProfit {
				return results[i].ProfitFactor > results[j].ProfitFactor
			}
			return results[i].NetProfit > results[j].NetProfit
		})
		best := results[0]
		testRes := strategy.RunTest(test, best.Params)
		steps = append(steps, walkForwardStep{
			Step:       step + 1,
			TrainStart: train[0].Time,
			TrainEnd:   train[len(train)-1].Time,
			TestStart:  test[0].Time,
			TestEnd:    test[len(test)-1].Time,
			TrainBest:  best,
			TestResult: testRes,
		})
		start += testBars
	}
	return steps
}

func buildReport(input string, bars []data.Bar, splitIdx int, trainRes, testRes strategy.Result, steps []walkForwardStep) string {
	trainStart := bars[0].Time
	trainEnd := bars[splitIdx-1].Time
	testStart := bars[splitIdx].Time
	testEnd := bars[len(bars)-1].Time

	var report bytes.Buffer
	report.WriteString("# Validation Report\n\n")
	report.WriteString("## Dataset\n\n")
	report.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	report.WriteString(fmt.Sprintf("- Bars: %d\n", len(bars)))
	report.WriteString(fmt.Sprintf("- Coverage: %s to %s\n\n",
		trainStart.Format("2006-01-02 15:04"), testEnd.Format("2006-01-02 15:04")))

	report.WriteString("## Train/Test Split\n\n")
	report.WriteString(fmt.Sprintf("- Train window: %s to %s\n",
		trainStart.Format("2006-01-02 15:04"), trainEnd.Format("2006-01-02 15:04")))
	report.WriteString(fmt.Sprintf("- Test window: %s to %s\n",
		testStart.Format("2006-01-02 15:04"), testEnd.Format("2006-01-02 15:04")))
	report.WriteString(fmt.Sprintf("- Train best net: $%.2f\n", trainRes.NetProfit))
	report.WriteString(fmt.Sprintf("- Test net: $%.2f\n", testRes.NetProfit))
	report.WriteString(fmt.Sprintf("- Test profit factor: %.2f\n", testRes.ProfitFactor))
	report.WriteString(fmt.Sprintf("- Test max drawdown: $%.2f\n", testRes.MaxDrawdown))
	report.WriteString(fmt.Sprintf("- Test trades: %d\n", testRes.Trades))
	report.WriteString(fmt.Sprintf("- Test win rate: %.2f%%\n\n", testRes.WinRate*100))

	report.WriteString("## Best Train Params\n\n")
	report.WriteString("```json\n")
	report.WriteString(mustJSON(trainRes.Params))
	report.WriteString("\n```\n\n")
	report.WriteString("## Walk-Forward\n")

	if len(steps) == 0 {
		report.WriteString("\n- Not enough data for configured walk-forward windows.\n")
		return report.String()
	}

	totalTrades := []strategy.Trade{}
	for _, step := range steps {
		report.WriteString(fmt.Sprintf(`
- Step %d
  Train: %s to %s
  Test: %s to %s
  Train best net: $%.2f
  Test net: $%.2f
  Test PF: %.2f
  Test DD: $%.2f
  Test trades: %d
`, step.Step,
			step.TrainStart.Format("2006-01-02"), step.TrainEnd.Format("2006-01-02"),
			step.TestStart.Format("2006-01-02"), step.TestEnd.Format("2006-01-02"),
			step.TrainBest.NetProfit, step.TestResult.NetProfit, step.TestResult.ProfitFactor, step.TestResult.MaxDrawdown, step.TestResult.Trades))
		totalTrades = append(totalTrades, step.TestResult.TradeLog...)
	}
	agg := strategy.SummarizeTrades(trainRes.Params, totalTrades)
	report.WriteString(fmt.Sprintf(`
## Walk-Forward Aggregate OOS

- Net: $%.2f
- Profit factor: %.2f
- Max drawdown: $%.2f
- Trades: %d
- Win rate: %.2f%%
`, agg.NetProfit, agg.ProfitFactor, agg.MaxDrawdown, agg.Trades, agg.WinRate*100))

	return report.String()
}

func mustJSON(v any) string {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return string(raw)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
