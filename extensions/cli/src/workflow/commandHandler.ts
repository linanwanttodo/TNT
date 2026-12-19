import { randomUUID } from "crypto";

import type { WorkflowDispatch, WorkflowLimits } from "core/workflow/index.js";

import { formatWorkflowPlan } from "./plan.js";
import {
  listWorkflowRuns,
  readWorkflowHistory,
  startWorkflowRun,
  stopWorkflowRun,
  type WorkflowHistoryEntry,
  type WorkflowRunRecord,
} from "./runs.js";
import {
  listSavedWorkflows,
  readSavedWorkflow,
  type SavedWorkflow,
  type SavedWorkflowDirs,
} from "./saved.js";

/**
 * `/workflow` and `/workflows` behavior, separated from the slash-command
 * plumbing so it can be tested with injected storage and dispatch.
 *
 * Running a saved workflow is a two-step confirm: `/workflow <name>` shows
 * the plan and a one-time token; `/workflow confirm <token>` starts the run
 * in the background (so `/workflows` can watch it and `/workflow stop
 * <runId>` can cancel it). Free-text tasks are never executed directly —
 * the handler points the user at the main agent, which writes the script
 * and calls the Workflow tool under its permission confirmation.
 */
export interface WorkflowCommandDeps {
  dirs?: SavedWorkflowDirs;
  runsDir?: string;
  dispatch?: WorkflowDispatch;
  limits?: WorkflowLimits;
  now?: () => number;
  /** Skip the post-run retention sweep (tests). */
  skipPrune?: boolean;
}

interface PendingConfirmation {
  name: string;
  script: string;
  args?: unknown;
  expiresAt: number;
}

const CONFIRM_TTL_MS = 5 * 60 * 1000;

const pending = new Map<string, PendingConfirmation>();

/** Test seam: forget pending confirmations. */
export function clearPendingConfirmationsForTest(): void {
  pending.clear();
}

function formatRun(record: WorkflowRunRecord): string {
  const parts = [
    `${record.runId}  ${record.name}  ${record.status}`,
    `agents ${record.agentsFinished}/${record.agentsStarted}`,
  ];
  if (record.phases.length) {
    parts.push(`phases: ${record.phases.join(" → ")}`);
  }
  if (record.status === "running" && record.lastEvent) {
    parts.push(record.lastEvent);
  }
  if (record.result) {
    parts.push(`$${record.result.usage.costUsd.toFixed(4)}`);
  }
  return `- ${parts.join(" · ")}`;
}

function formatSaved(workflow: SavedWorkflow): string {
  const description = workflow.meta?.description
    ? ` — ${workflow.meta.description}`
    : "";
  const phases = workflow.meta?.phases?.length
    ? ` [${workflow.meta.phases.join(" → ")}]`
    : "";
  return `- ${workflow.name} (${workflow.scope})${description}${phases}`;
}

function formatHistory(entry: WorkflowHistoryEntry): string {
  return `- ${entry.runId}  ${entry.name ?? "workflow"}  ${entry.status} · agents ${entry.agentsStarted} · $${entry.costUsd.toFixed(4)}`;
}

export function handleWorkflowsCommand(deps: WorkflowCommandDeps = {}): string {
  const runs = listWorkflowRuns();
  const running = runs.filter((record) => record.status === "running");
  const recent = runs.filter((record) => record.status !== "running");
  const saved = listSavedWorkflows(deps.dirs);
  const history = readWorkflowHistory(deps.runsDir);

  const sections: string[] = [];
  sections.push(
    running.length
      ? `Running:\n${running.map(formatRun).join("\n")}`
      : "Running: none",
  );
  if (recent.length) {
    sections.push(
      `Recent (this session):\n${recent.map(formatRun).join("\n")}`,
    );
  }
  sections.push(
    saved.length
      ? `Saved workflows:\n${saved.map(formatSaved).join("\n")}`
      : "Saved workflows: none (.tnt/workflows/*.ts or ~/.tnt/workflows/*.ts)",
  );
  if (history.length) {
    sections.push(`History:\n${history.map(formatHistory).join("\n")}`);
  }
  sections.push(
    "Run one with /workflow <name> [jsonArgs]; stop one with /workflow stop <runId>.",
  );
  return sections.join("\n\n");
}

function freeTextGuidance(task: string): string {
  return [
    `Not running "${task}" directly: a workflow is a script the main agent writes and you confirm.`,
    "Ask the agent, for example:",
    `  Use the Workflow tool to: ${task}`,
    "It will write an orchestration script (agent/parallel/pipeline/phase), show you the plan — phases, concurrency, budget — for confirmation, and only the final synthesis will come back into the conversation.",
    "To reuse a script, save it as .tnt/workflows/<name>.ts (project) or ~/.tnt/workflows/<name>.ts (global) with an `export const meta = { name, description, phases }` declaration, then run /workflow <name>.",
  ].join("\n");
}

export function handleWorkflowCommand(
  args: string[],
  deps: WorkflowCommandDeps = {},
): string {
  const now = deps.now ? deps.now() : Date.now();
  const [first, ...rest] = args;

  if (!first) {
    return handleWorkflowsCommand(deps);
  }

  if (first === "stop") {
    const runId = rest[0];
    if (!runId) {
      return "Usage: /workflow stop <runId> (see /workflows).";
    }
    return stopWorkflowRun(runId)
      ? `Stopping workflow run ${runId}.`
      : `No running workflow with id ${runId}.`;
  }

  if (first === "confirm") {
    const token = rest[0];
    const confirmation = token ? pending.get(token) : undefined;
    if (token) {
      pending.delete(token);
    }
    if (!confirmation || confirmation.expiresAt < now) {
      return "That confirmation token is unknown or expired. Run /workflow <name> again to see a fresh plan.";
    }
    if (!deps.dispatch) {
      return "Workflow dispatch is not wired in this surface.";
    }
    const record = startWorkflowRun({
      script: confirmation.script,
      args: confirmation.args,
      name: confirmation.name,
      limits: deps.limits,
      dispatch: deps.dispatch,
      runsDir: deps.runsDir,
      skipPrune: deps.skipPrune,
    });
    return [
      `Workflow "${confirmation.name}" started in the background: ${record.runId}`,
      "Watch it with /workflows; cancel with /workflow stop " +
        record.runId +
        ".",
    ].join("\n");
  }

  // A single token naming a saved workflow (plus optional JSON args) is a
  // run request; anything else is a free-text task for the main agent.
  const saved = (() => {
    try {
      return readSavedWorkflow(first, deps.dirs);
    } catch {
      return null;
    }
  })();
  if (!saved) {
    return freeTextGuidance(args.join(" "));
  }

  let parsedArgs: unknown;
  if (rest.length) {
    const joined = rest.join(" ");
    // "/workflow audit the whole repo" is a free-text task that happens to
    // start with a saved name, not a run with broken args. Only text that
    // looks like JSON is treated as args (and then must parse).
    if (
      !/^[{["\d-]/.test(joined) &&
      joined !== "true" &&
      joined !== "false" &&
      joined !== "null"
    ) {
      return freeTextGuidance(args.join(" "));
    }
    try {
      parsedArgs = JSON.parse(joined);
    } catch {
      return `Could not parse JSON args for /workflow ${first}: ${joined}`;
    }
  }

  const token = randomUUID().slice(0, 8);
  pending.set(token, {
    name: saved.name,
    script: saved.script,
    args: parsedArgs,
    expiresAt: now + CONFIRM_TTL_MS,
  });
  return [
    formatWorkflowPlan({
      name: saved.name,
      meta: saved.meta,
      limits: deps.limits,
      script: saved.script,
      args: parsedArgs,
    }),
    `Source: ${saved.filePath} (${saved.scope})`,
    "",
    `Confirm within 5 minutes with: /workflow confirm ${token}`,
  ].join("\n");
}
