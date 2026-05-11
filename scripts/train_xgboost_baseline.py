#!/usr/bin/env python3
"""Train an XGBoost baseline on the 10-year NQ ML feature dataset."""

from __future__ import annotations

import argparse
import csv
import json
import os
from collections import Counter, defaultdict
from typing import Dict, Iterable, List, Tuple

import joblib
import numpy as np
from sklearn.ensemble import HistGradientBoostingClassifier
from sklearn.inspection import permutation_importance
from sklearn.metrics import accuracy_score, balanced_accuracy_score, confusion_matrix, f1_score


EXCLUDED = {
    "timestamp",
    "split",
    "regime",
    "walk_forward_test_year",
    "future_log_return",
    "label",
}
LABEL_TO_ID = {"-1": 0, "0": 1, "1": 2}
ID_TO_LABEL = {v: k for k, v in LABEL_TO_ID.items()}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", default="reports/nq_2015_2026_ml_features_h5.csv")
    parser.add_argument("--model-out", default="reports/nq_tree_baseline.joblib")
    parser.add_argument("--report", default="reports/nq_xgboost_baseline.md")
    parser.add_argument("--max-train-rows", type=int, default=750_000)
    parser.add_argument("--max-test-rows", type=int, default=250_000)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--n-estimators", type=int, default=350)
    parser.add_argument("--max-depth", type=int, default=4)
    parser.add_argument("--learning-rate", type=float, default=0.05)
    parser.add_argument("--subsample", type=float, default=0.85)
    parser.add_argument("--colsample-bytree", type=float, default=0.85)
    args = parser.parse_args()

    feature_names, train, test = load_dataset(args.input, args.max_train_rows, args.max_test_rows)
    x_train, y_train, ret_train, regime_train = train
    x_test, y_test, ret_test, regime_test = test

    model, model_name = build_model(args)
    model.fit(x_train, y_train)

    train_prob = model.predict_proba(x_train)
    test_prob = model.predict_proba(x_test)
    train_pred = np.argmax(train_prob, axis=1)
    test_pred = np.argmax(test_prob, axis=1)

    save_model(model, model_name, args.model_out)
    importances = feature_importance(model, model_name, x_test, y_test)
    report = build_report(
        args,
        model_name,
        feature_names,
        y_train,
        train_pred,
        train_prob,
        ret_train,
        regime_train,
        y_test,
        test_pred,
        test_prob,
        ret_test,
        regime_test,
        importances,
    )
    ensure_parent(args.report)
    with open(args.report, "w") as f:
        f.write(report)
    print(f"XGBoost report written to {args.report}")
    print(f"XGBoost model written to {args.model_out}")
    print(f"Train accuracy {accuracy_score(y_train, train_pred) * 100:.2f}% | Test accuracy {accuracy_score(y_test, test_pred) * 100:.2f}%")
    return 0


def build_model(args):
    try:
        from xgboost import XGBClassifier

        return (
            XGBClassifier(
                objective="multi:softprob",
                num_class=3,
                eval_metric="mlogloss",
                tree_method="hist",
                random_state=args.seed,
                n_estimators=args.n_estimators,
                max_depth=args.max_depth,
                learning_rate=args.learning_rate,
                subsample=args.subsample,
                colsample_bytree=args.colsample_bytree,
                n_jobs=max(1, os.cpu_count() or 1),
            ),
            "XGBoost",
        )
    except Exception as exc:
        print(f"XGBoost unavailable, falling back to sklearn HistGradientBoostingClassifier: {exc}")
        return (
            HistGradientBoostingClassifier(
                loss="log_loss",
                learning_rate=args.learning_rate,
                max_iter=args.n_estimators,
                max_leaf_nodes=2 ** args.max_depth,
                l2_regularization=0.05,
                random_state=args.seed,
            ),
            "sklearn HistGradientBoosting",
        )


def save_model(model, model_name: str, path: str) -> None:
    ensure_parent(path)
    if model_name == "XGBoost":
        model.save_model(path)
    else:
        joblib.dump(model, path)


def feature_importance(model, model_name: str, x_test, y_test):
    if hasattr(model, "feature_importances_"):
        return model.feature_importances_
    sample_rows = min(25_000, len(x_test))
    result = permutation_importance(
        model,
        x_test[:sample_rows],
        y_test[:sample_rows],
        n_repeats=3,
        random_state=42,
        n_jobs=1,
        scoring="balanced_accuracy",
    )
    return result.importances_mean


def load_dataset(path: str, max_train_rows: int, max_test_rows: int):
    with open(path, newline="") as f:
        reader = csv.DictReader(f)
        feature_names = [name for name in reader.fieldnames or [] if name not in EXCLUDED]
        train_rows: List[List[float]] = []
        train_y: List[int] = []
        train_ret: List[float] = []
        train_regime: List[str] = []
        test_rows: List[List[float]] = []
        test_y: List[int] = []
        test_ret: List[float] = []
        test_regime: List[str] = []
        for row in reader:
            split = row["split"]
            if split == "train" and len(train_rows) >= max_train_rows:
                continue
            if split == "test" and len(test_rows) >= max_test_rows:
                continue
            values = [float(row[name] or 0) for name in feature_names]
            label = LABEL_TO_ID[row["label"]]
            future_return = float(row["future_log_return"] or 0)
            if split == "train":
                train_rows.append(values)
                train_y.append(label)
                train_ret.append(future_return)
                train_regime.append(row["regime"])
            else:
                test_rows.append(values)
                test_y.append(label)
                test_ret.append(future_return)
                test_regime.append(row["regime"])
    return (
        feature_names,
        (np.asarray(train_rows, dtype=np.float32), np.asarray(train_y), np.asarray(train_ret), train_regime),
        (np.asarray(test_rows, dtype=np.float32), np.asarray(test_y), np.asarray(test_ret), test_regime),
    )


def build_report(
    args,
    model_name: str,
    feature_names: List[str],
    y_train,
    train_pred,
    train_prob,
    ret_train,
    regime_train,
    y_test,
    test_pred,
    test_prob,
    ret_test,
    regime_test,
    importances,
) -> str:
    lines: List[str] = []
    lines.append("# NQ XGBoost Baseline")
    lines.append("")
    lines.append("## Scope")
    lines.append("")
    lines.append(f"- Input: {args.input}")
    lines.append(f"- Max train rows: {args.max_train_rows}")
    lines.append(f"- Max test rows: {args.max_test_rows}")
    lines.append(f"- Model: {model_name}")
    lines.append(f"- Estimators: {args.n_estimators}")
    lines.append(f"- Max depth: {args.max_depth}")
    lines.append(f"- Learning rate: {args.learning_rate}")
    lines.append("")
    lines.extend(metrics_section("Train", y_train, train_pred, train_prob, ret_train, regime_train))
    lines.extend(metrics_section("Test", y_test, test_pred, test_prob, ret_test, regime_test))
    lines.append("## Feature Importance")
    lines.append("")
    lines.append("| Feature | Importance |")
    lines.append("|---|---:|")
    ranked = sorted(zip(feature_names, importances), key=lambda item: item[1], reverse=True)
    for name, value in ranked[:20]:
        lines.append(f"| {name} | {value:.6f} |")
    lines.append("")
    return "\n".join(lines)


def metrics_section(name: str, y_true, y_pred, probabilities, future_returns, regimes: List[str]) -> Iterable[str]:
    lines: List[str] = []
    lines.append(f"## {name} Metrics")
    lines.append("")
    lines.append(f"- Rows: {len(y_true)}")
    lines.append(f"- Accuracy: {accuracy_score(y_true, y_pred) * 100:.2f}%")
    lines.append(f"- Balanced accuracy: {balanced_accuracy_score(y_true, y_pred) * 100:.2f}%")
    lines.append(f"- Macro F1: {f1_score(y_true, y_pred, average='macro') * 100:.2f}%")
    lines.append("")
    lines.append("### Confusion Matrix")
    lines.append("")
    matrix = confusion_matrix(y_true, y_pred, labels=[0, 1, 2])
    lines.append("| Actual \\ Predicted | -1 | 0 | 1 |")
    lines.append("|---|---:|---:|---:|")
    for idx, row in enumerate(matrix):
        lines.append(f"| {ID_TO_LABEL[idx]} | {row[0]} | {row[1]} | {row[2]} |")
    lines.append("")
    lines.append("### Prediction Return Profile")
    lines.append("")
    lines.append("| Prediction | Rows | Share | Avg Future Log Return | Directional Hit Rate |")
    lines.append("|---|---:|---:|---:|---:|")
    for pred_id in [0, 1, 2]:
        mask = y_pred == pred_id
        rows = int(mask.sum())
        avg_ret = float(future_returns[mask].mean()) if rows else 0.0
        hit = directional_hit_rate(pred_id, future_returns[mask]) if rows else 0.0
        lines.append(f"| {ID_TO_LABEL[pred_id]} | {rows} | {rows / len(y_pred) * 100:.2f}% | {avg_ret:.8f} | {hit * 100:.2f}% |")
    lines.append("")
    lines.append("### Confidence Sweep")
    lines.append("")
    lines.append("| Min Confidence | Signal Rows | Coverage | Directional Hit Rate | Avg Future Log Return |")
    lines.append("|---:|---:|---:|---:|---:|")
    pred_conf = probabilities.max(axis=1)
    for threshold in [0.34, 0.40, 0.45, 0.50, 0.55, 0.60, 0.70, 0.80]:
        signal = (y_pred != 1) & (pred_conf >= threshold)
        rows = int(signal.sum())
        hit = directional_hits(y_pred[signal], future_returns[signal])
        avg_ret = float(future_returns[signal].mean()) if rows else 0.0
        lines.append(f"| {threshold:.2f} | {rows} | {rows / len(y_pred) * 100:.2f}% | {hit * 100:.2f}% | {avg_ret:.8f} |")
    lines.append("")
    lines.append("### Regime Accuracy")
    lines.append("")
    lines.append("| Regime | Rows | Accuracy |")
    lines.append("|---|---:|---:|")
    by_regime: Dict[str, List[int]] = defaultdict(lambda: [0, 0])
    for regime, actual, pred in zip(regimes, y_true, y_pred):
        by_regime[regime][0] += 1
        by_regime[regime][1] += int(actual == pred)
    for regime, (rows, correct) in sorted(by_regime.items()):
        lines.append(f"| {regime} | {rows} | {correct / rows * 100:.2f}% |")
    lines.append("")
    lines.append("### Label Distribution")
    lines.append("")
    lines.append("| Label | Actual Rows | Predicted Rows |")
    lines.append("|---|---:|---:|")
    actual_counts = Counter(y_true)
    pred_counts = Counter(y_pred)
    for label_id in [0, 1, 2]:
        lines.append(f"| {ID_TO_LABEL[label_id]} | {actual_counts[label_id]} | {pred_counts[label_id]} |")
    lines.append("")
    return lines


def directional_hit_rate(pred_id: int, returns) -> float:
    if len(returns) == 0 or pred_id == 1:
        return 0.0
    if pred_id == 2:
        return float((returns > 0).mean())
    return float((returns < 0).mean())


def directional_hits(preds, returns) -> float:
    if len(preds) == 0:
        return 0.0
    hits = 0
    for pred, ret in zip(preds, returns):
        if pred == 2 and ret > 0:
            hits += 1
        if pred == 0 and ret < 0:
            hits += 1
    return hits / len(preds)


def ensure_parent(path: str) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)


if __name__ == "__main__":
    raise SystemExit(main())
