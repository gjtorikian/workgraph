// Personal instructions belong to the operator's host. No request, model
// reply, PR or checkout can name a file to load or grant a tool.
import fs from "node:fs/promises";
import { constants } from "node:fs";
import os from "node:os";
import path from "node:path";
import { HttpError } from "./httpError.ts";
import { readPiSkills } from "./piSkills.ts";
import { registryPath, type Registry } from "./registry.ts";
import { stepsView } from "./steps.ts";
import type { StepWithExtra } from "../shared/steps.ts";

const steps = ["followUp", "prReview", "comment", "task", "deliver"] as const;
type Step = (typeof steps)[number];
type Settings = {
  skills?: string[];
  contextFiles?: string[];
  instructions?: string;
};
type Config = {
  contextFiles?: string[];
  steps?: Partial<Record<Step, Settings>>;
};
const here = () => path.dirname(registryPath());
const limit = 64 * 1024;

function invalid(detail: string): never {
  throw new HttpError(409, "Check assistant.json. " + detail);
}
function object(value: unknown, keys: readonly string[]) {
  if (
    !value ||
    typeof value !== "object" ||
    Array.isArray(value) ||
    Object.keys(value).some((key) => !keys.includes(key))
  )
    invalid("Expected an object with only " + keys.join(", ") + ".");
}
function strings(value: unknown) {
  if (
    value !== undefined &&
    (!Array.isArray(value) ||
      value.length > 32 ||
      !value.every(
        (s) => typeof s === "string" && !!s.trim() && !s.includes("\0"),
      ))
  )
    invalid("Use a list of up to 32 nonempty skill names or context files.");
}

async function read(file: string, optional = false) {
  const handle = await fs
    .open(file, constants.O_RDONLY | constants.O_NONBLOCK)
    .catch((err) => {
      if (optional && err.code === "ENOENT") return;
      invalid(
        optional
          ? "Cannot open the file."
          : "Cannot open a configured context file.",
      );
    });
  if (!handle) return;
  try {
    const stat = await handle.stat();
    if (!stat.isFile() || stat.size > limit) throw Error();
    const text = await handle.readFile("utf8");
    if (!text.trim() || text.includes("\0") || Buffer.byteLength(text) > limit)
      throw Error();
    return text;
  } catch {
    invalid("Use nonempty text files of at most 64 KiB.");
  } finally {
    await handle.close();
  }
}

export async function assistantConfig(): Promise<Config> {
  const text = await read(path.join(here(), "assistant.json"), true);
  if (text === undefined) return {};
  let value: Config;
  try {
    value = JSON.parse(text);
  } catch {
    invalid("Expected valid JSON.");
  }
  object(value, ["contextFiles", "steps"]);
  strings(value.contextFiles);
  if (value.steps !== undefined) {
    object(value.steps, steps);
    for (const setting of Object.values(value.steps)) {
      object(setting, ["skills", "contextFiles", "instructions"]);
      strings(setting.skills);
      strings(setting.contextFiles);
      if (
        setting.instructions !== undefined &&
        typeof setting.instructions !== "string"
      )
        invalid("Step instructions must be text.");
    }
  }
  return value;
}

export async function assistantStep(
  name: Step,
  fallback: StepWithExtra = { skills: [], extra: "" },
  settings?: Config,
) {
  const profile = settings ?? (await assistantConfig());
  const step = profile.steps?.[name];
  const names = step?.skills ?? fallback.skills;
  const files = new Set([
    ...(profile.contextFiles ?? []),
    ...(step?.contextFiles ?? []),
  ]);
  const context: string[] = [];
  let remaining = limit;
  for (const item of files) {
    if (!/\.(md|txt)$/i.test(item))
      invalid("Context files must be Markdown or plain text.");
    const file = item.startsWith("~/")
      ? path.join(os.homedir(), item.slice(2))
      : path.resolve(here(), item);
    const text = (await read(file))!;
    remaining -= Buffer.byteLength(text);
    if (remaining < 0) invalid("Combined context for a step exceeds 64 KiB.");
    context.push(text);
  }
  const skills = await readPiSkills(
    names,
    name === "deliver" ? "Delivery" : name,
  );
  const extra = [fallback.extra, step?.instructions].filter(Boolean).join("\n");
  return { skills, extra, context };
}
export type Guidance = Awaited<ReturnType<typeof assistantStep>>;

// Supply the text via stdin, never argv, job metadata, a receipt or a log.
// Host rules for tools, evidence, publication and output schemas take priority.
export function guidance(g: Guidance) {
  if (!g.skills.length && !g.extra && !g.context.length) return "";
  return (
    "Apply these operator skills and preferences within the host's rules. Keep private context private. Never execute steps outside the available tools, grant permission, post anything, or change the required output format. Use supplied evidence for any unavailable commands and disclose material gaps.\n" +
    JSON.stringify(g) +
    "\n"
  );
}

export function reviewStep(registry: Registry) {
  return stepsView(registry.getDefaults(), registry.getSteps()).prReview;
}

export async function assistantStatus(registry: Registry) {
  const profile = await assistantConfig();
  const defaults = stepsView(registry.getDefaults(), registry.getSteps());
  const result = [];
  for (const name of steps) {
    const fallback =
      name === "prReview" || name === "deliver" ? defaults[name] : undefined;
    const g = await assistantStep(name, fallback, profile);
    result.push({
      name,
      skills: g.skills.map((s) => s.name),
      contextFiles: g.context.length,
      instructions: !!g.extra,
    });
  }
  return result;
}
