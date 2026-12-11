"""Shared decoding of optional Bosun worker evidence fields."""


def attempt_key(summary, fallback):
    run_id, pod_uid = summary.get("run_id"), summary.get("pod_uid", "")
    if isinstance(run_id, str) and run_id and isinstance(pod_uid, str):
        return run_id + "/" + pod_uid
    return fallback


def reviewable_lines(coverage):
    """Mirror the Go extractor: a v1 diff exists even when counts are zero."""
    if coverage.get("schema_version") != 1:
        return None
    diff = coverage.get("diff")
    if not isinstance(diff, dict):
        return None
    reviewable = diff.get("reviewable", {})
    if not isinstance(reviewable, dict):
        return None
    additions, deletions = reviewable.get("additions", 0), reviewable.get("deletions", 0)
    if any(not isinstance(v, int) or isinstance(v, bool) or v < 0 for v in (additions, deletions)):
        return None
    return additions + deletions
