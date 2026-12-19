import { createHash } from "node:crypto";

import {
  parseWorkflowMeta,
  type WorkflowLimits,
  type WorkflowRunResult,
} from "core/workflow/index.js";

import { t } from "../i18n/index.js";
import { readSavedWorkflow } from "../workflow/saved.js";
import { formatWorkflowPlan } from "../workflow/plan.js";
import { hostWorkflowDispatch } from "../workflow/host.js";
import { startWorkflowRun } from "../workflow/runs.js";

import { resolveAgentState } from "./subagent.js";

import type { Tool, ToolRunContext } from "./types.js";

/**
 * The Workflow tool: the main agent writes an orchestration script, the
 * core runtime executes it in a sandbox, and each `agent()` call dispatches
 * an ordinary subagent through the host port (`workflow/host.ts`).
 *
 * Confirmation is the tool permission ask: Workflow's default policy is
 * "ask" (unlike Subagent's "allow"), and `preprocess` puts the plan —
 * the actual script (truncation marked), effective concurrency and
 * budget, with meta labelled script-declared/unverified — in the
 * permission preview, so the user approves what will really run before
 * any agent starts. A user who sets
 * Workflow to "allow" in their policies opts out of the card deliberately.
 *
 * Only the script's final return value comes back into this context;
 * intermediate agent results live in script variables. That is the whole
 * point of the tool, and why it beats dispatching members one by one and
 * reading every report.
 */

const MAX_RESULT_CHARS = 16000;

export const WORKFLOW_TOOL_META: Tool = {
  name: "Workflow",
  displayName: "Workflow",
  description: `Run a dynamic workflow: an orchestration script you write, executed by a sandboxed runtime that dispatches subagents. Use it for large fan-out or multi-stage work (audit many files, verify from several angles, migrate many call sites) where the plan is deterministic and intermediate results should NOT enter your context. For one delegated task use Subagent instead.

The script is an async function body (top-level await and return work). It has no filesystem, network, or shell access; every side effect goes through agent() and the subagent permission policy. Available globals:
- agent(prompt, opts?) -> the agent's final text, or a validated object when opts.schema (JSON Schema subset) is given. opts: { agentType?, model?, label?, phase?, schema?, isolation?: "worktree", retries? }. agentType names a configured/markdown/plugin agent or a team roster member (rosters are role templates; their restrictions apply). model overrides the model by configured name/id; an unknown model or agentType is an error, never a silent fallback. Write each prompt as a self-contained brief: the agent has not seen this conversation.
- parallel(thunks) -> barrier: run () => agent(...) thunks concurrently, resolve with all results in order.
- pipeline(items, ...stages) -> no barrier: each item flows through stage(item, originalItem, index) functions as soon as its previous stage finishes.
- phase(title) marks a stage for the timeline; log(message) records progress. Neither enters your context.
- args is the JSON value passed in the tool call; budget exposes remaining budget for the script to check.
- export const meta = { name, description?, phases? } at the top declares the plan shown on the confirmation card.

Limits: concurrency defaults to 8, at most 200 agents per run, and budgetUsd/budgetTokens caps abort in-flight agents and fail later agent() calls once reached. Set a budget for any large fan-out. Workflows cannot nest: dispatched agents do not have the Workflow tool; express depth with parallel/pipeline structure.

Only the script's return value comes back to you, plus a usage summary. Return a compact synthesis, not raw agent reports. The user confirms the plan (the actual script, effective concurrency and budget; meta is shown as script-declared) before the run starts. Saved workflows live in .tnt/workflows/<name>.ts (project) or ~/.tnt/workflows/<name>.ts (global) and can be run by passing name without a script.`,
  readonly: false,
  isBuiltIn: true,
  parameters: {
    type: "object",
    properties: {
      script: {
        type: "string",
        description:
          "The orchestration script (async function body using agent/parallel/pipeline/phase/log/args/budget). Omit only when name refers to a saved workflow.",
      },
      name: {
        type: "string",
        description:
          "Workflow name for the confirmation card and run ledger. Without a script, the saved workflow of this name is run.",
      },
      args: {
        type: "object",
        description: "JSON object exposed to the script as the args global.",
      },
      concurrency: {
        type: "number",
        description: "Max simultaneous agents. Default 8.",
      },
      maxAgents: {
        type: "number",
        description: "Max agent() calls in the run. Default 200.",
      },
      budgetUsd: {
        type: "number",
        description:
          "USD cap for the whole run; reaching it aborts in-flight agents.",
      },
      budgetTokens: {
        type: "number",
        description: "Token cap (prompt + completion) for the whole run.",
      },
    },
  },
  run: async () => "",
};

export interface WorkflowToolArgs {
  script?: unknown;
  name?: unknown;
  args?: unknown;
  /** Set by preprocess: hash of the exact script the user approved.
   * run() re-resolves a saved workflow and refuses if the file changed
   * between approval and execution. */
  confirmedScriptHash?: unknown;
  concurrency?: unknown;
  maxAgents?: unknown;
  budgetUsd?: unknown;
  budgetTokens?: unknown;
}

function positiveNumber(value: unknown, field: string): number | undefined {
  if (value === undefined || value === null) {
    return undefined;
  }
  if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) {
    throw new Error(t("workflow.positiveNumber", { field }));
  }
  return value;
}

export function resolveWorkflowToolInput(raw: WorkflowToolArgs): {
  script: string;
  name: string;
  args?: unknown;
  limits: WorkflowLimits;
} {
  const name =
    typeof raw.name === "string" && raw.name.trim()
      ? raw.name.trim()
      : undefined;
  let script =
    typeof raw.script === "string" && raw.script.trim()
      ? raw.script
      : undefined;
  if (!script) {
    if (!name) {
      throw new Error(t("workflow.needsScript"));
    }
    const saved = readSavedWorkflow(name);
    if (!saved) {
      throw new Error(t("workflow.noSaved", { name }));
    }
    script = saved.script;
  }
  const meta = parseWorkflowMeta(script);
  return {
    script,
    name: name ?? meta?.name ?? "workflow",
    args: raw.args,
    limits: {
      concurrency: positiveNumber(raw.concurrency, "concurrency"),
      maxAgents: positiveNumber(raw.maxAgents, "maxAgents"),
      budgetUsd: positiveNumber(raw.budgetUsd, "budgetUsd"),
      budgetTokens: positiveNumber(raw.budgetTokens, "budgetTokens"),
    },
  };
}

/** Final result + summary only; intermediate agent output never returns. */
export function formatWorkflowToolResult(result: WorkflowRunResult): string {
  const lines = [
    `Workflow run ${result.runId}: ${result.status}`,
    `Agents started: ${result.agentsStarted}` +
      (result.phases.length ? `; phases: ${result.phases.join(" → ")}` : ""),
    `Usage: ${result.usage.promptTokens} prompt + ${result.usage.completionTokens} completion tokens, $${result.usage.costUsd.toFixed(4)}`,
  ];
  if (result.error) {
    lines.push(`Error: ${result.error}`);
  }
  if (result.status === "completed") {
    const rendered =
      typeof result.result === "string"
        ? result.result
        : JSON.stringify(result.result ?? null, null, 2);
    lines.push(
      "",
      "Result:",
      rendered.length > MAX_RESULT_CHARS
        ? `${rendered.slice(0, MAX_RESULT_CHARS)}\n[... result truncated at ${MAX_RESULT_CHARS} characters; return a more compact synthesis from the script]`
        : rendered,
    );
  }
  return lines.join("\n");
}

export const workflowTool = async (): Promise<Tool> => ({
  ...WORKFLOW_TOOL_META,
  preprocess: async (args: WorkflowToolArgs) => {
    const input = resolveWorkflowToolInput(args);
    return {
      // Pin the approved script by hash: a saved workflow file edited
      // between the confirmation card and execution must not run
      // unreviewed (run() verifies and refuses on mismatch).
      args: {
        ...(args as Record<string, unknown>),
        confirmedScriptHash: createHash("sha256")
          .update(input.script)
          .digest("hex"),
      },
      preview: [
        {
          type: "text" as const,
          content: formatWorkflowPlan({
            name: input.name,
            meta: parseWorkflowMeta(input.script),
            limits: input.limits,
            script: input.script,
            args: input.args,
          }),
        },
      ],
    };
  },
  run: async (args: WorkflowToolArgs, context?: ToolRunContext) => {
    const input = resolveWorkflowToolInput(args);
    if (
      typeof args.confirmedScriptHash === "string" &&
      createHash("sha256").update(input.script).digest("hex") !==
        args.confirmedScriptHash
    ) {
      throw new Error(
        "The saved workflow changed after it was approved; review the updated script and confirm again before running it.",
      );
    }
    const record = startWorkflowRun({
      script: input.script,
      args: input.args,
      name: input.name,
      limits: input.limits,
      dispatch: hostWorkflowDispatch(resolveAgentState),
      signal: context?.signal,
    });
    const result = await record.promise;
    return formatWorkflowToolResult(result);
  },
});
