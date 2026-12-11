import unittest
import tempfile
import json
import hashlib
import contextlib
import io
import sys
from pathlib import Path
from unittest.mock import patch

from analyze_costs import PRICE, cost, hosted_rows, local_rows, public_summary, summarize
from friday_decisions import write_private
from verify_quality import unique_map, verify
from utc_window import bounds, includes
from evidence_fields import attempt_key, reviewable_lines
from private_output import private_dir
import verify_quality


class CostSemanticsTest(unittest.TestCase):
    def test_nanosecond_utc_window_timestamps(self):
        lower, upper = bounds("2026-11-07", "2026-12-07")
        self.assertTrue(includes("2026-11-07T00:00:00.123456789Z", lower, upper))
        self.assertTrue(includes("2026-11-06T20:00:00.123456789-04:00", lower, upper))
        self.assertFalse(includes("2026-11-06T19:59:59.999999999-04:00", lower, upper))

    def test_optional_identity_and_coverage_fields_match_extractor(self):
        self.assertEqual(attempt_key({"run_id": "r", "pod_uid": "p"}, "job"), "r/p")
        self.assertEqual(attempt_key({"run_id": "r", "pod_uid": None}, "job"), "job")
        self.assertEqual(attempt_key({"run_id": 5, "pod_uid": "p"}, "job"), "job")
        self.assertIsNone(reviewable_lines({"diff": {"reviewable": {}}}))
        self.assertEqual(reviewable_lines({"schema_version": 1, "diff": {"reviewable": {}}}), 0)
        self.assertIsNone(reviewable_lines({"schema_version": 1, "diff": {"reviewable": {"additions": "bad"}}}))

    def test_private_output_rejects_relative_and_git_checkout(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with self.assertRaisesRegex(ValueError, "absolute"):
                private_dir(Path("relative"))
            (root / ".git").mkdir()
            (root / ".git" / "HEAD").write_text("ref: refs/heads/main\n")
            with self.assertRaisesRegex(ValueError, "Git worktree"):
                private_dir(root / "out")
            self.assertFalse((root / "out").exists())

    def test_null_usage_status_is_counted_as_missing_and_json_safe(self):
        row = {"api_equivalent_usd": None, "outcome": "unknown", "summary": {"usage": {"status": None}}}
        summary = summarize([row])
        self.assertEqual(summary["usage_status"], {"missing": 1})
        json.dumps(summary, sort_keys=True)
        row["summary"]["usage"]["status"] = {"malformed": True}
        self.assertEqual(summarize([row])["usage_status"], {"missing": 1})

    def test_utc_window_uses_instants_across_local_offsets(self):
        lower, upper = bounds("2026-11-07", "2026-12-07")
        self.assertTrue(includes("2026-11-06T20:00:00-04:00", lower, upper))
        self.assertFalse(includes("2026-11-06T19:59:59-04:00", lower, upper))
        self.assertFalse(includes("2026-12-06T21:00:00-05:00", lower, upper))
        self.assertFalse(includes("2026-11-07T00:00:00", lower, upper))

    def test_cached_input_and_reasoning_are_not_double_counted(self):
        usage = {"status": "available", "input_tokens": 100, "cached_input_tokens": 40,
                 "output_tokens": 10, "reasoning_output_tokens": 5}
        expected = (60 * PRICE["input"] + 40 * PRICE["cached_input"] + 10 * PRICE["output"]) / 1_000_000
        self.assertEqual(cost(usage), expected)

    def test_partial_and_invalid_token_counts_do_not_get_full_cost(self):
        base = {"input_tokens": 100, "cached_input_tokens": 40, "output_tokens": 10}
        self.assertIsNone(cost({**base, "status": "partial"}))
        self.assertIsNone(cost({**base, "status": "available", "cached_input_tokens": 101}))
        self.assertIsNone(cost({**base, "status": "available", "output_tokens": None}))

    def test_missing_billing_evidence_and_overlapping_sources_remain_separate(self):
        usage = {"status": "available", "input_tokens": 100, "cached_input_tokens": 0, "output_tokens": 10}
        common = {"repo_hash": "same", "provider": "codex-bosun", "version": "v", "effort": "medium",
                  "change_size": "unknown", "outcome": "completed", "summary": {"usage": usage}}
        result = public_summary([{**common, "source": "local", "state_reference": "local-one"},
                                 {**common, "source": "hosted-loki"}], [], [])
        self.assertEqual(result["sources"]["local"]["attempts"], 1)
        self.assertEqual(result["sources"]["hosted-loki"]["attempts"], 1)
        self.assertNotIn("combined_total", result)
        self.assertIsNone(result["sources"]["local"]["actual_billed_usd"])
        self.assertIsNone(result["sources"]["hosted-loki"]["subscription_allocation_usd"])
        self.assertFalse(result["reference_model_observed"])

    def test_reference_cost_rejects_split_model_and_non_codex_usage(self):
        usage = {"source": "codex", "status": "available", "input_tokens": 100,
                 "cached_input_tokens": 0, "output_tokens": 10,
                 "model_usage": [{"model": "one"}, {"model": "two"}]}
        row = {"source": "hosted-loki", "repo_hash": "r", "provider": "codex-bosun",
               "version": "v", "effort": "standard", "change_size": "unknown",
               "outcome": "completed", "summary": {"usage": usage}}
        self.assertEqual(public_summary([row], [], [])["sources"]["hosted-loki"]["costable_attempts"], 0)
        usage["model_usage"] = []
        usage["source"] = "claude"
        self.assertEqual(public_summary([row], [], [])["sources"]["hosted-loki"]["costable_attempts"], 0)

    def test_hosted_missing_run_id_remains_separate(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "hosted.jsonl"
            rows = [{"loki_timestamp_ns": str(i), "metrics": {"outcome": "failed"}} for i in (1, 2)]
            path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            self.assertEqual(len(hosted_rows(path)), 2)

    def test_local_malformed_telemetry_and_duplicate_attempt(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            base = {"Started": "2026-11-10T00:00:00Z", "Outcome": "completed"}
            (root / "one.json").write_text(json.dumps({**base, "Job": "one", "Usage": "broken", "Coverage": "broken"}))
            (root / "two.json").write_text(json.dumps({**base, "Job": "one", "Usage": "broken"}))
            (root / "three.json").write_text("not JSON")
            rows = local_rows(root, None, "2026-11-07", "2026-12-07")
            self.assertEqual(len(rows), 1)
            self.assertEqual(rows[0]["summary"], {})
            self.assertEqual(rows[0]["change_size"], "unknown")

    def test_local_journal_tolerates_nonobject_and_invalid_utf8_lines(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journals = root / "state", root / "journals"
            state.mkdir()
            journals.mkdir()
            (state / "bad-utf8.json").write_bytes(b"\xff\xfe")
            (state / "one.json").write_text(json.dumps({"Job": "one", "Started": "2026-11-10T00:00:00Z",
                                                       "Snapshot": str(journals / "one")}))
            terminal = {"bosun_event": 1, "run": "one", "seq": 1, "type": "completed",
                        "time": "2026-11-10T00:01:00Z"}
            (journals / "one.events").write_bytes(b"[]\n\xff\n" + json.dumps(terminal).encode() + b"\n")
            rows = local_rows(state, journals, "2026-11-07", "2026-12-07")
            self.assertEqual((len(rows), rows[0]["outcome"]), (1, "completed"))

    def test_local_cost_segment_recovers_authorized_journal_coverage(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journal_root = root / "state", root / "snapshots"
            state.mkdir()
            journal_root.mkdir()
            snapshot = journal_root / "review"
            (state / "review.json").write_text(json.dumps({"Job": "review", "Started": "2026-11-10T00:00:00Z",
                                                             "Outcome": "completed", "Snapshot": str(snapshot)}))
            event = {"bosun_event": 1, "run": "review", "seq": 1, "type": "coverage",
                     "message": json.dumps({"schema_version": 1, "diff": {"reviewable": {"additions": 600, "deletions": 1}}})}
            (journal_root / "review.events").write_text(json.dumps(event) + "\n")
            rows = local_rows(state, journal_root, "2026-11-07", "2026-12-07")
            self.assertEqual(rows[0]["change_size"], "501-800")

    def test_oversize_journal_is_counted_without_inventing_outcome(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journals = root / "state", root / "journals"
            state.mkdir()
            journals.mkdir()
            (state / "review.json").write_text(json.dumps({"Job": "review", "Started": "2026-11-10T00:00:00Z",
                                                               "Snapshot": str(journals / "review")}))
            with (journals / "review.events").open("wb") as output:
                output.truncate((4 << 20) + 1)
            rows = local_rows(state, journals, "2026-11-07", "2026-12-07")
            self.assertEqual(rows[0]["outcome"], "unknown")
            self.assertEqual(public_summary(rows, [], [])["sources"]["local"]["journals_skipped_oversize"], 1)

    def test_local_duplicate_prefers_terminal_outcome(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            usage = json.dumps({"run_id": "same", "pod_uid": "pod"})
            common = {"Started": "2026-11-10T00:00:00Z", "Usage": usage}
            (root / "a.json").write_text(json.dumps({**common, "Job": "a"}))
            (root / "z.json").write_text(json.dumps({**common, "Job": "z", "Outcome": "completed"}))
            rows = local_rows(root, None, "2026-11-07", "2026-12-07")
            self.assertEqual(len(rows), 1)
            self.assertEqual(rows[0]["outcome"], "completed")

    def test_journal_duplicate_uses_terminal_time_and_stable_alias_join(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journals = root / "state", root / "journals"
            state.mkdir()
            journals.mkdir()
            usage = json.dumps({"run_id": "same", "pod_uid": "pod", "provider": "codex-bosun",
                                "usage": {"source": "codex", "status": "available", "input_tokens": 100,
                                          "cached_input_tokens": 0, "output_tokens": 10}})
            for name, at, outcome in (("a", "2026-11-10T00:01:00Z", "failed"),
                                      ("z", "2026-11-10T00:02:00Z", "completed")):
                (state / (name + ".json")).write_text(json.dumps({"Job": name, "Started": "2026-11-10T00:00:00Z",
                    "Finished": "0001-01-01T00:00:00Z", "Snapshot": str(journals / name), "Usage": usage}))
                (journals / (name + ".events")).write_text(json.dumps({"bosun_event": 1, "run": name,
                    "seq": 1, "type": outcome, "time": at}) + "\n")
            rows = local_rows(state, journals, "2026-11-07", "2026-12-07")
            self.assertEqual((len(rows), rows[0]["outcome"]), (1, "completed"))
            self.assertEqual(len(rows[0]["state_references"]), 2)
            finding = {"sample_id": "s", "finding_id": "F1", "state_reference": str(state / "." / "a.json")}
            result = public_summary(rows, [finding], [{"sample_id": "s", "finding_id": "F1", "validity": "valid"}])
            self.assertEqual(result["sample_valid_join"]["costable_valid_findings"], 1)
            self.assertEqual(result["sample_valid_join"]["costable_review_count"], 1)
            with self.assertRaisesRegex(ValueError, "no matching local attempt"):
                public_summary(rows, [{**finding, "state_reference": str(state / "missing.json")}],
                               [{"sample_id": "s", "finding_id": "F1", "validity": "valid"}])

    def test_repeated_journal_usage_uses_last_event_and_state_zero_time_stays_zero(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state, journals = root / "state", root / "journals"
            state.mkdir()
            journals.mkdir()
            for name, at in (("a", "2026-11-10T00:01:00Z"), ("z", "2026-11-10T00:02:00Z")):
                (state / f"{name}.json").write_text(json.dumps({"Job": name, "Started": "2026-11-10T00:00:00Z",
                    "Outcome": "completed", "Finished": "0001-01-01T00:00:00Z", "Snapshot": str(journals / name)}))
                events = [
                    {"bosun_event": 1, "run": name, "seq": 1, "type": "usage", "message": json.dumps({"run_id": "same", "pod_uid": "pod", "marker": "first"})},
                    {"bosun_event": 1, "run": name, "seq": 2, "type": "usage", "message": json.dumps({"run_id": "same", "pod_uid": "pod", "marker": name})},
                    {"bosun_event": 1, "run": name, "seq": 3, "type": "completed", "time": at},
                ]
                (journals / f"{name}.events").write_text("".join(json.dumps(e) + "\n" for e in events))
            rows = local_rows(state, journals, "2026-11-07", "2026-12-07")
            self.assertEqual(len(rows), 1)
            self.assertEqual(rows[0]["summary"]["marker"], "a")


class QualityIdentityTest(unittest.TestCase):
    def test_uncertain_only_quality_sample_has_null_precision(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sample, results = root / "sample", root / "results"
            sample.mkdir()
            results.mkdir()
            finding = {"sample_id": "s1", "finding_id": "F1", "base_revision": "base",
                       "reviewed_revision": "head", "severity": "high"}
            assessment = {**finding, "evaluator": "claude-sonnet-4-6", "validity": "uncertain"}
            def put(path, rows):
                path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            put(sample / "finding-adjudication.jsonl", [finding])
            put(sample / "blind-review-candidates.jsonl", [])
            put(results / "findings-adjudication-results.jsonl", [assessment])
            put(results / "blind-review-results.jsonl", [])
            put(results / "missed-defects.jsonl", [])
            digest = lambda path: hashlib.sha256(path.read_bytes()).hexdigest()
            put(sample / "sample-manifest.jsonl", [{"finding_sample_sha256": digest(sample / "finding-adjudication.jsonl"),
                "blind_sample_sha256": digest(sample / "blind-review-candidates.jsonl"),
                "finding_sample": 1, "blind_clean_sample": 0}])
            (results / "quality-metrics.json").write_text(json.dumps({
                "data_provenance": {"finding_adjudication_sha256": digest(results / "findings-adjudication-results.jsonl"),
                                    "missed_defects_sha256": digest(results / "missed-defects.jsonl")},
                "human_adjudication_required": {"count": 0},
                "precision": {"precision_adjudicated": None, "valid_findings": 0,
                              "invalid_findings": 0, "uncertain_findings": 1, "unverifiable_findings": 0}}))
            summary, _ = verify(sample, results)
            self.assertIsNone(summary["adjudicated_precision"])
            output = root / "private-output"
            with patch.object(sys, "argv", ["verify_quality", "--sample-dir", str(sample),
                                             "--result-dir", str(results), "--out", str(output)]):
                with contextlib.redirect_stdout(io.StringIO()) as stdout:
                    verify_quality.main()
            self.assertIsNone(json.loads(stdout.getvalue())["precision"])

    def test_duplicate_sample_identity_is_rejected(self):
        with self.assertRaisesRegex(ValueError, "duplicate identity"):
            unique_map([{"sample_id": "x"}, {"sample_id": "x"}], lambda r: r["sample_id"])

    def test_decision_queue_output_is_private_even_when_replacing_a_file(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "queue.jsonl"
            path.write_text("old")
            path.chmod(0o644)
            write_private(path, "new\n")
            self.assertEqual(path.read_text(), "new\n")
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_quality_digest_and_reviewed_revision_mismatches_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sample, results = root / "sample", root / "results"
            sample.mkdir()
            results.mkdir()
            finding = {"sample_id": "s1", "finding_id": "F1", "base_revision": "base",
                       "reviewed_revision": "head", "severity": "high"}
            assessment = {**finding, "evaluator": "claude-sonnet-4-6", "validity": "valid"}
            def put(path, rows):
                path.write_text("".join(json.dumps(row) + "\n" for row in rows))
            put(sample / "finding-adjudication.jsonl", [finding])
            put(sample / "blind-review-candidates.jsonl", [])
            put(results / "findings-adjudication-results.jsonl", [assessment])
            put(results / "blind-review-results.jsonl", [])
            put(results / "missed-defects.jsonl", [])
            digest = lambda path: hashlib.sha256(path.read_bytes()).hexdigest()
            manifest = {"finding_sample_sha256": digest(sample / "finding-adjudication.jsonl"),
                        "blind_sample_sha256": digest(sample / "blind-review-candidates.jsonl")}
            put(sample / "sample-manifest.jsonl", [manifest])
            declared = {"data_provenance": {"finding_adjudication_sha256": digest(results / "findings-adjudication-results.jsonl"),
                                            "missed_defects_sha256": digest(results / "missed-defects.jsonl")}}
            (results / "quality-metrics.json").write_text(json.dumps(declared))
            manifest["finding_sample_sha256"] = "0" * 64
            put(sample / "sample-manifest.jsonl", [manifest])
            with self.assertRaisesRegex(ValueError, "finding sample digest mismatch"):
                verify(sample, results)
            manifest["finding_sample_sha256"] = digest(sample / "finding-adjudication.jsonl")
            put(sample / "sample-manifest.jsonl", [manifest])
            assessment["reviewed_revision"] = "wrong-head"
            put(results / "findings-adjudication-results.jsonl", [assessment])
            declared["data_provenance"]["finding_adjudication_sha256"] = digest(results / "findings-adjudication-results.jsonl")
            (results / "quality-metrics.json").write_text(json.dumps(declared))
            with self.assertRaisesRegex(ValueError, "reviewed_revision mismatch"):
                verify(sample, results)


if __name__ == "__main__":
    unittest.main()
