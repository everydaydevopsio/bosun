# Week 1 DEV validation plan

**Status:** planned, not executed. Run after PR #128, then #140, then #141 merge and the DEV environment and evidence destination are explicitly approved. This plan does not authorize new paid model calls, infrastructure, sensitive retention or production changes. The existing 800-reviewable-line escalation threshold stays unchanged.

## Preconditions and evidence handling

- Pin merged Bosun binary/image, prompt and configuration versions, DEV installation ID, base/head/merge-base and Git object availability. Record a unique review ID and attempt ID. Use a synthetic, non-secret repository fixture with small, large, renamed, deleted and binary changes; reserve private real changes for a separately approved cohort.
- Keep the default local atomic store. Enable its opt-in sink only in an approved private DEV directory. A hosted durable destination, tenant role, KMS key, retention policy and privacy review must be approved before hosted persistence is enabled. No raw transcripts or credentials in evidence.
- Freeze a private run ledger with source, observation window, expected outcome, exact revisions, provider/model/effort, manifest digest, coverage/usage envelope presence, storage receipt and replay assessment. Keep local and hosted denominators separate even if the same fixture is reviewed in both.
- First use existing mocked worker and adapter fixtures for no-cost tests. Before a paid live Codex or Claude run, verify the identity, route, cost ceiling and explicit authorization. Do not infer subscription billing from credential presence.

## Test matrix

| Path | Success and failure cases | Checks |
| --- | --- | --- |
| Local Codex | One completed synthetic review; one provider/setup failure via fixture | Stable IDs and exact revisions; terminal result survives snapshot expiry; manifest seal/readback; model and usage are reported or explicitly unknown. |
| Local Claude | Same synthetic revisions and failure fixture | Independent provider identity, no credential material, usage semantics and unknown billing route where not reported. |
| Hosted Codex | One completed and one early-failed Job after approved DEV storage is available | Admission → Job → worker → terminal correlation; failed Job recorded before TTL; readback and restart recovery. |
| Hosted Claude | Same cases and revisions, when paid review separately approved | Provider/model/effort identity, terminal and publication status; no false completed outcome from a missing worker envelope. |
| Detached/interrupted | Submit detached; interrupt monitor, kill worker fixture, restart controller/CLI | Idempotent attempt reconciliation, no duplicate terminal records, explicit unknown until terminal evidence arrives; detect a permanently missing terminal event. |
| Examination | Whole-diff request, file reads over multiple commands, partial/truncated output, unknown delivery, unexamined path, rename, deletion, binary and >50-path list | Requested content versus demonstrably delivered bytes; list truncation flagged; no claim of model comprehension; unchanged 800-line escalation. |
| Replay and retention | Valid/tampered manifest, missing base/head object, expired snapshot, unauthorized reader, secret fixture, retention expiry | Verify checksum and safe access; exact Git objects checked without lazy fetch; report missing replay inputs; delete only expired authorized evidence. Accelerated time verifies mechanics only. |

## Prospective weekly measurement

Start a new restricted cohort on the first approved DEV evidence-enabled day. Freeze every week's manifest source directory and checksum before analysis. Count starts and terminal outcomes by attempt ID; separately compute confirmed completion over all starts, outcome completeness, evidence availability, model identity availability, usage/cost coverage, examination completeness and finding-to-fix traceability. Count reproducibility only when a permitted verifier can open all required inputs at exact revisions; report `incomplete` for absent prompt/config/source or dirty-change material. Never join local and hosted populations without a stable key and source label. Keep the original 7 November–6 December evaluation immutable.

At day 30, independently recheck the prospective cohort and compute the fraction of eligible starts with reproducible reviews and a confidence interval, including missing/expired records in the denominator. The target is at least 95%; no real day-30 result exists yet. A privacy decision and full replay inputs are prerequisites to claiming that target. Do not infer a pass from accelerated expiry fixtures.

## DEV exit criteria and handoff

All four paths have at least one documented success and failure case where authorized; detached and crash/restart tests converge without false terminal states; manifest integrity and cross-tenant access checks pass; missing replay inputs are named; examination evidence distinguishes unknown/truncated from delivered; a dated provider usage and cost record is retained without credentials. Open defects and gaps remain visible in #119, #130, #131, #132 and #134. Mark decides whether to approve hosted storage/privacy, paid live reviews, and progression to Week 2. No merge, deployment or autonomous Crew gate follows from this plan alone.
