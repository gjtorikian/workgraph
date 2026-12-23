import { HttpError } from "../httpError.ts";
import { now, type Journal } from "./journal.ts";

const totals = `count(*) as records, count(usd) as priced, count(*)-count(usd) as unpriced,
 count(case when source <> 'total' then 1 end) as calls,
 count(case when source = 'total' then 1 end) as aggregates, sum(tokens) as tokens, sum(usd) as usd`;
const group = `role as stage,model,json_extract(details,'$.provider') as provider,${totals}`;
const order =
  " GROUP BY role,model,provider ORDER BY usd DESC,role,model,provider";

export function usageBreakdown(j: Journal) {
  return j.db.prepare("SELECT " + group + " FROM model_usage" + order).all();
}

// Totals cover the entire filtered interval. The exclusive sequence cursor
// pages backwards even if new usage arrives between requests.
export function usageReport(
  j: Journal,
  filters: Record<string, unknown>,
  limit: number,
  before: number,
  hours: number,
) {
  const clauses: string[] = [];
  const params: (string | number)[] = [];
  const asOf = now();
  const since = hours
    ? new Date(Date.parse(asOf) - hours * 3600000).toISOString()
    : undefined;
  if (since) {
    clauses.push("at>=?");
    params.push(since);
  }
  for (const [name, column] of Object.entries({
    projectId: "p",
    issueId: "i",
    stage: "role",
    model: "model",
    runId: "run",
  })) {
    const value = filters[name];
    if (value === undefined) continue;
    if (typeof value !== "string" || !value || value.length > 512)
      throw new HttpError(400, "Invalid usage filter.");
    if (name === "model") {
      clauses.push(
        "(model=? OR json_extract(details,'$.provider') || '/' || model=?)",
      );
      params.push(value, value);
    } else {
      clauses.push(column + "=?");
      params.push(value);
    }
  }
  const from =
    " FROM model_usage" +
    (clauses.length ? " WHERE " + clauses.join(" AND ") : "");
  const summary = j.db.prepare("SELECT " + totals + from).get(...params);
  const breakdown = j.db
    .prepare("SELECT " + group + from + order)
    .all(...params);
  const rows = j.db
    .prepare(
      `SELECT seq,at,p AS projectId,i AS issueId,run AS runId,trace AS traceId,role AS stage,model,tokens,usd,
    CASE WHEN source='total' THEN 'aggregate' ELSE 'call' END AS kind,details` +
        from +
        (before ? (clauses.length ? " AND " : " WHERE ") + "seq<?" : "") +
        " ORDER BY seq DESC LIMIT ?",
    )
    .all(...params, ...(before ? [before] : []), limit + 1);
  const nextBefore =
    rows.length > limit ? Number(rows[limit - 1]!.seq) : undefined;
  const entries = rows.slice(0, limit).map(({ details, ...row }) => ({
    ...row,
    ...(typeof details === "string" ? JSON.parse(details) : {}),
  }));
  return { asOf, since, summary, breakdown, entries, nextBefore };
}
