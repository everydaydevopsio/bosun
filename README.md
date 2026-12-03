# Bosun

[![CI](https://github.com/everydaydevopsio/bosun/actions/workflows/ci.yml/badge.svg)](https://github.com/everydaydevopsio/bosun/actions/workflows/ci.yml)
[![Publish](https://github.com/everydaydevopsio/bosun/actions/workflows/publish.yml/badge.svg)](https://github.com/everydaydevopsio/bosun/actions/workflows/publish.yml)
[![License](https://img.shields.io/github/license/everydaydevopsio/bosun)](LICENSE)
[![Release](https://img.shields.io/github/v/release/everydaydevopsio/bosun)](https://github.com/everydaydevopsio/bosun/releases)

Bosun is an event-driven AI code-review controller built on [orchael/bridgectl](https://github.com/orchael/bridgectl).

It replaces the hosted-reviewer shape with infrastructure you control:

```mermaid
flowchart TD
    dev["developer / AI agent"]

    subgraph gh["GitHub"]
        repo["repository"]
        review["PR review comment"]
    end

    subgraph k8s["your Kubernetes cluster"]
        hook["Bosun webhook service"]

        subgraph pod["disposable reviewer pod"]
            direction TB
            clone["clone the exact ref/SHA"] --> run["bridgectl run<br/>--no-tty"] --> ai["configured AI provider"]
        end
    end

    dev -->|"push branch or @bosun-review review"| repo
    repo -->|"signed webhook"| hook
    hook -->|"create Kubernetes Job"| clone
    ai -->|"post findings"| review
```

## Triggers

Bosun reviews a pull request when it is opened, on every push to it afterwards, and on `@bosun-review review` comments. A human, CI automation, or another AI agent can request a review without receiving the model credential.

Branch creation is also a trigger, off by default (`review.triggers.branchCreated`). A branch push and the pull request opened from it review the same commit, so enabling it makes the ordinary `git push -u` then `gh pr create` flow pay for two identical reviews — and because `review.maxConcurrent` is counted across the namespace rather than per repository, the duplicate takes a slot and pushes the pull request's own review into the queue behind it. Turn it on when branches are pushed that will not become pull requests soon.

Draft pull requests do not trigger automatic reviews; marking one ready for review does. An explicit `@bosun-review review` comment still works on a draft.

Comment triggers are restricted to the author associations in `review.allowedAssociations` (`OWNER,MEMBER,COLLABORATOR` by default), and comments from bots are ignored so a review cannot trigger itself.

The phrase is `review.command` (`BOSUN_REVIEW_COMMAND`), matched case-insensitively anywhere in the comment. It defaults to `@bosun-review review`; [`bosun-review`](https://github.com/bosun-review) is a GitHub account the project owns, so the mention autocompletes and notifies nobody else. Releases before 0.3.0 used `@bridgectl review`; set `review.command: "@bridgectl review"` to keep it.

## Why bridgectl

Bosun is orchestration, not another agent runtime. The same review primitive runs locally through `scripts/review-local.sh` and remotely as a Kubernetes Job. Provider selection remains a bridgectl concern.

Bosun speaks bridgectl's gRPC `BridgeService` directly rather than shelling out: it starts a session, delivers the prompt with `WriteInput`, and ends the session with `StopSession`. See [docs/bridgectl.md](docs/bridgectl.md).

## Develop this repo with bridgectl and env-secrets

Install `bridgectl` and `env-secrets`, and make sure your AWS profile can read
the configured Secrets Manager secret. Copy the example launch config:

```bash
cp .bridgectl.yaml.example .bridgectl.yaml
```

The example uses placeholders. Set the AWS secret name and region in your local
`.bridgectl.yaml`; add `profile` if you use a named AWS profile. Use a
project-scoped secret containing only the provider credentials this repo needs.
The local file is gitignored; commit changes to the example only when updating
the shared developer defaults. See the [bridgectl developer setup guide](docs/local-development.md#developing-bosun-with-bridgectl-and-env-secrets).

Log into Bridge once if this machine is not enrolled, then launch Bosun from
the repository root:

```bash
bridgectl login https://bridge.orchael.com
bridgectl "$PWD"
```

The `secrets.aws` section tells bridgectl to preflight and run `env-secrets`
for the agent process. Secret values are delivered to that process and are not
stored in `.bridgectl.yaml`. You do not need to run `env-secrets` manually or
create a separate `.env-secrets.yaml` file. `bridge.required: true` makes the
launch stop unless this installation is enrolled with Bridge.

## Local development — no GitHub required

Bosun reviews any local Git checkout, including uncommitted changes, in a Kind
cluster it creates for you. With the released CLI and an authenticated `codex` or
`claude` on your machine, that is one command:

```bash
bosun review ~/src/project-to-review --local-credentials
```

The first run creates the Kind cluster, creates the namespace, copies this
machine's provider sign-in into the cluster's `bosun-ai` Secret, and runs the
review. Later runs reuse all of it. `bosun down` removes the cluster and its
snapshots; `bosun up --local-credentials` prepares a cluster ahead of time or
refreshes credentials after you re-authenticate.

What that one command does, end to end:

```mermaid
sequenceDiagram
    autonumber
    actor you as you
    participant cli as bosun CLI
    participant kind as Kind cluster
    participant pod as reviewer pod

    you->>cli: bosun review ~/src/project --local-credentials
    Note over cli,kind: first run only — create the cluster, the bosun<br/>namespace, and the host snapshot mount at /repos
    cli->>kind: copy this machine's provider sign-in into the bosun-ai Secret
    cli->>kind: write a Git snapshot of the checkout into the mounted /repos
    Note right of cli: commits, staged, unstaged and<br/>untracked files, excluding .env
    cli->>kind: create a one-shot reviewer Job
    kind->>pod: start the pod with that snapshot mounted
    pod->>pod: bridgectl run --no-tty
    pod-->>cli: review on stdout, progress on stderr
    cli-->>you: print the review, then remove the snapshot
```

Nothing leaves your machine except the prompt and diff your chosen AI provider
receives. The reviewed repository never needs to exist on GitHub.

`--local-credentials` looks for an already-exported variable
(`OPENAI_API_KEY`, `CODEX_AUTH`, `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY`,
`CLAUDE_CREDENTIALS`, `GEMINI_API_KEY`), then `codex`'s `auth.json`, then
`claude`'s credentials — from the macOS Keychain, or `~/.claude/.credentials.json`
elsewhere. Only the selected provider's credentials are mounted into the reviewer
Job. Without the flag, nothing is copied and the cluster uses whatever Secret is
already there.

Working from a source checkout instead, where the reviewer image is built locally:

```bash
make setup
make kind-up    # builds bosun:dev, loads it, and installs the chart
make cli
./bin/bosun review ~/src/project-to-review --provider codex-bosun
```

Use `make install` to install the `bosun` command on your Go binary path. Review
another branch with `bosun review "$PWD" --branch feature/name --base main`.
The CLI shows progress, elapsed time, errors, and history-based duration estimates.
`make review REPO=...` remains a compatibility entrypoint.

The result is printed to the terminal. The reviewed repository does not need to exist on GitHub. See the [no-build quick start](docs/local-development.md#quick-start-review-a-checkout-without-building-anything).

Use `codex-bosun` or `claude-bosun`. The packaged `codex` provider runs Codex's
interactive TUI, so its output is screen repaints and Bosun rejects it rather
than post that to a pull request; `codex-bosun` runs `codex exec` headless
instead. See [docs/bridgectl.md](docs/bridgectl.md#choosing-a-provider).

## Install

### CLI (macOS and Linux)

```bash
brew install everydaydevopsio/bosun/bosun
bosun version
```

`bosun init` installs the matching review skill for configured coding agents.
`bosun doctor` reports local Kind and skill health; `bosun reset` recreates a
stale Kind cluster while retaining review snapshots. See
[local development](docs/local-development.md#start-the-environment) for flags
and recovery steps.

macOS builds are signed with a Developer ID certificate and notarized by Apple, so
they run without a Gatekeeper prompt. Windows binaries are not published yet.

Or download a release archive from the
[releases page](https://github.com/everydaydevopsio/bosun/releases) and verify it
against `checksums.txt`. To build from source:

```bash
make cli    # ./bin/bosun, version-stamped from git describe
make install
```

### Update the CLI (macOS and Linux)

Bosun is distributed as a Homebrew cask, so the same two commands update it on
either platform:

```bash
brew update                   # refresh the everydaydevopsio/bosun tap
brew upgrade --cask bosun
bosun version                 # confirm the new version
```

`brew update` is the step that matters. `brew upgrade` compares the installed
version against the tap clone on your machine, so a stale clone reports nothing
to do even when a newer release exists — which is what you see if
`HOMEBREW_NO_AUTO_UPDATE=1` is set in your environment. Check what your clone
currently offers with:

```bash
brew info everydaydevopsio/bosun/bosun
```

If that version trails the
[latest release](https://github.com/everydaydevopsio/bosun/releases), run
`brew update` and try again.

After upgrading, reinstall the review skill so your coding agents pick up the
instructions that shipped with the new binary:

```bash
bosun init --force
```

Plain `bosun init` leaves an existing skill alone when it differs from the one
the binary ships, on the assumption the difference is a local edit, so an
upgrade needs `--force` to take effect.

Installs from a release archive or `make install` are not managed by Homebrew;
re-download or rebuild those. The controller is versioned and upgraded
separately — see [Controller (Kubernetes)](#controller-kubernetes).

### Controller (Kubernetes)

```bash
helm install bosun oci://ghcr.io/everydaydevopsio/charts/bosun --version <version>
```

Upgrade an existing install the same way, with the new chart version:

```bash
helm upgrade bosun oci://ghcr.io/everydaydevopsio/charts/bosun --version <version>
```

The chart's `image.tag` defaults to its `appVersion`, so it always pulls the image
it was released with. No `latest` tag is published — pin a version or a digest.
The CLI and the chart are released from the same tag but upgrade independently;
updating one does not update the other.

For an end-to-end path from nothing to reviews on your pull requests, including
what it costs each month:

- [docs/self-hosted-digitalocean.md](docs/self-hosted-digitalocean.md) — a
  single-node DigitalOcean cluster, $24–36/month plus model usage.
- [docs/self-hosted-local-tunnel.md](docs/self-hosted-local-tunnel.md) — Kind on
  your own machine behind a tunnel, free with Cloudflare Tunnel.

## Quick start

1. Build and publish this image, pinning the bridgectl version you run (see [docs/bridgectl.md](docs/bridgectl.md)).
2. Create the `bosun-webhook`, `bosun-github`, and `bosun-ai` Kubernetes Secrets.
3. Install `charts/bosun`.
4. Expose `/webhooks/github` over TLS.
5. Configure the GitHub webhook.
6. Comment `@bosun-review review` on a test PR as a repository owner, member, or collaborator.

See [docs/setup.md](docs/setup.md) for exact commands, permissions, Helm values, and security guidance.

## Operations

- `review.maxConcurrent` (default 3) caps simultaneous reviewer Jobs; a namespace-scoped Kubernetes Lease serializes admission across replicas.
- `review.queue.maxQueued` (default 50) lets deliveries that arrive at capacity wait instead of being refused. A queued review is a suspended Job with no pod; the controller starts the oldest one every `review.queue.intervalSeconds` (default 10) when a slot is free, and a newer request for the same pull request replaces its queued predecessor. A review waiting longer than `review.queue.timeoutSeconds` (default 7200) is dropped and logged at ERROR. Only a full queue answers 503, which GitHub does not redeliver, and that refusal is logged at WARN. Set `maxQueued: 0` to restore refusal at capacity.
- `review.sweep.intervalSeconds` (default 300) runs a pass that lists the open pull requests on every repository the GitHub App is installed on and requests a review for any non-draft head commit Bosun has not published a review or failure for — the safety net for a webhook lost before it was stored. It reads GitHub with a read-only installation token, considers only pull requests updated within `review.sweep.lookbackSeconds` (default 86400) and not within `review.sweep.graceSeconds` (default 300, left to the webhook), requests at most `review.sweep.maxPerPass` (default 10) reviews per pass, and logs each one at WARN. Set `intervalSeconds: 0` to turn it off; it is off automatically without a GitHub App.
- `replicaCount` (default 2), `preStopSleepSeconds` (default 10) and `terminationGracePeriodSeconds` (default 45) keep a ready controller behind the webhook during rollouts: the terminating pod keeps serving while the ingress stops routing to it, then drains.
- `review.timeoutSeconds` (default 1800) is the single timeout for a review; the Job deadline is derived from it.
- `logging.format` (`text` or `json`) and `logging.level` mirror bridgectl's slog setup.
- Production installs should use a GitHub App rather than a PAT — see [docs/github-app.md](docs/github-app.md).

## Current scope

PR reviews are published as pull-request reviews with inline comments, falling back to a conversation comment when no finding can be anchored to the diff. A failed review publishes a failure comment rather than nothing. GitHub App installation tokens are supported, with a PAT fallback. A branch-created review has no pull request to post to, so it publishes as a check run on the reviewed commit; when a pull request opens on that commit later, GitHub surfaces it there. See [docs/github-app.md](docs/github-app.md#branch-only-reviews).

## Releasing

Releases are cut from **Actions → Publish** with a `patch`/`minor`/`major` choice;
one tag produces the image, the chart, and the signed CLI archives. See
[docs/releasing.md](docs/releasing.md) for the required secrets and the recovery
procedure for a release that fails after tagging.

## License

MIT License - see [LICENSE](LICENSE) file for details.
