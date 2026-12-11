# Plan: Week 1 review examination evidence

- **Status:** Draft foundation; merge after PR A's evidence contract
- **Issue:** [#134](https://github.com/everydaydevopsio/bosun/issues/134)
- **Dependency:** [#140](https://github.com/everydaydevopsio/bosun/pull/140) supplies the versioned evidence manifest.

Bosun records a lower bound on reviewer examination. Version-1 coverage now distinguishes a verified whole-diff command request, individual opened changed files, verified file or directory diff commands, unexamined changed paths, evidence-list truncation and observed output truncation. The status is `unknown`, `partial` or `file-commands-observed`; none means that the model understood the change. A command with unverified revision operands does not count as a diff of the reviewed change. Coverage retains bounded path lists and excludes generated, deleted and binary files from the opened-file denominator.

Local and worker evidence manifests carry that status when coverage is available. Earlier manifests without the field remain readable. Output delivery remains `unknown` unless an adapter explicitly reports truncation. The current adapters report bounded evidence-record truncation but do not yet measure bytes delivered or every provider-side output truncation.

## Acceptance still open

- Capture delivered byte counts and explicit truncation signals from supported provider tool-result envelopes.
- Record per-hunk evidence where the provider exposes it, without treating a file-open command as proof of complete examination.
- Expand command-variant fixtures and provider/version denominators, and surface the summary in result tooling.
- Verify hosted and local end-to-end results after PR A's storage and privacy rollout is approved.

No review behavior or 800-line escalation threshold changes. This draft must not be merged before PR A.
