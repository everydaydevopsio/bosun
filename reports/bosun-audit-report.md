# Bosun effectiveness evaluation — source audit

**Status:** Friday closeout source audit, 2026-12-10. Observation window: `[2026-11-07, 2026-12-07)` UTC. Local and hosted populations remain separate. See the [final engineering assessment](bosun-final-evaluation.md), [executive summary](bosun-executive-summary.md), [six-week roadmap](bosun-six-week-roadmap.md) and [weekly metrics baseline](bosun-weekly-metrics-baseline.json). This audit preserves the earlier source-specific observations and gaps.

## Thursday quality and economics update

The restricted Wednesday Claude evaluation was reconciled against frozen sample IDs, SHA-256 digests, base/head revisions, severity, and the three result ledgers. All 100 sampled findings and 20 blinded clean-review IDs match. The independent ledger counts are **52 Claude-valid, 1 Claude-invalid, 12 uncertain and 35 unverifiable**. The often-quoted 98.1% is 52/53 **among adjudicated sample claims only**. It is not human adjudication, and stratified selection plus missing evidence prevent a population precision estimate. Sixteen of 19 Claude-valid high-severity claims were marked high/critical materiality (84.2%) within this subset. The 17 flagged finding decisions consist of 11 uncertain and six nominally valid entries; the original human-adjudication document names only seven, so the complete 17-item queue was regenerated privately. A separate eight-item queue covers candidate missed defects across six of 20 clean reviews; three are labeled actionable, but none is human-confirmed. Seven clean reviews could not be independently verified. Do not call 6/20 a measured missed-defect rate.

The result files' modification times are consistent with a blind pass preceding finding adjudication, but access separation and phase ordering are not provable from file metadata. The source report notes a mapping-alignment problem in records 63–100; exact ID and revision joins do not resolve whether prose judgments map to the correct claims. The report's “two false-positive examples” comprise one `invalid` and one `uncertain` ledger entry, so there is only one nominal invalid claim. More seriously, read-only inspection of the cited release-workflow revisions contradicts the report's account: the earlier revision contains tag-reuse logic and explicit GoReleaser tag binding, while the cited later revision removes both. The affected verdicts and claimed fix require human recheck. Thus even the conditional 98.1% should be treated as a **reproduced ledger statistic, not independently established truth**. No fix-and-test chain has been verified; realized time saved and cost per remediated defect are unknown.

Read-only Loki extraction recovered **269 hosted usage envelopes**, 266 completed and three failed, in the original window. Of these, 266 have complete token usage, one partial and two missing. They are from one hosted installation and may overlap the local 157 starts. A dated GPT-5.3-Codex API price scenario gives **$44.46 for 266 hosted costable rows** (mean $0.167, median $0.136, p95 $0.314) and **$15.82 for 68 local costable rows** (mean $0.233, median $0.153, p95 $0.713). These are not actual charges: model, billing route, subscription allocation and infrastructure/CI allocation are absent. Do not sum the cohorts. See [economics](bosun-economics.md), [ROI](bosun-roi-analysis.md), [retention](bosun-evidence-retention-design.md), [specialist design](bosun-specialist-review-design.md) and [benchmark plan](bosun-regression-benchmark-plan.md). No production review behavior or threshold was changed.

## Source inventory

| Source | Observed | Gap |
| --- | --- | --- |
| One Linux machine's local Bosun state and default snapshot journals | Final Tuesday export scanned 350 JSON files; 157 records started in the window; four terminal completions recovered from journals in this snapshot | Seven outcomes remain unknown after inspecting authorized custom roots; four `/dev/shm` snapshot directories no longer exist, and three default-root records have absent or empty journals |
| Local Kind Job/Pod/event objects | No retained objects at Tuesday inspection | Their absence cannot resolve historical outcomes |
| One hosted installation: controller and Loki | Bosun 0.4.1, two controller replicas; Monday's 13,444 controller lines from 20 November; Tuesday located retained reviewer streams and a `bosun.review.usage` event in Loki | The two-hour recovery window ended before a complete worker export and lifecycle join; earliest retention, missing intervals, and publication cannot yet be measured |
| GitHub publications for Everyday DevOps PRs created in the window | 112 PRs across 11 repositories; 215 Bosun formal review submissions on 108 PRs; two other PRs have successful Bosun review comments and two have Bosun failure comments | Eligible-head coverage still requires draft, installation and trigger history; seven of eight repeated PR/head submissions lack trigger classification |
| Older PRs updated in the window | 193 candidate PRs inspected; eight have at least one commit dated in the window, and all eight have Bosun review submissions | Commit date is not push time; older backdated commits, draft transitions, installation scope, supersessions and explicit requests remain unresolved |
| Other hosted installations, worker logs and billing | Not yet collected | Publication, end-to-end latency, actual cost, and cross-installation coverage unavailable |

Tuesday local source fingerprint: `3c921bd290119d55889ebc813a443f5b925ca708b8e0e39d0b52e38d71277bde`. Monday's earlier fingerprint was `408e03380dd9fcd80075c201a6bd48a0d92f7c54cdba1ebefffd33a4bffe3520`; journal-recovered completions fell from five to four, state-completed records rose from 143 to 144, and 13 more source JSON files were scanned. The 157 in-window starts and outcome totals stayed the same. The restricted source manifest and row exports remain outside Git.

## Local operation measures

| Measure | Observed | Interpretation |
| --- | ---: | --- |
| Included local starts | 157 | All used `codex-bosun` on this machine. |
| Completed / failed / unknown outcome | 148 / 2 / 7 | Four completions were recovered from matching journals in the Tuesday export. Unknown records are not counted as running or failed. |
| Confirmed completion across all starts | 148/157 = 94.3% | A lower bound. If all seven unknowns completed, the upper bound is 155/157 = 98.7%. Neither bound establishes the 98% target. |
| Terminal success among known completed/failed outcomes | 148/150 = 98.7% | Conditional result; outcome is known for 150/157 = 95.5%. The ≥98% overall completion target cannot yet be judged. |
| Structured findings among completed records | 148/148 = 100% | Reporting compliance, not finding validity. There were 185 reported findings. |
| Token usage available when provider start was recorded | 68/70 = 97.1% | Older/incomplete records still lack usage; billing is not established. |
| Full-diff command observed when read evidence existed | 60/68 = 88.2% | Below the ≥95% target for this cohort; a command is not proof of comprehension. |
| Worker duration | Nearest-rank p50 69.1s, p90 327.3s, p95 374.0s | 70 positive worker durations from version-1 usage records only; corrected from the prior percentile indexing. |
| Findings per completed review | 185/148 = 1.25 | Reported claims, not verified defects. |
| Local throughput | 157 starts, 148 confirmed completions in 30 days | 5.23 starts and 4.93 completions per day on this one machine; no hosted throughput inference. |
| Large local reviews (>500 reviewable lines) lacking full-diff evidence | 3/23 = 13.0% | Below the first threshold in #106 for this local sample; hosted evidence is still required. |

GitHub's 215 formal review submissions name 207 distinct PR/head pairs; 182 include a coverage footer. Of the four created-window PRs without a formal review submission, two have successful Bosun reviews published as issue comments and two have failure comments. This is a publication-type distinction, not four missed attempts. Eight submissions repeat a PR/head pair: one follows an explicit `@bosun-review review` comment, and seven have no explicit request in issue comments. Other CLI requests and retries cannot be ruled out. Do not report an automatic duplicate rate or eligible-head coverage until trigger, draft, installation and head-transition evidence are joined. The created-date search used four disjoint partitions, each under GitHub's 100-result cap. Exact repository and PR mappings remain restricted.

The retained hosted controller log span contains 46 `review queued` events, 24 `queued review started` events, 15 `queued review superseded` events, and zero logged queue expiries, capacity refusals, sweep requests, or dispatcher failures. These are event counts across two live controller pods, not a reconciled lifecycle or a zero-loss claim. The first retained line is 20 November; the observation window begins 7 November.

Loki exposes `namespace=bosun` controller and reviewer streams, including a version-1 `bosun.review.usage` event with run, Pod, repository, PR, head/base, trigger, provider, effort, outcome, timing and usage fields. The connected Datadog account returned no indexed Bosun or usage logs for the window. The historical recovery time box expired before Loki pagination and joins; hosted queue delay, completion, failure categories, publication latency, throughput and telemetry completeness remain unmeasured. No raw hosted logs are in this branch.

Among the eight local runs with read evidence but no whole-diff command, five show all changed files examined through individual opens or diffs. Three have unexamined files (5/14, 1/8 and 2/7). The evidence comes from Codex command parsing, which does not retain full provider output or a truncation signal, so the five complete-file cases are telemetry limitations for whole-diff measurement, while the three gaps warrant reviewer inspection. Two runs exceed 800 reviewable lines; one has 5/14 files unexamined. The 3/23 large-review whole-diff absence rate is 13.0%; this does not meet issue #106's first 30% threshold, but the file gap in a deep review deserves targeted investigation. Do not change the 800-line escalation threshold from this cohort alone.

The restricted quality handoff contains a deterministic stratified sample of 100 of 185 findings and a separate blinded set of 20 of 76 clean reviews. Each entry records repository, exact reviewed/base revisions and source evidence references. The sample manifest records SHA-256 digests `991bf400974f5b655ff182f1665ca451e26d365ee2566849a27e562b1acfb4ab` (findings) and `51ebb25d87c37d1543dc03ae4f13cc6e8d80eacd871a4fab2c83b089ce704488` (blind reviews). The evaluator must judge validity and missed defects independently; neither dataset is a quality result.

## Remaining quality and economics gaps

Human verdicts, population precision/recall, verified remediation, actual billing, equivalent provider comparisons and net time saved remain unavailable. The Wednesday Claude ledger and Thursday reference cost model narrow the questions but do not close them. No paid rerun or production configuration change has occurred.

## Next evidence gates

1. Reconcile the seven remaining unknown local outcomes against custom snapshot roots and any retained Jobs, then recalculate completion over all eligible starts.
2. Inventory other authorized hosted installations and retention, extract worker events and missing controller history, and join queue admission to publication.
3. Reconstruct eligible PR-head history and classify automatic, explicit, retry, superseded, and branch-only reviews.
4. Freeze a stratified finding sample and independent adjudication ledger; then verify fixes against later diffs and tests.
5. Reconcile actual billing and dated prices before comparing provider or effort economics.

The [reproduction guide](../docs/effectiveness-evaluation.md) defines the local metrics. The [Drive evaluation document](https://docs.google.com/document/d/1sWslxfZjLzwO48x1bQWKOMZS0UUrQ3KyjvpYi6XYAls/edit?usp=drivesdk) contains the same early results for the week’s review.
