#!/usr/bin/env python3
"""Compute separated local/hosted token and API-equivalent cost metrics.

All per-run evidence stays in private output. The model price is an explicit
reference scenario because the observed Codex model and actual bill are absent.
"""

import argparse
from collections import defaultdict
import copy
import hashlib
import json
import math
import os
from pathlib import Path
import statistics
from datetime import datetime, timezone

from utc_window import bounds, includes, instant


PRICE = {"model": "gpt-5.3-codex", "as_of": "2026-12-09", "unit": "USD per million tokens",
         "input": 1.75, "cached_input": 0.175, "output": 14.0,
         "source": "https://developers.openai.com/api/docs/models/gpt-5.3-codex"}


def digest(value):
    return hashlib.sha256(value.encode()).hexdigest()[:16]


def percentile(values, p):
    if not values:
        return None
    values = sorted(values)
    return values[math.ceil(len(values) * p) - 1]


def distribution(values):
    return {"n": len(values), "mean": statistics.mean(values) if values else None,
            "median": statistics.median(values) if values else None,
            "p95": percentile(values, .95)}


def cost(usage):
    if usage.get("status") != "available":
        return None
    inputs, cached, outputs = (usage.get(key) for key in ("input_tokens", "cached_input_tokens", "output_tokens"))
    if any(not isinstance(v, int) or isinstance(v, bool) or v < 0 for v in (inputs, cached, outputs)) or cached > inputs:
        return None
    # Codex/OpenAI: cached input is part of input; reasoning is part of output.
    return ((inputs - cached) * PRICE["input"] + cached * PRICE["cached_input"] + outputs * PRICE["output"]) / 1_000_000


def local_rows(state_dir, journal_root, start, end):
    selected, aliases, order = {}, {}, []
    lower, upper = bounds(start, end)
    for path in sorted(state_dir.rglob("*.json")):
        try:
            state = json.loads(path.read_text(errors="replace"))
        except json.JSONDecodeError:
            continue
        if not isinstance(state, dict):
            continue
        if not includes(state.get("Started"), lower, upper):
            continue
        usage_text = state.get("Usage")
        coverage_text = state.get("Coverage")
        terminal_outcome, terminal_time = "", None
        journal_usage, journal_coverage = None, None
        journal_skipped_oversize = False
        if (not usage_text or not state.get("Outcome") or not coverage_text) and journal_root:
            snapshot = Path(state.get("Snapshot") or "/")
            journal_path = Path(str(snapshot) + ".events")
            trusted_journal = snapshot.parent == journal_root and journal_path.is_file() and not journal_path.is_symlink()
            if trusted_journal and journal_path.stat().st_size > 4 << 20:
                journal_skipped_oversize = True
            if trusted_journal and not journal_skipped_oversize:
                sequence = 0
                for line in journal_path.read_text(errors="replace").splitlines():
                    try:
                        event = json.loads(line)
                    except json.JSONDecodeError:
                        continue
                    if isinstance(event, dict) and event.get("bosun_event") == 1 and event.get("run") == state.get("Job") and isinstance(event.get("seq"), int) and event["seq"] > sequence:
                        sequence = event["seq"]
                        if event.get("type") == "usage":
                            journal_usage = event.get("message")
                        if event.get("type") == "coverage":
                            journal_coverage = event.get("message")
                        if event.get("type") in ("completed", "failed", "timed_out", "cancelled"):
                            terminal_outcome, terminal_time = event["type"], event.get("time")
        usage_text = usage_text or journal_usage
        coverage_text = coverage_text or journal_coverage
        try:
            summary = json.loads(usage_text or "{}")
        except json.JSONDecodeError:
            summary = {}
        if not isinstance(summary, dict):
            summary = {}
        run_key = (summary.get("run_id") + "/" + summary.get("pod_uid", "")) if summary.get("run_id") else state.get("Job")
        if not run_key:
            continue
        try:
            coverage = json.loads(coverage_text or "{}")
        except json.JSONDecodeError:
            coverage = {}
        if not isinstance(coverage, dict):
            coverage = {}
        diff = (coverage.get("diff") or {}).get("reviewable") or {}
        lines = (diff.get("additions", 0) + diff.get("deletions", 0)) if diff else None
        # Match the extractor: a usage envelope describes the worker, but a
        # durable state/journal terminal event decides the attempt outcome.
        outcome = state.get("Outcome") or terminal_outcome or "unknown"
        row = {"source": "local", "state_reference": str(path), "repo_hash": digest(state.get("Repo") or ""),
               "attempt_key": run_key,
               "journal_skipped_oversize": journal_skipped_oversize,
               "provider": summary.get("provider") or state.get("Provider"),
               "version": summary.get("worker_version") or "unknown",
               "effort": summary.get("effort") or "unknown", "change_size": size_band(lines),
               "outcome": outcome, "summary": summary}
        state_finished = instant(state.get("Finished"))
        if state_finished is not None and state_finished.year == 1:
            state_finished = None
        finished = state_finished
        if not state.get("Outcome"):
            finished = finished or instant(terminal_time)
        rank = (outcome in ("completed", "failed", "timed_out", "cancelled"),
                finished or datetime.min.replace(tzinfo=timezone.utc))
        if run_key not in selected:
            order.append(run_key)
        aliases.setdefault(run_key, []).append(str(path.resolve()))
        if run_key not in selected or rank > selected[run_key][0]:
            selected[run_key] = (rank, row)
    return [{**selected[key][1], "state_references": aliases[key]} for key in order]


def size_band(lines):
    if lines is None:
        return "unknown"
    if lines <= 100:
        return "0-100"
    if lines <= 500:
        return "101-500"
    if lines <= 800:
        return "501-800"
    return "801+"


def hosted_rows(path):
    rows, seen = [], set()
    for line in path.read_text().splitlines():
        event = json.loads(line)
        summary = event["metrics"]
        key = ((summary["run_id"], summary.get("pod_uid")) if summary.get("run_id") else
               (event.get("loki_timestamp_ns"), json.dumps(summary, sort_keys=True)))
        if key in seen:
            raise ValueError("duplicate hosted run/pod usage envelope")
        seen.add(key)
        rows.append({"source": "hosted-loki", "repo_hash": digest(summary.get("repo") or ""),
                     "provider": summary.get("provider") or "unknown", "version": summary.get("worker_version") or "unknown",
                     "effort": summary.get("effort") or "unknown", "change_size": "unknown",
                     "outcome": summary.get("outcome") or "unknown", "summary": summary})
    return rows


def verify_hosted_window(path, start, end):
    lower, upper = bounds(start, end)
    manifest_path = path.with_name("hosted-usage-manifest.jsonl")
    manifest = json.loads(manifest_path.read_text().splitlines()[0])
    if (manifest.get("start_ns") != int(lower.timestamp()) * 1_000_000_000 or
            manifest.get("end_ns") != int(upper.timestamp()) * 1_000_000_000):
        raise ValueError("hosted export window does not match analysis window")
    if manifest.get("sha256") != hashlib.sha256(path.read_bytes()).hexdigest():
        raise ValueError("hosted export digest mismatch")


def summarize(rows):
    def usage_status(row):
        value = (row["summary"].get("usage") or {}).get("status")
        return value if isinstance(value, str) and value else "missing"

    known = [row for row in rows if row["api_equivalent_usd"] is not None]
    completed = [row for row in known if row["outcome"] == "completed"]
    token_keys = ("input_tokens", "cached_input_tokens", "output_tokens", "reasoning_output_tokens")
    totals = {key: sum((row["summary"].get("usage") or {}).get(key) or 0 for row in known) for key in token_keys}
    token_distributions = {key: distribution([(row["summary"].get("usage") or {})[key] for row in known
                                            if isinstance((row["summary"].get("usage") or {}).get(key), int)]) for key in token_keys}
    return {"attempts": len(rows), "completed_attempts": sum(row["outcome"] == "completed" for row in rows),
            "journals_skipped_oversize": sum(bool(row.get("journal_skipped_oversize")) for row in rows),
            "usage_status": dict(__import__("collections").Counter(usage_status(row) for row in rows)),
            "costable_attempts": len(known), "costable_completed": len(completed),
            "token_totals_available_usage": totals, "token_distributions_available_usage": token_distributions,
            "api_equivalent_total_usd_observed_rows": sum(row["api_equivalent_usd"] for row in known),
            "api_equivalent_cost_per_costable_attempt": statistics.mean(row["api_equivalent_usd"] for row in known) if known else None,
            "api_equivalent_cost_per_costable_completed": statistics.mean(row["api_equivalent_usd"] for row in completed) if completed else None,
            "api_equivalent_cost_distribution": distribution([row["api_equivalent_usd"] for row in known]),
            "actual_billed_usd": None, "subscription_allocation_usd": None,
            "infrastructure_allocation_usd": None, "ci_cd_allocation_usd": None}


def public_summary(rows, quality_sample, quality_results, start="2026-11-07", end="2026-12-07"):
    lower, upper = bounds(start, end)
    for row in rows:
        summary = row["summary"]
        # This reference model is meaningful only for Codex envelopes whose
        # model-level usage is not split across multiple models.
        usage = summary.get("usage") or {}
        model_usage = usage.get("model_usage") or []
        row["api_equivalent_usd"] = (cost(usage)
                                     if row["provider"] == "codex-bosun"
                                     and usage.get("source") in (None, "codex")
                                     and isinstance(model_usage, list) and len(model_usage) <= 1 else None)
    sources = {source: summarize([row for row in rows if row["source"] == source]) for source in sorted({row["source"] for row in rows})}
    segments = {}
    for source in sources:
        subset = [row for row in rows if row["source"] == source]
        segments[source] = {}
        for dimension in ("repo_hash", "provider", "version", "effort", "change_size"):
            groups = defaultdict(list)
            for row in subset:
                groups[row[dimension]].append(row)
            segments[source][dimension] = {name: {"attempts": len(group), "completed": sum(r["outcome"] == "completed" for r in group),
                                                  "costable": sum(r["api_equivalent_usd"] is not None for r in group),
                                                  "api_equivalent_usd_observed_rows": sum(r["api_equivalent_usd"] or 0 for r in group)}
                                           for name, group in sorted(groups.items())}
    joined = {path: row for row in rows if row["source"] == "local"
              for path in row.get("state_references", [str(Path(row["state_reference"]).resolve())])}
    sample = {(r["sample_id"], r["finding_id"]): r for r in quality_sample}
    reviews = {}
    valid = 0
    for result in quality_results:
        if result["validity"] != "valid":
            continue
        path = str(Path(sample[(result["sample_id"], result["finding_id"])]["state_reference"]).resolve())
        if path not in joined:
            raise ValueError("valid sampled finding has no matching local attempt")
        if joined[path]["api_equivalent_usd"] is not None:
            valid += 1
            reviews[joined[path].get("attempt_key", path)] = joined[path]
    joined_cost = sum(row["api_equivalent_usd"] for row in reviews.values())
    return {"schema_version": 1, "window_start": lower.isoformat().replace("+00:00", "Z"),
            "window_end": upper.isoformat().replace("+00:00", "Z"),
            "reference_api_price": PRICE, "reference_model_observed": False,
            "billing_basis": "API-equivalent reference scenario, not charged amount",
            "sources": sources, "segments": segments,
            "sample_valid_join": {"costable_valid_findings": valid, "costable_review_count": len(reviews),
                                  "api_equivalent_review_cost_usd": joined_cost,
                                  "api_equivalent_cost_per_joined_valid_finding_usd": joined_cost / valid if valid else None,
                                  "note": "Selected finding sample only; whole review cost counted once per review. Not population cost per valid defect."},
            "cost_per_verified_remediated_defect_usd": None,
            "notes": ["Cached input is a subset of total input; reasoning output is a subset of output and is not charged twice.",
                      "Partial and missing usage are excluded from full-cost estimates; unknown model/billing mode prevent an actual spend estimate.",
                      "Local and hosted source populations are separate and may overlap; never add their totals as distinct reviews."]}


def write_json(path, value):
    fd = os.open(path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as out:
        json.dump(value, out, indent=2, sort_keys=True)
        out.write("\n")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--state-dir", required=True, type=Path)
    p.add_argument("--journal-root", required=True, type=Path)
    p.add_argument("--hosted-usage", required=True, type=Path)
    p.add_argument("--sample-dir", required=True, type=Path)
    p.add_argument("--quality-dir", required=True, type=Path)
    p.add_argument("--out", required=True, type=Path)
    p.add_argument("--start", default="2026-11-07", help="inclusive UTC date")
    p.add_argument("--end", default="2026-12-07", help="exclusive UTC date")
    p.add_argument("--public-out", type=Path, help="optional sanitized aggregate JSON without repository buckets")
    args = p.parse_args()
    if not args.journal_root.is_absolute() or args.journal_root == Path("/"):
        p.error("journal root must be an absolute directory other than root")
    args.out.mkdir(mode=0o700, parents=True, exist_ok=True)
    if args.out.stat().st_mode & 0o077:
        p.error("output directory must be private (0700)")
    verify_hosted_window(args.hosted_usage, args.start, args.end)
    rows = local_rows(args.state_dir, args.journal_root, args.start, args.end) + hosted_rows(args.hosted_usage)
    sample = [json.loads(line) for line in (args.sample_dir / "finding-adjudication.jsonl").read_text().splitlines()]
    results = [json.loads(line) for line in (args.quality_dir / "findings-adjudication-results.jsonl").read_text().splitlines()]
    metrics = public_summary(rows, sample, results, args.start, args.end)
    write_json(args.out / "bosun-cost-metrics.json", metrics)
    if args.public_out:
        public = copy.deepcopy(metrics)
        for source in public["segments"].values():
            source.pop("repo_hash", None)
        public["repository_breakdown"] = "restricted export only; public hashes could identify private repositories"
        write_json(args.public_out, public)
    print(json.dumps({"local": metrics["sources"].get("local", {}).get("attempts", 0),
                      "hosted": metrics["sources"].get("hosted-loki", {}).get("attempts", 0),
                      "joined_valid": metrics["sample_valid_join"]["costable_valid_findings"]}))


if __name__ == "__main__":
    main()
