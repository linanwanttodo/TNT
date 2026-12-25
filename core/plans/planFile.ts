import crypto from "crypto";
import fs from "fs";
import path from "path";

import { activeSessionId } from "../session/index.js";
import { writeFileAtomically } from "../util/atomicWrite.js";
import { workspaceRoot } from "../util/workspaceScope.js";

/**
 * A plan lives in the repository as a markdown file the user can open and
 * edit, not only in the transcript. The session names the file so a resumed
 * conversation keeps its plan, and the checklist inside is the progress the
 * `/plan` command reports.
 */
export const PLAN_DIR = ".tnt/plans";

export const PLAN_SKELETON = `# Plan

## Steps
`;

export interface PlanStep {
  /** 1-based position in the checklist. */
  index: number;
  text: string;
  done: boolean;
  /** 0-based line number in the markdown file. */
  line: number;
}

export interface PlanSnapshot {
  path: string;
  relativePath: string;
  exists: boolean;
  content: string;
  steps: PlanStep[];
  done: number;
  total: number;
  currentStep?: PlanStep;
}

export interface PlanFileLocation {
  path: string;
  relativePath: string;
  root: string;
}

export interface PlanFileOptions {
  root?: string;
  sessionId?: string;
}

function safeActiveSessionId(): string | undefined {
  try {
    return activeSessionId();
  } catch {
    return undefined;
  }
}

/** A filename-safe slug for the session's plan file. */
export function planFileSlug(sessionId?: string): string {
  const raw = (sessionId ?? safeActiveSessionId() ?? "plan").trim();
  const cleaned = raw
    .replace(/[^A-Za-z0-9._-]+/g, "-")
    .replace(/^[-.]+|[-.]+$/g, "")
    .slice(0, 80);
  if (!cleaned) return "plan";
  if (cleaned === raw && raw.length <= 80) return cleaned;
  const digest = crypto.createHash("sha256").update(raw).digest("hex");
  const base = cleaned.slice(0, 72);
  return `${base}-${digest.slice(0, 8)}`;
}

export function resolvePlanFile(
  options: PlanFileOptions = {},
): PlanFileLocation {
  const root = options.root ?? workspaceRoot();
  const filePath = path.join(
    root,
    PLAN_DIR,
    `${planFileSlug(options.sessionId)}.md`,
  );
  return {
    path: filePath,
    relativePath: path.relative(root, filePath).split(path.sep).join("/"),
    root,
  };
}

/** Create the plan file for this session if it does not exist yet. */
export function createPlanFile(options: PlanFileOptions = {}): {
  created: boolean;
  location: PlanFileLocation;
} {
  const location = resolvePlanFile(options);
  if (fs.existsSync(location.path)) {
    return { created: false, location };
  }
  fs.mkdirSync(path.dirname(location.path), { recursive: true });
  writeFileAtomically(location.path, PLAN_SKELETON);
  return { created: true, location };
}

export function parsePlanSteps(markdown: string): PlanStep[] {
  const steps: PlanStep[] = [];
  const lines = markdown.split(/\r?\n/);
  for (let line = 0; line < lines.length; line++) {
    const match = lines[line].match(/^\s*[-*+]\s+\[([ xX])\]\s*(.*)$/);
    if (!match) continue;
    const text = match[2].trim();
    if (!text) continue;
    steps.push({
      index: steps.length + 1,
      text,
      done: match[1].toLowerCase() === "x",
      line,
    });
  }
  return steps;
}

export function readPlanSnapshot(options: PlanFileOptions = {}): PlanSnapshot {
  const location = resolvePlanFile(options);
  let exists = false;
  let content = "";
  try {
    content = fs.readFileSync(location.path, "utf8");
    exists = true;
  } catch {
    // A missing plan is an empty plan, not an error for a read.
  }
  const steps = exists ? parsePlanSteps(content) : [];
  const done = steps.filter((step) => step.done).length;
  return {
    path: location.path,
    relativePath: location.relativePath,
    exists,
    content,
    steps,
    done,
    total: steps.length,
    ...(steps.find((step) => !step.done)
      ? { currentStep: steps.find((step) => !step.done) }
      : {}),
  };
}

export function writePlanContent(
  content: string,
  options: PlanFileOptions = {},
): PlanSnapshot {
  const location = resolvePlanFile(options);
  fs.mkdirSync(path.dirname(location.path), { recursive: true });
  writeFileAtomically(location.path, content);
  return readPlanSnapshot(options);
}

export function setPlanStepDone(
  stepNumber: number,
  done: boolean,
  options: PlanFileOptions = {},
): { snapshot: PlanSnapshot; error?: string } {
  const snapshot = readPlanSnapshot(options);
  if (!snapshot.exists) {
    return {
      snapshot,
      error: "No plan file yet. Write the plan with UpdatePlan first.",
    };
  }
  const target = snapshot.steps.find((step) => step.index === stepNumber);
  if (!target) {
    return {
      snapshot,
      error: `Step ${stepNumber} is not in the plan checklist (the plan has ${snapshot.total} steps).`,
    };
  }
  const eol = snapshot.content.includes("\r\n") ? "\r\n" : "\n";
  const lines = snapshot.content.split(/\r?\n/);
  lines[target.line] = lines[target.line].replace(
    /^(.*?\[)([ xX])(\])/,
    (_match, before: string, _mark: string, after: string) =>
      `${before}${done ? "x" : " "}${after}`,
  );
  const updated = writePlanContent(lines.join(eol), options);
  return { snapshot: updated };
}

function clipStepText(text: string): string {
  const normalized = text.replace(/\s+/g, " ").trim();
  return normalized.length > 240 ? `${normalized.slice(0, 240)}…` : normalized;
}

/**
 * The small, per-turn nudge that keeps execution on the plan without
 * re-injecting the whole document. Only the current unchecked step and the
 * progress count travel in the prompt.
 */
export function buildPlanStepReminder(
  snapshot: PlanSnapshot,
): string | undefined {
  if (!snapshot.exists || !snapshot.currentStep) return undefined;
  const step = snapshot.currentStep;
  return `Plan progress: ${snapshot.done}/${snapshot.total} steps done. Current step #${step.index}: ${clipStepText(step.text)}. Plan file: ${snapshot.relativePath}. When this step is finished, mark it done with UpdatePlan({ action: "check", step: ${step.index} }).`;
}

export function currentPlanStepReminder(
  options: PlanFileOptions = {},
): string | undefined {
  try {
    return buildPlanStepReminder(readPlanSnapshot(options));
  } catch {
    return undefined;
  }
}
