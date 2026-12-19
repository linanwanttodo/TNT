import {
  WORKFLOW_DEFAULT_CONCURRENCY,
  WORKFLOW_DEFAULT_MAX_AGENTS,
  type WorkflowLimits,
  type WorkflowMeta,
} from "core/workflow/index.js";

/**
 * The confirmation text for a workflow run, shared by the Workflow tool's
 * permission preview and the `/workflow <name>` two-step confirm, so both
 * surfaces promise the user the same facts: name, phases, concurrency and
 * budget caps.
 */
export function formatWorkflowPlan(options: {
  name: string;
  meta?: WorkflowMeta;
  limits?: WorkflowLimits;
}): string {
  const limits = options.limits ?? {};
  const lines = [`Workflow: ${options.name}`];
  if (options.meta?.description) {
    lines.push(options.meta.description);
  }
  if (options.meta?.phases?.length) {
    lines.push(`Phases: ${options.meta.phases.join(" → ")}`);
  }
  lines.push(
    `Concurrency: ${limits.concurrency ?? WORKFLOW_DEFAULT_CONCURRENCY}, ` +
      `max agents: ${limits.maxAgents ?? WORKFLOW_DEFAULT_MAX_AGENTS}`,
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
      ? `Budget cap: ${budgets.join(", ")}`
      : "Budget cap: none set (agent-count cap still applies)",
  );
  lines.push(
    "Agents run as subagents under the session permission policy; " +
      "intermediate results stay in the script, only the final result returns.",
  );
  return lines.join("\n");
}
