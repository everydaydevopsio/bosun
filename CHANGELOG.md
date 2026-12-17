# Changelog

All notable changes to this project are documented in this file.

Entries below `## [Unreleased]` are added automatically by the release workflow
(`.github/workflows/publish.yml`), which generates them from the commits since
the previous tag. Do not hand-edit released sections.

## [Unreleased]

- Build and release pipeline: CI lint/test/coverage gates, a reusable release
  validation workflow, semver bump-and-tag releases, GHCR image and Helm chart
  publishing, and signed and notarized macOS CLI archives distributed through
  the `everydaydevopsio/homebrew-bosun` tap.

## [0.4.5] - 2026-12-17

### Highlights
- Reviews are more resilient when a provider probe is slow.

### Fixes
- Prevented slow provider probes from causing reviews to fail. (#147)

### Changes
- **v0.4.5** is a focused reliability patch over **v0.4.4**.

## [0.4.4] - 2026-12-17

### Highlights
- Improved `bridgectl` timeout handling and added developer setup documentation.

### Fixes
- Gave `bridgectl` readiness checks and provider lookups independent deadlines, so the two operations no longer share a timeout budget. (#146)

### Changes
- Documented how to set up a development environment for `bridgectl`. (#126)

**Full changelog:** [v0.4.3...v0.4.4](../../compare/v0.4.3...v0.4.4)

## [0.4.3] - 2026-11-29

### Highlights
More reliable Bosun review permissions and safer updates to Claude settings.

### Fixes
- Preserve existing Claude settings when merging permissions.
- Prevent concurrent settings saves from overwriting one another’s changes.

### Changes
- Install persistent permissions for the Bosun review command. (#124)

**Full changelog:** [v0.4.2...v0.4.3](../../compare/v0.4.2...v0.4.3)

## [0.4.2] - 2026-11-28

### Highlights
- Improved Claude review reliability by recovering when Git commands are denied.

### Fixes
- Added recovery handling for denied Git commands during Claude reviews. (#123, fixes #122)

### Changes
- **Dependency updates:**
  - Updated `golang.org/x/sys` from 0.49.0 to 0.50.0. (#108)
  - Updated `github.com/spf13/pflag` from 1.0.10 to 1.1.0. (#109)
  - Updated three Kubernetes-related dependencies. (#84)
  - Updated `google.golang.org/grpc`. (#85)
- **Documentation:** Cleaned up the TODO list by marking items as completed or tracked elsewhere and removing resolved entries. (#115)

**Full changelog:** [v0.4.1…v0.4.2](../../compare/v0.4.1...v0.4.2)

## [0.4.1] - 2026-11-12

### Highlights
- Review agent instructions as procedures and report findings across all severity levels. (#110, #113)

### Fixes
- Corrected how diff output is credited by respecting redirection order during reviews. (#104, #112)

### Changes
- This patch updates review behavior and diff-output attribution since v0.4.0.

## [0.4.0] - 2026-11-12

### Highlights

- **Configurable review effort:** Set the effort level for reviews, with the selected setting recorded for each review. (#95, #107)
- **Deeper reviews for large diffs:** Reviews using automatic effort now escalate to deep effort for large diffs. (#105, #111)

### Fixes

- Corrected review accounting to credit only diff and file output actually delivered to the reviewer. (#98, #103)

### Changes

- Updated build dependencies to install from live Ubuntu mirrors instead of a pinned snapshot. (#99, #90, #102)

## [0.3.5] - 2026-11-12

### Highlights

- **More informative review reports:** Reviews now include measured coverage and residual risks, making it clearer what was assessed and what may still need attention. (#93, #97)

### Fixes

- **Correct baseline for hosted reviews:** Hosted reviews now compare changes against the pull request’s base. (#96, #101)
- **Image builds during the Ubuntu snapshot outage:** CI now uses the live Ubuntu archive while the snapshot service is unavailable. (#99, #100)

### Changes

- Promoted the `plan-review-queue` design plan to architecture decision record **ADR-002**. (#92)

**Full changelog:** [v0.3.4…v0.3.5](../../compare/v0.3.4...v0.3.5)

## [0.3.4] - 2026-11-10

### Highlights
More robust review processing, with receipt-time ordering and resilient pull request sweeps.

### Fixes
- Review sweeps now continue past an unsearchable pull request instead of stopping there. (#89)

### Changes
- Review supersession now uses receipt time to determine which review takes precedence. (#89)

## [0.3.3] - 2026-11-10

### Highlights
- Review requests now wait in a queue when capacity is reached, allowing them to be processed as capacity becomes available.

### Fixes
- Added a sweep to catch missed review deliveries.

### Changes
- Improved review scheduling and delivery reliability. (#82, #88)

## [0.3.2] - 2026-11-08

### Highlights
- Clean review results are now published as GitHub pull request reviews. (#87)

### Fixes
- No bug fixes in this release.

### Changes
- Updated the review publishing workflow to support clean results as pull request reviews.

## [0.3.1] - 2026-11-04

### Highlights
- The local development guide now leads with a quick start that requires no build step.

### Fixes
- No bug fixes in this release.

### Changes
- Reorganized the documentation to make the no-build local development path easier to find. (#50, #83)

**Full changelog:** [v0.3.0...v0.3.1](../../compare/v0.3.0...v0.3.1)

## [0.3.0] - 2026-11-04

### Highlights
Review requests now use an explicit, review-specific comment command.

### Fixes
No bug fixes included in this release.

### Changes
- Changed the default comment trigger to `@bosun-review review`. (#80, #81)

**Release range:** `v0.2.8` → `v0.3.0`

## [0.2.8] - 2026-11-04

### Highlights
- Automated reviews now run when a pull request is opened and when new commits are pushed to it.

### Fixes
- Prevented branch-push events from triggering duplicate reviews for pull requests.

### Changes
- Aligned review triggers with pull request activity. (#65, #77)

## [0.2.7] - 2026-11-03

### Highlights
- Improved visibility into reviewer failures, including cases where a reviewer is terminated before it can report its status.

### Fixes
- Report reviewers that are killed before they can submit a result, rather than leaving the termination unreported. (#73)

### Changes
- Added reporting for reviewer termination caused by a Job deadline. (#75)

## [0.2.6] - 2026-11-02

### Highlights

- **Review summaries alongside findings** — Reviews with findings now include a separate summary comment with a link to the review and severity ordering aligned with the shared triage rank. (#71)
- **Review usage metrics** — Capture usage data to support cost and quality tracking, including pricing for the Claude provider. (#69)

### Fixes

- Prevent an unreadable response from marking an already-created review as failed.
- Handle both complete and split usage records reliably, while keeping usage logs and buffered fragments out of human-readable output.
- Correct Bosun skill command permissions to reduce repeated approval prompts and ensure review commands match their grants. (#68)
- Restore the skill’s base and version checks.

### Changes

- Align review summary severity ordering with the shared triage logic for consistent prioritization.

## [0.2.5] - 2026-10-31

### Highlights
- Improved credential recovery guidance for the Bosun skill.

### Fixes
- Clarified how the Bosun skill should recover from credential issues. (#70)

### Changes
- Included the Bosun skill authentication recovery fix in v0.2.5.

## [0.2.4] - 2026-10-24

### Highlights
This release improves review handling for draft pull requests and clarifies feedback when a required GitHub App is not installed.

### Fixes
- Skip draft pull requests during review processing. (#67)
- Identify the missing GitHub App when reporting that it is not installed. (#64)

### Changes
- Align documentation with the app-installation behavior. (#64)

**Full changelog:** [v0.2.3...v0.2.4](../../compare/v0.2.3...v0.2.4)

## [0.2.3] - 2026-10-22

### Highlights

- Reviewer Jobs now support resource requests and limits, giving you control over their resource allocation. (#60)

### Fixes

- Review findings now use a transport-safe marker to prevent them from being lost during delivery. (#61)
- Invalid resource quantities are now rejected rather than silently ignored. (#60)

### Changes

- Added tests to catch environment variable naming mismatches between the Helm chart and application configuration. (#60)

**Full changelog:** [v0.2.2...v0.2.3](../../compare/v0.2.2...v0.2.3)

## [0.2.2] - 2026-10-22

### Highlights
- Completed the hosted review workflow by addressing job-patching permissions and Codex sandbox support. (#59)

### Fixes
- Corrected RBAC permissions to allow hosted review jobs to be patched.

### Changes
- Updated Codex sandbox handling to support the complete hosted review path.

## [0.2.1] - 2026-10-22

### Highlights
- Fixed reviewer Job startup when the controller has already modified the Job.

### Fixes
- Resolved a conflict when unsuspending reviewer Jobs, allowing them to start after controller updates. (#58)

### Changes
- Added server test coverage for the response returned when a submission fails.

**Full changelog:** `v0.2.0...v0.2.1`

## [0.2.0] - 2026-10-21

This release improves how Bosun reports review results, publishes findings, and communicates failures.

### Highlights

- **Structured, revision-aware results:** Completed reviews now use a structured format and track the revision reviewed. (#57)
- **Native pull-request reviews:** Bosun now publishes findings as a GitHub pull-request review. (#55)

### Fixes

- **Visible review failures:** Bosun now comments on the pull request when a review fails, making unsuccessful runs easier to spot. (#54)

### Changes

- Clarified which identity Bosun uses when publishing to GitHub. (#56)
- Added instructions for updating the Bosun CLI through Homebrew. (#49)
- Replaced the ASCII architecture diagram with Mermaid and added a diagram of the local-run workflow. (#49)

**Full changelog:** `v0.1.6...v0.2.0`

## [0.1.6] - 2026-10-19

### Highlights
- Added local cluster reset and doctor commands to support environment recovery and troubleshooting.

### Fixes
- Added safeguards to reset operations and protected shared snapshots.
- Scoped doctor skill checks to avoid checking beyond the intended context.

### Changes
- Improved doctor diagnostics to make troubleshooting more informative.
- Merged the reset and doctor updates in PR #48.

**Full changelog:** v0.1.5 → v0.1.6

## [0.1.5] - 2026-10-18

### Highlights

- **More reliable local reviews:** Review snapshots now use durable host storage, with added test coverage for snapshot paths and mount failures.
- **Improved Claude review troubleshooting:** Permission failures now provide clearer diagnostics without adding diagnostic noise to completed reviews.

### Fixes

- Stop pods whose mounts fail before cleaning up snapshots.
- Configure Git trust for the exact mounted checkout so Claude can inspect it.
- Upload Claude credentials after a headless refresh.
- Place permission-denial diagnostics before the length-limited review reason to keep troubleshooting details visible.

### Changes

- Updated `golang.org/x/sys` from `0.48.0` to `0.49.0` (#43).
- Incorporated final Bosun review fixes as part of the durable local-review mount work (#46).

## [0.1.4] - 2026-10-17

This patch release fixes review workspace handling in `bridgectl` and strengthens path validation tests.

### Highlights

- `bridgectl` now supports both local review snapshots and hosted review workspaces.

### Fixes

- Corrected path handling that prevented local review snapshots and hosted review workspaces from being accepted by `bridgectl`. (#41, #45)

### Changes

- Tightened tests for `bridgectl`’s expected path behavior to help prevent regressions. (#41)

**Full changelog:** [v0.1.3...v0.1.4](../../compare/v0.1.3...v0.1.4)

## [0.1.3] - 2026-10-12

### Highlights
- Updated the `bridgectl` base to **v1.4.4**. (#39)

### Fixes
- Added upstream base verification when reviewing pull requests from forks. (#38)

### Changes
- Updated documentation to resolve the release version dynamically rather than use a pinned version. (#35)

## [0.1.2] - 2026-10-10

This release improves CLI setup, isolates reviewer credentials, and makes review failures easier to diagnose.

### Highlights

- **Review skills installed during setup:** `bosun init` now installs the review skill for Claude Code and Codex. (#33)
- **Cluster lifecycle management:** The CLI now manages the cluster lifecycle and loads local provider credentials. (#17)
- **Repository-scoped credentials:** Each reviewer receives only the credential for the repository it is reviewing. (#32)
- **Clearer failure reporting:** Review errors now identify which part of Bosun failed. (#27)

### Fixes

- Reviews that perform no review work are now marked as failed rather than successful. (#26)
- Reviewer images are verified before a Kubernetes Job is submitted. (#16)
- Review prompts have been refined to address defects observed in real reviews. (#24)

### Changes

#### Documentation
- Added self-hosting guides for DigitalOcean and local tunnel setups. (#30)
- Corrected provider documentation to stop listing OpenCode as supported. (#21)
- Graduated ADR-001 alongside the empty-review failure fix. (#26)

#### CI and dependencies
- Added chart CI checks for Deployment fields that cannot change during an upgrade. (#20)
- CI now uses the runner-provided ShellCheck instead of installing it. (#25)
- Updated the Go container image to `1.27-bookworm`, `golang.org/x/sys` to `0.48.0`, Protobuf and Kubernetes dependencies, and `docker/setup-qemu-action` to v4. (#8, #9, #10, #12, #13)

**Full changelog:** [v0.1.1…v0.1.2](../../compare/v0.1.1...v0.1.2)

## [0.1.1] - 2026-10-01

### Highlights
Image scanning now reports findings without blocking releases.

### Fixes
- Prevented image scan results from gating the release workflow. (#15)

### Changes
- Switched the release image scan from an enforcement step to a reporting step.

## [0.1.0] - 2026-10-01

Bosun’s first release introduces automated GitHub reviews and GitHub-free local repository reviews, with a Go runtime, Helm deployment, and a Kind-based development workflow.

### Highlights

- **GitHub review automation:** Handle GitHub review triggers and execute review work through `bridgectl`.
- **Local review workflow:** Review repositories without GitHub using a local CLI, progress reporting, and a Kind environment. Development-mode Helm installs can run without a GitHub webhook secret.
- **Headless Codex support:** Run non-interactive reviews through the `codex-exec` provider, with provider credential checks and detection of incomplete review output.
- **Kubernetes deployment:** Ship a Helm chart alongside documentation for installation, GitHub App configuration, architecture, and local development.

### Fixes

- Corrected review execution to drive the `bridgectl` API and restored GitHub and headless Go review sessions.
- Improved Codex startup by resolving its executable independently of the review workspace and closing stdin for argument-driven reviews.
- Tightened admission handling and local snapshot safety. Local review pods use an explicit non-root user, with snapshot access support for unprivileged Kind reviewers.
- Added graceful shutdown handling to drain in-flight deliveries.
- Fixed cancellation test setup on fresh CI runners and allowed the release pipeline to run without an existing tag.

### Changes

- **Go runtime:** Established the Go implementation and removed the legacy Python runtime and automatic secret setup.
- **Build and release:** Added a Ballast-aligned build and release pipeline, Go image and test-suite validation, and repository-specific tooling configuration.
- **Dependencies:** Pinned `bridgectl` to v1.4.1 and cleaned up Go module metadata.
- **Tests and documentation:** Expanded validation for review triggers and Helm configurations, including GitHub-free development mode. Added guidance on provider selection, GitHub setup, and local reviews.
