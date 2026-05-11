#!/usr/bin/env python3
"""Export tree-model ML signals and overlay quantity suggestions for forward testing."""

from __future__ import annotations

import argparse
import csv
import os
from typing import Dict, List, Tuple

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


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--features", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--model", default="reports/nq_tree_baseline.joblib")
    parser.add_argument("--output", default="reports/nq_tree_overlay_signals.csv")
    parser.add_argument("--threshold", type=float, default=0.40)
    parser.add_argument("--base-contracts", type=int, default=4)
    parser.add_argument("--aligned-mult", type=float, default=1.5)
    parser.add_argument("--neutral-mult", type=float, default=1.0)
    parser.add_argument("--contrary-mult", type=float, default=0.25)
    parser.add_argument("--chunk-size", type=int, default=100_000)
    args = parser.parse_args()

    if args.base_contracts < 1:
        raise SystemExit("--base-contracts must be >= 1")

    model = joblib.load(args.model)
    rows = export_signals(args, model)
    print(f"Wrote {rows} signal rows to {args.output}")
    return 0


def export_signals(args, model) -> int:
    ensure_parent(args.output)
    count = 0
    with open(args.features, newline="") as src, open(args.output, "w", newline="") as dst:
        reader = csv.DictReader(src)
        feature_names = [name for name in reader.fieldnames or [] if name not in EXCLUDED]
        writer = csv.DictWriter(
            dst,
            fieldnames=[
                "timestamp",
                "split",
                "regime",
                "ml_label",
                "confidence",
                "long_multiplier",
                "short_multiplier",
                "long_qty",
                "short_qty",
                "threshold",
                "base_contracts",
            ],
        )
        writer.writeheader()
        feature_rows: List[List[float]] = []
        meta_rows: List[Dict[str, str]] = []
        for row in reader:
            feature_rows.append([float(row[name] or 0) for name in feature_names])
            meta_rows.append(row)
            if len(feature_rows) >= args.chunk_size:
                count += write_predictions(writer, model, feature_rows, meta_rows, args)
                feature_rows, meta_rows = [], []
        if feature_rows:
            count += write_predictions(writer, model, feature_rows, meta_rows, args)
    return count


def write_predictions(writer, model, feature_rows: List[List[float]], meta_rows: List[Dict[str, str]], args) -> int:
    x = np.asarray(feature_rows, dtype=np.float32)
    probabilities = model.predict_proba(x)
    predictions = np.argmax(probabilities, axis=1)
    confidences = np.max(probabilities, axis=1)
    for row, pred_id, confidence in zip(meta_rows, predictions, confidences):
        label = ID_TO_LABEL[int(pred_id)]
        long_mult, short_mult = multipliers(label, float(confidence), args)
        writer.writerow(
            {
                "timestamp": row["timestamp"],
                "split": row["split"],
                "regime": row["regime"],
                "ml_label": label,
                "confidence": f"{float(confidence):.8f}",
                "long_multiplier": f"{long_mult:.4f}",
                "short_multiplier": f"{short_mult:.4f}",
                "long_qty": str(quantity(args.base_contracts, long_mult)),
                "short_qty": str(quantity(args.base_contracts, short_mult)),
                "threshold": f"{args.threshold:.4f}",
                "base_contracts": str(args.base_contracts),
            }
        )
    return len(meta_rows)


def multipliers(label: str, confidence: float, args) -> Tuple[float, float]:
    if confidence < args.threshold or label == "0":
        return args.neutral_mult, args.neutral_mult
    if label == "1":
        return args.aligned_mult, args.contrary_mult
    if label == "-1":
        return args.contrary_mult, args.aligned_mult
    return args.neutral_mult, args.neutral_mult


def quantity(base_contracts: int, multiplier: float) -> int:
    return max(1, int(round(base_contracts * multiplier)))


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


if __name__ == "__main__":
    raise SystemExit(main())
