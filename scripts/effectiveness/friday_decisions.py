#!/usr/bin/env python3
"""Build a restricted human decision queue from frozen quality evidence.

The output contains private repository paths and claim text. Keep it outside Git.
"""

import argparse
import json
import os
from pathlib import Path

from private_output import private_dir
from verify_quality import verify


RELEASE_IDS = {
    ("cf9eb572809f5782a3ab", "F1"): {
        "contradictory_evidence": "At the reviewed revision, run-ID tag reuse exists; Claude's note says it does not. The publish-job ordering risk needs a concrete retry trace.",
        "question": "Can a retry of the older publish job overwrite a newer shared cask despite the run-ID tag lookup and concurrency group?",
        "recommended_verdict": "unresolved; retain as plausible until workflow replay",
    },
    ("9a9038b97fce0c9c2efb", "F2"): {
        "contradictory_evidence": "The run-ID tag lookup exists, contrary to Claude's note; the main-branch guard precedes it in the reviewed workflow.",
        "question": "Does a full-workflow retry after main advances exit before it can reuse the tag, and what release impact follows?",
        "recommended_verdict": "provisionally supported; verify retry semantics and materiality",
    },
    ("f8929cbc65ed4a87160f", "F2"): {
        "contradictory_evidence": "The reviewed later revision removes GORELEASER_CURRENT_TAG; Claude's invalid verdict says that binding exists. The earlier revision contains it.",
        "question": "At this exact later revision, can GoReleaser select a different tag on the same HEAD, and should this finding be valid?",
        "recommended_verdict": "Claude invalid verdict unsupported; re-adjudicate",
    },
}


def read_jsonl(path):
    return [json.loads(line) for line in path.read_text().splitlines() if line]


def build(sample_dir, quality_dir):
    originals = {(r["sample_id"], r["finding_id"]): r for r in read_jsonl(sample_dir / "finding-adjudication.jsonl")}
    assessments = {(r["sample_id"], r["finding_id"]): r for r in read_jsonl(quality_dir / "findings-adjudication-results.jsonl")}
    blinds = {r["sample_id"]: r for r in read_jsonl(sample_dir / "blind-review-candidates.jsonl")}
    source_map_path = sample_dir / "blind-source-map.jsonl"
    blind_sources = {r["sample_id"]: r for r in read_jsonl(source_map_path)} if source_map_path.exists() else {}
    misses = read_jsonl(quality_dir / "missed-defects.jsonl")
    flagged = {key for key, r in assessments.items() if r.get("human_adjudication_required") is True}
    if len(flagged) != 17 or flagged & set(RELEASE_IDS) or len(misses) != 8:
        raise ValueError("expected 17 flagged plus three distinct release claims")
    chosen = flagged | set(RELEASE_IDS)
    rows = []
    for key in chosen:
        original, assessment = originals[key], assessments[key]
        release = RELEASE_IDS.get(key)
        rows.append({
            "decision_id": f"finding:{key[0]}:{key[1]}", "kind": "Bosun finding",
            "priority": "P0" if release or original["severity"] in ("blocker", "high") else "P1",
            "repository": original["repository"], "base_revision": original["base_revision"],
            "reviewed_revision": original["reviewed_revision"], "original_bosun_claim": original["claim"],
            "original_bosun_rationale": original["rationale"],
            "independent_claude_assessment": assessment["validity"],
            "independent_claude_notes": assessment.get("notes"),
            "supporting_evidence": original["rationale"],
            "contradictory_or_missing_evidence": (release or {}).get("contradictory_evidence") or
                "No contradictory fact established in the ledger; Claude's notes identify context or source evidence to inspect.",
            "recommended_verdict": (release or {}).get("recommended_verdict") or
                ("provisionally valid; human impact check" if assessment["validity"] == "valid" else "unresolved; obtain full context"),
            "recommendation_confidence": "low" if release or assessment["validity"] == "uncertain" else "medium",
            "materiality": assessment.get("materiality"),
            "human_question": (release or {}).get("question") or
                "At the exact reviewed revision, is the claim correct, actionable and material under the applicable requirements?",
            "source_reference": original["state_reference"],
            "release_verdict_dispute": bool(release),
        })
    for miss in misses:
        original = blinds[miss["sample_id"]]
        rows.append({
            "decision_id": f"candidate:{miss['sample_id']}:{miss['blind_finding_id']}", "kind": "candidate missed defect",
            "priority": "P0" if miss.get("blind_finding_actionable") else "P2",
            "repository": original["repository"], "base_revision": original["base_revision"],
            "reviewed_revision": original["reviewed_revision"],
            "original_bosun_claim": "No findings were reported by Bosun for this review.",
            "independent_claude_assessment": miss["blind_finding_description"],
            "independent_claude_notes": miss.get("notes"),
            "supporting_evidence": "Claude-reported affected code: " + str(miss.get("blind_finding_affected_code") or "unspecified")
                + "; candidate mechanism: " + miss["blind_finding_description"],
            "contradictory_or_missing_evidence": "Candidate only; requirement, scale, runtime context and Bosun equivalence have not been independently verified."
                + (" Claude marked this speculative." if miss.get("blind_finding_speculative") else ""),
            "recommended_verdict": "candidate; verify before benchmark inclusion" if miss.get("blind_finding_actionable") else
                "likely nonactionable; confirm with domain owner",
            "recommendation_confidence": miss.get("blind_finding_confidence"),
            "materiality": "unverified; proposed severity " + miss.get("blind_finding_severity", "unknown"),
            "human_question": "Is this a real defect at the reviewed revision under an approved requirement, and did Bosun truly miss an equivalent claim?",
            "source_reference": blind_sources.get(miss["sample_id"], original).get("state_reference"),
            "release_verdict_dispute": False,
        })
    identities = [r["decision_id"] for r in rows]
    if len(rows) != 28 or len(set(identities)) != len(identities):
        raise ValueError("decision queue is incomplete or duplicated")
    return sorted(rows, key=lambda r: (r["priority"], r["kind"], r["decision_id"]))


def write_private(path, content):
    fd = os.open(path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
    os.fchmod(fd, 0o600)
    with os.fdopen(fd, "w") as out:
        out.write(content)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--sample-dir", type=Path, required=True)
    p.add_argument("--quality-dir", type=Path, required=True)
    p.add_argument("--baseline", type=Path, required=True)
    p.add_argument("--out", type=Path, required=True)
    args = p.parse_args()
    verify(args.sample_dir, args.quality_dir, args.baseline)
    private_dir(args.out)
    rows = build(args.sample_dir, args.quality_dir)
    write_private(args.out / "human-decision-queue.jsonl", "".join(json.dumps(r, sort_keys=True) + "\n" for r in rows))
    markdown = ["# Bosun Friday human adjudication queue", "", "28 distinct decisions: 17 flagged findings, eight candidate misses and three disputed release verdicts.",
                "All judgments below are provisional; Claude is the independent AI evaluator, not a human adjudicator.", ""]
    for row in rows:
        markdown.extend([f"## {row['priority']} {row['decision_id']}", "",
                         f"- Repository: `{row['repository']}`", f"- Base: `{row['base_revision']}`; reviewed: `{row['reviewed_revision']}`",
                         f"- Bosun claim: {row['original_bosun_claim']}", f"- Claude assessment: {row['independent_claude_assessment']}; {row.get('independent_claude_notes') or 'no note'}",
                         f"- Supporting evidence: {row.get('supporting_evidence') or 'none established'}",
                         f"- Contradictory or missing evidence: {row['contradictory_or_missing_evidence']}",
                         f"- Recommendation: {row['recommended_verdict']} (confidence: {row['recommendation_confidence']}; materiality: {row['materiality']})",
                         f"- Human question: {row['human_question']}", f"- Source: `{row['source_reference']}`", ""])
    write_private(args.out / "human-decision-queue.md", "\n".join(markdown))
    print(json.dumps({"decisions": len(rows), "flagged_findings": sum(r["kind"] == "Bosun finding" and not r["release_verdict_dispute"] for r in rows),
                      "candidate_misses": sum(r["kind"] == "candidate missed defect" for r in rows),
                      "release_disputes": sum(r["release_verdict_dispute"] for r in rows)}))


if __name__ == "__main__":
    main()
