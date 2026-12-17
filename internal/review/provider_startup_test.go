package review

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/everydaydevopsio/bosun/internal/bridgev1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type startupBridge struct {
	pb.BridgeServiceClient
	mu        sync.Mutex
	calls     int
	failFirst int
	err       error
	available bool
}

func (b *startupBridge) ListProviders(ctx context.Context, _ *pb.ListProvidersRequest, _ ...grpc.CallOption) (*pb.ListProvidersResponse, error) {
	b.mu.Lock()
	b.calls++
	call := b.calls
	b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if call <= b.failFirst {
		return nil, b.err
	}
	return &pb.ListProvidersResponse{Providers: []*pb.ProviderInfo{{Provider: "codex-bosun", Available: b.available}}}, nil
}

func TestWaitForProviderRetriesUntilProviderIsAvailable(t *testing.T) {
	bridge := &startupBridge{failFirst: 2, err: status.Error(codes.DeadlineExceeded, "context deadline exceeded"), available: true}
	if err := waitForProvider(context.Background(), bridge, "codex-bosun", 5*time.Second); err != nil {
		t.Fatalf("waitForProvider() = %v, want nil after the provider became available", err)
	}
	if bridge.calls != 3 {
		t.Fatalf("ListProviders calls = %d, want 3", bridge.calls)
	}
}

func TestProviderStartupFailureIsItsOwnStage(t *testing.T) {
	bridge := &startupBridge{failFirst: 1000, err: status.Error(codes.DeadlineExceeded, "context deadline exceeded")}
	err := waitForProvider(context.Background(), bridge, "codex-bosun", 700*time.Millisecond)
	if err == nil {
		t.Fatal("waitForProvider() = nil, want a startup failure")
	}
	if !isProviderStartupError(err) {
		t.Fatalf("error %v is not a provider startup error", err)
	}
	for _, want := range []string{`provider "codex-bosun" did not become ready within 700ms`, "list providers: rpc error: code = DeadlineExceeded"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
	failure := fail(agentFailureStage(err), err)
	if got := agentFailureStage(err); got != StageProviderStartup {
		t.Fatalf("stage = %s, want %s", got, StageProviderStartup)
	}
	if got := ExitCode(failure); got != 15 {
		t.Fatalf("exit code = %d, want 15", got)
	}
	if got := Describe(failure); !strings.Contains(got, "did not become ready") {
		t.Fatalf("Describe() = %q, want the ready message", got)
	}
}

func TestWaitForProviderTreatsUnavailableProviderAsNotReady(t *testing.T) {
	bridge := &startupBridge{available: false}
	err := waitForProvider(context.Background(), bridge, "codex-bosun", 400*time.Millisecond)
	if err == nil || !isProviderStartupError(err) {
		t.Fatalf("waitForProvider() = %v, want a provider startup error", err)
	}
	if !strings.Contains(err.Error(), "missing or unavailable") {
		t.Fatalf("error %q should keep the unavailable-provider reason", err.Error())
	}
}

func TestWaitForProviderStopsWhenTheReviewIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitForProvider(ctx, &startupBridge{failFirst: 1000, err: errors.New("unavailable")}, "codex-bosun", 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("waitForProvider() = %v, want context.Canceled", err)
	}
	if isProviderStartupError(err) {
		t.Fatalf("a cancelled review must not be reported as a provider startup failure: %v", err)
	}
}
