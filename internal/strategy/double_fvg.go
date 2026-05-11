package strategy

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"sovereign-engine/internal/data"
	"sovereign-engine/pkg/indicators"
)

type DoubleFVGParams struct {
	MinFvgTicks            int
	RewardToRiskRatio      float64
	ContractSize           int
	StartTime              string
	EndTime                string
	EnableTrailBE          bool
	BreakEvenTrigger       int
	BELockIn               int
	TrailStopDistance      int
	TrailStep              int
	StopBufferTicks        int
	MinStopTicks           int
	MaxStopTicks           int
	MaxTradesPerDay        int
	MaxDailyLoss           float64
	MaxLossesPerDay        int
	CooldownAfterLossBars  int
	ConsecutiveLossLimit   int
	EnableTrendFilter      bool
	TrendFastPeriod        int
	TrendSlowPeriod        int
	TrendSlopeBars         int
	EnableATRFilter        bool
	ATRPeriod              int
	MinATRTicks            float64
	MaxATRTicks            float64
	EnableLong             bool
	EnableShort            bool
	UseSplitDirectionRisk  bool
	LongMinFvgTicks        int
	ShortMinFvgTicks       int
	LongRewardToRiskRatio  float64
	ShortRewardToRiskRatio float64
	LongMaxStopTicks       int
	ShortMaxStopTicks      int
	TickSize               float64
	PointValue             float64
	SlippageTicks          float64
}

type DoubleFVGResult struct {
	Params       DoubleFVGParams
	NetProfit    float64
	ProfitFactor float64
	Trades       int
	Wins         int
	Losses       int
	WinRate      float64
	MaxDrawdown  float64
	Sharpe       float64
	TradeLog     []Trade
}

type doubleFVGOpenTrade struct {
	trade            Trade
	entryIndex       int
	stopPrice        float64
	targetPrice      float64
	currentTrailStop float64
	isBreakEvenSet   bool
	activeStopReason string
}

type doubleFVGIndicators struct {
	fastEMA []float64
	slowEMA []float64
	atr     []float64
}

func DefaultDoubleFVGParams() DoubleFVGParams {
	return DoubleFVGParams{
		MinFvgTicks:            4,
		RewardToRiskRatio:      3.0,
		ContractSize:           1,
		StartTime:              "09:45",
		EndTime:                "15:00",
		EnableTrailBE:          true,
		BreakEvenTrigger:       15,
		BELockIn:               4,
		TrailStopDistance:      10,
		TrailStep:              5,
		StopBufferTicks:        1,
		MinStopTicks:           1,
		MaxStopTicks:           0,
		MaxTradesPerDay:        0,
		MaxDailyLoss:           0,
		MaxLossesPerDay:        0,
		CooldownAfterLossBars:  0,
		ConsecutiveLossLimit:   0,
		EnableTrendFilter:      false,
		TrendFastPeriod:        21,
		TrendSlowPeriod:        55,
		TrendSlopeBars:         3,
		EnableATRFilter:        false,
		ATRPeriod:              14,
		MinATRTicks:            0,
		MaxATRTicks:            0,
		EnableLong:             true,
		EnableShort:            true,
		UseSplitDirectionRisk:  false,
		LongMinFvgTicks:        4,
		ShortMinFvgTicks:       4,
		LongRewardToRiskRatio:  3.0,
		ShortRewardToRiskRatio: 3.0,
		LongMaxStopTicks:       0,
		ShortMaxStopTicks:      0,
		TickSize:               0.25,
		PointValue:             20,
		SlippageTicks:          0.5,
	}
}

func RunDoubleFVGTest(bars []data.Bar, p DoubleFVGParams) DoubleFVGResult {
	res := DoubleFVGResult{Params: p}
	if len(bars) < 20 {
		return res
	}

	startMinute := parseClockMinuteOrDefault(p.StartTime, 9*60+45)
	endMinute := parseClockMinuteOrDefault(p.EndTime, 15*60)
	ind := buildDoubleFVGIndicators(bars, p)

	lastBullFvgTop, lastBullFvgBottom := 0.0, 0.0
	lastBearFvgTop, lastBearFvgBottom := 0.0, 0.0
	isBullFvgInverted := false
	isBearFvgInverted := false

	var active *doubleFVGOpenTrade
	trades := []Trade{}
	equityCurve := []float64{}
	currentDay := ""
	dailyPnL := 0.0
	tradesToday := 0
	lossesToday := 0
	consecutiveLosses := 0
	lastLossBar := -999999

	for i := 3; i < len(bars); i++ {
		day := bars[i].Time.Format("2006-01-02")
		if day != currentDay {
			currentDay = day
			dailyPnL = 0
			tradesToday = 0
			lossesToday = 0
			consecutiveLosses = 0
		}

		if active != nil {
			if exited := manageDoubleFVGTrade(active, i, bars, p, &trades); exited {
				dailyPnL += trades[len(trades)-1].PnL
				if trades[len(trades)-1].PnL < 0 {
					lastLossBar = i
					lossesToday++
					consecutiveLosses++
				} else {
					consecutiveLosses = 0
				}
				active = nil
				equityCurve = append(equityCurve, cumulativePnL(trades))
			}
		}

		isNewBullFVG := bars[i-2].High < bars[i].Low && bars[i].Low-bars[i-2].High >= float64(minFvgTicksForDir(DirLong, p))*p.TickSize
		isNewBearFVG := bars[i-2].Low > bars[i].High && bars[i-2].Low-bars[i].High >= float64(minFvgTicksForDir(DirShort, p))*p.TickSize

		if isNewBullFVG {
			lastBullFvgTop = bars[i].Low
			lastBullFvgBottom = bars[i-2].High
			isBullFvgInverted = false
		}
		if isNewBearFVG {
			lastBearFvgTop = bars[i-2].Low
			lastBearFvgBottom = bars[i].High
			isBearFvgInverted = false
		}

		if lastBullFvgBottom > 0 && bars[i].Close < lastBullFvgBottom && !isBullFvgInverted {
			isBullFvgInverted = true
		}
		if lastBearFvgTop > 0 && bars[i].Close > lastBearFvgTop && !isBearFvgInverted {
			isBearFvgInverted = true
		}

		if active != nil || !isInClockWindow(bars[i].Time, startMinute, endMinute) {
			continue
		}
		if p.MaxDailyLoss > 0 && dailyPnL <= -p.MaxDailyLoss {
			continue
		}
		if p.MaxLossesPerDay > 0 && lossesToday >= p.MaxLossesPerDay {
			continue
		}
		if p.ConsecutiveLossLimit > 0 && consecutiveLosses >= p.ConsecutiveLossLimit {
			continue
		}
		if p.MaxTradesPerDay > 0 && tradesToday >= p.MaxTradesPerDay {
			continue
		}
		if p.CooldownAfterLossBars > 0 && i-lastLossBar < p.CooldownAfterLossBars {
			continue
		}

		if p.EnableLong && passesDoubleFVGFilters(DirLong, i, bars, ind, p) && isBearFvgInverted && bars[i-2].High < bars[i].Low {
			isOverlapping := bars[i].Low >= lastBearFvgBottom && bars[i-2].High <= lastBearFvgTop
			if isOverlapping {
				initialSL := math.Min(bars[i-2].High, lastBearFvgBottom) - float64(p.StopBufferTicks)*p.TickSize
				if trade := buildDoubleFVGEntry(DirLong, i, bars[i], initialSL, p); trade != nil {
					active = trade
					tradesToday++
					isBearFvgInverted = false
				}
			}
		}

		if active != nil {
			continue
		}

		if p.EnableShort && passesDoubleFVGFilters(DirShort, i, bars, ind, p) && isBullFvgInverted && bars[i-2].Low > bars[i].High {
			isOverlapping := bars[i].High <= lastBullFvgTop && bars[i-2].Low >= lastBullFvgBottom
			if isOverlapping {
				initialSL := math.Max(bars[i-2].Low, lastBullFvgTop) + float64(p.StopBufferTicks)*p.TickSize
				if trade := buildDoubleFVGEntry(DirShort, i, bars[i], initialSL, p); trade != nil {
					active = trade
					tradesToday++
					isBullFvgInverted = false
				}
			}
		}
	}

	if active != nil {
		closeDoubleFVGTrade(active, bars[len(bars)-1].Time, bars[len(bars)-1].Close, "end_of_data", p, &trades)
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
			grossLoss += -t.PnL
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

func BuildDoubleFVGParamSpace(base DoubleFVGParams, samples int, seed int64) []DoubleFVGParams {
	if samples <= 0 {
		samples = 1
	}
	rng := rand.New(rand.NewSource(seed))
	out := make([]DoubleFVGParams, 0, samples)
	seen := map[string]struct{}{}
	windows := [][2]string{
		{"09:30", "11:30"},
		{"09:45", "11:15"},
		{"10:00", "12:00"},
		{"13:30", "15:30"},
		{"14:00", "15:45"},
		{"09:45", "15:00"},
	}
	for len(out) < samples {
		p := base
		window := windows[rng.Intn(len(windows))]
		p.StartTime = window[0]
		p.EndTime = window[1]
		p.MinFvgTicks = chooseInt(rng, []int{2, 3, 4, 5, 6, 8, 10, 12})
		p.RewardToRiskRatio = chooseFloat(rng, []float64{1.25, 1.5, 2, 2.5, 3, 4})
		p.EnableTrailBE = chooseBoolBiased(rng, 0.8)
		p.BreakEvenTrigger = chooseInt(rng, []int{8, 10, 12, 15, 20, 25, 30})
		p.BELockIn = chooseInt(rng, []int{0, 2, 4, 6, 8})
		p.TrailStopDistance = chooseInt(rng, []int{6, 8, 10, 12, 15, 20, 25})
		p.TrailStep = chooseInt(rng, []int{2, 3, 5, 8, 10})
		p.StopBufferTicks = chooseInt(rng, []int{1, 2, 3, 4, 6})
		p.MinStopTicks = chooseInt(rng, []int{1, 4, 8, 12})
		p.MaxStopTicks = chooseInt(rng, []int{20, 30, 40, 50, 60, 80, 100})
		p.MaxTradesPerDay = chooseInt(rng, []int{1, 2, 3, 4, 5, 0})
		p.MaxDailyLoss = chooseFloat(rng, []float64{250, 300, 400, 500, 0})
		p.MaxLossesPerDay = chooseInt(rng, []int{0, 1, 2, 3})
		p.CooldownAfterLossBars = chooseInt(rng, []int{0, 2, 3, 5, 8, 12})
		p.ConsecutiveLossLimit = chooseInt(rng, []int{0, 1, 2})
		p.EnableTrendFilter = chooseBoolBiased(rng, 0.65)
		p.TrendFastPeriod = chooseInt(rng, []int{8, 13, 21, 34})
		p.TrendSlowPeriod = chooseInt(rng, []int{34, 55, 89, 144})
		if p.TrendSlowPeriod <= p.TrendFastPeriod {
			p.TrendSlowPeriod = p.TrendFastPeriod + 21
		}
		p.TrendSlopeBars = chooseInt(rng, []int{0, 2, 3, 5})
		p.EnableATRFilter = chooseBoolBiased(rng, 0.65)
		p.ATRPeriod = chooseInt(rng, []int{10, 14, 20, 30})
		p.MinATRTicks = chooseFloat(rng, []float64{0, 4, 6, 8, 10})
		p.MaxATRTicks = chooseFloat(rng, []float64{0, 30, 40, 60, 80, 120})
		p.EnableLong = chooseBoolBiased(rng, 0.85)
		p.EnableShort = chooseBoolBiased(rng, 0.85)
		if !p.EnableLong && !p.EnableShort {
			p.EnableLong = true
			p.EnableShort = true
		}
		p.UseSplitDirectionRisk = chooseBoolBiased(rng, 0.35)
		p.LongMinFvgTicks = chooseInt(rng, []int{2, 3, 4, 6, 8, 10})
		p.ShortMinFvgTicks = chooseInt(rng, []int{2, 3, 4, 6, 8, 10})
		p.LongRewardToRiskRatio = chooseFloat(rng, []float64{1.5, 2, 2.5, 3, 4})
		p.ShortRewardToRiskRatio = chooseFloat(rng, []float64{1.5, 2, 2.5, 3, 4})
		p.LongMaxStopTicks = chooseInt(rng, []int{0, 20, 30, 40, 50})
		p.ShortMaxStopTicks = chooseInt(rng, []int{0, 20, 30, 40, 50})
		if p.TrailStep > p.TrailStopDistance {
			p.TrailStep = p.TrailStopDistance
		}
		key := doubleFVGKey(p)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

func buildDoubleFVGEntry(dir TradeDir, index int, bar data.Bar, initialSL float64, p DoubleFVGParams) *doubleFVGOpenTrade {
	entry := bar.Close
	risk := 0.0
	target := 0.0
	rr := rewardToRiskForDir(dir, p)
	if dir == DirLong {
		risk = entry - initialSL
		target = entry + risk*rr
	} else {
		risk = initialSL - entry
		target = entry - risk*rr
	}
	if risk <= 0 {
		return nil
	}
	stopTicks := risk / p.TickSize
	if p.MinStopTicks > 0 && stopTicks < float64(p.MinStopTicks) {
		return nil
	}
	maxStopTicks := maxStopTicksForDir(dir, p)
	if maxStopTicks > 0 && stopTicks > float64(maxStopTicks) {
		return nil
	}
	return &doubleFVGOpenTrade{
		trade: Trade{
			Type:       TradeType("double_fvg"),
			Direction:  dir,
			EntryTime:  bar.Time,
			EntryPrice: entry,
		},
		entryIndex:       index,
		stopPrice:        initialSL,
		targetPrice:      target,
		currentTrailStop: initialSL,
		activeStopReason: "initial_sl",
	}
}

func manageDoubleFVGTrade(active *doubleFVGOpenTrade, index int, bars []data.Bar, p DoubleFVGParams, trades *[]Trade) bool {
	bar := bars[index]
	if active.trade.Direction == DirLong {
		finalStop := math.Max(active.stopPrice, active.currentTrailStop)
		if bar.Low <= finalStop {
			closeDoubleFVGTrade(active, bar.Time, finalStop, active.activeStopReason, p, trades)
			return true
		}
		if bar.High >= active.targetPrice {
			closeDoubleFVGTrade(active, bar.Time, active.targetPrice, "tp", p, trades)
			return true
		}
		if p.EnableTrailBE {
			if !active.isBreakEvenSet && bar.Close >= active.trade.EntryPrice+float64(p.BreakEvenTrigger)*p.TickSize {
				active.stopPrice = active.trade.EntryPrice + float64(p.BELockIn)*p.TickSize
				active.currentTrailStop = active.stopPrice
				active.isBreakEvenSet = true
				active.activeStopReason = "trail_be"
			}
			if active.isBreakEvenSet && bar.Close > active.trade.EntryPrice+float64(p.BreakEvenTrigger)*p.TickSize {
				potentialTrail := bar.Close - float64(p.TrailStopDistance)*p.TickSize
				if potentialTrail >= active.currentTrailStop+float64(p.TrailStep)*p.TickSize {
					ticksToMove := math.Floor((potentialTrail-active.currentTrailStop)/p.TickSize/float64(p.TrailStep)) * float64(p.TrailStep)
					active.currentTrailStop += ticksToMove * p.TickSize
				}
			}
		}
		return false
	}

	finalStop := active.currentTrailStop
	if active.isBreakEvenSet {
		finalStop = math.Min(active.stopPrice, active.currentTrailStop)
	}
	if bar.High >= finalStop {
		closeDoubleFVGTrade(active, bar.Time, finalStop, active.activeStopReason, p, trades)
		return true
	}
	if bar.Low <= active.targetPrice {
		closeDoubleFVGTrade(active, bar.Time, active.targetPrice, "tp", p, trades)
		return true
	}
	if p.EnableTrailBE {
		if !active.isBreakEvenSet && bar.Close <= active.trade.EntryPrice-float64(p.BreakEvenTrigger)*p.TickSize {
			active.stopPrice = active.trade.EntryPrice - float64(p.BELockIn)*p.TickSize
			active.currentTrailStop = active.stopPrice
			active.isBreakEvenSet = true
			active.activeStopReason = "trail_be"
		}
		if active.isBreakEvenSet && bar.Close < active.trade.EntryPrice-float64(p.BreakEvenTrigger)*p.TickSize {
			potentialTrail := bar.Close + float64(p.TrailStopDistance)*p.TickSize
			if potentialTrail <= active.currentTrailStop-float64(p.TrailStep)*p.TickSize {
				ticksToMove := math.Floor((active.currentTrailStop-potentialTrail)/p.TickSize/float64(p.TrailStep)) * float64(p.TrailStep)
				active.currentTrailStop -= ticksToMove * p.TickSize
			}
		}
	}
	return false
}

func closeDoubleFVGTrade(active *doubleFVGOpenTrade, exitTime time.Time, exitPrice float64, reason string, p DoubleFVGParams, trades *[]Trade) {
	t := active.trade
	t.ExitTime = exitTime
	t.ExitPrice = exitPrice
	t.Reason = reason
	points := (exitPrice - t.EntryPrice) * float64(t.Direction)
	gross := points * p.PointValue * float64(p.ContractSize)
	cost := p.SlippageTicks * p.TickSize * p.PointValue * float64(p.ContractSize) * 2
	t.PnL = gross - cost
	*trades = append(*trades, t)
}

func doubleFVGKey(p DoubleFVGParams) string {
	return fmt.Sprintf("%d-%.2f-%s-%s-%t-%d-%d-%d-%d-%d-%d-%d-%d-%d-%.0f-%d-%d-%d-%t-%d-%d-%d-%t-%.1f-%.1f-%t-%t-%t-%d-%d-%.2f-%.2f-%d-%d",
		p.MinFvgTicks, p.RewardToRiskRatio, p.StartTime, p.EndTime, p.EnableTrailBE,
		p.BreakEvenTrigger, p.BELockIn, p.TrailStopDistance, p.TrailStep, p.StopBufferTicks,
		p.MinStopTicks, p.MaxStopTicks, p.MaxTradesPerDay, p.CooldownAfterLossBars, p.MaxDailyLoss,
		p.ContractSize, p.MaxLossesPerDay, p.ConsecutiveLossLimit, p.EnableTrendFilter, p.TrendFastPeriod,
		p.TrendSlowPeriod, p.TrendSlopeBars, p.EnableATRFilter, p.MinATRTicks, p.MaxATRTicks, p.EnableLong,
		p.EnableShort, p.UseSplitDirectionRisk, p.LongMinFvgTicks, p.ShortMinFvgTicks, p.LongRewardToRiskRatio,
		p.ShortRewardToRiskRatio, p.LongMaxStopTicks, p.ShortMaxStopTicks)
}

func buildDoubleFVGIndicators(bars []data.Bar, p DoubleFVGParams) doubleFVGIndicators {
	closes := make([]float64, len(bars))
	highs := make([]float64, len(bars))
	lows := make([]float64, len(bars))
	for i, bar := range bars {
		closes[i] = bar.Close
		highs[i] = bar.High
		lows[i] = bar.Low
	}
	return doubleFVGIndicators{
		fastEMA: indicators.EMA(closes, p.TrendFastPeriod),
		slowEMA: indicators.EMA(closes, p.TrendSlowPeriod),
		atr:     averageTrueRange(highs, lows, closes, p.ATRPeriod),
	}
}

func passesDoubleFVGFilters(dir TradeDir, i int, bars []data.Bar, ind doubleFVGIndicators, p DoubleFVGParams) bool {
	if p.EnableTrendFilter {
		if dir == DirLong && ind.fastEMA[i] <= ind.slowEMA[i] {
			return false
		}
		if dir == DirShort && ind.fastEMA[i] >= ind.slowEMA[i] {
			return false
		}
		if p.TrendSlopeBars > 0 && i-p.TrendSlopeBars >= 0 {
			if dir == DirLong && ind.slowEMA[i] <= ind.slowEMA[i-p.TrendSlopeBars] {
				return false
			}
			if dir == DirShort && ind.slowEMA[i] >= ind.slowEMA[i-p.TrendSlopeBars] {
				return false
			}
		}
	}
	if p.EnableATRFilter {
		atrTicks := ind.atr[i] / p.TickSize
		if p.MinATRTicks > 0 && atrTicks < p.MinATRTicks {
			return false
		}
		if p.MaxATRTicks > 0 && atrTicks > p.MaxATRTicks {
			return false
		}
	}
	return true
}

func averageTrueRange(highs, lows, closes []float64, period int) []float64 {
	out := make([]float64, len(closes))
	if len(closes) == 0 || period <= 0 {
		return out
	}
	tr := make([]float64, len(closes))
	for i := range closes {
		if i == 0 {
			tr[i] = highs[i] - lows[i]
			continue
		}
		range1 := highs[i] - lows[i]
		range2 := math.Abs(highs[i] - closes[i-1])
		range3 := math.Abs(lows[i] - closes[i-1])
		tr[i] = math.Max(range1, math.Max(range2, range3))
	}
	return indicators.EMA(tr, period)
}

func minFvgTicksForDir(dir TradeDir, p DoubleFVGParams) int {
	if p.UseSplitDirectionRisk {
		if dir == DirLong && p.LongMinFvgTicks > 0 {
			return p.LongMinFvgTicks
		}
		if dir == DirShort && p.ShortMinFvgTicks > 0 {
			return p.ShortMinFvgTicks
		}
	}
	return p.MinFvgTicks
}

func rewardToRiskForDir(dir TradeDir, p DoubleFVGParams) float64 {
	if p.UseSplitDirectionRisk {
		if dir == DirLong && p.LongRewardToRiskRatio > 0 {
			return p.LongRewardToRiskRatio
		}
		if dir == DirShort && p.ShortRewardToRiskRatio > 0 {
			return p.ShortRewardToRiskRatio
		}
	}
	return p.RewardToRiskRatio
}

func maxStopTicksForDir(dir TradeDir, p DoubleFVGParams) int {
	if p.UseSplitDirectionRisk {
		if dir == DirLong && p.LongMaxStopTicks > 0 {
			return p.LongMaxStopTicks
		}
		if dir == DirShort && p.ShortMaxStopTicks > 0 {
			return p.ShortMaxStopTicks
		}
	}
	return p.MaxStopTicks
}

func parseClockMinuteOrDefault(value string, fallback int) int {
	t, err := time.Parse("15:04", value)
	if err != nil {
		return fallback
	}
	return t.Hour()*60 + t.Minute()
}

func isInClockWindow(t time.Time, startMinute, endMinute int) bool {
	now := t.Hour()*60 + t.Minute()
	if startMinute <= endMinute {
		return now >= startMinute && now <= endMinute
	}
	return now >= startMinute || now <= endMinute
}
