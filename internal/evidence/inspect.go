package evidence

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sort"
	"time"
)

// Assessment is deliberately conservative. A valid minimal manifest proves
// integrity and revision identity, but cannot by itself replay a review.
type Assessment struct {
	SchemaVersion int      `json:"schema_version"`
	ReviewID      string   `json:"review_id"`
	AttemptID     string   `json:"attempt_id"`
	Integrity     string   `json:"integrity"`
	BaseObject    string   `json:"base_object"`
	HeadObject    string   `json:"head_object"`
	ReplayStatus  string   `json:"replay_status"`
	Missing       []string `json:"missing"`
}

// Inspect verifies one manifest and, when repo is supplied, checks exact Git
// commit objects locally. Lazy fetching is disabled: a historical audit must
// not silently reach out to a remote or mutate its evidence checkout.
func Inspect(m Manifest, repo string) (Assessment, error) {
	if err := m.Verify(); err != nil {
		return Assessment{}, err
	}
	a := Assessment{SchemaVersion: 1, ReviewID: m.ReviewID, AttemptID: m.AttemptID,
		Integrity: "verified", BaseObject: "not_checked", HeadObject: "not_checked", ReplayStatus: "incomplete"}
	if m.BaseRevision == Unknown {
		a.Missing = append(a.Missing, "base_revision_unknown")
	}
	if m.HeadRevision == Unknown {
		a.Missing = append(a.Missing, "head_revision_unknown")
	}
	if repo == "" {
		a.Missing = append(a.Missing, "revision_checkout_not_supplied")
	} else {
		if err := gitCheck(repo, "rev-parse", "--git-dir"); err != nil {
			return Assessment{}, errors.New("revision checkout is not a Git repository")
		}
		if m.BaseRevision != Unknown {
			a.BaseObject = objectStatus(repo, m.BaseRevision)
			if a.BaseObject != "available" {
				a.Missing = append(a.Missing, "base_commit_unavailable")
			}
		}
		if m.HeadRevision != Unknown {
			a.HeadObject = objectStatus(repo, m.HeadRevision)
			if a.HeadObject != "available" {
				a.Missing = append(a.Missing, "head_commit_unavailable")
			}
		}
	}
	if m.PromptVersion == Unknown {
		a.Missing = append(a.Missing, "prompt_version_unknown")
	}
	if m.ConfigDigest == Unknown {
		a.Missing = append(a.Missing, "config_digest_unknown")
	}
	if m.Model == Unknown {
		a.Missing = append(a.Missing, "model_unknown")
	}
	if m.CoverageDigest == Unknown {
		a.Missing = append(a.Missing, "coverage_digest_unknown")
	}
	if m.UsageDigest == Unknown {
		a.Missing = append(a.Missing, "usage_digest_unknown")
	}
	// The v1 store retains references and digests, not the material needed to
	// reconstruct prompts, configuration, dirty changes or provider output.
	a.Missing = append(a.Missing, "review_input_material_not_retained")
	sort.Strings(a.Missing)
	return a, nil
}

func objectStatus(repo, revision string) string {
	if err := gitCheck(repo, "cat-file", "-e", revision+"^{commit}"); err != nil {
		return "unavailable"
	}
	return "available"
}

func gitCheck(repo string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0")
	return cmd.Run()
}
