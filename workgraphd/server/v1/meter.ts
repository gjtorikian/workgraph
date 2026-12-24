import { randomUUID } from "node:crypto";
import type { Journal, Target } from "./journal.ts";
import { recordMessageUsage } from "./observer.ts";
import { PiFailure, providerFailure } from "../piFailure.ts";

export type Meter = {
  journal?: Journal;
  role: string;
  target?: Pick<Target, "projectId" | "issueId">;
};

// Parse Pi's JSONL stream without storing chunks, prompts, reasoning or tool
// output. Only message_end is a billable observation, never an update or the
// repeated transcript in agent_end. Keep plain-text launchers compatible.
export function plannerOutput(meter: Meter | undefined, args: string[]) {
  const runId = randomUUID();
  const outputLimit = meter?.role === "pr-review-draft" ? 64_000 : 8192;
  const key = {
    projectId: meter?.target?.projectId ?? "host",
    issueId: meter?.target?.issueId ?? "",
    runId,
    executionId: runId,
    role: meter?.role ?? "planner",
  };
  const index = args.indexOf("--model");
  const requested = index >= 0 ? args[index + 1] : undefined;
  let buffer = "",
    out = "",
    turns = 0,
    structured = false;
  let error: PiFailure | undefined;
  function record(message: any) {
    turns++;
    meter?.journal?.observe(() =>
      recordMessageUsage(
        meter.journal!,
        key,
        { ...message, model: message.model ?? requested },
        "turn:" + turns,
      ),
    );
  }
  function consume(line: string) {
    let event;
    try {
      event = JSON.parse(line);
    } catch {}
    if (typeof event?.type === "string" && meter?.journal) {
      structured = true;
      if (event.type !== "message_end" || event.message?.role !== "assistant")
        return;
      const msg = event.message;
      record(msg);
      error =
        msg.stopReason && msg.stopReason !== "stop"
          ? new PiFailure(
              providerFailure(msg) ?? "Pi did not finish the planner response.",
            )
          : undefined;
      out =
        typeof msg.content === "string"
          ? msg.content
          : Array.isArray(msg.content)
            ? msg.content
                .filter(
                  (x: any) => x?.type === "text" && typeof x.text === "string",
                )
                .map((x: any) => x.text)
                .join("")
            : "";
    } else if (!structured) out += line;
  }
  return {
    push(chunk: string) {
      buffer += chunk;
      let end;
      while ((end = buffer.indexOf("\n")) >= 0) {
        consume(buffer.slice(0, end + 1));
        buffer = buffer.slice(end + 1);
        if (out.length > outputLimit) return false;
      }
      return buffer.length <= (meter?.journal ? 4 * 1024 * 1024 : outputLimit);
    },
    finish(reason?: string) {
      if (buffer) consume(buffer);
      if (!turns && meter?.journal)
        record({ role: "assistant", stopReason: reason ?? "unavailable" });
      if (out.length > outputLimit)
        error = new PiFailure("Pi exceeded the response size limit.");
      return { out, error };
    },
  };
}
