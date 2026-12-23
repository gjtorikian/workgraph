import { execFile } from "node:child_process";
import { promisify } from "node:util";
import type { Issue } from "../../shared/types.ts";
import {
  issuePullRequest,
  parsePullRequestUrl,
} from "../../shared/pullRequest.ts";
import { openPulls, viewerCanWrite } from "../github.ts";
import { HttpError } from "../httpError.ts";
import { atomic, patchIssue } from "../store.ts";
import { uiActor } from "../workgraph.ts";
import {
  destination,
  deliveryEvidence,
  git,
  prepareCommit,
  sha,
  signsCommits,
  verifiedTree,
  type DeliverySource,
} from "./delivery.ts";
import { draftCommit } from "./deliveryDraft.ts";
import { hash, type Receipt } from "./journal.ts";
import type { View } from "./view.ts";

const exec = promisify(execFile);
function stop(message: string): never {
  throw new HttpError(409, message);
}

export type PushTarget = {
  projectId: string;
  issueId: string;
  url: string;
  headSha: string;
  headRepository?: string;
  branch?: string;
  base?: string;
  binding?: string;
  commit?: string;
};

// Capture the operator's choice without contacting GitHub. Older cards
// sometimes have only the reviewed commit and PR URL. The host resolves
// missing details at delivery and checks the full target again before push.
export function pushTarget(
  projectId: string,
  issueId: string,
  url: string,
  headSha: string,
  observed?: {
    headRepository?: string;
    headBranch?: string;
    baseBranch?: string;
  },
): PushTarget {
  return {
    projectId,
    issueId,
    url,
    headSha,
    headRepository: observed?.headRepository || undefined,
    branch: observed?.headBranch || undefined,
    base: observed?.baseBranch || undefined,
  };
}

export function projectPushTarget(
  projectId: string,
  i: Issue,
  reviewed?: string,
) {
  const link = issuePullRequest(i);
  const head =
    reviewed ||
    i.metadata.workgraphd_delivery_commit ||
    i.metadata.workgraphd_review_head ||
    i.pullRequest?.githubHead;
  if (link && sha(head))
    return pushTarget(projectId, i.id, link.url, head, i.pullRequest);
}

async function resolvePushTarget(source: DeliverySource, pin: PushTarget) {
  const { repo } = destination(source);
  const link = parsePullRequestUrl(pin.url);
  if (!link || link.repository.toLowerCase() !== repo.toLowerCase())
    stop("Linked PR belongs to a different repository. Nothing pushed.");
  const cwd = source.source;
  const [pr] = await openPulls(cwd, repo, link.url, undefined, true).catch(() =>
    stop("Could not read the PR on GitHub. Check access and retry the push."),
  );
  if (!pr) stop("The linked PR is no longer open. Nothing pushed.");
  if (!pr.headRepository || !pr.baseBranch)
    stop(
      "GitHub did not identify the PR's head repository or base. Nothing pushed.",
    );
  const { headRepository, headBranch: branch, baseBranch: base } = pr;
  const fork = headRepository.toLowerCase() !== repo.toLowerCase();
  // Before fork support, every grant with a branch was for origin only.
  const expectedRepo = pin.headRepository ?? (pin.branch ? repo : undefined);
  if (
    pin.headSha !== pr.headSha ||
    (expectedRepo &&
      expectedRepo.toLowerCase() !== headRepository.toLowerCase()) ||
    (pin.branch && pin.branch !== branch) ||
    (pin.base && pin.base !== base)
  )
    stop(
      "PR repository, branch or head changed. Inspect the new revision. Nothing pushed.",
    );
  if (
    !branch ||
    branch.startsWith("-") ||
    branch === base ||
    /^(?:main|master|HEAD)$/.test(branch)
  )
    stop("Cannot update a base branch. Nothing pushed.");
  git(cwd, "check-ref-format", "refs/heads/" + branch);
  return {
    pin: { ...pin, headRepository, branch, base },
    repo,
    fork,
    maintainerCanModify: pr.maintainerCanModify,
  };
}

// Only GitHub's structured PR fields can name a fork. Keep the transport
// of the validated origin and never change or add a remote in the checkout.
function pushRemote(source: DeliverySource, headRepository: string) {
  const { repo, remote } = destination(source);
  if (repo.toLowerCase() === headRepository.toLowerCase()) return remote;
  const prefix = remote.startsWith("git@")
    ? "git@github.com:"
    : remote.startsWith("ssh:")
      ? "ssh://git@github.com/"
      : "https://github.com/";
  const url = prefix + headRepository + ".git";
  // A checkout's URL rewrites must not redirect a fork push.
  const redirected = git(source.cwd, "config", "--null", "--list")
    .split("\0")
    .some((entry) => {
      const [key, prefix] = entry.split("\n");
      return (
        (/^url\..*\.(?:pushinsteadof|insteadof)$/i.test(key!) &&
          prefix !== undefined &&
          url.startsWith(prefix)) ||
        key === "remote." + url + ".url" ||
        key === "remote." + url + ".pushurl"
      );
    });
  if (redirected)
    stop(
      "Git redirects the fork destination. Check Git URL settings. Nothing pushed.",
    );
  return url;
}

async function checkForkAccess(
  cwd: string,
  target: Awaited<ReturnType<typeof resolvePushTarget>>,
) {
  if (!target.fork) return;
  const fork = target.pin.headRepository;
  try {
    if (target.maintainerCanModify && (await viewerCanWrite(cwd, target.repo)))
      return;
    if (await viewerCanWrite(cwd, fork)) return;
  } catch {
    stop(
      "Could not verify write access to " +
        fork +
        ". Check GitHub access and retry the push.",
    );
  }
  stop(
    "Cannot push to " +
      fork +
      ". " +
      (target.maintainerCanModify
        ? "GitHub did not report write access to the fork or upstream repository."
        : "Ask the author to allow maintainer edits or grant write access to the fork."),
  );
}

// An issue can reference a receipt but cannot grant itself permission to
// push. A new request, halt, recreation, or different PR invalidates the grant.
function binding(i: Issue) {
  const m = i.metadata;
  return hash(
    i.createdAt,
    i.description,
    m.workgraph_followup_at,
    m.workgraph_halted_at,
  );
}

export function queuePush(i: Issue, r: Receipt, target: PushTarget) {
  r.pushTarget = { ...target, binding: binding(i) };
  r.summary =
    "Push queued for " +
    target.url +
    " after checks and independent review. The PR head must stay at " +
    target.headSha.slice(0, 7) +
    ".";
  r.results.push({
    projectId: target.projectId,
    issueId: i.id,
    outcome: "push-queued",
  });
}

export function pushReceipt(v: View, p: string, i: Issue) {
  const id = i.metadata.workgraphd_push_request;
  if (typeof id !== "string" || !id) return;
  const receipt = v.journal.receipt(id)?.body;
  const pin = receipt?.pushTarget;
  if (
    receipt?.hostId === v.hostId &&
    pin?.projectId === p &&
    pin.issueId === i.id &&
    pin.url === issuePullRequest(i)?.url &&
    pin.binding === binding(i)
  )
    return receipt;
}

function isAncestor(cwd: string, base: string, tip: string) {
  try {
    git(cwd, "merge-base", "--is-ancestor", base, tip);
    return true;
  } catch {
    return false;
  }
}

// The result snapshot is an internal commit whose parent was the checkout
// HEAD at verification. Never publish the snapshot itself or read live edits.
async function reviewedCommit(
  s: DeliverySource,
  pin: PushTarget,
  env: NodeJS.ProcessEnv,
) {
  const { tree, baseCommit } = verifiedTree(s.cwd, s.issue);
  const snapshot = s.issue.metadata.workgraph_result_commit;
  let tip = baseCommit;
  if (sha(snapshot)) {
    if (git(s.cwd, "rev-parse", snapshot + "^{tree}") !== tree)
      stop(
        "The saved snapshot differs from the reviewed tree. Nothing pushed.",
      );
    tip = git(s.cwd, "rev-parse", "--verify", snapshot + "^1");
  }
  if (!sha(tip) || !isAncestor(s.cwd, pin.headSha, tip))
    stop(
      "The approved result was not built on this PR head. Update the checkout and verify it again. Nothing pushed.",
    );
  if (git(s.cwd, "rev-parse", pin.headSha + "^{tree}") === tree)
    return pin.headSha;
  if (
    s.cwd === s.source &&
    tip !== pin.headSha &&
    git(s.cwd, "rev-parse", tip + "^{tree}") === tree
  ) {
    // Retain a completed commit chain where possible. When signing is required,
    // collapse unsigned worker commits into one signed, reviewed change.
    const range = git(
      s.cwd,
      "rev-list",
      "--max-count=51",
      pin.headSha + ".." + tip,
    ).split("\n");
    if (
      !signsCommits(s.source) ||
      (range.length <= 50 &&
        range.every((id) =>
          /^gpgsig(?:-sha256)? /m.test(
            git(s.cwd, "cat-file", "commit", id).split("\n\n", 1)[0]!,
          ),
        ))
    )
      return tip;
  }
  const commitMessage = await draftCommit(
    s.step,
    deliveryEvidence(s, pin.headSha, tree),
    { journal: s.journal, target: s.target, role: "commit-draft" },
  );
  return prepareCommit(
    s,
    {
      baseCommit: pin.headSha,
      tree,
      commitMessage,
    },
    env,
  );
}

export async function pushVerified(
  v: View,
  r: Receipt,
  pin: PushTarget,
  guard: () => Issue,
  external: () => void,
) {
  const { projectId: p, issueId: id } = pin;
  const source = v.deliverySource(p, id);
  const { commit, issue } = await pushTree(
    v.journal,
    r,
    pin,
    source,
    guard,
    external,
  );
  atomic(source.cwd, () => {
    // GitHub may have reported our own write before the local transaction.
    const next = v.raw(p, id);
    if (
      next.metadata.workgraph_workflow_run_id !==
        issue.metadata.workgraph_workflow_run_id ||
      issuePullRequest(next)?.url !== pin.url ||
      verifiedTree(source.cwd, next).tree !==
        issue.metadata.workgraph_accepted_tree
    )
      stop("The issue changed during delivery. Inspect " + pin.url + ".");
    patchIssue(
      source.cwd,
      id,
      {
        metadata: {
          workgraph_delivery: "published",
          workgraphd_delivery_url: pin.url,
          workgraphd_delivery_commit: commit,
          workgraphd_command: r.commandId,
          workgraphd_push_request: "",
        },
      },
      uiActor(),
    );
  });
  recordPush(r, pin, commit);
}

export async function pushTree(
  journal: View["journal"],
  r: Receipt,
  request: PushTarget,
  source: DeliverySource,
  guard: () => Issue,
  external: () => void,
) {
  verifiedTree(source.cwd, guard());
  const target = await resolvePushTarget(source, request);
  const { pin } = target;
  await checkForkAccess(source.source, target);
  const remote = pushRemote(source, pin.headRepository);
  const opts = {
    cwd: source.cwd,
    timeout: 45000,
    killSignal: "SIGKILL" as const,
    env: {
      ...process.env,
      GIT_TERMINAL_PROMPT: "0",
      GH_PROMPT_DISABLED: "1",
      GIT_NO_REPLACE_OBJECTS: "1",
    },
  };
  const ref = "refs/heads/" + pin.branch;
  const commit = await reviewedCommit(source, pin, opts.env);
  const fresh = await resolvePushTarget(source, pin);
  if (fresh.maintainerCanModify !== target.maintainerCanModify)
    await checkForkAccess(source.source, fresh);
  const refs = await exec(
    "git",
    ["ls-remote", "--symref", remote, "HEAD", ref],
    opts,
  ).catch(() => stop("Could not check the GitHub branch. Nothing pushed."));
  const lines = refs.stdout.trimEnd().split("\n");
  const defaultRef = lines.find(
    (x) => x.startsWith("ref: refs/heads/") && x.endsWith("\tHEAD"),
  );
  if (
    !defaultRef ||
    defaultRef === "ref: " + ref + "\tHEAD" ||
    !lines.includes(pin.headSha + "\t" + ref)
  )
    stop("Branch changed or is the default branch. Nothing pushed.");
  const issue = guard();
  if (
    pushRemote(source, pin.headRepository) !== remote ||
    verifiedTree(source.cwd, issue).tree !==
      git(source.cwd, "rev-parse", commit + "^{tree}") ||
    !isAncestor(source.cwd, pin.headSha, commit)
  )
    stop("Push target or reviewed change no longer matches. Nothing pushed.");
  if (commit !== pin.headSha) {
    // The ancestry proof guarantees fast-forward. The exact lease also
    // prevents recreating a deleted branch or pushing after a rewind.
    journal.pinPush(r, { ...pin, commit });
    external();
    try {
      await exec(
        "git",
        [
          "push",
          "--no-follow-tags",
          "--recurse-submodules=no",
          "--force-with-lease=" + ref + ":" + pin.headSha,
          remote,
          commit + ":" + ref,
        ],
        opts,
      );
    } catch {
      throw new HttpError(
        503,
        "Could not confirm the push of " +
          commit.slice(0, 7) +
          " to " +
          pin.url +
          ". Check the branch before retrying.",
      );
    }
  }
  return { commit, issue };
}

export function recordPush(r: Receipt, pin: PushTarget, commit: string) {
  r.summary =
    (commit === pin.headSha ? "Already current at " : "Pushed ") +
    commit.slice(0, 7) +
    " · " +
    pin.url;
  r.results.push({
    projectId: pin.projectId,
    issueId: pin.issueId,
    outcome: commit === pin.headSha ? "up-to-date" : "pushed",
  });
}
