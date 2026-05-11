#!/usr/bin/env python3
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


def read_mt5_csv(path: Path):
    rows = []
    with path.open() as f:
        next(f)
        for line in f:
            p = line.strip().split("\t")
            if len(p) < 9:
                continue
            rows.append(
                Bar(
                    datetime.strptime(p[0] + " " + p[1], "%Y.%m.%d %H:%M:%S"),
                    float(p[2]), float(p[3]), float(p[4]), float(p[5]), float(p[6]),
                )
            )
    return rows


def aggregate(rows, minutes=2):
    out = []
    cur = None
    bucket = None
    for row in rows:
        b = row.time.replace(minute=(row.time.minute // minutes) * minutes, second=0)
        if b != bucket:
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


def heiken(rows):
    out = []
    for i, r in enumerate(rows):
        hc = (r.open + r.high + r.low + r.close) / 4.0
        ho = (r.open + r.close) / 2.0 if i == 0 else (out[-1].open + out[-1].close) / 2.0
        out.append(Bar(r.time, ho, max(r.high, ho, hc), min(r.low, ho, hc), hc, r.volume))
    return out


def ema(vals, period):
    if period <= 1:
        return vals[:]
    a = 2.0 / (period + 1.0)
    out = [vals[0]]
    for v in vals[1:]:
        out.append(a * v + (1.0 - a) * out[-1])
    return out


def zlema(vals, period):
    if period <= 1:
        return vals[:]
    lag = (period - 1) // 2
    adj = [v + (v - vals[i - lag]) if i - lag >= 0 else v for i, v in enumerate(vals)]
    return ema(adj, period)


def rma(vals, period):
    if period <= 1:
        return vals[:]
    a = 1.0 / period
    out = [vals[0]]
    for v in vals[1:]:
        out.append(a * v + (1.0 - a) * out[-1])
    return out


def sma_at(vals, i, period):
    s = max(0, i - period + 1)
    seg = vals[s : i + 1]
    return sum(seg) / len(seg)


def sd_at(vals, i, period, mean):
    s = max(0, i - period + 1)
    seg = vals[s : i + 1]
    return math.sqrt(sum((x - mean) ** 2 for x in seg) / len(seg))


def macd_diff(close, fast, slow, signal):
    fast_ma = zlema(close, fast)
    slow_ma = zlema(close, slow)
    macd = [a - b for a, b in zip(fast_ma, slow_ma)]
    sig = zlema(macd, signal)
    return [a - b for a, b in zip(macd, sig)]


def build_engine(rows):
    raw2 = aggregate(rows, 2)
    ha = heiken(raw2)
    close = [x.close for x in ha]
    high = [x.high for x in ha]
    low = [x.low for x in ha]

    upper, middle, lower, width = [], [], [], []
    for i in range(len(close)):
        m = sma_at(close, i, 40)
        sd = sd_at(close, i, 40, m)
        u = m + 2.1 * sd
        l = m - 2.1 * sd
        upper.append(u)
        middle.append(m)
        lower.append(l)
        width.append(u - l)

    tr = [high[0] - low[0]]
    plus_dm = [0.0]
    minus_dm = [0.0]
    for i in range(1, len(close)):
        up = high[i] - high[i - 1]
        down = low[i - 1] - low[i]
        plus_dm.append(up if up > down and up > 0 else 0.0)
        minus_dm.append(down if down > up and down > 0 else 0.0)
        tr.append(max(high[i] - low[i], abs(high[i] - close[i - 1]), abs(low[i] - close[i - 1])))
    tr_rma = rma(tr, 2)
    plus_rma = rma(plus_dm, 2)
    minus_rma = rma(minus_dm, 2)
    di_plus, di_minus, dx = [], [], []
    for i in range(len(close)):
        dp = 0.0 if tr_rma[i] == 0 else 100.0 * plus_rma[i] / tr_rma[i]
        dm = 0.0 if tr_rma[i] == 0 else 100.0 * minus_rma[i] / tr_rma[i]
        di_plus.append(dp)
        di_minus.append(dm)
        denom = dp + dm
        dx.append(0.0 if denom == 0 else 100.0 * abs(dp - dm) / denom)
    adx = rma(dx, 2)
    ddif = [a - b for a, b in zip(di_plus, di_minus)]

    return {
        "raw2": raw2,
        "ha": ha,
        "upper": upper,
        "middle": middle,
        "lower": lower,
        "width": width,
        "di_plus": di_plus,
        "di_minus": di_minus,
        "adx": adx,
        "ddif": ddif,
        "entry4": macd_diff(close, 3, 45, 2),
        "entry6": macd_diff(close, 2, 12, 2),
        "exit17": macd_diff(close, 2, 7, 2),
        "exit22": macd_diff(close, 3, 4, 3),
        "close": close,
    }


def parse_hhmm(s):
    hh, mm = s.split(":")
    return int(hh) * 60 + int(mm)


def in_window(minute, start, end):
    if start <= end:
        return start <= minute <= end
    return minute >= start or minute <= end


def simulate(engine, windows):
    raw2 = engine["raw2"]
    ha = engine["ha"]
    upper = engine["upper"]
    middle = engine["middle"]
    lower = engine["lower"]
    width = engine["width"]
    di_plus = engine["di_plus"]
    di_minus = engine["di_minus"]
    adx = engine["adx"]
    ddif = engine["ddif"]
    entry4 = engine["entry4"]
    entry6 = engine["entry6"]
    exit17 = engine["exit17"]
    exit22 = engine["exit22"]
    close = engine["close"]

    pos = None
    net = 0.0
    peak = 0.0
    max_dd = 0.0
    trades = 0
    wins = 0
    by_type = defaultdict(int)
    last_exit_time = None

    for i in range(200, len(ha) - 1):
        if pos is not None:
            raw = raw2[i + 1]
            bars_open = i - pos["entry_bar"]
            if pos["side"] == 1:
                if raw.low <= pos["sl"]:
                    pnl = pos["sl"] - pos["entry"]
                    net += pnl
                    peak = max(peak, net)
                    max_dd = max(max_dd, peak - net)
                    trades += 1
                    wins += 1 if pnl > 0 else 0
                    by_type[pos["type"]] += 1
                    last_exit_time = raw.time
                    pos = None
                    continue
                if raw.high >= pos["tp"]:
                    pnl = pos["tp"] - pos["entry"]
                    net += pnl
                    peak = max(peak, net)
                    max_dd = max(max_dd, peak - net)
                    trades += 1
                    wins += 1 if pnl > 0 else 0
                    by_type[pos["type"]] += 1
                    last_exit_time = raw.time
                    pos = None
                    continue
            else:
                if raw.high >= pos["sl"]:
                    pnl = pos["entry"] - pos["sl"]
                    net += pnl
                    peak = max(peak, net)
                    max_dd = max(max_dd, peak - net)
                    trades += 1
                    wins += 1 if pnl > 0 else 0
                    by_type[pos["type"]] += 1
                    last_exit_time = raw.time
                    pos = None
                    continue
                if raw.low <= pos["tp"]:
                    pnl = pos["entry"] - pos["tp"]
                    net += pnl
                    peak = max(peak, net)
                    max_dd = max(max_dd, peak - net)
                    trades += 1
                    wins += 1 if pnl > 0 else 0
                    by_type[pos["type"]] += 1
                    last_exit_time = raw.time
                    pos = None
                    continue
            c = raw2[i].close
            open_ticks = ((c - pos["entry"]) if pos["side"] == 1 else (pos["entry"] - c)) / STRATEGY_TICK
            if bars_open >= MIN_BARS_BEFORE_PROFIT_LOCK and open_ticks >= PROFIT_LOCK_TRIGGER_TICKS:
                new_sl = pos["entry"] + PROFIT_LOCK_TICKS * STRATEGY_TICK if pos["side"] == 1 else pos["entry"] - PROFIT_LOCK_TICKS * STRATEGY_TICK
                pos["sl"] = max(pos["sl"], new_sl) if pos["side"] == 1 else min(pos["sl"], new_sl)
            if bars_open >= MIN_BARS_BEFORE_CONFIRM and open_ticks >= MIN_PROFIT_TICKS_CONFIRM:
                sig = 0
                if pos["side"] == 1:
                    sig += entry4[i] < 0
                    sig += entry6[i] < 0
                    sig += exit17[i] < 0
                    sig += exit22[i] < 0
                else:
                    sig += entry4[i] > 0
                    sig += entry6[i] > 0
                    sig += exit17[i] > 0
                    sig += exit22[i] > 0
                if sig >= 2:
                    pnl = (raw2[i].close - pos["entry"]) * pos["side"]
                    net += pnl
                    peak = max(peak, net)
                    max_dd = max(max_dd, peak - net)
                    trades += 1
                    wins += 1 if pnl > 0 else 0
                    by_type[pos["type"]] += 1
                    last_exit_time = raw2[i].time
                    pos = None
                    continue

        if pos is not None:
            continue

        minute = ha[i].time.hour * 60 + ha[i].time.minute
        if not any(in_window(minute, a, b) for a, b in windows):
            continue
        if last_exit_time and ha[i].time < last_exit_time + timedelta(minutes=1):
            continue
        if not (14 <= width[i] <= 1200):
            continue

        macd_bull = entry4[i] > 0 and entry6[i] > 0
        macd_bear = entry4[i] < 0 and entry6[i] < 0
        di_bull = di_plus[i] > di_minus[i]
        di_bear = di_minus[i] > di_plus[i]
        hc = close[i]
        signal = None
        side = 0

        if macd_bull and di_bull and 60 <= adx[i] <= 95 and 25 <= ddif[i] <= 70 and hc > upper[i]:
            signal = "Type1"; side = 1
        elif macd_bear and di_bear and 60 <= adx[i] <= 95 and -70 <= ddif[i] <= -25 and hc < lower[i]:
            signal = "Type1"; side = -1
        else:
            cross_above = hc > middle[i] and close[i - 1] <= middle[i - 1]
            cross_below = hc < middle[i] and close[i - 1] >= middle[i - 1]
            if macd_bull and di_bull and 20 <= adx[i] <= 99 and lower[i] < hc < upper[i] and cross_above:
                signal = "Type3"; side = 1
            elif macd_bear and di_bear and 20 <= adx[i] <= 99 and lower[i] < hc < upper[i] and cross_below:
                signal = "Type3"; side = -1
            elif macd_bull and di_bull and 50 <= adx[i] <= 95 and 5 <= ddif[i] <= 100 and lower[i] < hc < upper[i]:
                signal = "Type2"; side = 1
            elif macd_bear and di_bear and 50 <= adx[i] <= 95 and -100 <= ddif[i] <= -5 and lower[i] < hc < upper[i]:
                signal = "Type2"; side = -1

        if signal is None:
            continue

        entry = raw2[i + 1].open
        sl = entry - FIXED_SL_TICKS * STRATEGY_TICK if side == 1 else entry + FIXED_SL_TICKS * STRATEGY_TICK
        tp = entry + FIXED_TP_TICKS * STRATEGY_TICK if side == 1 else entry - FIXED_TP_TICKS * STRATEGY_TICK
        pos = {"entry_bar": i, "entry": entry, "sl": sl, "tp": tp, "side": side, "type": signal}

    gross_profit = max(net + max_dd, 0)  # placeholder not used directly
    return {
        "trades": trades,
        "net": net,
        "dd": max_dd,
        "win_rate": wins / trades if trades else 0.0,
        "by_type": by_type,
    }


def fmt_window(w):
    a, b = w
    return f"{a//60:02d}:{a%60:02d}-{b//60:02d}:{b%60:02d}"


def main():
    rows = read_mt5_csv(DATA_PATH)
    engine = build_engine(rows)
    candidates = {
        "Overnight+US": [("01:00", "04:00"), ("14:00", "20:00")],
        "London+US": [("08:00", "11:30"), ("14:00", "20:00")],
        "LateLondon+US": [("10:00", "13:00"), ("14:00", "20:00")],
        "MidLondon+US": [("09:00", "12:00"), ("14:00", "20:00")],
        "USOnly": [("14:00", "20:00")],
        "LondonOnly": [("08:00", "11:30")],
        "OvernightOnly": [("01:00", "04:00")],
    }
    results = []
    for name, wins in candidates.items():
        parsed = [(parse_hhmm(a), parse_hhmm(b)) for a, b in wins]
        res = simulate(engine, parsed)
        results.append((res["net"], -res["dd"], res["trades"], name, wins, res))
    results.sort(reverse=True)

    lines = [
        "# MT5 NAS100 Trade-Style Window Backtest",
        "",
        "- Source: `mt5/NAS100_M1_202601091955_202604220921.csv`",
        "- Basis: approximate local simulator using MT5 CQG defaults",
        "- Scope: practical candidate windows chosen from the exact signal scan",
        "",
        "| Rank | Profile | Windows | Trades | Net Points | Max DD | Win % | Type1 | Type2 | Type3 |",
        "|---:|---|---|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for idx, (_, _, _, name, wins, res) in enumerate(results, start=1):
        lines.append(
            f"| {idx} | {name} | {' + '.join(f'{a}-{b}' for a,b in wins)} | {res['trades']} | {res['net']:.2f} | "
            f"{res['dd']:.2f} | {res['win_rate']*100:.2f}% | {res['by_type']['Type1']} | {res['by_type']['Type2']} | {res['by_type']['Type3']} |"
        )
    best = results[0]
    lines += [
        "",
        "## Recommendation",
        "",
        f"- Best profile from this approximate trade-style backtest: `{best[3]}`",
        f"- Windows: `{' + '.join(f'{a}-{b}' for a,b in best[4])}`",
        "- Use this as a short-list result, then verify in MT5 Strategy Tester before finalizing defaults.",
    ]
    OUT_PATH.write_text("\n".join(lines) + "\n")
    print(f"Wrote {OUT_PATH}")
    print(f"Best profile: {best[3]} net={best[5]['net']:.2f} trades={best[5]['trades']} dd={best[5]['dd']:.2f}")


if __name__ == "__main__":
    main()
