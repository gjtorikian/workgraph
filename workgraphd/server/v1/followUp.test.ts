import { beforeEach, expect, it, vi } from "vitest";
import { FollowUps, parseIntent } from "./followUp.ts";
import { linkedPull, pullSummary } from "./pulls.ts";
import { askPi } from "./taskPlan.ts";
import type { View } from "./view.ts";

vi.mock("./taskPlan.ts", () => ({
  TASKS: "tasks",
  askPi: vi.fn(),
  PLANNER_TIMEOUT_MS: 60000,
}));
vi.mock("../oneShot.ts", () => ({
  tierModelArgs: async () => ["--model", model],
}));
vi.mock("../assistant.ts", () => ({
  assistantStep: async () => ({ extra: profile }),
  guidance: () => "",
}));

const target = { projectId: "tasks", issueId: "test", version: "v1" };
const url = "https://github.com/example/repo/pull/17";
const instructions = "What do those findings mean?";
const answer = JSON.stringify({
  intent: "reply",
  answer: "The test is missing.",
});
let model: string, profile: string;
beforeEach(() => {
  model = "default";
  profile = "";
  vi.mocked(askPi).mockReset().mockResolvedValue(answer);
});

function fixture() {
  const card = {
    target: { ...target },
    actions: ["follow-up", "review-again"],
    title: "Review",
    attention: { kind: "delivered", summary: "Missing a test." },
    pullRequest: linkedPull(url, "abc"),
    displayState: "ready",
  };
  const turns = [{ result: "Missing a test." }];
  const discussion: { question: string; answer: string }[] = [];
  const view = {
    active: true,
    hostId: "test",
    journal: { metadataOnly: new Set(), discussion: () => discussion },
    tasks: {
      followUpContext: () => ({
        card,
        repo: "repo",
        review: true,
        mode: "inspect",
        previous: turns,
        canDraftComment: true,
        hasCommentDraft: false,
      }),
    },
  };
  const planner = new FollowUps(view as unknown as View);
  const plan = () => planner.plan(target, instructions);
  function refresh(githubHead = "abc", state: "OPEN" | "CLOSED" = "OPEN") {
    card.pullRequest = linkedPull(url, "abc", {
      url,
      state,
      githubHead,
      checkedAt: new Date().toISOString(),
      mergedAt: null,
      checks: "passing",
    });
    card.attention.summary = pullSummary(card.pullRequest);
  }
  return { plan, refresh, card, discussion, turns, planner };
}

it("shares a pending and completed follow-up across a GitHub status refresh", async () => {
  const { plan, refresh } = fixture();
  let finish!: (value: string) => void;
  vi.mocked(askPi).mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const preview = plan();
  await vi.waitFor(() => expect(askPi).toHaveBeenCalledTimes(1));
  refresh();
  const submission = plan();
  finish(answer);
  expect(await submission).toEqual(await preview);
  await plan();
  expect(askPi).toHaveBeenCalledTimes(1);
});

it("replans when the PR, saved evidence, conversation, model or profile changes", async () => {
  const { plan, refresh, card, discussion, turns, planner } = fixture();
  await plan();
  refresh("def");
  await plan();
  refresh("ghi");
  await plan();
  refresh("ghi", "CLOSED");
  await plan();
  turns.push({ result: "More detail." });
  await plan();
  discussion.push({ question: "Which test?", answer: "The parser." });
  await plan();
  model = "changed";
  await plan();
  profile = "new preference";
  await plan();
  await planner.plan(target, "Please explain more.");
  expect(askPi).toHaveBeenCalledTimes(9);
  card.target.version = "v2";
  await expect(plan()).rejects.toMatchObject({ status: 409 });
});

it("evicts a failed follow-up so a retry can succeed", async () => {
  const { plan } = fixture();
  vi.mocked(askPi).mockRejectedValueOnce(Error());
  await expect(plan()).rejects.toMatchObject({ status: 503 });
  expect((await plan()).intent).toBe("reply");
  expect(askPi).toHaveBeenCalledTimes(2);
});

it("rejects a changed head while the planner is answering", async () => {
  const { plan, refresh } = fixture();
  vi.mocked(askPi).mockImplementationOnce(async () => {
    refresh("moved");
    return answer;
  });
  await expect(plan()).rejects.toMatchObject({ status: 409 });
});

it("separates work from a proposed push and rejects model-supplied targets", async () => {
  const { planner } = fixture();
  const text =
    "Check the medium finding against ~/other, fix if needed, fix the low issues and push to this branch.";
  vi.mocked(askPi).mockResolvedValueOnce(
    JSON.stringify({ intent: "work", delivery: "push" }),
  );
  expect((await planner.plan(target, text)).intent).toBe("edit-push");
  expect(vi.mocked(askPi).mock.calls[0]![0]).toContain(text);
  for (const extra of [
    { branch: "wrong" },
    { url },
    { headSha: "a".repeat(40) },
    { answer: "yes" },
  ])
    expect(() =>
      parseIntent(
        JSON.stringify({ intent: "work", delivery: "push", ...extra }),
      ),
    ).toThrow();
});

it("preserves an ordered PR plan and rejects invented actions, conditions and permissions", () => {
  const plan = {
    when: { checks: true, greptile: 5 },
    steps: ["merge", { comment: "thanks!" }],
  };
  const parse = (plan: unknown) =>
    parseIntent(JSON.stringify({ intent: "pr-actions", plan }));
  expect(parse(plan).plan).toEqual(plan);
  expect(
    parse({ when: { minimumGreptile: 4 }, steps: ["approve"] }).plan?.steps,
  ).toEqual(["approve"]);
  for (const invalid of [
    { ...plan, url },
    { ...plan, confirmed: true },
    { ...plan, headSha: "a".repeat(40) },
    { ...plan, when: { checks: false } },
    { ...plan, when: { greptile: 6 } },
    { ...plan, when: { ci: "green" } },
    { ...plan, when: { greptile: 4, minimumGreptile: 4 } },
    ...[
      [],
      ["merge", "approve"],
      ["merge", "merge"],
      ["push"],
      [{ comment: "" }],
      [{ comment: "ok", url }],
      [{ comment: "\u001b[2Jhidden" }],
    ].map((steps) => ({ ...plan, steps })),
  ])
    expect(() => parse(invalid)).toThrow();
});
