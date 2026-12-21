import type { WorkflowAgentState } from "../../redux/slices/workflowSlice";

/**
 * Aggregates over a set of workflow agents (one phase, or a whole run),
 * derived only from fields the events actually carried:
 * - `settled` counts completed + failed + cancelled, so the
 *   settled/total fraction can reach the total even with failures
 *   (failures are also counted separately for display).
 * - `tokens` sums usage of agents that reported it; `tokensReported`
 *   distinguishes "no agent has reported usage yet" (show nothing)
 *   from a reported total. Running agents have no live usage source,
 *   so mid-run this is the settled agents' total, never an estimate.
 * - `elapsedMs` spans the earliest agent start to the latest finish
 *   (or `now` while any agent still runs); undefined with no starts.
 */
export interface WorkflowAgentSummary {
  total: number;
  settled: number;
  completed: number;
  failed: number;
  running: number;
  tokensReported: boolean;
  tokens: number;
  costUsd: number;
  elapsedMs?: number;
}

export function summarizeAgents(
  agents: readonly WorkflowAgentState[],
  now: number,
): WorkflowAgentSummary {
  let settled = 0;
  let completed = 0;
  let failed = 0;
  let running = 0;
  let tokensReported = false;
  let tokens = 0;
  let costUsd = 0;
  let earliestStart: number | undefined;
  let latestEnd: number | undefined;
  for (const agent of agents) {
    if (agent.status === "completed") {
      completed += 1;
      settled += 1;
    } else if (agent.status === "failed") {
      failed += 1;
      settled += 1;
    } else if (agent.status === "cancelled") {
      settled += 1;
    } else if (agent.status === "running") {
      running += 1;
    }
    if (agent.usage) {
      tokensReported = true;
      tokens +=
        (agent.usage.promptTokens ?? 0) + (agent.usage.completionTokens ?? 0);
      costUsd += agent.usage.costUsd ?? 0;
    }
    if (agent.startedAt !== undefined) {
      earliestStart =
        earliestStart === undefined
          ? agent.startedAt
          : Math.min(earliestStart, agent.startedAt);
      const end = agent.finishedAt ?? now;
      latestEnd = latestEnd === undefined ? end : Math.max(latestEnd, end);
    }
  }
  return {
    total: agents.length,
    settled,
    completed,
    failed,
    running,
    tokensReported,
    tokens,
    costUsd,
    elapsedMs:
      earliestStart !== undefined && latestEnd !== undefined
        ? Math.max(0, latestEnd - earliestStart)
        : undefined,
  };
}

/** A running agent with no event for this long is shown as idle. */
export const AGENT_IDLE_THRESHOLD_MS = 10_000;

/**
 * How long a running agent has been silent, from its newest event
 * (start, progress, tool call). Undefined when not running, when no
 * timestamp is known, or while activity is fresher than the threshold
 * — idle is derived from real event times, never a heartbeat guess.
 */
export function agentIdleMs(
  agent: WorkflowAgentState,
  now: number,
): number | undefined {
  if (agent.status !== "running") {
    return undefined;
  }
  const lastActivity = agent.lastActivityAt ?? agent.startedAt;
  if (lastActivity === undefined) {
    return undefined;
  }
  const idle = now - lastActivity;
  return idle >= AGENT_IDLE_THRESHOLD_MS ? idle : undefined;
}

/** Prompt + completion tokens for one agent, when usage was reported. */
export function agentTokens(agent: WorkflowAgentState): number | undefined {
  if (!agent.usage) {
    return undefined;
  }
  return (agent.usage.promptTokens ?? 0) + (agent.usage.completionTokens ?? 0);
}
