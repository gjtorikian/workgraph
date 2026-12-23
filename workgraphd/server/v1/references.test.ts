import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { it, expect, vi, afterEach } from "vitest";
import { referenceCheckouts, referenceInput } from "./references.ts";
import { askPi } from "./taskPlan.ts";

const root = () => fs.mkdtempSync(path.join(os.tmpdir(), "wg-reference-"));
afterEach(() => vi.unstubAllEnvs());

it("gives the engineer only the pinned reference snapshot outside the editable tree", async () => {
  const dir = root();
  try {
    vi.stubEnv("HOME", dir);
    vi.stubEnv("WORKGRAPHD_SANDBOX", dir);
    const cwd = path.join(dir, "primary"),
      other = path.join(dir, "example", "backend");
    fs.mkdirSync(cwd);
    fs.mkdirSync(other, { recursive: true });
    function git(inDir: string, ...args: string[]) {
      return execFileSync(
        "git",
        [
          "-C",
          inDir,
          "-c",
          "user.email=test@example.org",
          "-c",
          "user.name=test",
          ...args,
        ],
        { encoding: "utf8", stdio: "pipe" },
      ).trim();
    }
    git(other, "init", "--quiet");
    fs.writeFileSync(path.join(other, "auth.txt"), "original");
    git(other, "add", "auth.txt");
    git(other, "commit", "-qm", "original");
    const message =
      "Confirm behavior against ~/example/backend. Then fix the /api/sessions route.";
    const refs = referenceCheckouts(message, cwd);
    expect(refs).toHaveLength(1);
    expect(referenceCheckouts("See ~/example/backend/auth.txt", cwd)).toEqual([]);
    fs.writeFileSync(path.join(other, "auth.txt"), "newer");
    git(other, "commit", "-qam", "newer");
    fs.writeFileSync(path.join(other, "private.txt"), "untracked");
    const prompt = await referenceInput(
      cwd,
      message,
      refs,
      new AbortController().signal,
    );
    const [reference] = JSON.parse(prompt.split("\n").at(-1)!);
    expect(prompt).not.toContain("~/example/backend");
    expect(reference.commit).toEqual(refs[0]!.commit);
    expect(git(reference.gitDir, "show", "HEAD:auth.txt")).toEqual("original");
    expect(git(reference.gitDir, "ls-tree", "--name-only", "HEAD")).toBe(
      "auth.txt",
    );
    expect(git(reference.gitDir, "remote")).toBe("");
    expect(fs.readdirSync(cwd)).toEqual([]);
    expect(git(other, "status", "--porcelain")).toBe("?? private.txt");
    expect(() => referenceCheckouts("Use ~/unavailable", cwd)).toThrow();
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

it("distinguishes planner timeouts, oversized responses and malformed replies", async () => {
  const dir = root();
  try {
    vi.stubEnv("WORKGRAPHD_STATE_DIR", dir);
    vi.stubEnv("PATH", dir + path.delimiter + process.env.PATH);
    const pi = (script: string) =>
      fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\n" + script + "\n", {
        mode: 0o700,
      });
    pi("exec sleep 5");
    await expect(askPi("hello", [], 100)).rejects.toThrow("timed out");
    pi("yes x | head -n 5000");
    await expect(askPi("hello", [], 1000)).rejects.toThrow("size limit");
    pi("exit 0");
    await expect(askPi("hello", [], 1000)).rejects.toThrow("empty response");
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
