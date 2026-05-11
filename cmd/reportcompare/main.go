package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sovereign-engine/internal/strategy"
)

type Candidate struct {
	Source       string
	ParamsJSON   string
	Params       strategy.Params
	Trades       int
	WinRate      float64
	NetProfit    float64
	ProfitFactor float64
	MaxDrawdown  float64
	Sharpe       float64
	RankNet      int
	RankPF       int
	RankDD       int
	RankSharpe   int
	RankSum      int
}

type Finalist struct {
	Name       string          `json:"name"`
	Source     string          `json:"source"`
	PresetPath string          `json:"preset_path"`
	NetProfit  float64         `json:"net_profit"`
	Trades     int             `json:"trades"`
	WinRate    float64         `json:"win_rate"`
	PF         float64         `json:"profit_factor"`
	MaxDD      float64         `json:"max_drawdown"`
	Sharpe     float64         `json:"sharpe"`
	RankSum    int             `json:"rank_sum"`
	Params     strategy.Params `json:"params"`
}

func main() {
	pattern := flag.String("pattern", "reports/optimization*.csv", "glob of optimization csv files")
	out := flag.String("out", "reports/finalists_summary.md", "markdown summary output")
	presetDir := flag.String("preset-dir", "reports/finalists", "directory for finalist preset json files")
	indexOut := flag.String("index-out", "reports/finalists_index.json", "structured finalists index output")
	flag.Parse()

	files, err := filepath.Glob(*pattern)
	if err != nil {
		fail(err)
	}
	sort.Strings(files)

	var candidates []Candidate
	for _, file := range files {
		loaded, err := loadCandidates(file)
		if err != nil {
			fail(fmt.Errorf("%s: %w", file, err))
		}
		candidates = append(candidates, loaded...)
	}
	if len(candidates) == 0 {
		fail(fmt.Errorf("no optimization candidates found"))
	}

	candidates = dedupeCandidates(candidates)
	assignRanks(candidates)

	maxProfit := bestBy(candidates, func(a, b Candidate) bool { return a.NetProfit > b.NetProfit })
	balanced := bestBy(candidates, func(a, b Candidate) bool {
		if a.RankSum == b.RankSum {
			return a.NetProfit > b.NetProfit
		}
		return a.RankSum < b.RankSum
	})
	lowDD := lowDrawdownFinalist(candidates, maxProfit.NetProfit*0.85)

	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fail(err)
	}
	if err := os.MkdirAll(*presetDir, 0o755); err != nil {
		fail(err)
	}

	if err := writeSummary(*out, candidates, maxProfit, balanced, lowDD); err != nil {
		fail(err)
	}
	maxProfitPath := filepath.Join(*presetDir, "finalist_max_profit.json")
	balancedPath := filepath.Join(*presetDir, "finalist_balanced.json")
	lowDDPath := filepath.Join(*presetDir, "finalist_low_drawdown.json")
	if err := writePreset(maxProfitPath, maxProfit.Params); err != nil {
		fail(err)
	}
	if err := writePreset(balancedPath, balanced.Params); err != nil {
		fail(err)
	}
	if err := writePreset(lowDDPath, lowDD.Params); err != nil {
		fail(err)
	}
	if err := writeIndex(*indexOut, []Finalist{
		finalistFromCandidate("Max Profit", maxProfit, maxProfitPath),
		finalistFromCandidate("Balanced", balanced, balancedPath),
		finalistFromCandidate("Low Drawdown", lowDD, lowDDPath),
	}); err != nil {
		fail(err)
	}

	fmt.Printf("Compared %d unique candidates across %d files\n", len(candidates), len(files))
	fmt.Printf("Summary written to %s\n", *out)
	fmt.Printf("Finalist presets written to %s\n", *presetDir)
	fmt.Printf("Finalist index written to %s\n", *indexOut)
}

func loadCandidates(path string) ([]Candidate, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, nil
	}

	index := make(map[string]int)
	for i, col := range rows[0] {
		index[col] = i
	}
	required := []string{"trades", "win_rate", "net_profit", "profit_factor", "max_drawdown", "sharpe", "params_json"}
	for _, key := range required {
		if _, ok := index[key]; !ok {
			return nil, fmt.Errorf("missing required column %q", key)
		}
	}

	out := make([]Candidate, 0, len(rows)-1)
	for _, row := range rows[1:] {
		paramsJSON := row[index["params_json"]]
		var params strategy.Params
		if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
			return nil, err
		}
		c := Candidate{
			Source:       filepath.Base(path),
			ParamsJSON:   paramsJSON,
			Params:       params,
			Trades:       mustInt(row[index["trades"]]),
			WinRate:      mustFloat(row[index["win_rate"]]),
			NetProfit:    mustFloat(row[index["net_profit"]]),
			ProfitFactor: mustFloat(row[index["profit_factor"]]),
			MaxDrawdown:  mustFloat(row[index["max_drawdown"]]),
			Sharpe:       mustFloat(row[index["sharpe"]]),
		}
		out = append(out, c)
	}
	return out, nil
}

func dedupeCandidates(in []Candidate) []Candidate {
	seen := map[string]Candidate{}
	for _, c := range in {
		prev, ok := seen[c.ParamsJSON]
		if !ok || c.NetProfit > prev.NetProfit {
			seen[c.ParamsJSON] = c
		}
	}
	out := make([]Candidate, 0, len(seen))
	for _, c := range seen {
		out = append(out, c)
	}
	return out
}

func assignRanks(candidates []Candidate) {
	byNet := append([]Candidate(nil), candidates...)
	sort.Slice(byNet, func(i, j int) bool { return byNet[i].NetProfit > byNet[j].NetProfit })
	byPF := append([]Candidate(nil), candidates...)
	sort.Slice(byPF, func(i, j int) bool { return byPF[i].ProfitFactor > byPF[j].ProfitFactor })
	byDD := append([]Candidate(nil), candidates...)
	sort.Slice(byDD, func(i, j int) bool { return byDD[i].MaxDrawdown < byDD[j].MaxDrawdown })
	bySharpe := append([]Candidate(nil), candidates...)
	sort.Slice(bySharpe, func(i, j int) bool { return bySharpe[i].Sharpe > bySharpe[j].Sharpe })

	rNet := map[string]int{}
	rPF := map[string]int{}
	rDD := map[string]int{}
	rSharpe := map[string]int{}
	for i, c := range byNet {
		rNet[c.ParamsJSON] = i + 1
	}
	for i, c := range byPF {
		rPF[c.ParamsJSON] = i + 1
	}
	for i, c := range byDD {
		rDD[c.ParamsJSON] = i + 1
	}
	for i, c := range bySharpe {
		rSharpe[c.ParamsJSON] = i + 1
	}

	for i := range candidates {
		candidates[i].RankNet = rNet[candidates[i].ParamsJSON]
		candidates[i].RankPF = rPF[candidates[i].ParamsJSON]
		candidates[i].RankDD = rDD[candidates[i].ParamsJSON]
		candidates[i].RankSharpe = rSharpe[candidates[i].ParamsJSON]
		candidates[i].RankSum = candidates[i].RankNet + candidates[i].RankPF + candidates[i].RankDD + candidates[i].RankSharpe
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].RankSum == candidates[j].RankSum {
			return candidates[i].NetProfit > candidates[j].NetProfit
		}
		return candidates[i].RankSum < candidates[j].RankSum
	})
}

func lowDrawdownFinalist(candidates []Candidate, minNet float64) Candidate {
	filtered := make([]Candidate, 0)
	for _, c := range candidates {
		if c.NetProfit >= minNet {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) == 0 {
		return candidates[0]
	}
	return bestBy(filtered, func(a, b Candidate) bool {
		if a.MaxDrawdown == b.MaxDrawdown {
			return a.NetProfit > b.NetProfit
		}
		return a.MaxDrawdown < b.MaxDrawdown
	})
}

func bestBy(candidates []Candidate, less func(a, b Candidate) bool) Candidate {
	best := candidates[0]
	for _, c := range candidates[1:] {
		if less(c, best) {
			best = c
		}
	}
	return best
}

func writeSummary(path string, candidates []Candidate, maxProfit, balanced, lowDD Candidate) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	top := 10
	if len(candidates) < top {
		top = len(candidates)
	}

	_, err = fmt.Fprintf(f, "# Finalists Summary\n\n")
	if err != nil {
		return err
	}
	for _, finalist := range []struct {
		Name string
		C    Candidate
	}{
		{"Max Profit", maxProfit},
		{"Balanced", balanced},
		{"Low Drawdown", lowDD},
	} {
		if err := writeCandidateSection(f, finalist.Name, finalist.C); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintf(f, "## Top 10 Across All Runs\n\n"); err != nil {
		return err
	}
	for i := 0; i < top; i++ {
		if err := writeRankedLine(f, i+1, candidates[i]); err != nil {
			return err
		}
	}
	return nil
}

func writeCandidateSection(f *os.File, title string, c Candidate) error {
	if _, err := fmt.Fprintf(f, "## %s\n\n", title); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(
		f,
		"- Source: `%s`\n- Net profit: `$%.2f`\n- Trades: `%d`\n- Win rate: `%.2f%%`\n- Profit factor: `%.2f`\n- Max drawdown: `$%.2f`\n- Sharpe: `%.2f`\n- Rank sum: `%d`\n\n```json\n",
		c.Source, c.NetProfit, c.Trades, c.WinRate*100, c.ProfitFactor, c.MaxDrawdown, c.Sharpe, c.RankSum,
	); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c.Params, "", "  ")
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "\n```\n\n")
	return err
}

func writeRankedLine(f *os.File, rank int, c Candidate) error {
	_, err := fmt.Fprintf(
		f,
		"%d. `%s` net `$%.2f` | pf `%.2f` | dd `$%.2f` | sharpe `%.2f` | trades `%d` | rank-sum `%d`\n",
		rank, c.Source, c.NetProfit, c.ProfitFactor, c.MaxDrawdown, c.Sharpe, c.Trades, c.RankSum,
	)
	return err
}

func writePreset(path string, params strategy.Params) error {
	raw, err := json.MarshalIndent(params, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func writeIndex(path string, finalists []Finalist) error {
	raw, err := json.MarshalIndent(finalists, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func finalistFromCandidate(name string, c Candidate, presetPath string) Finalist {
	return Finalist{
		Name:       name,
		Source:     c.Source,
		PresetPath: presetPath,
		NetProfit:  sanitizeFloat(c.NetProfit),
		Trades:     c.Trades,
		WinRate:    sanitizeFloat(c.WinRate),
		PF:         sanitizeFloat(c.ProfitFactor),
		MaxDD:      sanitizeFloat(c.MaxDrawdown),
		Sharpe:     sanitizeFloat(c.Sharpe),
		RankSum:    c.RankSum,
		Params:     c.Params,
	}
}

func sanitizeFloat(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 999999
	}
	if math.IsInf(v, -1) {
		return -999999
	}
	return v
}

func mustFloat(v string) float64 {
	var out float64
	fmt.Sscanf(strings.TrimSpace(v), "%f", &out)
	return out
}

func mustInt(v string) int {
	var out int
	fmt.Sscanf(strings.TrimSpace(v), "%d", &out)
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
