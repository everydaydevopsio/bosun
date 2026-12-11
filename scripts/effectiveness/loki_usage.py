#!/usr/bin/env python3
"""Export only Bosun usage envelopes from a read-only local Loki port forward.

The output contains repository and revision identifiers and must stay in restricted
storage. This tool does not export raw log messages or provider transcripts.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import urlopen


QUERY = '{namespace="bosun",container="reviewer"} |= "bosun.review.usage"'


def private_write(path, rows):
    fd = os.open(path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as out:
        for row in rows:
            out.write(json.dumps(row, sort_keys=True) + "\n")


def fetch_page(base_url, start_ns, end_ns, limit):
    params = urlencode({"query": QUERY, "start": start_ns, "end": end_ns,
                        "limit": limit, "direction": "FORWARD"})
    with urlopen(base_url.rstrip("/") + "/loki/api/v1/query_range?" + params, timeout=90) as response:
        body = response.read(16 << 20)
        if response.read(1):
            raise ValueError("Loki response exceeded 16 MiB")
    payload = json.loads(body)
    if payload.get("status") != "success":
        raise ValueError("Loki query was not successful")
    events, raw_count, last_timestamp = [], 0, None
    for stream in payload.get("data", {}).get("result", []):
        for timestamp, line in stream.get("values", []):
            raw_count += 1
            if last_timestamp is None or int(timestamp) > int(last_timestamp):
                last_timestamp = timestamp
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if isinstance(record, dict) and record.get("event") == "bosun.review.usage" and isinstance(record.get("metrics"), dict):
                events.append({"loki_timestamp_ns": timestamp, "metrics": record["metrics"]})
    return sorted(events, key=lambda row: int(row["loki_timestamp_ns"])), raw_count, last_timestamp


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--loki-url", default="http://127.0.0.1:33100")
    p.add_argument("--out", required=True, type=Path)
    p.add_argument("--start-ns", required=True, type=int)
    p.add_argument("--end-ns", required=True, type=int)
    p.add_argument("--max-pages", type=int, default=30)
    p.add_argument("--page-limit", type=int, default=1000)
    args = p.parse_args()
    if args.start_ns >= args.end_ns or args.page_limit < 1 or args.page_limit > 5000 or args.max_pages < 1:
        p.error("invalid query bounds")
    args.out.mkdir(mode=0o700, parents=True, exist_ok=True)
    if args.out.stat().st_mode & 0o077:
        p.error("output directory must be private (0700)")
    start, rows, pages, seen = args.start_ns, [], 0, set()
    while start < args.end_ns and pages < args.max_pages:
        page, raw_count, last_timestamp = fetch_page(args.loki_url, start, args.end_ns, args.page_limit)
        pages += 1
        for row in page:
            metrics = row["metrics"]
            key = (metrics.get("run_id"), metrics.get("pod_uid")) if metrics.get("run_id") else (
                row["loki_timestamp_ns"], json.dumps(metrics, sort_keys=True))
            if key not in seen:
                seen.add(key)
                rows.append(row)
        if raw_count < args.page_limit:
            break
        next_start = int(last_timestamp)
        if next_start <= start:
            raise ValueError("Loki timestamp boundary is saturated; export is incomplete")
        if next_start >= args.end_ns:
            raise ValueError("Loki page filled at the query end; export may be incomplete")
        start = next_start
    else:
        raise ValueError("Loki page cap reached; export is incomplete")
    private_write(args.out / "hosted-usage-events.jsonl", rows)
    digest = hashlib.sha256((args.out / "hosted-usage-events.jsonl").read_bytes()).hexdigest()
    private_write(args.out / "hosted-usage-manifest.jsonl", [{
        "source": "hosted-loki", "query": QUERY, "start_ns": args.start_ns,
        "end_ns": args.end_ns, "pages": pages, "events": len(rows),
        "sha256": digest, "raw_messages_exported": False,
    }])
    print(json.dumps({"pages": pages, "events": len(rows), "sha256": digest}))


if __name__ == "__main__":
    main()
