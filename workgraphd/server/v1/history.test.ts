import { expect, it } from "vitest";
import { excerpt, selectHistory, terms } from "./history.ts";
import { Journal, hash } from "./journal.ts";

it("keeps the opening, a relevant older exchange and the latest correction within budget", () => {
  const turns = Array.from({ length: 500 }, (_, n) => ({
    n,
    text: n === 12 ? "Chosen library: Cypress" : "other topic ".repeat(3),
  }));
  const selected = selectHistory(
    [...turns].reverse(),
    600,
    terms("What about Cypress?"),
  );
  const positions = selected.map((t) => t.n);
  expect(positions[0]).toBe(0);
  expect(positions).toContain(12);
  expect(positions.slice(-2)).toEqual([498, 499]);
  expect(positions).toEqual([...positions].sort((a, b) => a - b));
  expect(JSON.stringify(selected).length).toBeLessThanOrEqual(600);
  const display = selectHistory([...turns].reverse(), 600);
  expect(display).toEqual(turns.slice(-display.length));
});

it("quotes the relevant middle of a long result as well as its start and conclusion", () => {
  const report =
    "Finding " +
    "before ".repeat(2000) +
    "Cypress failed" +
    " after".repeat(2000) +
    " Conclusion";
  const result = excerpt(report, 500, terms("why did Cypress fail?"));
  expect(result.startsWith("Finding")).toBe(true);
  expect(result).toContain("Cypress failed");
  expect(result.endsWith("Conclusion")).toBe(true);
  expect(result.length).toBeLessThanOrEqual(500);
});

it("only reads discussions linked to the same card, with metadata restrictions intact", () => {
  const restricted = new Set<string>();
  const j = new Journal(":memory:", () => {}, restricted);
  const target = { projectId: "tasks", issueId: "t", version: "new" };
  try {
    for (const [id, version] of [
      ["t", "old"],
      ["other", "old"],
      ["t", "unrelated"],
      ["t", "new"],
    ] as const) {
      const discussion = { version, question: "Why?", answer: id + version };
      j.db
        .prepare("INSERT INTO receipts(id,scope,body,status) VALUES(?,?,?,200)")
        .run(id + version, hash("tasks", id), JSON.stringify({ discussion }));
    }
    expect(j.discussion(target).map((d) => d.answer)).toEqual(["tnew"]);
    expect(
      j.discussion(target, "why", ["old", "old"]).map((d) => d.answer),
    ).toEqual(["told", "tnew"]);
    restricted.add("tasks");
    expect(j.discussion(target, "why", ["old"])).toEqual([]);
  } finally {
    j.db.close();
  }
});
