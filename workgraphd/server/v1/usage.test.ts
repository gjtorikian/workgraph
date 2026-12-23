import { expect, it } from "vitest";
import { Journal } from "./journal.ts";
import { Observer } from "./observer.ts";
import { usageReport } from "./usage.ts";
import { plannerOutput } from "./meter.ts";
import { validator } from "./commands.ts";
import { DatabaseSync } from "node:sqlite";
import os from "node:os";
import path from "node:path";
import fs from "node:fs";

const key = {
  projectId: "tasks",
  issueId: "t-test",
  workflowRunId: "r",
  executionId: "e",
  role: "planner",
};
const first = {
  model: "one",
  provider: "gateway",
  input: 10,
  output: 2,
  cacheRead: 5,
  cacheWrite: 3,
  timestamp: 1234,
  usd: 0.01,
  stopReason: "toolUse",
  secret: "sensitive",
};
const second = {
  model: "two",
  provider: "other",
  input: 4,
  output: 1,
  timestamp: 2345,
  stopReason: "stop",
  usd: 0.02,
};
it("attributes model switches and stages, retains complete calls and reconciles incomplete RPC packets once", () => {
  const j = new Journal(":memory:", () => {});
  try {
    const o = new Observer(j);
    for (let i = 0; i < 2; i++) {
      o.child("tasks", { ...key, calls: [first, second], offset: 0 });
      o.child("tasks", {
        ...key,
        callCount: 2,
        usage: { tokens: 25, usd: 0.03 },
      });
    }
    o.child("tasks", {
      ...key,
      role: "revision",
      executionId: "next",
      calls: [first],
      offset: 0,
    });
    o.child("tasks", {
      ...key,
      role: "revision",
      executionId: "next",
      callCount: 2,
      usage: { model: "old", tokens: 70, usd: 0.4 },
    });
    const report = usageReport(j, {}, 2, 0, 0);
    const validate = validator("UsageReport");
    expect(
      validate({ hostId: "test", ...report }),
      JSON.stringify(validate.errors),
    ).toBe(true);
    expect(report.summary).toMatchObject({
      calls: 2,
      aggregates: 1,
      tokens: 95,
      usd: expect.closeTo(0.43),
    });
    expect(report.breakdown).toHaveLength(3);
    expect(report.entries[0]).toMatchObject({
      stage: "revision",
      kind: "aggregate",
      tokens: 70,
    });
    const rest = usageReport(j, {}, 2, report.nextBefore!, 0);
    expect(rest.entries).toHaveLength(1);
    expect(rest.summary).toEqual(report.summary);
    expect(rest.entries[0]).toMatchObject({
      provider: "gateway",
      input: 10,
      cacheWrite: 3,
      cacheRead: 5,
      executionId: "e",
      tokens: 20,
      calledAt: new Date(1234).toISOString(),
    });
    const selected = usageReport(
      j,
      {
        projectId: "tasks",
        issueId: "t-test",
        stage: "planner",
        model: "other/two",
        runId: "r",
      },
      30,
      0,
      1,
    );
    expect(selected.summary).toMatchObject({ tokens: 5, usd: 0.02, calls: 1 });
    expect(JSON.stringify(rest)).not.toContain("sensitive");
  } finally {
    j.close();
  }
});
it("counts only terminal assistant messages in one-shot streams, including failures before retry", () => {
  const journal = new Journal(":memory:", () => {});
  try {
    const stream = plannerOutput(
      { journal, target: key, role: "follow-up-planner" },
      ["--model", "asked"],
    );
    const message = {
      role: "assistant",
      model: "actual",
      provider: "vendor",
      content: [
        { type: "thinking", thinking: "sensitive" },
        { type: "text", text: "answer" },
      ],
      usage: { input: 4, output: 8, cost: { total: 0.2 } },
      stopReason: "stop",
    };
    for (const e of [
      { type: "message_update", message },
      {
        type: "message_end",
        message: { ...message, usage: undefined, stopReason: "error" },
      },
      { type: "message_end", message },
      { type: "agent_end", messages: [message] },
    ]) {
      const line = JSON.stringify(e) + "\n";
      stream.push(line.slice(0, 12));
      stream.push(line.slice(12));
    }
    expect(stream.finish()).toEqual({ out: "answer", error: undefined });
    const r = usageReport(journal, {}, 10, 0, 0);
    expect(r.summary).toMatchObject({
      calls: 2,
      unpriced: 1,
      tokens: 12,
      usd: 0.2,
    });
    expect(r.entries[0]).toMatchObject({
      stage: "follow-up-planner",
      model: "actual",
      issueId: "t-test",
    });
    expect(r.entries[1]).toMatchObject({ status: "error", usd: null });
    expect(JSON.stringify(r)).not.toMatch(/sensitive|answer/);
  } finally {
    journal.close();
  }
});
it("upgrades an existing ledger without losing costs or presenting totals as calls", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wg-usage-"));
  try {
    const file = path.join(dir, "old.db"),
      db = new DatabaseSync(file);
    db.exec(
      "CREATE TABLE model_usage(seq INTEGER PRIMARY KEY AUTOINCREMENT,trace TEXT,source TEXT,p TEXT,i TEXT,run TEXT,role TEXT,model TEXT,tokens INTEGER,usd REAL,at TEXT,UNIQUE(trace,source)); INSERT INTO model_usage VALUES(1,'t','total','p','i','r','reviewer','legacy',25,0.01,'2024-01-01T00:00:00Z')",
    );
    db.close();
    const j = new Journal(file, () => {});
    expect(usageReport(j, {}, 1, 0, 0).summary).toMatchObject({
      usd: 0.01,
      calls: 0,
      aggregates: 1,
    });
    expect(usageReport(j, {}, 1, 0, 1).summary).toMatchObject({
      usd: null,
      records: 0,
    });
    j.close();
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
