package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/strategy"
)

type periodResult struct {
	Name   string
	Start  time.Time
	End    time.Time
	Bars   int
	Result strategy.Result
	Stats  marketStats
}

type marketStats struct {
	AvgClose          float64
	AvgAbsLogReturn   float64
	RealizedVol       float64
	TotalAbsPointMove float64
}

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input OHLCV file")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes")
	mdOut := flag.String("md-out", "reports/nq_databento_default_stress.md", "markdown report output")
	csvOut := flag.String("csv-out", "reports/nq_databento_default_stress.csv", "csv report output")
	flag.Parse()

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	if len(bars) == 0 {
		log.Fatal("no bars loaded")
	}

	params := strategy.DefaultParams()
	yearly := runYearly(bars, params)
	regimes := runRegimes(bars, params)
	full := strategy.RunTest(bars, params)

	if err := os.MkdirAll(filepath.Dir(*mdOut), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*mdOut, []byte(buildMarkdown(*input, bars, full, yearly, regimes)), 0o644); err != nil {
		log.Fatalf("write markdown: %v", err)
	}
	if err := writeCSV(*csvOut, yearly, regimes); err != nil {
		log.Fatalf("write csv: %v", err)
	}

	fmt.Printf("Stress markdown written to %s\n", *mdOut)
	fmt.Printf("Stress csv written to %s\n", *csvOut)
	fmt.Printf("Full default net=$%.2f pf=%.2f dd=$%.2f trades=%d\n",
		full.NetProfit, full.ProfitFactor, full.MaxDrawdown, full.Trades)
}

func runYearly(bars []data.Bar, params strategy.Params) []periodResult {
	startYear := bars[0].Time.Year()
	endYear := bars[len(bars)-1].Time.Year()
	out := []periodResult{}
	for year := startYear; year <= endYear; year++ {
		start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
		sliced := sliceByTime(bars, start, end)
		if len(sliced) < 250 {
			continue
		}
		out = append(out, periodResult{
			Name:   fmt.Sprintf("%d", year),
			Start:  sliced[0].Time,
			End:    sliced[len(sliced)-1].Time,
			Bars:   len(sliced),
			Result: strategy.RunTest(sliced, params),
			Stats:  calcMarketStats(sliced),
		})
	}
	return out
}

func runRegimes(bars []data.Bar, params strategy.Params) []periodResult {
	specs := []struct {
		name  string
		start time.Time
		end   time.Time
	}{
		{"Pre-COVID / Baseline", date(2015, 1, 1), date(2020, 1, 1)},
		{"COVID Shock", date(2020, 1, 1), date(2021, 1, 1)},
		{"2021 Expansion", date(2021, 1, 1), date(2022, 1, 1)},
		{"2022 Bear / Rate Shock", date(2022, 1, 1), date(2023, 1, 1)},
		{"2023 Recovery", date(2023, 1, 1), date(2024, 1, 1)},
		{"2024-2026 AI / High Volatility", date(2024, 1, 1), date(2027, 1, 1)},
	}
	out := []periodResult{}
	for _, spec := range specs {
		sliced := sliceByTime(bars, spec.start, spec.end)
		if len(sliced) < 250 {
			continue
		}
		out = append(out, periodResult{
			Name:   spec.name,
			Start:  sliced[0].Time,
			End:    sliced[len(sliced)-1].Time,
			Bars:   len(sliced),
			Result: strategy.RunTest(sliced, params),
			Stats:  calcMarketStats(sliced),
		})
	}
	return out
}

func sliceByTime(bars []data.Bar, start, end time.Time) []data.Bar {
	startIdx := 0
	for startIdx < len(bars) && bars[startIdx].Time.Before(start) {
		startIdx++
	}
	endIdx := startIdx
	for endIdx < len(bars) && bars[endIdx].Time.Before(end) {
		endIdx++
	}
	if startIdx >= endIdx {
		return nil
	}
	return bars[startIdx:endIdx]
}

func buildMarkdown(input string, bars []data.Bar, full strategy.Result, yearly, regimes []periodResult) string {
	text := "# NQ Default Stress Report\n\n"
	text += "## Dataset\n\n"
	text += fmt.Sprintf("- Input: %s\n", filepath.Base(input))
	text += fmt.Sprintf("- Bars: %d\n", len(bars))
	text += fmt.Sprintf("- Coverage: %s to %s\n\n", bars[0].Time.Format("2006-01-02 15:04"), bars[len(bars)-1].Time.Format("2006-01-02 15:04"))

	text += "## Full Period\n\n"
	text += fmt.Sprintf("- Net: $%.2f\n", full.NetProfit)
	text += fmt.Sprintf("- Profit factor: %.2f\n", full.ProfitFactor)
	text += fmt.Sprintf("- Max drawdown: $%.2f\n", full.MaxDrawdown)
	text += fmt.Sprintf("- Trades: %d\n", full.Trades)
	text += fmt.Sprintf("- Win rate: %.2f%%\n\n", full.WinRate*100)

	text += "## Yearly Stress\n\n"
	text += table(yearly)
	text += "\n## Regime Stress\n\n"
	text += table(regimes)
	return text
}

func table(periods []periodResult) string {
	text := "| Period | Dates | Bars | Net | PF | DD | Trades | Win Rate | Expectancy | Net/Bar | Net/DD | Avg Abs Ret | Vol |\n"
	text += "|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n"
	for _, p := range periods {
		text += fmt.Sprintf("| %s | %s to %s | %d | $%.2f | %.2f | $%.2f | %d | %.2f%% | $%.2f | $%.4f | %.2f | %.6f | %.4f |\n",
			p.Name,
			p.Start.Format("2006-01-02"),
			p.End.Format("2006-01-02"),
			p.Bars,
			p.Result.NetProfit,
			p.Result.ProfitFactor,
			p.Result.MaxDrawdown,
			p.Result.Trades,
			p.Result.WinRate*100,
			expectancy(p.Result),
			safeDiv(p.Result.NetProfit, float64(p.Bars)),
			safeDiv(p.Result.NetProfit, p.Result.MaxDrawdown),
			p.Stats.AvgAbsLogReturn,
			p.Stats.RealizedVol,
		)
	}
	return text
}

func writeCSV(path string, yearly, regimes []periodResult) error {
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
	if err := w.Write([]string{"group", "period", "start", "end", "bars", "net_profit", "profit_factor", "max_drawdown", "trades", "win_rate", "expectancy", "net_per_bar", "net_dd_ratio", "avg_close", "avg_abs_log_return", "realized_vol", "total_abs_point_move"}); err != nil {
		return err
	}
	for _, p := range yearly {
		if err := writePeriod(w, "year", p); err != nil {
			return err
		}
	}
	for _, p := range regimes {
		if err := writePeriod(w, "regime", p); err != nil {
			return err
		}
	}
	return w.Error()
}

func writePeriod(w *csv.Writer, group string, p periodResult) error {
	return w.Write([]string{
		group,
		p.Name,
		p.Start.Format("2006-01-02"),
		p.End.Format("2006-01-02"),
		fmt.Sprintf("%d", p.Bars),
		fmt.Sprintf("%.2f", p.Result.NetProfit),
		fmt.Sprintf("%.2f", p.Result.ProfitFactor),
		fmt.Sprintf("%.2f", p.Result.MaxDrawdown),
		fmt.Sprintf("%d", p.Result.Trades),
		fmt.Sprintf("%.6f", p.Result.WinRate),
		fmt.Sprintf("%.6f", expectancy(p.Result)),
		fmt.Sprintf("%.8f", safeDiv(p.Result.NetProfit, float64(p.Bars))),
		fmt.Sprintf("%.6f", safeDiv(p.Result.NetProfit, p.Result.MaxDrawdown)),
		fmt.Sprintf("%.6f", p.Stats.AvgClose),
		fmt.Sprintf("%.10f", p.Stats.AvgAbsLogReturn),
		fmt.Sprintf("%.10f", p.Stats.RealizedVol),
		fmt.Sprintf("%.6f", p.Stats.TotalAbsPointMove),
	})
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func calcMarketStats(bars []data.Bar) marketStats {
	if len(bars) == 0 {
		return marketStats{}
	}
	sumClose := 0.0
	sumAbsLogReturn := 0.0
	sumSqLogReturn := 0.0
	totalAbsPointMove := 0.0
	returns := 0
	for i, bar := range bars {
		sumClose += bar.Close
		if i == 0 || bars[i-1].Close <= 0 || bar.Close <= 0 {
			continue
		}
		lr := math.Log(bar.Close / bars[i-1].Close)
		sumAbsLogReturn += math.Abs(lr)
		sumSqLogReturn += lr * lr
		totalAbsPointMove += math.Abs(bar.Close - bars[i-1].Close)
		returns++
	}
	stats := marketStats{AvgClose: sumClose / float64(len(bars)), TotalAbsPointMove: totalAbsPointMove}
	if returns > 0 {
		stats.AvgAbsLogReturn = sumAbsLogReturn / float64(returns)
		stats.RealizedVol = math.Sqrt(sumSqLogReturn / float64(returns))
	}
	return stats
}

func expectancy(result strategy.Result) float64 {
	return safeDiv(result.NetProfit, float64(result.Trades))
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}
