import { vi, it, expect } from "vitest";
import {
  batchChoice,
  reviewLinks,
  routeReviews,
  chosenNumbers,
  dependencies,
  instructionsFor,
  listRequest,
} from "./reviewBatch.ts";

import { askPi } from "./taskPlan.ts";
vi.mock("./taskPlan.ts", () => ({
  askPi: vi.fn(),
  PLANNER_TIMEOUT_MS: 180000,
}));
vi.mock("../oneShot.ts", () => ({
  tierModelArgs: async () => ["--model", "team-planner", "--thinking", "max"],
}));
const classify = async (
  request: string,
  intent = "task",
  options: object = {},
) => {
  vi.mocked(askPi).mockResolvedValue(JSON.stringify({ intent, ...options }));
  return routeReviews(request);
};
const url = (n: number) => "https://github.com/example/demo/pull/" + n;
const pr = (
  n: number,
  headBranch: string,
  base = "main",
  headRepository = "example/demo",
) => ({
  url: url(n),
  headSha: "a".repeat(40),
  headRepository,
  headBranch,
  description: { base, title: "example", baseSha: "b".repeat(40) },
});

it("deduplicates targets and keeps shared criteria isolated from a sibling entry", async () => {
  const request =
    "Review two open pull requests\n1. " +
    url(7) +
    " - billing\n2. " +
    url(8) +
    " - logs\nCheck regressions.";
  expect(reviewLinks(request)).toEqual([url(7), url(8)]);
  expect(reviewLinks(url(7) + "\n" + url(8) + "\n" + url(7))).toEqual([
    url(7),
    url(8),
  ]);
  expect(instructionsFor(request, url(7))).toContain("Check regressions.");
  expect(instructionsFor(request, url(7))).not.toMatch(/logs|pull\/8/);
  expect(
    instructionsFor("review " + url(71) + " " + url(7), url(7)),
  ).not.toContain(url(71));
  for (const prefix of [
    "implement",
    "review one open pull request",
    "review this PR",
    "Compare",
  ])
    expect(await classify(prefix + " " + url(1) + " and " + url(2))).toEqual({
      kind: "task",
    });
  expect(await classify("review " + url(1) + " against " + url(2))).toEqual({
    kind: "task",
  });
  await expect(
    classify(
      "Review " + Array.from({ length: 21 }, (_, i) => url(i + 1)).join(" "),
      "review",
    ),
  ).rejects.toThrow("20");
});
it("infers only unambiguous, same-repository dependencies and rejects cycles", () => {
  const parent = pr(1, "topic"),
    child = pr(2, "next", "topic"),
    other = pr(3, "feature");
  expect(dependencies([child, parent, other])).toEqual([
    url(1),
    undefined,
    undefined,
  ]);
  expect(
    dependencies([child, { ...parent, headRepository: "fork/demo" }]),
  ).toEqual([undefined, undefined]);
  expect(dependencies([parent, child, other], true)).toEqual([
    undefined,
    url(1),
    url(2),
  ]);
  expect(() => dependencies([child, parent], true)).toThrow("parent");
  expect(() => dependencies([parent, child, pr(4, "topic")])).toThrow(
    "More than one",
  );
  expect(() => dependencies([child, pr(1, "topic", "next")])).toThrow(
    "Circular",
  );
});

it("reads a review request for the PR list of one repository", async () => {
  const list = "https://github.com/example/demo/pulls";
  for (const text of [
    list,
    list + "/",
    "review " + list,
    "Review " + list + ".",
    "can you review " + list + "?",
    "please review each PR in " + list + " for correctness",
    "re-review all open PRs in <" + list + ">",
    "can you add a task for each PR in " +
      list +
      " and review each for correctness?",
    "create one card per PR in " + list + ", then review them",
    "queue reviews for every PR in " + list,
    "add a review task for each pull request in " + list,
  ])
    expect(listRequest(text), text).toBe("example/demo");
  for (const text of [
    "",
    "review https://github.com/example/demo/pull/7",
    "review " + list + " and https://github.com/example/demo/pull/7",
    "how many PRs in " + list + " need a review?",
    "which PR in " + list + " should I review first?",
    "summarize " + list,
    "list the PRs in " + list + " that I have to review",
    "do not review " + list,
    "fix the lint errors on each PR in " + list,
    "review https://github.com/example/demo/pullsome",
    "review this branch against " + list,
  ])
    expect(await classify(text), text).toEqual({ kind: "task" });
  expect(() =>
    listRequest("review " + list + " and https://github.com/example/api/pulls"),
  ).toThrow("one PR list");
  for (const filtered of [
    list + "?q=is%3Aopen+author%3Aexample",
    list + "/assigned",
  ])
    expect(() => listRequest("review " + filtered), filtered).toThrow(
      "filtered PR list",
    );
  // A PR link in the request keeps the rules for explicit links.
  expect(reviewLinks("review " + list)).toEqual([]);
});
it("reads one PR as a link or as the short reference", async () => {
  const link = "https://github.com/example/demo/pull/7";
  for (const text of [
    link,
    "review " + link,
    "Can you please review " + link + "/files?",
    "example/demo#7",
    "Review example/demo#7",
    "review example/demo #7.",
    "could you review example/demo#7?",
  ])
    expect(await classify(text, "review"), text).toMatchObject({
      kind: "single",
      url: link,
    });
  expect(await classify("review Example/next.js#12", "review")).toMatchObject({
    url: "https://github.com/Example/next.js/pull/12",
  });
  for (const text of [
    "",
    "review #7",
    "review example/demo",
    "review example/demo#0",
    "fix example/demo#7",
    "review example/demo#7 and push",
    "review example/demo#7 and example/demo#8",
    "review " + link + " and " + link + "1",
  ])
    expect(await classify(text), text).toEqual({ kind: "task" });
});
it("reads the short name of a repository as its PR list", async () => {
  for (const text of [
    "review every open PR that is not a release PR in example/demo separately",
    "review every open PR that is not a review PR in example/demo separately",
    "look at all open PRs in example/demo that are not release PRs and review them separately",
    "review all the PRs in example/demo",
    "Review each pull request of example/demo.",
    "can you review the open PRs in example/demo?",
    "please review all example/demo PRs for correctness",
    "review example/demo's open pull requests",
    "queue reviews for every PR in example/demo",
    "review all open PRs in <example/demo>, except 4",
  ])
    expect(listRequest(text), text).toBe("example/demo");
  // The name keeps its letters, also a dot.
  expect(listRequest("review all PRs in Example/next.js.")).toBe(
    "Example/next.js",
  );
  for (const text of [
    // One PR, or no PR words: not a list.
    "review the PR in example/demo",
    "review example/demo",
    "review the changes in src/utils",
    // No word of place and no PR words next to the name.
    "review every PR, yes/no for each",
    // A question, a negation of the review, different work, a comparison.
    "how many open PRs in example/demo need a review?",
    "do not review the open PRs in example/demo",
    "never run reviews for the PRs in example/demo",
    "fix the lint errors on each PR in example/demo",
    "list the open PRs in example/demo",
    "review all PRs in example/demo against example/api",
    // Two names: the host cannot know which one is the list.
    "review all PRs in example/demo and in example/api",
    // A PR link keeps the rules for explicit links.
    "review all PRs in example/demo and https://github.com/example/demo/pull/7",
  ])
    expect(await classify(text), text).toEqual({ kind: "task" });
  // The link has priority, and a name in the same request is only text.
  expect(
    listRequest(
      "review the PRs of example/api in https://github.com/example/demo/pulls",
    ),
  ).toBe("example/demo");
  expect(
    instructionsFor("review all open PRs in example/demo for safety", url(4)),
  ).toContain("one private review for each selected open PR in example/demo");
});
it("recognizes a single checkout only in a request to review a set of PRs", async () => {
  const request = "review all open PRs in ~/workos/cli as separate cards";
  expect(listRequest(request)).toBe("~/workos/cli");

  expect(listRequest("Review every PR in /src/other.name.")).toBe(
    "/src/other.name",
  );
  expect(listRequest('review the open PRs in "~/my projects/tool"')).toBe(
    "~/my projects/tool",
  );
  expect(listRequest("review all '~/my projects/tool' PRs")).toBe(
    "~/my projects/tool",
  );
  expect(instructionsFor(request, url(4))).toContain(
    "one private review for each selected open PR in example/demo. Review this PR only.",
  );
  for (const text of [
    "review a PR in ~/workos/cli",
    "how many PRs in ~/workos/cli need a review?",
    "do not review the open PRs in ~/workos/cli",
    "review all PRs in ~/workos/cli against example/api",
    "review all PRs in ~/one and ~/two",
    "review all PRs in ~/one and in example/api",
    "review all PRs in ~/one and example/api",
    "review all PRs in example/api and ~/one",
    "review all PRs in ~/one and " + url(4),
    "review changes in ~/workos/cli",
    "list the open PRs in ~/workos/cli",
  ])
    expect(await classify(text), text).toEqual({ kind: "task" });
});
it("tells each reviewer of a PR list that the host made the reviews", () => {
  const text = instructionsFor(
    "add a task for each PR in https://github.com/example/demo/pulls and review each for correctness",
    url(4),
  );
  expect(text).toContain(
    "one private review for each selected open PR in example/demo",
  );
  expect(text).toContain("Review this PR only");
  expect(text).toContain("for correctness");
});
it("shows the number of reviews and of PRs left out", () => {
  const item = { url: url(1), headSha: "a".repeat(40), title: "One" };
  const one = batchChoice({
    kind: "review-batch",
    description: "review",
    items: [item],
  });
  expect(one.label).toBe("Review 1 pull request privately");
  expect(one.location).not.toContain("already reviewed");
  const two = batchChoice(
    {
      kind: "review-batch",
      description: "review",
      items: [item, { ...item, url: url(2), after: url(1) }],
    },
    3,
  );
  expect(two.label).toBe("Review 2 pull requests privately");
  expect(two.location).toBe(
    "1 dependency · 3 already reviewed at this commit · paced by CPU and memory · no GitHub posts",
  );
});
it("honors planner list selection and only skips classification on a bare link", async () => {
  const list = "https://github.com/example/demo/pulls";
  for (const text of [
    list,
    "review " + list,
    "Can you review " + list + "?",
    "review all the PRs in " + list,
    "please re-review each open pull request at <" + list + ">.",
    "review every PR of " + list,
  ])
    expect(await classify(text, "review", { all: true }), text).toMatchObject({
      kind: "batch",
      all: true,
    });
  for (const text of [
    "review all the PRs in " + list + " (except 189 and 236) as separate tasks",
    "review each PR in " + list + " for correctness",
    "review only the fixes in " + list,
    "review " + list + " but not the release PR",
    "add a task for each PR in " + list + " and review each",
  ])
    expect(await classify(text, "review", { all: false }), text).toMatchObject({
      kind: "batch",
      all: false,
    });
});
it("accepts a selection only when each number is an open PR", () => {
  const open = [189, 236, 237];
  expect(chosenNumbers({ numbers: [237, 189] }, open)).toEqual([237, 189]);
  expect(chosenNumbers({ numbers: [] }, open)).toEqual([]);
  for (const answer of [
    { numbers: [238] },
    { numbers: [189, 189] },
    { numbers: ["189"] },
    { numbers: [189.5] },
    { numbers: [189, 236, 237, 189] },
    { numbers: "all" },
    { selected: [189] },
    [189],
    "189",
    null,
  ])
    expect(chosenNumbers(answer, open), JSON.stringify(answer)).toBeUndefined();
});
it("names the PRs that the request left out", () => {
  const action = {
    kind: "review-batch" as const,
    description: "review",
    items: [{ url: url(1), headSha: "a".repeat(40), title: "One" }],
  };
  expect(batchChoice(action, 1, [189, 236]).location).toBe(
    "0 dependencies · without #189, #236 · 1 already reviewed at this commit · paced by CPU and memory · no GitHub posts",
  );
  expect(batchChoice(action, 0, [1, 2, 3, 4, 5, 6, 7, 8]).location).toContain(
    "without #1, #2, #3, #4, #5, #6 and 2 more ·",
  );
});

it("uses planner intent with the exact supplied target, never a model-generated URL", async () => {
  const text = "could you look this over " + url(7) + " for example/demo?";
  expect(await classify(text, "review", { focus: true })).toEqual({
    kind: "single",
    url: url(7),
    instructions: text,
  });
  expect(vi.mocked(askPi).mock.calls.at(-1)?.[1]).toEqual([
    "--model",
    "team-planner",
    "--thinking",
    "max",
    "--system-prompt",
    expect.any(String),
  ]);
  expect(await classify(text, "task")).toEqual({ kind: "task" });
  for (const q of [
    "fix " + url(7),
    "review " + url(7) + "/files and push",
    "review example/demo#7 and push",
    "fix example/demo#7",
  ])
    expect(await classify(q, "task")).toEqual({ kind: "task" });
  await expect(classify(text, "review", { url: url(8) })).rejects.toThrow(
    "classify",
  );
});

it("uses planner intent independently of language and word order", async () => {
  const request =
    "Para ~/src/demo, ¿puedes revisar cada solicitud por separado?";
  expect(await classify(request, "review", { all: true })).toEqual({
    kind: "batch",
    all: true,
    sequential: false,
  });
  expect(await classify(request, "task")).toEqual({ kind: "task" });
  expect(
    instructionsFor("example/demo#7 billing\nexample/demo#8 logs", url(7)),
  ).not.toContain("logs");
  vi.mocked(askPi).mockClear();
  expect(await routeReviews(url(7), undefined, false)).toMatchObject({
    kind: "single",
  });
  expect(await routeReviews("review " + url(7), undefined, false)).toEqual({
    kind: "task",
  });
  expect(askPi).not.toHaveBeenCalled();
});
