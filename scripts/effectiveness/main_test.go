package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 1, nil }

func TestExtractRejectsNonPrivateOutputLocations(t *testing.T) {
	start, end := window(t)
	for _, out := range []string{"relative-output", string(filepath.Separator)} {
		if err := extract(t.TempDir(), out, "", start, end); err == nil {
			t.Fatalf("accepted output %q", out)
		}
	}
	root := t.TempDir()
	marker := filepath.Join(root, ".git")
	if err := os.Mkdir(marker, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marker, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "restricted")
	if err := extract(t.TempDir(), out, "", start, end); err == nil {
		t.Fatal("accepted output inside Git worktree")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("created rejected output: %v", err)
	}
	linked := t.TempDir()
	if err := os.Symlink(marker, filepath.Join(linked, ".git")); err != nil {
		t.Fatal(err)
	}
	if !inGitWorktree(filepath.Join(linked, "restricted")) {
		t.Fatal("missed symlinked Git worktree marker")
	}
}

func TestWriteRowPropagatesStorageFailure(t *testing.T) {
	if err := writeRow(failedWriter{}, map[string]string{"id": "one"}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected write failure, got %v", err)
	}
	if err := writeRow(shortWriter{}, map[string]string{"id": "one"}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected short write failure, got %v", err)
	}
}

func TestFailedFindingsStayOutOfCompletedRatesAndUsageBucketsReconcile(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	records := map[string]map[string]any{
		"failed": {
			"Job": "failed", "Started": "2026-11-10T00:00:00Z", "Outcome": "failed",
			"Structured": `{"schema_version":1,"findings":[{"id":"F1","severity":"high"}]}`,
			"Usage":      `{"schema_version":1,"usage":{"status":"available","input_tokens":1,"output_tokens":1},"provider_started":false}`,
		},
		"completed": {
			"Job": "completed", "Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
			"Structured": `{"schema_version":1,"findings":[]}`,
		},
	}
	for name, value := range records {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start, end := window(t)
	if err := extract(state, out, "", start, end); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m metrics
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.StructuredReported != 1 || m.Findings != 0 || m.StructuredRate == nil || *m.StructuredRate != 1 ||
		m.UsageAvailableNotStarted != 1 || m.UsageAvailable+m.UsageAvailableNotStarted+m.UsagePartial+m.UsageMissing != m.Included {
		t.Fatalf("completed findings or usage buckets incorrect: %+v", m)
	}
	findings, err := os.ReadFile(filepath.Join(out, "bosun-findings.jsonl"))
	if err != nil || len(findings) != 0 {
		t.Fatalf("failed review finding entered export: %q, %v", findings, err)
	}
}

func TestVerifyOutputDetectsCorruption(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "one.json"), []byte(`{"Job":"one","Started":"2026-11-10T00:00:00Z","Outcome":"completed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	start, end := window(t)
	if err := extract(state, out, "", start, end); err != nil {
		t.Fatal(err)
	}
	if err := verifyOutput(out); err != nil {
		t.Fatalf("valid extraction failed verification: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "bosun-review-runs.jsonl"), []byte("truncated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyOutput(out); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("expected digest mismatch, got %v", err)
	}
}

func TestReadJournalReportsOversizeEvidence(t *testing.T) {
	root := t.TempDir()
	snapshot := filepath.Join(root, "review")
	f, err := os.Create(snapshot + ".events")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(4<<20 + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got := readJournal(root, snapshot, "review")
	if !got.SkippedOversize || got.Outcome != "" {
		t.Fatalf("oversize journal must be reported without invented outcome: %+v", got)
	}
}

func TestRepeatedJournalUsageAndZeroStateFinishSelectFirstDuplicate(t *testing.T) {
	state, out, journals := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "z"} {
		snapshot := filepath.Join(journals, name)
		b, err := json.Marshal(map[string]any{
			"Job": name, "Started": "2026-11-10T00:00:00Z",
			"Outcome": "completed", "Finished": "0001-01-01T00:00:00Z", "Snapshot": snapshot,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		input := 10
		if name == "z" {
			input = 30
		}
		events := []map[string]any{
			{"bosun_event": 1, "run": name, "seq": 1, "type": "usage", "message": `{"schema_version":1,"run_id":"same","pod_uid":"pod","usage":{"status":"available","input_tokens":1,"output_tokens":1}}`},
			{"bosun_event": 1, "run": name, "seq": 2, "type": "usage", "message": fmt.Sprintf(`{"schema_version":1,"run_id":"same","pod_uid":"pod","usage":{"status":"available","input_tokens":%d,"output_tokens":1}}`, input)},
		}
		var journal []byte
		for _, event := range events {
			line, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			journal = append(journal, append(line, '\n')...)
		}
		if err := os.WriteFile(snapshot+".events", journal, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start, end := window(t)
	if err := extract(state, out, journals, start, end); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-review-runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var r row
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.InputTokens == nil || *r.InputTokens != 10 {
		t.Fatalf("last journal envelope or duplicate selection differed: %+v", r)
	}
}

func TestExtractionPreservesMissingnessAndRedactsReviewContent(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	journalRoot := t.TempDir()
	write := func(name string, value map[string]any) {
		t.Helper()
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("one", map[string]any{
		"Job": "one", "Repo": "example.invalid/repo", "Provider": "codex-bosun", "Outcome": "completed",
		"Started": "2026-11-07T00:00:00Z", "Finished": "2026-11-07T00:01:00Z",
		"Result": "sensitive review text", "Failure": "secret diagnostic",
		"Usage":      `{"schema_version":1,"run_id":"one","provider_started":true,"worker_seconds":60,"usage":{"status":"available","input_tokens":5,"output_tokens":2}}`,
		"Structured": `{"schema_version":1,"findings":[{"id":"F1","path":"secret/path.go","severity":"high","title":"sensitive finding title"}]}`,
		"Coverage":   `{"schema_version":1,"diff":{"reviewable":{"additions":600,"deletions":1}},"reads":{"full_diff_viewed":false,"changed_files":10,"changed_files_unexamined":4}}`,
	})
	write("two", map[string]any{"Job": "two", "Started": "2026-12-06T23:59:59Z", "Outcome": "failed", "Failure": "secret diagnostic"})
	write("three", map[string]any{"Job": "three", "Started": "2026-12-07T00:00:00Z", "Outcome": "completed"})
	write("four", map[string]any{"Job": "four", "Started": "2026-11-08T00:00:00Z", "Snapshot": filepath.Join(journalRoot, "snapshot-four")})
	journal := `{"bosun_event":1,"run":"four","seq":1,"type":"usage","message":"{\"schema_version\":1,\"run_id\":\"four\",\"provider_started\":true,\"usage\":{\"status\":\"available\"}}"}` + "\n" +
		`{"bosun_event":1,"run":"four","seq":2,"type":"findings","message":"{\"schema_version\":1,\"findings\":[]}"}` + "\n" +
		`{"bosun_event":1,"run":"four","seq":3,"type":"completed","time":"2026-11-08T00:01:00Z","message":"sensitive review text"}` + "\n"
	if err := os.WriteFile(filepath.Join(journalRoot, "snapshot-four.events"), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	start, end := window(t)
	if err := extract(state, out, journalRoot, start, end); err != nil {
		t.Fatalf("extract: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m metrics
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Included != 3 || m.Completed != 2 || m.Failed != 1 || m.RecoveredFromJournal != 1 || m.ProviderStarted != 2 || m.UsageAvailable != 1 || m.UsagePartial != 1 || m.StructuredReported != 2 || m.LargeReviews != 1 || m.LargeWithoutFullDiff != 1 {
		t.Fatalf("wrong metrics: %+v", m)
	}
	if m.TokenAvailabilityRate == nil || *m.TokenAvailabilityRate != .5 {
		t.Fatalf("token availability: %+v", m.TokenAvailabilityRate)
	}
	if m.ConfirmedCompletionRate == nil || *m.ConfirmedCompletionRate != 2.0/3 || m.FindingsPerCompleted == nil || *m.FindingsPerCompleted != .5 {
		t.Fatalf("completion and findings denominator: %+v", m)
	}
	if m.WorkerP90Seconds == nil || *m.WorkerP90Seconds != 60 {
		t.Fatalf("p90: %+v", m.WorkerP90Seconds)
	}
	if s := m.Segments["change_size_lines"]["501-800"]; s.Runs != 1 || s.Findings != 1 || s.WorkerDurationCount != 1 {
		t.Fatalf("large review segment: %+v", s)
	}
	for _, name := range []string{"bosun-review-runs.jsonl", "bosun-findings.jsonl"} {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"example.invalid/repo", "sensitive", "secret/path.go", "secret diagnostic"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("%s leaked %q", name, secret)
			}
		}
	}
}

func window(t *testing.T) (time.Time, time.Time) {
	t.Helper()
	start, err := time.Parse(time.DateOnly, "2026-11-07")
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse(time.DateOnly, "2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	return start, end
}

func TestPercentileUsesNearestRank(t *testing.T) {
	for _, test := range []struct {
		n    int
		want [3]float64
	}{{10, [3]float64{5, 9, 10}}, {70, [3]float64{35, 63, 67}}} {
		n := test.n
		values := make([]float64, n)
		for i := range values {
			values[i] = float64(i + 1)
		}
		for i, p := range []float64{.5, .9, .95} {
			want := test.want[i]
			if got := percentile(append([]float64(nil), values...), p); got == nil || *got != want {
				t.Errorf("n=%d p=%v: got %v, want %v", n, p, got, want)
			}
		}
	}
}

func TestExtractionReconcilesDuplicatesUnknownsAndMalformedTelemetry(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, value map[string]any) {
		t.Helper()
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	started := "2026-11-10T00:00:00Z"
	write("first", map[string]any{"Job": "one", "Started": started, "Outcome": "completed", "Usage": `{"schema_version":1,"run_id":"same","pod_uid":"pod","provider_started":true,"usage":{"status":"available","input_tokens":10,"output_tokens":2}}`})
	write("retry-duplicate", map[string]any{"Job": "two", "Started": started, "Outcome": "failed", "Usage": `{"schema_version":1,"run_id":"same","pod_uid":"pod","provider_started":true,"usage":{"status":"available"}}`})
	write("unknown", map[string]any{"Job": "three", "Started": started, "Usage": "broken JSON", "Coverage": `{"schema_version":1,"diff":{"reviewable":{"additions":900}},"reads":{"full_diff_viewed":false}}`})
	write("expired", map[string]any{"Job": "four", "Started": started, "Snapshot": filepath.Join(t.TempDir(), "expired")})
	write("bad", map[string]any{"Job": "five", "Started": "invalid date"})
	start, end := window(t)
	if err := extract(state, out, "", start, end); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m metrics
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.SourceFiles != 5 || m.Included != 3 || m.Completed != 1 || m.Failed != 0 || m.UnknownOutcome != 2 || m.ProviderStarted != 1 || m.UsageAvailable != 1 {
		t.Fatalf("missingness or duplicate accounting changed: %+v", m)
	}
	if m.TerminalSuccessRate == nil || *m.TerminalSuccessRate != 1 || m.OutcomeKnownRate == nil || *m.OutcomeKnownRate != 1.0/3 || m.ConfirmedCompletionRate == nil || *m.ConfirmedCompletionRate != 1.0/3 {
		t.Fatalf("invalid denominator: %+v", m)
	}
	if m.LargeReviews != 1 || m.LargeWithoutFullDiff != 1 {
		t.Fatalf("coverage evidence lost: %+v", m)
	}
}

func TestExtractionPrefersTerminalDuplicateOverEarlierUnknown(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, outcome := range map[string]string{"a-unknown": "", "z-completed": "completed"} {
		s := map[string]any{
			"Job": name, "Started": "2026-11-10T00:00:00Z", "Outcome": outcome,
			"Usage": `{"schema_version":1,"run_id":"same","pod_uid":"pod"}`,
		}
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start, end := window(t)
	if err := extract(state, out, "", start, end); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m metrics
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.SourceFiles != 2 || m.Included != 1 || m.Completed != 1 || m.UnknownOutcome != 0 {
		t.Fatalf("duplicate selection changed: %+v", m)
	}
}

func TestExtractionRecoversUsageWithoutReplacingStateOutcome(t *testing.T) {
	state, out, root := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(root, "review")
	s := map[string]any{
		"Job": "review", "Started": "2026-11-10T00:00:00Z", "Outcome": "completed",
		"Snapshot": snapshot,
	}
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(state, "review.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	event := `{"bosun_event":1,"run":"review","seq":1,"type":"usage","message":"{\"schema_version\":1,\"run_id\":\"review\",\"provider_started\":true,\"usage\":{\"status\":\"available\",\"input_tokens\":10,\"output_tokens\":2}}"}`
	if err := os.WriteFile(snapshot+".events", []byte(event+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start, end := window(t)
	if err := extract(state, out, root, start, end); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "bosun-metrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m metrics
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Completed != 1 || m.RecoveredFromJournal != 0 || m.ProviderStarted != 1 || m.UsageAvailable != 1 {
		t.Fatalf("journal evidence changed terminal source or usage: %+v", m)
	}
}

func TestExtractionRefusesPublicOutputDirectory(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.Chmod(out, 0o755); err != nil {
		t.Fatal(err)
	}
	start, end := window(t)
	if err := extract(state, out, "", start, end); err == nil || !strings.Contains(err.Error(), "private directory") {
		t.Fatalf("expected private output error, got %v", err)
	}
}

func TestExtractionFailurePreservesPriorOutput(t *testing.T) {
	out := t.TempDir()
	if err := os.Chmod(out, 0o700); err != nil {
		t.Fatal(err)
	}
	prior := filepath.Join(out, "bosun-review-runs.jsonl")
	if err := os.WriteFile(prior, []byte("previous run\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start, end := window(t)
	if err := extract(filepath.Join(t.TempDir(), "missing"), out, "", start, end); err == nil {
		t.Fatal("expected walk error")
	}
	b, err := os.ReadFile(prior)
	if err != nil || string(b) != "previous run\n" {
		t.Fatalf("prior output changed after failed extraction: %q, %v", b, err)
	}
}

func TestReadJournalRejectsSnapshotOutsideTrustedRoot(t *testing.T) {
	trusted, other := t.TempDir(), t.TempDir()
	snapshot := filepath.Join(other, "review")
	if err := os.WriteFile(snapshot+".events", []byte(`{"bosun_event":1,"run":"job","seq":1,"type":"completed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readJournal(trusted, snapshot, "job"); got.Outcome != "" || len(got.Raw) != 0 {
		t.Fatalf("read outside trusted root: %+v", got)
	}
}
