package review

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	bridgev1 "github.com/everydaydevopsio/bosun/internal/bridgev1"
	"github.com/everydaydevopsio/bosun/internal/cluster"
	"github.com/everydaydevopsio/bosun/internal/progress"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type snapshotPathPolicyError struct {
	cause     error
	workspace string
}

// bridgectl v1.4.4 reports path-policy denials with this phrase. Recheck this
// match and scripts/smoke-bridge-path.sh when the Dockerfile pin changes.
const pathPolicyDenial = "not under any allowed path"

func (e *snapshotPathPolicyError) Error() string {
	image := os.Getenv("BOSUN_WORKER_IMAGE")
	if image == "" {
		image = "the current Bosun worker image"
	}
	return fmt.Sprintf("nonretryable bridgectl path-policy incompatibility in %s: workspace %q is rejected; config/bridge-bosun.yaml must allow %s and %s. Rebuild or update the worker image before retrying: %v", image, e.workspace, cluster.ContainerRepos, HostedWorkspaceRoot, e.cause)
}
func (e *snapshotPathPolicyError) Unwrap() error { return e.cause }

func isSnapshotPathPolicyError(err error) bool {
	var pathError *snapshotPathPolicyError
	return errors.As(err, &pathError)
}

func agentFailureStage(err error) Stage {
	if isSnapshotPathPolicyError(err) {
		return StageSetup
	}
	return StageProvider
}

func bridgeTarget() string {
	dir := os.Getenv("BRIDGECTL_STATE_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config", "bridgectl")
	}
	socket := filepath.Join(dir, "server.sock")
	if _, err := os.Stat(socket); err == nil {
		return "unix://" + socket
	}
	if b, err := os.ReadFile(filepath.Join(dir, "server.addr")); err == nil {
		v := strings.TrimSpace(string(b))
		if strings.HasPrefix(v, "/") {
			return "unix://" + v
		}
		return v
	}
	return ""
}
func connectBridge(ctx context.Context) (*grpc.ClientConn, error) {
	target := bridgeTarget()
	if target == "" {
		config := os.Getenv("BOSUN_BRIDGE_CONFIG")
		if config == "" {
			config = "/app/bosun/config/bridge-bosun.yaml"
		}
		cmd := exec.CommandContext(ctx, "bridgectl", "server", "start", "--config", config)
		cmd.Env = agentEnvironment()
		diagnostic := &diagnosticBuffer{}
		cmd.Stderr = diagnostic
		cmd.Stdout = diagnostic
		sanitize := diagnosticRedactor()
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start bridgectl: %w", err)
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		deadline := time.Now().Add(30 * time.Second)
		for target == "" && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case err := <-exited:
				if err != nil {
					return nil, fmt.Errorf("bridgectl startup exited: %w: %s", err, sanitize(diagnostic.String()))
				}
				exited = nil
			case <-time.After(200 * time.Millisecond):
			}
			target = bridgeTarget()
		}
		if target == "" {
			return nil, fmt.Errorf("bridgectl server did not start within 30s: %s", sanitize(diagnostic.String()))
		}
	}
	return grpc.DialContext(ctx, target, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		dialer := net.Dialer{}
		if strings.HasPrefix(target, "unix://") {
			return dialer.DialContext(ctx, "unix", strings.TrimPrefix(target, "unix://"))
		}
		return dialer.DialContext(ctx, "tcp", target)
	}))
}

// Preflight spends two budgets, not one. Health carries WaitForReady, so it
// blocks until bridgectl is actually serving and legitimately takes most of the
// startup on a loaded host; ListProviders is a question for a server already
// answering, and wants only a normal call budget. They shared a single 10s
// deadline until #117: a start slow enough to use the budget up left the lookup
// with whatever milliseconds remained, and the review died as "list providers:
// DeadlineExceeded" roughly 12s in -- naming the wrong call, blaming the
// provider, and sending people to check credentials that were already good.
// Resubmitting worked, because the next pod started faster.
//
// The readiness budget stays inside the Job's startup allowance
// (startupAllowanceSeconds) together with the socket wait in connectBridge, so
// a bridgectl that never starts still fails well before the Job deadline.
var (
	bridgeReadyTimeout = 60 * time.Second
	bridgeCallTimeout  = 10 * time.Second
)

func bridgePreflight(ctx context.Context, client bridgev1.BridgeServiceClient, provider string) (string, error) {
	readyCtx, cancelReady := context.WithTimeout(ctx, bridgeReadyTimeout)
	defer cancelReady()
	health, err := client.Health(readyCtx, &bridgev1.HealthRequest{}, grpc.WaitForReady(true))
	if err != nil {
		return "", fmt.Errorf("bridgectl did not become ready within %s: %w", bridgeReadyTimeout, err)
	}
	listCtx, cancelList := context.WithTimeout(ctx, bridgeCallTimeout)
	defer cancelList()
	providers, err := client.ListProviders(listCtx, &bridgev1.ListProvidersRequest{})
	if err != nil {
		return "", fmt.Errorf("list providers: %w", err)
	}
	for _, p := range providers.Providers {
		if p.Provider == provider && p.Available {
			return health.ServerInstanceId, nil
		}
	}
	return "", fmt.Errorf("provider %q is missing or unavailable in bridgectl", provider)
}

func runBridge(ctx context.Context, workspace, provider, prompt string, max time.Duration) (string, error) {
	if provider == "codex-bosun" {
		if err := checkCodexCredentials(); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, max)
	defer cancel()
	conn, err := connectBridge(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	client := bridgev1.NewBridgeServiceClient(conn)
	instance, err := bridgePreflight(ctx, client, provider)
	if err != nil {
		return "", err
	}
	ctx = context.WithValue(ctx, bridgeInstanceKey{}, instance)
	return runSession(ctx, client, workspace, provider, prompt)
}

type bridgeInstanceKey struct{}

func runSession(ctx context.Context, client bridgev1.BridgeServiceClient, workspace, provider, prompt string) (string, error) {
	ctx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	sessionID, clientID := uuid.NewString(), uuid.NewString()
	var opts map[string]string
	if argumentProvider(provider) {
		opts = map[string]string{"arg:prompt": prompt}
	}
	response, err := client.StartSession(ctx, &bridgev1.StartSessionRequest{ProjectId: "bosun-review", SessionId: sessionID, RepoPath: workspace, Provider: provider, AgentOpts: opts, InitialCols: 200, InitialRows: 50})
	if err != nil {
		cleanWorkspace := filepath.Clean(workspace)
		bosunWorkspace := strings.HasPrefix(cleanWorkspace, cluster.ContainerRepos+"/review.") || strings.HasPrefix(cleanWorkspace, HostedWorkspaceRoot+"/ws-")
		if status.Code(err) == codes.InvalidArgument && bosunWorkspace && strings.Contains(err.Error(), "repo_path") && strings.Contains(err.Error(), pathPolicyDenial) {
			return "", &snapshotPathPolicyError{cause: err, workspace: cleanWorkspace}
		}
		return "", fmt.Errorf("start bridge session: %w", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := client.StopSession(stopCtx, &bridgev1.StopSessionRequest{SessionId: sessionID, Force: true}); err != nil {
			progress.From(ctx).Emit("warning", "Could not confirm agent session cleanup")
		}
	}()
	if response.SessionId != sessionID {
		return "", fmt.Errorf("bridgectl returned unexpected session identity")
	}
	if response.Status == bridgev1.SessionStatus_SESSION_STATUS_FAILED {
		return "", fmt.Errorf("bridgectl session failed during startup")
	}
	stream, err := client.AttachSession(ctx, &bridgev1.AttachSessionRequest{SessionId: sessionID, ClientId: clientID, Role: bridgev1.AttachRole_ATTACH_ROLE_WRITER})
	if err != nil {
		return "", fmt.Errorf("attach bridge session: %w", err)
	}
	var out strings.Builder
	meter := usageFrom(ctx)
	// A fragment held back mid-stream is ordinary text once the stream ends.
	// Release it here rather than letting it reach the second, whole-output
	// filter pass, which has no flush of its own.
	settled := func() string { return out.String() + meter.flushPartial() }
	reporter := progress.From(ctx)
	reporter.Emit("stage", "reviewing")
	type received struct {
		event *bridgev1.AttachSessionEvent
		err   error
	}
	incoming := make(chan received)
	receive := func(s bridgev1.BridgeService_AttachSessionClient) {
		go func() {
			for {
				e, err := s.Recv()
				select {
				case incoming <- received{e, err}:
				case <-ctx.Done():
					return
				}
				if err != nil {
					return
				}
			}
		}()
	}
	receive(stream)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var seq uint64
	sent := opts != nil
	retries := 0
	for {
		var event *bridgev1.AttachSessionEvent
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
			checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			state, err := client.GetSession(checkCtx, &bridgev1.GetSessionRequest{SessionId: sessionID})
			cancel()
			if err != nil {
				reporter.Emit("warning", "Session status unavailable")
				continue
			}
			if state.Status == bridgev1.SessionStatus_SESSION_STATUS_FAILED || (state.ExitRecorded && (state.ExitCode != 0 || state.Error != "")) {
				return "", providerExitError(provider, state.ExitCode, state.Error, settled())
			}
			reporter.Emit("session", fmt.Sprintf("Session %s; last sequence %d", state.Status, state.LastSeq))
			continue
		case r := <-incoming:
			if r.err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				if retries >= 3 {
					return "", fmt.Errorf("review stream ended before successful session exit: %w", r.err)
				}
				instance, _ := ctx.Value(bridgeInstanceKey{}).(string)
				if instance == "" {
					return "", fmt.Errorf("review stream ended before successful session exit: %w", r.err)
				}
				retries++
				checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				health, e := client.Health(checkCtx, &bridgev1.HealthRequest{})
				cancel()
				if e != nil || health.ServerInstanceId != instance {
					return "", fmt.Errorf("bridgectl unavailable or restarted; original review cannot be recovered")
				}
				reporter.Emit("warning", "Reconnecting to original review session")
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(time.Duration(retries) * time.Second):
				}
				next, e := client.AttachSession(ctx, &bridgev1.AttachSessionRequest{SessionId: sessionID, ClientId: clientID, Role: bridgev1.AttachRole_ATTACH_ROLE_WRITER, AfterSeq: seq})
				if e != nil {
					return "", fmt.Errorf("reattach session: %w", e)
				}
				receive(next)
				continue
			}
			event = r.event
		}
		if event.Type == bridgev1.AttachEventType_ATTACH_EVENT_TYPE_REPLAY_GAP {
			return "", fmt.Errorf("review output incomplete: bridgectl replay gap")
		}
		if event.Seq > 0 {
			if event.Seq <= seq {
				continue
			}
			seq = event.Seq
		}

		switch event.Type {
		case bridgev1.AttachEventType_ATTACH_EVENT_TYPE_ATTACHED:
			if sent {
				continue
			}
			data := append([]byte(prompt), '\n')
			response, e := client.WriteInput(ctx, &bridgev1.WriteInputRequest{SessionId: sessionID, ClientId: clientID, Data: data})
			if e != nil {
				return "", fmt.Errorf("deliver prompt (not retried): %w", e)
			}
			if !response.Accepted || response.BytesWritten != uint32(len(data)) {
				return "", fmt.Errorf("provider rejected or partially accepted review prompt")
			}
			sent = true
		case bridgev1.AttachEventType_ATTACH_EVENT_TYPE_OUTPUT:
			reporter.Emit("activity", "Provider output received")
			payload := meter.filter(string(event.Payload))
			out.WriteString(payload)
			if payload != "" && argumentProvider(provider) && !strings.HasSuffix(payload, "\n") {
				out.WriteByte('\n')
			}
		case bridgev1.AttachEventType_ATTACH_EVENT_TYPE_SESSION_EXIT:
			if event.ExitCode != 0 || event.Error != "" {
				return "", providerExitError(provider, event.ExitCode, event.Error, settled())
			}
			// settled() flushes destructively; take it once and reuse it, or
			// the emptiness check consumes the held fragment.
			review := settled()
			if strings.TrimSpace(review) == "" {
				return "", fmt.Errorf("agent session produced no output")
			}
			return CleanOutput(review), nil
		case bridgev1.AttachEventType_ATTACH_EVENT_TYPE_THINKING:
			reporter.Emit("activity", "Provider active")
		case bridgev1.AttachEventType_ATTACH_EVENT_TYPE_ERROR:
			return "", providerExitError(provider, event.ExitCode, event.Error, settled())
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}
	}
}
func CleanOutput(raw string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"))
}

// Retain only bounded startup diagnostics; credentials are redacted before use.
type diagnosticBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.data = append(b.data, p...)
	if len(b.data) > 8192 {
		b.data = append([]byte(nil), b.data[len(b.data)-8192:]...)
	}
	return n, nil
}
func (b *diagnosticBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.data))
}

// Bosun-owned headless providers receive one positional prompt and closed stdin.
func argumentProvider(provider string) bool {
	return provider == "codex-bosun" || provider == "claude-bosun"
}
