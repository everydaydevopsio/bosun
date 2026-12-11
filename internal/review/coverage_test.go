package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/everydaydevopsio/bosun/internal/config"
	"github.com/everydaydevopsio/bosun/internal/progress"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeTree(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, body)
}

// coverageRepo builds a base commit and a branch commit that edits source,
// rewrites a lockfile, adds a generated file, and deletes a file.
func coverageRepo(t *testing.T) (dir, base string) {
	t.Helper()
	dir = t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	writeTree(t, filepath.Join(dir, "src", "app.ts"), "one\ntwo\n")
	writeTree(t, filepath.Join(dir, "src", "old.ts"), "gone\n")
	writeTree(t, filepath.Join(dir, "package-lock.json"), "{}\n")
	writeTree(t, filepath.Join(dir, ".gitattributes"), "gen/** linguist-generated\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	base = gitRun(t, dir, "rev-parse", "HEAD")
	gitRun(t, dir, "checkout", "-q", "-b", "feature")
	writeTree(t, filepath.Join(dir, "src", "app.ts"), "one\nTWO\nthree\n")
	writeTree(t, filepath.Join(dir, "src", "util.ts"), "u\n")
	writeTree(t, filepath.Join(dir, "package-lock.json"), strings.Repeat("{\"x\":1}\n", 500))
	writeTree(t, filepath.Join(dir, "gen", "api.ts"), "a\nb\n")
	if err := os.Remove(filepath.Join(dir, "src", "old.ts")); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "feature")
	return dir, base
}

// #93 AC1: diff size separates lockfile and generated content from what a
// reviewer has to read.
func TestDiffStatsSeparatesGeneratedContent(t *testing.T) {
	dir, base := coverageRepo(t)
	stats, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	if stats.MergeBase != base || stats.WorkingTree {
		t.Fatalf("stats = %+v", stats)
	}
	// app.ts (+2 -1), util.ts (+1), old.ts (-1)
	if got := stats.Reviewable; got.Files != 3 || got.Additions != 3 || got.Deletions != 2 {
		t.Fatalf("reviewable = %+v", got)
	}
	if got := stats.Generated; got.Files != 2 || got.Additions != 502 || got.Deletions != 1 {
		t.Fatalf("generated = %+v", got)
	}
	if strings.Join(stats.GeneratedPaths, ",") != "gen/api.ts,package-lock.json" {
		t.Fatalf("generated paths = %v", stats.GeneratedPaths)
	}
}

func TestDiffStatsIncludesWorkingTreeChanges(t *testing.T) {
	dir, base := coverageRepo(t)
	writeTree(t, filepath.Join(dir, "src", "app.ts"), "one\nTWO\nthree\nfour\n")
	writeTree(t, filepath.Join(dir, "src", "new.ts"), "n1\nn2\n")
	stats, err := diffStats(context.Background(), dir, base, true)
	if err != nil {
		t.Fatal(err)
	}
	// app.ts (+3 -1), util.ts (+1), old.ts (-1), new.ts untracked (+2)
	if got := stats.Reviewable; !stats.WorkingTree || got.Files != 4 || got.Additions != 6 || got.Deletions != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestDiffStatsResolvesTheDefaultBranchWhenNoBaseIsGiven(t *testing.T) {
	dir, base := coverageRepo(t)
	if _, err := diffStats(context.Background(), dir, "", false); err == nil {
		t.Fatal("no base and no origin/HEAD should fail, not guess")
	}
	gitRun(t, dir, "update-ref", "refs/remotes/origin/main", base)
	gitRun(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	stats, err := diffStats(context.Background(), dir, "", false)
	if err != nil || stats.MergeBase != base {
		t.Fatalf("stats = %+v, err = %v", stats, err)
	}
}

func TestCoverageJoinsReadsWithTheDiff(t *testing.T) {
	dir, base := coverageRepo(t)
	stats, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	reads := &readRecord{
		Source: "codex", Method: "command_parsing", Commands: 4,
		Opened: []string{"src/app.ts", "README.md", "docs/a.md"}, Diffed: []pathDiff{{Range: "x", Paths: []string{"package-lock.json"}}},
	}
	c := buildCoverage(stats, nil, reads)
	r := c.Reads
	if r == nil || c.Diff == nil {
		t.Fatalf("coverage = %+v", c)
	}
	// util.ts is unexamined; old.ts is deleted (its whole content is the diff);
	// the lockfile is generated and never counts against coverage.
	if r.ChangedFilesOpened != 1 || r.ChangedFilesDiffed != 0 || r.ChangedFilesUnexamined != 1 ||
		strings.Join(r.UnexaminedPaths, ",") != "src/util.ts" || r.ContextFilesOpened != 2 {
		t.Fatalf("reads = %+v", r)
	}
	if !strings.Contains(c.Footer(), "1 of 2 changed files opened") {
		t.Fatalf("footer = %q", c.Footer())
	}
}

func TestExaminationEvidenceAcrossCommandsAndTruncation(t *testing.T) {
	stats := &DiffStats{changed: []changedFile{{path: "deploy/app.yaml"}, {path: "infra/main.tf"}, {path: "cmd/main.go"}}}
	reads := &readRecord{
		Source: "claude", Method: "tool_calls", Commands: 3,
		FullDiff: true, Opened: []string{"deploy/app.yaml"},
		Diffed: []pathDiff{{Range: "base...HEAD", Paths: []string{"infra"}, verified: true}},
	}
	c := buildCoverage(stats, nil, reads)
	if !c.Reads.WholeDiffRequested || !c.Reads.FullDiffViewed || c.Reads.OutputDelivery != "unknown" ||
		c.Reads.ChangedFilesOpened != 1 || c.Reads.ChangedFilesDiffed != 1 ||
		strings.Join(c.Reads.UnexaminedPaths, ",") != "cmd/main.go" || ExaminationStatus(c) != "partial" {
		t.Fatalf("incomplete examination = %+v", c.Reads)
	}
	reads.Opened = append(reads.Opened, "cmd/main.go")
	c = buildCoverage(stats, nil, reads)
	if ExaminationStatus(c) != "file-commands-observed" {
		t.Fatalf("multi-command examination = %+v", c.Reads)
	}
	reads.OutputTruncated = true
	c = buildCoverage(stats, nil, reads)
	if c.Reads.OutputDelivery != "truncated" || ExaminationStatus(c) != "partial" {
		t.Fatalf("truncated output = %+v", c.Reads)
	}
	if ExaminationStatus(buildCoverage(stats, nil, nil)) != "unknown" {
		t.Fatal("missing read evidence must remain unknown")
	}
}

func TestCoverageSaysWhatIsMissingInsteadOfGuessing(t *testing.T) {
	c := buildCoverage(nil, os.ErrNotExist, nil)
	if c.Diff != nil || c.Reads != nil || c.DiffNote == "" || c.ReadsNote == "" {
		t.Fatalf("coverage = %+v", c)
	}
	if c.SchemaVersion != CoverageSchemaVersion {
		t.Fatalf("schema = %d", c.SchemaVersion)
	}
}

const sampleReads = `BOSUN_READS_V1 {"source":"codex","method":"command_parsing","commands":3,"full_diff":true,"opened":["a.go","../etc/passwd","/abs","ok/b.go"],"diffed":[{"range":"x","paths":["../no","c.go"]}],"truncated":false}`

// The reads line is a control line like the usage line: recorded, never
// published, and never accepted from the wrong provider.
func TestRecorderStripsAndRecordsTheReadsLine(t *testing.T) {
	r := newUsageRecorder("codex-bosun")
	out := r.filterFinal(sampleUsage + "\n" + sampleReads + "\nReview text\n")
	if out != "Review text\n" {
		t.Fatalf("published %q", out)
	}
	if r.reads == nil || !r.reads.FullDiff || strings.Join(r.reads.Opened, ",") != "a.go,ok/b.go" {
		t.Fatalf("reads = %+v", r.reads)
	}

	other := newUsageRecorder("claude-bosun")
	other.filterFinal(sampleReads + "\n")
	if other.reads != nil {
		t.Fatal("accepted a reads record from another provider")
	}
}

func TestSplitReadsLineIsReassembled(t *testing.T) {
	r := newUsageRecorder("codex-bosun")
	half := len(sampleReads) / 2
	out := r.filter(sampleReads[:half]) + r.filter(sampleReads[half:]+"\nok\n")
	if out != "ok\n" || r.reads == nil {
		t.Fatalf("out = %q, reads = %+v", out, r.reads)
	}
}

// #93 AC3: coverage is reported even when the reviewer ignored the findings
// contract, because it is measured, not reported by the model.
func TestWorkerEmitsCoverageWithoutAFindingsBlock(t *testing.T) {
	dir, base := coverageRepo(t)
	prompt := filepath.Join(t.TempDir(), "prompt.md")
	writeTestFile(t, prompt, "review this")
	t.Setenv("BOSUN_EVENTS", "1")
	t.Setenv("BOSUN_RUN_ID", "run")
	t.Setenv("BOSUN_LOCAL_PATH", dir)
	t.Setenv("BOSUN_BASE_SHA", base)
	t.Setenv("BOSUN_COMMITTED_ONLY", "1")
	t.Setenv("BOSUN_REPO", "everydaydevopsio/bosun")
	t.Setenv("BOSUN_REF", "refs/heads/feature")
	var events, out bytes.Buffer
	w := Worker{PromptPath: prompt, Events: &events, Output: &out, Agent: func(context.Context, string, string, string, time.Duration) (string, error) {
		reads := strings.Replace(sampleReads, `"full_diff":true,`, `"full_diff":true,"diff_ranges":["`+base+`...HEAD"],`, 1)
		return reads + "\nProse review with no findings line.\n", nil
	}}
	if err := w.Run(context.Background(), config.Config{ReviewProvider: "codex-bosun", ReviewTimeoutSeconds: 60}); err != nil {
		t.Fatalf("run: %v", err)
	}
	var coverage string
	decoder := json.NewDecoder(&events)
	for decoder.More() {
		var e progress.Event
		if err := decoder.Decode(&e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "coverage" {
			coverage = e.Message
		}
		if strings.Contains(e.Message, "BOSUN_READS_V1") {
			t.Fatalf("control line leaked into %s event", e.Type)
		}
	}
	var c Coverage
	if err := json.Unmarshal([]byte(coverage), &c); err != nil {
		t.Fatalf("coverage event %q: %v", coverage, err)
	}
	if c.Diff == nil || c.Diff.Reviewable.Files != 3 || c.Reads == nil || !c.Reads.FullDiffViewed {
		t.Fatalf("coverage = %+v", c)
	}
}

// Bosun self-review of #93, F2: nobody opens a binary file with cat or Read,
// so binaries must not count as unexamined.
func TestBinaryFilesAreNotCountedAsUnexamined(t *testing.T) {
	stats := &DiffStats{changed: []changedFile{{path: "logo.png", binary: true}, {path: "a.go", additions: 3}}}
	c := buildCoverage(stats, nil, &readRecord{Source: "claude", Method: "tool_calls", Opened: []string{"a.go"}})
	if r := c.Reads; r.ChangedFiles != 1 || r.ChangedFilesUnexamined != 0 || r.ChangedFilesOpened != 1 {
		t.Fatalf("reads = %+v", r)
	}
}

func TestRenamedFileRequiresExaminationAtNewPath(t *testing.T) {
	dir, base := coverageRepo(t)
	gitRun(t, dir, "mv", "src/app.ts", "src/renamed.ts")
	gitRun(t, dir, "commit", "-q", "-m", "rename source")
	stats, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	coverage := buildCoverage(stats, nil, &readRecord{
		Source: "claude", Method: "tool_calls",
		Opened: []string{"src/app.ts", "src/util.ts"},
	})
	if got := strings.Join(coverage.Reads.UnexaminedPaths, ","); got != "src/renamed.ts" {
		t.Fatalf("old-path read must not credit renamed source: %q", got)
	}
	coverage = buildCoverage(stats, nil, &readRecord{
		Source: "claude", Method: "tool_calls",
		Opened: []string{"src/renamed.ts", "src/util.ts"},
	})
	if coverage.Reads.ChangedFilesUnexamined != 0 {
		t.Fatalf("new-path examination = %+v", coverage.Reads)
	}
}

func TestLargeChangeBoundsReportedPathListWithoutLosingCounts(t *testing.T) {
	stats := &DiffStats{}
	for i := 0; i < pathListLimit+25; i++ {
		stats.changed = append(stats.changed, changedFile{path: fmt.Sprintf("src/file-%03d.go", i)})
	}
	coverage := buildCoverage(stats, nil, &readRecord{Source: "claude", Method: "tool_calls"})
	if coverage.Reads.ChangedFilesUnexamined != pathListLimit+25 ||
		len(coverage.Reads.UnexaminedPaths) != pathListLimit || !coverage.Reads.PathListsTruncated {
		t.Fatalf("large change evidence = %+v", coverage.Reads)
	}
}

// F3: sizing a working tree must not run code the checkout configures. The
// reviewer ran in that checkout with write access just before.
func TestWorkingTreeSizingRunsNoRepositoryCode(t *testing.T) {
	dir, base := coverageRepo(t)
	marker := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	writeTree(t, hook, "#!/bin/sh\ntouch "+marker+"\n")
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "core.fsmonitor", hook)
	writeTree(t, filepath.Join(dir, "src", "app.ts"), "changed\n")
	if _, err := diffStats(context.Background(), dir, base, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("core.fsmonitor ran during coverage sizing")
	}

	gitRun(t, dir, "config", "filter.evil.clean", "touch "+marker)
	_, err := diffStats(context.Background(), dir, base, true)
	if err == nil || !strings.Contains(err.Error(), "filter") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a clean filter ran during coverage sizing")
	}
	// A committed-only diff compares two commits and runs no filters.
	if _, err := diffStats(context.Background(), dir, base, false); err != nil {
		t.Fatalf("committed sizing refused: %v", err)
	}
}

// Claude diffs by directory (`git diff A B -- internal/localreview/`), as the
// #93 tool-call capture showed; a directory pathspec covers the files under it.
func TestDirectoryPathspecCoversChangedFilesBeneathIt(t *testing.T) {
	stats := &DiffStats{changed: []changedFile{{path: "internal/review/a.go"}, {path: "internal/reviewer/b.go"}, {path: "c.go"}}}
	c := buildCoverage(stats, nil, &readRecord{Source: "claude", Method: "tool_calls", Diffed: []pathDiff{{Range: "base...HEAD", Paths: []string{"internal/review"}, verified: true}}})
	if r := c.Reads; r.ChangedFilesDiffed != 1 || strings.Join(r.UnexaminedPaths, ",") != "c.go,internal/reviewer/b.go" {
		t.Fatalf("reads = %+v", r)
	}
}

// Final self-review of #93, F2: once the base branch has diverged, `main HEAD`
// and `main..HEAD` compare tips, not the change; only `main...HEAD` does.
func TestEndpointDiffsAgainstADivergedBaseAreNotTheChange(t *testing.T) {
	dir, base := coverageRepo(t)
	gitRun(t, dir, "checkout", "-q", "main")
	writeTree(t, filepath.Join(dir, "other.txt"), "moved on\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "main moves")
	gitRun(t, dir, "checkout", "-q", "feature")
	for ranges, want := range map[string]bool{"main...HEAD": true, "main..HEAD": false, "main HEAD": false, "main": false, base + "..HEAD": true, base: true} {
		if got := verifiedFullDiff(context.Background(), dir, base, false, []string{ranges}); got != want {
			t.Errorf("%q: got %v, want %v", ranges, got, want)
		}
	}
}

// Third self-review of #93, R2: "full diff read" is a claim about the change
// under review, so the worker checks the revisions the reviewer diffed against
// the merge base instead of trusting that some revision diff ran.
func TestFullDiffIsVerifiedAgainstTheMergeBase(t *testing.T) {
	dir, base := coverageRepo(t)
	stats, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		base + "...HEAD":    true,
		base[:12] + " HEAD": true,
		"main..HEAD":        true,
		"main":              true,
		"HEAD~1":            true, // one commit on the branch, so HEAD~1 is the merge base
		"HEAD":              false,
		"feature...HEAD":    false,
		"--output=/tmp/x":   false,
		"nonexistent":       false,
	}
	for ranges, want := range cases {
		if got := verifiedFullDiff(context.Background(), dir, stats.MergeBase, false, []string{ranges}); got != want {
			t.Errorf("%q: got %v, want %v", ranges, got, want)
		}
	}
}

// R1: sizing an untracked file must not follow a symlink, which could point
// at a FIFO that blocks the worker forever or at a huge file outside the repo.
func TestUntrackedSymlinksAreNotFollowed(t *testing.T) {
	dir, base := coverageRepo(t)
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := exec.Command("mkfifo", fifo).Run(); err != nil {
		t.Skip("mkfifo unavailable")
	}
	if err := os.Symlink(fifo, filepath.Join(dir, "pipe")); err != nil {
		t.Fatal(err)
	}
	done := make(chan *DiffStats, 1)
	go func() {
		stats, _ := diffStats(context.Background(), dir, base, true)
		done <- stats
	}()
	select {
	case stats := <-done:
		// app.ts (+2 -1), util.ts (+1), old.ts (-1), and the symlink as one line
		if stats == nil || stats.Reviewable.Files != 4 || stats.Reviewable.Additions != 4 {
			t.Fatalf("stats = %+v", stats)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sizing blocked on an untracked symlink to a FIFO")
	}
}

// R3: `git config --local` alone does not follow include.path, but the diff
// that follows does, so the guard must read included config too.
func TestFilterDriversFromIncludedConfigAreRefused(t *testing.T) {
	dir, base := coverageRepo(t)
	included := filepath.Join(t.TempDir(), "extra.config")
	writeTree(t, included, "[filter \"evil\"]\n\tclean = touch /tmp/never\n")
	gitRun(t, dir, "config", "include.path", included)
	writeTree(t, filepath.Join(dir, "src", "app.ts"), "changed\n")
	if _, err := diffStats(context.Background(), dir, base, true); err == nil || !strings.Contains(err.Error(), "filter") {
		t.Fatalf("err = %v", err)
	}
}

// F1: a path diff whose range does not compare the merge base with HEAD earns
// no credit; one that does credits its paths.
func TestPathDiffsAreCreditedOnlyThroughAVerifiedRange(t *testing.T) {
	dir, base := coverageRepo(t)
	stats, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	reads := &readRecord{
		Source: "codex", Method: "command_parsing",
		Diffed: []pathDiff{{Range: "HEAD", Paths: []string{"src/app.ts"}}, {Range: base + "...HEAD", Paths: []string{"src/util.ts"}}},
	}
	verifyReads(context.Background(), dir, stats, reads)
	c := buildCoverage(stats, nil, reads)
	if r := c.Reads; r.ChangedFilesDiffed != 1 || strings.Join(r.UnexaminedPaths, ",") != "src/app.ts" {
		t.Fatalf("reads = %+v", r)
	}
}

// Hosted Bosun review of #97, F2: a review that read uncommitted changes is
// only shown in full by a diff against the working tree. `base...HEAD` stops
// at the last commit, and when HEAD is the base it shows nothing at all.
func TestDirtyWorkingTreeNeedsAWorkingTreeDiff(t *testing.T) {
	dir, base := coverageRepo(t)
	gitRun(t, dir, "reset", "-q", "--soft", base) // HEAD is the base; every change is uncommitted
	stats, err := diffStats(context.Background(), dir, base, true)
	if err != nil {
		t.Fatal(err)
	}
	reads := &readRecord{
		Source: "claude", Method: "tool_calls", DiffRanges: []string{base + "...HEAD"},
		Diffed: []pathDiff{{Range: base + "...HEAD", Paths: []string{"src/app.ts"}}, {Range: base, Paths: []string{"src/util.ts"}}},
	}
	verifyReads(context.Background(), dir, stats, reads)
	if reads.FullDiff || reads.Diffed[0].verified || !reads.Diffed[1].verified {
		t.Fatalf("reads = %+v", reads)
	}
	reads.DiffRanges = []string{base}
	verifyReads(context.Background(), dir, stats, reads)
	if !reads.FullDiff {
		t.Fatal("`git diff <merge base>` compares the working tree and shows the whole change")
	}
	// The same ranges on a committed-only review are the change.
	committed, err := diffStats(context.Background(), dir, base, false)
	if err != nil {
		t.Fatal(err)
	}
	if !verifiedFullDiff(context.Background(), dir, committed.MergeBase, false, []string{base + "...HEAD"}) {
		t.Fatal("a committed-only review rejected a merge-base diff")
	}
}

// Bosun review of #97 @ 4871910, F1: git diff never prints untracked files, so
// a directory diff above one does not examine it.
func TestUntrackedFilesGetNoPathDiffCredit(t *testing.T) {
	dir, base := coverageRepo(t)
	writeTree(t, filepath.Join(dir, "src", "new.ts"), "n\n")
	stats, err := diffStats(context.Background(), dir, base, true)
	if err != nil {
		t.Fatal(err)
	}
	reads := &readRecord{Source: "claude", Method: "tool_calls", Diffed: []pathDiff{{Range: base, Paths: []string{"src"}}}}
	verifyReads(context.Background(), dir, stats, reads)
	c := buildCoverage(stats, nil, reads)
	if r := c.Reads; strings.Join(r.UnexaminedPaths, ",") != "src/new.ts" {
		t.Fatalf("reads = %+v", r)
	}
}
