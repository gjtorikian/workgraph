import { afterEach, describe, expect, it, vi } from "vitest";
import { askPi } from "./taskPlan.ts";
import { draftCommit, draftPullRequest } from "./deliveryDraft.ts";

vi.mock("./taskPlan.ts", () => ({ askPi: vi.fn() }));

const step = { skills: [], extra: "" };
const evidence = {
  request: "Can you fixhttps://github.com/example/demo/issues/285",
  history: "fix: Handle missing slugs",
  stat: "seed.ts | 1 +",
  diff: "+skipExisting()",
};
const valid = {
  commitMessage:
    "fix(seed): Skip existing slugs\n\nSeeding twice stopped the import.",
  title: "fix: Allow repeated seed runs",
  body: "- Skip existing permissions.\n- Keep role assignments.\n- Preserve other errors.",
};

afterEach(() => vi.resetAllMocks());

describe("delivery text", () => {
  it("returns only draft fields, even if the model proposes a different target", async () => {
    vi.mocked(askPi).mockResolvedValue(
      "```json\n" +
        JSON.stringify({
          ...valid,
          branch: "main",
          tree: "other",
          confirmed: true,
        }) +
        "\n```",
    );
    expect(await draftPullRequest(step, evidence)).toEqual(valid);
  });
  it("requires only a commit message to update an existing PR", async () => {
    vi.mocked(askPi).mockResolvedValue(
      JSON.stringify({ commitMessage: valid.commitMessage }),
    );
    expect(await draftCommit(step, evidence)).toBe(valid.commitMessage);
  });
  it.each([
    { commitMessage: evidence.request },
    { commitMessage: "fix: A subject\nMissing separator" },
    { commitMessage: "fix: " + "a".repeat(68) },
    { commitMessage: "fix: Handle slugs\n\nCo-Authored-By: Example" },
    { title: evidence.request },
    { title: "fix: Two\nlines" },
    { title: "fix: " + "a".repeat(65) },
    { body: "This change passed local checks and independent review." },
    { body: valid.body + "\n## Test\n- Run it" },
    { body: valid.body + "\n\u0000" },
  ])("refuses invalid publication text %j", async (patch) => {
    vi.mocked(askPi).mockResolvedValue(JSON.stringify({ ...valid, ...patch }));
    await expect(draftPullRequest(step, evidence)).rejects.toThrow(
      "Nothing was pushed",
    );
  });
  it("fails closed if Pi is offline or returns an unreadable result", async () => {
    vi.mocked(askPi)
      .mockRejectedValueOnce(Error())
      .mockResolvedValueOnce("not JSON");
    await expect(draftCommit(step, evidence)).rejects.toThrow(
      "Nothing was pushed",
    );
    await expect(draftPullRequest(step, evidence)).rejects.toThrow(
      "Nothing was pushed",
    );
  });
});
