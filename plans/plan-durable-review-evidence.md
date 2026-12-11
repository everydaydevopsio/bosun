# Plan: Week 1 durable review evidence and terminal outcomes

- **Status:** Draft foundation; production storage, privacy and retention approval pending
- **Issues:** [#130](https://github.com/everydaydevopsio/bosun/issues/130), [#131](https://github.com/everydaydevopsio/bosun/issues/131), portions of [#119](https://github.com/everydaydevopsio/bosun/issues/119) and [#132](https://github.com/everydaydevopsio/bosun/issues/132)
- **Dependency:** Evaluation PR #128 supplies the frozen baseline tooling; it is not yet merged.

## Contract and rollout

Version-1 manifests identify a stable review and attempt, exact base/head or explicit `unknown`, provider/model/effort or `unknown`, finding IDs, terminal outcome and digests for coverage and usage. The file store requires a private directory, writes a temporary file, syncs it, renames it and syncs the directory. Reads verify the record digest and reject unknown JSON fields. Repeated writes are idempotent; an unknown outcome may be enriched monotonically, then transition once to a terminal outcome. Provider, revision, retention and already-known evidence contradictions fail. Retention defaults to 365 days for metadata, 90 days for patches and seven days for diagnostic transcripts. The latter two are policy values only; this implementation stores neither patches nor transcripts.

An opt-in read-only inspector, `go run ./scripts/evidence --dir <private-store> --review-id <id> --attempt-id <id> [--repo <checkout>]`, validates one manifest and checks exact local Git commit objects without lazy fetching. It names missing inputs and always reports the current minimal record as incomplete for full replay: the v1 store does not retain prompt/configuration material or dirty-change evidence. Worker manifests also retain a bounded failure-stage code, never a free-text reason. Expiry pruning holds the same store lock as writes and refuses malformed records.

`BOSUN_EVIDENCE_DIR` is an opt-in path for local state and the worker. It is **unset by default**. A hosted Pod needs an approved private durable mount before enabling it; a Pod-local directory is not durable. The local state path can write a manifest after a terminal record, and a retry after process interruption reconciles it. The worker path emits a minimal manifest for completed and failed reviews. No production configuration, retention setting, storage infrastructure or review behavior changes in this PR.

## Acceptance still open

- Resolve approved organization and installation policy at runtime rather than only through the library API.
- Persist enough coverage and usage fields for replay, and version the prompt/configuration identities instead of recording `unknown`; the inspector only identifies missing replay inputs today.
- Define encrypted uncommitted patch handling, secret scanning, deletion receipts, tenant-scoped access and unreachable Git object recovery.
- Make worker evidence-write failure observable as an explicit terminal evidence failure without contradicting already published reviews.
- Run crash/restart and hosted mount integration tests, then establish a real 30-day cohort for the ≥95% reproducibility target. Accelerated retention tests do not establish that target.

This draft remains open until those requirements and the privacy/storage approval are resolved. PR B for examination completeness should depend on the manifest contract, then merge after PR A.
