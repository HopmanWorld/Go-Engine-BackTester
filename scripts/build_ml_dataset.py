#!/usr/bin/env python3
"""Build ML-ready features and labels from exported 2-minute Heiken Ashi bars."""

from __future__ import annotations

import argparse
import csv
import math
import os
from collections import Counter, deque
from dataclasses import dataclass
from datetime import datetime
from typing import Deque, Dict, Iterable, List, Optional


FIELDNAMES = [
    "timestamp",
    "split",
    "regime",
    "walk_forward_test_year",
    "minute_sin",
    "minute_cos",
    "dow_sin",
    "dow_cos",
    "ha_body_pct_range",
    "ha_upper_wick_pct_range",
    "ha_lower_wick_pct_range",
    "ha_color",
    "trend_persistence",
    "log_return",
    "pct_return",
    "log_return_z_500",
    "log_return_z_1000",
    "volume_log",
    "volume_z_500",
    "volume_z_1000",
    "future_log_return",
    "label",
]


@dataclass
class PendingRow:
    fields: Dict[str, str]
    close: float


class RollingStats:
    def __init__(self, window: int) -> None:
        self.window = window
        self.values: Deque[float] = deque()
        self.total = 0.0
        self.total_sq = 0.0

    def push_zscore(self, value: float) -> float:
        self.values.append(value)
        self.total += value
        self.total_sq += value * value
        if len(self.values) > self.window:
            old = self.values.popleft()
            self.total -= old
            self.total_sq -= old * old
        if len(self.values) < 2:
            return 0.0
        mean = self.total / len(self.values)
        variance = max(0.0, self.total_sq / len(self.values) - mean * mean)
        std = math.sqrt(variance)
        if std == 0:
            return 0.0
        return (value - mean) / std


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", default="reports/nq_2015_2026_ha2m_research.csv")
    parser.add_argument("--output", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--report", default="reports/nq_2015_2026_ml_features_h5.md")
    parser.add_argument("--horizon-bars", type=int, default=5)
    parser.add_argument("--label-threshold", type=float, default=0.0005)
    parser.add_argument("--test-start", default="2024-01-01")
    parser.add_argument("--wf-start-year", type=int, default=2019)
    args = parser.parse_args()

    if args.horizon_bars < 1:
        raise SystemExit("--horizon-bars must be >= 1")
    if args.label_threshold < 0:
        raise SystemExit("--label-threshold must be >= 0")

    test_start = parse_date(args.test_start)
    stats = build_dataset(args, test_start)
    write_report(args, stats, test_start)
    print(f"Wrote {stats['rows']} ML rows to {args.output}")
    print(f"Report written to {args.report}")
    return 0


def build_dataset(args: argparse.Namespace, test_start: datetime) -> Dict[str, object]:
    ensure_parent(args.output)
    volume_500 = RollingStats(500)
    volume_1000 = RollingStats(1000)
    pending: Deque[PendingRow] = deque()
    label_counts: Counter[str] = Counter()
    split_counts: Counter[str] = Counter()
    regime_counts: Counter[str] = Counter()
    gap_count = 0
    rows_written = 0
    rows_read = 0
    first_ts: Optional[datetime] = None
    last_ts: Optional[datetime] = None
    previous_ts: Optional[datetime] = None

    with open(args.input, newline="") as src, open(args.output, "w", newline="") as dst:
        reader = csv.DictReader(src)
        writer = csv.DictWriter(dst, fieldnames=FIELDNAMES)
        writer.writeheader()

        for row in reader:
            rows_read += 1
            ts = parse_timestamp(row["timestamp"])
            if first_ts is None:
                first_ts = ts
            if previous_ts is not None and (ts - previous_ts).total_seconds() > 120:
                gap_count += 1
            previous_ts = ts
            last_ts = ts

            close = as_float(row["ha_close"])
            volume = as_float(row["volume"])
            high = as_float(row["ha_high"])
            low = as_float(row["ha_low"])
            upper_wick = as_float(row["ha_upper_wick"])
            lower_wick = as_float(row["ha_lower_wick"])
            range_size = max(high - low, 0.0)
            volume_log = math.log1p(max(volume, 0.0))

            split = "test" if ts >= test_start else "train"
            regime = regime_name(ts)
            fields = {
                "timestamp": row["timestamp"],
                "split": split,
                "regime": regime,
                "walk_forward_test_year": str(ts.year) if ts.year >= args.wf_start_year else "",
                "minute_sin": cyclical(ts.hour * 60 + ts.minute, 1440, math.sin),
                "minute_cos": cyclical(ts.hour * 60 + ts.minute, 1440, math.cos),
                "dow_sin": cyclical(ts.weekday(), 7, math.sin),
                "dow_cos": cyclical(ts.weekday(), 7, math.cos),
                "ha_body_pct_range": fmt(as_float(row["ha_body_pct_range"])),
                "ha_upper_wick_pct_range": fmt(safe_div(upper_wick, range_size)),
                "ha_lower_wick_pct_range": fmt(safe_div(lower_wick, range_size)),
                "ha_color": row["ha_color"],
                "trend_persistence": row["trend_persistence"],
                "log_return": row["log_return"],
                "pct_return": row["pct_return"],
                "log_return_z_500": row["log_return_z_500"],
                "log_return_z_1000": row["log_return_z_1000"],
                "volume_log": fmt(volume_log),
                "volume_z_500": fmt(volume_500.push_zscore(volume_log)),
                "volume_z_1000": fmt(volume_1000.push_zscore(volume_log)),
            }
            pending.append(PendingRow(fields=fields, close=close))
            if len(pending) <= args.horizon_bars:
                continue

            current = pending.popleft()
            future_log_return = 0.0
            if current.close > 0 and close > 0:
                future_log_return = math.log(close / current.close)
            label = classify(future_log_return, args.label_threshold)
            current.fields["future_log_return"] = fmt(future_log_return)
            current.fields["label"] = label
            writer.writerow(current.fields)

            rows_written += 1
            label_counts[label] += 1
            split_counts[current.fields["split"]] += 1
            regime_counts[current.fields["regime"]] += 1

    return {
        "input_rows": rows_read,
        "rows": rows_written,
        "discarded_tail_rows": len(pending),
        "first_ts": first_ts,
        "last_ts": last_ts,
        "gap_count": gap_count,
        "label_counts": label_counts,
        "split_counts": split_counts,
        "regime_counts": regime_counts,
    }


def write_report(args: argparse.Namespace, stats: Dict[str, object], test_start: datetime) -> None:
    ensure_parent(args.report)
    lines: List[str] = []
    lines.append("# NQ ML Feature Dataset")
    lines.append("")
    lines.append("## Scope")
    lines.append("")
    lines.append(f"- Input: {args.input}")
    lines.append(f"- Output: {args.output}")
    lines.append(f"- Horizon bars: {args.horizon_bars}")
    lines.append(f"- Label threshold: {args.label_threshold:.8f}")
    lines.append(f"- Train/test split: train before {test_start.date()}, test from {test_start.date()}")
    lines.append("- Raw absolute prices are intentionally excluded from feature columns.")
    lines.append("")
    lines.append("## Sanity")
    lines.append("")
    lines.append(f"- Input rows: {stats['input_rows']}")
    lines.append(f"- ML rows: {stats['rows']}")
    lines.append(f"- Discarded tail rows without future label: {stats['discarded_tail_rows']}")
    lines.append(f"- Coverage: {format_ts(stats['first_ts'])} to {format_ts(stats['last_ts'])}")
    lines.append(f"- Gaps greater than 2 minutes: {stats['gap_count']}")
    lines.append("")
    lines.append("## Label Distribution")
    lines.append("")
    lines.extend(counter_table(stats["label_counts"], "Label"))
    lines.append("")
    lines.append("## Split Distribution")
    lines.append("")
    lines.extend(counter_table(stats["split_counts"], "Split"))
    lines.append("")
    lines.append("## Regime Distribution")
    lines.append("")
    lines.extend(counter_table(stats["regime_counts"], "Regime"))
    lines.append("")
    with open(args.report, "w") as f:
        f.write("\n".join(lines))


def counter_table(counter: Counter[str], label: str) -> Iterable[str]:
    total = sum(counter.values())
    yield f"| {label} | Rows | Share |"
    yield "|---|---:|---:|"
    for key, count in sorted(counter.items()):
        share = safe_div(count, total) * 100
        yield f"| {key} | {count} | {share:.2f}% |"


def classify(future_log_return: float, threshold: float) -> str:
    if future_log_return >= threshold:
        return "1"
    if future_log_return <= -threshold:
        return "-1"
    return "0"


def regime_name(ts: datetime) -> str:
    if ts < datetime(2020, 1, 1):
        return "pre_covid"
    if ts < datetime(2021, 1, 1):
        return "covid_shock"
    if ts < datetime(2022, 1, 1):
        return "expansion_2021"
    if ts < datetime(2023, 1, 1):
        return "bear_2022"
    if ts < datetime(2024, 1, 1):
        return "recovery_2023"
    return "ai_high_vol_2024_2026"


def parse_timestamp(value: str) -> datetime:
    return datetime.strptime(value, "%Y-%m-%d %H:%M:%S")


def parse_date(value: str) -> datetime:
    return datetime.strptime(value, "%Y-%m-%d")


def as_float(value: str) -> float:
    if not value:
        return 0.0
    return float(value)


def cyclical(value: int, period: int, fn) -> str:
    return fmt(fn(2 * math.pi * value / period))


def safe_div(a: float, b: float) -> float:
    if b == 0:
        return 0.0
    return a / b


def fmt(value: float) -> str:
    return f"{value:.10f}"


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


def format_ts(value: object) -> str:
    if isinstance(value, datetime):
        return value.strftime("%Y-%m-%d %H:%M:%S")
    return "n/a"


if __name__ == "__main__":
    raise SystemExit(main())
