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
	optimize := flag.Bool("optimize", false, "run random optimization")
	samples := flag.Int("samples", 1000, "optimization samples")
	seed := flag.Int64("seed", 42, "random seed")
	workers := flag.Int("workers", runtime.NumCPU(), "optimizer workers")
	pointValue := flag.Float64("point-value", 2, "instrument point value, 2 for MNQ")
	orderQty := flag.Int("qty", 6, "micro contracts per trade")
	maxDailyLoss := flag.Float64("max-daily-loss", 500, "daily loss cap for optimization")
	maxDDTarget := flag.Float64("max-dd-target", 500, "drawdown target for ranking")
	minTrades := flag.Int("min-trades", 100, "minimum trades required for ranking")
	accountSize := flag.Float64("account-size", 25000, "account size for DD percent")
	sourceTimezone := flag.String("source-timezone", "UTC", "timezone of timestamp strings in the input file")
	sessionTimezone := flag.String("session-timezone", "America/New_York", "timezone used for FibTrader session windows")
	robustRerank := flag.Bool("robust-rerank", false, "rerank top candidates by annual robustness")
	robustTop := flag.Int("robust-top", 100, "number of top full-sample candidates to annual-rerank")
	report := flag.String("report", "reports/fibtrader_nq_mnq5m.md", "markdown report output")
	csvOut := flag.String("csv", "", "optional optimization CSV")
	presetOut := flag.String("preset-out", "", "optional best preset JSON")
	flag.Parse()

	bars, err := data.LoadOHLC(*input, *timeframe)
	if err != nil {
		log.Fatalf("load bars: %v", err)
	}
	if len(bars) < 100 {
		log.Fatalf("not enough bars: %d", len(bars))
	}
	bars, err = convertBarTimezone(bars, *sourceTimezone, *sessionTimezone)
	if err != nil {
		log.Fatalf("convert timezone: %v", err)
	}

	base := strategy.DefaultFibTraderParams()
	base.PointValue = *pointValue
	base.OrderQuantity = *orderQty
	base.MaxDailyLoss = *maxDailyLoss

	defaultResult := strategy.RunFibTraderTest(bars, base)
	results := []strategy.FibTraderResult{defaultResult}
	robustStats := map[string][]fibPeriodResult{}
	if *optimize {
		params := strategy.BuildFibTraderParamSpace(base, *samples, *seed)
		results = optimizeFibTrader(bars, params, *workers)
		sortFibResults(results, *maxDDTarget, *minTrades)
		if *robustRerank {
			results, robustStats = rerankByAnnualRobustness(bars, results, *robustTop, *maxDDTarget, *minTrades)
		}
	}

	best := results[0]
	if err := os.MkdirAll(filepath.Dir(*report), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*report, []byte(buildReport(*input, bars, *timeframe, *sourceTimezone, *sessionTimezone, defaultResult, results, robustStats, *maxDDTarget, *accountSize, *minTrades)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}
	fmt.Printf("FibTrader report written to %s\n", *report)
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

func optimizeFibTrader(bars []data.Bar, paramSpace []strategy.FibTraderParams, workers int) []strategy.FibTraderResult {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	jobs := make(chan strategy.FibTraderParams, len(paramSpace))
	results := make(chan strategy.FibTraderResult, len(paramSpace))
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				results <- strategy.RunFibTraderTest(bars, p)
			}
		}()
	}

	for _, p := range paramSpace {
		jobs <- p
	}
	close(jobs)
	wg.Wait()
	close(results)

	out := make([]strategy.FibTraderResult, 0, len(paramSpace))
	for result := range results {
		out = append(out, result)
	}
	return out
}

func convertBarTimezone(bars []data.Bar, sourceTimezone, sessionTimezone string) ([]data.Bar, error) {
	sourceLoc, err := time.LoadLocation(sourceTimezone)
	if err != nil {
		return nil, err
	}
	sessionLoc, err := time.LoadLocation(sessionTimezone)
	if err != nil {
		return nil, err
	}
	out := make([]data.Bar, len(bars))
	for i, bar := range bars {
		sourceTime := time.Date(
			bar.Time.Year(), bar.Time.Month(), bar.Time.Day(),
			bar.Time.Hour(), bar.Time.Minute(), bar.Time.Second(), bar.Time.Nanosecond(),
			sourceLoc,
		)
		bar.Time = sourceTime.In(sessionLoc)
		out[i] = bar
	}
	return out, nil
}

type fibPeriodResult struct {
	Name   string
	Start  time.Time
	End    time.Time
	Result strategy.FibTraderResult
}

func sortFibResults(results []strategy.FibTraderResult, maxDDTarget float64, minTrades int) {
	sort.Slice(results, func(i, j int) bool {
		si := fibScore(results[i], maxDDTarget, minTrades)
		sj := fibScore(results[j], maxDDTarget, minTrades)
		if si == sj {
			return results[i].MaxDrawdown < results[j].MaxDrawdown
		}
		return si > sj
	})
}

func rerankByAnnualRobustness(bars []data.Bar, results []strategy.FibTraderResult, topN int, maxDDTarget float64, minTrades int) ([]strategy.FibTraderResult, map[string][]fibPeriodResult) {
	if topN <= 0 || topN > len(results) {
		topN = len(results)
	}
	candidates := append([]strategy.FibTraderResult(nil), results[:topN]...)
	stats := make(map[string][]fibPeriodResult, topN)
	sort.Slice(candidates, func(i, j int) bool {
		ki := fibParamKey(candidates[i].Params)
		kj := fibParamKey(candidates[j].Params)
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
	out := append([]strategy.FibTraderResult(nil), candidates...)
	if len(results) > topN {
		out = append(out, results[topN:]...)
	}
	return out, stats
}

func evaluateAnnualPeriods(bars []data.Bar, p strategy.FibTraderParams) []fibPeriodResult {
	if len(bars) == 0 {
		return nil
	}
	out := []fibPeriodResult{}
	startYear := bars[0].Time.Year()
	lastYear := bars[len(bars)-1].Time.Year()
	for year := startYear; year <= lastYear; year++ {
		start := time.Date(year, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		end := time.Date(year+1, 1, 1, 0, 0, 0, 0, bars[0].Time.Location())
		sliced := sliceBarsByTime(bars, start, end)
		if len(sliced) < 200 {
			continue
		}
		out = append(out, fibPeriodResult{
			Name:   fmt.Sprintf("%d", year),
			Start:  start,
			End:    end,
			Result: strategy.RunFibTraderTest(sliced, p),
		})
	}
	return out
}

func annualRobustScore(full strategy.FibTraderResult, periods []fibPeriodResult, maxDDTarget float64, minTrades int) float64 {
	score := fibScore(full, maxDDTarget, minTrades)
	losingYears := 0
	worstYear := 0.0
	for _, period := range periods {
		r := period.Result
		if r.NetProfit < 0 {
			losingYears++
		}
		if r.NetProfit < worstYear {
			worstYear = r.NetProfit
		}
		score += r.NetProfit * 0.25
		score -= r.MaxDrawdown * 1.5
		if maxDDTarget > 0 && r.MaxDrawdown > maxDDTarget {
			score -= (r.MaxDrawdown - maxDDTarget) * 8
		}
	}
	score -= float64(losingYears) * 15000
	score += worstYear
	return score
}

func fibScore(r strategy.FibTraderResult, maxDDTarget float64, minTrades int) float64 {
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
		ddPenalty = (r.MaxDrawdown - maxDDTarget) * 20
	}
	return r.NetProfit + pf*1000 - r.MaxDrawdown*2 - ddPenalty
}

func buildReport(input string, bars []data.Bar, timeframe int, sourceTimezone string, sessionTimezone string, defaultResult strategy.FibTraderResult, results []strategy.FibTraderResult, robustStats map[string][]fibPeriodResult, maxDDTarget float64, accountSize float64, minTrades int) string {
	var b bytes.Buffer
	best := results[0]
	top := 20
	if len(results) < top {
		top = len(results)
	}
	b.WriteString("# FibTrader NQ/MNQ Optimization Report\n\n")
	b.WriteString("## Dataset\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Timeframe: %d minutes\n", timeframe))
	b.WriteString(fmt.Sprintf("- Source timezone: %s\n", sourceTimezone))
	b.WriteString(fmt.Sprintf("- Session timezone: %s\n", sessionTimezone))
	b.WriteString(fmt.Sprintf("- Bars: %d\n", len(bars)))
	b.WriteString(fmt.Sprintf("- Coverage: %s to %s\n", bars[0].Time.Format("2006-01-02 15:04"), bars[len(bars)-1].Time.Format("2006-01-02 15:04")))
	b.WriteString(fmt.Sprintf("- Account size: $%.2f\n", accountSize))
	b.WriteString(fmt.Sprintf("- DD target: $%.2f\n", maxDDTarget))
	b.WriteString(fmt.Sprintf("- Minimum ranked trades: %d\n\n", minTrades))

	b.WriteString("## Default Result\n\n")
	writeResult(&b, defaultResult, accountSize)
	b.WriteString("## Best Ranked Result\n\n")
	writeResult(&b, best, accountSize)
	b.WriteString("Best params:\n\n```json\n")
	b.WriteString(mustJSON(best.Params))
	b.WriteString("\n```\n\n")

	b.WriteString("## Top Results\n\n")
	b.WriteString("| Rank | Score | Net | PF | DD | Worst Day | Trades | Win % | Sessions | London | NY | Momentum | Min Ticks | Qty | Daily Loss | Max Trades | Partial | BE | Trail |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---:|---:|---:|---:|---:|---|---|---|\n")
	for i := 0; i < top; i++ {
		r := results[i]
		p := r.Params
		b.WriteString(fmt.Sprintf("| %d | %.2f | $%.2f | %.2f | $%.2f | $%.2f | %d | %.2f%% | %s | %s | %s | %.2f | %d | %d | $%.0f | %d | %t | %d/%d | %d/%d |\n",
			i+1,
			fibScore(r, maxDDTarget, minTrades),
			r.NetProfit,
			r.ProfitFactor,
			r.MaxDrawdown,
			r.WorstDayPnL,
			r.Trades,
			r.WinRate*100,
			sessionLabel(p),
			minuteRange(p.LondonWindowStartMinute, p.LondonWindowEndMinute),
			minuteRange(p.NYWindowStartMinute, p.NYWindowEndMinute),
			p.MomentumBodyPercent,
			p.MinMomentumTicks,
			p.OrderQuantity,
			p.MaxDailyLoss,
			p.MaxTradesPerDay,
			p.EnablePartialExit,
			p.BreakEvenTrigger,
			p.BELockIn,
			p.TrailStopDistance,
			p.TrailStep,
		))
	}

	if periods, ok := robustStats[fibParamKey(best.Params)]; ok && len(periods) > 0 {
		b.WriteString("\n## Annual Robustness For Best\n\n")
		b.WriteString("| Year | Net | PF | DD | Worst Day | Trades | Win % |\n")
		b.WriteString("|---|---:|---:|---:|---:|---:|---:|\n")
		for _, period := range periods {
			r := period.Result
			b.WriteString(fmt.Sprintf("| %s | $%.2f | %.2f | $%.2f | $%.2f | %d | %.2f%% |\n",
				period.Name, r.NetProfit, r.ProfitFactor, r.MaxDrawdown, r.WorstDayPnL, r.Trades, r.WinRate*100))
		}
	}
	return b.String()
}

func writeResult(b *bytes.Buffer, r strategy.FibTraderResult, accountSize float64) {
	b.WriteString(fmt.Sprintf("- Net profit: $%.2f\n", r.NetProfit))
	b.WriteString(fmt.Sprintf("- Profit factor: %.2f\n", r.ProfitFactor))
	b.WriteString(fmt.Sprintf("- Max drawdown: $%.2f\n", r.MaxDrawdown))
	b.WriteString(fmt.Sprintf("- Worst closed day: $%.2f\n", r.WorstDayPnL))
	if accountSize > 0 {
		b.WriteString(fmt.Sprintf("- Max drawdown as account percent: %.2f%%\n", r.MaxDrawdown/accountSize*100))
	}
	b.WriteString(fmt.Sprintf("- Trades: %d\n", r.Trades))
	b.WriteString(fmt.Sprintf("- Win rate: %.2f%%\n\n", r.WinRate*100))
}

func writeCSV(path string, results []strategy.FibTraderResult) error {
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
	if err := w.Write([]string{"rank", "net_profit", "profit_factor", "max_drawdown", "worst_day_pnl", "trades", "win_rate", "params_json"}); err != nil {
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
			fmt.Sprintf("%.2f", r.WorstDayPnL),
			fmt.Sprintf("%d", r.Trades),
			fmt.Sprintf("%.6f", r.WinRate),
			string(raw),
		}); err != nil {
			return err
		}
	}
	return nil
}

func minuteRange(start, end int) string {
	return fmt.Sprintf("%02d:%02d-%02d:%02d", start/60, start%60, end/60, end%60)
}

func sessionLabel(p strategy.FibTraderParams) string {
	if p.EnableLondonSession && p.EnableNYSession {
		return "London+NY"
	}
	if p.EnableLondonSession {
		return "London"
	}
	return "NY"
}

func sliceBarsByTime(bars []data.Bar, start, end time.Time) []data.Bar {
	out := make([]data.Bar, 0)
	for _, bar := range bars {
		if (bar.Time.Equal(start) || bar.Time.After(start)) && bar.Time.Before(end) {
			out = append(out, bar)
		}
	}
	return out
}

func fibParamKey(p strategy.FibTraderParams) string {
	raw, _ := json.Marshal(p)
	return string(raw)
}

func mustJSON(v any) string {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}
