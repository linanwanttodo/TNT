import {
  WORKFLOW_DEFAULT_CONCURRENCY,
  WORKFLOW_DEFAULT_MAX_AGENTS,
  type WorkflowLimits,
  type WorkflowMeta,
} from "core/workflow/index.js";

/**
 * The confirmation text for a workflow run, shared by the Workflow tool's
 * permission preview and the `/workflow <name>` two-step confirm, so both
 * surfaces promise the user the same facts.
 *
 * The script's self-declared `meta` (name/description/phases) is labelled
 * as unverified: a script can declare benign phases and do something
 * else entirely. The actual script source is therefore included (head +
 * tail when truncated, with the omission marked), together with the
 * effective concurrency/agent/budget limits after the runtime's
 * normalization, so the user approves what will really run.
 */

const SCRIPT_HEAD_CHARS = 3000;
const SCRIPT_TAIL_CHARS = 1000;

function effectiveLimits(limits: WorkflowLimits): {
  concurrency: number;
  maxAgents: number;
  budgetUsd?: number;
  budgetTokens?: number;
} {
  // Mirror core runtime normalizeLimits so the card shows the values
  // that will actually be enforced, not the raw request.
  const positiveInt = (value: unknown, fallback: number, min: number) =>
    typeof value === "number" && Number.isFinite(value)
      ? Math.max(min, Math.floor(value))
      : fallback;
  const budget = (value: unknown) =>
    typeof value === "number" && Number.isFinite(value) && value >= 0
      ? value
      : undefined;
  return {
    concurrency: positiveInt(
      limits.concurrency,
      WORKFLOW_DEFAULT_CONCURRENCY,
      1,
    ),
    maxAgents: positiveInt(limits.maxAgents, WORKFLOW_DEFAULT_MAX_AGENTS, 0),
    budgetUsd: budget(limits.budgetUsd),
    budgetTokens: budget(limits.budgetTokens),
  };
}

function scriptSection(script: string): string[] {
  const total = script.length;
  if (total <= SCRIPT_HEAD_CHARS + SCRIPT_TAIL_CHARS) {
    return [`Script (${total} chars):`, script];
  }
  const omitted = total - SCRIPT_HEAD_CHARS - SCRIPT_TAIL_CHARS;
  return [
    `Script (${total} chars, truncated for display — ${omitted} chars omitted in the middle; review the full script before approving if the omitted part matters):`,
    script.slice(0, SCRIPT_HEAD_CHARS),
    `…[${omitted} chars omitted]…`,
    script.slice(total - SCRIPT_TAIL_CHARS),
  ];
}

export function formatWorkflowPlan(options: {
  name: string;
  meta?: WorkflowMeta;
  limits?: WorkflowLimits;
  /** The actual script that will run; shown verbatim (truncated). */
  script?: string;
  /** The args value exposed to the script; shown so approval covers it. */
  args?: unknown;
}): string {
  const limits = effectiveLimits(options.limits ?? {});
  const lines = [`Workflow: ${options.name}`];
  if (options.meta?.description || options.meta?.phases?.length) {
    lines.push(
      "Declared by the script itself (meta, not verified — the script below is what actually runs):",
    );
    if (options.meta.description) {
      lines.push(`  ${options.meta.description}`);
    }
    if (options.meta.phases?.length) {
      lines.push(`  Phases: ${options.meta.phases.join(" → ")}`);
    }
  }
  lines.push(
    `Concurrency: ${limits.concurrency}, max agents: ${limits.maxAgents}`,
  );
  const budgets: string[] = [];
  if (limits.budgetUsd !== undefined) {
    budgets.push(`$${limits.budgetUsd}`);
  }
  if (limits.budgetTokens !== undefined) {
    budgets.push(`${limits.budgetTokens} tokens`);
  }
  lines.push(
    budgets.length
      ? `Budget cap: ${budgets.join(", ")} (dispatches reserve budget up front and usage is booked as reported, including failed agents; at most one agent beyond the reserved estimate can cross the cap)`
      : "Budget cap: none set (agent-count cap still applies)",
  );
  lines.push(
    "Agents run as subagents under the session permission policy; " +
      "intermediate results stay in the script, only the final result returns.",
  );
  if (options.args !== undefined) {
    let rendered: string;
    try {
      rendered = JSON.stringify(options.args, null, 2) ?? String(options.args);
    } catch {
      rendered = String(options.args);
    }
    lines.push(
      "",
      `Args (exposed to the script as the args global):`,
      rendered.length > 2000
        ? `${rendered.slice(0, 2000)}\n…[args truncated for display, ${rendered.length} chars total]`
        : rendered,
    );
  }
  if (options.script !== undefined) {
    lines.push("", ...scriptSection(options.script));
  }
  return lines.join("\n");
}
