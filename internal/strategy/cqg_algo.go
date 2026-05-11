package strategy

import (
	"math"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/pkg/indicators"
)

type indicatorSet struct {
	macdEntry       [][]float64
	macdExit        [][]float64
	diPlus          []float64
	diMinus         []float64
	adx             []float64
	ddif            []float64
	bbMiddle        []float64
	bbUpper         []float64
	bbLower         []float64
	bbWidth         []float64
	t4Fast          []float64
	t4Slow          []float64
	t4Exit          []float64
	avgAbsLogReturn []float64
}

type openTrade struct {
	trade       Trade
	entryIndex  int
	stopPrice   float64
	targetPrice float64
}

func RunTest(bars []data.Bar, p Params) Result {
	res := Result{Params: p}
	if len(bars) < 250 {
		return res
	}

	ind := buildIndicators(bars, p)
	equityCurve := []float64{}
	var trades []Trade

	var active *openTrade
	lastExitBar := -999999
	lastExitTime := time.Time{}
	barsRequired := 200

	for i := barsRequired + 2; i < len(bars); i++ {
		if active != nil {
			if exited := manageTrade(active, i, bars, ind, p, &trades, &lastExitBar, &lastExitTime); exited {
				active = nil
				equityCurve = append(equityCurve, cumulativePnL(trades))
				continue
			}
		}

		if active != nil {
			continue
		}

		entrySignalIndex := i - 1
		if !isInSession(bars[i].Time, p.Sessions) {
			continue
		}
		if ind.bbWidth[entrySignalIndex] < p.BBWidthMin || ind.bbWidth[entrySignalIndex] > p.BBWidthMax {
			continue
		}
		if p.MinRollingAbsLogReturn > 0 && ind.avgAbsLogReturn[entrySignalIndex] < p.MinRollingAbsLogReturn {
			continue
		}
		if i == lastExitBar {
			continue
		}
		if i-lastExitBar < p.ReEntryBars {
			continue
		}
		if p.ReEntryMinutes > 0 && !lastExitTime.IsZero() && bars[i].Time.Before(lastExitTime.Add(time.Duration(p.ReEntryMinutes)*time.Minute)) {
			continue
		}

		macdBullish, macdBearish := macdConsensus(ind.macdEntry, p.EntryMACDs, entrySignalIndex)
		diBullish := ind.diPlus[entrySignalIndex] > ind.diMinus[entrySignalIndex]
		diBearish := ind.diMinus[entrySignalIndex] > ind.diPlus[entrySignalIndex]
		macdAndDiLong := macdBullish && diBullish
		macdAndDiShort := macdBearish && diBearish

		haClose := bars[entrySignalIndex].Close
		upperBB := ind.bbUpper[entrySignalIndex]
		lowerBB := ind.bbLower[entrySignalIndex]
		middleBB := ind.bbMiddle[entrySignalIndex]
		bbExpanding := isBBExpanding(ind.bbWidth, entrySignalIndex, p.BBFilterWidthMAPeriod)

		if p.EnableType1 && (!p.UseBBFilterType1 || bbExpanding) &&
			macdAndDiLong && checkAdxDdif(TradeType1, DirLong, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p) &&
			haClose > upperBB {
			active = enterTrade(TradeType1, DirLong, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
		} else if p.EnableType1 && (!p.UseBBFilterType1 || bbExpanding) &&
			macdAndDiShort && checkAdxDdif(TradeType1, DirShort, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p) &&
			haClose < lowerBB {
			active = enterTrade(TradeType1, DirShort, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
		}

		if active != nil {
			continue
		}

		if p.EnableType3 && (!p.UseBBFilterType3 || bbExpanding) {
			prevClose := bars[entrySignalIndex-1].Close
			prevMiddle := ind.bbMiddle[entrySignalIndex-1]
			insideBands := haClose > lowerBB && haClose < upperBB
			crossAbove := haClose > middleBB && prevClose <= prevMiddle
			crossBelow := haClose < middleBB && prevClose >= prevMiddle
			canLong := p.Type3BypassFilters || (macdAndDiLong && checkAdxDdif(TradeType3, DirLong, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p))
			canShort := p.Type3BypassFilters || (macdAndDiShort && checkAdxDdif(TradeType3, DirShort, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p))
			if canLong && crossAbove && insideBands {
				active = enterTrade(TradeType3, DirLong, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			} else if canShort && crossBelow && insideBands {
				active = enterTrade(TradeType3, DirShort, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			}
		}

		if active != nil {
			continue
		}

		if p.EnableType2 && (!p.UseBBFilterType2 || bbExpanding) {
			insideBands := haClose > lowerBB && haClose < upperBB
			if insideBands && macdAndDiLong && checkAdxDdif(TradeType2, DirLong, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p) {
				active = enterTrade(TradeType2, DirLong, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			} else if insideBands && macdAndDiShort && checkAdxDdif(TradeType2, DirShort, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p) {
				active = enterTrade(TradeType2, DirShort, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			}
		}

		if active != nil {
			continue
		}

		if p.EnableType4 && (!p.UseBBFilterType4 || bbExpanding) {
			fastPrev := ind.t4Fast[entrySignalIndex-1]
			fastNow := ind.t4Fast[entrySignalIndex]
			slowPrev := ind.t4Slow[entrySignalIndex-1]
			slowNow := ind.t4Slow[entrySignalIndex]
			if fastPrev <= slowPrev && fastNow > slowNow &&
				(!p.UseType4AdxDdif || checkAdxDdif(TradeType4, DirLong, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p)) {
				active = enterTrade(TradeType4, DirLong, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			} else if fastPrev >= slowPrev && fastNow < slowNow &&
				(!p.UseType4AdxDdif || checkAdxDdif(TradeType4, DirShort, ind.adx[entrySignalIndex], ind.ddif[entrySignalIndex], p)) {
				active = enterTrade(TradeType4, DirShort, i, bars[i].Time, bars[i].Open, upperBB, lowerBB, middleBB, p)
			}
		}
	}

	if active != nil {
		closeTrade(active, bars[len(bars)-1].Time, bars[len(bars)-1].Close, "end_of_data", p, &trades)
		equityCurve = append(equityCurve, cumulativePnL(trades))
	}

	res.TradeLog = trades
	res.Trades = len(trades)
	grossProfit := 0.0
	grossLoss := 0.0
	for _, t := range trades {
		res.NetProfit += t.PnL
		if t.PnL >= 0 {
			res.Wins++
			grossProfit += t.PnL
		} else {
			res.Losses++
			grossLoss += math.Abs(t.PnL)
		}
	}
	if res.Trades > 0 {
		res.WinRate = float64(res.Wins) / float64(res.Trades)
	}
	if grossLoss == 0 {
		if grossProfit > 0 {
			res.ProfitFactor = math.Inf(1)
		}
	} else {
		res.ProfitFactor = grossProfit / grossLoss
	}
	res.MaxDrawdown = maxDrawdown(equityCurve)
	res.Sharpe = sharpe(trades)
	return res
}

func buildIndicators(bars []data.Bar, p Params) indicatorSet {
	closes := make([]float64, len(bars))
	highs := make([]float64, len(bars))
	lows := make([]float64, len(bars))
	for i, bar := range bars {
		closes[i] = bar.Close
		highs[i] = bar.High
		lows[i] = bar.Low
	}

	ind := indicatorSet{
		macdEntry: make([][]float64, len(p.EntryMACDs)),
		macdExit:  make([][]float64, len(p.ConfirmExitExtraMACDs)),
	}
	for i, cfg := range p.EntryMACDs {
		if p.UseZeroLagMacd {
			ind.macdEntry[i] = indicators.ZeroLagMACDDiff(closes, cfg.Fast, cfg.Slow, cfg.Signal, 1.0)
		} else {
			ind.macdEntry[i] = indicators.MACDDiff(closes, cfg.Fast, cfg.Slow, cfg.Signal)
		}
	}
	for i, cfg := range p.ConfirmExitExtraMACDs {
		if p.UseZeroLagMacd {
			ind.macdExit[i] = indicators.ZeroLagMACDDiff(closes, cfg.Fast, cfg.Slow, cfg.Signal, 1.0)
		} else {
			ind.macdExit[i] = indicators.MACDDiff(closes, cfg.Fast, cfg.Slow, cfg.Signal)
		}
	}
	if p.UseZeroLagAdx {
		ind.diPlus, ind.diMinus, ind.adx, ind.ddif = indicators.ZeroLagDMI(highs, lows, closes, p.DMIPeriod)
	} else {
		ind.diPlus, ind.diMinus, ind.adx, ind.ddif = indicators.DMI(highs, lows, closes, p.DMIPeriod)
	}
	ind.bbMiddle, ind.bbUpper, ind.bbLower = indicators.Bollinger(closes, p.BBPeriod, p.BBDeviation)
	ind.bbWidth = make([]float64, len(bars))
	for i := range bars {
		ind.bbWidth[i] = ind.bbUpper[i] - ind.bbLower[i]
	}
	ind.t4Fast = applyMA(closes, p.Type4MAType, p.Type4FastPeriod)
	ind.t4Slow = applyMA(closes, p.Type4MAType, p.Type4SlowPeriod)
	ind.t4Exit = applyMA(closes, p.Type4MAType, p.Type4ExitPeriod)
	ind.avgAbsLogReturn = rollingAvgAbsLogReturn(closes, p.VolatilityFilterWindow)
	return ind
}

func enterTrade(tt TradeType, dir TradeDir, entryIndex int, ts time.Time, open, upper, lower, middle float64, p Params) *openTrade {
	slippage := p.SlippageTicks * p.TickSize
	entry := open
	if dir == DirLong {
		entry += slippage
	} else {
		entry -= slippage
	}

	t := &openTrade{
		trade: Trade{
			Type:       tt,
			Direction:  dir,
			EntryTime:  ts,
			EntryPrice: entry,
		},
		entryIndex: entryIndex,
	}

	setInitialStopsAndTargets(t, tt, dir, entry, upper, lower, middle, p)

	return t
}

func manageTrade(active *openTrade, i int, bars []data.Bar, ind indicatorSet, p Params, trades *[]Trade, lastExitBar *int, lastExitTime *time.Time) bool {
	bar := bars[i]

	if p.StopMode == StopTargetBollingerBand {
		if active.trade.Direction == DirLong {
			newStop := bar.Low
			if newStop > active.stopPrice {
				active.stopPrice = newStop
			}
		} else {
			newStop := bar.High
			if newStop < active.stopPrice {
				active.stopPrice = newStop
			}
		}
	}

	if p.TargetMode == StopTargetBollingerBand {
		upper := ind.bbUpper[i]
		lower := ind.bbLower[i]
		middle := ind.bbMiddle[i]
		if active.trade.Direction == DirLong {
			if active.trade.Type == TradeType1 {
				active.targetPrice = upper + (upper - middle)
			} else {
				active.targetPrice = upper
			}
		} else {
			if active.trade.Type == TradeType1 {
				active.targetPrice = lower - (middle - lower)
			} else {
				active.targetPrice = lower
			}
		}
	}

	if p.StopMode == StopTargetTicks && p.ProfitLockTriggerTicks > 0 {
		trigger := float64(p.ProfitLockTriggerTicks) * p.TickSize
		lock := float64(p.ProfitLockTicks) * p.TickSize
		if active.trade.Direction == DirLong && bar.High-active.trade.EntryPrice >= trigger {
			newStop := active.trade.EntryPrice + lock
			if newStop > active.stopPrice {
				active.stopPrice = newStop
			}
		}
		if active.trade.Direction == DirShort && active.trade.EntryPrice-bar.Low >= trigger {
			newStop := active.trade.EntryPrice - lock
			if newStop < active.stopPrice {
				active.stopPrice = newStop
			}
		}
	}

	if active.trade.Direction == DirLong {
		if bar.Low <= active.stopPrice {
			closeTrade(active, bar.Time, active.stopPrice, "stop_loss", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
		if bar.High >= active.targetPrice {
			closeTrade(active, bar.Time, active.targetPrice, "take_profit", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
	} else {
		if bar.High >= active.stopPrice {
			closeTrade(active, bar.Time, active.stopPrice, "stop_loss", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
		if bar.Low <= active.targetPrice {
			closeTrade(active, bar.Time, active.targetPrice, "take_profit", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
	}

	if active.trade.Type == TradeType1 && i > active.entryIndex+1 {
		insideBands := bars[i].Close <= ind.bbUpper[i] && bars[i].Close >= ind.bbLower[i]
		if insideBands {
			closeTrade(active, bar.Time, bar.Close, "band_return", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
	}

	if active.trade.Type == TradeType4 && p.Type4ExitModeChoice == Type4ExitMovingAverage {
		exitPrev := ind.t4Exit[i-1]
		exitNow := ind.t4Exit[i]
		fastPrev := ind.t4Fast[i-1]
		fastNow := ind.t4Fast[i]
		if active.trade.Direction == DirLong && exitPrev >= fastPrev && exitNow < fastNow {
			closeTrade(active, bar.Time, bar.Close, "type4_ma_exit", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
		if active.trade.Direction == DirShort && exitPrev <= fastPrev && exitNow > fastNow {
			closeTrade(active, bar.Time, bar.Close, "type4_ma_exit", p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
	}

	if !(active.trade.Type == TradeType4 && p.Type4ExitModeChoice == Type4ExitMovingAverage) {
		barsOpen := i - active.entryIndex
		openProfitTicks := 0.0
		if active.trade.Direction == DirLong {
			openProfitTicks = (bar.Close - active.trade.EntryPrice) / p.TickSize
		} else {
			openProfitTicks = (active.trade.EntryPrice - bar.Close) / p.TickSize
		}
		if barsOpen < p.MinBarsBeforeConfirmExit || openProfitTicks < float64(p.MinProfitTicksBeforeConfirmExit) {
			return false
		}

		requiredSignals := 1
		if p.RequireTwoConfirmSignals {
			requiredSignals = 2
		}
		confirmSignals := 0
		confirmReason := "confirm_exit"

		for idx, enabled := range p.ConfirmEntryMACDs {
			if !enabled || idx >= len(ind.macdEntry) {
				continue
			}
			diff := ind.macdEntry[idx][i]
			if active.trade.Direction == DirLong && diff < 0 {
				confirmSignals++
			}
			if active.trade.Direction == DirShort && diff > 0 {
				confirmSignals++
			}
		}

		for idx, cfg := range p.ConfirmExitExtraMACDs {
			if !cfg.Enabled {
				continue
			}
			diff := ind.macdExit[idx][i]
			if active.trade.Direction == DirLong && diff < 0 {
				confirmSignals++
				confirmReason = "confirm_exit_extra"
			}
			if active.trade.Direction == DirShort && diff > 0 {
				confirmSignals++
				confirmReason = "confirm_exit_extra"
			}
		}

		if confirmSignals >= requiredSignals {
			closeTrade(active, bar.Time, bar.Close, confirmReason, p, trades)
			*lastExitBar = i
			*lastExitTime = bar.Time
			return true
		}
	}

	return false
}

func closeTrade(active *openTrade, ts time.Time, exitPrice float64, reason string, p Params, trades *[]Trade) {
	slippage := p.SlippageTicks * p.TickSize
	if active.trade.Direction == DirLong {
		exitPrice -= slippage
	} else {
		exitPrice += slippage
	}
	active.trade.ExitTime = ts
	active.trade.ExitPrice = exitPrice
	active.trade.Reason = reason

	points := (exitPrice - active.trade.EntryPrice) * float64(active.trade.Direction)
	active.trade.PnL = points * p.PointValue * float64(p.ContractsPerTrade)
	*trades = append(*trades, active.trade)
}

func macdConsensus(series [][]float64, configs []MACDConfig, idx int) (bool, bool) {
	bullish := true
	bearish := true
	for i, cfg := range configs {
		if !cfg.Enabled {
			continue
		}
		diff := series[i][idx]
		if diff <= 0 {
			bullish = false
		}
		if diff >= 0 {
			bearish = false
		}
	}
	return bullish, bearish
}

func checkAdxDdif(tt TradeType, dir TradeDir, adx, ddif float64, p Params) bool {
	var adxMin, adxMax, ddifMin, ddifMax float64
	switch tt {
	case TradeType1:
		adxMin, adxMax, ddifMin, ddifMax = p.AdxMinType1, p.AdxMaxType1, p.DdifMinType1, p.DdifMaxType1
	case TradeType2:
		adxMin, adxMax, ddifMin, ddifMax = p.AdxMinType2, p.AdxMaxType2, p.DdifMinType2, p.DdifMaxType2
	case TradeType3:
		adxMin, adxMax, ddifMin, ddifMax = p.AdxMinType3, p.AdxMaxType3, p.DdifMinType3, p.DdifMaxType3
	case TradeType4:
		adxMin, adxMax, ddifMin, ddifMax = p.AdxMinType4, p.AdxMaxType4, p.DdifMinType4, p.DdifMaxType4
	default:
		return false
	}

	if adx < adxMin || adx > adxMax {
		return false
	}
	if dir == DirLong {
		return ddif >= ddifMin && ddif <= ddifMax
	}
	return ddif <= -ddifMin && ddif >= -ddifMax
}

func isBBExpanding(width []float64, idx, period int) bool {
	if idx < period {
		return true
	}
	sum := 0.0
	for i := idx; i > idx-period; i-- {
		sum += width[i]
	}
	return width[idx] > (sum / float64(period))
}

func isInSession(ts time.Time, sessions []SessionWindow) bool {
	for _, session := range sessions {
		if !session.Enabled {
			continue
		}
		if inTimeWindow(ts, session.Start, session.End) {
			return true
		}
	}
	return false
}

func inTimeWindow(ts time.Time, start, end string) bool {
	s, err1 := time.Parse("15:04", start)
	e, err2 := time.Parse("15:04", end)
	if err1 != nil || err2 != nil {
		return true
	}
	t := ts.Hour()*10000 + ts.Minute()*100 + ts.Second()
	st := s.Hour()*10000 + s.Minute()*100
	et := e.Hour()*10000 + e.Minute()*100
	if st == et {
		return true
	}
	if st < et {
		return t >= st && t <= et
	}
	return t >= st || t <= et
}

func cumulativePnL(trades []Trade) float64 {
	total := 0.0
	for _, trade := range trades {
		total += trade.PnL
	}
	return total
}

func maxDrawdown(equity []float64) float64 {
	peak := math.Inf(-1)
	maxDD := 0.0
	for _, v := range equity {
		if v > peak {
			peak = v
		}
		dd := peak - v
		if dd > maxDD {
			maxDD = dd
		}
	}
	return maxDD
}

func sharpe(trades []Trade) float64 {
	if len(trades) < 2 {
		return 0
	}
	sum := 0.0
	for _, trade := range trades {
		sum += trade.PnL
	}
	mean := sum / float64(len(trades))
	variance := 0.0
	for _, trade := range trades {
		diff := trade.PnL - mean
		variance += diff * diff
	}
	std := math.Sqrt(variance / float64(len(trades)-1))
	if std == 0 {
		return 0
	}
	return mean / std * math.Sqrt(float64(len(trades)))
}

func applyMA(values []float64, maType MATypeChoice, period int) []float64 {
	switch maType {
	case MATypeSMA:
		return indicators.SMA(values, period)
	case MATypeWMA:
		return indicators.WMA(values, period)
	default:
		return indicators.EMA(values, period)
	}
}

func rollingAvgAbsLogReturn(closes []float64, period int) []float64 {
	out := make([]float64, len(closes))
	if period <= 1 || len(closes) < 2 {
		return out
	}
	window := make([]float64, len(closes))
	for i := 1; i < len(closes); i++ {
		if closes[i-1] > 0 && closes[i] > 0 {
			window[i] = math.Abs(math.Log(closes[i] / closes[i-1]))
		}
	}
	sum := 0.0
	for i := range closes {
		sum += window[i]
		if i >= period {
			sum -= window[i-period]
		}
		if i >= period-1 {
			out[i] = sum / float64(period)
		}
	}
	return out
}

func setInitialStopsAndTargets(t *openTrade, tt TradeType, dir TradeDir, entry, upper, lower, middle float64, p Params) {
	if p.StopMode == StopTargetBollingerBand {
		if dir == DirLong {
			if tt == TradeType1 {
				t.stopPrice = upper
			} else {
				t.stopPrice = lower
			}
		} else {
			if tt == TradeType1 {
				t.stopPrice = lower
			} else {
				t.stopPrice = upper
			}
		}
	} else {
		stopDistance := float64(p.FixedTrailingStop) * p.TickSize
		if dir == DirLong {
			t.stopPrice = entry - stopDistance
		} else {
			t.stopPrice = entry + stopDistance
		}
	}

	if p.TargetMode == StopTargetBollingerBand {
		if dir == DirLong {
			if tt == TradeType1 {
				t.targetPrice = upper + (upper - middle)
			} else {
				t.targetPrice = upper
			}
		} else {
			if tt == TradeType1 {
				t.targetPrice = lower - (middle - lower)
			} else {
				t.targetPrice = lower
			}
		}
	} else {
		targetDistance := float64(p.FixedTP) * p.TickSize
		if dir == DirLong {
			t.targetPrice = entry + targetDistance
		} else {
			t.targetPrice = entry - targetDistance
		}
	}
}
