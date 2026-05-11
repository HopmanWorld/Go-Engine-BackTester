package strategy

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
)

func BuildRandomParamSpace(base Params, samples int, seed int64, profile string) []Params {
	if samples <= 0 {
		samples = 1
	}
	rng := rand.New(rand.NewSource(seed))
	out := make([]Params, 0, samples)
	seen := make(map[string]struct{}, samples)

	for len(out) < samples {
		p := randomizeParams(base, rng, profile)
		key := paramsKey(p)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}

	return out
}

func BuildRefinedParamSpace(center Params, samples int, seed int64) []Params {
	if samples <= 0 {
		samples = 1
	}
	rng := rand.New(rand.NewSource(seed))
	out := make([]Params, 0, samples)
	seen := make(map[string]struct{}, samples)

	for len(out) < samples {
		p := mutateAround(center, rng)
		key := paramsKey(p)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

func LoadBestParamsFromReport(path string) (Params, error) {
	f, err := os.Open(path)
	if err != nil {
		return Params{}, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		return Params{}, err
	}
	if len(rows) < 2 {
		return Params{}, fmt.Errorf("report has no result rows")
	}
	header := rows[0]
	paramsIdx := -1
	for i, col := range header {
		if col == "params_json" {
			paramsIdx = i
			break
		}
	}
	if paramsIdx == -1 {
		return Params{}, fmt.Errorf("report missing params_json column")
	}

	var p Params
	if err := json.Unmarshal([]byte(rows[1][paramsIdx]), &p); err != nil {
		return Params{}, err
	}
	return p, nil
}

func randomizeParams(base Params, rng *rand.Rand, profile string) Params {
	p := base.Clone()

	switch profile {
	case "broad":
		p.StopMode = chooseMode(rng)
		p.TargetMode = chooseMode(rng)
		p.BBPeriod = chooseInt(rng, []int{10, 14, 20, 24, 30, 40})
		p.BBDeviation = chooseFloat(rng, []float64{1.8, 2.1, 2.5, 2.8, 2.95, 3.1, 3.4})
		p.BBWidthMin = chooseFloat(rng, []float64{0, 20, 40, 60, 80, 100})
		p.BBWidthMax = chooseFloat(rng, []float64{400, 800, 1200, 2000, 9999})
		p.BBFilterWidthMAPeriod = chooseInt(rng, []int{10, 14, 20, 30, 40})
		p.DMIPeriod = chooseInt(rng, []int{2, 3, 5, 8, 10, 14})
		p.UseZeroLagMacd = chooseBoolBiased(rng, 0.35)
		p.UseZeroLagAdx = chooseBoolBiased(rng, 0.35)
		p.EnableType1 = chooseBoolBiased(rng, 0.8)
		p.EnableType2 = chooseBoolBiased(rng, 0.8)
		p.EnableType3 = chooseBoolBiased(rng, 0.8)
		p.EnableType4 = chooseBoolBiased(rng, 0.25)
		if !p.EnableType1 && !p.EnableType2 && !p.EnableType3 && !p.EnableType4 {
			p.EnableType2 = true
		}
		p.Type3BypassFilters = p.EnableType3 && chooseBoolBiased(rng, 0.2)
		p.UseBBFilterType1 = p.EnableType1 && chooseBoolBiased(rng, 0.35)
		p.UseBBFilterType2 = p.EnableType2 && chooseBoolBiased(rng, 0.35)
		p.UseBBFilterType3 = p.EnableType3 && chooseBoolBiased(rng, 0.35)
		p.UseBBFilterType4 = p.EnableType4 && chooseBoolBiased(rng, 0.35)
		p.FixedTP = chooseInt(rng, []int{150, 250, 400, 600, 800, 1000})
		p.FixedTrailingStop = chooseInt(rng, []int{20, 30, 40, 50, 60, 80, 100})
		p.ReEntryBars = chooseInt(rng, []int{0, 1, 2, 3, 5})
		p.ReEntryMinutes = chooseInt(rng, []int{0, 1, 2, 5, 10})
		p.SlippageTicks = chooseFloat(rng, []float64{0, 0.5, 1, 2})
		randomizeType4(&p, rng)
		randomizeADXDDIF(&p, rng)
		randomizeEntryMACDs(&p, rng, true)
		randomizeConfirmExits(&p, rng, true)
		randomizeSessions(&p, rng)
	default:
		p.FixedTP = chooseInt(rng, []int{400, 600, 800})
		p.FixedTrailingStop = chooseInt(rng, []int{40, 50, 60})
		p.BBDeviation = chooseFloat(rng, []float64{2.5, 2.8, 2.95, 3.1})
		p.BBPeriod = chooseInt(rng, []int{14, 20, 24})
		p.DMIPeriod = chooseInt(rng, []int{2, 3, 5})
		p.UseZeroLagMacd = chooseBoolBiased(rng, 0.15)
		p.UseZeroLagAdx = chooseBoolBiased(rng, 0.15)
		p.BBFilterWidthMAPeriod = chooseInt(rng, []int{14, 20, 30})
		randomizeADXDDIF(&p, rng)
	}

	normalizeParams(&p)
	return p
}

func mutateAround(center Params, rng *rand.Rand) Params {
	p := center.Clone()

	p.BBPeriod = clampInt(jitterInt(rng, p.BBPeriod, []int{-10, -6, -3, 0, 3, 6, 10}), 5, 100)
	p.BBDeviation = clampFloat(jitterFloat(rng, p.BBDeviation, []float64{-0.4, -0.2, -0.1, 0, 0.1, 0.2, 0.4}), 0.5, 6)
	p.BBWidthMin = clampFloat(jitterFloat(rng, p.BBWidthMin, []float64{-40, -20, -10, 0, 10, 20, 40}), 0, 2000)
	p.BBWidthMax = clampFloat(jitterFloat(rng, p.BBWidthMax, []float64{-400, -200, 0, 200, 400}), p.BBWidthMin, 9999)
	p.BBFilterWidthMAPeriod = clampInt(jitterInt(rng, p.BBFilterWidthMAPeriod, []int{-10, -5, -2, 0, 2, 5, 10}), 2, 100)
	p.DMIPeriod = clampInt(jitterInt(rng, p.DMIPeriod, []int{-3, -1, 0, 1, 3}), 1, 50)
	if chooseBoolBiased(rng, 0.15) {
		p.UseZeroLagMacd = !p.UseZeroLagMacd
	}
	if chooseBoolBiased(rng, 0.15) {
		p.UseZeroLagAdx = !p.UseZeroLagAdx
	}
	p.FixedTP = clampInt(jitterInt(rng, p.FixedTP, []int{-300, -200, -100, 0, 100, 200, 300}), 1, 3000)
	p.FixedTrailingStop = clampInt(jitterInt(rng, p.FixedTrailingStop, []int{-20, -10, -5, 0, 5, 10, 20}), 1, 500)
	p.ReEntryBars = clampInt(jitterInt(rng, p.ReEntryBars, []int{-2, -1, 0, 1, 2}), 0, 20)
	p.ReEntryMinutes = clampInt(jitterInt(rng, p.ReEntryMinutes, []int{-2, -1, 0, 1, 2}), 0, 60)
	p.SlippageTicks = clampFloat(jitterFloat(rng, p.SlippageTicks, []float64{-1, -0.5, 0, 0.5, 1}), 0, 5)

	if chooseBoolBiased(rng, 0.15) {
		p.StopMode = chooseMode(rng)
	}
	if chooseBoolBiased(rng, 0.15) {
		p.TargetMode = chooseMode(rng)
	}
	if chooseBoolBiased(rng, 0.2) {
		p.EnableType1 = !p.EnableType1
	}
	if chooseBoolBiased(rng, 0.2) {
		p.EnableType2 = !p.EnableType2
	}
	if chooseBoolBiased(rng, 0.2) {
		p.EnableType3 = !p.EnableType3
	}
	if chooseBoolBiased(rng, 0.15) {
		p.EnableType4 = !p.EnableType4
	}
	if !p.EnableType1 && !p.EnableType2 && !p.EnableType3 && !p.EnableType4 {
		p.EnableType2 = true
	}
	if chooseBoolBiased(rng, 0.15) {
		p.Type3BypassFilters = !p.Type3BypassFilters
	}
	if chooseBoolBiased(rng, 0.2) {
		p.UseBBFilterType1 = !p.UseBBFilterType1
	}
	if chooseBoolBiased(rng, 0.2) {
		p.UseBBFilterType2 = !p.UseBBFilterType2
	}
	if chooseBoolBiased(rng, 0.2) {
		p.UseBBFilterType3 = !p.UseBBFilterType3
	}
	if chooseBoolBiased(rng, 0.2) {
		p.UseBBFilterType4 = !p.UseBBFilterType4
	}

	for i := range p.EntryMACDs {
		if chooseBoolBiased(rng, 0.1) {
			p.EntryMACDs[i].Enabled = !p.EntryMACDs[i].Enabled
		}
		if chooseBoolBiased(rng, 0.2) {
			p.EntryMACDs[i].Fast = clampInt(jitterInt(rng, p.EntryMACDs[i].Fast, []int{-3, -1, 0, 1, 3}), 1, 50)
			p.EntryMACDs[i].Slow = clampInt(jitterInt(rng, p.EntryMACDs[i].Slow, []int{-10, -5, -2, 0, 2, 5, 10}), p.EntryMACDs[i].Fast+1, 200)
			p.EntryMACDs[i].Signal = clampInt(jitterInt(rng, p.EntryMACDs[i].Signal, []int{-3, -1, 0, 1, 3}), 1, 50)
		}
	}
	if !anyEntryEnabled(&p) {
		p.EntryMACDs[rng.Intn(len(p.EntryMACDs))].Enabled = true
	}

	for i := range p.ConfirmEntryMACDs {
		if chooseBoolBiased(rng, 0.08) {
			p.ConfirmEntryMACDs[i] = !p.ConfirmEntryMACDs[i]
		}
	}
	for i := range p.ConfirmExitExtraMACDs {
		if chooseBoolBiased(rng, 0.05) {
			p.ConfirmExitExtraMACDs[i].Enabled = !p.ConfirmExitExtraMACDs[i].Enabled
		}
	}

	if chooseBoolBiased(rng, 0.2) {
		p.Type4MAType = chooseMAType(rng)
	}
	if chooseBoolBiased(rng, 0.2) {
		p.Type4ExitModeChoice = chooseExitMode(rng)
	}
	p.Type4FastPeriod = clampInt(jitterInt(rng, p.Type4FastPeriod, []int{-5, -2, 0, 2, 5}), 1, 100)
	p.Type4SlowPeriod = clampInt(jitterInt(rng, p.Type4SlowPeriod, []int{-10, -5, 0, 5, 10}), p.Type4FastPeriod+1, 200)
	p.Type4ExitPeriod = clampInt(jitterInt(rng, p.Type4ExitPeriod, []int{-3, -1, 0, 1, 3}), 1, 100)
	if chooseBoolBiased(rng, 0.15) {
		p.UseType4AdxDdif = !p.UseType4AdxDdif
	}

	mutateADXDDIF(&p, rng)
	mutateSessions(&p, rng)
	normalizeParams(&p)
	return p
}

func randomizeType4(p *Params, rng *rand.Rand) {
	p.UseType4AdxDdif = p.EnableType4 && chooseBoolBiased(rng, 0.4)
	p.Type4MAType = chooseMAType(rng)
	p.Type4FastPeriod = chooseInt(rng, []int{5, 8, 9, 12, 15, 20})
	p.Type4SlowPeriod = chooseInt(rng, []int{18, 20, 25, 30, 40, 50})
	p.Type4ExitPeriod = chooseInt(rng, []int{1, 2, 3, 5, 8})
	p.Type4ExitModeChoice = chooseExitMode(rng)
}

func randomizeADXDDIF(p *Params, rng *rand.Rand) {
	p.AdxMinType1, p.AdxMaxType1 = randomRangeInt(rng, []int{10, 20, 30, 40, 50, 60, 68, 75}, []int{55, 65, 75, 85, 95, 99})
	p.AdxMinType2, p.AdxMaxType2 = randomRangeInt(rng, []int{10, 20, 30, 40, 50, 60, 68, 75}, []int{55, 65, 75, 85, 95, 99})
	p.AdxMinType3, p.AdxMaxType3 = randomRangeInt(rng, []int{10, 20, 30, 40, 50, 60, 68, 75}, []int{55, 65, 75, 85, 95, 99})
	p.AdxMinType4, p.AdxMaxType4 = randomRangeInt(rng, []int{10, 20, 30, 40, 50, 55, 60}, []int{60, 75, 85, 95, 99})
	p.DdifMinType1, p.DdifMaxType1 = randomRangeFloat(rng, []float64{5, 10, 20, 25, 32, 40}, []float64{30, 40, 54, 70, 100, 999})
	p.DdifMinType2, p.DdifMaxType2 = randomRangeFloat(rng, []float64{5, 10, 20, 25, 32, 40}, []float64{30, 40, 54, 70, 100, 999})
	p.DdifMinType3, p.DdifMaxType3 = randomRangeFloat(rng, []float64{5, 10, 20, 25, 32, 40}, []float64{30, 40, 54, 70, 100, 999})
	p.DdifMinType4, p.DdifMaxType4 = randomRangeFloat(rng, []float64{5, 10, 20, 25, 32}, []float64{30, 40, 70, 100, 999})
}

func randomizeEntryMACDs(p *Params, rng *rand.Rand, broad bool) {
	enabledCount := 0
	for i := range p.EntryMACDs {
		cfg := &p.EntryMACDs[i]
		cfg.Enabled = chooseBoolBiased(rng, 0.45)
		if broad {
			cfg.Fast = chooseInt(rng, []int{1, 2, 3, 4, 5, 8, 12, 16})
			cfg.Slow = chooseInt(rng, []int{3, 4, 5, 7, 9, 12, 17, 22, 26, 34, 45, 70, 100})
			cfg.Signal = chooseInt(rng, []int{2, 3, 4, 5, 8, 9})
		}
		if cfg.Slow <= cfg.Fast {
			cfg.Slow = cfg.Fast + 1
		}
		if cfg.Enabled {
			enabledCount++
		}
	}
	if enabledCount == 0 {
		p.EntryMACDs[rng.Intn(len(p.EntryMACDs))].Enabled = true
	}
}

func randomizeConfirmExits(p *Params, rng *rand.Rand, broad bool) {
	for i := range p.ConfirmEntryMACDs {
		p.ConfirmEntryMACDs[i] = chooseBoolBiased(rng, 0.2)
	}
	for i := range p.ConfirmExitExtraMACDs {
		p.ConfirmExitExtraMACDs[i].Enabled = chooseBoolBiased(rng, 0.08)
	}
	if broad && !anyConfirmEnabled(p) {
		p.ConfirmEntryMACDs[3] = true
	}
}

func randomizeSessions(p *Params, rng *rand.Rand) {
	for i := range p.Sessions {
		p.Sessions[i].Enabled = chooseBoolBiased(rng, 0.8)
	}
	if !anySessionEnabled(p) {
		p.Sessions[rng.Intn(len(p.Sessions))].Enabled = true
	}
}

func mutateSessions(p *Params, rng *rand.Rand) {
	for i := range p.Sessions {
		if chooseBoolBiased(rng, 0.08) {
			p.Sessions[i].Enabled = !p.Sessions[i].Enabled
		}
	}
	if !anySessionEnabled(p) {
		p.Sessions[rng.Intn(len(p.Sessions))].Enabled = true
	}
}

func anyConfirmEnabled(p *Params) bool {
	for _, v := range p.ConfirmEntryMACDs {
		if v {
			return true
		}
	}
	for _, cfg := range p.ConfirmExitExtraMACDs {
		if cfg.Enabled {
			return true
		}
	}
	return false
}

func anyEntryEnabled(p *Params) bool {
	for _, cfg := range p.EntryMACDs {
		if cfg.Enabled {
			return true
		}
	}
	return false
}

func anySessionEnabled(p *Params) bool {
	for _, session := range p.Sessions {
		if session.Enabled {
			return true
		}
	}
	return false
}

func mutateADXDDIF(p *Params, rng *rand.Rand) {
	p.AdxMinType1 = clampFloat(jitterFloat(rng, p.AdxMinType1, []float64{-15, -10, -5, 0, 5, 10, 15}), 1, 99)
	p.AdxMaxType1 = clampFloat(jitterFloat(rng, p.AdxMaxType1, []float64{-15, -10, -5, 0, 5, 10, 15}), p.AdxMinType1, 99)
	p.AdxMinType2 = clampFloat(jitterFloat(rng, p.AdxMinType2, []float64{-15, -10, -5, 0, 5, 10, 15}), 1, 99)
	p.AdxMaxType2 = clampFloat(jitterFloat(rng, p.AdxMaxType2, []float64{-15, -10, -5, 0, 5, 10, 15}), p.AdxMinType2, 99)
	p.AdxMinType3 = clampFloat(jitterFloat(rng, p.AdxMinType3, []float64{-15, -10, -5, 0, 5, 10, 15}), 1, 99)
	p.AdxMaxType3 = clampFloat(jitterFloat(rng, p.AdxMaxType3, []float64{-15, -10, -5, 0, 5, 10, 15}), p.AdxMinType3, 99)
	p.AdxMinType4 = clampFloat(jitterFloat(rng, p.AdxMinType4, []float64{-15, -10, -5, 0, 5, 10, 15}), 1, 99)
	p.AdxMaxType4 = clampFloat(jitterFloat(rng, p.AdxMaxType4, []float64{-15, -10, -5, 0, 5, 10, 15}), p.AdxMinType4, 99)

	p.DdifMinType1 = clampFloat(jitterFloat(rng, p.DdifMinType1, []float64{-20, -10, -5, 0, 5, 10, 20}), 0, 999)
	p.DdifMaxType1 = clampFloat(jitterFloat(rng, p.DdifMaxType1, []float64{-30, -20, -10, 0, 10, 20, 30}), p.DdifMinType1, 999)
	p.DdifMinType2 = clampFloat(jitterFloat(rng, p.DdifMinType2, []float64{-20, -10, -5, 0, 5, 10, 20}), 0, 999)
	p.DdifMaxType2 = clampFloat(jitterFloat(rng, p.DdifMaxType2, []float64{-30, -20, -10, 0, 10, 20, 30}), p.DdifMinType2, 999)
	p.DdifMinType3 = clampFloat(jitterFloat(rng, p.DdifMinType3, []float64{-20, -10, -5, 0, 5, 10, 20}), 0, 999)
	p.DdifMaxType3 = clampFloat(jitterFloat(rng, p.DdifMaxType3, []float64{-30, -20, -10, 0, 10, 20, 30}), p.DdifMinType3, 999)
	p.DdifMinType4 = clampFloat(jitterFloat(rng, p.DdifMinType4, []float64{-20, -10, -5, 0, 5, 10, 20}), 0, 999)
	p.DdifMaxType4 = clampFloat(jitterFloat(rng, p.DdifMaxType4, []float64{-30, -20, -10, 0, 10, 20, 30}), p.DdifMinType4, 999)
}

func normalizeParams(p *Params) {
	if p.Type4SlowPeriod <= p.Type4FastPeriod {
		p.Type4SlowPeriod = p.Type4FastPeriod + 1
	}
	if p.Type4ExitPeriod < 1 {
		p.Type4ExitPeriod = 1
	}
	if p.BBWidthMax < p.BBWidthMin {
		p.BBWidthMax = p.BBWidthMin
	}
	normalizeADXRange(&p.AdxMinType1, &p.AdxMaxType1)
	normalizeADXRange(&p.AdxMinType2, &p.AdxMaxType2)
	normalizeADXRange(&p.AdxMinType3, &p.AdxMaxType3)
	normalizeADXRange(&p.AdxMinType4, &p.AdxMaxType4)
	normalizeFloatRange(&p.DdifMinType1, &p.DdifMaxType1)
	normalizeFloatRange(&p.DdifMinType2, &p.DdifMaxType2)
	normalizeFloatRange(&p.DdifMinType3, &p.DdifMaxType3)
	normalizeFloatRange(&p.DdifMinType4, &p.DdifMaxType4)
}

func normalizeADXRange(min, max *float64) {
	if *max < *min {
		*max = *min
	}
}

func normalizeFloatRange(min, max *float64) {
	if *max < *min {
		*max = *min
	}
}

func chooseInt(rng *rand.Rand, values []int) int {
	return values[rng.Intn(len(values))]
}

func chooseFloat(rng *rand.Rand, values []float64) float64 {
	return values[rng.Intn(len(values))]
}

func chooseBoolBiased(rng *rand.Rand, prob float64) bool {
	return rng.Float64() < prob
}

func chooseMode(rng *rand.Rand) StopTargetMode {
	if chooseBoolBiased(rng, 0.75) {
		return StopTargetTicks
	}
	return StopTargetBollingerBand
}

func chooseMAType(rng *rand.Rand) MATypeChoice {
	return []MATypeChoice{MATypeEMA, MATypeSMA, MATypeWMA}[rng.Intn(3)]
}

func chooseExitMode(rng *rand.Rand) Type4ExitMode {
	return []Type4ExitMode{Type4ExitMovingAverage, Type4ExitMacdConfirmation}[rng.Intn(2)]
}

func randomRangeInt(rng *rand.Rand, mins, maxs []int) (float64, float64) {
	min := chooseInt(rng, mins)
	max := chooseInt(rng, maxs)
	if max < min {
		max = min
	}
	return float64(min), float64(max)
}

func randomRangeFloat(rng *rand.Rand, mins, maxs []float64) (float64, float64) {
	min := chooseFloat(rng, mins)
	max := chooseFloat(rng, maxs)
	if max < min {
		max = min
	}
	return min, max
}

func paramsKey(p Params) string {
	buf := make([]byte, 0, 256)
	appendInt := func(v int) {
		buf = append(buf, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
	appendFloat := func(v float64) {
		appendInt(int(v * 100))
	}
	appendBool := func(v bool) {
		if v {
			buf = append(buf, 1)
		} else {
			buf = append(buf, 0)
		}
	}

	appendInt(p.BBPeriod)
	appendFloat(p.BBDeviation)
	appendFloat(p.BBWidthMin)
	appendFloat(p.BBWidthMax)
	appendInt(p.BBFilterWidthMAPeriod)
	appendInt(p.DMIPeriod)
	appendBool(p.UseZeroLagMacd)
	appendBool(p.UseZeroLagAdx)
	appendBool(p.EnableType1)
	appendBool(p.EnableType2)
	appendBool(p.EnableType3)
	appendBool(p.EnableType4)
	appendBool(p.Type3BypassFilters)
	appendInt(p.FixedTP)
	appendInt(p.FixedTrailingStop)
	appendInt(p.ReEntryBars)
	appendInt(p.ReEntryMinutes)
	appendFloat(p.SlippageTicks)
	appendInt(p.VolatilityFilterWindow)
	appendInt(int(p.MinRollingAbsLogReturn * 100000000))
	for _, cfg := range p.EntryMACDs {
		appendBool(cfg.Enabled)
		appendInt(cfg.Fast)
		appendInt(cfg.Slow)
		appendInt(cfg.Signal)
	}
	for _, v := range p.ConfirmEntryMACDs {
		appendBool(v)
	}
	for _, cfg := range p.ConfirmExitExtraMACDs {
		appendBool(cfg.Enabled)
	}
	for _, session := range p.Sessions {
		appendBool(session.Enabled)
	}
	return string(buf)
}

func jitterInt(rng *rand.Rand, base int, deltas []int) int {
	return base + deltas[rng.Intn(len(deltas))]
}

func jitterFloat(rng *rand.Rand, base float64, deltas []float64) float64 {
	return base + deltas[rng.Intn(len(deltas))]
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func clampFloat(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
