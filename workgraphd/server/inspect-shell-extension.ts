// Pi keeps the credentials it needs to contact the model. Only this tool
// can start a command for an inspection. The child gets neither Pi's
// environment nor general access to the host filesystem or network.
import { execFile } from "node:child_process";
import fs from "node:fs";
import { promisify } from "node:util";
import { wrapUp } from "./review-source-extension.ts";

const exec = promisify(execFile);

const macPolicy = `(version 1)
(deny default)
(import "system.sb")
(allow process-fork process-exec sysctl-read)
(allow file-read-metadata)
(allow file-read* file-map-executable
 (subpath "/bin") (subpath "/sbin") (subpath "/usr/bin")
 (subpath "/usr/lib") (subpath "/usr/share")
 (subpath "/Library/Developer/CommandLineTools") (subpath "/Applications/Xcode.app")
 (subpath "/opt/homebrew/Cellar") (subpath "/opt/homebrew/bin")
 (subpath "/opt/homebrew/opt") (subpath "/opt/homebrew/lib")
 (literal "/dev/urandom") (literal "/dev/random"))
(allow file-read* file-write* (literal "/dev/null") (literal "/dev/zero"))
(allow file-read* file-write* file-map-executable (subpath (param "WORKSPACE")))`;

export const shellName = "inspect_shell";
export const unavailable =
  "Cannot isolate inspection commands. This host needs sandbox-exec on macOS or working Bubblewrap user namespaces on Linux. No unrestricted shell was started.";

export async function runIsolated(
  root: string,
  command: string,
  signal?: AbortSignal,
  timeout = 120000,
) {
  if (!fs.lstatSync(root).isDirectory()) throw Error(unavailable);
  const cwd = fs.realpathSync(root);
  const mac = process.platform === "darwin";
  const home = mac ? cwd : "/work";
  const program = mac ? "/usr/bin/sandbox-exec" : "/usr/bin/bwrap";
  if ((!mac && process.platform !== "linux") || !fs.existsSync(program))
    throw Error(unavailable);
  const args = mac
    ? ["-D", "WORKSPACE=" + cwd, "-p", macPolicy]
    : [
        "--unshare-all",
        "--die-with-parent",
        "--new-session",
        "--cap-drop",
        "ALL",
        ...["/usr", "/bin", "/lib", "/lib64", "/sbin", "/etc/ld.so.cache"]
          .filter((p) => fs.existsSync(p))
          .flatMap((p) => ["--ro-bind", p, p]),
        "--proc",
        "/proc",
        "--dev",
        "/dev",
        "--tmpfs",
        "/tmp",
        "--bind",
        cwd,
        home,
        "--chdir",
        home,
        "--",
      ];
  const job = exec(
    program,
    [...args, "/bin/bash", "--noprofile", "--norc", "-c", command],
    {
      cwd,
      signal,
      timeout,
      killSignal: "SIGKILL",
      maxBuffer: 1024 * 1024,
      env: {
        PATH: mac
          ? "/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
          : "/usr/bin:/bin",
        HOME: home,
        TMPDIR: home,
        LANG: "C",
        GIT_CONFIG_GLOBAL: "/dev/null",
        GIT_CONFIG_NOSYSTEM: "1",
        GIT_TERMINAL_PROMPT: "0",
        OPENSSL_CONF: "/dev/null",
      },
    },
  );
  job.child.stdin?.end();
  const { stdout, stderr } = await job;
  return stdout + stderr;
}

// Only host-selected paths and a full commit ID enter preparation. Never
// run host Git here again after a sandbox command can write to the tree.
export async function prepareReviewCopy(
  root: string,
  source: string,
  commit: string,
  signal?: AbortSignal,
) {
  if (!/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(commit)) throw Error(unavailable);
  fs.mkdirSync(root, { mode: 0o700 });
  const git = async (...args: string[]) =>
    exec(
      "git",
      ["--no-replace-objects", "-c", "core.hooksPath=/dev/null", ...args],
      {
        cwd: root,
        signal,
        timeout: 120000,
        env: {
          PATH: process.env.PATH,
          HOME: root,
          GIT_TERMINAL_PROMPT: "0",
          GIT_CONFIG_GLOBAL: "/dev/null",
          GIT_CONFIG_NOSYSTEM: "1",
          GIT_ALLOW_PROTOCOL: "file",
          GIT_NO_LAZY_FETCH: "1",
        },
      },
    );
  await git("init", "--quiet", "--template=");
  await git(
    "fetch",
    "--quiet",
    "--depth=1",
    "--no-tags",
    "--no-recurse-submodules",
    "--no-write-fetch-head",
    "--",
    source,
    commit,
  );
  await git("checkout", "--quiet", "--detach", commit);
}

export default function inspectionTools(pi: {
  registerTool(tool: object): void;
}) {
  const root = process.env.WORKGRAPHD_INSPECT_ROOT;
  if (!root) throw Error(unavailable);
  const source = process.env.WORKGRAPHD_REVIEW_REPO;
  const commit = process.env.WORKGRAPHD_REVIEW_COMMIT;
  let prepared: Promise<void> | undefined;
  const notice = wrapUp(
    process.env.WORKGRAPHD_REVIEW_NOTICE,
    Number(process.env.WORKGRAPHD_REVIEW_WRAPUP_MS),
  );
  pi.registerTool({
    name: shellName,
    label: "Inspect private copy",
    description:
      "Run a shell command inside the isolated copy. No network or host credentials. Use relative paths. Commands time out after two minutes.",
    parameters: {
      type: "object",
      properties: {
        command: { type: "string", minLength: 1, maxLength: 32000 },
      },
      required: ["command"],
      additionalProperties: false,
    },
    async execute(
      _id: string,
      input: { command: string },
      signal?: AbortSignal,
    ) {
      let text: string;
      try {
        if (source && commit) {
          prepared ??= prepareReviewCopy(root, source, commit, signal);
          try {
            await prepared;
          } catch {
            if (signal?.aborted) signal.throwIfAborted();
            return {
              content: [
                {
                  type: "text",
                  text:
                    "Unable to prepare the pinned PR checkout. No command ran." +
                    notice(),
                },
              ],
              details: {},
              isError: true,
            };
          }
        }
        text = await runIsolated(root, input.command, signal);
      } catch (error) {
        if (signal?.aborted) throw error;
        const e = error as {
          code?: string | number;
          stdout?: string;
          stderr?: string;
          killed?: boolean;
        };
        text =
          (e.killed
            ? "Command stopped at the time or output limit."
            : "Command failed (" + (e.code ?? "unavailable") + ").") +
          "\n" +
          (e.stdout ?? "") +
          (e.stderr ?? "");
      }
      return {
        content: [
          {
            type: "text",
            text:
              (text.length > 32000
                ? "Output truncated.\n" + text.slice(-32000)
                : text || "(empty)") + notice(),
          },
        ],
        details: {},
      };
    },
  });
}
