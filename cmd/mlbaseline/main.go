package main

import (
	"encoding/csv"
	"encoding/json"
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
)

var excludedColumns = map[string]bool{
	"timestamp":              true,
	"split":                  true,
	"regime":                 true,
	"walk_forward_test_year": true,
	"future_log_return":      true,
	"label":                  true,
}

var labelOrder = []string{"-1", "0", "1"}

type classStats struct {
	Count int       `json:"count"`
	Sum   []float64 `json:"-"`
	SumSq []float64 `json:"-"`
	Mean  []float64 `json:"mean"`
	Var   []float64 `json:"variance"`
}

type model struct {
	Features []string               `json:"features"`
	Classes  map[string]*classStats `json:"classes"`
	Total    int                    `json:"total"`
}

type metrics struct {
	Rows                int
	Correct             int
	Confusion           map[string]map[string]int
	ActualCounts        map[string]int
	PredictedCounts     map[string]int
	PredictedReturnSum  map[string]float64
	PredictedReturnRows map[string]int
	DirectionalHits     map[string]int
	DirectionalRows     map[string]int
	RegimeRows          map[string]int
	RegimeCorrect       map[string]int
	SignalSweeps        map[float64]*signalStats
}

type signalStats struct {
	Rows      int
	Longs     int
	Shorts    int
	Hit       int
	ReturnSum float64
}

func main() {
	input := flag.String("input", "reports/nq_2015_2026_ml_features_h5.csv", "ML feature CSV")
	mdOut := flag.String("md-out", "reports/nq_ml_baseline_gnb.md", "markdown report output")
	modelOut := flag.String("model-out", "reports/nq_ml_baseline_gnb_model.json", "model JSON output")
	flag.Parse()

	m, err := train(*input)
	if err != nil {
		log.Fatalf("train: %v", err)
	}
	trainMetrics, testMetrics, err := evaluate(*input, m)
	if err != nil {
		log.Fatalf("evaluate: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(*mdOut), 0o755); err != nil {
		log.Fatalf("create report dir: %v", err)
	}
	if err := os.WriteFile(*mdOut, []byte(buildReport(*input, m, trainMetrics, testMetrics)), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		log.Fatalf("marshal model: %v", err)
	}
	if err := os.WriteFile(*modelOut, raw, 0o644); err != nil {
		log.Fatalf("write model: %v", err)
	}

	fmt.Printf("ML baseline report written to %s\n", *mdOut)
	fmt.Printf("ML baseline model written to %s\n", *modelOut)
	fmt.Printf("Train accuracy %.2f%% | Test accuracy %.2f%%\n", accuracy(trainMetrics)*100, accuracy(testMetrics)*100)
}

func train(path string) (model, error) {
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

	m := model{
		Features: features,
		Classes:  map[string]*classStats{},
	}
	for _, label := range labelOrder {
		m.Classes[label] = &classStats{
			Sum:   make([]float64, len(features)),
			SumSq: make([]float64, len(features)),
		}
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
		label := row[labelIdx]
		stats, ok := m.Classes[label]
		if !ok {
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

func evaluate(path string, m model) (metrics, metrics, error) {
	file, err := os.Open(path)
	if err != nil {
		return metrics{}, metrics{}, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return metrics{}, metrics{}, err
	}
	_, indexes, splitIdx, labelIdx, futureReturnIdx, regimeIdx, err := columnPlan(header)
	if err != nil {
		return metrics{}, metrics{}, err
	}

	trainMetrics := newMetrics()
	testMetrics := newMetrics()
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return metrics{}, metrics{}, err
		}
		actual := row[labelIdx]
		predicted, margin := predict(m, featureValues(row, indexes))
		futureReturn := parseFloat(row[futureReturnIdx])
		regime := row[regimeIdx]
		if row[splitIdx] == "train" {
			trainMetrics.add(actual, predicted, futureReturn, regime, margin)
		} else {
			testMetrics.add(actual, predicted, futureReturn, regime, margin)
		}
	}
	return trainMetrics, testMetrics, nil
}

func predict(m model, values []float64) (string, float64) {
	bestLabel := "0"
	bestScore := math.Inf(-1)
	secondScore := math.Inf(-1)
	for _, label := range labelOrder {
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

func columnPlan(header []string) ([]string, []int, int, int, int, int, error) {
	splitIdx := -1
	labelIdx := -1
	futureReturnIdx := -1
	regimeIdx := -1
	features := []string{}
	indexes := []int{}
	for i, name := range header {
		switch name {
		case "split":
			splitIdx = i
		case "label":
			labelIdx = i
		case "future_log_return":
			futureReturnIdx = i
		case "regime":
			regimeIdx = i
		}
		if !excludedColumns[name] {
			features = append(features, name)
			indexes = append(indexes, i)
		}
	}
	if splitIdx < 0 || labelIdx < 0 || futureReturnIdx < 0 || regimeIdx < 0 {
		return nil, nil, -1, -1, -1, -1, fmt.Errorf("missing required columns")
	}
	return features, indexes, splitIdx, labelIdx, futureReturnIdx, regimeIdx, nil
}

func featureValues(row []string, indexes []int) []float64 {
	values := make([]float64, len(indexes))
	for i, idx := range indexes {
		values[i] = parseFloat(row[idx])
	}
	return values
}

func newMetrics() metrics {
	confusion := map[string]map[string]int{}
	for _, actual := range labelOrder {
		confusion[actual] = map[string]int{}
		for _, predicted := range labelOrder {
			confusion[actual][predicted] = 0
		}
	}
	return metrics{
		Confusion:           confusion,
		ActualCounts:        map[string]int{},
		PredictedCounts:     map[string]int{},
		PredictedReturnSum:  map[string]float64{},
		PredictedReturnRows: map[string]int{},
		DirectionalHits:     map[string]int{},
		DirectionalRows:     map[string]int{},
		RegimeRows:          map[string]int{},
		RegimeCorrect:       map[string]int{},
		SignalSweeps:        newSignalSweeps(),
	}
}

func (m *metrics) add(actual, predicted string, futureReturn float64, regime string, margin float64) {
	m.Rows++
	m.ActualCounts[actual]++
	m.PredictedCounts[predicted]++
	m.PredictedReturnSum[predicted] += futureReturn
	m.PredictedReturnRows[predicted]++
	m.Confusion[actual][predicted]++
	m.RegimeRows[regime]++
	if actual == predicted {
		m.Correct++
		m.RegimeCorrect[regime]++
	}
	if predicted == "1" {
		m.DirectionalRows[predicted]++
		if futureReturn > 0 {
			m.DirectionalHits[predicted]++
		}
	}
	if predicted == "-1" {
		m.DirectionalRows[predicted]++
		if futureReturn < 0 {
			m.DirectionalHits[predicted]++
		}
	}
	if predicted == "0" {
		return
	}
	for threshold, stats := range m.SignalSweeps {
		if margin < threshold {
			continue
		}
		stats.Rows++
		stats.ReturnSum += futureReturn
		if predicted == "1" {
			stats.Longs++
			if futureReturn > 0 {
				stats.Hit++
			}
		}
		if predicted == "-1" {
			stats.Shorts++
			if futureReturn < 0 {
				stats.Hit++
			}
		}
	}
}

func buildReport(input string, m model, trainMetrics, testMetrics metrics) string {
	var b strings.Builder
	b.WriteString("# NQ ML Baseline - Gaussian Naive Bayes\n\n")
	b.WriteString("## Scope\n\n")
	b.WriteString(fmt.Sprintf("- Input: %s\n", filepath.Base(input)))
	b.WriteString(fmt.Sprintf("- Train rows: %d\n", trainMetrics.Rows))
	b.WriteString(fmt.Sprintf("- Test rows: %d\n", testMetrics.Rows))
	b.WriteString("- Model: dependency-free Gaussian Naive Bayes\n")
	b.WriteString("- Purpose: baseline sanity check before XGBoost/LightGBM or deep learning.\n")
	b.WriteString("- Features exclude timestamp, split, regime, future return, label, and raw absolute price columns.\n\n")
	b.WriteString("## Features\n\n")
	b.WriteString(fmt.Sprintf("%s\n\n", strings.Join(m.Features, ", ")))
	b.WriteString(metricsSection("Train", trainMetrics))
	b.WriteString(metricsSection("Test", testMetrics))
	return b.String()
}

func metricsSection(name string, m metrics) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## %s Metrics\n\n", name))
	b.WriteString(fmt.Sprintf("- Accuracy: %.2f%%\n", accuracy(m)*100))
	b.WriteString(fmt.Sprintf("- Balanced accuracy: %.2f%%\n", balancedAccuracy(m)*100))
	b.WriteString(fmt.Sprintf("- Macro F1: %.2f%%\n", macroF1(m)*100))
	b.WriteString(fmt.Sprintf("- Non-neutral prediction share: %.2f%%\n", nonNeutralShare(m)*100))
	b.WriteString(fmt.Sprintf("- Long directional hit rate: %.2f%%\n", directionalHitRate(m, "1")*100))
	b.WriteString(fmt.Sprintf("- Short directional hit rate: %.2f%%\n\n", directionalHitRate(m, "-1")*100))
	b.WriteString("### Confusion Matrix\n\n")
	b.WriteString("| Actual \\ Predicted | -1 | 0 | 1 |\n")
	b.WriteString("|---|---:|---:|---:|\n")
	for _, actual := range labelOrder {
		b.WriteString(fmt.Sprintf("| %s | %d | %d | %d |\n",
			actual,
			m.Confusion[actual]["-1"],
			m.Confusion[actual]["0"],
			m.Confusion[actual]["1"],
		))
	}
	b.WriteString("\n### Prediction Return Profile\n\n")
	b.WriteString("| Prediction | Rows | Share | Avg Future Log Return |\n")
	b.WriteString("|---|---:|---:|---:|\n")
	for _, predicted := range labelOrder {
		rows := m.PredictedReturnRows[predicted]
		b.WriteString(fmt.Sprintf("| %s | %d | %.2f%% | %.8f |\n",
			predicted,
			rows,
			safeDiv(float64(rows), float64(m.Rows))*100,
			safeDiv(m.PredictedReturnSum[predicted], float64(rows)),
		))
	}
	b.WriteString("\n### Regime Accuracy\n\n")
	b.WriteString("| Regime | Rows | Accuracy |\n")
	b.WriteString("|---|---:|---:|\n")
	regimes := make([]string, 0, len(m.RegimeRows))
	for regime := range m.RegimeRows {
		regimes = append(regimes, regime)
	}
	sort.Strings(regimes)
	for _, regime := range regimes {
		b.WriteString(fmt.Sprintf("| %s | %d | %.2f%% |\n",
			regime,
			m.RegimeRows[regime],
			safeDiv(float64(m.RegimeCorrect[regime]), float64(m.RegimeRows[regime]))*100,
		))
	}
	b.WriteString("\n")
	b.WriteString("### Non-Neutral Confidence Sweep\n\n")
	b.WriteString("| Min Margin | Signal Rows | Coverage | Longs | Shorts | Directional Hit Rate | Avg Future Log Return |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---:|---:|\n")
	thresholds := make([]float64, 0, len(m.SignalSweeps))
	for threshold := range m.SignalSweeps {
		thresholds = append(thresholds, threshold)
	}
	sort.Float64s(thresholds)
	for _, threshold := range thresholds {
		stats := m.SignalSweeps[threshold]
		b.WriteString(fmt.Sprintf("| %.2f | %d | %.2f%% | %d | %d | %.2f%% | %.8f |\n",
			threshold,
			stats.Rows,
			safeDiv(float64(stats.Rows), float64(m.Rows))*100,
			stats.Longs,
			stats.Shorts,
			safeDiv(float64(stats.Hit), float64(stats.Rows))*100,
			safeDiv(stats.ReturnSum, float64(stats.Rows)),
		))
	}
	b.WriteString("\n")
	return b.String()
}

func newSignalSweeps() map[float64]*signalStats {
	thresholds := []float64{0, 0.5, 1, 2, 3, 5, 8, 13, 21, 34}
	out := map[float64]*signalStats{}
	for _, threshold := range thresholds {
		out[threshold] = &signalStats{}
	}
	return out
}

func accuracy(m metrics) float64 {
	return safeDiv(float64(m.Correct), float64(m.Rows))
}

func balancedAccuracy(m metrics) float64 {
	total := 0.0
	classes := 0
	for _, label := range labelOrder {
		rows := m.ActualCounts[label]
		if rows == 0 {
			continue
		}
		total += safeDiv(float64(m.Confusion[label][label]), float64(rows))
		classes++
	}
	return safeDiv(total, float64(classes))
}

func macroF1(m metrics) float64 {
	total := 0.0
	classes := 0
	for _, label := range labelOrder {
		tp := float64(m.Confusion[label][label])
		fp := 0.0
		fn := 0.0
		for _, other := range labelOrder {
			if other == label {
				continue
			}
			fp += float64(m.Confusion[other][label])
			fn += float64(m.Confusion[label][other])
		}
		precision := safeDiv(tp, tp+fp)
		recall := safeDiv(tp, tp+fn)
		f1 := safeDiv(2*precision*recall, precision+recall)
		total += f1
		classes++
	}
	return safeDiv(total, float64(classes))
}

func nonNeutralShare(m metrics) float64 {
	return safeDiv(float64(m.PredictedCounts["-1"]+m.PredictedCounts["1"]), float64(m.Rows))
}

func directionalHitRate(m metrics, label string) float64 {
	return safeDiv(float64(m.DirectionalHits[label]), float64(m.DirectionalRows[label]))
}

func parseFloat(value string) float64 {
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}
