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

type evalPeriod struct {
	Name   string
	Start  time.Time
	End    time.Time
	Bars   int
	Result strategy.Result
}

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input OHLCV file")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes")
	workers := flag.Int("workers", 8, "optimizer workers")
	samples := flag.Int("samples", 50, "parameter samples")
	searchMode := flag.String("search-mode", "refine", "search mode: refine or broad")
	seed := flag.Int64("seed", 42, "random seed")
	trainStart := flag.String("train-start", "2015-01-01", "training start date")
	trainEnd := flag.String("train-end", "2020-01-01", "training end date, exclusive")
	report := flag.String("report", "reports/nq_precovid_periodopt.md", "markdown report output")
	presetOut := flag.String("preset-out", "reports/nq_precovid_periodopt_best.json", "best preset output")
	flag.Parse()

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	start, err := parseDate(*trainStart)
	if err != nil {
		log.Fatalf("parse train-start: %v", err)
	}
	end, err := parseDate(*trainEnd)
	if err != nil {
		log.Fatalf("parse train-end: %v", err)
	}

	train := sliceByTime(bars, start, end)
	if len(train) < 1000 {
		log.Fatalf("not enough train bars: %d", len(train))
	}

	base := strategy.DefaultParams()
	params := buildParamSpace(base, *samples, *searchMode, *seed)
	results := engine.Optimize(train, params, *workers)
	sort.Slice(results, func(i, j int) bool {
		if results[i].NetProfit == results[j].NetProfit {
			return results[i].ProfitFactor > results[j].ProfitFactor
		}
		return results[i].NetProfit > results[j].NetProfit
	})
	best := results[0]
	defaultTrain := strategy.RunTest(train, base)

	periods := evaluatePeriods(bars, best.Params)
	defaultPeriods := evaluatePeriods(bars, base)

	if err := os.MkdirAll(filepath.Dir(*report), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*report, []byte(buildReport(*input, train, best, defaultTrain, periods, defaultPeriods, *samples, *searchMode)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}
	raw, err := json.MarshalIndent(best.Params, "", "  ")
	if err != nil {
		log.Fatalf("marshal preset: %v", err)
	}
	if err := os.WriteFile(*presetOut, raw, 0o644); err != nil {
		log.Fatalf("write preset: %v", err)
	}

	fmt.Printf("Period optimization report written to %s\n", *report)
	fmt.Printf("Best preset written to %s\n", *presetOut)
	fmt.Printf("Train best net=$%.2f pf=%.2f dd=$%.2f trades=%d\n", best.NetProfit, best.ProfitFactor, best.MaxDrawdown, best.Trades)
	fmt.Printf("Default train net=$%.2f pf=%.2f dd=$%.2f trades=%d\n", defaultTrain.NetProfit, defaultTrain.ProfitFactor, defaultTrain.MaxDrawdown, defaultTrain.Trades)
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

func evaluatePeriods(bars []data.Bar, params strategy.Params) []evalPeriod {
	specs := []struct {
		name  string
		start string
		end   string
	}{
		{"Pre-COVID / Baseline", "2015-01-01", "2020-01-01"},
		{"COVID Shock", "2020-01-01", "2021-01-01"},
		{"2021 Expansion", "2021-01-01", "2022-01-01"},
		{"2022 Bear / Rate Shock", "2022-01-01", "2023-01-01"},
		{"2023 Recovery", "2023-01-01", "2024-01-01"},
		{"2024-2026 AI / High Volatility", "2024-01-01", "2027-01-01"},
	}
	out := []evalPeriod{}
	for _, spec := range specs {
		start, _ := parseDate(spec.start)
		end, _ := parseDate(spec.end)
		sliced := sliceByTime(bars, start, end)
		if len(sliced) < 250 {
			continue
		}
		out = append(out, evalPeriod{
			Name:   spec.name,
			Start:  sliced[0].Time,
			End:    sliced[len(sliced)-1].Time,
			Bars:   len(sliced),
			Result: strategy.RunTest(sliced, params),
		})
	}
	return out
}

func buildReport(input string, train []data.Bar, best, defaultTrain strategy.Result, periods, defaultPeriods []evalPeriod, samples int, searchMode string) string {
	var b bytes.Buffer
	b.WriteString("# Targeted Period Optimization Report\n\n")
	b.WriteString("## Scope\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Train: %s to %s\n", train[0].Time.Format("2006-01-02"), train[len(train)-1].Time.Format("2006-01-02")))
	b.WriteString(fmt.Sprintf("- Train bars: %d\n", len(train)))
	b.WriteString(fmt.Sprintf("- Search mode: %s\n", searchMode))
	b.WriteString(fmt.Sprintf("- Samples: %d\n\n", samples))

	b.WriteString("## Train Result\n\n")
	b.WriteString(fmt.Sprintf("- Optimized: net $%.2f | PF %.2f | DD $%.2f | trades %d | win %.2f%%\n",
		best.NetProfit, best.ProfitFactor, best.MaxDrawdown, best.Trades, best.WinRate*100))
	b.WriteString(fmt.Sprintf("- Current default: net $%.2f | PF %.2f | DD $%.2f | trades %d | win %.2f%%\n\n",
		defaultTrain.NetProfit, defaultTrain.ProfitFactor, defaultTrain.MaxDrawdown, defaultTrain.Trades, defaultTrain.WinRate*100))

	b.WriteString("## Regime Comparison\n\n")
	b.WriteString("| Regime | Optimized Net | Default Net | Optimized PF | Default PF | Optimized DD | Default DD | Optimized Trades | Default Trades |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	defaultByName := map[string]evalPeriod{}
	for _, p := range defaultPeriods {
		defaultByName[p.Name] = p
	}
	for _, p := range periods {
		d := defaultByName[p.Name]
		b.WriteString(fmt.Sprintf("| %s | $%.2f | $%.2f | %.2f | %.2f | $%.2f | $%.2f | %d | %d |\n",
			p.Name,
			p.Result.NetProfit,
			d.Result.NetProfit,
			p.Result.ProfitFactor,
			d.Result.ProfitFactor,
			p.Result.MaxDrawdown,
			d.Result.MaxDrawdown,
			p.Result.Trades,
			d.Result.Trades,
		))
	}
	return b.String()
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
