package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"golang.org/x/sys/unix"
)

// Retention is a policy value, not authorization to enable sensitive storage.
// This store writes only Manifest records. Patch and transcript durations are
// included so callers can resolve policy before a separately approved rollout.
type Retention struct {
	Metadata   time.Duration
	Patch      time.Duration
	Transcript time.Duration
}

func DefaultRetention() Retention {
	return Retention{Metadata: 365 * 24 * time.Hour, Patch: 90 * 24 * time.Hour, Transcript: 7 * 24 * time.Hour}
}

// ResolveRetention applies installation settings over organization settings.
// Zero means inherit. Transcript storage remains disabled unless separately
// opted in; the duration alone does not enable it.
func ResolveRetention(organization, installation Retention) (Retention, error) {
	policy := DefaultRetention()
	for _, override := range []Retention{organization, installation} {
		if override.Metadata != 0 {
			policy.Metadata = override.Metadata
		}
		if override.Patch != 0 {
			policy.Patch = override.Patch
		}
		if override.Transcript != 0 {
			policy.Transcript = override.Transcript
		}
	}
	if policy.Metadata < time.Hour || policy.Patch < time.Hour || policy.Transcript < time.Hour {
		return Retention{}, errors.New("retention durations must be at least one hour")
	}
	return policy, nil
}

type Store struct{ root string }

// ManifestStore is the backend contract for versioned, tenant-scoped review
// evidence. The local atomic store is the standalone default. An optional
// remote implementation can satisfy this interface without adding an AWS
// dependency to local installations.
type ManifestStore interface {
	Read(reviewID, attemptID string) (Manifest, error)
	Write(Manifest) error
	PruneExpired(now time.Time) (int, error)
}

var _ ManifestStore = (*Store)(nil)

func OpenStore(root string) (*Store, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) == string(filepath.Separator) {
		return nil, errors.New("evidence store requires a private absolute directory")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("evidence store must be a private directory (0700)")
	}
	return &Store{root: root}, nil
}

func (s *Store) path(reviewID, attemptID string) (string, error) {
	if !safeIdentifier(reviewID) || !safeIdentifier(attemptID) {
		return "", errors.New("invalid evidence identifier")
	}
	return filepath.Join(s.root, reviewID+"--"+attemptID+".json"), nil
}

func (s *Store) Read(reviewID, attemptID string) (Manifest, error) {
	var m Manifest
	path, err := s.path(reviewID, attemptID)
	if err != nil {
		return m, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return m, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 1<<20 {
		return m, errors.New("unsafe evidence file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return m, err
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return m, errors.New("trailing evidence data")
	}
	if m.ReviewID != reviewID || m.AttemptID != attemptID {
		return m, errors.New("evidence path identity mismatch")
	}
	return m, m.Verify()
}

// Write is atomic and idempotent. A pending unknown outcome may transition to
// a terminal outcome, but a terminal result is immutable and contradictions
// are rejected. The caller must provide an approved durable storage root.
func (s *Store) Write(m Manifest) error {
	if err := m.Seal(); err != nil {
		return err
	}
	path, err := s.path(m.ReviewID, m.AttemptID)
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	prior, err := s.Read(m.ReviewID, m.AttemptID)
	if err == nil {
		if prior.DigestSHA256 == m.DigestSHA256 {
			return nil
		}
		if !compatibleEnrichment(prior, m) {
			return errors.New("conflicting evidence for review attempt")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot reconcile existing evidence: %w", err)
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.root, ".evidence-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(s.root)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func compatibleEnrichment(prior, next Manifest) bool {
	if prior.Outcome != Unknown || prior.BaseRevision != next.BaseRevision || prior.HeadRevision != next.HeadRevision ||
		prior.Provider != next.Provider || prior.Effort != next.Effort || prior.PromptVersion != next.PromptVersion ||
		prior.ConfigDigest != next.ConfigDigest || !prior.RecordedAt.Equal(next.RecordedAt) || !prior.ExpiresAt.Equal(next.ExpiresAt) {
		return false
	}
	if !sameOrEnriched(prior.Model, next.Model) || !sameOrEnriched(prior.CoverageDigest, next.CoverageDigest) ||
		!sameOrEnriched(prior.UsageDigest, next.UsageDigest) || !sameOrEnriched(prior.FindingsStatus, next.FindingsStatus) ||
		!sameOrEnrichedExamination(prior.ExaminationStatus, next.ExaminationStatus) {
		return false
	}
	if prior.FailureStage != "" && prior.FailureStage != next.FailureStage {
		return false
	}
	if prior.FindingsStatus == "reported" && !reflect.DeepEqual(prior.Findings, next.Findings) {
		return false
	}
	return true
}

func sameOrEnrichedExamination(before, after string) bool {
	return before == after || before == "" && after != "" || before == Unknown && after != ""
}

func sameOrEnriched(before, after string) bool {
	return before == after || before == Unknown && after != ""
}

// PruneExpired deletes only valid manifests in this private store. Corrupt
// records require explicit investigation rather than silent destruction.
func (s *Store) PruneExpired(now time.Time) (int, error) {
	lock, err := os.OpenFile(filepath.Join(s.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return 0, err
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.Name() == ".lock" || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if !entry.Type().IsRegular() {
			return removed, errors.New("cannot prune unsafe evidence entry")
		}
		info, err := entry.Info()
		if err != nil || info.Size() > 1<<20 || info.Mode().Perm()&0o077 != 0 {
			return removed, errors.New("cannot prune unsafe evidence file")
		}
		path := filepath.Join(s.root, entry.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return removed, err
		}
		var identity struct {
			ReviewID  string `json:"review_id"`
			AttemptID string `json:"attempt_id"`
		}
		if json.Unmarshal(b, &identity) != nil {
			return removed, errors.New("cannot prune malformed evidence")
		}
		expected, err := s.path(identity.ReviewID, identity.AttemptID)
		if err != nil || expected != path {
			return removed, errors.New("cannot prune mismatched evidence path")
		}
		m, err := s.Read(identity.ReviewID, identity.AttemptID)
		if err != nil {
			return removed, errors.New("cannot prune corrupt evidence")
		}
		if m.ExpiresAt.After(now) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return removed, err
		}
		removed++
	}
	if removed > 0 {
		dir, err := os.Open(s.root)
		if err != nil {
			return removed, err
		}
		defer dir.Close()
		if err := dir.Sync(); err != nil {
			return removed, err
		}
	}
	return removed, nil
}
