import { randomUUID } from "node:crypto";
import { parsePullRequestUrl } from "../../shared/pullRequest.ts";
import {
  approveHead,
  fetchGithubPullRequest,
  greptileScore,
  mergeHead,
  passingChecks,
  postPullComment,
  postPullReview,
  preferredMergeMethod,
  pullWriteRefusal,
  readPullHead,
  requireMergeable,
  type MergeMethod,
} from "../github.ts";
import { HttpError } from "../httpError.ts";
import { clean, hash, type Receipt, type Target } from "./journal.ts";
import {
  checkReviewPatch,
  draftReview,
  reviewPreview,
  type ReviewStep,
} from "./reviewDraft.ts";
import type { View } from "./view.ts";

type Conditions = {
  checks?: true;
  greptile?: number;
  minimumGreptile?: number;
};
type Step = "approve" | "merge" | { comment: string } | ReviewStep;
function reviewStep(step: Step): step is ReviewStep {
  return !!step && typeof step === "object" && "review" in step;
}
function approves(step: Step) {
  return step === "approve" || (reviewStep(step) && step.review === "APPROVE");
}
export type PullPlan = { when: Conditions; steps: Step[] };

// Only this small vocabulary can cross from Pi to the host. In particular,
// no model-supplied repository, URL, SHA, shell command or permission.
export function isPullPlan(value: unknown): value is PullPlan {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const { when, steps } = value as PullPlan;
  if (
    Object.keys(value).length !== 2 ||
    !when ||
    typeof when !== "object" ||
    Array.isArray(when) ||
    !Array.isArray(steps) ||
    !steps.length ||
    steps.length > 3
  )
    return false;
  for (const [k, v] of Object.entries(when)) {
    if (k === "checks" && v === true) continue;
    if (
      (k === "greptile" || k === "minimumGreptile") &&
      typeof v === "number" &&
      Number.isInteger(v) &&
      v >= 0 &&
      v <= 5
    )
      continue;
    return false;
  }
  if (when.greptile !== undefined && when.minimumGreptile !== undefined)
    return false;
  const seen = new Set<string>();
  for (const step of steps) {
    let kind: string;
    if (reviewStep(step)) {
      if (
        Object.keys(step).length !== 2 ||
        typeof step.inline !== "boolean" ||
        !["APPROVE", "COMMENT", "REQUEST_CHANGES"].includes(step.review) ||
        seen.has("merge") ||
        steps.includes("approve") ||
        (step.review === "REQUEST_CHANGES" && steps.includes("merge"))
      )
        return false;
      kind = "review";
    } else if (step === "approve" || step === "merge") {
      if (step === "approve" && seen.has("merge")) return false;
      kind = step;
    } else {
      if (
        !step ||
        typeof step !== "object" ||
        Object.keys(step).length !== 1 ||
        typeof step.comment !== "string" ||
        !step.comment.trim() ||
        clean(step.comment, 4000) !== step.comment
      )
        return false;
      kind = "comment";
    }
    if (seen.has(kind)) return false;
    seen.add(kind);
  }
  return true;
}

export type Proposal = {
  id: string;
  url: string;
  headSha: string;
  confirmation: string;
};
type Source = { repo: string; url: string; headSha: string };
type Pending = {
  binding: string;
  expires: number;
  plan: PullPlan;
  method?: MergeMethod;
  requestedApproval: boolean;
  draft?: Awaited<ReturnType<typeof draftReview>>;
};

async function inspect(
  source: Source,
  plan: PullPlan,
  beforeApproval: boolean,
) {
  const { repo, url, headSha } = source;
  const { when, steps } = plan;
  const [pr, score] = await Promise.all([
    readPullHead(
      repo,
      url,
      headSha,
      steps.every((step) => typeof step === "object"),
    ),
    when.greptile !== undefined || when.minimumGreptile !== undefined
      ? greptileScore(repo, url, headSha)
      : undefined,
  ]);
  const evidence: string[] = [];
  if (score !== undefined) {
    const required =
      (when.greptile !== undefined
        ? "exactly " + when.greptile
        : "at least " + when.minimumGreptile) + "/5";
    if (
      when.greptile !== undefined
        ? score !== when.greptile
        : score < when.minimumGreptile!
    )
      throw new HttpError(
        409,
        "Greptile scored " + score + "/5. You requested " + required + ".",
      );
    evidence.push("Greptile " + score + "/5 (require " + required + ")");
  }
  if (when.checks)
    evidence.push("All GitHub checks passing (" + passingChecks(pr) + ")");
  if (steps.includes("merge")) requireMergeable(pr, beforeApproval);
  return { decision: pr.reviewDecision, evidence };
}

// One short-lived preview, bound to the exact card, original request and
// visible text. Confirmation never asks the model to reconstruct the plan.
export class PullActions {
  private pending = new Map<string, Pending>();
  constructor(
    private view: View,
    private source: (target: Target) => Source,
  ) {}

  async preview(
    target: Target,
    instructions: string,
    requested: PullPlan,
  ): Promise<Proposal> {
    const source = this.source(target);
    const { url, headSha, repo } = source;
    const { when } = requested;
    const steps = [...requested.steps];
    for (const step of steps) {
      if (
        typeof step === "object" &&
        "comment" in step &&
        !instructions.includes(step.comment)
      )
        throw new HttpError(
          409,
          "Give the exact text to post, or ask for a private draft.",
        );
    }
    const { decision, evidence } = await inspect(source, requested, true);
    const review = steps.find(reviewStep);
    const draft = review
      ? await draftReview(this.view, target, source, instructions, review)
      : undefined;
    if (draft) await inspect(source, requested, true);
    let method: MergeMethod | undefined;
    if (steps.includes("merge")) {
      method = await preferredMergeMethod(
        repo,
        parsePullRequestUrl(url)!.repository,
      );
      if (decision === "REVIEW_REQUIRED" && !steps.some(approves))
        steps.splice(steps.indexOf("merge"), 0, "approve");
    }
    if (hash(this.source(target)) !== hash(source))
      throw new HttpError(409, "PR changed. Preview again.");
    const lines = steps.map((step, index) => {
      const text =
        step === "approve"
          ? "Approve if still needed"
          : step === "merge"
            ? "Merge using " + method
            : reviewStep(step)
              ? reviewPreview(draft!.review)
              : "Post comment " + JSON.stringify(step.comment);
      return index + 1 + ". " + text;
    });
    const proposal = {
      id: randomUUID(),
      url,
      headSha,
      confirmation: [...evidence, ...lines].join("\n"),
    };
    if (proposal.confirmation.length > 100000)
      throw new HttpError(
        409,
        "The review is too long to preview in full. Select fewer findings.",
      );
    if (this.pending.size >= 128)
      this.pending.delete(this.pending.keys().next().value!);
    this.pending.set(proposal.id, {
      binding: hash(target, instructions, source, proposal),
      expires: Date.now() + 10 * 60_000,
      plan: { when, steps },
      draft,
      requestedApproval: requested.steps.includes("approve"),
      method,
    });
    return proposal;
  }

  async execute(
    target: Target,
    instructions: string,
    proposal: Proposal,
    receipt: Receipt,
    external: (pending: boolean) => void,
  ) {
    const entry = this.pending.get(proposal.id);
    const guard = () => {
      const source = this.source(target);
      if (
        !entry ||
        entry.expires < Date.now() ||
        entry.binding !== hash(target, instructions, source, proposal)
      )
        throw new HttpError(
          409,
          "PR preview changed or expired. Preview again.",
        );
      return source;
    };
    const source = guard();
    this.pending.delete(proposal.id);
    const { repo, url, headSha } = source;
    const { plan, method, requestedApproval, draft } = entry!;
    const { projectId, issueId } = target;
    const ref = parsePullRequestUrl(url)!;
    const api = "repos/" + ref.repository + "/pulls/" + url.split("/").at(-1);
    const v = this.view;
    if (draft) await checkReviewPatch(source, draft);
    let merged = false;
    try {
      for (const [index, step] of plan.steps.entries()) {
        // Once our SHA-bound PUT succeeds, a trailing comment depends on
        // that success. The PR is now merged and no longer an open head.
        if (!merged) {
          const { decision } = await inspect(
            source,
            plan,
            plan.steps.slice(index).some(approves),
          );
          guard();
          if (
            step === "approve" &&
            (decision === "APPROVED" ||
              (!requestedApproval && decision !== "REVIEW_REQUIRED"))
          )
            continue;
        }
        // Only an uncertain merge can be reconciled as a merge. Never
        // clear an uncertain comment just because the PR was merged.
        if (step === "merge")
          receipt.mergeTarget = { projectId, issueId, url, headSha };
        else delete receipt.mergeTarget;
        v.journal.checkpointReceipt(receipt);
        external(true);
        let outcome: string;
        let sourceRef = url;
        try {
          if (step === "approve") {
            await approveHead(repo, api, headSha);
            outcome = "approved";
          } else if (step === "merge") {
            await mergeHead(repo, api, headSha, method!);
            merged = true;
            outcome = "merged";
          } else if (reviewStep(step)) {
            sourceRef = await postPullReview(repo, url, headSha, draft!.review);
            outcome = {
              APPROVE: "approved",
              COMMENT: "review-commented",
              REQUEST_CHANGES: "changes-requested",
            }[step.review];
          } else {
            sourceRef = await postPullComment(repo, url, step.comment);
            outcome = "commented";
          }
        } catch (error) {
          const what =
            step === "approve"
              ? "approval"
              : step === "merge"
                ? "merge"
                : reviewStep(step)
                  ? "review"
                  : "comment";
          const refusal = pullWriteRefusal(error);
          if (refusal) {
            external(false);
            throw new HttpError(
              409,
              "GitHub rejected the " + what + ". " + refusal,
            );
          }
          throw new HttpError(
            502,
            "Could not confirm the " +
              what +
              ". Check GitHub before retrying. No further steps ran.",
          );
        }
        external(false);
        receipt.results.push({ projectId, issueId, outcome, sourceRef });
        v.journal.checkpointReceipt(receipt);
      }
      receipt.summary =
        receipt.results.map((r) => r.outcome).join(", ") ||
        "Already approved on GitHub.";
    } finally {
      if (receipt.results.length) {
        try {
          await v.cache.save([await fetchGithubPullRequest(repo, url)]);
          v.store.pullRequestsChanged(projectId);
        } catch {
          receipt.warnings.push("Could not refresh PR status. Check GitHub.");
        }
      }
    }
  }
}
