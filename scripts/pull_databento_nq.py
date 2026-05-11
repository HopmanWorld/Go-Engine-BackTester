#!/usr/bin/env python3
import argparse
import base64
import csv
import io
import os
import sys
import urllib.parse
import urllib.request
import urllib.error
from datetime import datetime


HIST_BASE = "https://hist.databento.com/v0"


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Download Databento NQ 1-minute OHLCV and convert to the backtester .Last.txt format."
    )
    parser.add_argument("--api-key", default=os.environ.get("DATABENTO_API_KEY"), help="Databento API key, or set DATABENTO_API_KEY.")
    parser.add_argument("--dataset", default="GLBX.MDP3", help="Databento dataset code.")
    parser.add_argument("--symbol", default="NQ.v.0", help="Continuous NQ symbol. Common choices: NQ.v.0, NQ.n.0, NQ.c.0.")
    parser.add_argument("--stype-in", default="continuous", help="Input symbology type.")
    parser.add_argument("--start", required=True, help="Start date/time, e.g. 2020-01-01 or 2020-01-01T00:00.")
    parser.add_argument("--end", required=True, help="End date/time, e.g. 2026-04-01.")
    parser.add_argument("--out", default="NQ_databento_1m.Last.txt", help="Output .Last.txt path.")
    parser.add_argument("--raw-csv-out", default="", help="Optional path to save raw Databento CSV.")
    parser.add_argument("--estimate-cost", action="store_true", help="Print Databento cost estimate and exit.")
    args = parser.parse_args()

    if not args.api_key:
        print("Missing API key. Set DATABENTO_API_KEY or pass --api-key.", file=sys.stderr)
        return 2

    if args.estimate_cost:
        cost = request_text(
            args.api_key,
            "metadata.get_cost",
            {
                "dataset": args.dataset,
                "symbols": args.symbol,
                "schema": "ohlcv-1m",
                "start": args.start,
                "end": args.end,
                "stype_in": args.stype_in,
            },
        )
        print(cost.strip())
        return 0

    raw_csv = request_text(
        args.api_key,
        "timeseries.get_range",
        {
            "dataset": args.dataset,
            "symbols": args.symbol,
            "schema": "ohlcv-1m",
            "start": args.start,
            "end": args.end,
            "stype_in": args.stype_in,
            "encoding": "csv",
            "pretty_px": "true",
            "pretty_ts": "true",
            "map_symbols": "true",
        },
    )

    if args.raw_csv_out:
        with open(args.raw_csv_out, "w", newline="") as f:
            f.write(raw_csv)

    rows = convert_csv(raw_csv)
    with open(args.out, "w", newline="") as f:
        for row in rows:
            f.write(";".join(row) + "\n")

    print(f"Wrote {len(rows)} rows to {args.out}")
    if rows:
        print(f"Coverage: {rows[0][0]} to {rows[-1][0]}")
    return 0


def request_text(api_key: str, endpoint: str, params: dict[str, str]) -> str:
    query = urllib.parse.urlencode(params)
    url = f"{HIST_BASE}/{endpoint}?{query}"
    token = base64.b64encode(f"{api_key}:".encode()).decode()
    req = urllib.request.Request(url, headers={"Authorization": f"Basic {token}"})
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            return resp.read().decode("utf-8")
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")
        raise RuntimeError(
            f"Databento {endpoint} failed with HTTP {exc.code}: {body}"
        ) from exc


def convert_csv(raw_csv: str) -> list[list[str]]:
    reader = csv.DictReader(io.StringIO(raw_csv))
    if not reader.fieldnames:
        raise ValueError("Databento response did not include a CSV header.")

    rows: list[list[str]] = []
    for rec in reader:
        ts = rec.get("ts_event") or rec.get("ts_recv") or rec.get("time")
        if not ts:
            continue
        dt = parse_ts(ts)
        open_px = rec.get("open")
        high_px = rec.get("high")
        low_px = rec.get("low")
        close_px = rec.get("close")
        volume = rec.get("volume") or "0"
        if not all([open_px, high_px, low_px, close_px]):
            continue
        rows.append(
            [
                dt.strftime("%Y%m%d %H%M%S"),
                clean_num(open_px),
                clean_num(high_px),
                clean_num(low_px),
                clean_num(close_px),
                clean_num(volume),
            ]
        )
    return rows


def parse_ts(value: str) -> datetime:
	value = value.strip().replace("Z", "+00:00")
	value = trim_fraction_to_microseconds(value)
	for fmt in ("%Y-%m-%dT%H:%M:%S%z", "%Y-%m-%d %H:%M:%S%z", "%Y-%m-%dT%H:%M:%S", "%Y-%m-%d %H:%M:%S"):
		try:
			return datetime.strptime(value, fmt)
		except ValueError:
			pass
	return datetime.fromisoformat(value)


def trim_fraction_to_microseconds(value: str) -> str:
	if "." not in value:
		return value

	head, rest = value.split(".", 1)
	tz = ""
	for marker in ("+", "-"):
		if marker in rest:
			frac, suffix = rest.split(marker, 1)
			tz = marker + suffix
			break
	else:
		frac = rest

	frac = "".join(ch for ch in frac if ch.isdigit())
	if not frac:
		return head + tz
	return head + "." + frac[:6].ljust(6, "0") + tz


def clean_num(value: str) -> str:
    value = str(value).strip()
    try:
        number = float(value)
    except ValueError:
        return value
    if number.is_integer():
        return str(int(number))
    return f"{number:.10f}".rstrip("0").rstrip(".")


if __name__ == "__main__":
    raise SystemExit(main())
