import { afterEach, beforeEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { assistantStep, guidance } from "./assistant.ts";
import { parseIntent } from "./v1/followUp.ts";

let dir: string;
const write = (file: string, content: string) => {
  const location = path.join(dir, file);
  fs.mkdirSync(path.dirname(location), { recursive: true });
  fs.writeFileSync(location, content);
};
const configure = (settings: unknown) =>
  write("assistant.json", JSON.stringify(settings));
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "assistant-test-"));
  vi.stubEnv("PWUI_CONFIG_DIR", dir);
  vi.stubEnv("PWUI_PI_HOME", path.join(dir, "agent"));
});
afterEach(() => {
  vi.unstubAllEnvs();
  fs.rmSync(dir, { recursive: true, force: true });
});

it("requires no config, cannot load instructions from a checkout, and honours installed step skills", async () => {
  write("AGENTS.md", "not selected");
  write("agent/skills/custom/SKILL.md", "A custom review.");
  expect(guidance(await assistantStep("followUp"))).toBe("");
  const existing = { skills: ["custom"], extra: "Preserve this instruction." };
  expect(guidance(await assistantStep("prReview", existing))).toContain(
    "A custom review.",
  );
  configure({ steps: { prReview: { skills: [] } } });
  const g = await assistantStep("prReview", existing);
  expect(g.skills).toHaveLength(0);
  expect(g.extra).toEqual(existing.extra);
});
it("loads a user's own skills, symlinked global context and per-step instructions on each read", async () => {
  write(
    "other-team/rules/SKILL.md",
    "---\nname: team-rules\n---\nCheck accessibility.",
  );
  write("agent/settings.json", JSON.stringify({ skills: ["../other-team"] }));
  write("voice.md", "Short sentences.");
  fs.symlinkSync(path.join(dir, "voice.md"), path.join(dir, "AGENTS.md"));
  write("extra.txt", "Avoid acronyms.");
  configure({
    contextFiles: ["AGENTS.md"],
    steps: {
      prReview: {
        skills: ["team-rules"],
        instructions: "Review public APIs.",
        contextFiles: ["extra.txt"],
      },
    },
  });
  const review = await assistantStep("prReview", {
    extra: "",
    skills: ["absent"],
  });
  expect(review.skills[0]?.text).toContain("Check accessibility.");
  expect(review.context).toEqual(["Short sentences.", "Avoid acronyms."]);
  expect(review.extra).toBe("Review public APIs.");
  write("voice.md", "Use plain language.");
  expect(await assistantStep("followUp")).toEqual({
    skills: [],
    extra: "",
    context: ["Use plain language."],
  });
  expect(guidance(review)).not.toContain(dir);
});
it("reports missing, oversized and invalid settings without sending a weaker prompt", async () => {
  for (const config of [
    { steps: { prReview: { skills: ["absent"] } } },
    { steps: { review: { skills: [] } } },
    { steps: { prReview: { skills: "bad" } } },
    { contextFiles: ["missing.md"] },
    { contextFiles: [".env"] },
    { contextFiles: ["big.md"] },
    { contextFiles: ["one.md", "two.md"] },
  ]) {
    write("big.md", "a".repeat(66000));
    write("one.md", "a".repeat(35000));
    write("two.md", "b".repeat(35000));
    configure(config);
    await expect(assistantStep("prReview")).rejects.toMatchObject({
      status: 409,
    });
  }
  write("assistant.json", "bad");
  await expect(assistantStep("task")).rejects.toThrow("assistant.json");
});
it("accepts text replies but rejects executable fields and mixed answers", () => {
  expect(
    parseIntent(
      JSON.stringify({
        intent: "reply",
        answer: "Do you mean the other test?",
      }),
    ),
  ).toEqual({ intent: "reply", answer: "Do you mean the other test?" });
  for (const value of [
    { intent: "reply" },
    { intent: "reply", answer: " " },
    { intent: "reply", answer: "text", operation: "push" },
    { intent: "reply", answer: "x".repeat(4001) },
    { intent: "work", answer: "text" },
    { intent: "merge", confirmed: true },
  ])
    expect(() => parseIntent(JSON.stringify(value))).toThrow();
});
