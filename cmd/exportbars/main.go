package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sovereign-engine/internal/data"
)

type rowFeatures struct {
	Timestamp        string
	HAOpen           float64
	HAHigh           float64
	HALow            float64
	HAClose          float64
	Volume           float64
	HABody           float64
	HAUpperWick      float64
	HALowerWick      float64
	HABodyPctRange   float64
	HAColor          int
	TrendPersistence int
	LogReturn        float64
	PctReturn        float64
	ZScores          []float64
}

type inspectStats struct {
	Input           string
	Output          string
	Timeframe       int
	Rows            int
	FirstTime       time.Time
	LastTime        time.Time
	MissingBars     int
	ZeroVolumeRows  int
	PositiveReturns int
	NegativeReturns int
	FlatReturns     int
	MinClose        float64
	MaxClose        float64
	MinLogReturn    float64
	MaxLogReturn    float64
	AvgVolume       float64
	RollingWindows  []int
	GeneratedAt     time.Time
}

func main() {
	input := flag.String("input", "NQ_databento_2015_2026.Last.txt", "input .Last.txt or CSV OHLCV file")
	output := flag.String("output", "reports/nq_2015_2026_ha2m_research.csv", "research CSV output")
	inspectOut := flag.String("inspect-out", "", "optional markdown inspection report output")
	timeframe := flag.Int("timeframe", 2, "aggregation timeframe in minutes before Heiken Ashi")
	zWindowsSpec := flag.String("z-windows", "500,1000", "comma-separated rolling z-score windows for log returns")
	flag.Parse()

	windows, err := parseWindows(*zWindowsSpec)
	if err != nil {
		log.Fatalf("parse z-windows: %v", err)
	}

	bars, err := data.LoadAndTransform(*input, *timeframe)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	if len(bars) == 0 {
		log.Fatal("no bars loaded")
	}

	if err := os.MkdirAll(filepath.Dir(*output), 0o755); err != nil {
		log.Fatalf("create output dir: %v", err)
	}
	stats, err := writeResearchCSV(*input, *output, bars, *timeframe, windows)
	if err != nil {
		log.Fatalf("write research csv: %v", err)
	}

	reportPath := *inspectOut
	if reportPath == "" {
		reportPath = strings.TrimSuffix(*output, filepath.Ext(*output)) + "_inspection.md"
	}
	if err := os.WriteFile(reportPath, []byte(buildInspectionReport(stats)), 0o644); err != nil {
		log.Fatalf("write inspection report: %v", err)
	}

	fmt.Printf("Research CSV written to %s\n", *output)
	fmt.Printf("Inspection report written to %s\n", reportPath)
	fmt.Printf("Rows=%d Coverage=%s to %s MissingBars=%d\n",
		stats.Rows,
		stats.FirstTime.Format("2006-01-02 15:04"),
		stats.LastTime.Format("2006-01-02 15:04"),
		stats.MissingBars,
	)
}

func writeResearchCSV(input, output string, bars []data.Bar, timeframe int, windows []int) (inspectStats, error) {
	f, err := os.Create(output)
	if err != nil {
		return inspectStats{}, err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"timestamp",
		"ha_open",
		"ha_high",
		"ha_low",
		"ha_close",
		"volume",
		"ha_body",
		"ha_upper_wick",
		"ha_lower_wick",
		"ha_body_pct_range",
		"ha_color",
		"trend_persistence",
		"log_return",
		"pct_return",
	}
	for _, win := range windows {
		header = append(header, fmt.Sprintf("log_return_z_%d", win))
	}
	if err := w.Write(header); err != nil {
		return inspectStats{}, err
	}

	stats := inspectStats{
		Input:          input,
		Output:         output,
		Timeframe:      timeframe,
		Rows:           len(bars),
		FirstTime:      bars[0].Time,
		LastTime:       bars[len(bars)-1].Time,
		MinClose:       math.Inf(1),
		MaxClose:       math.Inf(-1),
		MinLogReturn:   math.Inf(1),
		MaxLogReturn:   math.Inf(-1),
		RollingWindows: append([]int(nil), windows...),
		GeneratedAt:    time.Now(),
	}

	trendPersistence := 0
	prevColor := 0
	returns := make([]float64, 0, len(bars))
	volumeTotal := 0.0

	for i, bar := range bars {
		haBody := bar.Close - bar.Open
		haRange := bar.High - bar.Low
		upperWick := bar.High - math.Max(bar.Open, bar.Close)
		lowerWick := math.Min(bar.Open, bar.Close) - bar.Low
		bodyPctRange := 0.0
		if haRange != 0 {
			bodyPctRange = haBody / haRange
		}

		color := 0
		if haBody > 0 {
			color = 1
		} else if haBody < 0 {
			color = -1
		}
		if color != 0 && color == prevColor {
			trendPersistence++
		} else if color != 0 {
			trendPersistence = 1
		} else {
			trendPersistence = 0
		}
		if color != 0 {
			prevColor = color
		}

		logReturn := 0.0
		pctReturn := 0.0
		if i > 0 && bars[i-1].Close > 0 && bar.Close > 0 {
			logReturn = math.Log(bar.Close / bars[i-1].Close)
			pctReturn = (bar.Close - bars[i-1].Close) / bars[i-1].Close
		}
		returns = append(returns, logReturn)

		zscores := make([]float64, len(windows))
		for j, win := range windows {
			zscores[j] = rollingZScore(returns, win)
		}

		if i > 0 {
			expected := bars[i-1].Time.Add(time.Duration(timeframe) * time.Minute)
			if bar.Time.After(expected) {
				gap := int(bar.Time.Sub(expected) / (time.Duration(timeframe) * time.Minute))
				if gap > 0 {
					stats.MissingBars += gap
				}
			}
		}
		if bar.Volume == 0 {
			stats.ZeroVolumeRows++
		}
		if logReturn > 0 {
			stats.PositiveReturns++
		} else if logReturn < 0 {
			stats.NegativeReturns++
		} else {
			stats.FlatReturns++
		}
		stats.MinClose = math.Min(stats.MinClose, bar.Close)
		stats.MaxClose = math.Max(stats.MaxClose, bar.Close)
		stats.MinLogReturn = math.Min(stats.MinLogReturn, logReturn)
		stats.MaxLogReturn = math.Max(stats.MaxLogReturn, logReturn)
		volumeTotal += bar.Volume

		row := rowFeatures{
			Timestamp:        bar.Time.Format("2006-01-02 15:04:05"),
			HAOpen:           bar.Open,
			HAHigh:           bar.High,
			HALow:            bar.Low,
			HAClose:          bar.Close,
			Volume:           bar.Volume,
			HABody:           haBody,
			HAUpperWick:      math.Max(upperWick, 0),
			HALowerWick:      math.Max(lowerWick, 0),
			HABodyPctRange:   bodyPctRange,
			HAColor:          color,
			TrendPersistence: trendPersistence,
			LogReturn:        logReturn,
			PctReturn:        pctReturn,
			ZScores:          zscores,
		}
		if err := w.Write(formatRow(row)); err != nil {
			return inspectStats{}, err
		}
	}

	if err := w.Error(); err != nil {
		return inspectStats{}, err
	}
	if len(bars) > 0 {
		stats.AvgVolume = volumeTotal / float64(len(bars))
	}
	return stats, nil
}

func rollingZScore(values []float64, window int) float64 {
	if window <= 1 || len(values) < window {
		return 0
	}
	start := len(values) - window
	windowVals := values[start:]
	mean := 0.0
	for _, v := range windowVals {
		mean += v
	}
	mean /= float64(window)

	variance := 0.0
	for _, v := range windowVals {
		diff := v - mean
		variance += diff * diff
	}
	variance /= float64(window)
	std := math.Sqrt(variance)
	if std == 0 {
		return 0
	}
	return (values[len(values)-1] - mean) / std
}

func formatRow(row rowFeatures) []string {
	out := []string{
		row.Timestamp,
		formatFloat(row.HAOpen),
		formatFloat(row.HAHigh),
		formatFloat(row.HALow),
		formatFloat(row.HAClose),
		formatFloat(row.Volume),
		formatFloat(row.HABody),
		formatFloat(row.HAUpperWick),
		formatFloat(row.HALowerWick),
		formatFloat(row.HABodyPctRange),
		strconv.Itoa(row.HAColor),
		strconv.Itoa(row.TrendPersistence),
		formatFloat(row.LogReturn),
		formatFloat(row.PctReturn),
	}
	for _, z := range row.ZScores {
		out = append(out, formatFloat(z))
	}
	return out
}

func formatFloat(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', 10, 64)
}

func parseWindows(spec string) ([]int, error) {
	parts := strings.Split(spec, ",")
	windows := make([]int, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		win, err := strconv.Atoi(part)
		if err != nil {
			return nil, err
		}
		if win <= 1 {
			return nil, fmt.Errorf("window must be > 1: %d", win)
		}
		windows = append(windows, win)
	}
	return windows, nil
}

func buildInspectionReport(stats inspectStats) string {
	durationDays := stats.LastTime.Sub(stats.FirstTime).Hours() / 24
	return fmt.Sprintf(`# Research Bars Inspection

## Dataset

- Input: %s
- Output: %s
- Timeframe: %d minutes
- Rows: %d
- Coverage: %s to %s
- Span days: %.2f
- Generated: %s

## Continuity

- Missing expected %d-minute bars: %d
- Zero-volume rows: %d

## Return Sanity

- Positive returns: %d
- Negative returns: %d
- Flat returns: %d
- Min log return: %.10f
- Max log return: %.10f

## Price And Volume Sanity

- Min HA close: %.4f
- Max HA close: %.4f
- Average volume: %.2f

## Feature Notes

- The export uses 2-minute Heiken Ashi bars produced by the same loader path as the strategy.
- Raw prices are included for traceability, but model features should primarily use returns, rolling normalization, and HA structure fields.
- Rolling z-score windows: %s
`,
		filepath.Base(stats.Input),
		stats.Output,
		stats.Timeframe,
		stats.Rows,
		stats.FirstTime.Format("2006-01-02 15:04:05"),
		stats.LastTime.Format("2006-01-02 15:04:05"),
		durationDays,
		stats.GeneratedAt.Format(time.RFC3339),
		stats.Timeframe,
		stats.MissingBars,
		stats.ZeroVolumeRows,
		stats.PositiveReturns,
		stats.NegativeReturns,
		stats.FlatReturns,
		stats.MinLogReturn,
		stats.MaxLogReturn,
		stats.MinClose,
		stats.MaxClose,
		stats.AvgVolume,
		intSliceString(stats.RollingWindows),
	)
}

func intSliceString(values []int) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ", ")
}
