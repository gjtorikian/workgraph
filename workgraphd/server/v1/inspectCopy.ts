import { fetchReviewHead } from "./reviewHead.ts";
import fs from "node:fs";
import path from "node:path";
import { randomUUID } from "node:crypto";
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const exec = promisify(execFile);

export function inspectRoot(id: string) {
  return path.join(process.env.WORKGRAPHD_STATE_DIR!, "tasks", id, "copy");
}

// Make a private copy of the committed state of a checkout. A read-only task
// with a shell runs in this copy, so its commands cannot change the files of
// the operator. Files that are not committed are not in the copy. The copy
// has no remote. A later request on the same task uses the same copy and thus
// the same commit.
export async function inspectCopy(
  source: string | undefined,
  dest: string,
  pull?: { remote: string; ref: string; head: string },
) {
  const parent = path.dirname(dest);
  fs.mkdirSync(parent, { recursive: true, mode: 0o700 });
  async function git(...args: string[]) {
    const { stdout } = await exec(
      "git",
      ["--no-replace-objects", "-c", "core.hooksPath=/dev/null", ...args],
      {
        cwd: parent,
        timeout: 120000,
        env: {
          ...process.env,
          GIT_TERMINAL_PROMPT: "0",
          GIT_ALLOW_PROTOCOL: "file",
        },
      },
    );
    return stdout.trimEnd();
  }
  // Never run host Git inside a copy after the shell has had access.
  // Keep our record of the original revision outside the writable tree.
  const marker = path.join(parent, "inspection-commit");
  if (fs.existsSync(dest)) {
    if (fs.existsSync(marker)) {
      return {
        dir: dest,
        commit: fs.readFileSync(marker, "utf8") || undefined,
      };
    }
    // Older copies could have hard links into the source object store.
    // Preserve their contents separately and start with independent files.
    fs.renameSync(dest, path.join(parent, "legacy-copy-" + randomUUID()));
  }
  const stage = fs.mkdtempSync(path.join(parent, "preparing-"));
  try {
    let commit: string | undefined;
    if (source) {
      commit = await git(
        "-C",
        source,
        "rev-parse",
        "--verify",
        "HEAD^{commit}",
      );
      await git(
        "clone",
        "--no-local",
        "--quiet",
        "--no-checkout",
        "--no-tags",
        "--",
        source,
        stage,
      );
      await git("-C", stage, "remote", "remove", "origin");
      if (pull) await fetchReviewHead(source, stage, pull, pull.head);
      await git("-C", stage, "checkout", "--quiet", "--detach", commit);
    }
    fs.writeFileSync(marker, commit ?? "", { mode: 0o600 });
    fs.renameSync(stage, dest);
    return { dir: dest, commit };
  } finally {
    fs.rmSync(stage, { recursive: true, force: true });
  }
}

// An archived card keeps its history, not its copy. Give the copy a different
// name first, so that a new request never starts in a directory that is
// partly removed.
export function removeInspectCopy(id: string) {
  const dest = inspectRoot(id);
  if (!fs.existsSync(dest)) return;
  const gone = path.join(path.dirname(dest), "removing-" + randomUUID());
  try {
    fs.renameSync(dest, gone);
  } catch {
    return;
  }
  void fs.promises.rm(gone, { recursive: true, force: true }).catch(() => {});
}
