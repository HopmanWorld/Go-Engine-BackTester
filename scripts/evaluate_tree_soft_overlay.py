#!/usr/bin/env python3
"""Evaluate tree ML confidence as a soft position-sizing overlay."""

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
    period: str
    overlay: Overlay
    trades: int = 0
    wins: int = 0
    losses: int = 0
    net: float = 0.0
    peak: float = 0.0
    max_dd: float = 0.0
    gross_win: float = 0.0
    gross_loss: float = 0.0
    exposure_sum: float = 0.0
    missing: int = 0
    aligned: int = 0
    neutral: int = 0
    contrary: int = 0

    def add(self, pnl: float, multiplier: float, relation: str) -> None:
        adjusted = pnl * multiplier
        self.trades += 1
        self.exposure_sum += multiplier
        self.net += adjusted
        if relation == "missing":
            self.missing += 1
        elif relation == "aligned":
            self.aligned += 1
        elif relation == "neutral":
            self.neutral += 1
        elif relation == "contrary":
            self.contrary += 1
        if adjusted >= 0:
            self.wins += 1
            self.gross_win += adjusted
        else:
            self.losses += 1
            self.gross_loss += -adjusted
        if self.net > self.peak:
            self.peak = self.net
        self.max_dd = max(self.max_dd, self.peak - self.net)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--features", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--trades", default="reports/nq_databento_default_trades.csv")
    parser.add_argument("--model", default="reports/nq_tree_baseline.joblib")
    parser.add_argument("--report", default="reports/nq_tree_soft_overlay.md")
    parser.add_argument("--csv-out", default="reports/nq_tree_soft_overlay.csv")
    parser.add_argument("--signal-lag-minutes", type=int, default=2)
    parser.add_argument("--chunk-size", type=int, default=100_000)
    args = parser.parse_args()

    trades = load_trades(args.trades)
    needed = needed_signal_timestamps(trades, args.signal_lag_minutes)
    model = joblib.load(args.model)
    predictions = predict_needed_rows(args.features, model, needed, args.chunk_size)
    overlays = build_overlays()
    stats = evaluate(trades, predictions, args.signal_lag_minutes, overlays)
    normalized = normalize_stats(stats)

    ensure_parent(args.report)
    with open(args.report, "w") as f:
        f.write(build_report(args, normalized, len(trades), len(predictions), len(needed)))
    write_csv(args.csv_out, normalized)

    best = best_test_row(normalized)
    print(f"Tree soft overlay report written to {args.report}")
    print(f"Tree soft overlay csv written to {args.csv_out}")
    print(
        f"Best normalized test overlay: {best.overlay.name} threshold {best.overlay.threshold:.2f} "
        f"net=${best.net:.2f} trades={best.trades} pf={profit_factor(best):.2f} dd=${best.max_dd:.2f}"
    )
    return 0


def build_overlays() -> List[Overlay]:
    thresholds = [0.34, 0.40, 0.45, 0.50, 0.55, 0.60]
    specs = [
        ("baseline", 1.0, 1.0, 1.0),
        ("de_risk_contrary_half", 1.0, 1.0, 0.5),
        ("de_risk_contrary_zero", 1.0, 1.0, 0.0),
        ("quality_tilt_light", 1.25, 1.0, 0.5),
        ("quality_tilt_balanced", 1.5, 1.0, 0.25),
        ("quality_tilt_aggressive", 2.0, 1.0, 0.0),
    ]
    overlays: List[Overlay] = []
    for name, aligned, neutral, contrary in specs:
        if name == "baseline":
            overlays.append(Overlay(name=name, threshold=0.0, aligned_mult=aligned, neutral_mult=neutral, contrary_mult=contrary, normalize=False))
            continue
        for threshold in thresholds:
            overlays.append(Overlay(name=name, threshold=threshold, aligned_mult=aligned, neutral_mult=neutral, contrary_mult=contrary, normalize=False))
            overlays.append(Overlay(name=f"{name}_normalized", threshold=threshold, aligned_mult=aligned, neutral_mult=neutral, contrary_mult=contrary, normalize=True))
    return overlays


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


def evaluate(trades: List[Trade], predictions: Dict[str, Prediction], lag_minutes: int, overlays: List[Overlay]) -> List[Stats]:
    stats = [Stats(period=period, overlay=overlay) for period in ["full", "train", "test"] for overlay in overlays]
    lag = timedelta(minutes=lag_minutes)
    for trade in trades:
        key = (trade.entry_time - lag).strftime("%Y-%m-%d %H:%M:%S")
        pred = predictions.get(key)
        periods = ["full"]
        if pred is not None:
            periods.append(pred.split)
        for stat in stats:
            if stat.period not in periods:
                continue
            relation = relation_to_trade(trade, pred)
            multiplier = multiplier_for(stat.overlay, relation, pred)
            stat.add(trade.pnl, multiplier, relation)
    return stats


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


def normalize_stats(stats: List[Stats]) -> List[Stats]:
    out: List[Stats] = []
    for stat in stats:
        if not stat.overlay.normalize or stat.exposure_sum == 0:
            out.append(stat)
            continue
        factor = safe_div(stat.trades, stat.exposure_sum)
        normalized = Stats(
            period=stat.period,
            overlay=stat.overlay,
            trades=stat.trades,
            wins=stat.wins,
            losses=stat.losses,
            net=stat.net * factor,
            peak=stat.peak * factor,
            max_dd=stat.max_dd * factor,
            gross_win=stat.gross_win * factor,
            gross_loss=stat.gross_loss * factor,
            exposure_sum=stat.exposure_sum * factor,
            missing=stat.missing,
            aligned=stat.aligned,
            neutral=stat.neutral,
            contrary=stat.contrary,
        )
        out.append(normalized)
    return out


def build_report(args, stats: List[Stats], trade_count: int, matched_predictions: int, needed: int) -> str:
    lines: List[str] = []
    lines.append("# NQ Tree ML Soft Overlay Evaluation")
    lines.append("")
    lines.append("## Scope")
    lines.append("")
    lines.append(f"- Features: {args.features}")
    lines.append(f"- Trades: {args.trades}")
    lines.append(f"- Model: {args.model}")
    lines.append(f"- Signal timestamp: entry time minus {args.signal_lag_minutes} minutes")
    lines.append(f"- Strategy trades: {trade_count}")
    lines.append(f"- Needed signal rows: {needed}")
    lines.append(f"- Matched prediction rows: {matched_predictions}")
    lines.append("- Normalized overlays rescale results back to average 1.0x exposure.")
    lines.append("")
    for period in ["full", "train", "test"]:
        lines.append(f"## {period.title()} Period")
        lines.append("")
        lines.append("| Overlay | Conf | Norm | Net | PF | DD | Win Rate | Avg/Trade | Avg Exposure | Aligned | Neutral | Contrary |")
        lines.append("|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        for stat in stats:
            if stat.period != period:
                continue
            lines.append(
                f"| {stat.overlay.name} | {stat.overlay.threshold:.2f} | {yesno(stat.overlay.normalize)} | "
                f"${stat.net:.2f} | {profit_factor(stat):.2f} | ${stat.max_dd:.2f} | "
                f"{win_rate(stat) * 100:.2f}% | ${safe_div(stat.net, stat.trades):.2f} | "
                f"{safe_div(stat.exposure_sum, stat.trades):.3f} | {stat.aligned} | {stat.neutral} | {stat.contrary} |"
            )
        lines.append("")
    return "\n".join(lines)


def write_csv(path: str, stats: List[Stats]) -> None:
    ensure_parent(path)
    with open(path, "w", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(
            [
                "period",
                "overlay",
                "threshold",
                "normalized",
                "trades",
                "net",
                "profit_factor",
                "max_drawdown",
                "win_rate",
                "avg_trade",
                "avg_exposure",
                "missing",
                "aligned",
                "neutral",
                "contrary",
            ]
        )
        for stat in stats:
            writer.writerow(
                [
                    stat.period,
                    stat.overlay.name,
                    f"{stat.overlay.threshold:.2f}",
                    stat.overlay.normalize,
                    stat.trades,
                    f"{stat.net:.2f}",
                    f"{profit_factor(stat):.6f}",
                    f"{stat.max_dd:.2f}",
                    f"{win_rate(stat):.8f}",
                    f"{safe_div(stat.net, stat.trades):.8f}",
                    f"{safe_div(stat.exposure_sum, stat.trades):.8f}",
                    stat.missing,
                    stat.aligned,
                    stat.neutral,
                    stat.contrary,
                ]
            )


def best_test_row(stats: List[Stats]) -> Stats:
    candidates = [s for s in stats if s.period == "test" and s.overlay.name != "baseline"]
    return max(candidates, key=lambda s: s.net)


def profit_factor(stat: Stats) -> float:
    if stat.gross_loss == 0:
        return 999999.0 if stat.gross_win > 0 else 0.0
    return stat.gross_win / stat.gross_loss


def win_rate(stat: Stats) -> float:
    return safe_div(stat.wins, stat.trades)


def safe_div(a: float, b: float) -> float:
    if b == 0:
        return 0.0
    return a / b


def yesno(value: bool) -> str:
    return "yes" if value else "no"


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


if __name__ == "__main__":
    raise SystemExit(main())
