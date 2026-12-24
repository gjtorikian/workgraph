import { afterEach, expect, it, vi } from "vitest";
import { GhError, setGhRunner, type GhRunner } from "../github.ts";
import { PullActions, type PullPlan } from "./prActions.ts";
import type { View } from "./view.ts";
import type { Receipt } from "./journal.ts";

const target = { projectId: "tasks", issueId: "t-1", version: "v1" };
const url = "https://github.com/example/demo/pull/12";
const headSha = "a".repeat(40);
const instructions = 'Post "thanks!"';
const comment = { comment: "thanks!" };
let restore: GhRunner;
afterEach(() => {
  setGhRunner(restore);
  vi.restoreAllMocks();
});

function fixture() {
  const writes: string[] = [];
  let failure: Error | undefined;
  const pr = {
    url,
    state: "OPEN",
    isDraft: false,
    headRefOid: headSha,
    reviewDecision: "APPROVED",
    mergeStateStatus: "CLEAN",
  };
  restore = setGhRunner(async (_, args) => {
    if (args[0] === "pr") return JSON.stringify(pr);
    if (args[0] === "repo") return '{"squashMergeAllowed":true}';
    writes.push(args.join(" "));
    if (args.includes("PUT")) return '{"merged":true}';
    if (failure) throw failure;
    return JSON.stringify({ html_url: url + "#issuecomment-8" });
  });
  const view = {
    journal: { checkpointReceipt: vi.fn() },
    cache: { save: vi.fn() },
    store: { pullRequestsChanged: vi.fn() },
  } as unknown as View;
  const actions = new PullActions(view, () => ({
    repo: "example",
    url,
    headSha,
  }));
  const receipt: Receipt = {
    hostId: "test",
    commandId: "test",
    state: "pending",
    summary: "",
    results: [],
    warnings: [],
  };
  const pending = vi.fn();
  const preview = async (steps: PullPlan["steps"] = [comment]) => {
    const proposal = await actions.preview(target, instructions, {
      when: {},
      steps,
    });
    return () =>
      actions.execute(target, instructions, proposal, receipt, pending);
  };
  return {
    preview,
    pr,
    writes,
    receipt,
    pending,
    fail: (error: Error) => {
      failure = error;
    },
  };
}

it("requires literal text and a fresh single-use preview, including on a draft PR", async () => {
  const { preview, pr, writes } = fixture();
  pr.isDraft = true;
  await expect(preview([{ comment: "not in the request" }])).rejects.toThrow(
    /exact text/,
  );
  await expect(preview(["merge"])).rejects.toThrow(/ready PR/);
  const expired = await preview();
  vi.spyOn(Date, "now").mockReturnValue(Date.now() + 601000);
  await expect(expired()).rejects.toThrow(/expired/);
  expect(writes).toHaveLength(0);
  const confirm = await preview();
  await confirm();
  await expect(confirm()).rejects.toThrow(/expired/);
  expect(writes).toHaveLength(1);
  expect(writes[0]).toContain("body=thanks!");
});

it("distinguishes a refused write from an uncertain comment after a confirmed merge", async () => {
  const { preview, fail, writes, receipt, pending } = fixture();
  fail(new GhError("Forbidden", [], "gh: Forbidden (HTTP 403)"));
  await expect((await preview([comment, "merge"]))()).rejects.toThrow(
    /GitHub rejected the comment/,
  );
  expect(writes).toHaveLength(1);
  expect(pending).toHaveBeenLastCalledWith(false);
  fail(Error("lost response"));
  const confirm = await preview(["merge", comment]);
  await expect(confirm()).rejects.toThrow(/Could not confirm the comment/);
  expect(receipt.results.map((r) => r.outcome)).toEqual(["merged"]);
  expect(receipt.mergeTarget).toBeUndefined();
  expect(pending).toHaveBeenLastCalledWith(true);
  expect(writes).toHaveLength(3);
});
