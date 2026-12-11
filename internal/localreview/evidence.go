package localreview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/everydaydevopsio/bosun/internal/evidence"
	"github.com/everydaydevopsio/bosun/internal/review"
)

func terminalRecordOutcome(value string) bool {
	switch value {
	case "completed", "failed", "timed_out", "cancelled":
		return true
	}
	return false
}

func evidenceDigest(value string) string {
	if value == "" {
		return evidence.Unknown
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func revisionOrUnknown(value string) string {
	if len(value) != 40 {
		return evidence.Unknown
	}
	for _, c := range value {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return evidence.Unknown
		}
	}
	return value
}

// The environment switch is intentionally off by default. No installation
// writes long-lived evidence until its storage/privacy policy is approved and
// a private durable volume is mounted at the configured path.
func persistOptionalEvidence(r *record) error {
	root := os.Getenv("BOSUN_EVIDENCE_DIR")
	if root == "" {
		return nil
	}
	s, err := evidence.OpenStore(root)
	if err != nil {
		return err
	}
	started := r.Started.UTC()
	if started.IsZero() {
		started = time.Now().UTC()
	}
	key := sha256.Sum256([]byte(r.Repo + "\x00" + r.BaseSHA + "\x00" + r.ReviewedSHA))
	policy := evidence.DefaultRetention()
	m := evidence.Manifest{SchemaVersion: evidence.SchemaVersion,
		ReviewID: hex.EncodeToString(key[:16]), AttemptID: r.Job,
		BaseRevision: revisionOrUnknown(r.BaseSHA), HeadRevision: revisionOrUnknown(r.ReviewedSHA),
		PromptVersion: evidence.Unknown, ConfigDigest: evidence.Unknown,
		Provider: r.Provider, Model: evidence.Unknown, Effort: evidence.Unknown,
		Outcome: r.Outcome, FindingsStatus: evidence.Unknown,
		CoverageDigest: evidenceDigest(r.Coverage), ExaminationStatus: evidence.Unknown, UsageDigest: evidenceDigest(r.Usage),
		RecordedAt: started, ExpiresAt: started.Add(policy.Metadata)}
	if !terminalRecordOutcome(m.Outcome) {
		m.Outcome = evidence.Unknown
	}
	var usage review.UsageSummary
	if json.Unmarshal([]byte(r.Usage), &usage) == nil {
		m.FailureStage = string(usage.FailureStage)
		if usage.Usage.Model != nil {
			m.Model = *usage.Usage.Model
		} else if len(usage.Usage.ModelUsage) == 1 && usage.Usage.ModelUsage[0].Model != nil {
			m.Model = *usage.Usage.ModelUsage[0].Model
		}
		if usage.Effort != "" {
			m.Effort = usage.Effort
		}
	}
	if m.Provider == "" {
		m.Provider = evidence.Unknown
	}
	var measured review.Coverage
	if json.Unmarshal([]byte(r.Coverage), &measured) == nil && measured.SchemaVersion == review.CoverageSchemaVersion {
		m.ExaminationStatus = review.ExaminationStatus(measured)
	}
	var structured review.Result
	if json.Unmarshal([]byte(r.Structured), &structured) == nil && structured.SchemaVersion == 1 {
		m.FindingsStatus = "reported"
		for _, finding := range structured.Findings {
			m.Findings = append(m.Findings, evidence.FindingRef{ID: finding.ID, Severity: finding.Severity})
		}
	}
	return s.Write(m)
}
