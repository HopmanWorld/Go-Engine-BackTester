#!/usr/bin/env python3
import itertools
import math
from collections import defaultdict
from dataclasses import dataclass
from datetime import datetime, timedelta
from pathlib import Path


DATA_PATH = Path("mt5/NAS100_M1_202601091955_202604220921.csv")
OUT_PATH = Path("reports/mt5_nas100_trade_window_backtest.md")

STRATEGY_TICK = 0.25
FIXED_TP_TICKS = 250
FIXED_SL_TICKS = 50
MIN_BARS_BEFORE_CONFIRM = 2
MIN_BARS_BEFORE_PROFIT_LOCK = 2
MIN_PROFIT_TICKS_CONFIRM = 8
PROFIT_LOCK_TRIGGER_TICKS = 8
PROFIT_LOCK_TICKS = 2


@dataclass
class Bar:
    time: datetime
    open: float
    high: float
    low: float
    close: float
    volume: float


@dataclass
class Trade:
    entry_time: datetime
    exit_time: datetime
    side: int
    entry_price: float
    exit_price: float
    reason: str
    pnl: float
    trade_type: str


def read_mt5_csv(path: Path) -> list[Bar]:
    rows = []
    with path.open() as f:
        next(f)
        for line in f:
            p = line.strip().split("\t")
            if len(p) < 9:
                continue
            dt = datetime.strptime(p[0] + " " + p[1], "%Y.%m.%d %H:%M:%S")
            rows.append(Bar(dt, float(p[2]), float(p[3]), float(p[4]), float(p[5]), float(p[6])))
    return rows


def aggregate_bars(rows: list[Bar], minutes: int = 2) -> list[Bar]:
    out = []
    cur = None
    bucket = None
    for row in rows:
        b = row.time.replace(minute=(row.time.minute // minutes) * minutes, second=0)
        if bucket != b:
            if cur is not None:
                out.append(cur)
            bucket = b
            cur = Bar(b, row.open, row.high, row.low, row.close, row.volume)
        else:
            cur.high = max(cur.high, row.high)
            cur.low = min(cur.low, row.low)
            cur.close = row.close
            cur.volume += row.volume
    if cur is not None:
        out.append(cur)
    return out


def heiken_ashi(rows: list[Bar]) -> list[Bar]:
    out = []
    for i, row in enumerate(rows):
        ha_close = (row.open + row.high + row.low + row.close) / 4.0
        ha_open = (row.open + row.close) / 2.0 if i == 0 else (out[-1].open + out[-1].close) / 2.0
        out.append(
            Bar(
                row.time,
                ha_open,
                max(row.high, ha_open, ha_close),
                min(row.low, ha_open, ha_close),
                ha_close,
                row.volume,
            )
        )
    return out


def ema(values: list[float], period: int) -> list[float]:
    if period <= 1:
        return values[:]
    alpha = 2.0 / (period + 1.0)
    out = [values[0]]
    for v in values[1:]:
        out.append(alpha * v + (1.0 - alpha) * out[-1])
    return out


def zlema(values: list[float], period: int) -> list[float]:
    if period <= 1:
        return values[:]
    lag = (period - 1) // 2
    adj = []
    for i, v in enumerate(values):
        adj.append(v + (v - values[i - lag]) if i - lag >= 0 else v)
    return ema(adj, period)


def rma(values: list[float], period: int) -> list[float]:
    if period <= 1:
        return values[:]
    alpha = 1.0 / period
    out = [values[0]]
    for v in values[1:]:
        out.append(alpha * v + (1.0 - alpha) * out[-1])
    return out


def sma_at(values: list[float], i: int, period: int) -> float:
    start = max(0, i - period + 1)
    seg = values[start : i + 1]
    return sum(seg) / len(seg)


def stdev_at(values: list[float], i: int, period: int, mean: float) -> float:
    start = max(0, i - period + 1)
    seg = values[start : i + 1]
    return math.sqrt(sum((x - mean) ** 2 for x in seg) / len(seg))


def macd_diff(close: list[float], fast: int, slow: int, signal: int) -> list[float]:
    fast_ma = zlema(close, fast)
    slow_ma = zlema(close, slow)
    macd = [a - b for a, b in zip(fast_ma, slow_ma)]
    sig = zlema(macd, signal)
    return [a - b for a, b in zip(macd, sig)]


def bollinger(close: list[float], period: int = 40, dev: float = 2.1):
    upper, middle, lower, width = [], [], [], []
    for i in range(len(close)):
        mean = sma_at(close, i, period)
        sd = stdev_at(close, i, period, mean)
        u = mean + dev * sd
        l = mean - dev * sd
        upper.append(u)
        middle.append(mean)
        lower.append(l)
        width.append(u - l)
    width_sma = [sma_at(width, i, 40) for i in range(len(width))]
    expanding = [i < 40 or width[i] > width_sma[i] for i in range(len(width))]
    return upper, middle, lower, width, expanding


def dmi_adx(high: list[float], low: list[float], close: list[float], period: int = 2):
    tr = [high[0] - low[0]]
    plus_dm = [0.0]
    minus_dm = [0.0]
    for i in range(1, len(close)):
        up = high[i] - high[i - 1]
        down = low[i - 1] - low[i]
        plus_dm.append(up if up > down and up > 0 else 0.0)
        minus_dm.append(down if down > up and down > 0 else 0.0)
        tr.append(max(high[i] - low[i], abs(high[i] - close[i - 1]), abs(low[i] - close[i - 1])))
    tr_rma = rma(tr, period)
    plus_rma = rma(plus_dm, period)
    minus_rma = rma(minus_dm, period)
    di_plus, di_minus, dx = [], [], []
    for i in range(len(close)):
        dp = 0.0 if tr_rma[i] == 0 else 100.0 * plus_rma[i] / tr_rma[i]
        dm = 0.0 if tr_rma[i] == 0 else 100.0 * minus_rma[i] / tr_rma[i]
        di_plus.append(dp)
        di_minus.append(dm)
        denom = dp + dm
        dx.append(0.0 if denom == 0 else 100.0 * abs(dp - dm) / denom)
    adx = rma(dx, period)
    ddif = [a - b for a, b in zip(di_plus, di_minus)]
    return di_plus, di_minus, adx, ddif


def parse_hhmm(s: str) -> int:
    hh, mm = s.split(":")
    return int(hh) * 60 + int(mm)


def in_window(minute: int, start: int, end: int) -> bool:
    if start <= end:
        return start <= minute <= end
    return minute >= start or minute <= end


def simulate(rows: list[Bar], windows: list[tuple[int, int]], session_offset_min: int = 0):
    raw2 = aggregate_bars(rows, 2)
    ha = heiken_ashi(raw2)
    close = [x.close for x in ha]
    high = [x.high for x in ha]
    low = [x.low for x in ha]
    upper, middle, lower, width, expanding = bollinger(close)
    di_plus, di_minus, adx, ddif = dmi_adx(high, low, close, 2)
    entry4 = macd_diff(close, 3, 45, 2)
    entry6 = macd_diff(close, 2, 12, 2)
    exit17 = macd_diff(close, 2, 7, 2)
    exit22 = macd_diff(close, 3, 4, 3)

    trades: list[Trade] = []
    equity = 0.0
    peak = 0.0
    max_dd = 0.0
    pos = None
    last_exit_bar = -999999
    last_exit_time = None

    for i in range(200, len(ha) - 1):
        shifted = ha[i].time + timedelta(minutes=session_offset_min)
        minute = shifted.hour * 60 + shifted.minute

        if pos is not None:
            raw = raw2[i + 1]
            bars_open = i - pos["entry_bar"]
            # Conservative intrabar check: stop before target if both touched.
            if pos["side"] == 1:
                if raw.low <= pos["sl"]:
                    exit_price = pos["sl"]
                    pnl = (exit_price - pos["entry"]) * pos["side"]
                    trades.append(Trade(pos["entry_time"], raw.time, 1, pos["entry"], exit_price, "stop", pnl, pos["trade_type"]))
                    equity += pnl
                    peak = max(peak, equity)
                    max_dd = max(max_dd, peak - equity)
                    last_exit_bar = i
                    last_exit_time = raw.time
                    pos = None
                    continue
                if raw.high >= pos["tp"]:
                    exit_price = pos["tp"]
                    pnl = (exit_price - pos["entry"]) * pos["side"]
                    trades.append(Trade(pos["entry_time"], raw.time, 1, pos["entry"], exit_price, "tp", pnl, pos["trade_type"]))
                    equity += pnl
                    peak = max(peak, equity)
                    max_dd = max(max_dd, peak - equity)
                    last_exit_bar = i
                    last_exit_time = raw.time
                    pos = None
                    continue
            else:
                if raw.high >= pos["sl"]:
                    exit_price = pos["sl"]
                    pnl = (exit_price - pos["entry"]) * pos["side"]
                    trades.append(Trade(pos["entry_time"], raw.time, -1, pos["entry"], exit_price, "stop", pnl, pos["trade_type"]))
                    equity += pnl
                    peak = max(peak, equity)
                    max_dd = max(max_dd, peak - equity)
                    last_exit_bar = i
                    last_exit_time = raw.time
                    pos = None
                    continue
                if raw.low <= pos["tp"]:
                    exit_price = pos["tp"]
                    pnl = (exit_price - pos["entry"]) * pos["side"]
                    trades.append(Trade(pos["entry_time"], raw.time, -1, pos["entry"], exit_price, "tp", pnl, pos["trade_type"]))
                    equity += pnl
                    peak = max(peak, equity)
                    max_dd = max(max_dd, peak - equity)
                    last_exit_bar = i
                    last_exit_time = raw.time
                    pos = None
                    continue

            # Profit lock and confirm exit use closed bar state.
            cur_close = raw2[i].close
            open_ticks = ((cur_close - pos["entry"]) if pos["side"] == 1 else (pos["entry"] - cur_close)) / STRATEGY_TICK
            if bars_open >= MIN_BARS_BEFORE_PROFIT_LOCK and open_ticks >= PROFIT_LOCK_TRIGGER_TICKS:
                new_sl = pos["entry"] + PROFIT_LOCK_TICKS * STRATEGY_TICK if pos["side"] == 1 else pos["entry"] - PROFIT_LOCK_TICKS * STRATEGY_TICK
                if pos["side"] == 1:
                    pos["sl"] = max(pos["sl"], new_sl)
                else:
                    pos["sl"] = min(pos["sl"], new_sl)

            if bars_open >= MIN_BARS_BEFORE_CONFIRM and open_ticks >= MIN_PROFIT_TICKS_CONFIRM:
                signals = 0
                if pos["side"] == 1:
                    if entry4[i] < 0:
                        signals += 1
                    if entry6[i] < 0:
                        signals += 1
                    if exit17[i] < 0:
                        signals += 1
                    if exit22[i] < 0:
                        signals += 1
                else:
                    if entry4[i] > 0:
                        signals += 1
                    if entry6[i] > 0:
                        signals += 1
                    if exit17[i] > 0:
                        signals += 1
                    if exit22[i] > 0:
                        signals += 1
                if signals >= 2:
                    exit_price = raw2[i].close
                    pnl = (exit_price - pos["entry"]) * pos["side"]
                    trades.append(Trade(pos["entry_time"], raw2[i].time, pos["side"], pos["entry"], exit_price, "confirm", pnl, pos["trade_type"]))
                    equity += pnl
                    peak = max(peak, equity)
                    max_dd = max(max_dd, peak - equity)
                    last_exit_bar = i
                    last_exit_time = raw2[i].time
                    pos = None
                    continue

        if pos is not None:
            continue

        if not any(in_window(minute, a, b) for a, b in windows):
            continue
        if i == last_exit_bar or i - last_exit_bar < 0:
            continue
        if last_exit_time and ha[i].time < last_exit_time + timedelta(minutes=1):
            continue
        if not (14 <= width[i] <= 1200):
            continue

        macd_bull = entry4[i] > 0 and entry6[i] > 0
        macd_bear = entry4[i] < 0 and entry6[i] < 0
        di_bull = di_plus[i] > di_minus[i]
        di_bear = di_minus[i] > di_plus[i]
        ha_close = close[i]

        signal = None
        side = 0
        if macd_bull and di_bull and 60 <= adx[i] <= 95 and 25 <= ddif[i] <= 70 and ha_close > upper[i]:
            signal = "Type1"
            side = 1
        elif macd_bear and di_bear and 60 <= adx[i] <= 95 and -70 <= ddif[i] <= -25 and ha_close < lower[i]:
            signal = "Type1"
            side = -1
        else:
            cross_above = ha_close > middle[i] and close[i - 1] <= middle[i - 1]
            cross_below = ha_close < middle[i] and close[i - 1] >= middle[i - 1]
            if macd_bull and di_bull and 20 <= adx[i] <= 99 and lower[i] < ha_close < upper[i] and cross_above:
                signal = "Type3"
                side = 1
            elif macd_bear and di_bear and 20 <= adx[i] <= 99 and lower[i] < ha_close < upper[i] and cross_below:
                signal = "Type3"
                side = -1
            elif macd_bull and di_bull and 50 <= adx[i] <= 95 and 5 <= ddif[i] <= 100 and lower[i] < ha_close < upper[i]:
                signal = "Type2"
                side = 1
            elif macd_bear and di_bear and 50 <= adx[i] <= 95 and -100 <= ddif[i] <= -5 and lower[i] < ha_close < upper[i]:
                signal = "Type2"
                side = -1

        if signal is None:
            continue

        entry_bar = raw2[i + 1]
        entry_price = entry_bar.open
        sl = entry_price - FIXED_SL_TICKS * STRATEGY_TICK if side == 1 else entry_price + FIXED_SL_TICKS * STRATEGY_TICK
        tp = entry_price + FIXED_TP_TICKS * STRATEGY_TICK if side == 1 else entry_price - FIXED_TP_TICKS * STRATEGY_TICK
        pos = {
            "entry_bar": i,
            "entry_time": entry_bar.time,
            "entry": entry_price,
            "sl": sl,
            "tp": tp,
            "side": side,
            "trade_type": signal,
        }

    if pos is not None:
        exit_price = raw2[-1].close
        pnl = (exit_price - pos["entry"]) * pos["side"]
        trades.append(Trade(pos["entry_time"], raw2[-1].time, pos["side"], pos["entry"], exit_price, "eod", pnl, pos["trade_type"]))
        equity += pnl
        peak = max(peak, equity)
        max_dd = max(max_dd, peak - equity)

    gross_profit = sum(t.pnl for t in trades if t.pnl > 0)
    gross_loss = -sum(t.pnl for t in trades if t.pnl < 0)
    pf = gross_profit / gross_loss if gross_loss > 0 else float("inf")
    wins = sum(1 for t in trades if t.pnl > 0)
    counts = defaultdict(int)
    for t in trades:
        counts[t.trade_type] += 1
    return {
        "trades": len(trades),
        "net": equity,
        "pf": pf,
        "dd": max_dd,
        "win_rate": wins / len(trades) if trades else 0.0,
        "counts": counts,
    }


def fmt_window(window: tuple[int, int]) -> str:
    a, b = window
    return f"{a//60:02d}:{a%60:02d}-{b//60:02d}:{b%60:02d}"


def main():
    rows = read_mt5_csv(DATA_PATH)
    windows = [
        ("08:00", "11:30"),
        ("14:00", "20:00"),
        ("01:00", "04:00"),
        ("09:00", "12:00"),
        ("10:00", "13:00"),
        ("15:00", "20:00"),
    ]
    parsed = [(parse_hhmm(a), parse_hhmm(b)) for a, b in windows]
    results = []
    for combo_len in (1, 2, 3):
        for combo in itertools.combinations(parsed, combo_len):
            res = simulate(rows, list(combo), 0)
            if res["trades"] > 0:
                results.append((res["net"], -res["dd"], res["pf"], combo, res))
    results.sort(reverse=True)

    lines = [
        "# MT5 NAS100 Trade-Style Window Backtest",
        "",
        "- Source: `mt5/NAS100_M1_202601091955_202604220921.csv`",
        "- Basis: approximate local simulator using MT5 CQG defaults",
        "- Approximation notes:",
        "  - uses 2-minute bars aggregated from M1",
        "  - signals on internal Heiken Ashi bars",
        "  - entries at next raw 2-minute bar open",
        "  - fixed SL/TP, profit lock, and confirm exit approximated locally",
        "  - intended for window ranking, not as a substitute for MT5 Strategy Tester",
        "",
        "## Top Window Combos",
        "",
        "| Rank | Windows | Trades | Net Points | PF | Max DD | Win % | Type1 | Type2 | Type3 |",
        "|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]

    for idx, (_, _, _, combo, res) in enumerate(results[:12], start=1):
        win = " + ".join(fmt_window(x) for x in combo)
        lines.append(
            f"| {idx} | {win} | {res['trades']} | {res['net']:.2f} | {res['pf']:.2f} | {res['dd']:.2f} | "
            f"{res['win_rate']*100:.2f}% | {res['counts']['Type1']} | {res['counts']['Type2']} | {res['counts']['Type3']} |"
        )

    best = results[0]
    best_windows = " + ".join(fmt_window(x) for x in best[3])
    lines += [
        "",
        "## Recommendation",
        "",
        f"- Best combo by this approximate trade-style backtest: `{best_windows}`",
        f"- Trades: `{best[4]['trades']}`",
        f"- Net points: `{best[4]['net']:.2f}`",
        "- The practical daytime-only choice should still be compared against this result in MT5 Strategy Tester before locking final live defaults.",
    ]

    OUT_PATH.write_text("\n".join(lines) + "\n")
    print(f"Wrote {OUT_PATH}")
    print(f"Best windows: {best_windows} | trades={best[4]['trades']} net={best[4]['net']:.2f} pf={best[4]['pf']:.2f}")


if __name__ == "__main__":
    main()
