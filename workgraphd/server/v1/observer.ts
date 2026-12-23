import { providerFailure } from "../piFailure.ts";
import fs from "node:fs";
import path from "node:path";
import { piAgentDir } from "../piSettings.ts";
import {
  clean,
  hash,
  Journal,
  now,
  type RecordID,
  type TraceEvent,
} from "./journal.ts";

// Only public text, explicit summaries and tool receipts. Never use reasoning
// blocks, signatures, tool images or arbitrary provider payloads.
function text(v: unknown) {
  return typeof v === "string"
    ? v
    : Array.isArray(v)
      ? v
          .filter((p) => p?.type === "text" && typeof p.text === "string")
          .map((p) => p.text)
          .join("\n")
      : "";
}
function preview(v: any) {
  return clean(text(v?.command || v?.path || v?.query || ""), 400);
}

// Pi can retry inside one process. Replace the result and the error together
// on each assistant message. A tool call or a partial answer is never final.
export function assistantResponse(
  message: Parameters<typeof providerFailure>[0] & { stopReason?: unknown },
  entries: TraceEvent[],
  limit: number,
): { text: string; failure?: string; providerError?: boolean } {
  switch (message.stopReason) {
    case "stop":
    case undefined: // Older Pi streams omit the reason.
      return {
        text: clean(
          entries
            .filter((entry) => entry.kind === "message")
            .map((entry) => entry.summary)
            .join("\n")
            .trim(),
          limit,
        ),
      };
    case "error":
      return {
        text: "",
        providerError: true,
        failure: providerFailure(message),
      };
    case "aborted":
      return { text: "", failure: "Pi aborted the final response." };
    case "length":
      return {
        text: "",
        failure: "Pi reached the output limit before finishing.",
      };
    default:
      return {
        text: "",
        failure: "Pi stopped before returning a final response.",
      };
  }
}

// Pi may only explain the last error on stderr. Wait for close before
// using that fallback, and ignore it completely after a successful retry.
export function responseFailure(
  response: ReturnType<typeof assistantResponse>,
  stderrFailure: () => string | undefined,
) {
  return (
    response.failure ??
    (response.providerError
      ? (stderrFailure() ?? "Pi reported an error on the final response.")
      : undefined)
  );
}

export function recordMessageUsage(
  journal: Journal,
  key: RecordID,
  message: any,
  source?: string,
) {
  if (message?.role !== "assistant") return;
  const usage = message.usage ?? {};
  const tokens = [
    usage.input,
    usage.output,
    usage.cacheRead,
    usage.cacheWrite,
  ].reduce(
    (n: number, value: unknown) =>
      n +
      (typeof value === "number" && Number.isSafeInteger(value) && value > 0
        ? value
        : 0),
    0,
  );
  journal.usage(
    key,
    {
      model: message.model,
      provider: message.provider,
      tokens: tokens || usage.totalTokens,
      usd: usage.cost?.total,
      timestamp: message.timestamp,
      stopReason: message.stopReason,
      input: usage.input,
      output: usage.output,
      cacheRead: usage.cacheRead,
      cacheWrite: usage.cacheWrite,
    },
    source ??
      hash(
        "turn",
        message.timestamp,
        message.responseId,
        message.usage,
        message.content,
      ),
  );
}
export function eventsOf(v: any): TraceEvent[] {
  const msg = v?.message ?? v;
  const at = new Date(
    Number.isFinite(Date.parse(v?.timestamp))
      ? Date.parse(v.timestamp)
      : Number.isFinite(msg?.timestamp)
        ? msg.timestamp
        : Date.now(),
  ).toISOString();
  const events: TraceEvent[] = [];
  // The raw retry event can include private provider diagnostics.
  if (v?.type === "auto_retry_start" || v?.type === "auto_retry_end") {
    const summary =
      v.type === "auto_retry_start"
        ? "Pi is retrying a failed request."
        : v.success === true
          ? "Pi retry succeeded."
          : "Pi retry failed.";
    const cause = v.success === true ? undefined : providerFailure(v);
    return [
      {
        at,
        kind: "lifecycle",
        summary: cause ? summary + " " + cause : summary,
      },
    ];
  }
  const call = String(v?.toolCallId || msg?.toolCallId || "").slice(0, 200);
  const tool = clean(String(v?.toolName || msg?.toolName || "tool"), 100);
  if (v?.type === "tool_execution_start" && call)
    events.push({
      at,
      kind: "tool-start",
      toolCallId: call,
      tool,
      summary: preview(v.args) || tool,
    });
  if (
    (v?.type === "tool_execution_end" || msg?.role === "toolResult") &&
    call
  ) {
    const result = v.result || msg;
    events.push({
      at,
      kind: "tool-end",
      toolCallId: call,
      tool,
      outcome: v.isError || msg.isError ? "failed" : "ok",
      summary: text(result.content) || "No text result",
    });
  }
  if (msg?.role === "assistant" && Array.isArray(msg.content)) {
    for (const part of msg.content) {
      if (part?.type === "toolCall" && part.id && part.name)
        events.push({
          at,
          kind: "tool-start",
          toolCallId: String(part.id).slice(0, 200),
          tool: clean(String(part.name), 100),
          summary: preview(part.arguments) || "Tool requested",
        });
      if (part?.type === "text" && typeof part.text === "string")
        events.push({ at, kind: "message", summary: part.text });
      if (part?.type === "reasoning_summary" && typeof part.text === "string")
        events.push({ at, kind: "reasoning-summary", summary: part.text });
    }
  }
  return events;
}
export class Observer {
  constructor(readonly journal: Journal) {}
  coordinator(
    projectId: string,
    issueId: string,
    session: string,
    message: unknown,
  ) {
    const runId = "coordinator-" + session;
    this.journal.observe(() =>
      recordMessageUsage(
        this.journal,
        { projectId, issueId, runId, executionId: runId, role: "coordinator" },
        message,
      ),
    );
  }
  child(projectId: string, x: any) {
    if (
      ![x?.issueId, x?.workflowRunId, x?.executionId, x?.role].every(
        (s) => typeof s === "string" && s.length > 0 && s.length < 512,
      )
    )
      return;
    const key = {
      projectId,
      issueId: x.issueId,
      runId: x.workflowRunId,
      executionId: x.executionId,
      role: x.role,
      leaseEpoch: Number(x.leaseEpoch) || undefined,
    };
    this.journal.observe(() => {
      if (
        Array.isArray(x.calls) &&
        Number.isSafeInteger(x.offset) &&
        x.offset >= 0
      ) {
        for (const [i, call] of x.calls.slice(0, 20).entries()) {
          if (!call || typeof call !== "object") continue;
          recordMessageUsage(
            this.journal,
            key,
            {
              ...call,
              role: "assistant",
              usage: { ...call, cost: { total: call.usd } },
            },
            "call:" + (x.offset + i),
          );
        }
      }
      if (x.usage)
        this.journal.usage(key, { ...x.usage, callCount: x.callCount });
      if (x.message)
        eventsOf(x.message).forEach((e, index) =>
          this.journal.append(
            key,
            e,
            undefined,
            hash("message", x.message, index),
          ),
        );
      if (Array.isArray(x.tools))
        for (const t of x.tools.slice(-8)) {
          if (typeof t?.tool !== "string" || !Number.isSafeInteger(t.endMs))
            continue;
          const id = hash(key, t.tool, t.endMs);
          this.journal.append(
            key,
            {
              at: new Date(t.endMs).toISOString(),
              kind: "progress",
              tool: clean(t.tool, 100),
              summary: clean(t.tool + " " + String(t.args || ""), 400),
            },
            "working",
            id,
          );
        }
      if (x.source) this.read(key, x.source, x.callsReported !== true);
    });
  }
  read(key: RecordID, file: string, collectUsage = true) {
    if (
      !path.isAbsolute(file) ||
      !file.endsWith(".jsonl") ||
      file !== fs.realpathSync(file)
    )
      throw Error("Unsupported transcript");
    const root = fs.realpathSync(path.join(piAgentDir(), "sessions"));
    if (!file.startsWith(root + path.sep)) throw Error("Untrusted transcript");
    const fd = fs.openSync(
      file,
      fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK,
    );
    try {
      const st = fs.fstatSync(fd);
      if (!st.isFile() || st.uid !== process.getuid!())
        throw Error("Untrusted transcript");
      const source = hash(key, file, st.dev, st.ino, st.birthtimeMs);
      let start = this.journal.offset(source);
      if (start > st.size) {
        this.journal.append(key, {
          at: now(),
          kind: "gap",
          summary: "Transcript truncated",
        });
        start = 0;
      }
      const bytes = Buffer.alloc(Math.min(4 * 1024 * 1024, st.size - start));
      const size = fs.readSync(fd, bytes, 0, bytes.length, start);
      let offset = 0;
      while (offset < size) {
        const end = bytes.indexOf(10, offset);
        if (end < 0) break;
        const line = bytes.toString("utf8", offset, end);
        let events: TraceEvent[] = [];
        try {
          const entry = JSON.parse(line);
          if (collectUsage) recordMessageUsage(this.journal, key, entry?.message);
          events = eventsOf(entry);
        } catch {
          events = [
            { at: now(), kind: "gap", summary: "Invalid transcript entry" },
          ];
        }
        const next = start + end + 1;
        events.forEach((e, n) =>
          this.journal.append(
            key,
            e,
            undefined,
            hash(source, start + offset, n),
            n === events.length - 1 ? [source, next] : undefined,
          ),
        );
        if (!events.length) this.journal.checkpoint(source, next);
        offset = end + 1;
      }
      if (start + size < st.size) {
        if (offset)
          setImmediate(() => this.journal.observe(() => this.read(key, file)));
        else
          this.journal.append(key, {
            at: now(),
            kind: "gap",
            summary: "Oversized transcript line",
          });
      }
    } finally {
      fs.closeSync(fd);
    }
  }
}
