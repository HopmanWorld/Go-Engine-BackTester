package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var excludedColumns = map[string]bool{
	"timestamp":              true,
	"split":                  true,
	"regime":                 true,
	"walk_forward_test_year": true,
	"future_log_return":      true,
	"label":                  true,
}

var labels = []string{"-1", "0", "1"}

type classStats struct {
	Count int
	Sum   []float64
	SumSq []float64
	Mean  []float64
	Var   []float64
}

type model struct {
	Features []string
	Classes  map[string]*classStats
	Total    int
}

type prediction struct {
	Label  string
	Margin float64
	Split  string
	Regime string
}

type filterStats struct {
	Name       string
	Threshold  float64
	Mode       string
	Period     string
	Trades     int
	Wins       int
	Losses     int
	Net        float64
	Peak       float64
	GrossWin   float64
	GrossLoss  float64
	MaxDD      float64
	Missing    int
	Aligned    int
	Neutral    int
	Contrary   int
	Confidence int
}

func main() {
	featuresPath := flag.String("features", "reports/nq_2015_2026_ml_features_h5.csv", "ML feature CSV")
	tradesPath := flag.String("trades", "reports/nq_databento_default_trades.csv", "strategy trade CSV")
	mdOut := flag.String("md-out", "reports/nq_ml_trade_filter.md", "markdown report output")
	csvOut := flag.String("csv-out", "reports/nq_ml_trade_filter.csv", "CSV report output")
	lagMinutes := flag.Int("signal-lag-minutes", 2, "minutes to subtract from entry time for completed signal bar")
	thresholdsRaw := flag.String("thresholds", "0,0.5,1,2,3,5,8,13,21", "comma-separated confidence margins")
	flag.Parse()

	thresholds, err := parseThresholds(*thresholdsRaw)
	if err != nil {
		log.Fatalf("parse thresholds: %v", err)
	}
	m, err := trainModel(*featuresPath)
	if err != nil {
		log.Fatalf("train model: %v", err)
	}
	preds, err := buildPredictions(*featuresPath, m)
	if err != nil {
		log.Fatalf("build predictions: %v", err)
	}
	stats, err := evaluateTrades(*tradesPath, preds, time.Duration(*lagMinutes)*time.Minute, thresholds)
	if err != nil {
		log.Fatalf("evaluate trades: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(*mdOut), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*mdOut, []byte(buildMarkdown(*featuresPath, *tradesPath, *lagMinutes, stats)), 0o644); err != nil {
		log.Fatalf("write markdown: %v", err)
	}
	if err := writeCSV(*csvOut, stats); err != nil {
		log.Fatalf("write csv: %v", err)
	}

	best := bestStats(stats)
	fmt.Printf("ML trade filter report written to %s\n", *mdOut)
	fmt.Printf("ML trade filter csv written to %s\n", *csvOut)
	fmt.Printf("Best filtered test row: %s %s threshold %.2f net=$%.2f trades=%d pf=%.2f dd=$%.2f\n",
		best.Mode, best.Period, best.Threshold, best.Net, best.Trades, profitFactor(best), best.MaxDD)
}

func trainModel(path string) (model, error) {
	file, err := os.Open(path)
	if err != nil {
		return model{}, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return model{}, err
	}
	features, indexes, splitIdx, labelIdx, _, _, err := columnPlan(header)
	if err != nil {
		return model{}, err
	}
	m := model{Features: features, Classes: map[string]*classStats{}}
	for _, label := range labels {
		m.Classes[label] = &classStats{Sum: make([]float64, len(features)), SumSq: make([]float64, len(features))}
	}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return model{}, err
		}
		if row[splitIdx] != "train" {
			continue
		}
		stats := m.Classes[row[labelIdx]]
		if stats == nil {
			continue
		}
		values := featureValues(row, indexes)
		stats.Count++
		m.Total++
		for i, value := range values {
			stats.Sum[i] += value
			stats.SumSq[i] += value * value
		}
	}
	for _, stats := range m.Classes {
		stats.Mean = make([]float64, len(features))
		stats.Var = make([]float64, len(features))
		if stats.Count == 0 {
			continue
		}
		for i := range features {
			mean := stats.Sum[i] / float64(stats.Count)
			variance := stats.SumSq[i]/float64(stats.Count) - mean*mean
			if variance < 1e-12 {
				variance = 1e-12
			}
			stats.Mean[i] = mean
			stats.Var[i] = variance
		}
	}
	return m, nil
}

func buildPredictions(path string, m model) (map[string]prediction, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	_, indexes, splitIdx, _, _, regimeIdx, err := columnPlan(header)
	if err != nil {
		return nil, err
	}
	tsIdx := indexOf(header, "timestamp")
	out := make(map[string]prediction, 2_000_000)
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		label, margin := predict(m, featureValues(row, indexes))
		out[row[tsIdx]] = prediction{Label: label, Margin: margin, Split: row[splitIdx], Regime: row[regimeIdx]}
	}
	return out, nil
}

func evaluateTrades(path string, preds map[string]prediction, lag time.Duration, thresholds []float64) ([]filterStats, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	dirIdx := indexOf(header, "direction")
	entryIdx := indexOf(header, "entry_time")
	pnlIdx := indexOf(header, "pnl")
	if dirIdx < 0 || entryIdx < 0 || pnlIdx < 0 {
		return nil, fmt.Errorf("missing required trade columns")
	}

	stats := initStats(thresholds)
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		entryTime, err := time.Parse("2006-01-02 15:04:05", row[entryIdx])
		if err != nil {
			return nil, err
		}
		key := entryTime.Add(-lag).Format("2006-01-02 15:04:05")
		pred, ok := preds[key]
		periods := []string{"full"}
		if ok && pred.Split == "test" {
			periods = append(periods, "test")
		}
		if ok && pred.Split == "train" {
			periods = append(periods, "train")
		}
		direction := row[dirIdx]
		pnl := parseFloat(row[pnlIdx])
		for _, period := range periods {
			for i := range stats {
				if stats[i].Period != period {
					continue
				}
				considerTrade(&stats[i], direction, pnl, pred, ok)
			}
		}
	}
	return stats, nil
}

func initStats(thresholds []float64) []filterStats {
	out := []filterStats{}
	for _, period := range []string{"full", "train", "test"} {
		out = append(out, filterStats{Name: "All strategy trades", Mode: "all", Period: period})
		for _, threshold := range thresholds {
			out = append(out, filterStats{Name: "Keep aligned ML trades only", Mode: "aligned", Period: period, Threshold: threshold})
			out = append(out, filterStats{Name: "Skip only contrary ML trades", Mode: "avoid_contrary", Period: period, Threshold: threshold})
		}
	}
	return out
}

func considerTrade(stats *filterStats, direction string, pnl float64, pred prediction, hasPrediction bool) {
	if !hasPrediction {
		stats.Missing++
		if stats.Mode != "all" {
			return
		}
	} else {
		switch {
		case pred.Label == "0":
			stats.Neutral++
		case pred.Label == direction:
			stats.Aligned++
		default:
			stats.Contrary++
		}
		if pred.Margin >= stats.Threshold {
			stats.Confidence++
		}
	}

	keep := false
	switch stats.Mode {
	case "all":
		keep = true
	case "aligned":
		keep = hasPrediction && pred.Label == direction && pred.Margin >= stats.Threshold
	case "avoid_contrary":
		keep = !hasPrediction || pred.Label == "0" || pred.Label == direction || pred.Margin < stats.Threshold
	}
	if !keep {
		return
	}
	stats.Trades++
	stats.Net += pnl
	if pnl >= 0 {
		stats.Wins++
		stats.GrossWin += pnl
	} else {
		stats.Losses++
		stats.GrossLoss += -pnl
	}
	updateDrawdown(stats)
}

func updateDrawdown(stats *filterStats) {
	if stats.Net > stats.Peak {
		stats.Peak = stats.Net
	}
	dd := stats.Peak - stats.Net
	if dd > stats.MaxDD {
		stats.MaxDD = dd
	}
}

func buildMarkdown(featuresPath, tradesPath string, lagMinutes int, stats []filterStats) string {
	var b strings.Builder
	b.WriteString("# NQ ML Trade Filter Evaluation\n\n")
	b.WriteString("## Scope\n\n")
	b.WriteString(fmt.Sprintf("- Features: %s\n", filepath.Base(featuresPath)))
	b.WriteString(fmt.Sprintf("- Trades: %s\n", filepath.Base(tradesPath)))
	b.WriteString(fmt.Sprintf("- Signal timestamp: entry time minus %d minutes\n", lagMinutes))
	b.WriteString("- Model: Gaussian Naive Bayes trained only on ML rows marked train.\n")
	b.WriteString("- Purpose: test whether ML would have improved the existing strategy as an entry filter.\n\n")
	for _, period := range []string{"full", "train", "test"} {
		b.WriteString(fmt.Sprintf("## %s Period\n\n", title(period)))
		b.WriteString("| Mode | Margin | Trades | Net | PF | DD | Win Rate | Avg/Trade | Missing | Aligned | Neutral | Contrary | Confident |\n")
		b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, stat := range stats {
			if stat.Period != period {
				continue
			}
			b.WriteString(fmt.Sprintf("| %s | %.2f | %d | $%.2f | %.2f | $%.2f | %.2f%% | $%.2f | %d | %d | %d | %d | %d |\n",
				stat.Mode,
				stat.Threshold,
				stat.Trades,
				stat.Net,
				profitFactor(stat),
				stat.MaxDD,
				winRate(stat)*100,
				safeDiv(stat.Net, float64(stat.Trades)),
				stat.Missing,
				stat.Aligned,
				stat.Neutral,
				stat.Contrary,
				stat.Confidence,
			))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func title(value string) string {
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

func writeCSV(path string, stats []filterStats) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"period", "mode", "threshold", "trades", "net", "profit_factor", "max_drawdown", "win_rate", "avg_trade", "missing", "aligned", "neutral", "contrary", "confident"}); err != nil {
		return err
	}
	for _, stat := range stats {
		if err := writer.Write([]string{
			stat.Period,
			stat.Mode,
			fmt.Sprintf("%.2f", stat.Threshold),
			fmt.Sprintf("%d", stat.Trades),
			fmt.Sprintf("%.2f", stat.Net),
			fmt.Sprintf("%.4f", profitFactor(stat)),
			fmt.Sprintf("%.2f", stat.MaxDD),
			fmt.Sprintf("%.6f", winRate(stat)),
			fmt.Sprintf("%.6f", safeDiv(stat.Net, float64(stat.Trades))),
			fmt.Sprintf("%d", stat.Missing),
			fmt.Sprintf("%d", stat.Aligned),
			fmt.Sprintf("%d", stat.Neutral),
			fmt.Sprintf("%d", stat.Contrary),
			fmt.Sprintf("%d", stat.Confidence),
		}); err != nil {
			return err
		}
	}
	return writer.Error()
}

func bestStats(stats []filterStats) filterStats {
	best := filterStats{}
	for _, stat := range stats {
		if stat.Period != "test" || stat.Mode == "all" || stat.Trades == 0 {
			continue
		}
		if best.Trades == 0 || stat.Net > best.Net {
			best = stat
		}
	}
	return best
}

func columnPlan(header []string) ([]string, []int, int, int, int, int, error) {
	splitIdx := indexOf(header, "split")
	labelIdx := indexOf(header, "label")
	futureReturnIdx := indexOf(header, "future_log_return")
	regimeIdx := indexOf(header, "regime")
	if splitIdx < 0 || labelIdx < 0 || futureReturnIdx < 0 || regimeIdx < 0 {
		return nil, nil, -1, -1, -1, -1, fmt.Errorf("missing required columns")
	}
	features := []string{}
	indexes := []int{}
	for i, name := range header {
		if !excludedColumns[name] {
			features = append(features, name)
			indexes = append(indexes, i)
		}
	}
	return features, indexes, splitIdx, labelIdx, futureReturnIdx, regimeIdx, nil
}

func predict(m model, values []float64) (string, float64) {
	bestLabel := "0"
	bestScore := math.Inf(-1)
	secondScore := math.Inf(-1)
	for _, label := range labels {
		stats := m.Classes[label]
		if stats == nil || stats.Count == 0 {
			continue
		}
		score := math.Log(float64(stats.Count) / float64(m.Total))
		for i, value := range values {
			variance := stats.Var[i]
			score += -0.5 * (math.Log(2*math.Pi*variance) + math.Pow(value-stats.Mean[i], 2)/variance)
		}
		if score > bestScore {
			secondScore = bestScore
			bestScore = score
			bestLabel = label
		} else if score > secondScore {
			secondScore = score
		}
	}
	return bestLabel, bestScore - secondScore
}

func featureValues(row []string, indexes []int) []float64 {
	values := make([]float64, len(indexes))
	for i, idx := range indexes {
		values[i] = parseFloat(row[idx])
	}
	return values
}

func parseThresholds(raw string) ([]float64, error) {
	parts := strings.Split(raw, ",")
	out := make([]float64, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		value, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	sort.Float64s(out)
	return out, nil
}

func indexOf(header []string, name string) int {
	for i, value := range header {
		if value == name {
			return i
		}
	}
	return -1
}

func parseFloat(value string) float64 {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func profitFactor(stats filterStats) float64 {
	if stats.GrossLoss == 0 {
		if stats.GrossWin > 0 {
			return 999999
		}
		return 0
	}
	return stats.GrossWin / stats.GrossLoss
}

func winRate(stats filterStats) float64 {
	return safeDiv(float64(stats.Wins), float64(stats.Trades))
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}
