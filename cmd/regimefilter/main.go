package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/strategy"
)

type thresholdResult struct {
	Threshold float64
	Result    strategy.Result
}

type periodEval struct {
	Name      string
	Start     time.Time
	End       time.Time
	Bars      int
	Baseline  strategy.Result
	Candidate strategy.Result
}

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input OHLCV file")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes")
	trainStart := flag.String("train-start", "2015-01-01", "training start date")
	trainEnd := flag.String("train-end", "2020-01-01", "training end date, exclusive")
	window := flag.Int("window", 500, "rolling average absolute log-return window")
	thresholdsRaw := flag.String("thresholds", "0,0.00005,0.000075,0.00010,0.000125,0.00015,0.000175,0.00020,0.00025", "comma-separated rolling abs log-return thresholds")
	mdOut := flag.String("md-out", "reports/nq_regime_filter_sweep.md", "markdown report output")
	csvOut := flag.String("csv-out", "reports/nq_regime_filter_sweep.csv", "csv report output")
	presetOut := flag.String("preset-out", "reports/nq_regime_filter_candidate.json", "candidate preset output")
	flag.Parse()

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	if len(bars) == 0 {
		log.Fatal("no bars loaded")
	}
	start, err := parseDate(*trainStart)
	if err != nil {
		log.Fatalf("parse train-start: %v", err)
	}
	end, err := parseDate(*trainEnd)
	if err != nil {
		log.Fatalf("parse train-end: %v", err)
	}
	thresholds, err := parseThresholds(*thresholdsRaw)
	if err != nil {
		log.Fatalf("parse thresholds: %v", err)
	}

	train := sliceByTime(bars, start, end)
	if len(train) < 1000 {
		log.Fatalf("not enough train bars: %d", len(train))
	}

	base := strategy.DefaultParams()
	base.VolatilityFilterWindow = *window
	trainResults := sweep(train, base, thresholds)
	best := chooseBest(trainResults)

	candidateParams := base.Clone()
	candidateParams.MinRollingAbsLogReturn = best.Threshold
	periods := evaluatePeriods(bars, base, candidateParams)

	if err := os.MkdirAll(filepath.Dir(*mdOut), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*mdOut, []byte(buildMarkdown(*input, train, *window, trainResults, best, periods)), 0o644); err != nil {
		log.Fatalf("write markdown: %v", err)
	}
	if err := writeCSV(*csvOut, trainResults, periods); err != nil {
		log.Fatalf("write csv: %v", err)
	}
	raw, err := json.MarshalIndent(candidateParams, "", "  ")
	if err != nil {
		log.Fatalf("marshal candidate preset: %v", err)
	}
	if err := os.WriteFile(*presetOut, raw, 0o644); err != nil {
		log.Fatalf("write candidate preset: %v", err)
	}

	fmt.Printf("Regime filter report written to %s\n", *mdOut)
	fmt.Printf("Regime filter csv written to %s\n", *csvOut)
	fmt.Printf("Candidate preset written to %s\n", *presetOut)
	fmt.Printf("Best train threshold=%.8f net=$%.2f pf=%.2f dd=$%.2f trades=%d\n",
		best.Threshold, best.Result.NetProfit, best.Result.ProfitFactor, best.Result.MaxDrawdown, best.Result.Trades)
}

func sweep(train []data.Bar, base strategy.Params, thresholds []float64) []thresholdResult {
	out := make([]thresholdResult, 0, len(thresholds))
	for _, threshold := range thresholds {
		params := base.Clone()
		params.MinRollingAbsLogReturn = threshold
		out = append(out, thresholdResult{
			Threshold: threshold,
			Result:    strategy.RunTest(train, params),
		})
	}
	return out
}

func chooseBest(results []thresholdResult) thresholdResult {
	if len(results) == 0 {
		log.Fatal("no threshold results")
	}
	best := results[0]
	for _, result := range results[1:] {
		if result.Result.NetProfit > best.Result.NetProfit {
			best = result
			continue
		}
		if result.Result.NetProfit == best.Result.NetProfit && result.Result.MaxDrawdown < best.Result.MaxDrawdown {
			best = result
		}
	}
	return best
}

func evaluatePeriods(bars []data.Bar, baseline, candidate strategy.Params) []periodEval {
	specs := []struct {
		name  string
		start string
		end   string
	}{
		{"Pre-COVID / Baseline", "2015-01-01", "2020-01-01"},
		{"Weakest Year Check - 2017", "2017-01-01", "2018-01-01"},
		{"COVID Shock", "2020-01-01", "2021-01-01"},
		{"2021 Expansion", "2021-01-01", "2022-01-01"},
		{"2022 Bear / Rate Shock", "2022-01-01", "2023-01-01"},
		{"2023 Recovery", "2023-01-01", "2024-01-01"},
		{"2024-2026 AI / High Volatility", "2024-01-01", "2027-01-01"},
		{"Full Dataset", "2015-01-01", "2027-01-01"},
	}

	out := []periodEval{}
	for _, spec := range specs {
		start, _ := parseDate(spec.start)
		end, _ := parseDate(spec.end)
		sliced := sliceByTime(bars, start, end)
		if len(sliced) < 250 {
			continue
		}
		out = append(out, periodEval{
			Name:      spec.name,
			Start:     sliced[0].Time,
			End:       sliced[len(sliced)-1].Time,
			Bars:      len(sliced),
			Baseline:  strategy.RunTest(sliced, baseline),
			Candidate: strategy.RunTest(sliced, candidate),
		})
	}
	return out
}

func buildMarkdown(input string, train []data.Bar, window int, trainResults []thresholdResult, best thresholdResult, periods []periodEval) string {
	var b bytes.Buffer
	b.WriteString("# NQ Regime Filter Sweep\n\n")
	b.WriteString("## Scope\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Train: %s to %s\n", train[0].Time.Format("2006-01-02"), train[len(train)-1].Time.Format("2006-01-02")))
	b.WriteString(fmt.Sprintf("- Train bars: %d\n", len(train)))
	b.WriteString(fmt.Sprintf("- Filter: rolling average absolute log return, window %d bars\n", window))
	b.WriteString("- Purpose: reduce low-volatility overtrading in the older regime without weakening the modern edge.\n\n")

	b.WriteString("## Train Sweep\n\n")
	b.WriteString("| Threshold | Net | PF | DD | Trades | Win Rate | Expectancy |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, result := range trainResults {
		b.WriteString(fmt.Sprintf("| %.8f | $%.2f | %.2f | $%.2f | %d | %.2f%% | $%.2f |\n",
			result.Threshold,
			result.Result.NetProfit,
			result.Result.ProfitFactor,
			result.Result.MaxDrawdown,
			result.Result.Trades,
			result.Result.WinRate*100,
			expectancy(result.Result),
		))
	}

	b.WriteString("\n## Selected Candidate\n\n")
	b.WriteString(fmt.Sprintf("- Threshold: %.8f\n", best.Threshold))
	b.WriteString(fmt.Sprintf("- Train net: $%.2f\n", best.Result.NetProfit))
	b.WriteString(fmt.Sprintf("- Train PF: %.2f\n", best.Result.ProfitFactor))
	b.WriteString(fmt.Sprintf("- Train max DD: $%.2f\n", best.Result.MaxDrawdown))
	b.WriteString(fmt.Sprintf("- Train trades: %d\n\n", best.Result.Trades))

	b.WriteString("## Regime Comparison\n\n")
	b.WriteString("| Period | Dates | Baseline Net | Candidate Net | Net Delta | Baseline PF | Candidate PF | Baseline DD | Candidate DD | Baseline Trades | Candidate Trades |\n")
	b.WriteString("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, p := range periods {
		b.WriteString(fmt.Sprintf("| %s | %s to %s | $%.2f | $%.2f | $%.2f | %.2f | %.2f | $%.2f | $%.2f | %d | %d |\n",
			p.Name,
			p.Start.Format("2006-01-02"),
			p.End.Format("2006-01-02"),
			p.Baseline.NetProfit,
			p.Candidate.NetProfit,
			p.Candidate.NetProfit-p.Baseline.NetProfit,
			p.Baseline.ProfitFactor,
			p.Candidate.ProfitFactor,
			p.Baseline.MaxDrawdown,
			p.Candidate.MaxDrawdown,
			p.Baseline.Trades,
			p.Candidate.Trades,
		))
	}
	return b.String()
}

func writeCSV(path string, trainResults []thresholdResult, periods []periodEval) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()
	if err := w.Write([]string{"group", "period", "threshold", "net_profit", "profit_factor", "max_drawdown", "trades", "win_rate", "expectancy", "candidate_net_profit", "candidate_profit_factor", "candidate_max_drawdown", "candidate_trades"}); err != nil {
		return err
	}
	for _, result := range trainResults {
		if err := w.Write([]string{
			"train_sweep",
			"train",
			fmt.Sprintf("%.8f", result.Threshold),
			fmt.Sprintf("%.2f", result.Result.NetProfit),
			fmt.Sprintf("%.2f", result.Result.ProfitFactor),
			fmt.Sprintf("%.2f", result.Result.MaxDrawdown),
			fmt.Sprintf("%d", result.Result.Trades),
			fmt.Sprintf("%.6f", result.Result.WinRate),
			fmt.Sprintf("%.6f", expectancy(result.Result)),
			"",
			"",
			"",
			"",
		}); err != nil {
			return err
		}
	}
	for _, period := range periods {
		if err := w.Write([]string{
			"regime_compare",
			period.Name,
			"",
			fmt.Sprintf("%.2f", period.Baseline.NetProfit),
			fmt.Sprintf("%.2f", period.Baseline.ProfitFactor),
			fmt.Sprintf("%.2f", period.Baseline.MaxDrawdown),
			fmt.Sprintf("%d", period.Baseline.Trades),
			fmt.Sprintf("%.6f", period.Baseline.WinRate),
			fmt.Sprintf("%.6f", expectancy(period.Baseline)),
			fmt.Sprintf("%.2f", period.Candidate.NetProfit),
			fmt.Sprintf("%.2f", period.Candidate.ProfitFactor),
			fmt.Sprintf("%.2f", period.Candidate.MaxDrawdown),
			fmt.Sprintf("%d", period.Candidate.Trades),
		}); err != nil {
			return err
		}
	}
	return w.Error()
}

func parseThresholds(raw string) ([]float64, error) {
	parts := strings.Split(raw, ",")
	thresholds := make([]float64, 0, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		threshold, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", value, err)
		}
		if threshold < 0 {
			return nil, fmt.Errorf("%q must be >= 0", value)
		}
		thresholds = append(thresholds, threshold)
	}
	if len(thresholds) == 0 {
		return nil, fmt.Errorf("no thresholds provided")
	}
	return thresholds, nil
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

func parseDate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", value)
}

func expectancy(result strategy.Result) float64 {
	if result.Trades == 0 {
		return 0
	}
	return result.NetProfit / float64(result.Trades)
}
