// Package evidence defines a minimal, versioned record of a review attempt.
// It deliberately has no fields for source code, credentials or transcripts.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

const SchemaVersion = 1
const Unknown = "unknown"

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
var modelIdentity = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/\[\]-]{0,127}$`)
var revision = regexp.MustCompile(`^[0-9a-f]{40}$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var secretPrefix = regexp.MustCompile(`(?i)^(ghp_|gho_|ghu_|ghs_|ghr_|github_pat_|sk-|akia)`)

// FindingRef names a finding without preserving its prose or source path.
type FindingRef struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
}

// Manifest is the durable, tenant-scoped evidence contract. Unknown values
// are explicit; a missing value must never be guessed from a moved branch.
type Manifest struct {
	SchemaVersion  int    `json:"schema_version"`
	ReviewID       string `json:"review_id"`
	AttemptID      string `json:"attempt_id"`
	BaseRevision   string `json:"base_revision"`
	HeadRevision   string `json:"head_revision"`
	PromptVersion  string `json:"prompt_version"`
	ConfigDigest   string `json:"config_digest"`
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	Effort         string `json:"effort"`
	Outcome        string `json:"outcome"`
	FailureStage   string `json:"failure_stage,omitempty"`
	FindingsStatus string `json:"findings_status"`
	CoverageDigest string `json:"coverage_digest"`
	// ExaminationStatus is a telemetry lower bound, not a comprehension claim.
	ExaminationStatus string       `json:"examination_status,omitempty"`
	UsageDigest       string       `json:"usage_digest"`
	Findings          []FindingRef `json:"findings"`
	RecordedAt        time.Time    `json:"recorded_at"`
	ExpiresAt         time.Time    `json:"expires_at"`
	DigestSHA256      string       `json:"digest_sha256"`
}

func safeIdentifier(value string) bool {
	return identifier.MatchString(value) && !secretPrefix.MatchString(value)
}
func safeRevision(value string) bool { return value == Unknown || revision.MatchString(value) }

func (m Manifest) Validate() error {
	if m.SchemaVersion != SchemaVersion || !safeIdentifier(m.ReviewID) || !safeIdentifier(m.AttemptID) {
		return errors.New("invalid evidence schema or identifiers")
	}
	if !safeRevision(m.BaseRevision) || !safeRevision(m.HeadRevision) {
		return errors.New("invalid revision reference")
	}
	if !(m.CoverageDigest == Unknown || digestPattern.MatchString(m.CoverageDigest)) ||
		!(m.UsageDigest == Unknown || digestPattern.MatchString(m.UsageDigest)) {
		return errors.New("invalid evidence digest")
	}
	switch m.ExaminationStatus {
	case "", Unknown, "partial", "file-commands-observed":
	default:
		return errors.New("invalid examination status")
	}
	for _, value := range []string{m.PromptVersion, m.Provider, m.Effort} {
		if !safeIdentifier(value) {
			return errors.New("missing or unsafe evidence identity")
		}
	}
	if !(m.ConfigDigest == Unknown || digestPattern.MatchString(m.ConfigDigest)) ||
		!modelIdentity.MatchString(m.Model) || secretPrefix.MatchString(m.Model) {
		return errors.New("missing or unsafe model/config identity")
	}
	switch m.Outcome {
	case Unknown, "completed", "failed", "timed_out", "cancelled":
	default:
		return errors.New("invalid terminal outcome")
	}
	if m.FailureStage != "" && !safeIdentifier(m.FailureStage) {
		return errors.New("invalid failure stage")
	}
	if m.FindingsStatus != Unknown && m.FindingsStatus != "reported" {
		return errors.New("invalid findings status")
	}
	if m.RecordedAt.IsZero() || !m.ExpiresAt.After(m.RecordedAt) {
		return errors.New("invalid evidence retention dates")
	}
	seen := make(map[string]bool)
	for _, finding := range m.Findings {
		if !safeIdentifier(finding.ID) || !safeIdentifier(finding.Severity) || seen[finding.ID] {
			return errors.New("invalid or duplicate finding reference")
		}
		seen[finding.ID] = true
	}
	return nil
}

func (m Manifest) digest() (string, error) {
	m.DigestSHA256 = ""
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func (m *Manifest) Seal() error {
	if err := m.Validate(); err != nil {
		return err
	}
	digest, err := m.digest()
	if err != nil {
		return err
	}
	m.DigestSHA256 = digest
	return nil
}

func (m Manifest) Verify() error {
	if err := m.Validate(); err != nil {
		return err
	}
	digest, err := m.digest()
	if err != nil {
		return err
	}
	if m.DigestSHA256 != digest {
		return fmt.Errorf("evidence integrity check failed")
	}
	return nil
}
