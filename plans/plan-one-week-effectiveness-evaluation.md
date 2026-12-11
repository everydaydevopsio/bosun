# Plan: One-week Bosun effectiveness evaluation

- **Status:** Friday evaluation closeout published with explicit evidence gaps; human adjudication, billing and implementation remain open
- **Branch:** `eval-one-week-2026-12`
- **Created:** 2026-12-06
- **Evaluation:** 2026-12-07 through 2026-12-11 UTC; primary observation window `[2026-11-07, 2026-12-07)` UTC
- **Source:** [Everyday DevOps evaluation plan](https://docs.google.com/document/d/1sWslxfZjLzwO48x1bQWKOMZS0UUrQ3KyjvpYi6XYAls/edit?usp=drivesdk)
- **Related issue:** [#106, decide whether large diffs need chunked multi-pass review](https://github.com/everydaydevopsio/bosun/issues/106)
- **Related ADRs:** none

## Problem

Bosun has useful per-run evidence, but no reproducible cross-run baseline for reliability, review quality, duration, cost, or engineering value. A published review is not proof that every eligible head was covered, and a token count is not an invoice. The evaluation must preserve those distinctions and expose unavailable data instead of filling gaps with zeroes.

## Approach

Run a read-only, offline evaluation using explicit, versioned exports. Keep raw local state, journals, controller/worker logs, billing records, and any code samples in approved restricted storage outside the repository. Commit only the plan, extraction/analysis code, schemas, fixtures, and sanitized aggregate examples. Publish only sanitized summaries to Drive. Do not change production configuration or run new paid benchmarks as part of this plan.

### Sources and joins

1. Inventory each authorized machine and cluster, its time range, retention, clock basis, Bosun version/image, schema version, and source path or API. Read local `BOSUN_STATE_DIR`, otherwise `XDG_STATE_HOME/bosun`, otherwise `~/.local/state/bosun`. Include detached event journals and `bosun review-result JOB --json` where available. Do not copy credential Secrets or raw provider transcripts into the analytics store.
2. Extract hosted `bosun.review.usage` events, worker result/finding/coverage events, controller queue and admission logs, and retained Kubernetes Job/Pod metadata. Capture GitHub PR review, failure-comment, and branch check-run publications and PR head history. The publication marker, reviewed SHA, repository, PR number, and timestamp identify the delivered result; API listing must be paginated and bounded. Record source revision and extraction command/API parameters in a manifest.
3. Normalize into one run row per `(source installation, run_id, pod_uid)` when all keys exist. Keep retries as separate attempts. Join local Job records to usage by run ID, and hosted Job/Pod evidence by run ID and Pod UID. Join publications to `(repo, PR number, reviewed SHA)`; preserve ambiguous matches rather than choosing by timestamp alone. Reconcile the eligible non-draft PR heads in the observation window against terminal publications. Document how draft/ready transitions, branch-only reviews, explicit re-reviews, and superseded heads enter each denominator.
4. Produce versioned `bosun-review-runs.jsonl`, `bosun-findings.jsonl`, `bosun-metrics.json`, `bosun-audit-report.md`, `bosun-improvement-backlog.md`, and `source-manifest.json`. Use separate `observed`, `missing`, `not_applicable`, and `unverifiable` states. Store source pointers as restricted opaque IDs where public links could reveal private repositories. Record a SHA-256 for each input/export and the analyzer revision so results can be reproduced.

### Measures and decision rules

Define every metric in a checked-in metric dictionary with numerator, denominator, time window, exclusions, missingness, and unit. At minimum:

| Measure | Operational definition |
| --- | --- |
| Completion | Terminal successful runs / eligible started runs; report cancellations and superseded attempts separately. |
| Publication | Successful hosted runs with a matching terminal GitHub publication / successful hosted runs eligible for publication; measure publication failures separately. |
| Eligible-head coverage | Unique eligible PR head SHAs with a matching review or failure publication / unique eligible PR head SHAs; also show successful-review coverage. |
| Duplicate automatic reviews | Extra automatic review attempts for the same repository, PR and head SHA / automatic review attempts; exclude explicit requests and retries from this measure, but report them. |
| Queue loss and wait | Expired/refused queued heads and duration from queue admission to start; where admission time is absent, mark wait unavailable. |
| Duration | p50/p95 worker seconds from usage; end-to-end from eligible trigger/admission to GitHub publication only where both timestamps are observed. |
| Structured findings, token availability, full diff requested | Numerators over applicable completed reviews with an observed schema; disclose pre-instrumentation reviews separately. `full_diff_viewed` is command evidence, not proof of comprehension. |
| Credential failures | Classified credential failures / eligible started runs; keep unknown setup failures separate. |

Break down operations by local/hosted, repository, version, provider, credential *hint*, effort, and reviewable change-size band. Targets in the source plan are thresholds to compare with measured values, not results.

For quality, stratify up to 100 findings by severity, repository, provider, and change size, plus up to 20 clean reviews. Store sampling frame, deterministic seed, inclusion probability/stratum, independent reviewer verdict, human adjudication, validity, materiality, duplicate relation, remediation evidence, and unresolved status separately. High-severity and disputed findings require human adjudication. Report precision only among adjudicated findings and sampled missed-defect rate only for audited clean reviews. Do not report population recall without a reference set. Verify claimed fixes from later diffs and tests, not thread resolution alone.

For economics, keep provider-reported cost, dated API-equivalent estimate with model/cache dimensions, actual reconciled billing, and allocated infrastructure/subscription cost as separate columns. Report cost coverage and cost per verified material defect only when denominator and billing basis are defensible. Treat saved-credential presence as a hint, never a billing conclusion. Compare standard/deep on matched changes with sample counts; assess the provisional 800-reviewable-line escalation and instruction-heavy cases. Compare Copilot only on comparable workloads and dated pricing. Label engineering-time estimates as observed or assumption-based.

For [#106](https://github.com/everydaydevopsio/bosun/issues/106), apply its own decision rule to reviews over 500 reviewable lines: at least 20 if available, or the observed sample by 2026-12-10. Record the share lacking full-diff evidence and the share of changed files unexamined. Recommend chunking only if the issue's combined threshold is met after considering effort escalation; otherwise record the evidence for closing it as unnecessary. Do not implement chunking during the evaluation.

## Files affected in the implementation

| Path | Reason |
| --- | --- |
| `scripts/effectiveness/` | Read-only source adapters and deterministic offline analyzer. The Go extractor uses the repository runtime; Python 3 standard-library scripts are offline evaluation tooling, not a Bosun production runtime dependency. CI pins `coverage==7.18.0` for Python test measurement. `.rulesrc.json` remains Go/Docker because Ballast-managed language tooling is for the shipped application; Python is invoked explicitly for this bounded evaluation. |
| `scripts/effectiveness/main_test.go`, `test_analysis.py`, `test_workflows.py` | Inline synthetic fixtures for missing fields, duplicate attempts, telemetry bounds and redaction. |
| `docs/effectiveness-evaluation.md` | Operator runbook, source permissions, extraction commands, metric dictionary, artifact schema, and safe storage instructions. |
| `docs/weekly-effectiveness-measurement.md`, `reports/` | Repeatable prospective procedure and sanitized evaluation, economics and decision reports. |
| `plans/README.md` | Index this plan. |
| `cmd/bosun/`, `internal/localreview/` | Only after the evaluation identifies a justified native read-only `bosun analytics` command; design and backlog it first. |

## Phases

- [x] **Monday 7 December — inventory and export:** Confirm authorized installations and retention. Pin the repo and analyzer SHA. Build source manifest, normalized sanitized runs, and completeness report for the 30 complete UTC days, extending to 90 only where retained. Verify sample rows against their original source in restricted storage.
- [x] **Tuesday 8 December — operations:** Compute the metric dictionary and breakdowns; reconcile eligible PR heads with publications; list top bottlenecks with evidence and missingness. Eligible-head coverage remains undefined where the denominator is unavailable.
- [x] **Wednesday 9 December — quality:** Freeze the sampling frame and seed. Independently assess 100 findings and 20 clean reviews and produce bounded quality claims. Human adjudication and verified remediation remain open.
- [x] **Thursday 10 December — economics:** Date prices and produce separate API-equivalent scenarios; evaluate the 800-line threshold and #106. Actual billing and matched provider comparisons remain unavailable.
- [x] **Friday 11 December — report:** Generate the requested artifacts and source manifest from one reproducible run; prepare the 28-item human decision queue, prioritize instrumentation/backlog, and publish only sanitized summaries to Drive. Human decisions remain open.

## Verification

- Unit fixtures prove UTC boundary handling, schema compatibility, null/missing semantics, attempt deduplication without collapsing retries, publication joins, denominators, percentiles, and redaction. Re-running the analyzer on identical exports must produce identical measured fields and source fingerprints; `generated_at` changes on each run.
- Spot-check source-to-row and row-to-report lineage for each source type. Compare GitHub publication counts with an independent API query and check a sample of local `review-result --json` outputs against normalized rows.
- Check that no export contains credentials, raw transcripts, unnecessary source code, or private repository content. Keep restricted raw inputs out of Git and Drive summaries.
- Report source gaps and any Linux/macOS access gap explicitly. A partial report is valid when a source is inaccessible; an invented metric is not.

## Alternatives rejected

- **One-off dashboard queries:** Hard to reproduce, join, or audit for missingness.
- **Treating GitHub reviews as the whole run population:** Omits failed, unpublished, queued, and local runs.
- **Building native analytics into the CLI before evaluating data:** Would lock in an untested schema and metric definition; first validate the offline pipeline.

## Open questions

- Which runtime hosts, clusters, log stores, and billing accounts are authorized and retained for the period? The source manifest will record the answer and gaps.
- Can PR head history be reconstructed for every installation, including draft-to-ready transitions? If not, eligible-head coverage must be limited to the reconstructible cohort.
- What restricted storage location is approved for raw exports and human adjudication evidence? No raw export should be created until that is settled.
- Who will perform the independent quality review and adjudicate disputed/high-severity findings?

## Change log

| Date | Change |
| --- | --- |
| 2026-12-06 | Mapped the Drive evaluation plan to current usage, coverage, local result, hosted publication, and queue surfaces; defined the read-only implementation and verification sequence. |
| 2026-12-07 | Added a read-only local extractor, restricted sanitized exports, tests, source-specific report and backlog; updated the Drive plan with early results. Hosted, billing, and quality work remain open. |
| 2026-12-09 | Reconciled the independent Claude ledgers and 269 hosted Loki usage envelopes; calculated a dated API-equivalent reference scenario; identified contradictions in the cited release-workflow verdicts; prepared retention, specialist and private-benchmark designs. Actual billing, human adjudication and verified remediation remain open. |
| 2026-12-10 | Published the final source-bounded assessment, 28-item restricted human decision queue, 365/90/7-day proposed retention policy, six-week roadmap, implementation issues and machine-readable baseline. No paid benchmark or production behavior change occurred. |
| 2026-12-11 | Clarified the Python standard-library evaluation scripts and pinned CI coverage tool. This is a development/test dependency, not a production Bosun runtime change. |
