# Claude Git denial recovery

- Status: Implemented locally; live provider verification pending
- Branch: `issue-122-claude-git-denial-recovery`
- Created: 2026-11-27
- Related ADRs: none
- Issue: [#122](https://github.com/everydaydevopsio/bosun/issues/122)

## Problem

Claude can issue a compound Git command or `git -C` command that misses the narrow tool allowlist. A denied call can leave a review incomplete, and the diagnostic names the wrong allowlist file.

## Approach

Tell the reviewer to use single Git commands and retry denied reads. When an incomplete first attempt contains one of the known command shapes, start one fresh attempt with explicit recovery instructions. Keep the existing read-only Git policy. Sum usage across attempts, and report read coverage from the final attempt.

## Files Affected

- `scripts/claude-review-adapter.js`: classify denials, retry once, and aggregate usage.
- `scripts/claude-review-adapter.test.js`: test the two denied forms, retry bound, and telemetry.
- `prompts/code-review.md`: guide Git calls and recovery.
- `docs/bridgectl.md`: document operator-visible behavior.

## Phases

- [x] Confirm issue and reproduce missing behavior with failing tests.
- [x] Implement bounded recovery and diagnostic.
- [x] Add prompt guidance and operator documentation.
- [x] Run focused and repository checks; assess live provider verification.

## Verification

- `node scripts/claude-review-adapter.test.js` failed on the new #122 tests before implementation and passed after implementation.
- `node --test scripts/*.test.js`, `go test ./internal/review`, and `make test` passed locally.
- A live Claude review remains the check for model behavior and tool permission matching.

## Alternatives Rejected

- Allow `git -C`: it could reach outside the review snapshot without a proven path boundary.
- Retry indefinitely: repeat denials would waste time and credits.

## Open Questions

- None for local implementation. Live provider behavior requires a deployed reviewer image and a real review.

## Change Log

| Date | Change |
| --- | --- |
| 2026-11-27 | Added single-command guidance, bounded retry, diagnostic, and regression coverage. |
