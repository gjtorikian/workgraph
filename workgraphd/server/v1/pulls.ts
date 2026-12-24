import type { Issue, PullRequestStatus } from "../../shared/types.ts";

// A fix may start directly on a PR without a preceding Workgraph review.
// Keep that starting revision even if the GitHub poller sees a newer push.
export function projectPullHead(i: Issue) {
  const m = i.metadata;
  const head =
    m.workgraphd_delivery_commit ||
    m.workgraphd_review_head ||
    m.workgraph_start_commit;
  return typeof head === "string" ? head : undefined;
}

// Keep the revision reviewed by Pi separate from GitHub's current head.
// A cached observation is never authorization to merge a different commit.
export function linkedPull(
  url: string,
  headSha?: string,
  status?: PullRequestStatus,
) {
  const seen =
    status?.url.toLowerCase() === url.toLowerCase() ? status : undefined;
  return {
    ...seen,
    url,
    state: seen?.state ?? "UNKNOWN",
    headSha,
    changed:
      !!(headSha && seen?.githubHead && seen.githubHead !== headSha) ||
      undefined,
  };
}

export function pullSummary(pr: ReturnType<typeof linkedPull> | undefined) {
  if (!pr || pr.state === "UNKNOWN") return "";
  if (pr.state === "MERGED") return "Merged on GitHub.";
  if (pr.state === "CLOSED") return "Closed without merging.";
  const facts: string[] = [];
  if (pr.changed) facts.push("new commits since " + pr.headSha!.slice(0, 7));
  if (pr.draft) facts.push("draft");
  if (pr.mergeState === "DIRTY") facts.push("merge conflicts");
  if (pr.mergeState === "BEHIND") facts.push("behind base");
  if (pr.reviewDecision === "CHANGES_REQUESTED")
    facts.push("changes requested");
  if (pr.reviewDecision === "REVIEW_REQUIRED") facts.push("approval required");
  if (pr.reviewDecision === "APPROVED") facts.push("approved");
  if (pr.checks && pr.checks !== "none")
    facts.push(
      pr.checks === "failing" && pr.checksFailed
        ? pr.checksFailed +
            (pr.checksFailed === 1 ? " failing check" : " failing checks")
        : "checks " + pr.checks,
    );
  return facts.length ? "GitHub · " + facts.join(" · ") : "Open on GitHub.";
}
