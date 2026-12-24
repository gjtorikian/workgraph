import { expect, it } from "vitest";
import { reviewAnchors, parseReview, type ReviewStep } from "./reviewDraft.ts";
import { isPullPlan } from "./prActions.ts";

const step: ReviewStep = { review: "REQUEST_CHANGES", inline: true };
const { anchors } = reviewAnchors([
  { path: "missing.patch", patch: "" },
  {
    path: "a.ts",
    patch:
      "@@ -3,2 +5,3 @@ function\n keep\n-old\n+new\n+newer\n\\ No newline at end of file\n@@ -24 +80 @@\n-more\n+last",
  },
  { path: "b.ts", patch: "@@ -0,0 +1 @@\n+added" },
]);

it("resolves only numbered diff lines across files, hunks and both sides", () => {
  expect(anchors.map((a) => [a.path, a.side, a.line])).toEqual([
    ["a.ts", "RIGHT", 5],
    ["a.ts", "LEFT", 4],
    ["a.ts", "RIGHT", 6],
    ["a.ts", "RIGHT", 7],
    ["a.ts", "LEFT", 24],
    ["a.ts", "RIGHT", 80],
    ["b.ts", "RIGHT", 1],
  ]);
  const proposed = {
    body: "Please address these.",
    comments: [
      { anchor: 2, body: "restore" },
      { anchor: 7, body: "check" },
    ],
  };
  const parsed = parseReview(JSON.stringify(proposed), step, anchors);
  expect(parsed).toEqual({
    event: "REQUEST_CHANGES",
    body: proposed.body,
    comments: [
      { path: "a.ts", line: 4, side: "LEFT", body: "restore" },
      { path: "b.ts", line: 1, side: "RIGHT", body: "check" },
    ],
  });
  for (const change of [
    { comments: [] },
    { event: "APPROVE" },
    { confirmed: true },
    { body: "  " },
    ...[
      { anchor: 0, body: "x" },
      { anchor: 8, body: "x" },
      { anchor: 1.5, body: "x" },
      { anchor: 1, body: "x", path: "b.ts" },
      { anchor: 1, body: "\u001b[31mhidden" },
    ].map((item) => ({ comments: [item] })),
    { comments: [proposed.comments[0], proposed.comments[0]] },
  ])
    expect(() =>
      parseReview(JSON.stringify({ ...proposed, ...change }), step, anchors),
    ).toThrow();
  expect(() =>
    parseReview('{"problem":"No corresponding line."}', step, anchors),
  ).toThrow(/No corresponding line/);
});

it("keeps the verdict separate from the writer and rejects conflicting operations", () => {
  const valid = (steps: unknown[]) => isPullPlan({ when: {}, steps });
  expect(valid([step])).toBe(true);
  expect(valid([{ review: "APPROVE", inline: true }, "merge"])).toBe(true);
  expect(valid([{ review: "COMMENT", inline: true }])).toBe(true);
  for (const steps of [
    [step, step],
    ["approve", step],
    [step, "merge"],
    ["merge", step],
    [{ ...step, confirmed: true }],
    [{ ...step, review: "PENDING" }],
    [{ review: "COMMENT" }],
  ])
    expect(valid(steps)).toBe(false);
  expect(
    parseReview(
      '{"body":"Please fix this","comments":[]}',
      { ...step, inline: false },
      [],
    ).comments,
  ).toEqual([]);
});
