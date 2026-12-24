package evidence

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestInspectReportsUnreachableRevisionAndMissingReplayMaterial(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "a.txt")
	runGit(t, repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "first")
	base := runGit(t, repo, "rev-parse", "HEAD")
	m := example(time.Now().UTC())
	m.BaseRevision = base
	m.HeadRevision = strings.Repeat("b", 40)
	if err := m.Seal(); err != nil {
		t.Fatal(err)
	}
	a, err := Inspect(m, repo)
	if err != nil || a.Integrity != "verified" || a.BaseObject != "available" || a.HeadObject != "unavailable" || a.ReplayStatus != "incomplete" {
		t.Fatalf("assessment = %+v, %v", a, err)
	}
	if !strings.Contains(strings.Join(a.Missing, ","), "head_commit_unavailable") ||
		!strings.Contains(strings.Join(a.Missing, ","), "review_input_material_not_retained") {
		t.Fatalf("missing components = %v", a.Missing)
	}
	m.HeadRevision = Unknown
	if err := m.Seal(); err != nil {
		t.Fatal(err)
	}
	a, err = Inspect(m, "")
	if err != nil || a.HeadObject != "not_checked" || !strings.Contains(strings.Join(a.Missing, ","), "head_revision_unknown") {
		t.Fatalf("unknown revision assessment = %+v, %v", a, err)
	}
	m.DigestSHA256 = strings.Repeat("0", 64)
	if _, err := Inspect(m, repo); err == nil {
		t.Fatal("tampered manifest accepted")
	}
}
