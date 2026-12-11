#!/usr/bin/env python3
"""Inventory commit-dated heads on older PRs using GitHub CLI auth.

Input is a restricted TSV of PR candidates from an updated-date GitHub search.
Output is private JSONL; commit timestamps are not proof of head push time.
"""

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
import os
from pathlib import Path
import subprocess


def api(path):
    result = subprocess.run(["gh", "api", "--paginate", path], capture_output=True, text=True, check=True)
    text = result.stdout.strip()
    if not text:
        return []
    decoder = json.JSONDecoder()
    values = []
    while text:
        value, used = decoder.raw_decode(text)
        values.extend(value if isinstance(value, list) else [value])
        text = text[used:].lstrip()
    return values


def inspect(candidate, start, end):
    if len(candidate) != 4:
        raise ValueError("candidate must contain repository URL, number and timestamps")
    repo, number, created, updated = candidate
    if not isinstance(repo, str) or "/repos/" not in repo:
        raise ValueError("candidate has no GitHub repository path")
    name = repo.split("/repos/", 1)[1]
    if len(name.split("/")) != 2 or not all(name.split("/")):
        raise ValueError("candidate repository path is invalid")
    commits = api(f"repos/{name}/pulls/{number}/commits?per_page=100")
    dated = [{"sha": c["sha"], "committed_at": (c.get("commit") or {}).get("committer", {}).get("date")}
             for c in commits]
    in_window = [c for c in dated if c["committed_at"] and start <= c["committed_at"] < end]
    return {"repo": name, "number": int(number), "created_at": created, "updated_at": updated,
            "commit_count_observed": len(dated), "window_commit_dates": in_window,
            "has_window_commit_date": bool(in_window),
            "commits_truncated": len(dated) >= 250}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--candidates", required=True, type=Path)
    p.add_argument("--out", required=True, type=Path)
    p.add_argument("--start", default="2026-11-07T00:00:00Z")
    p.add_argument("--end", default="2026-12-07T00:00:00Z")
    args = p.parse_args()
    if args.out.parent.stat().st_mode & 0o077:
        p.error("output parent must be private")
    candidates = [line.rstrip("\n").split("\t") for line in args.candidates.read_text().splitlines()]
    results, errors = [], []
    with ThreadPoolExecutor(max_workers=8) as pool:
        futures = {pool.submit(inspect, c, args.start, args.end): c for c in candidates}
        for future in as_completed(futures):
            try:
                results.append({**future.result(), "inspected": True})
            except (subprocess.CalledProcessError, ValueError, KeyError, TypeError) as error:
                errors.append({"candidate": futures[future][0:2], "inspected": False,
                               "error_type": type(error).__name__})
    results.sort(key=lambda x: (x["repo"], x["number"]))
    errors.sort(key=lambda x: x["candidate"])
    fd = os.open(args.out, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as out:
        for row in results + errors:
            out.write(json.dumps(row, sort_keys=True) + "\n")
    print(json.dumps({"candidates": len(candidates), "inspected": len(results),
                      "window_commit_date_prs": sum(r["has_window_commit_date"] for r in results),
                      "errors": errors}))
    if errors:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
