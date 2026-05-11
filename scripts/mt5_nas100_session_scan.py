#!/usr/bin/env python3
import csv
import itertools
import math
from collections import defaultdict
from dataclasses import dataclass
from datetime import datetime, timedelta
from pathlib import Path


DATA_PATH = Path("mt5/NAS100_M1_202601091955_202604220921.csv")
OUT_PATH = Path("reports/mt5_nas100_session_scan.md")


@dataclass
class Bar:
    time: datetime
    open: float
    high: float
    low: float
    close: float
    volume: float


def read_mt5_csv(path: Path) -> list[Bar]:
    rows: list[Bar] = []
    with path.open() as f:
        next(f)
        for line in f:
            parts = line.strip().split("\t")
            if len(parts) < 9:
                continue
            dt = datetime.strptime(parts[0] + " " + parts[1], "%Y.%m.%d %H:%M:%S")
            rows.append(
                Bar(
                    dt,
                    float(parts[2]),
                    float(parts[3]),
                    float(parts[4]),
                    float(parts[5]),
                    float(parts[6]),
                )
            )
    return rows


def aggregate_bars(rows: list[Bar], minutes: int = 2) -> list[Bar]:
    out: list[Bar] = []
    cur: Bar | None = None
    cur_bucket: datetime | None = None
    for row in rows:
        bucket = row.time.replace(minute=(row.time.minute // minutes) * minutes, second=0)
        if cur_bucket != bucket:
            if cur is not None:
                out.append(cur)
            cur_bucket = bucket
            cur = Bar(bucket, row.open, row.high, row.low, row.close, row.volume)
        else:
            assert cur is not None
            cur.high = max(cur.high, row.high)
            cur.low = min(cur.low, row.low)
            cur.close = row.close
            cur.volume += row.volume
    if cur is not None:
        out.append(cur)
    return out


def heiken_ashi(rows: list[Bar]) -> list[Bar]:
    out: list[Bar] = []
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
        if i - lag >= 0:
            adj.append(v + (v - values[i - lag]))
        else:
            adj.append(v)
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


def macd_diff(close: list[float], fast: int, slow: int, signal: int, zero_lag: bool = True) -> list[float]:
    ma = zlema if zero_lag else ema
    fast_ma = ma(close, fast)
    slow_ma = ma(close, slow)
    macd = [a - b for a, b in zip(fast_ma, slow_ma)]
    signal_ma = ma(macd, signal)
    return [a - b for a, b in zip(macd, signal_ma)]


def bollinger(close: list[float], period: int = 40, dev: float = 2.1):
    upper, mid, lower, width, width_sma, expanding = [], [], [], [], [], []
    for i in range(len(close)):
        m = sma_at(close, i, period)
        sd = stdev_at(close, i, period, m)
        u = m + dev * sd
        l = m - dev * sd
        w = u - l
        upper.append(u)
        mid.append(m)
        lower.append(l)
        width.append(w)
    for i in range(len(close)):
        ws = sma_at(width, i, 40)
        width_sma.append(ws)
        expanding.append(i < 40 or width[i] > ws)
    return upper, mid, lower, width, width_sma, expanding


def dmi_adx(high: list[float], low: list[float], close: list[float], period: int = 2):
    tr = [high[0] - low[0]]
    plus_dm = [0.0]
    minus_dm = [0.0]
    for i in range(1, len(close)):
        up_move = high[i] - high[i - 1]
        down_move = low[i - 1] - low[i]
        plus_dm.append(up_move if up_move > down_move and up_move > 0 else 0.0)
        minus_dm.append(down_move if down_move > up_move and down_move > 0 else 0.0)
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


def build_signals(rows: list[Bar], session_windows: list[tuple[int, int]], session_offset_min: int = 0):
    ha = heiken_ashi(aggregate_bars(rows, 2))
    close = [x.close for x in ha]
    high = [x.high for x in ha]
    low = [x.low for x in ha]

    upper, middle, lower, width, width_sma, expanding = bollinger(close, 40, 2.1)
    di_plus, di_minus, adx, ddif = dmi_adx(high, low, close, 2)
    macd4 = macd_diff(close, 3, 45, 2, True)
    macd6 = macd_diff(close, 2, 12, 2, True)

    counts = defaultdict(int)
    quality = defaultdict(float)

    for i in range(200, len(ha)):
        shifted = ha[i].time + timedelta(minutes=session_offset_min)
        minute = shifted.hour * 60 + shifted.minute
        if not any(in_window(minute, a, b) for a, b in session_windows):
            continue

        if width[i] < 14 or width[i] > 1200:
            continue

        macd_bull = macd4[i] > 0 and macd6[i] > 0
        macd_bear = macd4[i] < 0 and macd6[i] < 0
        di_bull = di_plus[i] > di_minus[i]
        di_bear = di_minus[i] > di_plus[i]
        ha_close = close[i]

        # Type 1
        if macd_bull and di_bull and 60 <= adx[i] <= 95 and 25 <= ddif[i] <= 70 and ha_close > upper[i]:
            counts["type1_long"] += 1
            quality["type1_long"] += width[i]
        elif macd_bear and di_bear and 60 <= adx[i] <= 95 and -70 <= ddif[i] <= -25 and ha_close < lower[i]:
            counts["type1_short"] += 1
            quality["type1_short"] += width[i]

        # Type 3, BB expansion relaxed for MT5 defaults
        cross_above = ha_close > middle[i] and close[i - 1] <= middle[i - 1]
        cross_below = ha_close < middle[i] and close[i - 1] >= middle[i - 1]
        if macd_bull and di_bull and 20 <= adx[i] <= 99 and ddif[i] == 40 and cross_above and lower[i] < ha_close < upper[i]:
            counts["type3_long"] += 1
            quality["type3_long"] += abs(ddif[i]) + width[i]
        elif macd_bear and di_bear and 20 <= adx[i] <= 99 and ddif[i] == -40 and cross_below and lower[i] < ha_close < upper[i]:
            counts["type3_short"] += 1
            quality["type3_short"] += abs(ddif[i]) + width[i]

        # Type 2
        if macd_bull and di_bull and 50 <= adx[i] <= 95 and 5 <= ddif[i] <= 100 and lower[i] < ha_close < upper[i]:
            counts["type2_long"] += 1
            quality["type2_long"] += abs(ddif[i]) + width[i]
        elif macd_bear and di_bear and 50 <= adx[i] <= 95 and -100 <= ddif[i] <= -5 and lower[i] < ha_close < upper[i]:
            counts["type2_short"] += 1
            quality["type2_short"] += abs(ddif[i]) + width[i]

    total = sum(counts.values())
    total_quality = sum(quality.values())
    return total, counts, total_quality


def build_signal_events(rows: list[Bar], session_offset_min: int = 0):
    ha = heiken_ashi(aggregate_bars(rows, 2))
    close = [x.close for x in ha]
    high = [x.high for x in ha]
    low = [x.low for x in ha]

    upper, middle, lower, width, width_sma, expanding = bollinger(close, 40, 2.1)
    di_plus, di_minus, adx, ddif = dmi_adx(high, low, close, 2)
    macd4 = macd_diff(close, 3, 45, 2, True)
    macd6 = macd_diff(close, 2, 12, 2, True)

    events = []
    for i in range(200, len(ha)):
        shifted = ha[i].time + timedelta(minutes=session_offset_min)
        minute = shifted.hour * 60 + shifted.minute

        if not (14 <= width[i] <= 1200):
            continue

        macd_bull = macd4[i] > 0 and macd6[i] > 0
        macd_bear = macd4[i] < 0 and macd6[i] < 0
        di_bull = di_plus[i] > di_minus[i]
        di_bear = di_minus[i] > di_plus[i]
        ha_close = close[i]

        counts = defaultdict(int)
        quality = defaultdict(float)

        if macd_bull and di_bull and 60 <= adx[i] <= 95 and 25 <= ddif[i] <= 70 and ha_close > upper[i]:
            counts["type1_long"] += 1
            quality["type1_long"] += width[i]
        elif macd_bear and di_bear and 60 <= adx[i] <= 95 and -70 <= ddif[i] <= -25 and ha_close < lower[i]:
            counts["type1_short"] += 1
            quality["type1_short"] += width[i]

        cross_above = ha_close > middle[i] and close[i - 1] <= middle[i - 1]
        cross_below = ha_close < middle[i] and close[i - 1] >= middle[i - 1]
        if macd_bull and di_bull and 20 <= adx[i] <= 99 and ddif[i] == 40 and cross_above and lower[i] < ha_close < upper[i]:
            counts["type3_long"] += 1
            quality["type3_long"] += abs(ddif[i]) + width[i]
        elif macd_bear and di_bear and 20 <= adx[i] <= 99 and ddif[i] == -40 and cross_below and lower[i] < ha_close < upper[i]:
            counts["type3_short"] += 1
            quality["type3_short"] += abs(ddif[i]) + width[i]

        if macd_bull and di_bull and 50 <= adx[i] <= 95 and 5 <= ddif[i] <= 100 and lower[i] < ha_close < upper[i]:
            counts["type2_long"] += 1
            quality["type2_long"] += abs(ddif[i]) + width[i]
        elif macd_bear and di_bear and 50 <= adx[i] <= 95 and -100 <= ddif[i] <= -5 and lower[i] < ha_close < upper[i]:
            counts["type2_short"] += 1
            quality["type2_short"] += abs(ddif[i]) + width[i]

        total = sum(counts.values())
        total_quality = sum(quality.values())
        if total > 0:
            events.append((minute, dict(counts), total, total_quality))
    return events


def evaluate_windows(events, session_windows: list[tuple[int, int]]):
    counts = defaultdict(int)
    quality = 0.0
    total = 0
    for minute, event_counts, event_total, event_quality in events:
        if not any(in_window(minute, a, b) for a, b in session_windows):
            continue
        total += event_total
        quality += event_quality
        for k, v in event_counts.items():
            counts[k] += v
    return total, counts, quality


def fmt_window(window: tuple[int, int]) -> str:
    a, b = window
    return f"{a//60:02d}:{a%60:02d}-{b//60:02d}:{b%60:02d}"


def main():
    rows = read_mt5_csv(DATA_PATH)
    windows = [
        ("08:00", "10:00"),
        ("08:00", "11:30"),
        ("09:00", "12:00"),
        ("10:00", "13:00"),
        ("14:00", "17:00"),
        ("14:00", "18:00"),
        ("14:00", "20:00"),
        ("15:00", "20:00"),
        ("16:00", "20:00"),
        ("01:00", "04:00"),
    ]
    parsed = [(parse_hhmm(a), parse_hhmm(b)) for a, b in windows]

    events = build_signal_events(rows, 0)
    results = []
    for combo_len in (1, 2):
        for combo in itertools.combinations(parsed, combo_len):
            total, counts, quality = evaluate_windows(events, list(combo))
            results.append((quality, total, combo, counts))

    results.sort(reverse=True, key=lambda x: (x[0], x[1]))

    lines = [
        "# MT5 NAS100 Exact Session Scan",
        "",
        f"- Source: `{DATA_PATH}`",
        "- Engine basis: 2-minute HA + CQG entry logic proxy using current MT5 defaults",
        "- Session offset used in scan: `0` minutes",
        "",
        "## Top Session Window Combos",
        "",
        "| Rank | Windows | Total Signals | Quality Score | Type1 | Type2 | Type3 |",
        "|---:|---|---:|---:|---|---|---|",
    ]

    for idx, (quality, total, combo, counts) in enumerate(results[:12], start=1):
        win = " + ".join(fmt_window(x) for x in combo)
        t1 = counts["type1_long"] + counts["type1_short"]
        t2 = counts["type2_long"] + counts["type2_short"]
        t3 = counts["type3_long"] + counts["type3_short"]
        lines.append(f"| {idx} | {win} | {total} | {quality:.2f} | {t1} | {t2} | {t3} |")

    best = results[0]
    best_windows = " + ".join(fmt_window(x) for x in best[2])
    lines += [
        "",
        "## Recommendation",
        "",
        f"- Best exact combo from this scan: `{best_windows}`",
        f"- Total signals: `{best[1]}`",
        "- This is a signal-generation scan, not a full trade PnL backtest, so it should guide session choice rather than replace Strategy Tester validation.",
    ]

    OUT_PATH.write_text("\n".join(lines) + "\n")
    print(f"Wrote {OUT_PATH}")
    print(f"Best windows: {best_windows} | signals={best[1]} quality={best[0]:.2f}")


if __name__ == "__main__":
    main()
