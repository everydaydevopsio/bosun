package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/everydaydevopsio/bosun/internal/evidence"
)

func TestWorkerEvidencePreservesIdentityWithoutRawReview(t *testing.T) {
	root := filepath.Join(t.TempDir(), "evidence")
	model := "claude-opus-5-5"
	summary := UsageSummary{RunID: "job-1", Repo: "private/example", PRNumber: 5,
		HeadSHA: strings.Repeat("b", 40), BaseSHA: strings.Repeat("a", 40),
		Provider: "claude-bosun", Effort: "deep", Outcome: "completed",
		StartedAt: time.Now().UTC(), Usage: ProviderUsage{TokenUsage: TokenUsage{Model: &model}}}
	structured := `{"schema_version":1,"findings":[{"id":"F1","severity":"high","body":"private source content"}]}`
	coverage := `{"schema_version":1,"diff":{"merge_base":"unknown"},"reads":{"changed_files":2,"changed_files_unexamined":1,"unexamined_paths":["one.go"]}}`
	if err := writeWorkerEvidence(root, summary, structured, coverage); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "private/example") || strings.Contains(string(b), "private source content") {
			t.Fatal("private review content leaked into evidence manifest")
		}
	}
	s, err := evidence.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	key := workerEvidenceReviewID(summary)
	got, err := s.Read(key, "job-1")
	if err != nil || got.Outcome != "completed" || got.Model != model || got.FindingsStatus != "reported" || len(got.Findings) != 1 || got.ExaminationStatus != "partial" {
		t.Fatalf("worker evidence incomplete: %+v, %v", got, err)
	}
}

func TestWorkerEvidenceKeepsFailureStageWithoutReasonText(t *testing.T) {
	root := filepath.Join(t.TempDir(), "evidence")
	summary := UsageSummary{RunID: "failed-job", Repo: "example/repo", Outcome: "failed",
		FailureStage: "provider", StartedAt: time.Now().UTC()}
	if err := writeWorkerEvidence(root, summary, "", ""); err != nil {
		t.Fatal(err)
	}
	s, err := evidence.OpenStore(root)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Read(workerEvidenceReviewID(summary), summary.RunID)
	if err != nil || m.Outcome != "failed" || m.FailureStage != "provider" {
		t.Fatalf("failure provenance: %+v, %v", m, err)
	}
}
