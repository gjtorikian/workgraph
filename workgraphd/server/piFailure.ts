// A Pi error can contain request bodies, credentials and private provider
// responses. Only return fixed descriptions and a validated HTTP status.
type Diagnostic = {
  status?: unknown;
  statusCode?: unknown;
  errorMessage?: unknown;
  finalError?: unknown;
  rawStopReason?: unknown;
};
export function providerFailure(event: Diagnostic) {
  const detail = [event.errorMessage, event.finalError, event.rawStopReason]
    .filter((v): v is string => typeof v === "string")
    .map((v) => v.slice(0, 4096))
    .join(" ")
    .toLowerCase();
  const status =
    event.statusCode ??
    event.status ??
    detail.match(
      /(?:^|\b(?:http(?:\/\d(?:\.\d)?)?|status(?: code)?|error)["\s:=]+)([45]\d\d)\b/,
    )?.[1];
  const code =
    (typeof status === "string" || typeof status === "number") &&
    /^[45]\d\d$/.test(String(status))
      ? Number(status)
      : undefined;
  const label = code ? `Model provider (HTTP ${code})` : "Model provider";
  if (
    code === 401 ||
    /no (?:api key|credentials)|invalid[_ ](?:api[_ ]?key|token)|authentication[_ ]error|unauthorized|token expired/.test(
      detail,
    )
  )
    return (
      label + " could not authenticate. Check Pi credentials on the work host."
    );
  if (code === 403 || /permission_denied|access denied|forbidden/.test(detail))
    return (
      label + " denied access. Check permissions for the configured model."
    );
  if (
    code === 402 ||
    /insufficient_quota|credit balance|billing|quota exceeded|out of credits/.test(
      detail,
    )
  )
    return (
      label + " reported a quota or billing problem. Check the account limits."
    );
  if (code === 429 || /rate[ _-]?limit|too many requests/.test(detail))
    return label + " rate limit reached. Wait before retrying.";
  if (
    code === 413 ||
    /context[_ ](?:length|window)|too many (?:input )?tokens|prompt is too long|request too large/.test(
      detail,
    )
  )
    return (
      label +
      " rejected the input size. Reduce the context or use a larger model window."
    );
  if (code === 404 || /model[_ ]not[_ ]found|unknown model/.test(detail))
    return (
      label +
      " could not find the model or endpoint. Check the Pi configuration."
    );
  if (
    code === 408 ||
    code === 504 ||
    /timed? ?out|etimedout|deadline exceeded/.test(detail)
  )
    return label + " request timed out. Retry the request.";
  if (code === 529 || /overloaded|over capacity/.test(detail))
    return label + " is overloaded. Retry later.";
  if (code && code >= 500)
    return label + " failed to serve the request. Retry later.";
  if (
    /econnreset|econnrefused|enotfound|eai_again|fetch failed|connection (?:error|closed|failed)|socket hang up|network error|stream (?:ended|closed)|terminated/.test(
      detail,
    )
  )
    return (
      label +
      " connection failed or closed early. Check connectivity and retry."
    );
  if (code)
    return (
      label + " rejected the request. Check the model and request settings."
    );
}

// Keep only a bounded tail in memory until close. Never return the stream.
export function readPiFailure(stream: NodeJS.ReadableStream | null) {
  let tail = "";
  stream?.on("data", (chunk: Buffer | string) => {
    tail = (tail + chunk).slice(-4096);
  });
  return () => providerFailure({ errorMessage: tail.trim() });
}

// Planner callers add their own recovery advice. Only this error can
// contribute diagnostics, never a parser error containing model output.
export class PiFailure extends Error {}
export function withPiFailure(text: string, error: unknown) {
  return error instanceof PiFailure ? error.message + " " + text : text;
}
