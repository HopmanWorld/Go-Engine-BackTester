package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/strategy"
)

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input OHLCV file")
	timeframe := flag.Int("timeframe", 5, "aggregation timeframe in minutes")
	heiken := flag.Bool("heiken", false, "use Heiken Ashi bars instead of raw OHLC bars")
	optimize := flag.Bool("optimize", false, "run random optimization")
	samples := flag.Int("samples", 1000, "optimization samples")
	seed := flag.Int64("seed", 42, "random seed")
	workers := flag.Int("workers", runtime.NumCPU(), "optimizer workers")
	maxDDTarget := flag.Float64("max-dd-target", 500, "drawdown target for ranking")
	accountSize := flag.Float64("account-size", 25000, "account size used for drawdown percent reporting")
	minTrades := flag.Int("min-trades", 50, "minimum trades required for optimizer ranking")
	pointValue := flag.Float64("point-value", 20, "instrument point value, 20 for NQ or 2 for MNQ")
	tickSize := flag.Float64("tick-size", 0.25, "instrument tick size")
	contractSize := flag.Int("contract-size", 1, "contracts per trade")
	slippageTicks := flag.Float64("slippage-ticks", 0.5, "slippage ticks per side")
	walkForward := flag.Bool("walk-forward", false, "run blocked annual walk-forward validation when optimizing")
	wfTrainYears := flag.Int("wf-train-years", 4, "walk-forward training years")
	wfTestYears := flag.Int("wf-test-years", 1, "walk-forward test years")
	robustRerank := flag.Bool("robust-rerank", false, "rerank top candidates by annual robustness")
	robustTop := flag.Int("robust-top", 100, "number of top full-sample candidates to annual-rerank")
	report := flag.String("report", "reports/double_fvg_nq5m.md", "markdown report output")
	csvOut := flag.String("csv", "", "optional optimization CSV output")
	presetOut := flag.String("preset-out", "", "optional best preset JSON output")
	flag.Parse()

	bars, err := loadBars(*input, *timeframe, *heiken)
	if err != nil {
		log.Fatalf("load bars: %v", err)
	}
	if len(bars) < 100 {
		log.Fatalf("not enough bars: %d", len(bars))
	}

	base := strategy.DefaultDoubleFVGParams()
	base.PointValue = *pointValue
	base.TickSize = *tickSize
	base.ContractSize = *contractSize
	base.SlippageTicks = *slippageTicks
	defaultResult := strategy.RunDoubleFVGTest(bars, base)

	results := []strategy.DoubleFVGResult{defaultResult}
	wfSteps := []doubleFVGWalkForwardStep{}
	robustStats := map[string][]doubleFVGPeriodResult{}
	if *optimize {
		params := strategy.BuildDoubleFVGParamSpace(base, *samples, *seed)
		results = optimizeDoubleFVG(bars, params, *workers)
		sortDoubleFVGResults(results, *maxDDTarget, *minTrades)
		if *robustRerank {
			results, robustStats = rerankByAnnualRobustness(bars, results, *robustTop, *maxDDTarget, *minTrades)
		}
		if *walkForward {
			wfSteps = runWalkForward(bars, base, *samples, *seed, *workers, *maxDDTarget, *minTrades, *wfTrainYears, *wfTestYears)
		}
	}

	best := results[0]
	if err := os.MkdirAll(filepath.Dir(*report), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*report, []byte(buildReport(*input, bars, *timeframe, *heiken, defaultResult, results, wfSteps, robustStats, *maxDDTarget, *accountSize, *minTrades)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}
	fmt.Printf("Double FVG report written to %s\n", *report)
	fmt.Printf("Best net=$%.2f pf=%.2f dd=$%.2f trades=%d win=%.2f%%\n",
		best.NetProfit, best.ProfitFactor, best.MaxDrawdown, best.Trades, best.WinRate*100)

	if *csvOut != "" {
		if err := writeCSV(*csvOut, results); err != nil {
			log.Fatalf("write csv: %v", err)
		}
		fmt.Printf("Optimization CSV written to %s\n", *csvOut)
	}
	if *presetOut != "" {
		raw, err := json.MarshalIndent(best.Params, "", "  ")
		if err != nil {
			log.Fatalf("marshal preset: %v", err)
		}
		if err := os.WriteFile(*presetOut, raw, 0o644); err != nil {
			log.Fatalf("write preset: %v", err)
		}
		fmt.Printf("Best preset written to %s\n", *presetOut)
	}
}

type doubleFVGWalkForwardStep struct {
	Step       int
	TrainStart time.Time
	TrainEnd   time.Time
	TestStart  time.Time
	TestEnd    time.Time
	TrainBest  strategy.DoubleFVGResult
	TestResult strategy.DoubleFVGResult
}

type doubleFVGPeriodResult struct {
	Name   string
	Start  time.Time
	End    time.Time
	Result strategy.DoubleFVGResult
}

func loadBars(input string, timeframe int, heiken bool) ([]data.Bar, error) {
	if heiken {
		return data.LoadAndTransform(input, timeframe)
	}
	return data.LoadOHLC(input, timeframe)
}

func optimizeDoubleFVG(bars []data.Bar, paramSpace []strategy.DoubleFVGParams, workers int) []strategy.DoubleFVGResult {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}

	jobs := make(chan strategy.DoubleFVGParams, len(paramSpace))
	results := make(chan strategy.DoubleFVGResult, len(paramSpace))
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				results <- strategy.RunDoubleFVGTest(bars, p)
			}
		}()
	}

	for _, p := range paramSpace {
		jobs <- p
	}
	close(jobs)
	wg.Wait()
	close(results)

	out := make([]strategy.DoubleFVGResult, 0, len(paramSpace))
	for result := range results {
		out = append(out, result)
	}
	return out
}

func sortDoubleFVGResults(results []strategy.DoubleFVGResult, maxDDTarget float64, minTrades int) {
	sort.Slice(results, func(i, j int) bool {
		si := doubleFVGScore(results[i], maxDDTarget, minTrades)
		sj := doubleFVGScore(results[j], maxDDTarget, minTrades)
		if si == sj {
			if results[i].MaxDrawdown == results[j].MaxDrawdown {
				return results[i].ProfitFactor > results[j].ProfitFactor
			}
			return results[i].MaxDrawdown < results[j].MaxDrawdown
		}
		return si > sj
	})
}

func rerankByAnnualRobustness(bars []data.Bar, results []strategy.DoubleFVGResult, topN int, maxDDTarget float64, minTrades int) ([]strategy.DoubleFVGResult, map[string][]doubleFVGPeriodResult) {
	if topN <= 0 || topN > len(results) {
		topN = len(results)
	}
	candidates := append([]strategy.DoubleFVGResult(nil), results[:topN]...)
	stats := make(map[string][]doubleFVGPeriodResult, topN)
	sort.Slice(candidates, func(i, j int) bool {
		ki := doubleFVGParamKey(candidates[i].Params)
		kj := doubleFVGParamKey(candidates[j].Params)
		if _, ok := stats[ki]; !ok {
			stats[ki] = evaluateAnnualPeriods(bars, candidates[i].Params)
		}
		if _, ok := stats[kj]; !ok {
			stats[kj] = evaluateAnnualPeriods(bars, candidates[j].Params)
		}
		si := annualRobustScore(candidates[i], stats[ki], maxDDTarget, minTrades)
		sj := annualRobustScore(candidates[j], stats[kj], maxDDTarget, minTrades)
		if si == sj {
			return candidates[i].MaxDrawdown < candidates[j].MaxDrawdown
		}
		return si > sj
	})
	out := append([]strategy.DoubleFVGResult(nil), candidates...)
	if len(results) > topN {
		out = append(out, results[topN:]...)
	}
	return out, stats
}

func evaluateAnnualPeriods(bars []data.Bar, p strategy.DoubleFVGParams) []doubleFVGPeriodResult {
	if len(bars) == 0 {
		return nil
	}
	out := []doubleFVGPeriodResult{}
	startYear := bars[0].Time.Year()
	lastYear := bars[len(bars)-1].Time.Year()
	for year := startYear; year <= lastYear; year++ {
		start := time.Date(year, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		end := time.Date(year+1, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		sliced := sliceBarsByTime(bars, start, end)
		if len(sliced) < 200 {
			continue
		}
		out = append(out, doubleFVGPeriodResult{
			Name:   fmt.Sprintf("%d", year),
			Start:  sliced[0].Time,
			End:    sliced[len(sliced)-1].Time,
			Result: strategy.RunDoubleFVGTest(sliced, p),
		})
	}
	return out
}

func annualRobustScore(full strategy.DoubleFVGResult, periods []doubleFVGPeriodResult, maxDDTarget float64, minTrades int) float64 {
	if full.Trades < minTrades {
		return -1_000_000_000 + float64(full.Trades)
	}
	score := doubleFVGScore(full, maxDDTarget, minTrades)
	negativePeriods := 0
	lowTradePeriods := 0
	overDDPeriods := 0
	for _, period := range periods {
		r := period.Result
		score += r.NetProfit * 0.75
		score -= r.MaxDrawdown * 1.5
		if r.NetProfit < 0 {
			negativePeriods++
			score -= 500
		}
		if r.Trades < 10 {
			lowTradePeriods++
			score -= 250
		}
		if maxDDTarget > 0 && r.MaxDrawdown > maxDDTarget {
			overDDPeriods++
			score -= (r.MaxDrawdown - maxDDTarget) * 10
		}
	}
	score -= float64(negativePeriods*negativePeriods) * 250
	score -= float64(lowTradePeriods) * 100
	score -= float64(overDDPeriods) * 400
	return score
}

func doubleFVGParamKey(p strategy.DoubleFVGParams) string {
	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Sprintf("%v", p)
	}
	return string(raw)
}

func runWalkForward(bars []data.Bar, base strategy.DoubleFVGParams, samples int, seed int64, workers int, maxDDTarget float64, minTrades int, trainYears int, testYears int) []doubleFVGWalkForwardStep {
	if len(bars) == 0 || trainYears <= 0 || testYears <= 0 {
		return nil
	}
	startYear := bars[0].Time.Year()
	lastYear := bars[len(bars)-1].Time.Year()
	steps := []doubleFVGWalkForwardStep{}
	step := 1
	for trainStartYear := startYear; trainStartYear+trainYears+testYears-1 <= lastYear; trainStartYear += testYears {
		trainStart := time.Date(trainStartYear, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		trainEnd := time.Date(trainStartYear+trainYears, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		testEnd := time.Date(trainStartYear+trainYears+testYears, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		train := sliceBarsByTime(bars, trainStart, trainEnd)
		test := sliceBarsByTime(bars, trainEnd, testEnd)
		if len(train) < 1000 || len(test) < 200 {
			continue
		}
		params := strategy.BuildDoubleFVGParamSpace(base, samples, seed+int64(step))
		trainResults := optimizeDoubleFVG(train, params, workers)
		sortDoubleFVGResults(trainResults, maxDDTarget, minTrades)
		best := trainResults[0]
		testResult := strategy.RunDoubleFVGTest(test, best.Params)
		steps = append(steps, doubleFVGWalkForwardStep{
			Step:       step,
			TrainStart: train[0].Time,
			TrainEnd:   train[len(train)-1].Time,
			TestStart:  test[0].Time,
			TestEnd:    test[len(test)-1].Time,
			TrainBest:  best,
			TestResult: testResult,
		})
		step++
	}
	return steps
}

func sliceBarsByTime(bars []data.Bar, start, end time.Time) []data.Bar {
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

func doubleFVGScore(r strategy.DoubleFVGResult, maxDDTarget float64, minTrades int) float64 {
	if r.Trades < minTrades {
		return -1_000_000_000 + float64(r.Trades)
	}
	pf := r.ProfitFactor
	if math.IsInf(pf, 0) || math.IsNaN(pf) {
		pf = 10
	}
	if pf > 10 {
		pf = 10
	}
	ddPenalty := 0.0
	if maxDDTarget > 0 && r.MaxDrawdown > maxDDTarget {
		ddPenalty = (r.MaxDrawdown - maxDDTarget) * 25
	}
	return r.NetProfit + pf*1000 - r.MaxDrawdown*2 - ddPenalty
}

func buildReport(input string, bars []data.Bar, timeframe int, heiken bool, defaultResult strategy.DoubleFVGResult, results []strategy.DoubleFVGResult, wfSteps []doubleFVGWalkForwardStep, robustStats map[string][]doubleFVGPeriodResult, maxDDTarget, accountSize float64, minTrades int) string {
	var b bytes.Buffer
	best := results[0]
	top := 20
	if len(results) < top {
		top = len(results)
	}

	b.WriteString("# Double FVG NQ 5-Minute Optimization Report\n\n")
	b.WriteString("## Dataset\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Timeframe: %d minutes\n", timeframe))
	b.WriteString(fmt.Sprintf("- Bar type: %s\n", barType(heiken)))
	b.WriteString(fmt.Sprintf("- Bars: %d\n", len(bars)))
	b.WriteString(fmt.Sprintf("- Coverage: %s to %s\n", bars[0].Time.Format("2006-01-02 15:04"), bars[len(bars)-1].Time.Format("2006-01-02 15:04")))
	b.WriteString(fmt.Sprintf("- Account size: $%.2f\n", accountSize))
	b.WriteString(fmt.Sprintf("- Drawdown target: $%.2f\n\n", maxDDTarget))
	b.WriteString(fmt.Sprintf("- Minimum ranked trades: %d\n\n", minTrades))

	b.WriteString("## Default Strategy Result\n\n")
	writeResultBullets(&b, defaultResult, accountSize)

	b.WriteString("## Best Ranked Result\n\n")
	writeResultBullets(&b, best, accountSize)
	b.WriteString("\nBest params:\n\n```json\n")
	b.WriteString(mustJSON(best.Params))
	b.WriteString("\n```\n\n")

	bestRobustPeriods := robustStats[doubleFVGParamKey(best.Params)]
	if len(bestRobustPeriods) > 0 {
		b.WriteString("## Best Annual Robustness\n\n")
		b.WriteString("| Period | Net | PF | DD | DD % Account | Trades | Win % |\n")
		b.WriteString("|---|---:|---:|---:|---:|---:|---:|\n")
		negativePeriods := 0
		for _, period := range bestRobustPeriods {
			r := period.Result
			if r.NetProfit < 0 {
				negativePeriods++
			}
			ddPct := 0.0
			if accountSize > 0 {
				ddPct = r.MaxDrawdown / accountSize * 100
			}
			b.WriteString(fmt.Sprintf("| %s | $%.2f | %.2f | $%.2f | %.2f%% | %d | %.2f%% |\n",
				period.Name, r.NetProfit, r.ProfitFactor, r.MaxDrawdown, ddPct, r.Trades, r.WinRate*100))
		}
		b.WriteString(fmt.Sprintf("\nNegative annual periods: `%d` of `%d`.\n\n", negativePeriods, len(bestRobustPeriods)))
	}

	b.WriteString("## Top Results\n\n")
	b.WriteString("| Rank | Score | Net | PF | DD | Trades | Win % | Window | Min FVG | R:R | Stop Cap | BE | Trail | Daily Loss | Max Trades |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---:|---:|---|---:|---:|---:|---:|---:|---:|---:|\n")
	for i := 0; i < top; i++ {
		r := results[i]
		p := r.Params
		b.WriteString(fmt.Sprintf("| %d | %.2f | $%.2f | %.2f | $%.2f | %d | %.2f%% | %s-%s | %d | %.2f | %d | %d/%d | %d/%d | $%.0f | %d |\n",
			i+1,
			doubleFVGScore(r, maxDDTarget, minTrades),
			r.NetProfit,
			r.ProfitFactor,
			r.MaxDrawdown,
			r.Trades,
			r.WinRate*100,
			p.StartTime,
			p.EndTime,
			p.MinFvgTicks,
			p.RewardToRiskRatio,
			p.MaxStopTicks,
			p.BreakEvenTrigger,
			p.BELockIn,
			p.TrailStopDistance,
			p.TrailStep,
			p.MaxDailyLoss,
			p.MaxTradesPerDay,
		))
	}

	if len(wfSteps) > 0 {
		b.WriteString("\n## Walk-Forward Validation\n\n")
		b.WriteString("| Step | Train | Test | Train Net | Test Net | Test PF | Test DD | DD % Account | Test Trades | Test Win % |\n")
		b.WriteString("|---:|---|---|---:|---:|---:|---:|---:|---:|---:|\n")
		totalTrades := []strategy.Trade{}
		for _, step := range wfSteps {
			ddPct := 0.0
			if accountSize > 0 {
				ddPct = step.TestResult.MaxDrawdown / accountSize * 100
			}
			b.WriteString(fmt.Sprintf("| %d | %s to %s | %s to %s | $%.2f | $%.2f | %.2f | $%.2f | %.2f%% | %d | %.2f%% |\n",
				step.Step,
				step.TrainStart.Format("2006"),
				step.TrainEnd.Format("2006"),
				step.TestStart.Format("2006"),
				step.TestEnd.Format("2006"),
				step.TrainBest.NetProfit,
				step.TestResult.NetProfit,
				step.TestResult.ProfitFactor,
				step.TestResult.MaxDrawdown,
				ddPct,
				step.TestResult.Trades,
				step.TestResult.WinRate*100,
			))
			totalTrades = append(totalTrades, step.TestResult.TradeLog...)
		}
		agg := strategy.SummarizeTrades(strategy.Params{}, totalTrades)
		b.WriteString(fmt.Sprintf("\nWalk-forward OOS aggregate: net `$%.2f`, PF `%.2f`, DD `$%.2f`, trades `%d`, win `%.2f%%`.\n",
			agg.NetProfit, agg.ProfitFactor, agg.MaxDrawdown, agg.Trades, agg.WinRate*100))
	}

	b.WriteString("\n## Interpretation Notes\n\n")
	b.WriteString("- Ranking is drawdown-aware, so the highest net profit is not automatically the winner.\n")
	b.WriteString("- The simulator uses conservative same-bar handling: if stop and target are both touched in one bar, stop is assumed first.\n")
	b.WriteString("- This first Go port approximates NT8 fills from OHLC bars. Finalists should still be confirmed in NinjaTrader Strategy Analyzer.\n")
	b.WriteString("- FVG testing defaults to regular candles, not Heiken Ashi, because FVG structure is normally based on true OHLC gaps.\n")
	return b.String()
}

func writeResultBullets(b *bytes.Buffer, r strategy.DoubleFVGResult, accountSize float64) {
	b.WriteString(fmt.Sprintf("- Net profit: $%.2f\n", r.NetProfit))
	b.WriteString(fmt.Sprintf("- Profit factor: %.2f\n", r.ProfitFactor))
	b.WriteString(fmt.Sprintf("- Max drawdown: $%.2f\n", r.MaxDrawdown))
	if accountSize > 0 {
		b.WriteString(fmt.Sprintf("- Max drawdown as account percent: %.2f%%\n", r.MaxDrawdown/accountSize*100))
	}
	b.WriteString(fmt.Sprintf("- Trades: %d\n", r.Trades))
	b.WriteString(fmt.Sprintf("- Win rate: %.2f%%\n\n", r.WinRate*100))
}

func writeCSV(path string, results []strategy.DoubleFVGResult) error {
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
	if err := w.Write([]string{
		"rank", "net_profit", "profit_factor", "max_drawdown", "trades", "win_rate", "params_json",
	}); err != nil {
		return err
	}
	for i, r := range results {
		raw, err := json.Marshal(r.Params)
		if err != nil {
			return err
		}
		if err := w.Write([]string{
			fmt.Sprintf("%d", i+1),
			fmt.Sprintf("%.2f", r.NetProfit),
			fmt.Sprintf("%.6f", r.ProfitFactor),
			fmt.Sprintf("%.2f", r.MaxDrawdown),
			fmt.Sprintf("%d", r.Trades),
			fmt.Sprintf("%.6f", r.WinRate),
			string(raw),
		}); err != nil {
			return err
		}
	}
	return nil
}

func barType(heiken bool) string {
	if heiken {
		return "Heiken Ashi"
	}
	return "Regular OHLC"
}

func mustJSON(v any) string {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}
