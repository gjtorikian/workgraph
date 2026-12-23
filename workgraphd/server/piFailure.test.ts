import { expect, it } from "vitest";
import { providerFailure, withPiFailure } from "./piFailure.ts";
import { assistantResponse, eventsOf, responseFailure } from "./v1/observer.ts";

it.each([
  ["429 Too many requests", "HTTP 429"],
  ["HTTP/2 401", "authenticate"],
  ["Error: 403", "denied access"],
  ["insufficient_quota", "quota"],
  ["context_length_exceeded", "input size"],
  ["ETIMEDOUT", "timed out"],
  ["overloaded_error", "overloaded"],
  ["fetch failed", "connection"],
  ["HTTP 500", "HTTP 500"],
])("explains %s without copying provider text", (errorMessage, expected) => {
  const failure = providerFailure({ errorMessage: errorMessage + " secret" });
  expect(failure).toContain(expected);
  expect(failure).not.toContain("secret");
});

it("prefers structured status, keeps unknown errors private and clears them after a retry", () => {
  expect(providerFailure({ statusCode: 503, errorMessage: "429" })).toContain(
    "503",
  );
  const error = { stopReason: "error", errorMessage: "secret" };
  const response = assistantResponse(error, [], 1024);
  expect(responseFailure(response, () => undefined)).toBe(
    "Pi reported an error on the final response.",
  );
  expect(responseFailure(response, () => "Safe diagnosis")).toBe(
    "Safe diagnosis",
  );
  expect(
    responseFailure(
      assistantResponse({ stopReason: "stop" }, [], 1024),
      () => "Stale",
    ),
  ).toBeUndefined();
  expect(withPiFailure("Try again.", new Error("secret"))).toBe("Try again.");
  const events = eventsOf({
    type: "auto_retry_end",
    success: false,
    finalError: "HTTP 504 secret",
  });
  expect(events[0]?.summary).toContain("HTTP 504");
  expect(JSON.stringify(events)).not.toContain("secret");
});
