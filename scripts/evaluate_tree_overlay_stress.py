#!/usr/bin/env python3
"""Stress-test a selected tree ML soft overlay by year and market regime."""

from __future__ import annotations

import argparse
import csv
import os
from dataclasses import dataclass
from datetime import datetime, timedelta
from typing import Dict, Iterable, List, Set, Tuple

import joblib
import numpy as np


EXCLUDED = {
    "timestamp",
    "split",
    "regime",
    "walk_forward_test_year",
    "future_log_return",
    "label",
}
ID_TO_LABEL = {0: "-1", 1: "0", 2: "1"}


@dataclass
class Prediction:
    label: str
    confidence: float
    split: str
    regime: str


@dataclass
class Trade:
    direction: str
    entry_time: datetime
    pnl: float


@dataclass
class Overlay:
    name: str
    threshold: float
    aligned_mult: float
    neutral_mult: float
    contrary_mult: float
    normalize: bool


@dataclass
class Stats:
    group: str
    period: str
    baseline_trades: int = 0
    baseline_net: float = 0.0
    baseline_peak: float = 0.0
    baseline_dd: float = 0.0
    baseline_gross_win: float = 0.0
    baseline_gross_loss: float = 0.0
    baseline_wins: int = 0
    overlay_trades: int = 0
    overlay_net_raw: float = 0.0
    overlay_peak_raw: float = 0.0
    overlay_dd_raw: float = 0.0
    overlay_gross_win_raw: float = 0.0
    overlay_gross_loss_raw: float = 0.0
    overlay_wins: int = 0
    exposure_sum: float = 0.0
    aligned: int = 0
    neutral: int = 0
    contrary: int = 0
    missing: int = 0

    def add(self, trade: Trade, multiplier: float, relation: str) -> None:
        self.baseline_trades += 1
        self.baseline_net += trade.pnl
        if trade.pnl >= 0:
            self.baseline_wins += 1
            self.baseline_gross_win += trade.pnl
        else:
            self.baseline_gross_loss += -trade.pnl
        if self.baseline_net > self.baseline_peak:
            self.baseline_peak = self.baseline_net
        self.baseline_dd = max(self.baseline_dd, self.baseline_peak - self.baseline_net)

        adjusted = trade.pnl * multiplier
        self.overlay_trades += 1
        self.overlay_net_raw += adjusted
        self.exposure_sum += multiplier
        if adjusted >= 0:
            self.overlay_wins += 1
            self.overlay_gross_win_raw += adjusted
        else:
            self.overlay_gross_loss_raw += -adjusted
        if self.overlay_net_raw > self.overlay_peak_raw:
            self.overlay_peak_raw = self.overlay_net_raw
        self.overlay_dd_raw = max(self.overlay_dd_raw, self.overlay_peak_raw - self.overlay_net_raw)

        if relation == "aligned":
            self.aligned += 1
        elif relation == "neutral":
            self.neutral += 1
        elif relation == "contrary":
            self.contrary += 1
        else:
            self.missing += 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--features", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--trades", default="reports/nq_databento_default_trades.csv")
    parser.add_argument("--model", default="reports/nq_tree_baseline.joblib")
    parser.add_argument("--report", default="reports/nq_tree_overlay_stress.md")
    parser.add_argument("--csv-out", default="reports/nq_tree_overlay_stress.csv")
    parser.add_argument("--signal-lag-minutes", type=int, default=2)
    parser.add_argument("--threshold", type=float, default=0.40)
    parser.add_argument("--aligned-mult", type=float, default=1.5)
    parser.add_argument("--neutral-mult", type=float, default=1.0)
    parser.add_argument("--contrary-mult", type=float, default=0.25)
    parser.add_argument("--normalize", action="store_true", default=True)
    parser.add_argument("--chunk-size", type=int, default=100_000)
    args = parser.parse_args()

    overlay = Overlay(
        name="quality_tilt_balanced_normalized",
        threshold=args.threshold,
        aligned_mult=args.aligned_mult,
        neutral_mult=args.neutral_mult,
        contrary_mult=args.contrary_mult,
        normalize=args.normalize,
    )
    trades = load_trades(args.trades)
    needed = needed_signal_timestamps(trades, args.signal_lag_minutes)
    model = joblib.load(args.model)
    predictions = predict_needed_rows(args.features, model, needed, args.chunk_size)
    yearly, regimes = evaluate(trades, predictions, args.signal_lag_minutes, overlay)

    ensure_parent(args.report)
    with open(args.report, "w") as f:
        f.write(build_report(args, overlay, yearly, regimes, len(trades), len(predictions), len(needed)))
    write_csv(args.csv_out, yearly + regimes)

    full = next((s for s in regimes if s.period == "Full Dataset"), None)
    if full:
        print(f"Overlay stress report written to {args.report}")
        print(f"Overlay stress csv written to {args.csv_out}")
        print(
            f"Full normalized overlay net=${overlay_net(full):.2f} vs baseline=${full.baseline_net:.2f} "
            f"pf={overlay_pf(full):.2f} dd=${overlay_dd(full):.2f}"
        )
    return 0


def load_trades(path: str) -> List[Trade]:
    trades: List[Trade] = []
    with open(path, newline="") as f:
        reader = csv.DictReader(f)
        for row in reader:
            trades.append(
                Trade(
                    direction=row["direction"],
                    entry_time=datetime.strptime(row["entry_time"], "%Y-%m-%d %H:%M:%S"),
                    pnl=float(row["pnl"]),
                )
            )
    return trades


def needed_signal_timestamps(trades: Iterable[Trade], lag_minutes: int) -> Set[str]:
    lag = timedelta(minutes=lag_minutes)
    return {(trade.entry_time - lag).strftime("%Y-%m-%d %H:%M:%S") for trade in trades}


def predict_needed_rows(path: str, model, needed: Set[str], chunk_size: int) -> Dict[str, Prediction]:
    predictions: Dict[str, Prediction] = {}
    with open(path, newline="") as f:
        reader = csv.DictReader(f)
        feature_names = [name for name in reader.fieldnames or [] if name not in EXCLUDED]
        rows: List[List[float]] = []
        meta: List[Tuple[str, str, str]] = []
        for row in reader:
            ts = row["timestamp"]
            if ts not in needed:
                continue
            rows.append([float(row[name] or 0) for name in feature_names])
            meta.append((ts, row["split"], row["regime"]))
            if len(rows) >= chunk_size:
                flush_predictions(model, rows, meta, predictions)
                rows, meta = [], []
        if rows:
            flush_predictions(model, rows, meta, predictions)
    return predictions


def flush_predictions(model, rows: List[List[float]], meta: List[Tuple[str, str, str]], out: Dict[str, Prediction]) -> None:
    x = np.asarray(rows, dtype=np.float32)
    prob = model.predict_proba(x)
    pred = np.argmax(prob, axis=1)
    conf = np.max(prob, axis=1)
    for (ts, split, regime), pred_id, confidence in zip(meta, pred, conf):
        out[ts] = Prediction(label=ID_TO_LABEL[int(pred_id)], confidence=float(confidence), split=split, regime=regime)


def evaluate(trades: List[Trade], predictions: Dict[str, Prediction], lag_minutes: int, overlay: Overlay) -> Tuple[List[Stats], List[Stats]]:
    yearly: Dict[str, Stats] = {}
    regimes: Dict[str, Stats] = {}
    lag = timedelta(minutes=lag_minutes)
    for trade in trades:
        key = (trade.entry_time - lag).strftime("%Y-%m-%d %H:%M:%S")
        pred = predictions.get(key)
        relation = relation_to_trade(trade, pred)
        multiplier = multiplier_for(overlay, relation, pred)
        year = str(trade.entry_time.year)
        regime = regime_name(trade.entry_time)
        yearly.setdefault(year, Stats(group="year", period=year)).add(trade, multiplier, relation)
        regimes.setdefault(regime, Stats(group="regime", period=regime)).add(trade, multiplier, relation)
        regimes.setdefault("Full Dataset", Stats(group="regime", period="Full Dataset")).add(trade, multiplier, relation)
    return sorted(yearly.values(), key=lambda s: s.period), sort_regimes(regimes.values())


def relation_to_trade(trade: Trade, pred: Prediction | None) -> str:
    if pred is None:
        return "missing"
    if pred.label == "0":
        return "neutral"
    if pred.label == trade.direction:
        return "aligned"
    return "contrary"


def multiplier_for(overlay: Overlay, relation: str, pred: Prediction | None) -> float:
    if pred is None or pred.confidence < overlay.threshold:
        return 1.0
    if relation == "aligned":
        return overlay.aligned_mult
    if relation == "neutral":
        return overlay.neutral_mult
    if relation == "contrary":
        return overlay.contrary_mult
    return 1.0


def regime_name(ts: datetime) -> str:
    if ts < datetime(2020, 1, 1):
        return "Pre-COVID / Baseline"
    if ts < datetime(2021, 1, 1):
        return "COVID Shock"
    if ts < datetime(2022, 1, 1):
        return "2021 Expansion"
    if ts < datetime(2023, 1, 1):
        return "2022 Bear / Rate Shock"
    if ts < datetime(2024, 1, 1):
        return "2023 Recovery"
    return "2024-2026 AI / High Volatility"


def sort_regimes(stats: Iterable[Stats]) -> List[Stats]:
    order = {
        "Pre-COVID / Baseline": 0,
        "COVID Shock": 1,
        "2021 Expansion": 2,
        "2022 Bear / Rate Shock": 3,
        "2023 Recovery": 4,
        "2024-2026 AI / High Volatility": 5,
        "Full Dataset": 6,
    }
    return sorted(stats, key=lambda s: order.get(s.period, 99))


def build_report(args, overlay: Overlay, yearly: List[Stats], regimes: List[Stats], trade_count: int, matched: int, needed: int) -> str:
    lines: List[str] = []
    lines.append("# NQ Tree Overlay Stress Report")
    lines.append("")
    lines.append("## Scope")
    lines.append("")
    lines.append(f"- Overlay: {overlay.name}")
    lines.append(f"- Threshold: {overlay.threshold:.2f}")
    lines.append(f"- Multipliers: aligned {overlay.aligned_mult:.2f}, neutral {overlay.neutral_mult:.2f}, contrary {overlay.contrary_mult:.2f}")
    lines.append("- Normalization: per-period average exposure rescaled to 1.0x")
    lines.append(f"- Signal timestamp: entry time minus {args.signal_lag_minutes} minutes")
    lines.append(f"- Strategy trades: {trade_count}")
    lines.append(f"- Needed signal rows: {needed}")
    lines.append(f"- Matched prediction rows: {matched}")
    lines.append("")
    lines.append("## Yearly Stress")
    lines.append("")
    lines.extend(table(yearly))
    lines.append("")
    lines.append("## Regime Stress")
    lines.append("")
    lines.extend(table(regimes))
    lines.append("")
    return "\n".join(lines)


def table(stats: List[Stats]) -> List[str]:
    lines = [
        "| Period | Trades | Base Net | Overlay Net | Net Delta | Base PF | Overlay PF | Base DD | Overlay DD | Base Avg | Overlay Avg | Avg Exposure | Aligned | Neutral | Contrary |",
        "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for stat in stats:
        lines.append(
            f"| {stat.period} | {stat.baseline_trades} | ${stat.baseline_net:.2f} | ${overlay_net(stat):.2f} | "
            f"${overlay_net(stat) - stat.baseline_net:.2f} | {baseline_pf(stat):.2f} | {overlay_pf(stat):.2f} | "
            f"${stat.baseline_dd:.2f} | ${overlay_dd(stat):.2f} | ${safe_div(stat.baseline_net, stat.baseline_trades):.2f} | "
            f"${safe_div(overlay_net(stat), stat.overlay_trades):.2f} | {avg_exposure(stat):.3f} | "
            f"{stat.aligned} | {stat.neutral} | {stat.contrary} |"
        )
    return lines


def write_csv(path: str, stats: List[Stats]) -> None:
    ensure_parent(path)
    with open(path, "w", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(
            [
                "group",
                "period",
                "trades",
                "baseline_net",
                "overlay_net",
                "net_delta",
                "baseline_profit_factor",
                "overlay_profit_factor",
                "baseline_max_drawdown",
                "overlay_max_drawdown",
                "baseline_avg_trade",
                "overlay_avg_trade",
                "avg_exposure",
                "aligned",
                "neutral",
                "contrary",
                "missing",
            ]
        )
        for stat in stats:
            writer.writerow(
                [
                    stat.group,
                    stat.period,
                    stat.baseline_trades,
                    f"{stat.baseline_net:.2f}",
                    f"{overlay_net(stat):.2f}",
                    f"{overlay_net(stat) - stat.baseline_net:.2f}",
                    f"{baseline_pf(stat):.6f}",
                    f"{overlay_pf(stat):.6f}",
                    f"{stat.baseline_dd:.2f}",
                    f"{overlay_dd(stat):.2f}",
                    f"{safe_div(stat.baseline_net, stat.baseline_trades):.8f}",
                    f"{safe_div(overlay_net(stat), stat.overlay_trades):.8f}",
                    f"{avg_exposure(stat):.8f}",
                    stat.aligned,
                    stat.neutral,
                    stat.contrary,
                    stat.missing,
                ]
            )


def exposure_factor(stat: Stats) -> float:
    return safe_div(stat.overlay_trades, stat.exposure_sum) if stat.exposure_sum else 1.0


def avg_exposure(stat: Stats) -> float:
    return safe_div(stat.exposure_sum * exposure_factor(stat), stat.overlay_trades)


def overlay_net(stat: Stats) -> float:
    return stat.overlay_net_raw * exposure_factor(stat)


def overlay_dd(stat: Stats) -> float:
    return stat.overlay_dd_raw * exposure_factor(stat)


def overlay_pf(stat: Stats) -> float:
    loss = stat.overlay_gross_loss_raw * exposure_factor(stat)
    win = stat.overlay_gross_win_raw * exposure_factor(stat)
    return 999999.0 if loss == 0 and win > 0 else safe_div(win, loss)


def baseline_pf(stat: Stats) -> float:
    return 999999.0 if stat.baseline_gross_loss == 0 and stat.baseline_gross_win > 0 else safe_div(stat.baseline_gross_win, stat.baseline_gross_loss)


def safe_div(a: float, b: float) -> float:
    if b == 0:
        return 0.0
    return a / b


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


if __name__ == "__main__":
    raise SystemExit(main())
