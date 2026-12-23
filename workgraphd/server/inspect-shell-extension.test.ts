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
