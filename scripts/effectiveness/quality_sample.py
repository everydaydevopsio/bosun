#!/usr/bin/env python3
"""Create a deterministic, restricted adjudication handoff from local Bosun state.

The output contains private repository and finding details. Never commit it.
"""

import argparse
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path

from utc_window import bounds, includes, instant


def rank(seed, item):
    return hashlib.sha256((seed + "\0" + item).encode()).hexdigest()


def bucket(lines):
    if lines is None:
        return "unknown"
    if lines <= 100:
        return "0-100"
    if lines <= 500:
        return "101-500"
    if lines <= 800:
        return "501-800"
    return "801+"


def select(items, limit, seed):
    groups = {}
    for item in items:
        groups.setdefault(item["stratum"], []).append(item)
    for group in groups.values():
        group.sort(key=lambda x: rank(seed, x["sample_id"]))
    chosen = []
    while groups and len(chosen) < limit:
        for key in sorted(groups, key=lambda x: rank(seed, x)):
            if len(chosen) >= limit:
                break
            chosen.append(groups[key].pop(0))
            if not groups[key]:
                del groups[key]
    return chosen


def write_private(path, rows):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as out:
        for row in rows:
            out.write(json.dumps(row, sort_keys=True) + "\n")


def rows_digest(rows):
    payload = "".join(json.dumps(row, sort_keys=True) + "\n" for row in rows)
    return hashlib.sha256(payload.encode()).hexdigest()


def parse_object(value):
    try:
        parsed = json.loads(value or "{}")
    except (TypeError, json.JSONDecodeError):
        return {}
    return parsed if isinstance(parsed, dict) else {}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", required=True, type=Path)
    parser.add_argument("--journal-root", type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--start", default="2026-11-07")
    parser.add_argument("--end", default="2026-12-07")
    parser.add_argument("--seed", default="bosun-eval-2026-12-08-v1")
    args = parser.parse_args()
    if args.journal_root and (not args.journal_root.is_absolute() or args.journal_root == Path("/")):
        parser.error("journal root must be an absolute directory other than root")
    args.out.mkdir(mode=0o700, parents=True, exist_ok=True)
    if args.out.stat().st_mode & 0o077:
        parser.error("output directory must be private (0700)")
    findings, clean = [], []
    chosen = {}
    lower, upper = bounds(args.start, args.end)
    for path in sorted(args.state_dir.rglob("*.json")):
        state = parse_object(path.read_text(errors="replace"))
        if not includes(state.get("Started"), lower, upper):
            continue
        journal = {}
        terminal_outcome = ""
        terminal_time = None
        snapshot = Path(state.get("Snapshot") or "/")
        if (not state.get("Outcome") or not state.get("Usage") or not state.get("Structured") or
                not state.get("Coverage")) and args.journal_root and snapshot.parent == args.journal_root:
            journal_path = Path(str(snapshot) + ".events")
            if journal_path.is_file() and not journal_path.is_symlink() and journal_path.stat().st_size <= 4 << 20:
                seq = 0
                for line in journal_path.read_text(errors="replace").splitlines():
                    try:
                        event = json.loads(line)
                    except json.JSONDecodeError:
                        continue
                    if isinstance(event, dict) and event.get("bosun_event") == 1 and event.get("run") == state.get("Job") and isinstance(event.get("seq"), int) and event["seq"] > seq:
                        seq = event["seq"]
                        journal[event.get("type")] = event.get("message")
                        if event.get("type") in ("completed", "failed", "timed_out", "cancelled"):
                            terminal_outcome = event["type"]
                            terminal_time = event.get("time")
        outcome = state.get("Outcome") or terminal_outcome
        usage = parse_object(state.get("Usage") or journal.get("usage"))
        run_id, pod_uid = usage.get("run_id"), usage.get("pod_uid", "")
        key = (run_id + "/" + pod_uid) if isinstance(run_id, str) and run_id and isinstance(pod_uid, str) else state.get("Job")
        if not key:
            continue
        finished = instant(state.get("Finished"))
        if finished is not None and finished.year == 1:
            finished = None
        if not state.get("Outcome"):
            finished = finished or instant(terminal_time)
        finished = finished or datetime.min.replace(tzinfo=timezone.utc)
        candidate_rank = (outcome in ("completed", "failed", "timed_out", "cancelled"), finished, str(path))
        if outcome != "completed":
            if key not in chosen or candidate_rank > chosen[key][0]:
                chosen[key] = (candidate_rank, [], None)
            continue
        structured = parse_object(state.get("Structured") or journal.get("findings"))
        if structured.get("schema_version") != 1 or not isinstance(structured.get("findings"), list):
            if key not in chosen or candidate_rank > chosen[key][0]:
                chosen[key] = (candidate_rank, [], None)
            continue
        coverage = parse_object(state.get("Coverage") or journal.get("coverage"))
        reviewable = (coverage.get("diff") or {}).get("reviewable") or {}
        lines = reviewable.get("additions", 0) + reviewable.get("deletions", 0) if reviewable else None
        common = {
            "repository": state.get("Repo"), "reviewed_revision": state.get("ReviewedSHA"),
            "base_revision": state.get("BaseSHA"), "merge_base_revision": state.get("MergeBase"),
            "provider": state.get("Provider"), "effort": usage.get("effort"),
            "change_size_lines": lines, "state_reference": str(path),
            "snapshot_reference": state.get("Snapshot"),
        }
        if not common["repository"] or not common["reviewed_revision"] or not common["base_revision"]:
            continue
        candidate_findings, candidate_clean = [], None
        if structured["findings"]:
            for finding in structured["findings"]:
                identity = key + "/" + finding.get("id", "")
                candidate_findings.append({**common, "sample_id": rank(args.seed, identity)[:20],
                                 "finding_id": finding.get("id"), "finding_path": finding.get("path"),
                                 "finding_line": finding.get("line"), "severity": finding.get("severity"),
                                 "claim": finding.get("title"), "rationale": finding.get("body"),
                                 "stratum": "/".join([state.get("Provider") or "unknown", finding.get("severity") or "unknown", bucket(lines)])})
        else:
            candidate_clean = {**common, "sample_id": rank(args.seed, key)[:20],
                               "stratum": "/".join([state.get("Provider") or "unknown", bucket(lines)])}
        if key not in chosen or candidate_rank > chosen[key][0]:
            chosen[key] = (candidate_rank, candidate_findings, candidate_clean)
    for _, candidate_findings, candidate_clean in chosen.values():
        findings.extend(candidate_findings)
        if candidate_clean is not None:
            clean.append(candidate_clean)
    selected_findings = select(findings, 100, args.seed)
    selected_clean = select(clean, 20, args.seed)
    # The blind file has no pointer to state or snapshots that could reveal
    # Bosun's output. Keep source references in a separate restricted mapping.
    blind = [{k: v for k, v in row.items() if k not in ("stratum", "state_reference", "snapshot_reference")}
             for row in selected_clean]
    blind_sources = [{"sample_id": row["sample_id"], "state_reference": row["state_reference"],
                      "snapshot_reference": row["snapshot_reference"]} for row in selected_clean]
    write_private(args.out / "finding-adjudication.jsonl", selected_findings)
    write_private(args.out / "blind-review-candidates.jsonl", blind)
    write_private(args.out / "blind-source-map.jsonl", blind_sources)
    manifest = {"seed": args.seed, "window_start": args.start, "window_end": args.end,
                "finding_population": len(findings), "finding_sample": len(selected_findings),
                "clean_population": len(clean), "blind_clean_sample": len(selected_clean),
                "finding_sample_sha256": rows_digest(selected_findings),
                "blind_sample_sha256": rows_digest(blind),
                "blind_source_map_sha256": rows_digest(blind_sources),
                "stratification": "provider/severity/change-size for findings; provider/change-size for clean reviews"}
    write_private(args.out / "sample-manifest.jsonl", [manifest])
    print(json.dumps({k: manifest[k] for k in ("finding_population", "finding_sample", "clean_population", "blind_clean_sample")}))


if __name__ == "__main__":
    main()
