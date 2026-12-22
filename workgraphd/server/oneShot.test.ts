import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { scratch, sql, seed } from "./testStore.ts";
import { tierModelArgs } from "./oneShot.ts";

let piHome: string;
let priorHome: string | undefined;

async function writeSettings(value: unknown): Promise<void> {
  await fs.writeFile(
    path.join(piHome, "settings.json"),
    JSON.stringify(value),
    "utf8",
  );
}

beforeEach(async () => {
  priorHome = process.env.PWUI_PI_HOME;
  piHome = await fs.mkdtemp(path.join(os.tmpdir(), "pwui-oneshot-"));
  process.env.PWUI_PI_HOME = piHome;
});

afterEach(async () => {
  if (priorHome === undefined) delete process.env.PWUI_PI_HOME;
  else process.env.PWUI_PI_HOME = priorHome;
  await fs.rm(piHome, { recursive: true, force: true });
});

describe("tierModelArgs", () => {
  const models = async () => [
    { provider: "anthropic", id: "claude-opus-4" },
    { provider: "anthropic", id: "claude-opus-5" },
  ];
  const tiers = (table: unknown) =>
    writeSettings({ workgraph: { tiers: table } });

  it("is empty for a role with no tier", async () => {
    await tiers({ planner: "anthropic/claude-opus-5" });
    expect(await tierModelArgs("/repo/none", "reviewer", models)).toEqual([]);
  });

  it("reads the row for the role it was asked about", async () => {
    await tiers({
      planner: "anthropic/claude-opus-5",
      reviewer: { model: "anthropic/claude-opus-4", thinking: "high" },
    });
    expect(await tierModelArgs("/repo/none", "reviewer", models)).toEqual([
      "--model",
      "anthropic/claude-opus-4",
      "--thinking",
      "high",
    ]);
    expect(await tierModelArgs("/repo/none", "planner", models)).toEqual([
      "--model",
      "anthropic/claude-opus-5",
    ]);
  });

  it("follows planner overrides without merging different tier tables", async () => {
    const tmp = scratch(),
      repo = tmp.repo();
    const env = process.env.WORKGRAPH_TIERS;
    try {
      delete process.env.WORKGRAPH_TIERS;
      await fs.writeFile(
        path.join(tmp.piHome, "workgraph.json"),
        JSON.stringify({ tiers: { planner: "pi/global" } }),
      );
      seed(repo, { title: "Planner selection" });
      const args = () => tierModelArgs(repo, "planner", models);
      expect(await args()).toEqual(["--model", "pi/global"]);
      sql(
        repo,
        `INSERT INTO meta(key,value) VALUES ('setting:tiers','{"planner":"pi/workspace"}')`,
      );
      expect(await args()).toEqual(["--model", "pi/workspace"]);
      await fs.mkdir(path.join(repo, ".pi"));
      await fs.writeFile(
        path.join(repo, ".pi/workgraph.json"),
        JSON.stringify({ tiers: { reviewer: "pi/other" } }),
      );
      expect(await args()).toEqual([]);
      process.env.WORKGRAPH_TIERS = JSON.stringify({ planner: "pi/env" });
      expect(await args()).toEqual(["--model", "pi/env"]);
    } finally {
      tmp.cleanup();
      if (env === undefined) delete process.env.WORKGRAPH_TIERS;
      else process.env.WORKGRAPH_TIERS = env;
    }
  });
  it("resolves a glob to the newest installed match", async () => {
    await tiers({ reviewer: "anthropic/claude-opus-*" });
    expect(await tierModelArgs("/repo/none", "reviewer", models)).toEqual([
      "--model",
      "anthropic/claude-opus-5",
    ]);
  });

  // Falling back to pi's default model could mean a far more expensive one
  // than the tier asked for, so a glob with no match is an error — and it
  // names the row to fix.
  it("refuses a glob that matches nothing, naming the role", async () => {
    await tiers({ reviewer: "nobody/*" });
    await expect(
      tierModelArgs("/repo/none", "reviewer", models),
    ).rejects.toThrow(
      "Reviewer tier 'nobody/*' matches no installed model; fix it in Settings.",
    );
  });
});
