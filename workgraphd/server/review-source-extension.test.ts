import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { describe, it, expect, afterEach, vi } from "vitest";
import reviewSourceExtension, {
  reviewContext,
  sourceToolNames,
  sourceTools,
  WRAP_UP,
  wrapUp,
} from "./review-source-extension.ts";

const roots: string[] = [];
afterEach(() => {
  vi.unstubAllEnvs();
  for (const dir of roots.splice(0))
    fs.rmSync(dir, { recursive: true, force: true });
});
function fixture() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "review-source-"));
  roots.push(root);
  const dir = path.join(root, "repo");
  fs.mkdirSync(path.join(dir, "src"), { recursive: true });
  const git = (...args: string[]) =>
    execFileSync(
      "git",
      [
        "-C",
        dir,
        "-c",
        "user.name=Demo",
        "-c",
        "user.email=demo@example.org",
        ...args,
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          GIT_CONFIG_GLOBAL: "/dev/null",
          GIT_CONFIG_NOSYSTEM: "1",
          GIT_ALLOW_PROTOCOL: "",
        },
      },
    ).trim();
  git("init", "-q", "-b", "main");
  fs.writeFileSync(path.join(dir, ".gitignore"), ".env\n");
  fs.writeFileSync(path.join(dir, "src", "index.ts"), "initial\nline two\n");
  fs.writeFileSync(path.join(root, "other"), "PRIVATE OUTSIDE");
  fs.symlinkSync("../other", path.join(dir, "link"));
  git("add", ".");
  git("commit", "-qm", "Base");
  const base = git("rev-parse", "HEAD");
  fs.writeFileSync(path.join(dir, "src", "index.ts"), "committed\nline two\n");
  git("commit", "-qam", "Change");
  const head = git("rev-parse", "HEAD");
  fs.writeFileSync(path.join(dir, "src", "index.ts"), "PRIVATE CHANGE\n");
  git("add", "src/index.ts");
  fs.writeFileSync(path.join(dir, "src", "index.ts"), "PRIVATE LOCAL\n");
  fs.writeFileSync(path.join(dir, ".env"), "PRIVATE IGNORED");
  fs.writeFileSync(path.join(dir, "untracked"), "PRIVATE UNTRACKED");
  return { dir, base, head, git };
}
describe("named review source", () => {
  it("prefers the PR head, then its base, then a fixed local commit", () => {
    const { dir, head, base } = fixture();
    const unknown = "f".repeat(40);
    expect(reviewContext(dir, head, base)).toEqual({
      kind: "head",
      commit: head,
    });
    expect(reviewContext(dir, unknown, base)).toEqual({
      kind: "base",
      commit: base,
    });
    expect(reviewContext(dir, unknown, "HEAD~")).toEqual({
      kind: "local",
      commit: head,
    });
    const previous = { kind: "base" as const, commit: base };
    expect(reviewContext(dir, head, undefined, previous)).toEqual(previous);
    expect(
      reviewContext(dir, head, undefined, { ...previous, commit: unknown }),
    ).toBeUndefined();
    expect(() => sourceTools(dir, "HEAD")).toThrow();
  });
  it("exposes only committed text and paths from the pinned tree", async () => {
    const { dir, head, base, git } = fixture();
    const before = git("status", "--porcelain");
    const [read, list, search] = sourceTools(dir, head);
    const call = async (tool: typeof read, input: object) =>
      (await tool!.execute("test", input)).content[0]!.text;
    expect(await call(list, {})).toContain("src");
    expect(await call(list, { query: "index" })).toContain("src/index.ts");
    expect(await call(list, { path: "src" })).toContain("index.ts");
    expect(await call(read, { path: "./src/index.ts" })).toContain(
      "1: committed",
    );
    expect(await call(read, { path: "src/index.ts", offset: 2 })).toMatch(
      /^2: line two/,
    );
    expect(
      await call(sourceTools(dir, base)[0], { path: "src/index.ts" }),
    ).toContain("1: initial");
    expect(await call(search, { query: "line two", path: "src" })).toContain(
      "src/index.ts:2:line two",
    );
    expect(await call(search, { query: "PRIVATE" })).toBe("(empty)");
    expect(await call(list, {})).not.toMatch(/\.env|untracked/);
    for (const file of [
      ".env",
      "untracked",
      "../other",
      "/etc/passwd",
      "src/../../other",
      ":/",
      "./.git/config",
      "src/.git/HEAD",
      "HEAD:src/index.ts",
    ]) {
      await expect(call(read, { path: file })).rejects.toThrow();
    }
    // Reading a symlink object returns its stored path, never its target.
    expect(await call(read, { path: "link" })).toBe("1: ../other");
    await expect(call(list, { path: "../" })).rejects.toThrow();
    await expect(call(search, { path: "*", query: "initial" })).resolves.toBe(
      "(empty)",
    );
    await expect(
      call(search, { path: "../", query: "PRIVATE" }),
    ).rejects.toThrow();
    expect(git("status", "--porcelain")).toEqual(before);
  });
  it("registers only the three dedicated tools with Pi", () => {
    const { dir, head } = fixture();
    vi.stubEnv("WORKGRAPHD_REVIEW_REPO", dir);
    vi.stubEnv("WORKGRAPHD_REVIEW_COMMIT", head);
    const tools: string[] = [];
    reviewSourceExtension({
      registerTool(t) {
        tools.push(t.name);
      },
    });
    expect(tools).toEqual(sourceToolNames);
    expect(tools).toEqual(["repo_read", "repo_list", "repo_search"]);
  });
  it("adds the wrap-up notice to each result only after the review time", async () => {
    const { dir, git } = fixture();
    fs.writeFileSync(path.join(dir, "big"), "wide line\n".repeat(4000));
    git("add", "big");
    // Commit this file only. The fixture has a staged change that stays private.
    git("commit", "-qm", "Big", "--", "big");
    const tip = git("rev-parse", "HEAD");
    let time = 1000;
    const notice = wrapUp("MARK-1", 60_000, () => time);
    const [read, list, search] = sourceTools(dir, tip, notice);
    const call = async (tool: typeof read, input: object) =>
      (await tool!.execute("test", input)).content[0]!.text;
    const end = "\nMARK-1 " + WRAP_UP;
    time += 59_999;
    expect(await call(read, { path: "src/index.ts" })).toBe(
      "1: committed\n2: line two\n3: ",
    );
    time += 1;
    expect(await call(read, { path: "src/index.ts" })).toBe(
      "1: committed\n2: line two\n3: " + end,
    );
    expect(await call(list, { path: "src" })).toBe("index.ts\n" + end);
    expect(await call(search, { query: "no such text" })).toBe("(empty)" + end);
    // A long result is cut. The notice stays complete after the cut.
    const long = await call(search, { query: "wide line", path: "big" });
    expect(long.length).toBeGreaterThan(24000);
    expect(long.endsWith("\n[truncated]" + end)).toBe(true);
    // The repository cannot make the notice: the text has no marker of its own.
    expect(WRAP_UP).not.toContain("MARK");
    // No marker or no time gives no notice.
    for (const off of [
      wrapUp(undefined, 1, () => time),
      wrapUp("", 1, () => time),
      wrapUp("MARK-2", 0, () => time),
      wrapUp("MARK-2", NaN, () => time),
    ]) {
      time += 1_000_000;
      expect(off()).toBe("");
    }
  });
  it("reads the marker and the review time from the environment of Pi", async () => {
    const { dir, head } = fixture();
    vi.stubEnv("WORKGRAPHD_REVIEW_REPO", dir);
    vi.stubEnv("WORKGRAPHD_REVIEW_COMMIT", head);
    vi.stubEnv("WORKGRAPHD_REVIEW_NOTICE", "MARK-3");
    // Each load of the extension starts its own time.
    const list = async (ms: string) => {
      vi.stubEnv("WORKGRAPHD_REVIEW_WRAPUP_MS", ms);
      const tools: any[] = [];
      reviewSourceExtension({
        registerTool(t) {
          tools.push(t);
        },
      });
      await new Promise((done) => setTimeout(done, 5));
      return (await tools[1].execute("test", { path: "src" })).content[0].text;
    };
    expect(await list("3600000")).toBe("index.ts\n");
    expect(await list("1")).toBe("index.ts\n\nMARK-3 " + WRAP_UP);
  });
});
