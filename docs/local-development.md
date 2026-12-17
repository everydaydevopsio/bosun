# Local development with Kind

You can exercise Bosun's Kubernetes reviewer without configuring GitHub, creating a webhook, or pushing the repository being reviewed anywhere.

## Quick start: review a checkout without building anything

You need:

- Docker, running;
- [Kind](https://kind.sigs.k8s.io/) (`brew install kind`);
- `codex` or `claude`, already signed in on this machine.

You do not need Go, Helm, kubectl, shellcheck, or a clone of this repository.

```bash
brew install everydaydevopsio/bosun/bosun
bosun review ~/src/project-to-review --local-credentials
```

The first run creates a Kind cluster, copies your local
`codex` or `claude` sign-in into it, and prints the review to your terminal.
Later runs reuse the cluster. Add `--provider claude-bosun` to review with
Claude instead of the default `codex-bosun`.

The review runs in `ghcr.io/everydaydevopsio/bosun:<version>`, where `<version>`
is what `bosun version` prints. The image is public on GitHub Container Registry
and is pulled anonymously on the first review, so a proxy or image policy must
allow `ghcr.io`. See [Which image a review runs](#which-image-a-review-runs) to
override it.

If a review does not start, run `bosun doctor` first. It checks Kind, the
cluster, the reviewer image, and your credentials, and prints a fix for each
failed check.

## Developing Bosun itself

Everything below is for working on Bosun from a source checkout, where reviews
run a locally built `bosun:dev` image instead of the published one.

## Requirements

Install Go 1.26 or newer for local builds and tests. Run `make setup` to check
development tools (Docker, Kind, kubectl, Helm and
shellcheck), installing missing tools through Homebrew when available.
Setup does not fetch credentials or write `.env`.

```bash
make setup
```

## Credentials

The reviewer Job reads its provider credentials from the `bosun-ai` Secret in the
cluster. There are two ways to get them there.

### Let the CLI find them

If `codex` or `claude` is already signed in on this machine, `--local-credentials`
copies that sign-in into the cluster:

```bash
bosun up --local-credentials          # prepare a cluster, or refresh credentials
bosun review "$PWD" --local-credentials
```

`bosun up` checks that the selected provider has a credential in the Kind
Secret. Without `--local-credentials`, this is an offline presence and expiry
check; it cannot prove the provider will accept the token. With
`--local-credentials`, Bosun checks saved credential metadata and makes one
short headless request through the selected provider's local CLI. It copies
credentials only if that request
succeeds, and reports a fixed authentication diagnosis without printing
provider output if it fails. This live check can consume a small amount of
provider usage and is limited to one minute. Use `--provider` to choose the
provider whose credential is checked.
An exported `CLAUDE_CREDENTIALS` or `CODEX_AUTH` JSON value cannot be verified
by a different saved CLI login; use the CLI's own sign-in file or a provider API
key/OAuth environment variable for the live check.

Discovery order, first match wins per credential:

1. An exported environment variable, which is always an explicit choice.
2. `codex`'s `auth.json`, under `$CODEX_HOME` when set, otherwise `~/.codex`.
3. `claude`'s credentials: the `Claude Code-credentials` Keychain item on macOS,
   or `~/.claude/.credentials.json` on Linux.

The CLI reports which source each credential came from and never prints a value.
Credentials are copied, not linked: these are OAuth tokens that your local CLIs
refresh in place, so re-run `bosun up --local-credentials` after re-authenticating.
An existing local sign-in file can still contain a rejected or revoked token.
If `review-status` reports `AUTH_REVOKED` or `AUTH_REJECTED` for `claude-bosun`,
verify an actual request with `claude --print -- "Reply OK"`. If it returns
HTTP 401, renew the Claude credential (for example, with `claude auth login`),
then run `bosun up --local-credentials --provider claude-bosun` and start a new review.
For `codex-bosun`, run `codex login`, then
`bosun up --local-credentials --provider codex-bosun`. A CLI status that says
"logged in" does not prove the provider will accept the stored token.
Bosun also stops `--local-credentials` before Secret upload if Claude's saved
access token has expired and the credential has no refresh token.

Bosun refuses to continue when the selected provider has no discovered credential,
naming the ones that provider accepts. Provider acceptance is checked when the
review session starts. Only that provider's keys are mounted into
the Job even when the Secret holds more — a review cannot read another provider's
token.

### Export them yourself

Export the variables for your provider before `make kind-up`, using the examples
below. `make kind-up` copies the exported credentials into the `bosun-ai` Secret;
when nothing is exported it falls back to the discovery path above. After changing
credentials, run `make kind-up` again, or `bosun up --local-credentials`.

Recognised credentials:

| Variable | Used by | Delivered as |
| --- | --- | --- |
| `OPENAI_API_KEY` | codex-bosun | environment variable |
| `CODEX_AUTH` | codex-bosun | written to `~/.codex/auth.json` |
| `CLAUDE_CODE_OAUTH_TOKEN` / `ANTHROPIC_API_KEY` | claude-bosun | environment variable |
| `CLAUDE_CREDENTIALS` | claude-bosun | written to `~/.claude/.credentials.json` |
| `GEMINI_API_KEY` | gemini | environment variable |

Pick a provider that produces structured output — see
[bridgectl.md](bridgectl.md#choosing-a-provider). Use `codex-bosun` or `claude-bosun`;
`codex` renders a terminal UI and its output is rejected.

Codex:

```bash
export OPENAI_API_KEY=...
export BOSUN_REVIEW_PROVIDER=codex-bosun
```

Claude:

```bash
export CLAUDE_CODE_OAUTH_TOKEN=...
export BOSUN_REVIEW_PROVIDER=claude-bosun
```

## Start the environment

With a released CLI there is nothing to start: `bosun review` creates what it
needs. `bosun up` does the same work ahead of time.

| Command | Creates | Needs |
| --- | --- | --- |
| `bosun up` | Kind cluster with the durable per-user snapshot directory mounted at `/repos`, the `bosun` namespace, and with `--local-credentials` the `bosun-ai` Secret | `kind`, `docker` |
| `bosun down` | removes the cluster and the snapshot directory (`--keep-snapshots` to leave it) | `kind`, `docker` |
| `bosun reset` | recreates the selected cluster, keeping review snapshots unless `--purge-snapshots` is passed; refreshes local provider credentials by default | `kind`, `docker`, a local provider sign-in |
| `bosun doctor` | reads Kind, Kubernetes, image, credential, and installed skill status without changing them | `kind`, `docker` for cluster checks |
| `./scripts/kind-up.sh` | everything `bosun up` does, plus the locally built `bosun:dev` image and the Helm chart | also `kubectl`, `helm`, a source checkout |

The CLI does not install the Helm chart. A local review submits its Job through
your kubeconfig and holds its own admission lease, so the chart's Deployment,
Service, and RBAC — which exist for the GitHub webhook path — are not involved.
Run `./scripts/kind-up.sh` when you want the controller too, or when you are
working from source and need `bosun:dev` built and loaded.

To recover a stale Kind node, run `bosun reset --provider claude-bosun` (or
`codex-bosun` for a Codex sign-in). It deletes and recreates only the selected
cluster and retains the durable snapshot directory. `--purge-snapshots` deletes
those snapshots; Bosun refuses to purge a custom `BOSUN_REPOS_DIR`. The command
checks local credentials before deleting the cluster, then verifies them again
and loads them into the new cluster. A released CLI uses its matching published
reviewer image; it does not need a locally built Docker image.
Reset refuses to interrupt active review Jobs unless `--force` is passed.
It also rejects `--local-credentials=false`, because deleting the cluster
removes the credential Secret and would leave the replacement unable to review.
For a source build using `bosun:dev`, reset reports that the development image
must be rebuilt and loaded before reviews can run; use `--force` to accept that
interruption. Snapshot storage is shared by all local Bosun clusters, so
`--purge-snapshots` refuses while any other Kind cluster exists, even with
`--force`.

Run `bosun doctor --provider claude-bosun` to inspect readiness, or add `--json`
for automation. It exits nonzero when a required check fails and reports fixes.
A published reviewer image that has not been pulled into the Kind node yet is
reported as `not cached`: the first review can pull it. A missing local `bosun:dev`
image, invalid image metadata, or version mismatch is a failure. The controller
Deployment is optional for local reviews; when present, doctor reports its image
and readiness. Skill versions are independent revisions of the embedded review
instructions. A differing skill is left alone so local edits are preserved;
inspect it before using `bosun init --force`. Doctor reports both Claude and Codex
skills, but only a missing or outdated skill for the selected provider fails the
readiness result. An intentionally edited skill is reported as differing without
failing the health check.

From the Bosun repository:

```bash
./scripts/kind-up.sh
```

The script:

1. collects any exported provider credentials;
2. runs `bosun up` to create the cluster, the namespace, and the Secret, falling
   back to credential discovery when nothing was exported;
3. builds `bosun:dev` against the pinned bridgectl version (override with `BRIDGECTL_VERSION`);
4. loads the image directly into Kind, so no registry is required;
5. installs the Bosun Helm chart in development mode.

No GitHub credential or webhook secret is required.

## Review any local Git repository

```bash
./scripts/review-local.sh ~/src/my-project
```

Or review the current directory:

```bash
./scripts/review-local.sh .
```

The script creates a self-contained Git snapshot in Kind's mounted development area, including linked worktrees, default-branch refs, staged changes, unstaged changes, and untracked files. `.env` is excluded. It creates a one-shot reviewer Job, waits for it to succeed or fail, prints the review to your terminal, and exits non-zero if the Job failed.

Setup and review commands explicitly select `kind-bosun` (or
`kind-$BOSUN_KIND_CLUSTER`). They do not use your active Kubernetes context.

This means a coding agent can trigger Bosun locally with:

```bash
/path/to/bosun/scripts/review-local.sh "$PWD"
```

The repository does not need a GitHub remote. Bosun does not push, commit, or modify the developer's original checkout.

## Tuning the session

The headless provider exits when it finishes. The review only succeeds after
a successful session exit; partial output and deadlines count as failures.
`BOSUN_REVIEW_TIMEOUT_SECONDS` (default 1800) limits the review, and the Job's
deadline includes an additional 120 seconds for startup:

```bash
BOSUN_REVIEW_TIMEOUT_SECONDS=600 ./scripts/review-local.sh .
```

## Inspecting a run

While a review is running:

```bash
kubectl -n bosun get jobs,pods
kubectl -n bosun logs -f job/<job-name>
```

## Rebuild after changing Bosun

Run `./scripts/kind-up.sh` again. It rebuilds and reloads `bosun:dev` and upgrades the Helm release.

## A cluster from before the Go migration

`./scripts/kind-up.sh` can fail on a long-lived Kind cluster with:

```
Error: UPGRADE FAILED: cannot patch "bosun-bosun" with kind Deployment:
Deployment.apps "bosun-bosun" is invalid: spec.selector: ... field is immutable
```

This means the cluster still holds a release installed before the Go migration,
when the chart's Deployment selector did not carry
`app.kubernetes.io/instance`. `spec.selector` is immutable, so Helm cannot patch
it. Published charts are unaffected — every tagged chart has the current
selector — so this only reaches a development cluster that has been alive since
before that change.

The failure is quiet: the old pod keeps running, and only `helm history bosun -n
bosun` shows the release in `failed`.

Delete the Deployment and run the script again. Helm recreates it, and nothing
else in the release is immutable:

```bash
kubectl -n bosun delete deployment bosun-bosun
./scripts/kind-up.sh
```

`bosun down && bosun up` works too, and costs a cluster rebuild.

## Remove everything

```bash
bosun down                  # or ./scripts/kind-down.sh, which calls it
bosun down --keep-snapshots # keep local review snapshots
```

This deletes the Kind cluster and, unless you keep them, repository snapshots
under `~/Library/Application Support/bosun/repos` on macOS or
`~/.local/share/bosun/repos` on Linux. `XDG_DATA_HOME/bosun/repos` takes
precedence over those defaults on either platform. Set `BOSUN_REPOS_DIR`
to an absolute path before creating the cluster to use another disk; `bosun down`
keeps a custom directory for manual cleanup. The snapshot directory is shared by every
Bosun cluster on the host, so `--keep-snapshots` matters when you run more than
one.

Clusters created before this path change keep their `/tmp/bosun-repos` mount.
Recreate one with `bosun down --keep-snapshots && bosun up` before submitting a
review. If a long-lived node reports `hostPath type check failed` or remains in
`ContainerCreating`, run `docker restart bosun-control-plane` to restore its
bind mount, then retry; recreating the cluster is another remedy.

## Reviewing from inside Claude Code or Codex

`bosun init` installs a review skill for the coding agents configured on this
machine, so you can ask the agent you are already working in to run a review
instead of switching to a terminal:

```bash
bosun init                      # installs for ~/.claude and ~/.codex
bosun init --target claude      # one agent
bosun init --print              # inspect the skill without installing it
```

The skill is embedded in the binary, so a Homebrew install can place it with no
repository checked out, and the instructions always match the CLI that shipped
them. Agents pick it up on their next session. `CODEX_HOME` is honoured, so a
relocated Codex configuration gets the skill where that Codex actually reads it.

A skill that differs from the one the binary ships is left alone — it may be a
local edit — and `--force` replaces it.

The skill exists mostly to encode three things an agent gets wrong unaided: a
review can run for 30 minutes and must be started with `--detach` and polled
rather than waited on, the review arrives on stdout while progress goes to
stderr, and the reviewer reads code without executing it, so its findings are
claims to judge rather than test results to apply.

## Native review command

Build the CLI with `make cli` (creates `bin/bosun`), or install it on your Go
binary path with `make install`. Run `make kind-up` once after updating Bosun to
rebuild the worker image. The CLI and worker image must both include the event
protocol; an old image cannot provide a complete structured result.

```bash
bosun review "$PWD"
bosun review "$PWD" --branch feature/login --base main --provider claude-bosun
bosun review "$PWD" --provider codex-bosun --timeout 20m
bosun review "$PWD" --json
bosun review "$PWD" --detach
bosun review-status <job-name> --follow
bosun review-result <job-name> --json
bosun review-result <job-name> --summary --against-ref HEAD
```

Without `--branch`, the snapshot includes the current commit and staged,
unstaged, and untracked files. An explicit `--branch` selects committed content
only, even if it names the current branch. It never switches your checkout.
`--base` selects the comparison base; Bosun resolves the default branch when
possible and requests an explicit base when ambiguous. No implicit fetch occurs.
The submission message prints the resolved base commit and merge base. For a
pull request from a fork, use the installed Bosun review skill: it fetches the
target repository's base branch, verifies it against GitHub's exact base commit,
and stops if the fetch fails or the branch has moved. Passing the fork's local
`main` as `--base` can silently review the wrong diff.
For a branch with no PR, the skill requires an explicit offline choice:
`BOSUN_REVIEW_OFFLINE=true`. In that mode, Bosun resolves the checkout's default
branch and reports the comparison it chose.

Flags work before or after the path. `--provider` overrides
`BOSUN_REVIEW_PROVIDER`; it does not change cluster credentials. Export the
credentials and rerun `make kind-up` when adding or refreshing them.

### Review effort

By default (`auto`) a review runs at the provider's default effort, and is
escalated to `deep` when the change is large. `--effort` pins a level:

```bash
bosun review "$PWD" --effort deep       # always deep
bosun review "$PWD" --effort standard   # never escalated
```

| Level | Codex (`codex-bosun`) | Claude (`claude-bosun`) |
| --- | --- | --- |
| `auto` (default) | `standard`, or `deep` above the threshold | same |
| `standard` | provider default | provider default |
| `deep` | `-c model_reasoning_effort=high` | `--effort high` |

**Escalation.** Before the provider starts, the reviewer sizes the change
exactly as the [coverage block](#review-coverage-and-residual-risks) does: added plus
deleted lines from the merge base, lockfiles and generated files excluded.
Above `BOSUN_REVIEW_ESCALATE_ABOVE_LINES` (default `800`) an `auto` review
runs at `deep`; `0` disables escalation. A smaller change also runs at `deep`
when it is mostly agent instructions: at least 50 changed lines, and more than
half the reviewable lines, in `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `SKILL.md`,
`.cursor/rules/`, `.claude/`, `.agents/`, `.github/workflows/`, `prompts/`, or
a runbook. These files are procedures an agent or operator executes, and a
skim misses an unhandled branch, so the reason reads
`instruction_lines=120 of 150`. A change that cannot be sized runs at
`standard` rather than failing. An explicit `--effort standard` or `deep` is
never escalated. The threshold is provisional until enough hosted reviews
publish coverage to calibrate it (#106).

`--effort` overrides `BOSUN_REVIEW_EFFORT`. An unknown level, or a negative
threshold, fails the submission rather than silently running at another
level. Every review records the level that ran and, when escalated, why:
`bosun review-result <job> --json` has `effort` and `effort_escalation`, the
text view prints `Effort: deep (escalated: reviewable_lines=1840 > 800)`, and
both are in the usage summary next to the token counts, so cost comparisons
between reviews stay honest. Hosted reviews take the chart values
`review.effort` and `review.escalateAboveLines`, and a deep review's coverage
footer says so; see [Setup](setup.md).

### Which image a review runs

`bosun review` resolves the reviewer image in this order:

1. `BOSUN_DEV_IMAGE`, then `BOSUN_REVIEW_IMAGE`, when either is set;
2. `ghcr.io/everydaydevopsio/bosun:<version>` when the CLI is a release build,
   that is when `bosun version` reports an exact `MAJOR.MINOR.PATCH`;
3. `bosun:dev` otherwise, the tag `./scripts/kind-up.sh` builds and loads.

A binary from `make cli` reports a `git describe` version such as
`v0.1.1-2-gabc1234`, which names no published image, so it stays on `bosun:dev`.

Before submitting any work, the CLI inspects that image on the Kind node and
refuses to run when it is not a Bosun image:

```text
image bosun:dev on the Kind node is a "bridgectl" image, so it has no bosun
binary to run; rebuild and reload it with ./scripts/kind-up.sh
```

That is what a Kind cluster left over from an earlier version of Bosun looks
like. Without the check the Job is created and the kubelet fails it with
`exec: "/usr/local/bin/bosun": stat ...: no such file or directory`, after the
snapshot has already been taken. A locally built tag that is missing from the
node is refused the same way, since nothing can pull it.

Two cases warn instead of failing: an image whose version label differs from the
CLI version, and a check that cannot run at all because `docker` or `crictl` is
unavailable. An image you named yourself through the environment is never
refused, only reported.

The backend is the configured local Kind cluster, whose node must mount the
configured durable snapshot directory at `/repos`. Bosun probes a marker from
inside the node before submitting a review. Remote clusters are not supported by this snapshot
transport. The CLI honors `KUBECONFIG`, explicitly selects `kind-bosun` (or
`kind-$BOSUN_KIND_CLUSTER`), and accepts `--context` and `--namespace` overrides.
It never silently chooses the active Kubernetes context.

With `--branch`, Bosun snapshots the named committed ref and ignores unrelated
modified or untracked files in your checkout. It does not switch your branch.
Without `--branch`, it includes working-tree changes; check the intended subject
before choosing that mode. A `repo_path ... not under any allowed path` error for
`/repos/review.*` means the worker image's bridgectl config is incompatible.
Update or rebuild the image with `/repos` in `config/bridge-bosun.yaml`; retrying
the same image cannot fix it.

Progress goes to stderr and the final review to stdout. JSON mode emits
versioned `bosun_event: 1` records on stdout. Updates include stage, elapsed time,
quiet time, session state, pod warnings, and deadline remaining. Provider
activity is distinct from a heartbeat; no percentage is fabricated. Detailed
file/tool actions are not available in the current bridgectl session schema.

Run metadata and completed results are stored privately in
`$XDG_STATE_HOME/bosun` (default `~/.local/state/bosun`), overridable with
`BOSUN_STATE_DIR`. Worker event journals beside snapshots preserve detached-run
results even after Kubernetes logs expire. Invoke `review-status` to collect a
detached result, and `review-result` to read a completed one.

`review-result` prints a header naming the outcome, the reviewed commit, the
base and merge base, and whether the review read uncommitted changes, followed
by each finding with a stable ID, and then the full report. `--summary` keeps
the header and finding titles and drops the report; `--json` emits a versioned
document for an agent to triage without parsing prose. `findings_reported:
false` distinguishes a reviewer that emitted no machine-readable findings from
one that found none — they have the same empty list and mean opposite things.

### Review coverage and residual risks

An empty findings list cannot say on its own whether the change was read
closely or skimmed, and elapsed time, tokens, and `turns` are poor proxies
(`turns` is always 1 for a Codex review). The result carries evidence instead.

`coverage` is measured by Bosun, not reported by the reviewer:

| Field | Meaning |
| --- | --- |
| `diff.merge_base` | the commit the change was sized against |
| `diff.reviewable` | files, additions, and deletions a reviewer has to read |
| `diff.generated`, `diff.generated_paths` | lockfiles, vendored, and generated files (by name, or the repository's `linguist-generated`/`linguist-vendored` attributes), counted separately |
| `reads.method` | `tool_calls` (Claude's Read tool plus parsed git commands) or `command_parsing` (Codex shell commands) |
| `reads.full_diff_viewed` | a command printed the whole change: Bosun checks the revisions it compared against the merge base, so `git diff HEAD` does not count. A diff limited by `--diff-filter`, `-S`, `-G`, or `--relative`, one of the index (`--cached`, `--staged`), or one written to a file (`--output`), never counts, and when the review read uncommitted changes only `git diff <merge base>` (against the working tree) does. A provider may still truncate very long output |
| `reads.changed_files_opened` / `changed_files` | reviewable changed files opened, of those with text content left to open (deleted and binary files are excluded) |
| `reads.changed_files_diffed` | changed files whose diff was requested by path (or by a directory above them) through a comparison Bosun verified against the merge base. Untracked files appear in no diff and count only when opened |
| `reads.unexamined_paths` | changed files neither opened nor diffed by path (up to 50) |
| `reads.context_files_opened` | files outside the diff read for context |
| `effort`, `effort_escalation` | the level the review ran at, and why an `auto` review was raised to `deep` (see [Review effort](#review-effort)) |

Read counts are a lower bound: a file read through a tool the adapter does not
recognise is not counted, and neither is a search (`grep`, `rg`, Claude's Grep
tool) that printed matching lines. A directory pathspec such as
`git diff A B -- internal/review/` covers the changed files beneath it. Only
reads a successful exit proves ran are counted: in `a && cat x; b` and
`a && cat x || b`, `cat x` may have been skipped, so it earns no credit. Output
also has to reach the reviewer whole: `git diff A...HEAD | wc -l`,
`cat x | head`, and `git diff A...HEAD > file` earn nothing, while a pipe into
`cat`, `less`, `more`, or `tee` keeps the credit as long as that command reads
the pipe (`| cat README.md` does not). Redirections apply left to right, as in a shell: `2>/dev/null 1>&2` discards the patch and earns nothing, while `1>&2 2>/dev/null` leaves it on the terminal. The adapters record paths only, never file content.
When either half is unavailable, `diff_note` or `reads_note` says why instead of
reporting zeros.

Sizing runs git in the reviewed checkout, so it runs nothing the checkout
configures: hooks, fsmonitor, external diff, and textconv drivers are disabled,
and a working-tree review whose `.git/config` defines filter drivers is not
sized (`diff_note` says so, including drivers pulled in by `include.path`)
because comparing against the working tree would run them. Untracked symlinks
count as one line and are never followed. Hosted reviews size against the pull
request's base, as the reviewer does.

`residual_risks` comes from the reviewer: risks specific to this change that
reading cannot settle, each with an `area`, the `risk`, and a `verify` step.
The prompt rules out generic entries such as "tests were not run". `[]` means
the reviewer said nothing is left to check; `null` means it was not reported.

The text view summarises both:

```text
Diff: 71 files (+322/−343); 1 generated or lockfile (+19800/−19600) not counted
Examined: full diff read; 12 of 70 changed files opened, 3 diffed by path, 55 not examined individually; 8 context files (command_parsing, a lower bound)
Residual risks:
  - [styles] Material components moved from legacy to MDC — verify: Compare the settings forms visually
```

`--against-ref REF` compares the reviewed commit with a ref in this checkout
and says plainly when they differ: "This review covers 0ac3791; HEAD is
1df570c. Changes after 0ac3791 were not reviewed." It never claims a finding
was fixed, and never fetches or re-runs anything. When either commit is not
available locally it declines to compare rather than guessing. Reviews
submitted before Bosun recorded provenance report `unknown` instead of a commit
parsed out of the report text. Snapshots are removed only after pod termination is confirmed;
if cleanup cannot be confirmed, the path is retained for inspection.

Ctrl-C in `bosun review` cancels its job and waits for pod termination before
cleanup. Ctrl-C in `review-status --follow` only stops watching. `--detach`
returns the job name and leaves the review running.

Duration estimates require at least five comparable successful runs for the
same repository, provider, image, and similar change size. They are approximate:
model configuration and provider load can differ. Until sufficient history
exists, the command reports that an estimate is unavailable. The execution
limit is always displayed separately.

Exit codes: 0 for a successful review (including one with findings), 1 for an
execution failure, 2 for invalid input/configuration, 124 for timeout, and 130
for interruption.

A failed review names which part failed, because the responses differ: a setup
or clone failure is usually yours to fix, a provider failure is usually worth
retrying, and a reviewer that declined to review is neither. A provider that is
still starting does not fail the review on the first short RPC deadline: Bosun
retries `list providers` with backoff for the two-minute startup allowance and
reports `provider_startup` if it never becomes ready. The reviewer Job
exits with a code for the stage, so a pod's terminated `exitCode` still carries
the classification after events and logs have expired:

| Exit | Stage | Message | Typically |
| --- | --- | --- | --- |
| 10 | setup | Bosun could not prepare the review | configuration, credentials, or workspace — check the message |
| 11 | clone | Bosun could not obtain the repository | token scope, repository name, or network |
| 12 | provider | The review provider failed | check the diagnostic code and follow its action |
| 13 | review | The reviewer did not review the change | the agent declined; the reason it gave is in the message |
| 14 | publish | The review completed but could not be published | the review succeeded; posting to GitHub did not |
| 15 | provider_startup | The review provider did not become ready | the sidecar or session was still warming up; within the startup allowance Bosun retries, and past it a resubmit is appropriate |

`bosun review` itself still exits 1 for any of these; the stage is in the
message it prints and in `bosun review-status`, which reports the reason rather
than a stored result that does not exist. `make review REPO=... ARGS='--provider claude-bosun'` and
`scripts/review-local.sh` delegate to the native CLI.

Provider exits include a stable diagnostic code: `AUTH_REVOKED`,
`AUTH_REJECTED`, `RATE_LIMITED`, or `UNKNOWN_EXIT`. Bosun classifies provider
output without copying raw provider text into the status, since errors can
contain credential or request details. The failed Job is not resumed after
credential repair; submit a new review. An `UNKNOWN_EXIT` means Bosun could not
identify the cause from the provider response. Check the provider sign-in and
retry once; if it repeats, inspect the provider runtime and bridgectl logs.

Set `BOSUN_QUIET_WARNING_AFTER=2m` to change when silent-provider updates are
flagged as unconfirmed progress. A quiet warning never kills the review by itself.

### Avoid repeated review command approvals

After upgrading Bosun, refresh the installed skill and persistent command
permissions:

```bash
bosun init --force
```

Restart the coding agent. Claude Code receives user-level grants in
`~/.claude/settings.json`, merged with existing settings, plus skill-scoped
grants when the skill is invoked. Codex's rules live in
`${CODEX_HOME:-~/.codex}/rules/bosun-review.rules` and apply across sessions,
including outside the skill. `bosun init --permissions=false` installs only
the skill. To revoke persistent grants, remove the four Bosun entries from
Claude's `permissions.allow` and remove the Codex rules file. Edited Codex
rules survive repeated setup unless `--force` is supplied. `--print` remains
read-only and prints the shared skill, not the permission settings.

If Claude settings change while `bosun init` writes them, it stops and names
the displaced settings file when needed. Reconcile that file with
`settings.json` before retrying; it may contain private settings, so keep its
file permissions restricted.

Codex loads every `.rules` file in that directory, so the Bosun file sits
alongside `default.rules` rather than replacing it. One unparsable file there
stops Codex from starting and names the offending file and line; if that
happens after an edit, fix or remove the file rather than the whole directory.

Grants match the literal command text, so run Bosun directly with resolved
arguments and read its output from the shell tool result. Wrapping it in
assignments, pipelines, `||` fallbacks, loops, or command substitutions puts
other programs in the same invocation and still triggers prompts. These grants cover submission (including first-use
Kind setup and model usage), polling, and result reads. They do not allow all
Bosun subcommands, arbitrary shell execution, or override managed policies,
network restrictions, explicit ask/deny rules, or workspace trust requirements.

## Developing Bosun with bridgectl and env-secrets

This optional direct-agent workflow is for contributors authorized to enroll
with the hosted Bridge instance and read a suitable AWS secret. The Kind-based
local review flow earlier in this guide does not require Bridge or
env-secrets setup.

To start an agent directly from this checkout, install bridgectl v1.8.0 or later
and `env-secrets` on the same host as the bridgectl daemon. Configure AWS
credentials with permission to read the selected Secrets Manager secret, then
copy the example:

```bash
cp .bridgectl.yaml.example .bridgectl.yaml
```

Set `secrets.aws.names` and `secrets.aws.region` in `.bridgectl.yaml` to a
secret and region your AWS credentials can access. Add `secrets.aws.profile`
if you use a named AWS CLI profile. Keep the secret project-scoped and limited
to the provider credentials needed for Bosun development. The example uses
placeholders and will not launch until you replace them. The local config is
gitignored.

Enroll this installation with Bridge once, then launch from the repository
root:

```bash
bridgectl login https://bridge.orchael.com
bridgectl "$PWD"
```

The `secrets.aws` block makes bridgectl preflight and invoke `env-secrets` for
the agent process. The secret values are not written to the config or passed
as command-line arguments. `bridge.required: true` requires a valid Bridge
enrollment before launch. See [bridgectl's configuration reference](https://github.com/orchael/bridgectl/blob/main/docs/docs/reference/configuration.md).
No separate `.env-secrets.yaml` file is needed. For the difference between this
host CLI and Bosun's pinned worker image, see [Working with bridgectl](bridgectl.md#base-image-pinning).
