# Tasks

Branch-local task notes. Add a `# Task:` section for the current branch's work,
and before opening its PR resolve every unchecked item or promote it to a
GitHub issue. Once a section is done or tracked, delete it: the plan, ADR,
issue and PR keep the durable record.

The 39 sections completed before 2026-11-14 are in git history at commit
a46ae33 (`git show a46ae33:tasks/todo.md`).

# Task: Week 1 review evidence foundation

## Context

- Owner: Bosun evaluation maintainer
- Date: 2026-12-11
- Mode: Autonomous for code and tests; production retention approval required
- Requirements: [#130](https://github.com/everydaydevopsio/bosun/issues/130), [#131](https://github.com/everydaydevopsio/bosun/issues/131), [#119](https://github.com/everydaydevopsio/bosun/issues/119), [#132](https://github.com/everydaydevopsio/bosun/issues/132)

## Scope

- In scope: versioned minimal manifest, private atomic store, opt-in local and worker writers, retention policy contract.
- Out of scope: production storage enablement, patch/transcript retention, full replay and day-30 claims.

## Acceptance Criteria

- Manifest validation and integrity checks reject malformed, contradictory and secret-shaped evidence.
- Local and worker paths can write terminal evidence to an operator-supplied private store.
- Existing installations continue to work with evidence retention unset.

## Execution Checklist

- [x] Implement versioned manifest and private file store.
- [x] Add opt-in local and worker writes without changing default production behavior.
- [x] Add focused tests for restart, duplicate writes, contradictions, access and expiry.
- [x] Promote uncompleted rollout and replay work to the linked issues and plan.

## Test Strategy

- Unit: `go test ./internal/evidence ./internal/localreview ./internal/review`.
- Failure paths: malformed manifest, secret-shaped identity, public directory and conflicting terminal outcome.
- Integration: full CI on the draft PR; no live production storage test before approval.

## Outcome

- Result: draft foundation only; completion gaps are listed in `plans/plan-durable-review-evidence.md` and remain tracked by #130, #131, #119 and #132.
- Rollback: unset `BOSUN_EVIDENCE_DIR`; this is already the default.
