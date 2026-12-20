# Tasks

Branch-local task notes. Add a `# Task:` section for the current branch's work,
and before opening its PR resolve every unchecked item or promote it to a
GitHub issue. Once a section is done or tracked, delete it: the plan, ADR,
issue and PR keep the durable record.

The 39 sections completed before 2026-11-14 are in git history at commit
a46ae33 (`git show a46ae33:tasks/todo.md`).

# Task: PR #128 independent review follow-up

## Context

- Owner: evaluation maintainer
- Date: 2026-12-11
- Mode: Autonomous for code and tests; merge remains gated
- Requirement: finish [PR #128](https://github.com/everydaydevopsio/bosun/pull/128) without weakening CI or review policy

## Scope

- In scope: extractor correctness, report accuracy, regression checks and reviewer triage.
- Out of scope: production retention changes and the six-week roadmap implementation.

## Acceptance Criteria

- All valid review findings have a tested fix or an explicit unresolved disposition.
- The final head passes required CI and Codecov, and the review gate is resolved before merge.

## Execution Checklist

- [x] Reconcile the original 11 findings and record the first prospective review.
- [x] Run and triage four further individually approved Claude reviews without automatic retry.
- [x] Fix valid findings and add focused tests; preserve frozen evaluation exports.
- [x] Record the remaining exact-head review and privacy blockers in PR #128 and the evaluation report.
- [ ] Run final CI and obtain a separately authorized exact-head review before merge.

## Test Strategy

- Unit: Go extractor and Python evaluation regression tests.
- Integration: frozen export re-analysis and output-digest verification.
- Gate: full Go suite, `go vet`, Python coverage, Codecov and branch CI.
- Failure paths: malformed telemetry, duplicate attempts, unknown outcomes and missing usage.

## Outcome

- Result: five separately authorized Bosun passes have been used. The fifth reviewed `d55d2a0` and raised eight claims; corrective code changes made that review stale. Mark required a privacy branch-history rewrite, which was completed, and specifically authorized one sixth API-key pass. Exact-head review and rewritten-head CI remain open; no automatic retry.
- Evidence: [PR #128](https://github.com/everydaydevopsio/bosun/pull/128) and `reports/bosun-final-evaluation.md`.
