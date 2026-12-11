package localreview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/everydaydevopsio/bosun/internal/evidence"
)

func TestOptionalEvidenceSurvivesStateRestartAndSnapshotExpiry(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BOSUN_STATE_DIR", filepath.Join(root, "state"))
	t.Setenv("BOSUN_EVIDENCE_DIR", filepath.Join(root, "evidence"))
	r := &record{Job: "attempt-1", Repo: "example/repo", Branch: "feature", Provider: "claude-bosun",
		ReviewedSHA: strings.Repeat("b", 40), BaseSHA: strings.Repeat("a", 40),
		Started: time.Now().UTC().Truncate(time.Second), Outcome: "completed", Finished: time.Now().UTC(),
		Structured: `{"schema_version":1,"findings":[{"id":"F1","severity":"high"}]}`}
	if err := save(r); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "state", "attempt-1.json")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest string
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".json" {
			manifest = entry.Name()
		}
	}
	if manifest == "" {
		t.Fatal("durable evidence missing after snapshot/state deletion")
	}
	s, err := evidence.OpenStore(filepath.Join(root, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Read(strings.Split(manifest, "--")[0], "attempt-1")
	if err != nil || got.Outcome != "completed" || got.FindingsStatus != "reported" || len(got.Findings) != 1 {
		t.Fatalf("terminal evidence did not survive: %+v, %v", got, err)
	}
}
