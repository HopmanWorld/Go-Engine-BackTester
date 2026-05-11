#!/usr/bin/env python3
"""Evaluate the trained tree ML model as a filter over strategy trades."""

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
class Stats:
    period: str
    mode: str
    threshold: float
    trades: int = 0
    wins: int = 0
    losses: int = 0
    net: float = 0.0
    peak: float = 0.0
    max_dd: float = 0.0
    gross_win: float = 0.0
    gross_loss: float = 0.0
    missing: int = 0
    aligned: int = 0
    neutral: int = 0
    contrary: int = 0
    confident: int = 0

    def add_kept_trade(self, pnl: float) -> None:
        self.trades += 1
        self.net += pnl
        if pnl >= 0:
            self.wins += 1
            self.gross_win += pnl
        else:
            self.losses += 1
            self.gross_loss += -pnl
        if self.net > self.peak:
            self.peak = self.net
        self.max_dd = max(self.max_dd, self.peak - self.net)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--features", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--trades", default="reports/nq_databento_default_trades.csv")
    parser.add_argument("--model", default="reports/nq_tree_baseline.joblib")
    parser.add_argument("--report", default="reports/nq_tree_trade_filter.md")
    parser.add_argument("--csv-out", default="reports/nq_tree_trade_filter.csv")
    parser.add_argument("--signal-lag-minutes", type=int, default=2)
    parser.add_argument("--thresholds", default="0.34,0.40,0.45,0.50,0.55,0.60,0.70,0.80")
    parser.add_argument("--chunk-size", type=int, default=100_000)
    args = parser.parse_args()

    thresholds = parse_thresholds(args.thresholds)
    trades = load_trades(args.trades)
    needed = needed_signal_timestamps(trades, args.signal_lag_minutes)
    model = joblib.load(args.model)
    predictions = predict_needed_rows(args.features, model, needed, args.chunk_size)
    stats = evaluate(trades, predictions, args.signal_lag_minutes, thresholds)

    ensure_parent(args.report)
    with open(args.report, "w") as f:
        f.write(build_report(args, stats, len(trades), len(predictions), len(needed)))
    write_csv(args.csv_out, stats)

    best = best_test_row(stats)
    print(f"Tree trade filter report written to {args.report}")
    print(f"Tree trade filter csv written to {args.csv_out}")
    print(
        f"Best test row: {best.mode} threshold {best.threshold:.2f} "
        f"net=${best.net:.2f} trades={best.trades} pf={profit_factor(best):.2f} dd=${best.max_dd:.2f}"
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


def evaluate(trades: List[Trade], predictions: Dict[str, Prediction], lag_minutes: int, thresholds: List[float]) -> List[Stats]:
    stats = init_stats(thresholds)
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
            consider(stat, trade, pred)
    return stats


def init_stats(thresholds: List[float]) -> List[Stats]:
    out: List[Stats] = []
    for period in ["full", "train", "test"]:
        out.append(Stats(period=period, mode="all", threshold=0.0))
        for threshold in thresholds:
            out.append(Stats(period=period, mode="aligned", threshold=threshold))
            out.append(Stats(period=period, mode="avoid_contrary", threshold=threshold))
    return out


def consider(stat: Stats, trade: Trade, pred: Prediction | None) -> None:
    if pred is None:
        stat.missing += 1
        if stat.mode != "all":
            return
    else:
        if pred.label == "0":
            stat.neutral += 1
        elif pred.label == trade.direction:
            stat.aligned += 1
        else:
            stat.contrary += 1
        if pred.confidence >= stat.threshold:
            stat.confident += 1

    keep = False
    if stat.mode == "all":
        keep = True
    elif stat.mode == "aligned":
        keep = pred is not None and pred.label == trade.direction and pred.confidence >= stat.threshold
    elif stat.mode == "avoid_contrary":
        keep = pred is None or pred.label == "0" or pred.label == trade.direction or pred.confidence < stat.threshold
    if keep:
        stat.add_kept_trade(trade.pnl)


def build_report(args, stats: List[Stats], trade_count: int, matched_predictions: int, needed: int) -> str:
    lines: List[str] = []
    lines.append("# NQ Tree ML Trade Filter Evaluation")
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
    lines.append("- Mode `aligned` keeps only strategy trades whose direction matches the ML direction.")
    lines.append("- Mode `avoid_contrary` removes only trades where ML gives a confident opposite direction.")
    lines.append("")
    for period in ["full", "train", "test"]:
        lines.append(f"## {period.title()} Period")
        lines.append("")
        lines.append("| Mode | Confidence | Trades | Net | PF | DD | Win Rate | Avg/Trade | Missing | Aligned | Neutral | Contrary | Confident |")
        lines.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        for stat in stats:
            if stat.period != period:
                continue
            lines.append(
                f"| {stat.mode} | {stat.threshold:.2f} | {stat.trades} | ${stat.net:.2f} | "
                f"{profit_factor(stat):.2f} | ${stat.max_dd:.2f} | {win_rate(stat) * 100:.2f}% | "
                f"${safe_div(stat.net, stat.trades):.2f} | {stat.missing} | {stat.aligned} | "
                f"{stat.neutral} | {stat.contrary} | {stat.confident} |"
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
                "mode",
                "threshold",
                "trades",
                "net",
                "profit_factor",
                "max_drawdown",
                "win_rate",
                "avg_trade",
                "missing",
                "aligned",
                "neutral",
                "contrary",
                "confident",
            ]
        )
        for stat in stats:
            writer.writerow(
                [
                    stat.period,
                    stat.mode,
                    f"{stat.threshold:.2f}",
                    stat.trades,
                    f"{stat.net:.2f}",
                    f"{profit_factor(stat):.6f}",
                    f"{stat.max_dd:.2f}",
                    f"{win_rate(stat):.8f}",
                    f"{safe_div(stat.net, stat.trades):.8f}",
                    stat.missing,
                    stat.aligned,
                    stat.neutral,
                    stat.contrary,
                    stat.confident,
                ]
            )


def best_test_row(stats: List[Stats]) -> Stats:
    candidates = [s for s in stats if s.period == "test" and s.mode != "all" and s.trades > 0]
    return max(candidates, key=lambda s: s.net)


def parse_thresholds(raw: str) -> List[float]:
    return sorted(float(part.strip()) for part in raw.split(",") if part.strip())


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


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


if __name__ == "__main__":
    raise SystemExit(main())
