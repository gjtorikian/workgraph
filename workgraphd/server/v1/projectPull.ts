import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { parsePullRequestUrl } from "../../shared/pullRequest.ts";
import { headFor } from "../github.ts";
import { HttpError } from "../httpError.ts";
import { reviewContext } from "../review-source-extension.ts";
import { fetchRemote, sha } from "./delivery.ts";
import { repository } from "./projects.ts";

const exec = promisify(execFile);

// pi-workgraph creates a fresh worktree from workgraph_start_commit. Make
// the object available before the issue is ready, without moving any ref in
// the operator's checkout or counting earlier PR changes as worker edits.
export async function projectPullStart(
  root: string,
  url: string,
  reviewed?: string,
) {
  const pr = parsePullRequestUrl(url);
  const matches = () =>
    pr && repository(root)?.toLowerCase() === pr.repository.toLowerCase();
  if (!pr || !matches())
    throw new HttpError(409, "The PR does not match this project's origin.");
  const head = reviewed ?? (await headFor(root, pr.url));
  if (!sha(head) || !matches())
    throw new HttpError(
      409,
      "PR or repository changed. Refresh before editing.",
    );
  const available = () =>
    reviewContext(root, head, undefined, { kind: "head", commit: head });
  if (!available()) {
    const remote = fetchRemote(root);
    try {
      await exec(
        "git",
        [
          "--no-replace-objects",
          "-c",
          "core.hooksPath=/dev/null",
          "fetch",
          "--quiet",
          "--no-tags",
          "--no-recurse-submodules",
          "--no-write-fetch-head",
          "--no-auto-maintenance",
          "--refmap=",
          "--",
          remote,
          "refs/pull/" + pr.url.split("/").at(-1) + "/head",
        ],
        {
          cwd: root,
          timeout: 20_000,
          env: {
            ...process.env,
            GIT_TERMINAL_PROMPT: "0",
            GIT_ALLOW_PROTOCOL: process.env.GIT_ALLOW_PROTOCOL ?? "https:ssh",
          },
        },
      );
    } catch {
      throw new HttpError(
        409,
        "Cannot fetch " +
          pr.label +
          " from the project's origin. Check Git access and retry.",
      );
    }
    if (!matches() || !available())
      throw new HttpError(
        409,
        "The requested PR commit is no longer available. Refresh before editing.",
      );
  }
  return head;
}
