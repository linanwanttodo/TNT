import { randomUUID } from "crypto";

import type { WorkflowDispatch, WorkflowLimits } from "core/workflow/index.js";

import { formatWorkflowPlan } from "core/workflow/plan.js";
import {
  listWorkflowRuns,
  readWorkflowHistory,
  startWorkflowRun,
  stopWorkflowRun,
  type WorkflowHistoryEntry,
  type WorkflowRunRecord,
} from "core/workflow/runs.js";
import {
  listSavedWorkflows,
  readSavedWorkflow,
  type SavedWorkflow,
  type SavedWorkflowDirs,
} from "core/workflow/savedDefaults.js";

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

/** `1m 28s` / `40s` / `1h 2m`, for the /workflows detail lines. */
function formatElapsed(ms: number): string {
  const totalSeconds = Math.max(0, Math.round(ms / 1000));
  if (totalSeconds < 60) return `${totalSeconds}s`;
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  if (minutes < 60) return seconds ? `${minutes}m ${seconds}s` : `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest ? `${hours}h ${rest}m` : `${hours}h`;
}

/** `56.9k` / `637.5k` / `1.2m`, matching the progress bar's style. */
function formatTokens(count: number): string {
  if (count < 1000) return `${Math.round(count)}`;
  const [value, unit] =
    count >= 1_000_000 ? [count / 1_000_000, "m"] : [count / 1000, "k"];
  return `${Number.isInteger(value) ? value : value.toFixed(1)}${unit}`;
}

/** A running agent silent this long is named idle, as in the GUI. */
const AGENT_IDLE_THRESHOLD_MS = 10_000;
/** Agent rows per run in /workflows before folding into a count. */
const MAX_AGENT_ROWS = 20;

type RunAgents = WorkflowRunRecord["agents"];
interface RunGroup {
  title?: string;
  agents: RunAgents;
}

function formatPhaseHeader(
  group: { title: string; agents: RunAgents },
  now: number,
): string {
  const settled = group.agents.filter(
    (agent) => agent.status !== "running",
  ).length;
  const segments = [`${group.title} ${settled}/${group.agents.length}`];
  const reported = group.agents.filter((agent) => agent.tokens !== undefined);
  if (reported.length > 0) {
    segments.push(
      `${formatTokens(reported.reduce((sum, agent) => sum + (agent.tokens ?? 0), 0))} tokens`,
    );
  }
  if (group.agents.length > 0) {
    const start = Math.min(...group.agents.map((a) => a.startedAt));
    const end = Math.max(...group.agents.map((a) => a.finishedAt ?? now));
    segments.push(formatElapsed(end - start));
  }
  return `  ${segments.join(" · ")}`;
}

function formatAgentRow(agent: RunAgents[number], now: number): string {
  const segments = [agent.label ?? agent.agentType ?? agent.id];
  if (agent.model) segments.push(agent.model);
  if (agent.tokens !== undefined) {
    segments.push(`${formatTokens(agent.tokens)} tokens`);
  }
  if (agent.toolCalls.size > 0) {
    segments.push(
      `${agent.toolCalls.size} tool${agent.toolCalls.size === 1 ? "" : "s"}`,
    );
  }
  if (agent.status === "running") {
    const idle = now - agent.lastActivityAt;
    if (idle >= AGENT_IDLE_THRESHOLD_MS) {
      segments.push(`idle ${formatElapsed(idle)}`);
    }
  } else if (agent.status === "failed") {
    segments.push("failed");
  }
  segments.push(formatElapsed((agent.finishedAt ?? now) - agent.startedAt));
  return `    ${segments.join(" · ")}`;
}

/**
 * One run as a header plus phase/agent detail lines: settled/total,
 * elapsed and settled-token total on the header; per phase its own
 * settled/total, reported tokens and span; per agent its model,
 * tokens, idle time, tool count and elapsed — each segment only when
 * the event stream actually reported it (running agents have no live
 * token source, so their token segment appears at settle).
 */
function formatRun(record: WorkflowRunRecord, now: number): string {
  const elapsed = (record.finishedAt ?? now) - record.startedAt;
  const parts = [
    `${record.runId}  ${record.name}  ${record.status}`,
    `agents ${record.agentsFinished}/${record.agentsStarted}`,
    formatElapsed(elapsed),
  ];
  const tokens = record.result
    ? record.result.usage.promptTokens + record.result.usage.completionTokens
    : record.tokensUsed;
  if (tokens > 0) {
    parts.push(`${formatTokens(tokens)} tokens`);
  }
  if (record.agentsFailed > 0) {
    parts.push(`${record.agentsFailed} failed`);
  }
  if (record.result) {
    parts.push(`$${record.result.usage.costUsd.toFixed(4)}`);
  } else if (record.status === "running" && record.lastEvent) {
    parts.push(record.lastEvent);
  }
  const lines = [`- ${parts.join(" · ")}`];

  const phaseTitles = [...record.phases];
  for (const agent of record.agents) {
    if (agent.phase && !phaseTitles.includes(agent.phase)) {
      phaseTitles.push(agent.phase);
    }
  }
  const groups: RunGroup[] = phaseTitles.map((title) => ({
    title,
    agents: record.agents.filter((agent) => agent.phase === title),
  }));
  const unphased = record.agents.filter((agent) => !agent.phase);
  if (unphased.length > 0) {
    groups.push({ agents: unphased });
  }

  let rowsLeft = MAX_AGENT_ROWS;
  for (const group of groups) {
    if (group.title !== undefined) {
      lines.push(
        formatPhaseHeader({ title: group.title, agents: group.agents }, now),
      );
    }
    for (const agent of group.agents) {
      if (rowsLeft <= 0) break;
      rowsLeft -= 1;
      lines.push(formatAgentRow(agent, now));
    }
  }
  const hidden = record.agents.length - (MAX_AGENT_ROWS - rowsLeft);
  if (hidden > 0) {
    lines.push(`    … ${hidden} more agents`);
  }
  return lines.join("\n");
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
  const parts = [
    `${entry.runId}  ${entry.name ?? "workflow"}  ${entry.status}`,
    `agents ${entry.agentsFinished}/${entry.agentsStarted}`,
  ];
  if (entry.startedAt !== undefined && entry.finishedAt !== undefined) {
    parts.push(formatElapsed(entry.finishedAt - entry.startedAt));
  }
  if (entry.tokens > 0) {
    parts.push(`${formatTokens(entry.tokens)} tokens`);
  }
  parts.push(`$${entry.costUsd.toFixed(4)}`);
  return `- ${parts.join(" · ")}`;
}

export function handleWorkflowsCommand(deps: WorkflowCommandDeps = {}): string {
  const now = deps.now ? deps.now() : Date.now();
  const runs = listWorkflowRuns();
  const running = runs.filter((record) => record.status === "running");
  const recent = runs.filter((record) => record.status !== "running");
  const saved = listSavedWorkflows(deps.dirs);
  const history = readWorkflowHistory(deps.runsDir);

  const sections: string[] = [];
  sections.push(
    running.length
      ? `Running:\n${running.map((record) => formatRun(record, now)).join("\n")}`
      : "Running: none",
  );
  if (recent.length) {
    sections.push(
      `Recent (this session):\n${recent.map((record) => formatRun(record, now)).join("\n")}`,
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
