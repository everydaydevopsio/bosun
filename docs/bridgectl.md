# Working with bridgectl

Bosun runs its Go reviewer inside the bridgectl image and drives the local
`BridgeService` gRPC API through `internal/review/bridge.go`.

## Base image pinning

The Dockerfile pins `ghcr.io/orchael/bridgectl:v1.4.4`; the image publishes
version tags, not `latest`. Override the pin with `BRIDGECTL_VERSION` for
`make build` / `make kind-up`, or `--build-arg BRIDGECTL_VERSION=vX.Y.Z` for
Docker. This pin controls the bridgectl worker image; it does not set the
version of the host CLI used to launch a direct local agent session. That host
CLI needs bridgectl v1.8.0 or later for repository `secrets.aws` and
`bridge.required` settings, and does not need to match the worker image. See
[local developer setup](local-development.md#developing-bosun-with-bridgectl-and-env-secrets).

## Driving a session

The reviewer starts `bridgectl server start --config
/app/bosun/config/bridge-bosun.yaml` when no local server is present. That
configuration adds Bosun's `codex-bosun` and `claude-bosun` providers. Provider processes inherit
AI credentials but not Bosun's GitHub token or App credentials.

The same config allows `/repos`, the Kind mount used for local `review.*`
snapshots, and `/tmp/bosun-review`, the dedicated root for hosted review
workspaces. Other paths outside bridgectl's normal home allowance stay blocked.
If a worker image lacks this entry, startup reports a nonretryable setup error
with the worker image reference and the config path. Update the worker image
before retrying. CI and release validation check both workspace roots and an
outside path with the pinned bridgectl version:

```bash
scripts/smoke-bridge-path.sh bosun:test
```

For diagnosis against an already released image, pass the candidate config as
the second argument. This mounts only that file into a disposable container.

A review starts a session, attaches to its output stream, collects output,
and stops the session during cleanup. The review succeeds only after a
successful `SESSION_EXIT` with nonempty output. Stream errors, nonzero exits,
and deadlines fail the review rather than publishing partial output.

For `codex-bosun` and `claude-bosun`, Bosun passes the prompt as `agent_opts["arg:prompt"]`.
Other providers receive it through `WriteInput` after the writer attaches.
The configured review deadline covers authentication, checkout, agent execution,
and publishing.

Do not pipe a prompt into `bridgectl session start --no-tty`: stdin EOF can
stop that session before the provider finishes. Bosun owns the session through
gRPC instead.

## Choosing a provider

`codex-bosun` is the default for the Go controller, Helm chart, and local scripts.
`claude-bosun` is the other supported choice. The packaged `codex` provider is an
interactive terminal UI and is unsuitable for unattended reviews.

`opencode` is not supported. It is a stream-JSON provider and the base image
ships it, but `credentials.ForProvider` recognises only the `codex`, `claude` and
`gemini` prefixes, so a Job created with `BOSUN_REVIEW_PROVIDER=opencode` receives
no model credentials at all and the review fails inside the provider. Supporting
it means deciding which credentials it should be given; that is tracked in #18.

Bosun's headless provider runs the packaged executable at
`/app/node_modules/@openai/codex/bin/codex.js` with `exec`, `--color never`, and
`--sandbox read-only`. Its shell wrapper forwards the prompt as one quoted
argument and redirects stdin from `/dev/null`: Codex otherwise waits for EOF
on the pipe that bridgectl keeps open.

`stream_json: true` disables PTY allocation. Plain stdout lines are forwarded
as output events, and Bosun preserves their line boundaries in the review.

`internal/review/credentials.go` writes `CODEX_AUTH` to `$CODEX_HOME/auth.json`
(or `~/.codex/auth.json`) with mode 0600. It also supports
`CLAUDE_CREDENTIALS` for file-based Claude authentication. Raw file credentials
are removed from the child environment after materialization.

## Regenerating the stubs

`proto/bridge/v1/bridge.proto` is vendored from bridgectl. After updating it:

```bash
make proto
```

This requires `protoc` and the `protoc-gen-go` and `protoc-gen-go-grpc` plugins
in `GOPATH/bin`. Generated Go bindings live in `internal/bridgev1/` and are
checked into Git, so normal builds and tests do not require regeneration.

## Live review observability

Bosun checks `Health` and `ListProviders` before starting a review, validates
prompt acceptance, monitors `GetSession`, and records output/activity separately
from the final review. A thinking event updates the activity timestamp without
logging its content. Replay gaps fail the review instead of accepting partial
output. Recoverable attachment failures resume the original session at the last
sequence, with a bounded retry count and a server-instance check; prompts are
not resent on reattachment. Cleanup failures are reported separately.

The host CLI watches Kubernetes and consumes versioned worker events. It does
not expose the pod's gRPC server to the host. The current vendored API does not
expose tool/file progress or a completion percentage. Plain `codex-bosun` output
only establishes activity when text arrives; silence is not proof of a hang.

## Bosun provider names

Use `codex-bosun` (the default, renamed from `codex-exec`) or `claude-bosun`.
Rebuild/reload the worker image and refresh your exported
`BOSUN_REVIEW_PROVIDER` when upgrading; the old custom name is not an alias.
The packaged provider names remain separate from these Bosun-owned definitions.

`claude-bosun` runs the packaged Claude executable with `--print`, stream JSON
output, and session persistence disabled. An adapter forwards the final review;
on incomplete runs it adds a bounded summary of denied tool calls (command
shape, not raw arguments or events). If a compound or `git -C` command is
denied and the review is incomplete, the adapter starts one fresh attempt with
instructions to use single Git commands from the checkout root. Usage includes
both attempts; read coverage describes the final attempt. If that attempt also
cannot review, the Job fails with an incomplete status. The Git allowlist is in
`scripts/claude-review-adapter.js`. On provider failures it classifies a
bounded stderr tail without printing its contents. The prompt is a quoted
argument and stdin is closed.
The wrapper adds the exact mounted checkout to Git's per-pod safe-directory
config before Claude starts, because local snapshots have a different owner.
`--permission-mode dontAsk` and an explicit tool allowlist permit reading,
searching, and Git inspection without interactive approval; edits and arbitrary
shell/test commands are not preapproved. This tool policy is not an OS sandbox.
It accepts `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY`, or materialized
`CLAUDE_CREDENTIALS`. No credential values belong in the provider YAML.

Codex reviews require `openai-api-key` or `codex-auth` in the configured AI
Kubernetes Secret. Selecting `--provider codex-bosun` does not copy credentials
from the host or provision that Secret. A Secret containing only Claude
credentials cannot authenticate Codex. The worker checks for a key or usable
saved auth before starting bridgectl and reports missing credentials explicitly.
The Codex wrapper maps `OPENAI_API_KEY` to the invocation's `CODEX_API_KEY`,
preserving an explicitly supplied `CODEX_API_KEY`.
