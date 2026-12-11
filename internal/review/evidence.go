package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/everydaydevopsio/bosun/internal/evidence"
)

func workerEvidenceDigest(value string) string {
	if value == "" {
		return evidence.Unknown
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func workerRevision(value string) string {
	if len(value) != 40 {
		return evidence.Unknown
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return evidence.Unknown
		}
	}
	return value
}

func workerEvidenceReviewID(summary UsageSummary) string {
	key := sha256.Sum256([]byte(summary.Repo + "\x00" + summary.BaseSHA + "\x00" + summary.HeadSHA))
	return hex.EncodeToString(key[:16])
}

// writeWorkerEvidence is an opt-in sink shared by local and hosted workers.
// Durability depends on the operator mounting approved private storage at root;
// the default installation does not set BOSUN_EVIDENCE_DIR.
func writeWorkerEvidence(root string, summary UsageSummary, structured, coverage string) error {
	s, err := evidence.OpenStore(root)
	if err != nil {
		return err
	}
	started := summary.StartedAt.UTC()
	if started.IsZero() {
		started = time.Now().UTC()
	}
	m := evidence.Manifest{SchemaVersion: evidence.SchemaVersion,
		ReviewID: workerEvidenceReviewID(summary), AttemptID: summary.RunID,
		BaseRevision: workerRevision(summary.BaseSHA), HeadRevision: workerRevision(summary.HeadSHA),
		PromptVersion: evidence.Unknown, ConfigDigest: evidence.Unknown,
		Provider: summary.Provider, Model: evidence.Unknown, Effort: summary.Effort,
		Outcome: summary.Outcome, FailureStage: string(summary.FailureStage), FindingsStatus: evidence.Unknown,
		CoverageDigest: workerEvidenceDigest(coverage), ExaminationStatus: evidence.Unknown, UsageDigest: evidence.Unknown,
		RecordedAt: started, ExpiresAt: started.Add(evidence.DefaultRetention().Metadata)}
	if m.Provider == "" {
		m.Provider = evidence.Unknown
	}
	if m.Effort == "" {
		m.Effort = evidence.Unknown
	}
	if summary.Usage.Model != nil {
		m.Model = *summary.Usage.Model
	} else if len(summary.Usage.ModelUsage) == 1 && summary.Usage.ModelUsage[0].Model != nil {
		m.Model = *summary.Usage.ModelUsage[0].Model
	}
	if summary.RunID == "" {
		m.AttemptID = evidence.Unknown
	}
	if summary.Outcome == "" {
		m.Outcome = evidence.Unknown
	}
	if usageJSON, err := json.Marshal(summary); err == nil {
		m.UsageDigest = workerEvidenceDigest(string(usageJSON))
	}
	var measured Coverage
	if json.Unmarshal([]byte(coverage), &measured) == nil && measured.SchemaVersion == CoverageSchemaVersion {
		m.ExaminationStatus = ExaminationStatus(measured)
	}
	var result Result
	if json.Unmarshal([]byte(structured), &result) == nil && result.SchemaVersion == 1 {
		m.FindingsStatus = "reported"
		for _, finding := range result.Findings {
			m.Findings = append(m.Findings, evidence.FindingRef{ID: finding.ID, Severity: finding.Severity})
		}
	}
	return s.Write(m)
}
