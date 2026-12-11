// Command effectiveness extracts a read-only, sanitized local Bosun baseline.
// It deliberately does not export review text, paths, credentials, or failures.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type stored struct {
	Job, Repo, Provider, Outcome, Usage, Structured, Coverage, Snapshot string
	Started, Finished, WorkerFinished                                   time.Time
}

type usage struct {
	SchemaVersion    int     `json:"schema_version"`
	RunID            string  `json:"run_id"`
	PodUID           string  `json:"pod_uid"`
	WorkerVersion    string  `json:"worker_version"`
	CredentialMode   string  `json:"credential_mode"`
	Effort           string  `json:"effort"`
	EffortEscalation string  `json:"effort_escalation"`
	FailureStage     string  `json:"failure_stage"`
	CostStatus       string  `json:"cost_status"`
	WorkerSeconds    float64 `json:"worker_seconds"`
	ProviderStarted  bool    `json:"provider_started"`
	Usage            struct {
		Status       string `json:"status"`
		InputTokens  *int64 `json:"input_tokens"`
		OutputTokens *int64 `json:"output_tokens"`
	} `json:"usage"`
}

type coverage struct {
	SchemaVersion int `json:"schema_version"`
	Diff          *struct {
		Reviewable struct {
			Additions int `json:"additions"`
			Deletions int `json:"deletions"`
		} `json:"reviewable"`
	} `json:"diff"`
	Reads *struct {
		FullDiffViewed         bool `json:"full_diff_viewed"`
		ChangedFiles           int  `json:"changed_files"`
		ChangedFilesUnexamined int  `json:"changed_files_unexamined"`
	} `json:"reads"`
}

type structured struct {
	SchemaVersion int `json:"schema_version"`
	Findings      []struct {
		ID, Path, Severity, Title string
	} `json:"findings"`
}

type row struct {
	ID                 string   `json:"id"`
	RepoHash           string   `json:"repo_hash,omitempty"`
	Surface            string   `json:"surface"`
	StartedAt          string   `json:"started_at,omitempty"`
	FinishedAt         string   `json:"finished_at,omitempty"`
	Outcome            string   `json:"outcome,omitempty"`
	OutcomeSource      string   `json:"outcome_source,omitempty"`
	Provider           string   `json:"provider,omitempty"`
	WorkerVersion      string   `json:"worker_version,omitempty"`
	CredentialHint     string   `json:"credential_hint,omitempty"`
	Effort             string   `json:"effort,omitempty"`
	EffortEscalation   string   `json:"effort_escalation,omitempty"`
	WorkerSeconds      *float64 `json:"worker_seconds"`
	UsageStatus        string   `json:"usage_status"`
	InputTokens        *int64   `json:"input_tokens"`
	OutputTokens       *int64   `json:"output_tokens"`
	StructuredReported bool     `json:"structured_reported"`
	Findings           int      `json:"findings"`
	ReviewableLines    *int     `json:"reviewable_lines"`
	FullDiffRequested  *bool    `json:"full_diff_requested"`
	ChangedFiles       *int     `json:"changed_files"`
	UnexaminedFiles    *int     `json:"unexamined_files"`
	FailureStage       string   `json:"failure_stage,omitempty"`
	CostStatus         string   `json:"cost_status,omitempty"`
}

type finding struct {
	RunID, ID, Severity, PathHash, TitleHash string
}

type metrics struct {
	SchemaVersion            int                           `json:"schema_version"`
	Source                   string                        `json:"source"`
	WindowStart              string                        `json:"window_start"`
	WindowEnd                string                        `json:"window_end"`
	GeneratedAt              string                        `json:"generated_at"`
	SourceFiles              int                           `json:"source_files"`
	Included                 int                           `json:"included"`
	Completed                int                           `json:"completed"`
	Failed                   int                           `json:"failed"`
	TimedOut                 int                           `json:"timed_out"`
	Cancelled                int                           `json:"cancelled"`
	UnknownOutcome           int                           `json:"unknown_outcome"`
	RecoveredFromJournal     int                           `json:"recovered_from_journal"`
	JournalsSkippedOversize  int                           `json:"journals_skipped_oversize"`
	ProviderStarted          int                           `json:"provider_started"`
	UsageAvailable           int                           `json:"usage_available"`
	UsageAvailableNotStarted int                           `json:"usage_available_not_started"`
	UsagePartial             int                           `json:"usage_partial"`
	UsageMissing             int                           `json:"usage_missing"`
	StructuredReported       int                           `json:"structured_reported"`
	CoverageAvailable        int                           `json:"coverage_available"`
	ReadEvidenceAvailable    int                           `json:"read_evidence_available"`
	FullDiffRequested        int                           `json:"full_diff_requested"`
	Findings                 int                           `json:"findings"`
	LargeReviews             int                           `json:"large_reviews"`
	LargeWithoutFullDiff     int                           `json:"large_without_full_diff"`
	LargeMissingReadEvidence int                           `json:"large_missing_read_evidence"`
	WorkerP50Seconds         *float64                      `json:"worker_p50_seconds"`
	WorkerP90Seconds         *float64                      `json:"worker_p90_seconds"`
	WorkerP95Seconds         *float64                      `json:"worker_p95_seconds"`
	ConfirmedCompletionRate  *float64                      `json:"confirmed_completion_rate"`
	FindingsPerCompleted     *float64                      `json:"findings_per_completed"`
	Segments                 map[string]map[string]segment `json:"segments"`
	TerminalSuccessRate      *float64                      `json:"terminal_success_rate"`
	OutcomeKnownRate         *float64                      `json:"outcome_known_rate"`
	StructuredRate           *float64                      `json:"structured_rate"`
	TokenAvailabilityRate    *float64                      `json:"token_availability_rate"`
	FullDiffRate             *float64                      `json:"full_diff_rate"`
	Notes                    []string                      `json:"notes"`
}

type segment struct {
	Runs                int      `json:"runs"`
	Completed           int      `json:"completed"`
	Failed              int      `json:"failed"`
	TimedOut            int      `json:"timed_out"`
	Cancelled           int      `json:"cancelled"`
	Unknown             int      `json:"unknown"`
	Findings            int      `json:"findings"`
	WorkerDurationCount int      `json:"worker_duration_count"`
	WorkerP50Seconds    *float64 `json:"worker_p50_seconds"`
	WorkerP90Seconds    *float64 `json:"worker_p90_seconds"`
	WorkerP95Seconds    *float64 `json:"worker_p95_seconds"`
}

func changeSize(lines *int) string {
	if lines == nil {
		return "unknown"
	}
	if *lines <= 100 {
		return "0-100"
	}
	if *lines <= 500 {
		return "101-500"
	}
	if *lines <= 800 {
		return "501-800"
	}
	return "801+"
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:])[:16] }
func fraction(n, d int) *float64 {
	if d == 0 {
		return nil
	}
	v := float64(n) / float64(d)
	return &v
}

func percentile(values []float64, p float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	i := int(math.Ceil(float64(len(values))*p)) - 1
	if i < 0 {
		i = 0
	} else if i >= len(values) {
		i = len(values) - 1
	}
	v := values[i]
	return &v
}

func stateDir() string {
	if p := os.Getenv("BOSUN_STATE_DIR"); p != "" {
		return p
	}
	if p := os.Getenv("XDG_STATE_HOME"); p != "" {
		return filepath.Join(p, "bosun")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "state", "bosun")
}

type journalEvidence struct {
	Outcome                     string
	At                          time.Time
	Usage, Structured, Coverage string
	Raw                         []byte
	SkippedOversize             bool
}

// readJournal reads only a direct child of an explicitly trusted snapshot
// root. Review prose and unrelated event messages never leave this function.
func readJournal(root, snapshot, job string) journalEvidence {
	if root == "" || !filepath.IsAbs(root) || !filepath.IsAbs(snapshot) || filepath.Dir(filepath.Clean(snapshot)) != filepath.Clean(root) {
		return journalEvidence{}
	}
	path := filepath.Clean(snapshot) + ".events"
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return journalEvidence{}
	}
	if info.Size() > 4<<20 {
		return journalEvidence{SkippedOversize: true}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return journalEvidence{}
	}
	var lastSeq uint64
	result := journalEvidence{Raw: b}
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		var event struct {
			Version int       `json:"bosun_event"`
			Run     string    `json:"run"`
			Seq     uint64    `json:"seq"`
			Time    time.Time `json:"time"`
			Type    string    `json:"type"`
			Message string    `json:"message"`
		}
		if json.Unmarshal(line, &event) != nil || event.Version != 1 || event.Run != job || event.Seq <= lastSeq {
			continue
		}
		lastSeq = event.Seq
		switch event.Type {
		case "completed", "failed", "timed_out", "cancelled":
			result.Outcome, result.At = event.Type, event.Time
		case "usage":
			result.Usage = event.Message
		case "findings":
			result.Structured = event.Message
		case "coverage":
			result.Coverage = event.Message
		}
	}
	return result
}

func writeJSON(path string, data any) error {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func writeRow(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	n, err := w.Write(b)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// verifyOutput refuses a mixed generation: the manifest is published last,
// after every data file and its digest have been produced.
func verifyOutput(out string) error {
	info, err := os.Lstat(out)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("--out must be a private directory (mode 0700)")
	}
	b, err := os.ReadFile(filepath.Join(out, "source-manifest.json"))
	if err != nil {
		return err
	}
	var manifest struct {
		FileSHA256 map[string]string `json:"file_sha256"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		return err
	}
	for _, name := range []string{"bosun-review-runs.jsonl", "bosun-findings.jsonl", "bosun-metrics.json"} {
		want := manifest.FileSHA256[name]
		if len(want) != 64 {
			return fmt.Errorf("manifest lacks a digest for %s", name)
		}
		path := filepath.Join(out, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing or unsafe output file: %s", name)
		}
		got, err := fileSHA256(path)
		if err != nil || got != want {
			return fmt.Errorf("output digest mismatch: %s", name)
		}
	}
	return nil
}

func terminalOutcome(value string) bool {
	switch value {
	case "completed", "failed", "timed_out", "cancelled":
		return true
	}
	return false
}

type candidate struct {
	name, key string
	raw       []byte
	state     stored
	journal   journalEvidence
	outcome   string
	source    string
	finished  time.Time
}

func main() {
	var in, out, startText, endText, journalRoot string
	var verify bool
	flag.StringVar(&in, "state-dir", stateDir(), "local Bosun state directory")
	flag.StringVar(&out, "out", "", "restricted output directory")
	flag.StringVar(&journalRoot, "journal-root", "", "trusted absolute snapshot root for detached event journals (optional)")
	flag.StringVar(&startText, "start", "2026-11-07", "inclusive UTC date")
	flag.StringVar(&endText, "end", "2026-12-07", "exclusive UTC date")
	flag.BoolVar(&verify, "verify-out", false, "verify a published extraction against its source manifest")
	flag.Parse()
	if out == "" {
		fmt.Fprintln(os.Stderr, "--out is required")
		os.Exit(2)
	}
	if verify {
		if err := verifyOutput(out); err != nil {
			fmt.Fprintln(os.Stderr, "output verification failed")
			os.Exit(1)
		}
		fmt.Println("Output files match the source manifest")
		return
	}
	start, e1 := time.Parse("2006-01-02", startText)
	end, e2 := time.Parse("2006-01-02", endText)
	if e1 != nil || e2 != nil || !start.Before(end) {
		fmt.Fprintln(os.Stderr, "invalid UTC window")
		os.Exit(2)
	}
	if journalRoot != "" && (!filepath.IsAbs(journalRoot) || filepath.Clean(journalRoot) == string(filepath.Separator)) {
		fmt.Fprintln(os.Stderr, "--journal-root must be an absolute directory other than root")
		os.Exit(2)
	}
	if err := extract(in, out, journalRoot, start, end); err != nil {
		fmt.Fprintln(os.Stderr, "extraction failed; verify input and output permissions")
		os.Exit(1)
	}
}

// extract keeps the read-only reconciliation in-process so its branches can be
// exercised by tests and included in the Go coverage profile.
func extract(in, out, journalRoot string, start, end time.Time) error {
	if !filepath.IsAbs(out) || filepath.Clean(out) == string(filepath.Separator) || inGitWorktree(out) {
		return fmt.Errorf("--out must be an absolute private directory outside a Git worktree")
	}
	if err := os.MkdirAll(out, 0o700); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(out)
	if err != nil || inGitWorktree(resolved) {
		return fmt.Errorf("--out must be outside a Git worktree")
	}
	if info, err := os.Lstat(out); err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("--out must be a private directory (mode 0700)")
	}
	pendingDir, err := os.MkdirTemp(out, ".extract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(pendingDir)
	runs, err := os.OpenFile(filepath.Join(pendingDir, "bosun-review-runs.jsonl"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer runs.Close()
	findings, err := os.OpenFile(filepath.Join(pendingDir, "bosun-findings.jsonl"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer findings.Close()
	m := metrics{SchemaVersion: 1, Source: "local-state", WindowStart: start.Format(time.RFC3339), WindowEnd: end.Format(time.RFC3339), GeneratedAt: time.Now().UTC().Format(time.RFC3339), Segments: map[string]map[string]segment{}}
	inputDigest := sha256.New()
	var durations []float64
	segmentDurations := map[string][]float64{}
	var candidates []candidate
	err = filepath.WalkDir(in, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		m.SourceFiles++
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var s stored
		if json.Unmarshal(b, &s) != nil || s.Job == "" || s.Started.IsZero() {
			return nil
		}
		if s.Started.Before(start) || !s.Started.Before(end) {
			return nil
		}
		recovered := journalEvidence{}
		outcome, outcomeSource, finished := s.Outcome, "state", s.Finished
		if outcome == "" || s.Usage == "" || s.Structured == "" || s.Coverage == "" {
			recovered = readJournal(journalRoot, s.Snapshot, s.Job)
			if outcome == "" && recovered.Outcome != "" {
				outcome, outcomeSource, finished = recovered.Outcome, "journal", recovered.At
			}
			if s.Usage == "" {
				s.Usage = recovered.Usage
			}
			if s.Structured == "" {
				s.Structured = recovered.Structured
			}
			if s.Coverage == "" {
				s.Coverage = recovered.Coverage
			}
		}
		var u usage
		_ = json.Unmarshal([]byte(s.Usage), &u)
		key := s.Job
		if u.RunID != "" {
			key = u.RunID + "/" + u.PodUID
		}
		candidates = append(candidates, candidate{
			name: d.Name(), key: key, raw: b, state: s, journal: recovered,
			outcome: outcome, source: outcomeSource, finished: finished,
		})
		return nil
	})
	if err != nil {
		return err
	}
	preferred := map[string]int{}
	for i, c := range candidates {
		old, exists := preferred[c.key]
		if !exists || terminalOutcome(c.outcome) && !terminalOutcome(candidates[old].outcome) ||
			terminalOutcome(c.outcome) == terminalOutcome(candidates[old].outcome) && c.finished.After(candidates[old].finished) {
			preferred[c.key] = i
		}
	}
	for i, candidate := range candidates {
		_, _ = inputDigest.Write([]byte(candidate.name))
		_, _ = inputDigest.Write(candidate.raw)
		if preferred[candidate.key] != i {
			continue
		}
		s, key, outcome, outcomeSource, finished := candidate.state, candidate.key, candidate.outcome, candidate.source, candidate.finished
		if len(candidate.journal.Raw) > 0 {
			_, _ = inputDigest.Write([]byte(filepath.Base(s.Snapshot) + ".events"))
			_, _ = inputDigest.Write(candidate.journal.Raw)
		}
		if outcomeSource == "journal" {
			m.RecoveredFromJournal++
		}
		if candidate.journal.SkippedOversize {
			m.JournalsSkippedOversize++
		}
		var u usage
		_ = json.Unmarshal([]byte(s.Usage), &u)
		var c coverage
		_ = json.Unmarshal([]byte(s.Coverage), &c)
		var f structured
		_ = json.Unmarshal([]byte(s.Structured), &f)
		r := row{ID: digest(key), Surface: "local", StartedAt: s.Started.UTC().Format(time.RFC3339), Outcome: outcome, OutcomeSource: outcomeSource, Provider: s.Provider, WorkerSeconds: nil, UsageStatus: "missing", InputTokens: nil, OutputTokens: nil, FullDiffRequested: nil, ReviewableLines: nil, ChangedFiles: nil, UnexaminedFiles: nil}
		if s.Repo != "" {
			r.RepoHash = digest(s.Repo)
		}
		if !finished.IsZero() {
			r.FinishedAt = finished.UTC().Format(time.RFC3339)
		}
		if u.SchemaVersion == 1 {
			if u.ProviderStarted {
				m.ProviderStarted++
			}
			r.WorkerVersion, r.CredentialHint, r.Effort, r.EffortEscalation = u.WorkerVersion, u.CredentialMode, u.Effort, u.EffortEscalation
			r.FailureStage, r.CostStatus = u.FailureStage, u.CostStatus
			r.InputTokens, r.OutputTokens = u.Usage.InputTokens, u.Usage.OutputTokens
			switch u.Usage.Status {
			case "available":
				if r.InputTokens != nil && r.OutputTokens != nil && *r.InputTokens >= 0 && *r.OutputTokens >= 0 {
					r.UsageStatus = "available"
				} else {
					r.UsageStatus = "partial"
				}
			case "partial":
				r.UsageStatus = "partial"
			}
			if u.WorkerSeconds > 0 {
				v := u.WorkerSeconds
				r.WorkerSeconds = &v
				durations = append(durations, v)
			}
		}
		if c.SchemaVersion == 1 {
			m.CoverageAvailable++
			if c.Diff != nil {
				v := c.Diff.Reviewable.Additions + c.Diff.Reviewable.Deletions
				r.ReviewableLines = &v
			}
			if c.Reads != nil {
				m.ReadEvidenceAvailable++
				v := c.Reads.FullDiffViewed
				r.FullDiffRequested = &v
				n, x := c.Reads.ChangedFiles, c.Reads.ChangedFilesUnexamined
				r.ChangedFiles, r.UnexaminedFiles = &n, &x
				if v {
					m.FullDiffRequested++
				}
			}
		}
		if f.SchemaVersion == 1 && f.Findings != nil {
			r.StructuredReported = true
			r.Findings = len(f.Findings)
			if outcome == "completed" {
				m.StructuredReported++
				m.Findings += r.Findings
				for _, x := range f.Findings {
					if err := writeRow(findings, finding{RunID: r.ID, ID: x.ID, Severity: x.Severity, PathHash: digest(x.Path), TitleHash: digest(x.Title)}); err != nil {
						return err
					}
				}
			}
		}
		m.Included++
		switch outcome {
		case "completed":
			m.Completed++
		case "failed":
			m.Failed++
		case "timed_out":
			m.TimedOut++
		case "cancelled":
			m.Cancelled++
		default:
			m.UnknownOutcome++
		}
		switch r.UsageStatus {
		case "available":
			if u.ProviderStarted {
				m.UsageAvailable++
			} else {
				m.UsageAvailableNotStarted++
			}
		case "partial":
			m.UsagePartial++
		default:
			m.UsageMissing++
		}
		if r.ReviewableLines != nil && *r.ReviewableLines > 500 {
			m.LargeReviews++
			if r.FullDiffRequested == nil {
				m.LargeMissingReadEvidence++
			} else if !*r.FullDiffRequested {
				m.LargeWithoutFullDiff++
			}
		}
		for dimension, value := range map[string]string{"repository_hash": r.RepoHash, "worker_version": r.WorkerVersion, "provider": r.Provider, "effort": r.Effort, "change_size_lines": changeSize(r.ReviewableLines)} {
			if value == "" {
				value = "unknown"
			}
			if m.Segments[dimension] == nil {
				m.Segments[dimension] = map[string]segment{}
			}
			s := m.Segments[dimension][value]
			s.Runs++
			if outcome == "completed" {
				s.Findings += r.Findings
			}
			switch outcome {
			case "completed":
				s.Completed++
			case "failed":
				s.Failed++
			case "timed_out":
				s.TimedOut++
			case "cancelled":
				s.Cancelled++
			default:
				s.Unknown++
			}
			key := dimension + "\x00" + value
			if r.WorkerSeconds != nil {
				segmentDurations[key] = append(segmentDurations[key], *r.WorkerSeconds)
			}
			m.Segments[dimension][value] = s
		}
		if err := writeRow(runs, r); err != nil {
			return err
		}
	}
	m.WorkerP50Seconds, m.WorkerP90Seconds, m.WorkerP95Seconds = percentile(append([]float64(nil), durations...), .5), percentile(append([]float64(nil), durations...), .9), percentile(durations, .95)
	for dimension, values := range m.Segments {
		for value, s := range values {
			d := segmentDurations[dimension+"\x00"+value]
			s.WorkerDurationCount = len(d)
			s.WorkerP50Seconds = percentile(append([]float64(nil), d...), .5)
			s.WorkerP90Seconds = percentile(append([]float64(nil), d...), .9)
			s.WorkerP95Seconds = percentile(d, .95)
			values[value] = s
		}
	}
	m.ConfirmedCompletionRate = fraction(m.Completed, m.Included)
	m.FindingsPerCompleted = fraction(m.Findings, m.Completed)
	m.TerminalSuccessRate = fraction(m.Completed, m.Completed+m.Failed+m.TimedOut)
	m.OutcomeKnownRate = fraction(m.Completed+m.Failed+m.TimedOut+m.Cancelled, m.Included)
	m.StructuredRate = fraction(m.StructuredReported, m.Completed)
	m.TokenAvailabilityRate = fraction(m.UsageAvailable, m.ProviderStarted)
	m.FullDiffRate = fraction(m.FullDiffRequested, m.ReadEvidenceAvailable)
	m.Notes = []string{"Local state only; hosted publication, queue, and eligible-head coverage unavailable from this source.", "Outcome is unknown for old or incomplete local records; terminal success is conditional on known terminal outcomes.", "Credential mode is a hint, not an observed billing mode.", "Full-diff evidence is a request/command observation, not proof of comprehension."}
	if err := writeJSON(filepath.Join(pendingDir, "bosun-metrics.json"), m); err != nil {
		return err
	}
	if err := runs.Close(); err != nil {
		return err
	}
	if err := findings.Close(); err != nil {
		return err
	}
	fileHashes := map[string]string{}
	for _, name := range []string{"bosun-review-runs.jsonl", "bosun-findings.jsonl", "bosun-metrics.json"} {
		hash, err := fileSHA256(filepath.Join(pendingDir, name))
		if err != nil {
			return err
		}
		fileHashes[name] = hash
	}
	manifest := map[string]any{"schema_version": 1, "source": "local-state", "window_start": m.WindowStart, "window_end": m.WindowEnd, "source_files_scanned": m.SourceFiles, "included_runs": m.Included, "recovered_journals": m.RecoveredFromJournal, "journals_skipped_oversize": m.JournalsSkippedOversize, "source_fingerprint_sha256": hex.EncodeToString(inputDigest.Sum(nil)), "file_sha256": fileHashes, "note": "Fingerprint covers in-window JSON filenames and bytes plus recovered journal bytes in lexical scan order; no raw source path or content is exported."}
	if err := writeJSON(filepath.Join(pendingDir, "source-manifest.json"), manifest); err != nil {
		return err
	}
	for _, name := range []string{"bosun-review-runs.jsonl", "bosun-findings.jsonl", "bosun-metrics.json", "source-manifest.json"} {
		if err := os.Rename(filepath.Join(pendingDir, name), filepath.Join(out, name)); err != nil {
			return err
		}
	}
	fmt.Printf("Included %d local runs; metrics written to restricted output.\n", m.Included)
	return nil
}

func inGitWorktree(path string) bool {
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		marker := filepath.Join(dir, ".git")
		if info, err := os.Lstat(marker); err == nil {
			if info.IsDir() {
				if _, err := os.Stat(filepath.Join(marker, "HEAD")); err == nil {
					return true
				}
			} else if info.Mode().IsRegular() {
				if data, err := os.ReadFile(marker); err == nil && strings.HasPrefix(string(data), "gitdir:") {
					return true
				}
			}
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}
