package strategy

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"sovereign-engine/internal/data"
)

type FibTraderParams struct {
	PMRangeStartMinute      int
	LondonOpenMinute        int
	LondonWindowStartMinute int
	LondonWindowEndMinute   int
	NYOpenMinute            int
	NYWindowStartMinute     int
	NYWindowEndMinute       int
	EnableLondonSession     bool
	EnableNYSession         bool
	MomentumBodyPercent     float64
	MinMomentumTicks        int
	InitialSLOffsetTicks    int
	OrderQuantity           int
	EnablePartialExit       bool
	BreakEvenTrigger        int
	BELockIn                int
	TrailStopDistance       int
	TrailStep               int
	MaxDailyLoss            float64
	MaxTradesPerDay         int
	MaxStopTicks            int
	TickSize                float64
	PointValue              float64
	SlippageTicks           float64
}

type FibTraderResult struct {
	Params       FibTraderParams
	NetProfit    float64
	ProfitFactor float64
	Trades       int
	Wins         int
	Losses       int
	WinRate      float64
	MaxDrawdown  float64
	WorstDayPnL  float64
	Sharpe       float64
	TradeLog     []Trade
}

type fibSetup struct {
	active      bool
	dir         TradeDir
	setupHigh   float64
	setupLow    float64
	entry50     float64
	triggerStop float64
}

type fibOpenTrade struct {
	trade            Trade
	remainingQty     int
	initialQty       int
	stopPrice        float64
	currentTrailStop float64
	initialRisk      float64
	target1R         float64
	partialQty       int
	partialTaken     bool
	breakEvenSet     bool
}

func DefaultFibTraderParams() FibTraderParams {
	return FibTraderParams{
		PMRangeStartMinute:      2 * 60,
		LondonOpenMinute:        3 * 60,
		LondonWindowStartMinute: 3*60 + 15,
		LondonWindowEndMinute:   7 * 60,
		NYOpenMinute:            9*60 + 30,
		NYWindowStartMinute:     9*60 + 45,
		NYWindowEndMinute:       11 * 60,
		EnableLondonSession:     true,
		EnableNYSession:         true,
		MomentumBodyPercent:     0.60,
		MinMomentumTicks:        10,
		InitialSLOffsetTicks:    4,
		OrderQuantity:           6,
		EnablePartialExit:       true,
		BreakEvenTrigger:        15,
		BELockIn:                4,
		TrailStopDistance:       10,
		TrailStep:               5,
		MaxDailyLoss:            500,
		MaxTradesPerDay:         0,
		MaxStopTicks:            0,
		TickSize:                0.25,
		PointValue:              2,
		SlippageTicks:           0.5,
	}
}

func RunFibTraderTest(bars []data.Bar, p FibTraderParams) FibTraderResult {
	res := FibTraderResult{Params: p}
	if len(bars) < 30 {
		return res
	}

	var setup fibSetup
	var active *fibOpenTrade
	trades := []Trade{}
	equityCurve := []float64{}
	currentDay := ""
	dailyPnL := 0.0
	tradesToday := 0

	for i := 2; i < len(bars); i++ {
		day := bars[i].Time.Format("2006-01-02")
		if day != currentDay {
			currentDay = day
			dailyPnL = 0
			tradesToday = 0
			setup = fibSetup{}
		}

		if active != nil {
			tradeCountBefore := len(trades)
			if exited := manageFibTrade(active, bars[i], p, &trades); exited {
				active = nil
			}
			if len(trades) > tradeCountBefore {
				for _, trade := range trades[tradeCountBefore:] {
					dailyPnL += trade.PnL
				}
				equityCurve = append(equityCurve, cumulativePnL(trades))
			}
		}

		if active == nil && (p.MaxDailyLoss <= 0 || dailyPnL > -p.MaxDailyLoss) && (p.MaxTradesPerDay <= 0 || tradesToday < p.MaxTradesPerDay) {
			if setup.active {
				if setup.dir == DirLong {
					if bars[i].Close < setup.setupLow {
						setup.active = false
					} else if bars[i].Low <= setup.entry50 {
						if trade := enterFibTrade(DirLong, bars[i].Time, setup.entry50, setup.triggerStop, p); trade != nil {
							active = trade
							tradesToday++
							setup.active = false
						}
					}
				} else if setup.dir == DirShort {
					if bars[i].Close > setup.setupHigh {
						setup.active = false
					} else if bars[i].High >= setup.entry50 {
						if trade := enterFibTrade(DirShort, bars[i].Time, setup.entry50, setup.triggerStop, p); trade != nil {
							active = trade
							tradesToday++
							setup.active = false
						}
					}
				}
			}
		}

		if active == nil && isFibTradeWindow(bars[i].Time, p) {
			prev := bars[i-1]
			prev2 := bars[i-2]
			isUp := prev.Close > prev.Open
			isDown := prev.Close < prev.Open
			prevUp := prev2.Close > prev2.Open
			prevDown := prev2.Close < prev2.Open
			body := math.Abs(prev.Close - prev.Open)
			barRange := prev.High - prev.Low
			isMomentum := barRange > 0 && body/barRange >= p.MomentumBodyPercent && body >= float64(p.MinMomentumTicks)*p.TickSize
			volumeUp := prev.Volume > prev2.Volume

			if prevUp && isUp && volumeUp && isMomentum {
				setup = fibSetup{
					active:      true,
					dir:         DirLong,
					setupHigh:   prev.High,
					setupLow:    prev.Low,
					entry50:     prev.High - ((prev.High - prev.Low) * 0.50),
					triggerStop: prev.Low - float64(p.InitialSLOffsetTicks)*p.TickSize,
				}
			} else if prevDown && isDown && volumeUp && isMomentum {
				setup = fibSetup{
					active:      true,
					dir:         DirShort,
					setupHigh:   prev.High,
					setupLow:    prev.Low,
					entry50:     prev.Low + ((prev.High - prev.Low) * 0.50),
					triggerStop: prev.High + float64(p.InitialSLOffsetTicks)*p.TickSize,
				}
			}
		}

		if active == nil && !isFibTradeWindow(bars[i].Time, p) {
			setup.active = false
		}
	}

	if active != nil {
		closeFibTrade(active, bars[len(bars)-1].Time, bars[len(bars)-1].Close, active.remainingQty, "end_of_data", p, &trades)
		equityCurve = append(equityCurve, cumulativePnL(trades))
	}

	return summarizeFibTrades(p, trades, equityCurve)
}

func BuildFibTraderParamSpace(base FibTraderParams, samples int, seed int64) []FibTraderParams {
	if samples <= 0 {
		samples = 1
	}
	rng := rand.New(rand.NewSource(seed))
	out := make([]FibTraderParams, 0, samples)
	seen := map[string]struct{}{}

	londonWindows := [][2]int{{3*60 + 15, 6 * 60}, {3*60 + 15, 7 * 60}, {4 * 60, 7 * 60}, {4 * 60, 8 * 60}}
	nyWindows := [][2]int{{9*60 + 35, 10*60 + 30}, {9*60 + 45, 11 * 60}, {10 * 60, 11*60 + 30}, {9*60 + 45, 12 * 60}}

	for len(out) < samples {
		p := base
		lw := londonWindows[rng.Intn(len(londonWindows))]
		nw := nyWindows[rng.Intn(len(nyWindows))]
		p.LondonWindowStartMinute = lw[0]
		p.LondonWindowEndMinute = lw[1]
		p.NYWindowStartMinute = nw[0]
		p.NYWindowEndMinute = nw[1]
		p.EnableLondonSession = chooseBoolBiased(rng, 0.65)
		p.EnableNYSession = chooseBoolBiased(rng, 0.85)
		if !p.EnableLondonSession && !p.EnableNYSession {
			p.EnableNYSession = true
		}
		p.MomentumBodyPercent = chooseFloat(rng, []float64{0.45, 0.50, 0.55, 0.60, 0.65, 0.70})
		p.MinMomentumTicks = chooseInt(rng, []int{4, 6, 8, 10, 12, 16, 20})
		p.InitialSLOffsetTicks = chooseInt(rng, []int{2, 4, 6, 8, 10})
		p.EnablePartialExit = chooseBoolBiased(rng, 0.7)
		p.BreakEvenTrigger = chooseInt(rng, []int{8, 10, 12, 15, 20, 25})
		p.BELockIn = chooseInt(rng, []int{0, 2, 4, 6})
		p.TrailStopDistance = chooseInt(rng, []int{6, 8, 10, 12, 15, 20})
		p.TrailStep = chooseInt(rng, []int{2, 3, 5, 8})
		p.MaxDailyLoss = chooseFloat(rng, []float64{300, 400, 500})
		p.MaxTradesPerDay = chooseInt(rng, []int{0, 1, 2, 3, 4})
		p.MaxStopTicks = chooseInt(rng, []int{0, 30, 40, 60, 80, 100})
		if p.TrailStep > p.TrailStopDistance {
			p.TrailStep = p.TrailStopDistance
		}
		key := fibParamsKey(p)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

func isFibTradeWindow(t time.Time, p FibTraderParams) bool {
	minute := t.Hour()*60 + t.Minute()
	inLondon := p.EnableLondonSession && minute >= p.LondonWindowStartMinute && minute <= p.LondonWindowEndMinute
	inNY := p.EnableNYSession && minute >= p.NYWindowStartMinute && minute <= p.NYWindowEndMinute
	return inLondon || inNY
}

func enterFibTrade(dir TradeDir, entryTime time.Time, entryPrice float64, stopPrice float64, p FibTraderParams) *fibOpenTrade {
	risk := math.Abs(entryPrice - stopPrice)
	if risk <= 0 {
		return nil
	}
	if p.MaxStopTicks > 0 && risk/p.TickSize > float64(p.MaxStopTicks) {
		return nil
	}
	target := entryPrice + risk
	if dir == DirShort {
		target = entryPrice - risk
	}
	qty := p.OrderQuantity
	if qty < 1 {
		qty = 1
	}
	partialQty := 0
	if p.EnablePartialExit {
		partialQty = qty / 2
	}
	return &fibOpenTrade{
		trade: Trade{
			Type:       TradeType("fib"),
			Direction:  dir,
			EntryTime:  entryTime,
			EntryPrice: entryPrice,
		},
		remainingQty:     qty,
		initialQty:       qty,
		stopPrice:        stopPrice,
		currentTrailStop: stopPrice,
		initialRisk:      risk,
		target1R:         target,
		partialQty:       partialQty,
	}
}

func manageFibTrade(active *fibOpenTrade, bar data.Bar, p FibTraderParams, trades *[]Trade) bool {
	if active.trade.Direction == DirLong {
		if bar.Low <= active.currentTrailStop {
			closeFibTrade(active, bar.Time, active.currentTrailStop, active.remainingQty, "stop", p, trades)
			return true
		}
		if p.EnablePartialExit && !active.partialTaken && active.partialQty > 0 && bar.High >= active.target1R {
			closeFibTrade(active, bar.Time, active.target1R, active.partialQty, "partial_1r", p, trades)
			active.remainingQty -= active.partialQty
			active.partialTaken = true
		}
		if !active.breakEvenSet && bar.Close >= active.trade.EntryPrice+float64(p.BreakEvenTrigger)*p.TickSize {
			active.stopPrice = active.trade.EntryPrice + float64(p.BELockIn)*p.TickSize
			active.currentTrailStop = active.stopPrice
			active.breakEvenSet = true
		}
		if active.breakEvenSet {
			potential := bar.High - float64(p.TrailStopDistance)*p.TickSize
			if potential >= active.currentTrailStop+float64(p.TrailStep)*p.TickSize {
				ticksToMove := math.Floor((potential-active.currentTrailStop)/p.TickSize/float64(p.TrailStep)) * float64(p.TrailStep)
				active.currentTrailStop += ticksToMove * p.TickSize
			}
		}
		return active.remainingQty <= 0
	}

	if bar.High >= active.currentTrailStop {
		closeFibTrade(active, bar.Time, active.currentTrailStop, active.remainingQty, "stop", p, trades)
		return true
	}
	if p.EnablePartialExit && !active.partialTaken && active.partialQty > 0 && bar.Low <= active.target1R {
		closeFibTrade(active, bar.Time, active.target1R, active.partialQty, "partial_1r", p, trades)
		active.remainingQty -= active.partialQty
		active.partialTaken = true
	}
	if !active.breakEvenSet && bar.Close <= active.trade.EntryPrice-float64(p.BreakEvenTrigger)*p.TickSize {
		active.stopPrice = active.trade.EntryPrice - float64(p.BELockIn)*p.TickSize
		active.currentTrailStop = active.stopPrice
		active.breakEvenSet = true
	}
	if active.breakEvenSet {
		potential := bar.Low + float64(p.TrailStopDistance)*p.TickSize
		if potential <= active.currentTrailStop-float64(p.TrailStep)*p.TickSize {
			ticksToMove := math.Floor((active.currentTrailStop-potential)/p.TickSize/float64(p.TrailStep)) * float64(p.TrailStep)
			active.currentTrailStop -= ticksToMove * p.TickSize
		}
	}
	return active.remainingQty <= 0
}

func closeFibTrade(active *fibOpenTrade, exitTime time.Time, exitPrice float64, qty int, reason string, p FibTraderParams, trades *[]Trade) {
	if qty <= 0 {
		return
	}
	t := active.trade
	t.ExitTime = exitTime
	t.ExitPrice = exitPrice
	t.Reason = reason
	points := (exitPrice - t.EntryPrice) * float64(t.Direction)
	gross := points * p.PointValue * float64(qty)
	cost := p.SlippageTicks * p.TickSize * p.PointValue * float64(qty) * 2
	t.PnL = gross - cost
	*trades = append(*trades, t)
}

func summarizeFibTrades(p FibTraderParams, trades []Trade, equityCurve []float64) FibTraderResult {
	res := FibTraderResult{Params: p, TradeLog: trades, Trades: len(trades)}
	grossProfit := 0.0
	grossLoss := 0.0
	dailyPnL := map[string]float64{}
	for _, t := range trades {
		res.NetProfit += t.PnL
		day := t.ExitTime.Format("2006-01-02")
		dailyPnL[day] += t.PnL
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
	for _, pnl := range dailyPnL {
		if pnl < res.WorstDayPnL {
			res.WorstDayPnL = pnl
		}
	}
	res.Sharpe = sharpe(trades)
	return res
}

func fibParamsKey(p FibTraderParams) string {
	return fmt.Sprintf("%d-%d-%d-%d-%t-%t-%.2f-%d-%d-%t-%d-%d-%d-%d-%.0f-%d-%d",
		p.LondonWindowStartMinute, p.LondonWindowEndMinute, p.NYWindowStartMinute, p.NYWindowEndMinute,
		p.EnableLondonSession, p.EnableNYSession, p.MomentumBodyPercent, p.MinMomentumTicks, p.InitialSLOffsetTicks,
		p.EnablePartialExit, p.BreakEvenTrigger, p.BELockIn, p.TrailStopDistance, p.TrailStep,
		p.MaxDailyLoss, p.MaxTradesPerDay, p.MaxStopTicks)
}
