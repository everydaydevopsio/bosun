#!/usr/bin/env python3
"""Verify the restricted independent quality ledgers against frozen sample inputs.

Outputs stay private because references and claims can identify private code.
"""

import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path


def load_jsonl(path):
    return [json.loads(line) for line in path.read_text().splitlines() if line]


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def unique_map(rows, key):
    result = {}
    for row in rows:
        identity = key(row)
        if identity in result:
            raise ValueError(f"duplicate identity: {identity}")
        result[identity] = row
    return result


def verify(sample_dir, result_dir, baseline=None):
    manifest = load_jsonl(sample_dir / "sample-manifest.jsonl")[0]
    sample_findings_path = sample_dir / "finding-adjudication.jsonl"
    sample_blind_path = sample_dir / "blind-review-candidates.jsonl"
    finding_path = result_dir / "findings-adjudication-results.jsonl"
    blind_path = result_dir / "blind-review-results.jsonl"
    missed_path = result_dir / "missed-defects.jsonl"
    declared = json.loads((result_dir / "quality-metrics.json").read_text())
    if sha256(sample_findings_path) != manifest["finding_sample_sha256"]:
        raise ValueError("finding sample digest mismatch")
    if sha256(sample_blind_path) != manifest["blind_sample_sha256"]:
        raise ValueError("blind sample digest mismatch")
    source_map = sample_dir / "blind-source-map.jsonl"
    if "blind_source_map_sha256" in manifest and sha256(source_map) != manifest["blind_source_map_sha256"]:
        raise ValueError("blind source map digest mismatch")
    if sha256(finding_path) != declared["data_provenance"]["finding_adjudication_sha256"]:
        raise ValueError("finding ledger digest mismatch")
    if sha256(missed_path) != declared["data_provenance"]["missed_defects_sha256"]:
        raise ValueError("missed-defect ledger digest mismatch")
    expected_blind_digest = declared["data_provenance"].get("blind_results_sha256")
    if baseline is not None:
        published = json.loads(baseline.read_text())["independent_claude_quality_sample"]["blind_ledger_digest_sha256"]
        if expected_blind_digest is not None and expected_blind_digest != published:
            raise ValueError("blind ledger provenance sources disagree")
        expected_blind_digest = published
    if expected_blind_digest is not None and sha256(blind_path) != expected_blind_digest:
        raise ValueError("blind results digest mismatch")
    sample_findings = unique_map(load_jsonl(sample_findings_path), lambda r: (r["sample_id"], r["finding_id"]))
    finding_results = unique_map(load_jsonl(finding_path), lambda r: (r["sample_id"], r["finding_id"]))
    sample_blind = unique_map(load_jsonl(sample_blind_path), lambda r: r["sample_id"])
    blind_results = unique_map(load_jsonl(blind_path), lambda r: r["sample_id"])
    missed = unique_map(load_jsonl(missed_path), lambda r: (r["sample_id"], r["blind_finding_id"]))
    if set(sample_findings) != set(finding_results) or set(sample_blind) != set(blind_results):
        raise ValueError("sample/result identities do not match")
    for identity, result in finding_results.items():
        original = sample_findings[identity]
        for field in ("base_revision", "reviewed_revision", "severity"):
            if result[field] != original[field]:
                raise ValueError(f"{field} mismatch for {identity}")
        if result.get("evaluator") != "claude-sonnet-4-6":
            raise ValueError(f"unexpected evaluator for {identity}")
    blind_finding_keys = {(sample_id, f["id"]) for sample_id, row in blind_results.items() for f in row.get("findings", [])}
    if blind_finding_keys != set(missed):
        raise ValueError("blind finding and missed-defect ledgers differ")
    for (sample_id, _), row in missed.items():
        original = sample_blind[sample_id]
        for field in ("base_revision", "reviewed_revision", "repository"):
            if row[field] != original[field]:
                raise ValueError(f"missed-defect {field} mismatch")
        if row.get("evaluator") != "claude-sonnet-4-6":
            raise ValueError("missed-defect evaluator mismatch")
    validity = Counter(row["validity"] for row in finding_results.values())
    expected = {name: declared["precision"][name + "_findings"]
                for name in ("valid", "invalid", "uncertain", "unverifiable")}
    if {name: validity[name] for name in expected} != expected or set(validity) - set(expected):
        raise ValueError(f"unexpected finding distribution: {dict(validity)}")
    flagged = [row for row in finding_results.values() if row.get("human_adjudication_required") is True]
    if len(flagged) != declared["human_adjudication_required"]["count"]:
        raise ValueError("human decision count mismatch")
    if len(finding_results) != manifest["finding_sample"] or len(blind_results) != manifest["blind_clean_sample"]:
        raise ValueError("sample size mismatch")
    adjudicated = validity["valid"] + validity["invalid"]
    precision = validity["valid"] / adjudicated if adjudicated else None
    reported_precision = round(precision, 4) if precision is not None else None
    if reported_precision != declared["precision"]["precision_adjudicated"]:
        raise ValueError("precision mismatch")
    # File creation/modification time supports ordering; it cannot prove what
    # inputs the evaluator had access to during each phase.
    phase_order_supported = blind_path.stat().st_mtime < finding_path.stat().st_mtime
    summary = {
        "schema_version": 1, "evaluator": "claude-sonnet-4-6",
        "finding_sample": len(finding_results), "validity": dict(validity),
        "adjudicated_precision": precision, "human_decisions": len(flagged),
        "flagged_validity": dict(Counter(row["validity"] for row in flagged)),
        "blind_reviews": len(blind_results),
        "blind_unverifiable": sum(not row.get("verifiable") for row in blind_results.values()),
        "candidate_missed_defects": len(missed),
        "reviews_with_candidates": len({key[0] for key in missed}),
        "actionable_candidates": sum(row.get("blind_finding_actionable") is True for row in missed.values()),
        "verified_missed_defects": 0,
        "phase_order_supported_by_file_mtime": phase_order_supported,
        "phase_order_proven": False,
        "finding_ledger_sha256": sha256(finding_path),
        "blind_ledger_sha256": sha256(blind_path),
        "blind_ledger_digest_verified": expected_blind_digest is not None,
        "missed_ledger_sha256": sha256(missed_path),
        "note": "Candidate misses and Claude verdicts are not human-verified defects; results 63-100 carry the evaluator's mapping caveat.",
    }
    decision_queue = []
    for row in flagged:
        original = sample_findings[(row["sample_id"], row["finding_id"])]
        decision_queue.append({"kind": "finding", "sample_id": row["sample_id"], "finding_id": row["finding_id"],
                               "validity": row["validity"], "severity": row["severity"],
                               "repository": original["repository"], "base_revision": original["base_revision"],
                               "reviewed_revision": original["reviewed_revision"], "claim": original["claim"],
                               "decision": "confirm validity and materiality at exact reviewed revision",
                               "source_reference": original["state_reference"]})
    for row in missed.values():
        decision_queue.append({"kind": "candidate_miss", "sample_id": row["sample_id"],
                               "finding_id": row["blind_finding_id"], "severity": row["blind_finding_severity"],
                               "confidence": row["blind_finding_confidence"],
                               "actionable": row["blind_finding_actionable"],
                               "repository": row["repository"], "base_revision": row["base_revision"],
                               "reviewed_revision": row["reviewed_revision"],
                               "claim": row["blind_finding_description"],
                               "decision": "verify defect, affected requirement, Bosun equivalence, and remediation evidence"})
    decision_queue.sort(key=lambda row: (row["kind"] != "candidate_miss", row.get("actionable") is not True,
                                         row.get("severity") not in ("blocker", "high"), row["sample_id"], row["finding_id"]))
    return summary, decision_queue


def private_write(path, rows):
    fd = os.open(path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as out:
        for row in rows:
            out.write(json.dumps(row, sort_keys=True) + "\n")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--sample-dir", required=True, type=Path)
    p.add_argument("--result-dir", required=True, type=Path)
    p.add_argument("--baseline", type=Path, help="published digest reference for a source ledger without its own blind digest")
    p.add_argument("--out", required=True, type=Path)
    args = p.parse_args()
    args.out.mkdir(mode=0o700, parents=True, exist_ok=True)
    if args.out.stat().st_mode & 0o077:
        p.error("output directory must be private (0700)")
    summary, queue = verify(args.sample_dir, args.result_dir, args.baseline)
    private_write(args.out / "quality-verification.jsonl", [summary])
    private_write(args.out / "quality-decision-queue.jsonl", queue)
    print(json.dumps({"finding_sample": summary["finding_sample"], "precision": round(summary["adjudicated_precision"], 4),
                      "human_findings": summary["human_decisions"], "candidate_misses": summary["candidate_missed_defects"],
                      "queue_items": len(queue), "phase_order_proven": summary["phase_order_proven"]}))


if __name__ == "__main__":
    main()
