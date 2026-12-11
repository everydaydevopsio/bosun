package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func example(now time.Time) Manifest {
	return Manifest{SchemaVersion: SchemaVersion, ReviewID: "review-1", AttemptID: "attempt-1",
		BaseRevision: strings.Repeat("a", 40), HeadRevision: strings.Repeat("b", 40),
		PromptVersion: "v1", ConfigDigest: Unknown, Provider: "claude-bosun", Model: Unknown,
		Effort: "deep", Outcome: Unknown, FindingsStatus: Unknown, CoverageDigest: Unknown, UsageDigest: Unknown,
		RecordedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour)}
}

func TestStorePersistsTerminalAcrossRestartAndRejectsContradictions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "evidence")
	s, err := OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	m := example(now)
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	m.Outcome = "completed"
	m.Findings = []FindingRef{{ID: "F1", Severity: "high"}}
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(m); err != nil {
		t.Fatalf("idempotent write failed: %v", err)
	}
	reopened, err := OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Read(m.ReviewID, m.AttemptID)
	if err != nil || got.Outcome != "completed" || len(got.Findings) != 1 {
		t.Fatalf("terminal evidence not recovered after restart: %+v, %v", got, err)
	}
	m.Outcome = "failed"
	if err := reopened.Write(m); err == nil {
		t.Fatal("contradictory terminal outcome accepted")
	}
}

func TestStoreRejectsTamperingSecretsAndUnsafeAccess(t *testing.T) {
	root := filepath.Join(t.TempDir(), "evidence")
	s, err := OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	m := example(time.Now().UTC())
	m.Model = "sk-test-secret-value"
	if err := s.Write(m); err == nil {
		t.Fatal("secret-shaped model accepted")
	}
	m.Model = Unknown
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "review-1--attempt-1.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, []byte(`{"extra":"field"}`)...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(m.ReviewID, m.AttemptID); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	if _, err := s.Read("../escape", "attempt"); err == nil {
		t.Fatal("path traversal accepted")
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(root); err == nil {
		t.Fatal("public evidence directory accepted")
	}
}

func TestManifestExaminationStatusValidationAndLegacyCompatibility(t *testing.T) {
	m := example(time.Now().UTC())
	if err := m.Seal(); err != nil {
		t.Fatalf("legacy manifest without examination status: %v", err)
	}
	if err := m.Verify(); err != nil {
		t.Fatalf("legacy manifest verification: %v", err)
	}
	m.ExaminationStatus = "file-commands-observed"
	if err := m.Seal(); err != nil {
		t.Fatalf("observed status: %v", err)
	}
	m.ExaminationStatus = "model-comprehended"
	if err := m.Validate(); err == nil {
		t.Fatal("unsupported comprehension claim accepted")
	}
}

func TestExaminationEvidenceEnrichesUnknownWithoutContradiction(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	m := example(time.Now().UTC().Truncate(time.Second))
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	m.ExaminationStatus = "partial"
	if err := s.Write(m); err != nil {
		t.Fatalf("legacy evidence could not be enriched: %v", err)
	}
	m.ExaminationStatus = "file-commands-observed"
	if err := s.Write(m); err == nil {
		t.Fatal("contradictory examination status accepted")
	}
}

func TestRetentionOverrideAndExpiry(t *testing.T) {
	policy, err := ResolveRetention(Retention{Metadata: 30 * 24 * time.Hour}, Retention{Metadata: 7 * 24 * time.Hour})
	if err != nil || policy.Metadata != 7*24*time.Hour || policy.Patch != 90*24*time.Hour || policy.Transcript != 7*24*time.Hour {
		t.Fatalf("wrong retention precedence: %+v, %v", policy, err)
	}
	if _, err := ResolveRetention(Retention{Metadata: -time.Hour}, Retention{}); err == nil {
		t.Fatal("negative retention accepted")
	}
	s, err := OpenStore(filepath.Join(t.TempDir(), "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	m := example(now)
	m.ExpiresAt = now.Add(time.Hour)
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	if count, err := s.PruneExpired(now.Add(30 * time.Minute)); err != nil || count != 0 {
		t.Fatalf("early pruning: %d, %v", count, err)
	}
	if count, err := s.PruneExpired(now.Add(2 * time.Hour)); err != nil || count != 1 {
		t.Fatalf("expired pruning: %d, %v", count, err)
	}
	if _, err := s.Read(m.ReviewID, m.AttemptID); !os.IsNotExist(err) {
		t.Fatalf("expired manifest still available: %v", err)
	}
}

func TestPruneRejectsUnknownFieldsInsteadOfDeletingEvidence(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	m := example(now.Add(-2 * time.Hour))
	m.ExpiresAt = now.Add(-time.Hour)
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	path, err := s.path(m.ReviewID, m.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = []byte(strings.Replace(string(b), "\"digest_sha256\":", "\"unexpected\": true, \"digest_sha256\":", 1))
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if count, err := s.PruneExpired(now); err == nil || count != 0 {
		t.Fatalf("pruned evidence containing an unknown field: %d, %v", count, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("corrupt record deleted: %v", err)
	}
}

func TestManifestRejectsUnsafeFailureStage(t *testing.T) {
	m := example(time.Now().UTC())
	m.Outcome = "failed"
	m.FailureStage = "provider"
	if err := m.Validate(); err != nil {
		t.Fatalf("valid failure stage: %v", err)
	}
	m.FailureStage = "provider private transcript"
	if err := m.Validate(); err == nil {
		t.Fatal("free-text failure stage accepted")
	}
}

func TestUnknownAttemptAllowsOnlyMonotonicEnrichment(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	m := example(time.Now().UTC().Truncate(time.Second))
	if err := s.Write(m); err != nil {
		t.Fatal(err)
	}
	enriched := m
	enriched.Model = "claude-opus"
	if err := s.Write(enriched); err != nil {
		t.Fatalf("unknown attempt enrichment failed: %v", err)
	}
	contradiction := enriched
	contradiction.Provider = "codex-bosun"
	contradiction.Outcome = "completed"
	if err := s.Write(contradiction); err == nil {
		t.Fatal("provider identity drift accepted during terminal transition")
	}
	contradiction = enriched
	contradiction.Model = "other-model"
	if err := s.Write(contradiction); err == nil {
		t.Fatal("model identity drift accepted")
	}
	enriched.Outcome = "failed"
	enriched.FailureStage = "provider"
	if err := s.Write(enriched); err != nil {
		t.Fatalf("terminal enrichment failed: %v", err)
	}
	if err := s.Write(enriched); err != nil {
		t.Fatalf("duplicate terminal write failed: %v", err)
	}
}
