# Setup

Bosun receives GitHub webhooks and creates one Kubernetes Job per review. Each Job clones the requested ref, runs a bridgectl non-interactive agent session, and posts the result back to the pull request when a PR number is available.

## 1. Build and publish the image

The bridgectl base image publishes no `latest` tag, so pin the version you run.
See [bridgectl.md](bridgectl.md) for details.

```bash
VERSION=1.0.0   # the version you are publishing as

docker build -t ghcr.io/YOUR_ORG/bosun:"$VERSION" .
docker push ghcr.io/YOUR_ORG/bosun:"$VERSION"
```

Set both `image.repository/tag` and `review.image` to that image.

Tagging a release (`vX.Y.Z`) runs `.github/workflows/publish.yml`, which builds
and pushes the image and the packaged chart for you.

## 2. Create credentials

Generate a high-entropy webhook secret:

```bash
openssl rand -hex 32
```

For this first implementation, create a fine-grained GitHub token scoped only to repositories Bosun reviews. It needs **Contents: read** and **Pull requests: read/write**. Store it in Kubernetes rather than Helm values.

The token is used only by Bosun's own worker process. It is passed to `git` through `GIT_ASKPASS`, so it is never written into the reviewed workspace's `.git/config`, and it is stripped from the environment handed to the AI provider.

For Codex:

```bash
kubectl create namespace bosun
kubectl -n bosun create secret generic bosun-webhook --from-literal=secret='YOUR_WEBHOOK_SECRET'
kubectl -n bosun create secret generic bosun-github --from-literal=token='YOUR_FINE_GRAINED_GITHUB_TOKEN'
kubectl -n bosun create secret generic bosun-ai --from-literal=openai-api-key='YOUR_OPENAI_API_KEY'
```

For Claude, use:

```bash
kubectl -n bosun create secret generic bosun-ai --from-literal=claude-code-oauth-token='YOUR_CLAUDE_CODE_OAUTH_TOKEN'
```

Do not put provider keys, GitHub tokens, or the webhook secret in `values.yaml`.

## 3. Install

Create a values override:

```yaml
image:
  repository: ghcr.io/YOUR_ORG/bosun
  tag: YOUR_VERSION
review:
  image: ghcr.io/YOUR_ORG/bosun:YOUR_VERSION
  provider: codex-bosun
  effort: auto       # standard, or deep above escalateAboveLines; or pin standard|deep
  escalateAboveLines: 800   # reviewable lines; 0 disables escalation
ingress:
  enabled: true
  className: nginx
  host: bosun.example.com
  tlsSecretName: bosun-tls
```

Use `codex-bosun` or `claude-bosun`, not the packaged provider names. The
packaged `codex` provider runs an interactive terminal UI, so its output is
screen repaints that Bosun rejects rather than post to a pull request. See
[bridgectl.md](bridgectl.md#choosing-a-provider).

`review.effort` sets how hard every hosted review works. `deep` raises Codex's
reasoning effort and Claude's effort level to `high`; `standard` keeps the
provider's own default. `auto`, the default, runs `standard` unless the pull
request has more than `review.escalateAboveLines` reviewable lines (added plus
deleted, lockfiles and generated files excluded), or is mostly agent
instructions, skills, runbooks or CI workflows (see
[Review effort](local-development.md#review-effort)), when it runs `deep`. Set
`escalateAboveLines: 0` to turn escalation off. Each review records the level
that ran, and a deep review's coverage footer says whether it was escalated.
See [Review effort](local-development.md#review-effort).

Then install:

```bash
helm upgrade --install bosun ./charts/bosun -n bosun --create-namespace -f values.production.yaml
kubectl -n bosun rollout status deployment/bosun-bosun
```

The webhook endpoint is `https://bosun.example.com/webhooks/github`.

## 4. Configure GitHub

For a **GitHub App**, configure one App-level webhook under the App's **General
→ Webhook** settings; do not create a separate repository webhook for every
installed repository. Set the payload URL to
`https://bosun.example.com/webhooks/github`, use `application/json`, enter the
same secret stored in `bosun-webhook`, and keep SSL verification enabled.
Then, under **Permissions & events**, select **Pull request**, **Issue comment**,
and **Pull request review comment**.
The **Issue comment** checkbox is hidden until the App has **Issues: Read-only**
permission. Add that permission, save, reopen the settings, and then select the
event. Each installation owner must accept newly requested permissions before
the installation uses them. See [github-app.md](github-app.md) for the full
permission and event table.

For a **repository-level webhook** used with a token, create the webhook in each
repository (or at the organization level) with the same URL, content type,
secret, and event subscriptions.

Bosun verifies `X-Hub-Signature-256` before accepting an event.

A review starts when:
- a PR is opened, reopened, synchronized, or marked ready for review; or
- an owner, member, or collaborator comments `@bosun-review review` on a pull request.

Branch creation starts a review only when `review.triggers.branchCreated` is
enabled and the App is also subscribed to **Create**.

Draft pull requests are skipped. A draft that is opened or pushed to does not
start a review; marking it ready for review does. Commenting `@bosun-review
review` still reviews a draft, because that is someone asking for it directly.

Comment-triggered reviews resolve the current PR head at execution time.

Comments from bots are ignored, and comments on plain issues are ignored. Widen
or narrow who may spend model credits with `review.allowedAssociations`, and
change the trigger phrase with `review.command` (before 0.3.0 it was
`@bridgectl review`):

```yaml
review:
  command: "@bosun-review review"
  allowedAssociations: "OWNER,MEMBER,COLLABORATOR"
```

Retried deliveries map to the same Job name, so GitHub's redeliveries do not
queue duplicate reviews.

## 5. Verify

```bash
kubectl -n bosun get pods
curl https://bosun.example.com/healthz
kubectl -n bosun get jobs
kubectl -n bosun logs job/REVIEW_JOB_NAME
```

Open a test PR and leave `@bosun-review review`. The resulting review appears as a pull-request review headed **Bosun code review**, with one inline comment per finding anchored to the diff. A review whose findings cannot be anchored arrives as a conversation comment under the same heading, and a failed review as one headed **Bosun code review failed**.

### Identify Bosun's output

Bosun publishes under the identity it authenticated with: a GitHub App
installation publishes as `<app-slug>[bot]` -- `bosun-reviewer[bot]` for an App
slugged `bosun-reviewer` -- while the `GITHUB_TOKEN` fallback publishes as that
token's user. The slug is chosen when the App is registered, so the login
differs per installation and is not a constant any consumer can hardcode.

Read the exact login from a review this installation has already published:

```bash
OWNER_REPO=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
gh api "repos/$OWNER_REPO/pulls/$PR_NUMBER/reviews" \
  --jq '.[] | select(.body | startswith("## Bosun code review")) | .user.login'
gh api "repos/$OWNER_REPO/issues/$PR_NUMBER/comments" \
  --jq '.[] | select(.body | startswith("## Bosun code review")) | .user.login'
```

Both surfaces are worth querying: every review publishes as a pull-request
review, while a failure publishes as a conversation comment. Pull requests
reviewed before 0.3.2 also carry clean reviews as conversation comments.

Select Bosun's output by the marker lines -- `## Bosun code review` and
`## Bosun code review failed` -- which are stable across installations. Use the
login to tell Bosun apart from other bots on a busy pull request, not as the
primary filter.

Branch-created reviews have no PR thread to post to, so their initial output is retained in the Job log. A production follow-up should publish these as GitHub Checks and attach the full review there.

## Security notes

The webhook Deployment can create Jobs only in its namespace. Both the webhook and the review Jobs run as the unprivileged `bridge` user (UID 1001) with `runAsNonRoot`. Review Jobs do not mount a Kubernetes service-account token, drop Linux capabilities, have bounded resources and runtime, and are automatically removed after the configured TTL.

Webhook signature verification fails closed: if `GITHUB_WEBHOOK_SECRET` is unset, every delivery is rejected rather than validated against an empty key.

Enable `networkPolicy.enabled=true` to restrict reviewer Jobs to DNS and outbound HTTPS, so a prompt-injected agent cannot reach other workloads in the cluster.

Treat reviewed repositories as untrusted input. The AI is instructed not to modify code, but it can inspect repository text that contains prompt injection. Bosun keeps the GitHub token out of the agent's environment and out of the workspace, but the provider credential is necessarily present. For stronger isolation, enable the NetworkPolicy, add a read-only clone handoff, use dedicated review nodes or a sandboxed runtime class, and move to per-installation GitHub App credentials. A GitHub App is preferable to a long-lived token for a production installation, and Bosun supports one today — see [github-app.md](github-app.md).
