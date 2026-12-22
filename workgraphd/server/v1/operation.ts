import type { Issue } from "../../shared/types.ts";
import { clean } from "./journal.ts";

const operations = new Set([
  "planning",
  "reviewing plan",
  "implementing",
  "running checks",
  "checking base",
  "testing against base",
  "waiting for reviewer",
  "independent review",
  "rechecking blockers",
  "revising",
  "verifying",
  "finalizing",
  "retrying",
  "stopped",
]);

// A lease can outlive several workers, including checks with no worker
// trace. Never carry a timestamp or a refusal into a different attempt.
export function operationFor(i: Issue) {
  const m = i.metadata;
  if (typeof m.workgraph_operation !== "string" || !m.workgraph_workflow_run_id)
    return;
  try {
    const op = JSON.parse(m.workgraph_operation);
    if (
      op?.runId !== m.workgraph_workflow_run_id ||
      op.leaseEpoch !== Number(m.lease_epoch) ||
      op.phase !== i.phase ||
      typeof op.name !== "string" ||
      !operations.has(op.name) ||
      typeof op.startedAt !== "string" ||
      !Number.isFinite(Date.parse(op.startedAt))
    )
      return;
    return {
      name: op.name as string,
      startedAt: new Date(op.startedAt).toISOString(),
      reason:
        (i.phase === "ready" || i.phase === "escalated") &&
        typeof op.reason === "string"
          ? clean(op.reason, 2000)
          : undefined,
    };
  } catch {
    return;
  }
}

export type Operation = NonNullable<ReturnType<typeof operationFor>>;
