package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A skill is only useful where the agent looks for it, and the two agents look
// in different places.
func TestDetect(t *testing.T) {
	tests := []struct {
		name string
		dirs []string
		want []string
	}{
		{name: "both agents present", dirs: []string{".claude", ".codex"}, want: []string{"claude", "codex"}},
		{name: "only claude", dirs: []string{".claude"}, want: []string{"claude"}},
		{name: "only codex", dirs: []string{".codex"}, want: []string{"codex"}},
		{name: "neither", dirs: nil, want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for _, d := range tc.dirs {
				if e := os.MkdirAll(filepath.Join(home, d), 0700); e != nil {
					t.Fatal(e)
				}
			}
			var got []string
			for _, target := range Detect(home) {
				got = append(got, target.Name)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("Detect() = %v, want %v", got, tc.want)
			}
		})
	}
}

// internal/credentials honours CODEX_HOME when looking for a sign-in. If the
// installer does not, the same binary finds your credentials in one place and
// installs the skill somewhere Codex never reads.
func TestCodexHomeIsHonoured(t *testing.T) {
	home, relocated := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Run("unset uses the default location", func(t *testing.T) {
		t.Setenv("CODEX_HOME", "")
		found := Detect(home)
		if len(found) != 1 || found[0].Dir != filepath.Join(home, ".codex") {
			t.Fatalf("detected %+v, want ~/.codex", found)
		}
	})

	t.Run("set relocates detection and install", func(t *testing.T) {
		t.Setenv("CODEX_HOME", relocated)
		found := Detect(home)
		if len(found) != 1 || found[0].Dir != relocated {
			t.Fatalf("detected %+v, want %s", found, relocated)
		}
		if _, err := Install(home, found, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(relocated, "skills", "bosun-review", "SKILL.md")); err != nil {
			t.Fatalf("skill not installed under CODEX_HOME: %v", err)
		}
		// And not in the place Codex is no longer reading.
		if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "bosun-review", "SKILL.md")); err == nil {
			t.Error("skill was also installed under ~/.codex, which Codex is not reading")
		}
	})

	// A relocated directory that does not exist is not a target; detection
	// reports what is there, it does not create it.
	t.Run("set to a missing directory detects nothing", func(t *testing.T) {
		t.Setenv("CODEX_HOME", filepath.Join(relocated, "nope"))
		if found := Detect(home); len(found) != 0 {
			t.Errorf("detected %+v, want nothing", found)
		}
	})
}

func TestInstall(t *testing.T) {
	home := t.TempDir()
	if e := os.MkdirAll(filepath.Join(home, ".claude"), 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(home, ".claude", "skills", "bosun-review", "SKILL.md")

	results, err := Install(home, Detect(home), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Action != Installed {
		t.Fatalf("results = %+v, want one install", results)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("skill was not written: %v", err)
	}
	// The frontmatter is what makes an agent able to find it at all.
	for _, want := range []string{"---", "name: bosun-review", "description:"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("installed skill is missing %q", want)
		}
	}

	// Re-running is normal -- after an upgrade, or because the user forgot.
	results, err = Install(home, Detect(home), false)
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Action != Unchanged {
		t.Errorf("second install = %q, want unchanged", results[0].Action)
	}

	// A local edit must survive an accidental re-run: someone tuned the skill
	// for their own workflow and would not expect `bosun init` to discard it.
	if e := os.WriteFile(path, []byte("my own version\n"), 0644); e != nil {
		t.Fatal(e)
	}
	results, err = Install(home, Detect(home), false)
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Action != Kept {
		t.Errorf("edited skill = %q, want kept", results[0].Action)
	}
	if b, _ := os.ReadFile(path); string(b) != "my own version\n" {
		t.Error("an edited skill was overwritten without --force")
	}

	// --force is the escape hatch, and must actually replace it.
	results, err = Install(home, Detect(home), true)
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Action != Replaced {
		t.Errorf("forced install = %q, want replaced", results[0].Action)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "name: bosun-review") {
		t.Error("--force did not restore the shipped skill")
	}
}

// Installing must not require the agent's skills directory to exist already --
// a fresh Claude Code install has ~/.claude but no skills/ in it.
func TestInstallCreatesTheSkillsDirectory(t *testing.T) {
	home := t.TempDir()
	if e := os.MkdirAll(filepath.Join(home, ".codex"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, err := Install(home, Detect(home), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "bosun-review", "SKILL.md")); err != nil {
		t.Fatalf("skill not installed: %v", err)
	}
}

func TestInspectReportsInstalledSkillVersionAndDrift(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, Detect(home), false); err != nil {
		t.Fatal(err)
	}
	statuses, err := Inspect(home)
	if err != nil {
		t.Fatal(err)
	}
	if statuses[0].State != "current" || statuses[0].Version != Version || statuses[1].State != "unconfigured" {
		t.Fatalf("unexpected initial status: %+v", statuses)
	}
	path := statuses[0].Path
	legacy, err := os.ReadFile(filepath.Join("testdata", "bosun-review-v0.1.5.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(legacy)); got != legacyV015SHA256 {
		t.Fatalf("v0.1.5 fixture hash changed: %s", got)
	}
	if err := os.WriteFile(path, legacy, 0644); err != nil {
		t.Fatal(err)
	}
	statuses, err = Inspect(home)
	if err != nil || statuses[0].State != "outdated" || statuses[0].Version != "pre-versioned" {
		t.Fatalf("known prior skill not recognized: %+v, %v", statuses[0], err)
	}
	if err := os.WriteFile(path, []byte("custom skill"), 0644); err != nil {
		t.Fatal(err)
	}
	statuses, err = Inspect(home)
	if err != nil {
		t.Fatal(err)
	}
	if statuses[0].State != "different" || statuses[0].Version != "unknown" {
		t.Fatalf("custom skill not reported: %+v", statuses[0])
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	statuses, err = Inspect(home)
	if err != nil || statuses[0].State != "missing" {
		t.Fatalf("missing skill not reported: %+v, %v", statuses[0], err)
	}
}

// --print exists so the content can be inspected or redirected without
// touching the filesystem.
func TestPrint(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "---\n") {
		t.Errorf("printed skill does not start with frontmatter: %.40q", out.String())
	}
	for _, want := range []string{"--detach", "review-status", "--follow"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("printed skill does not mention %q", want)
		}
	}
}

// Bosun's review of this skill found two launch commands that disagreed, and a
// $base computed into a variable nothing used. Checking that flag names appear
// somewhere in the document could not see either. Assert the assembled command.
func TestSkillHasOneCompleteLaunchCommand(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	var launches []string
	for _, line := range strings.Split(out.String(), "\n") {
		// The working-tree alternative is prose, not a launch; a real launch
		// starts with the Bosun command.
		if strings.HasPrefix(line, "bosun review <repo-path>") {
			launches = append(launches, line)
		}
	}
	if len(launches) != 1 {
		t.Fatalf("found %d launch commands, want exactly 1:\n%s", len(launches), strings.Join(launches, "\n"))
	}
	for _, want := range []string{
		"--branch <branch>", // or the branch is not reviewed at all
		"--base <base-sha>", // or a verified PR base is discarded
		"--detach",          // or it blocks past the agent's timeout
		"--local-credentials",
		"--provider <provider>", // or a Claude-only machine cannot run it
	} {
		if !strings.Contains(launches[0], want) {
			t.Errorf("launch command is missing %s:\n%s", want, launches[0])
		}
	}
	// A command grant matches a literal command prefix. Expansions,
	// substitutions and pipelines are exactly what made every submission
	// prompt for approval, so the launch must be substitutable as written.
	for _, shell := range []string{"$", "`", "|", "&&", "(", ")"} {
		if strings.Contains(launches[0], shell) {
			t.Errorf("launch command uses shell %q, which defeats the command grant:\n%s", shell, launches[0])
		}
	}

	// Every variable the launch depends on must be assigned before it.
	launchAt := strings.Index(out.String(), launches[0])
	for _, v := range []string{"BRANCH=", "BASE=", "PROVIDER="} {
		at := strings.Index(out.String(), v)
		if at < 0 || at > launchAt {
			t.Errorf("%s is not assigned before the launch command", v)
		}
	}
}

func TestSkillVerifiesUpstreamPRBase(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"baseRefOid", "baseRefName", "FETCH_HEAD", `BASE="$BASE_SHA"`, "GIT_TERMINAL_PROMPT=0 git fetch"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("skill does not verify upstream PR base: missing %q", want)
		}
	}
	if strings.Contains(out.String(), `git fetch origin "$BASE"`) {
		t.Error("skill still fetches the comparison base from origin")
	}
}

func TestSkillResolvesForkBaseAndFailsClosed(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	start := strings.Index(out.String(), "BRANCH=\"$(git branch --show-current)\"")
	if start < 0 {
		t.Fatal("cannot locate base resolution in installed skill")
	}
	end := strings.Index(out.String()[start:], "# An explicit choice wins")
	if end < 0 {
		t.Fatal("cannot locate base resolution in installed skill")
	}
	baseScript := out.String()[start : start+end]
	upstream := t.TempDir()
	gitForSkillTest(t, upstream, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(upstream, "common"), []byte("common"), 0600); err != nil {
		t.Fatal(err)
	}
	gitForSkillTest(t, upstream, "add", ".")
	gitForSkillTest(t, upstream, "commit", "-m", "common")
	fork := filepath.Join(t.TempDir(), "fork")
	gitForSkillTest(t, upstream, "clone", upstream, fork)
	gitForSkillTest(t, fork, "checkout", "-b", "feature")
	gitForSkillTest(t, fork, "commit", "--allow-empty", "-m", "feature")
	gitForSkillTest(t, fork, "checkout", "main")
	gitForSkillTest(t, fork, "commit", "--allow-empty", "-m", "fork main")
	gitForSkillTest(t, upstream, "commit", "--allow-empty", "-m", "upstream main")
	baseSHA := gitForSkillTest(t, upstream, "rev-parse", "HEAD")
	forkSHA := gitForSkillTest(t, fork, "rev-parse", "main")
	if baseSHA == forkSHA {
		t.Fatal("test setup did not diverge the bases")
	}
	bin := t.TempDir()
	missingRepo := filepath.Join(t.TempDir(), "missing")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nif [ \"$MOCK_GH_FAIL\" = true ]; then exit 1; fi\nprintf '%s\\n' \"$MOCK_PR_DATA\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, sha, url                 string
		mockFail, offline, wantSuccess bool
	}{
		{name: "upstream base", sha: baseSHA, url: "https://github.com/upstream/repo/pull/1", wantSuccess: true},
		{name: "moved base", sha: forkSHA, url: "https://github.com/upstream/repo/pull/1"},
		{name: "failed fetch", sha: baseSHA, url: "https://github.com/missing/repo/pull/1"},
		{name: "failed PR lookup", mockFail: true},
		{name: "explicit offline review", mockFail: true, offline: true, wantSuccess: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bash", "-c", baseScript+"\nprintf 'BASE=%s\\n' \"$BASE\"\n")
			cmd.Dir = fork
			cmd.Env = append(os.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"MOCK_PR_DATA="+tc.url+"\tmain\t"+tc.sha,
				fmt.Sprintf("MOCK_GH_FAIL=%t", tc.mockFail),
				fmt.Sprintf("BOSUN_REVIEW_OFFLINE=%t", tc.offline),
				"GIT_CONFIG_COUNT=2",
				"GIT_CONFIG_KEY_0=url."+upstream+".insteadOf",
				"GIT_CONFIG_VALUE_0=https://github.com/upstream/repo.git",
				"GIT_CONFIG_KEY_1=url."+missingRepo+".insteadOf",
				"GIT_CONFIG_VALUE_1=https://github.com/missing/repo.git",
			)
			result, err := cmd.CombinedOutput()
			if tc.wantSuccess {
				wantBase := baseSHA
				if tc.offline {
					wantBase = ""
				}
				if err != nil || !strings.Contains(string(result), "BASE="+wantBase) {
					t.Fatalf("base resolution failed: %v: %s", err, result)
				}
			} else if err == nil {
				t.Fatalf("base resolution accepted invalid upstream: %s", result)
			}
		})
	}
}

func gitForSkillTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

// The skill drives the CLI, so its instructions have to match the CLI that
// ships with it. These are the contracts that would break silently.
func TestSkillMatchesTheCLIContract(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	// The document wraps, so collapse whitespace before looking for sentences:
	// a contract that breaks when a line rewraps is testing the formatting.
	body := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"bosun review",
		"--detach",
		"--local-credentials",
		"bosun review-status",
		"--json",
		// Found by reviewing this skill with Bosun: the default provider is
		// codex-bosun whatever credentials the machine has, so the skill has to
		// offer the Claude selection. The flag itself takes "$PROVIDER", so
		// assert the value is reachable rather than a literal flag spelling.
		"claude-bosun",
		// The default review is committed branch work, which must disclose
		// uncommitted changes without requiring cleanup.
		"git status --porcelain",
		"It does not switch branches or change the source worktree",
		"uncommitted changes were excluded",
		"git rev-parse --abbrev-ref origin/HEAD",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("skill does not use %q", want)
		}
	}
	// Blocking is the failure mode this skill exists to avoid.
	if !strings.Contains(body, "never run `bosun review` in the foreground and never use") {
		t.Error("skill does not warn against blocking on a review")
	}
	// A one-shot agent session that defers polling to "later" never reports.
	if !strings.Contains(body, "Keep polling in this turn") {
		t.Error("skill does not require polling to finish within the turn")
	}
	// Checking out a pull request moves the user's working branch. An agent
	// must not do that on its own initiative.
	if !strings.Contains(body, "ask before doing it, and wait for an answer") {
		t.Error("skill does not require consent before moving the user's branch")
	}
	if !strings.Contains(body, "Do not move the user's branch") {
		t.Error("skill does not forbid moving the branch unasked")
	}
	// A named PR is identified by its commit; a branch name can be stale or
	// belong to another fork.
	if !strings.Contains(body, "headRefOid") {
		t.Error("skill identifies a named PR by branch name rather than commit")
	}
	// Hardcoding the provider silently overrode an operator's explicit choice
	// and re-broke Claude-only machines, which an earlier review had fixed.
	if !strings.Contains(body, `PROVIDER="${BOSUN_REVIEW_PROVIDER:-}"`) {
		t.Error("skill does not resolve the provider from BOSUN_REVIEW_PROVIDER")
	}
	// review-status exits non-zero with no terminal event when it cannot load a
	// job, and a pipeline hides that, so polling would never end.
	for _, want := range []string{"Check it actually submitted before polling", "Bound it."} {
		if !strings.Contains(body, want) {
			t.Errorf("skill does not guard polling: missing %q", want)
		}
	}
}

func TestInstallPermissions(t *testing.T) {
	target := Target{Name: "codex", Dir: t.TempDir()}
	results, err := InstallPermissions([]Target{target}, false)
	if err != nil || len(results) != 1 || results[0].Action != Installed {
		t.Fatalf("install: %+v, %v", results, err)
	}
	path := results[0].Path
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"help", "review", "review-status", "review-result"} {
		if !strings.Contains(string(body), `pattern = ["bosun", "`+command+`"]`) {
			t.Errorf("missing %s rule", command)
		}
	}
	results, err = InstallPermissions([]Target{target}, false)
	if err != nil || results[0].Action != Unchanged {
		t.Fatalf("repeat: %+v, %v", results, err)
	}
	if err := os.WriteFile(path, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	results, err = InstallPermissions([]Target{target}, false)
	if err != nil || results[0].Action != Kept {
		t.Fatalf("preserve: %+v, %v", results, err)
	}
	results, err = InstallPermissions([]Target{target}, true)
	if err != nil || results[0].Action != Replaced {
		t.Fatalf("force: %+v, %v", results, err)
	}
}

func TestInstallClaudePermissionsPreservesSettings(t *testing.T) {
	target := Target{Name: "claude", Dir: t.TempDir()}
	path := filepath.Join(target.Dir, "settings.json")
	original := `{"theme":"dark","permissions":{"allow":["Bash(git status)"],"deny":["Bash(rm:*)"]}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	results, err := InstallPermissions([]Target{target}, false)
	if err != nil || len(results) != 1 || results[0].Action != Replaced {
		t.Fatalf("install: %+v, %v", results, err)
	}
	var settings struct {
		Theme       string `json:"theme"`
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	body, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(body, &settings) != nil {
		t.Fatalf("read merged settings: %v, %s", err, body)
	}
	if settings.Theme != "dark" || !slices.Contains(settings.Permissions.Allow, "Bash(git status)") || !slices.Contains(settings.Permissions.Deny, "Bash(rm:*)") {
		t.Fatalf("lost existing settings: %+v", settings)
	}
	for _, grant := range claudeReviewGrants {
		if !slices.Contains(settings.Permissions.Allow, grant) {
			t.Errorf("missing grant %q", grant)
		}
	}
	results, err = InstallPermissions([]Target{target}, false)
	if err != nil || results[0].Action != Unchanged {
		t.Fatalf("repeat: %+v, %v", results, err)
	}
	if err := os.WriteFile(path, []byte(`{"permissions":{"allow":"bad"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallPermissions([]Target{target}, false); err == nil {
		t.Fatal("invalid settings were silently overwritten")
	}
}

func TestInstallClaudePermissionsPreservesSymlink(t *testing.T) {
	root := t.TempDir()
	target := Target{Name: "claude", Dir: filepath.Join(root, ".claude")}
	if err := os.MkdirAll(target.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "dotfiles-settings.json")
	if err := os.WriteFile(source, []byte(`{"theme":"dark"}`), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(target.Dir, "settings.json")
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallPermissions([]Target{target}, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("settings symlink lost: %v, %v", info, err)
	}
	body, err := os.ReadFile(source)
	if err != nil || !strings.Contains(string(body), "Bash(bosun review-result:*)") {
		t.Fatalf("source not updated: %v, %s", err, body)
	}
}

func TestReplaceClaudeSettingsRejectsConcurrentEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := []byte(`{"theme":"dark"}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	concurrent := []byte(`{"theme":"light"}`)
	if err := os.WriteFile(path, concurrent, 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceClaudeSettings(path, original, info, []byte(`{"theme":"dark","permissions":{}}`), 0600); err == nil {
		t.Fatal("concurrent edit was overwritten")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, concurrent) {
		t.Fatalf("concurrent edit lost: %v, %s", err, got)
	}
}

func TestReplaceClaudeSettingsRejectsConcurrentReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := []byte(`{"theme":"dark"}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := path + ".replacement"
	if err := os.WriteFile(replacement, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if err := replaceClaudeSettings(path, original, info, []byte(`{"permissions":{}}`), 0600); err == nil {
		t.Fatal("replacement with identical contents was overwritten")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("concurrent replacement lost: %v, %s", err, got)
	}
}

func TestReplaceClaudeSettingsPreservesSaveDuringExchange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := []byte(`{"theme":"dark"}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	concurrent := []byte(`{"theme":"light"}`)
	body := []byte(`{"theme":"dark","permissions":{"allow":["Bash(bosun review:*)"]}}`)
	err = replaceClaudeSettingsWithHook(path, original, info, body, 0600, func() {
		replacement := filepath.Join(dir, "editor-save")
		if err := os.WriteFile(replacement, concurrent, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, path); err != nil {
			t.Fatal(err)
		}
	})
	if err == nil || !strings.Contains(err.Error(), "preserved at") {
		t.Fatalf("missing conflict report: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, ".bosun-settings-*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("displaced settings not retained: %v, %v", files, err)
	}
	displaced, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(displaced, concurrent) {
		t.Fatalf("editor save lost: %v, %s", err, displaced)
	}
	if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("displaced settings permissions changed: %v, %v", info, err)
	}
	active, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(active, body) {
		t.Fatalf("Bosun settings not installed: %v, %s", err, active)
	}
}

// Claude Code matches a Bash grant as `Bash(<command prefix>:*)` in a
// comma-separated list. A space-separated list of `Bash(bosun review *)`
// matches nothing, so the skill would keep prompting for every command it
// claims to pre-approve, which is the whole point of the grants.
func TestSkillGrantsUseClaudePermissionSyntax(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	var list string
	for _, line := range strings.Split(out.String(), "\n") {
		if rest, ok := strings.CutPrefix(line, "allowed-tools:"); ok {
			list = strings.TrimSpace(rest)
			break
		}
	}
	if list == "" {
		t.Fatal("skill frontmatter grants no review commands")
	}
	var granted []string
	for _, entry := range strings.Split(list, ",") {
		inner, ok := strings.CutPrefix(strings.TrimSpace(entry), "Bash(")
		if !ok || !strings.HasSuffix(inner, ":*)") {
			t.Fatalf("grant %q is not Claude's Bash(<prefix>:*) form", strings.TrimSpace(entry))
		}
		granted = append(granted, strings.TrimSuffix(inner, ":*)"))
	}
	want := []string{"bosun help", "bosun review", "bosun review-status", "bosun review-result"}
	if !slices.Equal(granted, want) {
		t.Fatalf("grants %v, want %v", granted, want)
	}
}

// The grants cover Bosun only. A pipeline or `||` fallback around a Bosun
// command puts grep, echo and the shell itself in the same invocation, so the
// host asks anyway -- the failure these grants exist to remove. The bounded
// `env -u CODEX_AUTH` recovery is prose, not a launch line, and is documented
// as the one prefixed exception.
func TestSkillRunsBosunCommandsUnwrapped(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if !strings.HasPrefix(line, "bosun ") {
			continue
		}
		for _, shell := range []string{"$(", "${", "`", "|", "&&", "||"} {
			if strings.Contains(line, shell) {
				t.Errorf("Bosun command is wrapped in shell %q, so its grant cannot match:\n%s", shell, line)
			}
		}
	}
}

// gh reports baseRefOid as the commit the PR is measured from. It stays put
// while the base branch moves on, so requiring the fetched tip to equal it
// rejected every PR opened before the base branch advanced -- the ordinary
// case, and it blocked this repository's own review. The invariant that
// catches a fork's origin or a wrong upstream is containment, not equality:
// the recorded base must be reachable from the branch that was fetched.
func TestSkillAcceptsABaseBranchThatMovedOn(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if strings.Contains(body, `"$FETCHED_SHA" != "$BASE_SHA"`) {
		t.Error("skill rejects a base branch that advanced after the PR was opened")
	}
	if !strings.Contains(body, `git merge-base --is-ancestor "$BASE_SHA" FETCH_HEAD`) {
		t.Error("skill does not confirm the PR base is contained in the fetched upstream branch")
	}
}

func TestSkillExplainsBoundedCredentialRecovery(t *testing.T) {
	var out bytes.Buffer
	if err := Print(&out); err != nil {
		t.Fatal(err)
	}
	body := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"cannot live-check CODEX_AUTH",
		"env -u CODEX_AUTH",
		"bosun up --local-credentials --provider",
		"AUTH_REJECTED",
		"AUTH_REVOKED",
		"Do not run `bosun down` or `bosun reset` for a credential error",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("skill lacks credential recovery guidance %q", want)
		}
	}
}
