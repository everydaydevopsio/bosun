# Reproduce the one-week effectiveness baseline

The [evaluation plan](../plans/plan-one-week-effectiveness-evaluation.md) covers 7 November–6 December 2026 UTC. This guide describes local-state extraction, a bounded hosted Loki usage export, quality-ledger verification and API-equivalent cost analysis. Hosted publication, queue lifecycles, actual billing and human adjudication remain incomplete. Set `BOSUN_EVAL_ROOT` to an authorized absolute, private directory outside the repository before running the examples. The directory names below are generic example subdirectories; use the actual frozen inputs from restricted custody when reproducing the historical evaluation.

## Local export

Run the extractor on each authorized machine with Go installed. Use a restricted directory outside the checkout for the output:

```bash
mkdir -m 700 -p "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-07"
go run ./scripts/effectiveness \
  --start 2026-11-07 --end 2026-12-07 \
  --journal-root "$HOME/.local/share/bosun/repos" \
  --out "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-07"
```

`--state-dir` defaults to `BOSUN_STATE_DIR`, then `$XDG_STATE_HOME/bosun`, then `~/.local/state/bosun`. `--journal-root` is optional and must be an absolute trusted snapshot directory; the example is the Linux default. For a custom `BOSUN_REPOS_DIR`, `$XDG_DATA_HOME/bosun/repos`, or macOS installation, supply the actual authorized snapshot root. The tool reads `*.json` state records recursively and only matching detached journals directly inside that root. It writes `bosun-review-runs.jsonl`, `bosun-findings.jsonl`, `bosun-metrics.json`, and `source-manifest.json`. The window is inclusive at the start and exclusive at the end. It requires a private output directory (mode `0700`) and creates files with mode `0600`. Do not place raw state, journals, provider transcripts, credentials, or unsanitized GitHub API responses in the repository or Drive.

The run export hashes repository, Job, finding title, and path identifiers. It omits review prose, failure details, and source code. Findings in this export are **claims**, not adjudicated defects. The source manifest records a SHA-256 fingerprint of in-window JSON filenames and their bytes plus recovered journal bytes, without exporting names. A different fingerprint means the underlying evidence changed and the report should be regenerated. The manifest also contains output file SHA-256 digests; run `go run ./scripts/effectiveness --out <private-output-dir> --verify-out` before consuming an export. A failed check means the output may contain a mixed or truncated generation.

## Metric definitions and limits

| Field | Numerator / denominator or meaning |
| --- | --- |
| `terminal_success_rate` | Completed / (completed + failed + timed out). Conditional on a known terminal outcome; it is not a completion rate for all starts. |
| `confirmed_completion_rate` | Completed / all included starts. A lower bound when outcomes are unknown. |
| `outcome_known_rate` | (Completed + failed + timed out + cancelled) / included records. Blank outcome is unknown, not running or failed. |
| `structured_rate` | Completed records with a version-1 structured findings payload / completed records. An empty findings list counts as reported, while a missing payload does not. |
| `token_availability_rate` | Usage status `available` / usage records saying `provider_started=true`. Partial usage is not available. Older records without a usage envelope are excluded from this denominator and counted as missing separately. |
| `usage_available_not_started` | Available token evidence on an envelope with `provider_started=false`; kept separate as contradictory telemetry. Together with available, partial and missing, this reconciles all included runs. |
| `full_diff_rate` | Read-evidence records with `full_diff_viewed=true` / records with version-1 read evidence. This means a whole-diff command was observed; it does not prove the provider received or understood every hunk. |
| `worker_p50_seconds`, `worker_p90_seconds`, `worker_p95_seconds` | Nearest-rank percentiles of positive `worker_seconds` in version-1 usage records. Null if no such records exist. |
| `findings_per_completed` | Structured finding count / completed records. These are claims, not adjudicated defects. |
| `segments` | The same counts and worker duration percentiles by repository hash, worker version, provider, effort, and reviewable change-size band. Unknown metadata stays in its own band. |
| `large_reviews` | Local records with a measured reviewable diff over 500 changed lines. `large_without_full_diff` and `large_missing_read_evidence` are separate counts. |

Each record is keyed by `(run_id, pod_uid)` when usage supplies it, otherwise by local Job name. This deduplicates repeated state files for the same attempt but does not collapse retries with different IDs. All rates require source reconciliation before they can be generalized to hosted runs or all eligible PR heads. `actual_cost_usd` is deliberately absent: provider usage is not a billing reconciliation.

## 7 December source snapshot

The frozen Linux baseline manifest recorded 350 local state JSON files scanned; 157 started within the UTC window. Four matching detached journals recovered terminal completion and structured evidence from previously unknown records. The reconciled outcomes are 148 completed, 2 failed, and 7 unknown. Among the 150 known completed/failed outcomes, terminal success was 98.7%; outcome was known for 95.5% of included records. Usage was available in 68 of 70 records that explicitly reported the provider started (97.1%). Read evidence existed for 68 records; 60 had a full-diff command (88.2%). There were 185 reported findings in 148 completed records. No finding validity judgment has been made.

The GitHub spot check of Everyday DevOps PRs created in the window found 112 PRs across 11 repositories and 215 formal Bosun review submissions on 108 PRs. Of those reviews, 182 include a coverage footer and the commit markers name 207 distinct PR/head pairs; eight repeat a pair. Two of the four PRs without formal submissions have successful Bosun review comments, and two have failure comments. One repeated pair follows an explicit `@bosun-review review` comment; the other seven have no explicit request in issue comments, but CLI requests and retries remain possible. This is a publication observation, not eligible-head coverage or duplicate automatic-review rate. The GitHub query was partitioned into four created-date ranges so each response stayed below 100 results.

Current Kind Job/Pod objects retain only recent activity and cannot reconstruct the month. Continue with the source inventory, hosted log extraction, GitHub head/publication join, quality adjudication, and billing reconciliation described in the plan. If those sources are unavailable, publish a partial report with denominators and gaps rather than a target verdict.

## 8 December restricted quality handoff

Generate the stratified finding and blinded clean-review inputs from the same authorized state and journal root:

```bash
python3 scripts/effectiveness/quality_sample.py \
  --state-dir "$HOME/.local/state/bosun" \
  --journal-root "$HOME/.local/share/bosun/repos" \
  --out "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08"
```

The fixed seed is `bosun-eval-2026-12-08-v1`. The script round-robins deterministic hash-ranked strata by provider, severity and change size for findings, and provider and change size for clean reviews. The current restricted output contains 100 of 185 finding claims and 20 of 76 clean reviews. `finding-adjudication.jsonl` has claim text and evidence references; `blind-review-candidates.jsonl` now contains repository and revision inputs without Bosun output or state/snapshot pointers; a separate restricted `blind-source-map.jsonl` holds those pointers and has its own manifest digest. The frozen 8 December blind file predated that separation and contained source pointers, so phase isolation cannot be proven if the evaluator had access to that filesystem. A clean-only sample also implies its label; blind assessment means Bosun findings were withheld. `sample-manifest.jsonl` records the seed, strata and SHA-256 digests of both frozen samples so a later source-state change is detectable. Give Claude only the neutral file for the blind pass, then reveal the separate manifest after independent review. The files contain private repository details; transfer them only through authorized restricted storage. Do not put these files in the checkout, Drive or PR.

The older-PR screening tool `github_heads.py` reads a private TSV of PR candidates from a GitHub updated-date search and queries each commit list with `gh api`. Reproduce that input and screen in restricted storage:

```bash
gh api -X GET search/issues \
  -f q='org:everydaydevopsio is:pr created:<2026-11-07 updated:2026-11-07..2026-12-06' \
  -f per_page=100 --paginate \
  --jq '.items[] | [.repository_url,.number,.created_at,.updated_at] | @tsv' \
  > "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08/older-pr-candidates.tsv"
python3 scripts/effectiveness/github_heads.py \
  --candidates "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08/older-pr-candidates.tsv" \
  --out "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08/older-pr-heads.jsonl"
```

Its result is a candidate screen: a commit date in the window is evidence of a possible new head, but commit date does not establish push time or automatic review eligibility. The GitHub PR commits endpoint caps results at 250; `commits_truncated=true` marks a possibly incomplete candidate. On 8 December it screened 193 older updated PRs and identified eight with in-window commit dates; all eight had a Bosun review submission. Do not use this screen as the eligible-head denominator.

One hosted Loki installation has retained `namespace=bosun` reviewer streams and version-1 `bosun.review.usage` events. The connected Datadog account returned no indexed Bosun logs for the window. Queue delay, publication and cross-installation completeness remain unavailable pending a lifecycle join.

## 9 December restricted verification and cost reproduction

Keep all commands' outputs under private `0700` directories and do not commit the Wednesday ledgers, sample claims or per-review cost rows. The required Claude inputs are `findings-adjudication-results.jsonl`, `blind-review-results.jsonl`, `missed-defects.jsonl` and `quality-metrics.json`; keep them in a restricted directory with `0600` files. The evaluator may also provide `quality-evaluation.md` and `human-adjudication-required.md`, but those reports are not input ledgers.

```bash
python3 scripts/effectiveness/verify_quality.py \
  --sample-dir "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08" \
  --result-dir "${BOSUN_EVAL_ROOT}/eval-wednesday-2026-12-09" \
  --baseline reports/bosun-weekly-metrics-baseline.json \
  --out "${BOSUN_EVAL_ROOT}/eval-verified-recheck-2026-12-11"
```

This checks frozen sample and result digests, including the blind-results digest from the published baseline because the original quality-metrics file omitted it, plus one-to-one IDs, exact revisions, severity and ledger arithmetic. It writes `quality-decision-queue.jsonl`, a restricted 25-item intermediate queue: 17 findings flagged by Claude and eight candidate misses. It cannot prove blind-phase access isolation, the correctness of judgments, or the source report's disputed sample-to-claim mapping.

Build the authoritative **28-item human decision queue** separately. This adds three disputed release-workflow verdicts and deduplicates all decision identities. Use a different private output directory so the two queues and manifests cannot overwrite one another:

```bash
mkdir -m 700 -p "${BOSUN_EVAL_ROOT}/eval-friday-2026-12-10"
python3 scripts/effectiveness/friday_decisions.py \
  --sample-dir "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08" \
  --quality-dir "${BOSUN_EVAL_ROOT}/eval-wednesday-2026-12-09" \
  --baseline reports/bosun-weekly-metrics-baseline.json \
  --out "${BOSUN_EVAL_ROOT}/eval-friday-2026-12-10"
```

The authoritative files are `human-decision-queue.jsonl` and `human-decision-queue.md` in that directory. They contain private repository details and provisional Claude assessments, not human verdicts. The source report's seven-item appendix is incomplete; use the regenerated 28-item queue for human adjudication.

For authorized cluster access, port-forward the verified Loki service to a local port in a separate terminal. The extractor makes a read-only, bounded query and writes only structured usage envelopes, not raw log lines:

```bash
kubectl --context "<authorized-context>" -n "<observability-namespace>" port-forward svc/loki 33100:3100
python3 scripts/effectiveness/loki_usage.py \
  --loki-url http://127.0.0.1:33100 \
  --start-ns 1794009600000000000 --end-ns 1796601600000000000 \
  --out "${BOSUN_EVAL_ROOT}/eval-economics-2026-12-09"
python3 scripts/effectiveness/analyze_costs.py \
  --state-dir "$HOME/.local/state/bosun" \
  --journal-root "$HOME/.local/share/bosun/repos" \
  --hosted-usage "${BOSUN_EVAL_ROOT}/eval-economics-2026-12-09/hosted-usage-events.jsonl" \
  --sample-dir "${BOSUN_EVAL_ROOT}/effectiveness-2026-12-08" \
  --quality-dir "${BOSUN_EVAL_ROOT}/eval-wednesday-2026-12-09" \
  --out "${BOSUN_EVAL_ROOT}/eval-economics-2026-12-09" \
  --public-out reports/bosun-cost-metrics.json
```

The public JSON removes repository buckets; the full per-repository aggregate stays restricted. The price is a dated GPT-5.3-Codex **API-equivalent scenario**, not a bill or inferred subscription cost. Local and hosted cohorts may overlap. Use the exact window and source digests before comparing runs.

`analyze_costs.py` verifies the hosted export manifest's UTC window and digest before joining it to local rows. Its `--start` and `--end` dates default to the original observation window; a different window requires a matching hosted export. The Loki extractor fails explicitly when a full page cannot advance past a shared timestamp, rather than silently marking a truncated export complete.
