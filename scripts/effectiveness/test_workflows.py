"""Contract tests for the private evaluation handoff and telemetry readers."""

import hashlib
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import friday_decisions
import github_heads
import loki_usage
import quality_sample
import verify_quality


def write_jsonl(path, rows):
    path.write_text("".join(json.dumps(row) + "\n" for row in rows))


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


class EvaluationWorkflowTest(unittest.TestCase):
    def test_reproduction_guide_expands_private_output_paths(self):
        guide = (Path(__file__).parents[2] / "docs" / "effectiveness-evaluation.md").read_text()
        self.assertNotIn(chr(92) + chr(34), guide)
        expressions = re.findall(r'"\$\{BOSUN_EVAL_ROOT\}/[A-Za-z0-9_./-]+"', guide)
        self.assertGreaterEqual(len(expressions), 18)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            env = {**os.environ, "BOSUN_EVAL_ROOT": str(root)}
            for expression in expressions:
                expanded = subprocess.check_output(["bash", "-c", f"printf '%s' {expression}"],
                                                   env=env, text=True)
                self.assertTrue(Path(expanded).is_relative_to(root), expression)

    def test_sampler_skips_malformed_duplicate_and_journal_rows(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journal, out = root / "state", root / "journal", root / "out"
            state.mkdir()
            journal.mkdir()
            base = {"Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
                    "Repo": "example/repo", "ReviewedSHA": "head", "BaseSHA": "base",
                    "Usage": json.dumps({"run_id": "same", "pod_uid": "pod"})}
            (state / "a.json").write_text(json.dumps({**base, "Job": "a", "Structured": "broken"}))
            (state / "z.json").write_text(json.dumps({**base, "Job": "z",
                "Structured": json.dumps({"schema_version": 1, "findings": [{"id": "F1", "severity": "high"}]})}))
            (state / "bad-utf8.json").write_bytes(b"\xff\xfe")
            (state / "journal.json").write_text(json.dumps({"Job": "journal", "Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
                "Snapshot": str(journal / "journal"), "Repo": "example/repo", "ReviewedSHA": "head",
                "BaseSHA": "base", "Structured": json.dumps({"schema_version": 1, "findings": []})}))
            (journal / "journal.events").write_bytes(b"[]\n\xff\n")
            with patch.object(sys, "argv", ["quality_sample", "--state-dir", str(state),
                                          "--journal-root", str(journal), "--out", str(out)]):
                quality_sample.main()
            manifest = json.loads((out / "sample-manifest.jsonl").read_text())
            self.assertEqual(manifest["finding_population"], 1)
            self.assertEqual(manifest["clean_population"], 1)

    def test_github_commit_screen_marks_possible_250_commit_truncation(self):
        commits = [{"sha": f"{i:040x}", "commit": {"committer": {"date": "2026-11-10T00:00:00Z"}}}
                   for i in range(250)]
        with patch.object(github_heads, "api", return_value=commits):
            result = github_heads.inspect(("https://api.github.com/repos/example/repo", "1", "a", "b"),
                                          "2026-11-07", "2026-12-07")
        self.assertTrue(result["commits_truncated"])
        self.assertEqual(result["commit_count_observed"], 250)
        with patch.object(github_heads, "api", return_value=commits[:249]):
            smaller = github_heads.inspect(("https://api.github.com/repos/example/repo", "1", "a", "b"),
                                           "2026-11-07", "2026-12-07")
        self.assertFalse(smaller["commits_truncated"])

    def test_sampler_chooses_latest_complete_duplicate(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, out = root / "state", root / "out"
            state.mkdir()
            base = {"Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
                    "Repo": "example/repo", "ReviewedSHA": "head", "BaseSHA": "base",
                    "Usage": json.dumps({"run_id": "same", "pod_uid": "pod"})}
            for name, finish, finding_id in (("a", "2026-11-10T00:01:00Z", "F1"),
                                             ("z", "2026-11-10T00:02:00Z", "F2")):
                row = {**base, "Job": name, "Finished": finish,
                       "Structured": json.dumps({"schema_version": 1, "findings": [{"id": finding_id}]})}
                (state / f"{name}.json").write_text(json.dumps(row))
            with patch.object(sys, "argv", ["quality_sample", "--state-dir", str(state), "--out", str(out)]):
                quality_sample.main()
            finding = json.loads((out / "finding-adjudication.jsonl").read_text())
            self.assertEqual(finding["finding_id"], "F2")

    def test_sampler_does_not_resurrect_completed_duplicate_after_failure(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, out = root / "state", root / "out"
            state.mkdir()
            shared = {"Started": "2026-11-10T00:00:00Z", "Repo": "example/repo",
                      "ReviewedSHA": "head", "BaseSHA": "base",
                      "Usage": json.dumps({"run_id": "same", "pod_uid": "pod"})}
            for name, outcome, finished in (("a", "completed", "2026-11-10T00:01:00Z"),
                                            ("z", "failed", "2026-11-10T00:02:00Z")):
                (state / f"{name}.json").write_text(json.dumps({**shared, "Job": name,
                    "Outcome": outcome, "Finished": finished,
                    "Structured": json.dumps({"schema_version": 1, "findings": [{"id": "F1"}]})}))
            with patch.object(sys, "argv", ["quality_sample", "--state-dir", str(state), "--out", str(out)]):
                quality_sample.main()
            manifest = json.loads((out / "sample-manifest.jsonl").read_text())
            self.assertEqual((manifest["finding_population"], manifest["clean_population"]), (0, 0))

    def test_github_head_screen_records_partial_failures(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            root.chmod(0o700)
            candidates, out = root / "candidates.tsv", root / "screen.jsonl"
            candidates.write_text("https://api.github.com/repos/example/repo\t1\ta\tb\n")
            with patch.object(sys, "argv", ["github_heads", "--candidates", str(candidates), "--out", str(out)]), \
                    patch.object(github_heads, "inspect", side_effect=ValueError("synthetic API error")):
                with self.assertRaises(SystemExit):
                    github_heads.main()
            row = json.loads(out.read_text())
            self.assertFalse(row["inspected"])
            self.assertEqual(row["error_type"], "ValueError")

    def test_stratified_sample_is_deterministic_and_blind_file_hides_labels(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, out = root / "state", root / "out"
            state.mkdir()
            for name, findings in (("finding", [{"id": "F1", "severity": "high", "title": "claim"}]),
                                   ("clean", [])):
                value = {"Job": name, "Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
                         "Repo": "example/repo", "ReviewedSHA": "head", "BaseSHA": "base",
                         "Provider": "codex-bosun", "Usage": "malformed" if name == "finding" else "",
                         "Coverage": "malformed" if name == "finding" else "",
                         "Structured": json.dumps({"schema_version": 1, "findings": findings})}
                (state / f"{name}.json").write_text(json.dumps(value))
            (state / "invalid.json").write_text("not JSON")
            (state / "expired.json").write_text(json.dumps({"Job": "expired", "Started": "2026-11-10T00:00:00Z",
                                                             "Snapshot": str(root / "missing-snapshot")}))
            with patch.object(sys, "argv", ["quality_sample", "--state-dir", str(state), "--out", str(out)]):
                quality_sample.main()
            manifest = json.loads((out / "sample-manifest.jsonl").read_text())
            self.assertEqual((manifest["finding_population"], manifest["clean_population"]), (1, 1))
            self.assertEqual(manifest["finding_sample_sha256"], digest(out / "finding-adjudication.jsonl"))
            self.assertEqual(manifest["blind_sample_sha256"], digest(out / "blind-review-candidates.jsonl"))
            self.assertEqual(manifest["blind_source_map_sha256"], digest(out / "blind-source-map.jsonl"))
            self.assertNotIn("findings", (out / "blind-review-candidates.jsonl").read_text())
            self.assertNotIn("state_reference", (out / "blind-review-candidates.jsonl").read_text())
            self.assertNotIn("snapshot_reference", (out / "blind-review-candidates.jsonl").read_text())
            self.assertEqual((out / "blind-review-candidates.jsonl").stat().st_mode & 0o777, 0o600)

    def test_quality_ledgers_reconcile_without_promoting_ai_to_human(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sample, results = root / "sample", root / "results"
            sample.mkdir()
            results.mkdir()
            release_ids = list(friday_decisions.RELEASE_IDS)
            ids = [f"s{i:03d}" for i in range(97)] + [item[0] for item in release_ids]
            findings, adjudications = [], []
            validity = ["valid"] * 52 + ["invalid"] + ["uncertain"] * 12 + ["unverifiable"] * 35
            for i, (sample_id, verdict) in enumerate(zip(ids, validity)):
                finding_id = release_ids[i - 97][1] if i >= 97 else "F1"
                common = {"sample_id": sample_id, "finding_id": finding_id, "base_revision": "base",
                          "reviewed_revision": "head", "severity": "high"}
                findings.append({**common, "repository": "example/repo", "claim": "claim", "rationale": "evidence",
                                 "state_reference": "restricted/state"})
                adjudications.append({**common, "validity": verdict, "evaluator": "claude-sonnet-4-6",
                                      "human_adjudication_required": i < 17})
            blinds = [{"sample_id": f"b{i}", "base_revision": "base", "reviewed_revision": "head",
                       "repository": "example/repo", "state_reference": "restricted/state"} for i in range(20)]
            blind_results, missed = [], []
            for i, original in enumerate(blinds):
                candidate = {"id": "C1"} if i < 8 else None
                blind_results.append({"sample_id": original["sample_id"], "verifiable": i >= 7,
                                      "findings": [candidate] if candidate else []})
                if candidate:
                    missed.append({**original, "blind_finding_id": "C1", "evaluator": "claude-sonnet-4-6",
                                   "blind_finding_description": "candidate", "blind_finding_severity": "high",
                                   "blind_finding_confidence": "medium", "blind_finding_actionable": i < 3})
            write_jsonl(sample / "finding-adjudication.jsonl", findings)
            write_jsonl(sample / "blind-review-candidates.jsonl", blinds)
            write_jsonl(results / "findings-adjudication-results.jsonl", adjudications)
            write_jsonl(results / "blind-review-results.jsonl", blind_results)
            write_jsonl(results / "missed-defects.jsonl", missed)
            write_jsonl(sample / "sample-manifest.jsonl", [{
                "finding_sample_sha256": digest(sample / "finding-adjudication.jsonl"),
                "blind_sample_sha256": digest(sample / "blind-review-candidates.jsonl"),
                "finding_sample": 100, "blind_clean_sample": 20,
            }])
            (results / "quality-metrics.json").write_text(json.dumps({
                "data_provenance": {"finding_adjudication_sha256": digest(results / "findings-adjudication-results.jsonl"),
                                    "missed_defects_sha256": digest(results / "missed-defects.jsonl")},
                "human_adjudication_required": {"count": 17},
                "precision": {"precision_adjudicated": round(52 / 53, 4), "valid_findings": 52,
                              "invalid_findings": 1, "uncertain_findings": 12, "unverifiable_findings": 35},
            }))
            summary, queue = verify_quality.verify(sample, results)
            self.assertEqual((summary["finding_sample"], summary["candidate_missed_defects"]), (100, 8))
            self.assertFalse(summary["phase_order_proven"])
            self.assertEqual(len(queue), 25)
            baseline = root / "baseline.json"
            baseline.write_text(json.dumps({"independent_claude_quality_sample": {
                "blind_ledger_digest_sha256": digest(results / "blind-review-results.jsonl")}}))
            verified, _ = verify_quality.verify(sample, results, baseline)
            self.assertTrue(verified["blind_ledger_digest_verified"])
            with patch.object(sys, "argv", ["friday_decisions", "--sample-dir", str(sample),
                                            "--quality-dir", str(results), "--baseline", str(baseline),
                                            "--out", str(root / "queue")]):
                friday_decisions.main()
            self.assertEqual(len((root / "queue" / "human-decision-queue.jsonl").read_text().splitlines()), 28)
            original_finding = (results / "findings-adjudication-results.jsonl").read_bytes()
            (results / "findings-adjudication-results.jsonl").write_bytes(original_finding + b"\n")
            with patch.object(sys, "argv", ["friday_decisions", "--sample-dir", str(sample),
                                            "--quality-dir", str(results), "--baseline", str(baseline),
                                            "--out", str(root / "tampered-queue")]):
                with self.assertRaisesRegex(ValueError, "finding ledger digest mismatch"):
                    friday_decisions.main()
            self.assertFalse((root / "tampered-queue").exists())
            (results / "findings-adjudication-results.jsonl").write_bytes(original_finding)
            write_jsonl(results / "blind-review-results.jsonl", blind_results[:-1])
            with self.assertRaisesRegex(ValueError, "blind results digest mismatch"):
                verify_quality.verify(sample, results, baseline)
            write_jsonl(results / "blind-review-results.jsonl", blind_results)
            decisions = friday_decisions.build(sample, results)
            self.assertEqual(len(decisions), 28)
            self.assertEqual(len({row["decision_id"] for row in decisions}), 28)
            self.assertTrue(all("human_confirmed" not in row for row in decisions))
            write_jsonl(sample / "blind-source-map.jsonl", [{"sample_id": row["sample_id"],
                                                               "state_reference": row["state_reference"]} for row in blinds])
            write_jsonl(sample / "blind-review-candidates.jsonl", [{k: v for k, v in row.items()
                                                                       if k != "state_reference"} for row in blinds])
            mapped = friday_decisions.build(sample, results)
            self.assertTrue(all(row["source_reference"] == "restricted/state" for row in mapped
                                if row["kind"] == "candidate missed defect"))
            adjudications[97]["human_adjudication_required"] = True
            write_jsonl(results / "findings-adjudication-results.jsonl", adjudications)
            with self.assertRaisesRegex(ValueError, "17 flagged plus three distinct"):
                friday_decisions.build(sample, results)
            adjudications[97]["human_adjudication_required"] = False
            write_jsonl(results / "findings-adjudication-results.jsonl", adjudications)
            write_jsonl(sample / "blind-review-candidates.jsonl", blinds)
            adjudications[0]["validity"] = "contradictory"
            write_jsonl(results / "findings-adjudication-results.jsonl", adjudications)
            declared = json.loads((results / "quality-metrics.json").read_text())
            declared["data_provenance"]["finding_adjudication_sha256"] = digest(results / "findings-adjudication-results.jsonl")
            (results / "quality-metrics.json").write_text(json.dumps(declared))
            with self.assertRaisesRegex(ValueError, "unexpected finding distribution"):
                verify_quality.verify(sample, results)

    def test_loki_reader_filters_non_usage_events_and_enforces_response_limit(self):
        records = [["2", json.dumps({"event": "other", "metrics": {"x": 1}})],
                   ["1", json.dumps({"event": "bosun.review.usage", "metrics": {"run_id": "r"}})]]
        payload = json.dumps({"status": "success", "data": {"result": [{"values": records}]}}).encode()
        with patch.object(loki_usage, "urlopen", return_value=io.BytesIO(payload)):
            rows, raw_count, last_timestamp = loki_usage.fetch_page("http://localhost", 0, 3, 100)
        self.assertEqual([row["loki_timestamp_ns"] for row in rows], ["1"])
        self.assertEqual((raw_count, last_timestamp), (2, "2"))
        with patch.object(loki_usage, "urlopen", return_value=io.BytesIO(b"x" * ((16 << 20) + 1))):
            with self.assertRaisesRegex(ValueError, "exceeded 16 MiB"):
                loki_usage.fetch_page("http://localhost", 0, 3, 100)

    def test_loki_pagination_counts_raw_matches_and_fails_on_saturated_boundary(self):
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory) / "export"
            first = ([{"loki_timestamp_ns": "1", "metrics": {"run_id": "one", "pod_uid": "pod"}}], 2, "2")
            second = ([{"loki_timestamp_ns": "2", "metrics": {"run_id": "two", "pod_uid": "pod"}}], 1, "2")
            argv = ["loki_usage", "--out", str(out), "--start-ns", "0", "--end-ns", "3", "--page-limit", "2"]
            with patch.object(sys, "argv", argv), patch.object(loki_usage, "fetch_page", side_effect=[first, second]):
                loki_usage.main()
            self.assertEqual(len((out / "hosted-usage-events.jsonl").read_text().splitlines()), 2)
            manifest = json.loads((out / "hosted-usage-manifest.jsonl").read_text())
            self.assertEqual((manifest["pages"], manifest["events"]), (2, 2))
            with patch.object(sys, "argv", argv), patch.object(loki_usage, "fetch_page", return_value=([], 2, "0")):
                with self.assertRaisesRegex(ValueError, "boundary is saturated"):
                    loki_usage.main()

    def test_github_commit_dates_are_not_treated_as_push_times(self):
        candidate = ("https://api.github.com/repos/example/repo", "7", "created", "updated")
        commits = [{"sha": "old", "commit": {"committer": {"date": "2026-11-06T23:59:59Z"}}},
                   {"sha": "new", "commit": {"committer": {"date": "2026-11-07T00:00:00Z"}}}]
        with patch.object(github_heads, "api", return_value=commits):
            result = github_heads.inspect(candidate, "2026-11-07T00:00:00Z", "2026-12-07T00:00:00Z")
        self.assertEqual(result["commit_count_observed"], 2)
        self.assertEqual(result["window_commit_dates"], [{"sha": "new", "committed_at": "2026-11-07T00:00:00Z"}])
        with self.assertRaisesRegex(ValueError, "repository path"):
            github_heads.inspect(("bad-url", "7", "created", "updated"), "2026-11-07", "2026-12-07")


if __name__ == "__main__":
    unittest.main()
