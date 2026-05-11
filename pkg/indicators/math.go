package indicators

import "math"

func SMA(values []float64, period int) []float64 {
	out := make([]float64, len(values))
	if period <= 0 {
		return out
	}

	sum := 0.0
	for i, v := range values {
		sum += v
		if i >= period {
			sum -= values[i-period]
		}
		window := i + 1
		if window > period {
			window = period
		}
		out[i] = sum / float64(window)
	}
	return out
}

func EMA(values []float64, period int) []float64 {
	out := make([]float64, len(values))
	if len(values) == 0 || period <= 0 {
		return out
	}

	alpha := 2.0 / float64(period+1)
	out[0] = values[0]
	for i := 1; i < len(values); i++ {
		out[i] = alpha*values[i] + (1-alpha)*out[i-1]
	}
	return out
}

func ZeroLagEMA(values []float64, period int) []float64 {
	ema1 := EMA(values, period)
	ema2 := EMA(ema1, period)
	out := make([]float64, len(values))
	for i := range values {
		out[i] = 2*ema1[i] - ema2[i]
	}
	return out
}

func WMA(values []float64, period int) []float64 {
	out := make([]float64, len(values))
	if period <= 0 {
		return out
	}

	for i := range values {
		start := i - period + 1
		if start < 0 {
			start = 0
		}
		weight := 1.0
		weightedSum := 0.0
		totalWeight := 0.0
		for j := start; j <= i; j++ {
			weightedSum += values[j] * weight
			totalWeight += weight
			weight++
		}
		if totalWeight > 0 {
			out[i] = weightedSum / totalWeight
		}
	}
	return out
}

func StdDev(values []float64, period int) []float64 {
	out := make([]float64, len(values))
	if period <= 0 {
		return out
	}

	for i := range values {
		start := i - period + 1
		if start < 0 {
			start = 0
		}
		count := i - start + 1
		if count == 0 {
			continue
		}

		sum := 0.0
		for j := start; j <= i; j++ {
			sum += values[j]
		}
		mean := sum / float64(count)

		variance := 0.0
		for j := start; j <= i; j++ {
			diff := values[j] - mean
			variance += diff * diff
		}
		out[i] = math.Sqrt(variance / float64(count))
	}
	return out
}

func MACDDiff(values []float64, fast, slow, signal int) []float64 {
	fastEMA := EMA(values, fast)
	slowEMA := EMA(values, slow)
	line := make([]float64, len(values))
	for i := range values {
		line[i] = fastEMA[i] - slowEMA[i]
	}
	signalLine := EMA(line, signal)
	diff := make([]float64, len(values))
	for i := range values {
		diff[i] = line[i] - signalLine[i]
	}
	return diff
}

func ZeroLagMACDDiff(values []float64, fast, slow, signal int, acceleration float64) []float64 {
	if acceleration <= 0 {
		acceleration = 1
	}
	fastPeriod := int(float64(fast) / acceleration)
	slowPeriod := int(float64(slow) / acceleration)
	if fastPeriod < 1 {
		fastPeriod = 1
	}
	if slowPeriod < 1 {
		slowPeriod = 1
	}
	fastZLEMA := ZeroLagEMA(values, fastPeriod)
	slowZLEMA := ZeroLagEMA(values, slowPeriod)
	line := make([]float64, len(values))
	for i := range values {
		line[i] = fastZLEMA[i] - slowZLEMA[i]
	}
	signalLine := ZeroLagEMA(line, signal)
	diff := make([]float64, len(values))
	for i := range values {
		diff[i] = line[i] - signalLine[i]
	}
	return diff
}

func Bollinger(values []float64, period int, deviation float64) (middle, upper, lower []float64) {
	middle = SMA(values, period)
	dev := StdDev(values, period)
	upper = make([]float64, len(values))
	lower = make([]float64, len(values))
	for i := range values {
		upper[i] = middle[i] + deviation*dev[i]
		lower[i] = middle[i] - deviation*dev[i]
	}
	return middle, upper, lower
}

func DMI(highs, lows, closes []float64, period int) (diPlus, diMinus, adx, ddif []float64) {
	n := len(closes)
	diPlus = make([]float64, n)
	diMinus = make([]float64, n)
	adx = make([]float64, n)
	ddif = make([]float64, n)
	if n == 0 || period <= 0 {
		return
	}

	tr := make([]float64, n)
	dmPlus := make([]float64, n)
	dmMinus := make([]float64, n)

	for i := 1; i < n; i++ {
		upMove := highs[i] - highs[i-1]
		downMove := lows[i-1] - lows[i]

		if upMove > downMove && upMove > 0 {
			dmPlus[i] = upMove
		}
		if downMove > upMove && downMove > 0 {
			dmMinus[i] = downMove
		}

		range1 := highs[i] - lows[i]
		range2 := math.Abs(highs[i] - closes[i-1])
		range3 := math.Abs(lows[i] - closes[i-1])
		tr[i] = math.Max(range1, math.Max(range2, range3))
	}

	smTR := make([]float64, n)
	smDMPlus := make([]float64, n)
	smDMMinus := make([]float64, n)

	for i := 1; i < n; i++ {
		if i == 1 {
			smTR[i] = tr[i]
			smDMPlus[i] = dmPlus[i]
			smDMMinus[i] = dmMinus[i]
			continue
		}
		smTR[i] = smTR[i-1] - smTR[i-1]/float64(period) + tr[i]
		smDMPlus[i] = smDMPlus[i-1] - smDMPlus[i-1]/float64(period) + dmPlus[i]
		smDMMinus[i] = smDMMinus[i-1] - smDMMinus[i-1]/float64(period) + dmMinus[i]
	}

	dx := make([]float64, n)
	for i := 1; i < n; i++ {
		if smTR[i] == 0 {
			continue
		}
		diPlus[i] = 100 * (smDMPlus[i] / smTR[i])
		diMinus[i] = 100 * (smDMMinus[i] / smTR[i])
		sum := diPlus[i] + diMinus[i]
		if sum == 0 {
			continue
		}
		dx[i] = 100 * math.Abs(diPlus[i]-diMinus[i]) / sum
		ddif[i] = diPlus[i] - diMinus[i]
	}

	for i := 1; i < n; i++ {
		if i == 1 {
			adx[i] = dx[i]
			continue
		}
		adx[i] = ((adx[i-1] * float64(period-1)) + dx[i]) / float64(period)
	}

	return
}

func ZeroLagDMI(highs, lows, closes []float64, period int) (diPlus, diMinus, adx, ddif []float64) {
	diPlus, diMinus, _, _ = DMI(highs, lows, closes, period)
	n := len(closes)
	adx = make([]float64, n)
	ddif = make([]float64, n)
	if n == 0 || period <= 0 {
		return
	}

	rawDX := make([]float64, n)
	for i := range closes {
		sum := diPlus[i] + diMinus[i]
		if sum != 0 {
			rawDX[i] = math.Abs(diPlus[i]-diMinus[i]) / sum * 100
		}
	}

	lag := (period - 1) / 2
	k := 2.0 / float64(period+1)

	corrPlus := make([]float64, n)
	corrMinus := make([]float64, n)
	corrDX := make([]float64, n)
	for i := range closes {
		lagIdx := i - lag
		if lagIdx < 0 {
			lagIdx = 0
		}
		corrPlus[i] = diPlus[i] + (diPlus[i] - diPlus[lagIdx])
		corrMinus[i] = diMinus[i] + (diMinus[i] - diMinus[lagIdx])
		corrDX[i] = rawDX[i] + (rawDX[i] - rawDX[lagIdx])
	}

	for i := range closes {
		if i < period {
			continue
		}
		if i == period {
			diPlus[i] = corrPlus[i]
			diMinus[i] = corrMinus[i]
			adx[i] = corrDX[i]
		} else {
			diPlus[i] = diPlus[i-1]*(1-k) + corrPlus[i]*k
			diMinus[i] = diMinus[i-1]*(1-k) + corrMinus[i]*k
			adx[i] = adx[i-1]*(1-k) + corrDX[i]*k
		}
		ddif[i] = diPlus[i] - diMinus[i]
	}

	return
}
