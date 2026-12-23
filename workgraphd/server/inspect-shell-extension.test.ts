import { execFileSync } from "node:child_process";
import {
  projectReviewTools,
  reviewScratch,
  reviewTools,
} from "./v1/reviewChecks.ts";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { once } from "node:events";
import inspectionTools, {
  runIsolated,
  unavailable,
} from "./inspect-shell-extension.ts";

let dir: string, root: string;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "wg-inspection-"));
  root = path.join(dir, "copy");
  fs.mkdirSync(root);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  fs.rmSync(dir, { recursive: true, force: true });
});

it("refuses a replaced inspection root", async () => {
  fs.rmdirSync(root);
  fs.symlinkSync(dir, root);
  await expect(runIsolated(root, "touch outside")).rejects.toThrow(unavailable);
  expect(fs.existsSync(path.join(dir, "outside"))).toBe(false);
});

it("isolates commands from host files, credentials and sockets, or refuses to start", async () => {
  vi.stubEnv("TEST_INSPECT_TOKEN", "private");
  const file = path.join(dir, "private");
  fs.writeFileSync(file, "sensitive");
  fs.symlinkSync(file, path.join(root, "link"));
  if (process.platform !== "darwin") {
    try {
      await runIsolated(root, "true");
    } catch {
      // Some Linux hosts disable unprivileged user namespaces.
      await expect(runIsolated(root, "touch unsafe")).rejects.toThrow();
      expect(fs.existsSync(path.join(root, "unsafe"))).toBe(false);
      return;
    }
  }
  expect(
    await runIsolated(root, "echo ok > inside && cat inside && git --version"),
  ).toContain("ok\ngit version");
  expect(await runIsolated(root, 'echo "$TEST_INSPECT_TOKEN"')).toBe("\n");
  for (const cmd of [
    "cat link",
    "cat ../private",
    "echo changed > link",
    "touch ../outside",
  ]) {
    await expect(runIsolated(root, cmd)).rejects.toThrow();
  }
  expect(fs.readFileSync(file, "utf8")).toBe("sensitive");
  expect(fs.existsSync(path.join(dir, "outside"))).toBe(false);
  const server = net
    .createServer((socket) => socket.destroy())
    .listen(0, "127.0.0.1");
  await once(server, "listening");
  try {
    const { port } = server.address() as net.AddressInfo;
    await expect(
      runIsolated(root, `echo data >/dev/tcp/127.0.0.1/${port}`),
    ).rejects.toThrow();
  } finally {
    server.close();
  }
});

it("adds a wrap-up notice even when a checkout command fails", async () => {
  vi.stubEnv("WORKGRAPHD_INSPECT_ROOT", root);
  vi.stubEnv("WORKGRAPHD_REVIEW_NOTICE", "MARK-42");
  vi.stubEnv("WORKGRAPHD_REVIEW_WRAPUP_MS", "500");
  const clock = vi.spyOn(Date, "now").mockReturnValue(1000);
  const registerTool = vi.fn();
  inspectionTools({ registerTool });
  const run = async () =>
    (await registerTool.mock.calls[0]![0].execute("1", { command: "exit 1" }))
      .content[0].text;
  expect(await run()).not.toContain("MARK-42");
  clock.mockReturnValue(1500);
  expect(await run()).toContain("MARK-42 Host notice");
});

it("runs checks only in a disposable copy of the exact PR head", async () => {
  const git = (...args: string[]) =>
    execFileSync(
      "git",
      [
        "-C",
        root,
        "-c",
        "user.email=test@example.org",
        "-c",
        "user.name=test",
        ...args,
      ],
      { encoding: "utf8" },
    ).trim();
  git("init", "--quiet");
  fs.writeFileSync(
    path.join(root, "check.sh"),
    'test "$(cat value)" = pr && test ! -e local && echo passed && echo temporary > value',
  );
  fs.writeFileSync(path.join(root, "value"), "pr");
  git("add", ".");
  git("commit", "-qm", "PR head");
  const head = git("rev-parse", "HEAD");
  fs.writeFileSync(path.join(root, "value"), "newer");
  git("commit", "-qam", "newer");
  fs.writeFileSync(path.join(root, "local"), "do not copy");
  const scratch = reviewScratch();
  try {
    const tools = await projectReviewTools(
      root,
      "https://github.com/example/demo/pull/5",
      head,
      scratch.dir,
      900000,
    );
    expect(tools?.env.WORKGRAPHD_REVIEW_WRAPUP_MS).toBe("720000");
    expect(tools?.prompt).toContain(tools!.env.WORKGRAPHD_REVIEW_NOTICE);
    expect(tools?.args).toContain(
      "repo_read,repo_list,repo_search,inspect_shell",
    );
    expect(
      reviewTools(
        root,
        { kind: "base", commit: head },
        head,
        scratch.dir,
      ).args.join(" "),
    ).not.toContain("inspect_shell");
    for (const [k, v] of Object.entries(tools!.env)) vi.stubEnv(k, v);
    const registerTool = vi.fn();
    inspectionTools({ registerTool });
    const run = async (command: string) =>
      (await registerTool.mock.calls[0]![0].execute("call", { command }))
        .content[0].text;
    expect(fs.existsSync(tools!.env.WORKGRAPHD_INSPECT_ROOT!)).toBe(false);
    const output = await run("bash check.sh");
    if (process.platform === "darwin" || output.includes("passed")) {
      expect(output).toContain("passed");
      expect(await run("cat value")).toContain("temporary");
      expect(await run("git rev-parse HEAD")).toContain(head);
    } else expect(output).toContain("Command failed");
    expect(fs.readFileSync(path.join(root, "value"), "utf8")).toBe("newer");
    expect(git("status", "--porcelain")).toBe("?? local");
  } finally {
    await scratch.dispose();
  }
  expect(fs.existsSync(scratch.dir)).toBe(false);
});
