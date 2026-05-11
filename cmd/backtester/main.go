package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/engine"
	"sovereign-engine/internal/strategy"
)

func main() {
	input := flag.String("input", "NQ 06-26.Last.txt", "path to the source OHLC file")
	timeframe := flag.Int("timeframe", 2, "bar size in minutes after aggregation")
	workers := flag.Int("workers", runtime.NumCPU(), "number of optimizer workers")
	optimize := flag.Bool("optimize", false, "run a parameter sweep instead of a single backtest")
	searchProfile := flag.String("search-profile", "starter", "search profile: starter or broad")
	searchMode := flag.String("search-mode", "grid", "search mode: grid, random, or refine")
	samples := flag.Int("samples", 1000, "number of random samples when search-mode=random")
	seed := flag.Int64("seed", 42, "random seed for random search")
	refineFrom := flag.String("refine-from", "", "path to optimization csv whose top result will be used as the refinement center")
	stopTicks := flag.String("stop-ticks", "50", "single value or range start:end:step")
	targetTicks := flag.String("target-ticks", "600", "single value or range start:end:step")
	bbDev := flag.String("bb-dev", "2.95", "single value or range start:end:step")
	report := flag.String("report", "", "optional csv report output path")
	topReport := flag.String("top-report", "", "optional markdown summary output path for top optimization results")
	presetOut := flag.String("preset-out", "", "optional json preset output path for the best result")
	flag.Parse()

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}

	if len(bars) == 0 {
		log.Fatal("no bars loaded")
	}

	base := strategy.DefaultParams()

	if !*optimize {
		res := strategy.RunTest(bars, base)
		printRun("default", res)
		if *report != "" {
			if err := writeTradeReport(*report, res.TradeLog); err != nil {
				log.Fatalf("write report: %v", err)
			}
			fmt.Printf("Trade report written to %s\n", *report)
		}
		return
	}

	var paramSpace []strategy.Params
	switch *searchMode {
	case "grid":
		paramSpace, err = buildParamSpace(base, *stopTicks, *targetTicks, *bbDev)
		if err != nil {
			log.Fatalf("build parameter space: %v", err)
		}
	case "random":
		paramSpace = strategy.BuildRandomParamSpace(base, *samples, *seed, *searchProfile)
	case "refine":
		if *refineFrom == "" {
			log.Fatal("search-mode=refine requires -refine-from")
		}
		center, err := strategy.LoadBestParamsFromReport(*refineFrom)
		if err != nil {
			log.Fatalf("load refine center: %v", err)
		}
		paramSpace = strategy.BuildRefinedParamSpace(center, *samples, *seed)
	default:
		log.Fatalf("unsupported search mode: %s", *searchMode)
	}

	results := engine.Optimize(bars, paramSpace, *workers)
	if len(results) == 0 {
		log.Fatal("optimizer returned no results")
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].NetProfit == results[j].NetProfit {
			return results[i].ProfitFactor > results[j].ProfitFactor
		}
		return results[i].NetProfit > results[j].NetProfit
	})

	top := 5
	if len(results) < top {
		top = len(results)
	}

	fmt.Printf("Loaded %d Heiken Ashi bars from %s\n", len(bars), filepath.Base(*input))
	fmt.Printf("Evaluated %d parameter sets with %d workers\n\n", len(results), *workers)
	for i := 0; i < top; i++ {
		label := fmt.Sprintf("rank %d", i+1)
		printRun(label, results[i])
	}

	if *report != "" {
		if err := writeOptimizeReport(*report, results); err != nil {
			log.Fatalf("write optimize report: %v", err)
		}
		fmt.Printf("Optimization report written to %s\n", *report)
	}
	if *topReport != "" {
		if err := writeTopSummary(*topReport, results, 20); err != nil {
			log.Fatalf("write top summary: %v", err)
		}
		fmt.Printf("Top summary written to %s\n", *topReport)
	}
	if *presetOut != "" {
		if err := writeBestPreset(*presetOut, results[0].Params); err != nil {
			log.Fatalf("write best preset: %v", err)
		}
		fmt.Printf("Best preset written to %s\n", *presetOut)
	}
}

func printRun(label string, res strategy.Result) {
	fmt.Printf("[%s] stop=%d target=%d bbDev=%.2f trades=%d winRate=%.2f%% net=$%.2f pf=%.2f maxDD=$%.2f sharpe=%.2f\n",
		label,
		res.Params.FixedTrailingStop,
		res.Params.FixedTP,
		res.Params.BBDeviation,
		res.Trades,
		res.WinRate*100,
		res.NetProfit,
		res.ProfitFactor,
		res.MaxDrawdown,
		res.Sharpe,
	)
}

func buildParamSpace(base strategy.Params, stopSpec, targetSpec, bbDevSpec string) ([]strategy.Params, error) {
	stops, err := parseIntSpec(stopSpec)
	if err != nil {
		return nil, fmt.Errorf("stop-ticks: %w", err)
	}
	targets, err := parseIntSpec(targetSpec)
	if err != nil {
		return nil, fmt.Errorf("target-ticks: %w", err)
	}
	devs, err := parseFloatSpec(bbDevSpec)
	if err != nil {
		return nil, fmt.Errorf("bb-dev: %w", err)
	}

	params := make([]strategy.Params, 0, len(stops)*len(targets)*len(devs))
	for _, stop := range stops {
		for _, target := range targets {
			for _, dev := range devs {
				p := base
				p.FixedTrailingStop = stop
				p.FixedTP = target
				p.BBDeviation = dev
				params = append(params, p)
			}
		}
	}
	return params, nil
}

func parseIntSpec(spec string) ([]int, error) {
	if !strings.Contains(spec, ":") {
		var v int
		_, err := fmt.Sscanf(spec, "%d", &v)
		if err != nil {
			return nil, err
		}
		return []int{v}, nil
	}

	var start, end, step int
	_, err := fmt.Sscanf(spec, "%d:%d:%d", &start, &end, &step)
	if err != nil {
		return nil, err
	}
	if step <= 0 {
		return nil, fmt.Errorf("step must be positive")
	}
	if start > end {
		return nil, fmt.Errorf("start must be <= end")
	}

	out := make([]int, 0, (end-start)/step+1)
	for v := start; v <= end; v += step {
		out = append(out, v)
	}
	return out, nil
}

func parseFloatSpec(spec string) ([]float64, error) {
	if !strings.Contains(spec, ":") {
		var v float64
		_, err := fmt.Sscanf(spec, "%f", &v)
		if err != nil {
			return nil, err
		}
		return []float64{v}, nil
	}

	var start, end, step float64
	_, err := fmt.Sscanf(spec, "%f:%f:%f", &start, &end, &step)
	if err != nil {
		return nil, err
	}
	if step <= 0 {
		return nil, fmt.Errorf("step must be positive")
	}
	if start > end {
		return nil, fmt.Errorf("start must be <= end")
	}

	out := []float64{}
	for v := start; v <= end+1e-9; v += step {
		out = append(out, v)
	}
	return out, nil
}

func writeTradeReport(path string, trades []strategy.Trade) error {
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

	if err := w.Write([]string{"type", "direction", "entry_time", "exit_time", "entry_price", "exit_price", "pnl", "reason"}); err != nil {
		return err
	}
	for _, t := range trades {
		if err := w.Write([]string{
			string(t.Type),
			fmt.Sprintf("%d", t.Direction),
			t.EntryTime.Format("2006-01-02 15:04:05"),
			t.ExitTime.Format("2006-01-02 15:04:05"),
			fmt.Sprintf("%.4f", t.EntryPrice),
			fmt.Sprintf("%.4f", t.ExitPrice),
			fmt.Sprintf("%.2f", t.PnL),
			t.Reason,
		}); err != nil {
			return err
		}
	}
	return w.Error()
}

func writeOptimizeReport(path string, results []strategy.Result) error {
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

	if err := w.Write([]string{"stop_ticks", "target_ticks", "bb_dev", "trades", "win_rate", "net_profit", "profit_factor", "max_drawdown", "sharpe", "params_json"}); err != nil {
		return err
	}
	for _, r := range results {
		rawParams, err := json.Marshal(r.Params)
		if err != nil {
			return err
		}
		if err := w.Write([]string{
			fmt.Sprintf("%d", r.Params.FixedTrailingStop),
			fmt.Sprintf("%d", r.Params.FixedTP),
			fmt.Sprintf("%.2f", r.Params.BBDeviation),
			fmt.Sprintf("%d", r.Trades),
			fmt.Sprintf("%.6f", r.WinRate),
			fmt.Sprintf("%.2f", r.NetProfit),
			fmt.Sprintf("%.6f", r.ProfitFactor),
			fmt.Sprintf("%.2f", r.MaxDrawdown),
			fmt.Sprintf("%.6f", r.Sharpe),
			string(rawParams),
		}); err != nil {
			return err
		}
	}
	return w.Error()
}

func writeTopSummary(path string, results []strategy.Result, top int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if top > len(results) {
		top = len(results)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := fmt.Fprintf(f, "# Top Optimization Results\n\n"); err != nil {
		return err
	}
	for i := 0; i < top; i++ {
		r := results[i]
		if _, err := fmt.Fprintf(
			f,
			"## Rank %d\n\n- Net profit: $%.2f\n- Trades: %d\n- Win rate: %.2f%%\n- Profit factor: %.2f\n- Max drawdown: $%.2f\n- Sharpe: %.2f\n- Stop ticks: %d\n- Target ticks: %d\n- BB deviation: %.2f\n\n```json\n",
			i+1,
			r.NetProfit,
			r.Trades,
			r.WinRate*100,
			r.ProfitFactor,
			r.MaxDrawdown,
			r.Sharpe,
			r.Params.FixedTrailingStop,
			r.Params.FixedTP,
			r.Params.BBDeviation,
		); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(r.Params, "", "  ")
		if err != nil {
			return err
		}
		if _, err := f.Write(raw); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(f, "\n```\n\n"); err != nil {
			return err
		}
	}
	return nil
}

func writeBestPreset(path string, params strategy.Params) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(params, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
