// Package localreview runs local snapshots through a configured Kind cluster.
package localreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/everydaydevopsio/bosun/internal/cluster"
	"github.com/everydaydevopsio/bosun/internal/config"
	"github.com/everydaydevopsio/bosun/internal/credentials"
	"github.com/everydaydevopsio/bosun/internal/jobs"
	"github.com/everydaydevopsio/bosun/internal/progress"
	"github.com/everydaydevopsio/bosun/internal/review"
	"github.com/everydaydevopsio/bosun/internal/version"
	"github.com/spf13/pflag"
	"golang.org/x/sys/unix"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type options struct {
	branch, base, provider, context, namespace string
	effort                                     string
	cluster                                    string
	timeout                                    time.Duration
	json, detach, follow                       bool
	summary                                    bool
	againstRef                                 string
	owner                                      bool
	localCredentials, noBootstrap              bool
	keepSnapshots                              bool
	purgeSnapshots                             bool
	force                                      bool
}
type record struct {
	Job, Context, Namespace, Snapshot, SnapshotRoot, Repo, Provider, Image string
	Started                                                                time.Time
	Finished                                                               time.Time
	WorkerFinished                                                         time.Time
	TypicalLow, TypicalHigh                                                time.Duration
	Changes                                                                int
	Result, Outcome                                                        string
	// Revision provenance, recorded at submit time. A branch moves, so a
	// result read later cannot be trusted to describe the current checkout
	// unless it names what it reviewed. Records written before these existed
	// report "unknown" rather than a SHA parsed out of prose.
	Branch, ReviewedSHA, BaseSHA, MergeBase string
	// Committed records whether the review saw only committed content. A
	// matching SHA does not mean matching content when it did not.
	Committed bool
	// Structured is the reviewer's findings payload, verbatim. Stored as the
	// worker emitted it so a schema change does not silently rewrite history.
	Structured string
	// Usage retains the worker's measurement envelope without repricing it.
	Usage string
	// Coverage is the worker's measured review coverage (#93), verbatim.
	Coverage string
	// Failure carries why a run ended badly, so a later reconnect explains
	// itself instead of reporting a stored result that does not exist.
	Failure string
	LastSeq uint64
}

func stateDir() (string, error) {
	d := os.Getenv("BOSUN_STATE_DIR")
	if d == "" {
		d = os.Getenv("XDG_STATE_HOME")
		if d == "" {
			h, e := os.UserHomeDir()
			if e != nil {
				return "", e
			}
			d = filepath.Join(h, ".local", "state")
		}
		d = filepath.Join(d, "bosun")
	}
	return d, os.MkdirAll(d, 0700)
}
func save(r *record) error {
	d, e := stateDir()
	if e != nil {
		return e
	}
	lock, e := os.OpenFile(filepath.Join(d, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX); e != nil {
		return e
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	// Concurrent viewers must not replace a newer or terminal summary.
	if b, err := os.ReadFile(filepath.Join(d, r.Job+".json")); err == nil {
		var previous record
		if json.Unmarshal(b, &previous) == nil {
			if !previous.Finished.IsZero() || terminalRecordOutcome(previous.Outcome) || (previous.LastSeq > r.LastSeq && r.Finished.IsZero()) {
				return persistOptionalEvidence(&previous)
			}
		}
	}
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(d, ".run-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if err := os.Rename(f.Name(), filepath.Join(d, r.Job+".json")); err != nil {
		return err
	}
	return persistOptionalEvidence(r)
}
func load(job string) (record, error) {
	var r record
	if filepath.Base(job) != job {
		return r, fmt.Errorf("invalid job name")
	}
	d, e := stateDir()
	if e != nil {
		return r, e
	}
	b, e := os.ReadFile(filepath.Join(d, job+".json"))
	if e != nil {
		return r, e
	}
	e = json.Unmarshal(b, &r)
	return r, e
}
func parse(command string, args []string, errout io.Writer) (options, []string, error) {
	cfg := config.Load()
	o := options{}
	f := pflag.NewFlagSet(command, pflag.ContinueOnError)
	f.SetOutput(errout)

	defaultCluster := env("BOSUN_KIND_CLUSTER", "bosun")
	f.BoolVar(&o.json, "json", false, "Emit versioned JSON events")
	switch command {
	case "review":
		f.StringVar(&o.context, "context", "kind-"+defaultCluster, "Kubernetes context for the local Kind cluster")
		f.StringVar(&o.namespace, "namespace", cfg.Namespace, "Kubernetes namespace")
		f.StringVar(&o.branch, "branch", "", "Committed branch/ref to review (default: current checkout including dirty files)")
		f.StringVar(&o.base, "base", "", "Comparison base (default: repository default branch)")
		f.StringVar(&o.provider, "provider", cfg.ReviewProvider, "Headless bridgectl provider")
		f.StringVar(&o.effort, "effort", cfg.ReviewEffort, "Review effort: auto (standard, or deep above BOSUN_REVIEW_ESCALATE_ABOVE_LINES reviewable lines), standard, or deep")
		f.DurationVar(&o.timeout, "timeout", time.Duration(cfg.ReviewTimeoutSeconds)*time.Second, "Review execution timeout")
		f.BoolVar(&o.detach, "detach", false, "Submit without waiting; retain snapshot")
		f.BoolVar(&o.localCredentials, "local-credentials", false, "Load this machine's provider sign-in into the cluster before reviewing")
		f.BoolVar(&o.noBootstrap, "no-bootstrap", false, "Fail instead of creating the Kind cluster when it is missing")
	case "up", "reset", "doctor":
		f.StringVar(&o.cluster, "cluster", defaultCluster, "Kind cluster name")
		f.StringVar(&o.namespace, "namespace", cfg.Namespace, "Kubernetes namespace")
		f.StringVar(&o.provider, "provider", cfg.ReviewProvider, "Provider whose credentials must be present")
		if command == "up" || command == "reset" {
			f.BoolVar(&o.localCredentials, "local-credentials", command == "reset", "Load this machine's provider sign-in into the cluster")
		}
		if command == "reset" {
			f.BoolVar(&o.purgeSnapshots, "purge-snapshots", false, "Delete durable review snapshots before recreating the cluster")
			f.BoolVar(&o.force, "force", false, "Delete the cluster even when active review Jobs cannot be ruled out")
		}
	case "down":
		f.StringVar(&o.cluster, "cluster", defaultCluster, "Kind cluster name")
		f.BoolVar(&o.keepSnapshots, "keep-snapshots", false, "Keep the snapshot directory on the host")
	case "review-result":
		f.BoolVar(&o.summary, "summary", false, "Show the header and finding titles only")
		f.StringVar(&o.againstRef, "against-ref", "", "Compare the reviewed commit with a ref in this checkout (for example HEAD)")
	default:
		f.BoolVar(&o.follow, "follow", false, "Follow until completion")
	}
	e := f.Parse(args)
	if e != nil {
		return o, nil, e
	}
	if f.NArg() > 1 {
		return o, nil, fmt.Errorf("expected at most one path or job name")
	}
	if (command == "up" || command == "down" || command == "reset" || command == "doctor") && f.NArg() > 0 {
		return o, nil, fmt.Errorf("%s takes no positional arguments", command)
	}
	if command == "review" && o.timeout < time.Second {
		return o, nil, fmt.Errorf("--timeout must be at least 1s")
	}
	return o, f.Args(), nil
}
func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func client(ctxName string) (kubernetes.Interface, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	c, e := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: ctxName}).ClientConfig()
	if e != nil {
		return nil, e
	}
	c.Timeout = 15 * time.Second
	return kubernetes.NewForConfig(c)
}
func Run(ctx context.Context, command string, args []string, out, errout io.Writer) int {
	o, pos, e := parse(command, args, errout)
	if errors.Is(e, pflag.ErrHelp) {
		return 0
	}
	if e != nil {
		fmt.Fprintln(errout, e)
		return 2
	}
	switch command {
	case "up":
		return runUp(ctx, o, out, errout)
	case "down":
		return runDown(ctx, o, out, errout)
	case "reset":
		return runReset(ctx, o, out, errout)
	case "doctor":
		return runDoctor(ctx, o, out, errout)
	}
	if command == "review-result" {
		if len(pos) != 1 {
			fmt.Fprintln(errout, "usage: bosun review-result JOB [--json] [--summary] [--against-ref REF]")
			return 2
		}
		return runResult(ctx, pos[0], o, out, errout)
	}
	if command == "review-status" {
		if len(pos) != 1 {
			fmt.Fprintln(errout, "usage: bosun review-status JOB [--follow]")
			return 2
		}
		r, e := load(pos[0])
		if e != nil {
			fmt.Fprintln(errout, "Load review metadata:", e)
			return 1
		}
		if r.Outcome != "" && !r.Finished.IsZero() {
			return monitor(ctx, nil, &r, o, out, errout)
		}
		c, e := client(r.Context)
		if e != nil {
			fmt.Fprintln(errout, e)
			return 1
		}
		return monitor(ctx, c, &r, o, out, errout)
	}
	if o.provider == "codex" {
		fmt.Fprintln(errout, "provider codex is interactive; use --provider codex-bosun")
		return 2
	}
	// Before any snapshot or record: a refused review must leave nothing behind.
	if e := (config.Config{ReviewEffort: o.effort, ReviewEscalateAboveLines: config.Load().ReviewEscalateAboveLines}).ValidateReview(); e != nil {
		fmt.Fprintln(errout, e)
		return 2
	}
	path := "."
	if len(pos) == 1 {
		path = pos[0]
	}
	reporter := progress.New(errout, "launcher")
	if o.json {
		reporter = progress.New(out, "launcher")
	}
	notice := func(message string) {
		if o.json {
			reporter.Emit("status", message)
		} else {
			fmt.Fprintln(errout, message)
		}
	}
	// The snapshot is a host mount: verify this context refers to the expected Kind node.
	if !strings.HasPrefix(o.context, "kind-") {
		fmt.Fprintln(errout, "local snapshots require a configured Kind context; remote clusters are unsupported")
		return 2
	}
	clusterName := strings.TrimPrefix(o.context, "kind-")
	// Bootstrap before the client is built: with no cluster there is no context
	// for client-go to resolve, so this must run first or it never runs.
	if !o.noBootstrap {
		if e := ensureCluster(ctx, clusterName, notice); e != nil {
			fmt.Fprintln(errout, e)
			return 1
		}
	}
	c, e := client(o.context)
	if e != nil {
		fmt.Fprintln(errout, e)
		return 2
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	nodes, e := c.CoreV1().Nodes().List(checkCtx, metav1.ListOptions{})
	cancel()
	if e != nil {
		fmt.Fprintln(errout, "Cannot reach Kind cluster; run bosun up:", e)
		return 1
	}
	found := false
	for _, n := range nodes.Items {
		if n.Name == clusterName+"-control-plane" {
			found = true
		}
	}
	if !found {
		fmt.Fprintln(errout, "context does not point to the expected Kind cluster")
		return 2
	}
	if e := checkSnapshotMount(ctx, clusterName); e != nil {
		fmt.Fprintln(errout, e)
		return 2
	}
	// The namespace holds the admission lease, the Job, and the AI Secret.
	if !o.noBootstrap {
		nsCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		e = cluster.EnsureNamespace(nsCtx, c, o.namespace)
		cancel()
		if e != nil {
			fmt.Fprintln(errout, "create namespace:", e)
			return 1
		}
	}
	if o.localCredentials {
		credCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		e = loadCredentials(credCtx, c, o.namespace, config.Load().AISecret, o.provider, credentials.Discover(credCtx), notice, probeLocalProvider)
		cancel()
		if e != nil {
			fmt.Fprintln(errout, e)
			return 2
		}
	}
	// Verify the reviewer image before snapshotting: a wrong image fails inside
	// the kubelet with an opaque exec error, long after the snapshot is taken.
	image, explicit := reviewImage(version.Version)
	imageCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	warning, e := checkImage(imageCtx, image, version.Version, kindInspector(clusterName))
	cancel()
	// An image the user named themselves is their call to make; only an image
	// this CLI chose on their behalf is worth refusing to run.
	if e != nil {
		if !explicit {
			fmt.Fprintln(errout, e)
			return 2
		}
		warning = e.Error()
	}
	started := time.Now()
	if warning != "" {
		notice(warning)
	}
	notice("Preparing repository snapshot")
	s, e := snapshot(ctx, path, o.branch, o.base)
	if e != nil {
		fmt.Fprintln(errout, e)
		return 2
	}
	eventFile, e := os.OpenFile(s.Path+".events", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0660)
	if e != nil {
		os.RemoveAll(s.Path)
		fmt.Fprintln(errout, e)
		return 1
	}
	e = eventFile.Chmod(0660)
	eventFile.Close()
	if e != nil {
		os.RemoveAll(s.Path)
		os.Remove(s.Path + ".events")
		fmt.Fprintln(errout, e)
		return 1
	}
	submitted := false
	defer func() {
		if !submitted {
			os.RemoveAll(s.Path)
			os.Remove(s.Path + ".events")
		}
	}()
	cfg := config.Load()
	cfg.Namespace = o.namespace
	cfg.ReviewProvider = o.provider
	cfg.ReviewEffort = o.effort
	cfg.ReviewTimeoutSeconds = int64(o.timeout.Seconds())
	cfg.ReviewImage = image
	expectedJob := jobs.Name(filepath.Base(s.Repo), s.Branch, filepath.Base(s.Path))
	r := record{Job: expectedJob, Context: o.context, Namespace: o.namespace, Snapshot: s.Path, SnapshotRoot: filepath.Dir(s.Path), Repo: s.Repo, Provider: o.provider, Image: cfg.ReviewImage, Started: started, Changes: s.Changes, Branch: s.Branch, ReviewedSHA: s.Head, BaseSHA: s.Base, MergeBase: s.MergeBase, Committed: s.Committed}
	if e = save(&r); e != nil {
		fmt.Fprintln(errout, "Cannot save reconnect metadata:", e)
		return 1
	}
	job, e := jobs.SubmitLocal(ctx, c, cfg, review.Request{Repo: filepath.Base(s.Repo), Ref: s.Branch, SHA: s.Head, Trigger: "local-kind"}, filepath.Base(s.Path), s.Base, s.Committed, int64(os.Getgid()))
	if e != nil {
		// A create RPC can succeed at the server even if the response is lost.
		// Retain the snapshot whenever a create was attempted.
		if job != "" {
			submitted = true
			fmt.Fprintln(errout, "Submission outcome uncertain; snapshot retained. Inspect with bosun review-status", expectedJob)
		}
		fmt.Fprintln(errout, "Submit review:", e)
		return 1
	}
	submitted = true

	notice(reviewHeader(job, s, o.provider, o.timeout))
	notice(estimate(&r))
	if e = save(&r); e != nil {
		notice("Could not persist estimate: " + e.Error())
	}
	if o.detach {
		if o.json {
			reporter.Emit("submitted", job)
		} else {
			fmt.Fprintln(out, job)
		}
		return 0
	}
	o.follow = true
	o.owner = true
	return monitor(ctx, c, &r, o, out, errout)
}

// checkSnapshotMount verifies the current host directory is visible inside the
// running node. Docker mount metadata alone can refer to an unlinked /tmp inode.
func checkSnapshotMount(ctx context.Context, clusterName string) error {
	hostRepos, err := cluster.HostRepos()
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	node := clusterName + "-control-plane"
	b, err := exec.CommandContext(probeCtx, "docker", "inspect", "--format", `{{range .Mounts}}{{if eq .Destination "`+cluster.ContainerRepos+`"}}{{.Source}}{{end}}{{end}}`, node).Output()
	if err != nil || strings.TrimSpace(string(b)) != hostRepos {
		return fmt.Errorf("Kind %s mount does not map host %s; recreate the cluster with bosun down --keep-snapshots && bosun up", cluster.ContainerRepos, hostRepos)
	}
	if err := os.MkdirAll(hostRepos, 0755); err != nil {
		return fmt.Errorf("create snapshot root: %w", err)
	}
	marker, err := os.CreateTemp(hostRepos, ".bosun-mount-")
	if err != nil {
		return fmt.Errorf("create mount probe: %w", err)
	}
	_ = marker.Close()
	defer os.Remove(marker.Name())
	path := filepath.Join(cluster.ContainerRepos, filepath.Base(marker.Name()))
	if err := exec.CommandContext(probeCtx, "docker", "exec", node, "test", "-f", path).Run(); err != nil {
		return fmt.Errorf("Kind node cannot see the current snapshot mount %s (host: %s); restart the node with docker restart %s, or recreate it with bosun down --keep-snapshots && bosun up", cluster.ContainerRepos, hostRepos, node)
	}
	return nil
}
func reviewHeader(job string, s Snapshot, provider string, timeout time.Duration) string {
	scope := "including working-tree changes"
	if s.Committed {
		scope = "committed content only"
	}
	return fmt.Sprintf("Review %s | %s at %.12s | base %.12s | merge base %.12s | %s | provider %s | timeout %s + 2m startup allowance", job, s.Branch, s.Head, s.Base, s.MergeBase, scope, provider, timeout)
}

func estimate(current *record) string {
	d, e := stateDir()
	if e != nil {
		return "Estimate unavailable"
	}
	files, _ := filepath.Glob(filepath.Join(d, "*.json"))
	var durations []float64
	for _, f := range files {
		b, e := os.ReadFile(f)
		if e != nil {
			continue
		}
		var r record
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		if r.Outcome == "completed" && r.Repo == current.Repo && r.Provider == current.Provider && r.Image == current.Image && r.Changes <= 2*(current.Changes+1) && current.Changes <= 2*(r.Changes+1) {
			durations = append(durations, r.Finished.Sub(r.Started).Seconds())
		}
	}
	if len(durations) < 5 {
		return fmt.Sprintf("Estimate unavailable: %d comparable successful runs (need 5); timeout is not an estimate", len(durations))
	}
	sort.Float64s(durations)
	current.TypicalLow = time.Duration(durations[len(durations)/10]) * time.Second
	current.TypicalHigh = time.Duration(durations[(len(durations)-1)*9/10]) * time.Second
	return fmt.Sprintf("Typical duration: %s–%s from %d comparable runs (approximate; model/load may differ)", time.Duration(durations[len(durations)/10])*time.Second, time.Duration(durations[(len(durations)-1)*9/10])*time.Second, len(durations))
}
