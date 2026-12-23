import fs from "node:fs";
import path from "node:path";
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const exec = promisify(execFile);

export function reviewHeadRoot(id: string) {
  return path.join(process.env.WORKGRAPHD_STATE_DIR!, "tasks", id, "source");
}

// A review reads committed files through Git objects. When the checkout of
// the operator does not have the PR head, get the head into a private clone.
// The clone has no working tree and no remote, and the checkout does not
// change. A ref keeps the fetched commit, so that Git does not remove it.
// Each failure gives false: the review then reads the PR base, as it did
// before.
export async function fetchReviewHead(
  checkout: string,
  dest: string,
  fetch: { remote: string; ref: string },
  head: string,
) {
  const parent = path.dirname(dest);
  const local = { GIT_ALLOW_PROTOCOL: "file" };
  function git(args: string[], env: NodeJS.ProcessEnv, timeout: number) {
    return exec(
      "git",
      ["--no-replace-objects", "-c", "core.hooksPath=/dev/null", ...args],
      {
        cwd: parent,
        timeout,
        env: { ...process.env, GIT_TERMINAL_PROMPT: "0", ...env },
      },
    );
  }
  const has = (root: string) =>
    git(["-C", root, "cat-file", "-e", head + "^{commit}"], local, 10000).then(
      () => true,
      () => false,
    );
  let stage: string | undefined;
  try {
    fs.mkdirSync(parent, { recursive: true, mode: 0o700 });
    let root = dest;
    // Prepare in a fresh path. Only a complete clone gets the final name.
    if (!fs.existsSync(dest)) {
      root = stage = fs.mkdtempSync(path.join(parent, "preparing-"));
      await git(
        [
          "clone",
          "--local",
          "--quiet",
          "--no-checkout",
          "--no-tags",
          "--",
          checkout,
          stage,
        ],
        local,
        120000,
      );
      await git(["-C", stage, "remote", "remove", "origin"], local, 10000);
    }
    if (!(await has(root)))
      await git(
        [
          "-C",
          root,
          "fetch",
          "--quiet",
          "--no-tags",
          "--no-recurse-submodules",
          "--no-write-fetch-head",
          fetch.remote,
          "+" + fetch.ref + ":refs/workgraph/review-head",
        ],
        {
          GIT_ALLOW_PROTOCOL: process.env.GIT_ALLOW_PROTOCOL ?? "https:ssh",
        },
        120000,
      );
    // A force push can remove the pinned commit from the PR.
    if (!(await has(root))) return false;
    if (stage) {
      fs.renameSync(stage, dest);
      stage = undefined;
    }
    return true;
  } catch {
    return false;
  } finally {
    if (stage) fs.rmSync(stage, { recursive: true, force: true });
  }
}
