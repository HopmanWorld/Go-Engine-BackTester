package strategy

import "time"

type StopTargetMode string

const (
	StopTargetTicks         StopTargetMode = "ticks"
	StopTargetBollingerBand StopTargetMode = "bollinger_band"
)

type MATypeChoice string

const (
	MATypeEMA MATypeChoice = "ema"
	MATypeSMA MATypeChoice = "sma"
	MATypeWMA MATypeChoice = "wma"
)

type Type4ExitMode string

const (
	Type4ExitMovingAverage    Type4ExitMode = "moving_average"
	Type4ExitMacdConfirmation Type4ExitMode = "macd_confirmation"
)

type TradeType string

const (
	TradeNone  TradeType = "none"
	TradeType1 TradeType = "type1"
	TradeType2 TradeType = "type2"
	TradeType3 TradeType = "type3"
	TradeType4 TradeType = "type4"
)

type TradeDir int

const (
	DirNone  TradeDir = 0
	DirLong  TradeDir = 1
	DirShort TradeDir = -1
)

type MACDConfig struct {
	Enabled bool
	Fast    int
	Slow    int
	Signal  int
}

type SessionWindow struct {
	Enabled bool
	Start   string
	End     string
}

type Params struct {
	BBPeriod                        int
	BBDeviation                     float64
	BBWidthMin                      float64
	BBWidthMax                      float64
	BBFilterWidthMAPeriod           int
	DMIPeriod                       int
	UseBBFilterType1                bool
	UseBBFilterType2                bool
	UseBBFilterType3                bool
	UseBBFilterType4                bool
	UseZeroLagMacd                  bool
	UseZeroLagAdx                   bool
	EnableType1                     bool
	EnableType2                     bool
	EnableType3                     bool
	Type3BypassFilters              bool
	EnableType4                     bool
	StopMode                        StopTargetMode
	TargetMode                      StopTargetMode
	FixedTP                         int
	FixedTrailingStop               int
	ContractsPerTrade               int
	ReEntryBars                     int
	ReEntryMinutes                  int
	TickSize                        float64
	PointValue                      float64
	SlippageTicks                   float64
	MinBarsBeforeConfirmExit        int
	MinProfitTicksBeforeConfirmExit int
	RequireTwoConfirmSignals        bool
	ProfitLockTriggerTicks          int
	ProfitLockTicks                 int
	VolatilityFilterWindow          int
	MinRollingAbsLogReturn          float64
	EntryMACDs                      []MACDConfig
	ConfirmEntryMACDs               []bool
	ConfirmExitExtraMACDs           []MACDConfig
	UseType4AdxDdif                 bool
	Type4MAType                     MATypeChoice
	Type4FastPeriod                 int
	Type4SlowPeriod                 int
	Type4ExitPeriod                 int
	Type4ExitModeChoice             Type4ExitMode
	AdxMinType1                     float64
	AdxMaxType1                     float64
	DdifMinType1                    float64
	DdifMaxType1                    float64
	AdxMinType2                     float64
	AdxMaxType2                     float64
	DdifMinType2                    float64
	DdifMaxType2                    float64
	AdxMinType3                     float64
	AdxMaxType3                     float64
	DdifMinType3                    float64
	DdifMaxType3                    float64
	AdxMinType4                     float64
	AdxMaxType4                     float64
	DdifMinType4                    float64
	DdifMaxType4                    float64
	Sessions                        []SessionWindow
}

type Trade struct {
	Type       TradeType
	Direction  TradeDir
	EntryTime  time.Time
	ExitTime   time.Time
	EntryPrice float64
	ExitPrice  float64
	PnL        float64
	Reason     string
}

type Result struct {
	Params       Params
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

func SummarizeTrades(params Params, trades []Trade) Result {
	res := Result{
		Params:   params,
		TradeLog: trades,
		Trades:   len(trades),
	}
	grossProfit := 0.0
	grossLoss := 0.0
	equity := make([]float64, 0, len(trades))
	running := 0.0
	for _, t := range trades {
		res.NetProfit += t.PnL
		running += t.PnL
		equity = append(equity, running)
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
			res.ProfitFactor = 999999
		}
	} else {
		res.ProfitFactor = grossProfit / grossLoss
	}
	res.MaxDrawdown = maxDrawdown(equity)
	res.Sharpe = sharpe(trades)
	return res
}

func DefaultParams() Params {
	return Params{
		BBPeriod:                        40,
		BBDeviation:                     2.1,
		BBWidthMin:                      20,
		BBWidthMax:                      1200,
		BBFilterWidthMAPeriod:           40,
		DMIPeriod:                       2,
		UseZeroLagMacd:                  true,
		UseZeroLagAdx:                   false,
		UseBBFilterType1:                true,
		UseBBFilterType2:                false,
		UseBBFilterType3:                true,
		UseBBFilterType4:                false,
		EnableType1:                     true,
		EnableType2:                     true,
		EnableType3:                     true,
		Type3BypassFilters:              false,
		EnableType4:                     false,
		StopMode:                        StopTargetTicks,
		TargetMode:                      StopTargetTicks,
		FixedTP:                         250,
		FixedTrailingStop:               50,
		ContractsPerTrade:               1,
		ReEntryBars:                     0,
		ReEntryMinutes:                  1,
		TickSize:                        0.25,
		PointValue:                      20,
		SlippageTicks:                   0.5,
		MinBarsBeforeConfirmExit:        2,
		MinProfitTicksBeforeConfirmExit: 8,
		RequireTwoConfirmSignals:        true,
		ProfitLockTriggerTicks:          8,
		ProfitLockTicks:                 2,
		VolatilityFilterWindow:          500,
		MinRollingAbsLogReturn:          0,
		UseType4AdxDdif:                 false,
		Type4MAType:                     MATypeEMA,
		Type4FastPeriod:                 15,
		Type4SlowPeriod:                 25,
		Type4ExitPeriod:                 2,
		Type4ExitModeChoice:             Type4ExitMacdConfirmation,
		AdxMinType1:                     60,
		AdxMaxType1:                     95,
		DdifMinType1:                    25,
		DdifMaxType1:                    70,
		AdxMinType2:                     50,
		AdxMaxType2:                     95,
		DdifMinType2:                    5,
		DdifMaxType2:                    100,
		AdxMinType3:                     20,
		AdxMaxType3:                     99,
		DdifMinType3:                    40,
		DdifMaxType3:                    40,
		AdxMinType4:                     55,
		AdxMaxType4:                     75,
		DdifMinType4:                    20,
		DdifMaxType4:                    999,
		EntryMACDs: []MACDConfig{
			{Enabled: false, Fast: 16, Slow: 17, Signal: 3},
			{Enabled: false, Fast: 3, Slow: 12, Signal: 4},
			{Enabled: false, Fast: 4, Slow: 5, Signal: 2},
			{Enabled: true, Fast: 3, Slow: 45, Signal: 2},
			{Enabled: false, Fast: 5, Slow: 6, Signal: 2},
			{Enabled: true, Fast: 2, Slow: 12, Signal: 2},
			{Enabled: false, Fast: 1, Slow: 26, Signal: 8},
			{Enabled: false, Fast: 8, Slow: 9, Signal: 9},
			{Enabled: false, Fast: 4, Slow: 17, Signal: 5},
			{Enabled: false, Fast: 5, Slow: 7, Signal: 3},
			{Enabled: false, Fast: 2, Slow: 34, Signal: 4},
		},
		ConfirmEntryMACDs: []bool{
			false, false, false, true, false, true, false, false,
		},
		ConfirmExitExtraMACDs: []MACDConfig{
			{Enabled: false, Fast: 1, Slow: 45, Signal: 3},
			{Enabled: false, Fast: 1, Slow: 70, Signal: 3},
			{Enabled: false, Fast: 2, Slow: 9, Signal: 3},
			{Enabled: false, Fast: 3, Slow: 9, Signal: 3},
			{Enabled: false, Fast: 4, Slow: 9, Signal: 3},
			{Enabled: false, Fast: 5, Slow: 9, Signal: 3},
			{Enabled: false, Fast: 6, Slow: 9, Signal: 3},
			{Enabled: false, Fast: 7, Slow: 9, Signal: 3},
			{Enabled: true, Fast: 2, Slow: 7, Signal: 2},
			{Enabled: false, Fast: 3, Slow: 7, Signal: 2},
			{Enabled: false, Fast: 4, Slow: 7, Signal: 2},
			{Enabled: false, Fast: 5, Slow: 7, Signal: 2},
			{Enabled: false, Fast: 2, Slow: 3, Signal: 3},
			{Enabled: true, Fast: 3, Slow: 4, Signal: 3},
			{Enabled: false, Fast: 4, Slow: 5, Signal: 3},
			{Enabled: false, Fast: 5, Slow: 6, Signal: 3},
			{Enabled: false, Fast: 6, Slow: 7, Signal: 3},
			{Enabled: false, Fast: 7, Slow: 8, Signal: 3},
		},
		Sessions: []SessionWindow{
			{Enabled: true, Start: "06:45", End: "13:00"},
			{Enabled: true, Start: "13:00", End: "17:05"},
			{Enabled: true, Start: "17:50", End: "06:15"},
			{Enabled: false, Start: "06:15", End: "06:45"},
		},
	}
}

func (p Params) Clone() Params {
	cp := p
	cp.EntryMACDs = append([]MACDConfig(nil), p.EntryMACDs...)
	cp.ConfirmEntryMACDs = append([]bool(nil), p.ConfirmEntryMACDs...)
	cp.ConfirmExitExtraMACDs = append([]MACDConfig(nil), p.ConfirmExitExtraMACDs...)
	cp.Sessions = append([]SessionWindow(nil), p.Sessions...)
	return cp
}
