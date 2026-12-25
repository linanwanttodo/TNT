import type { PermissionMode } from "../../permissions/types.js";
import type { RealmId } from "../../realm/realmTree.js";
import type { ModelServiceState } from "../../services/types.js";
import type { AgentRunContext } from "../runContext.js";

import {
  pruneSubagentLedger,
  updateSubagentLedgerEntry,
  upsertSubagentLedgerEntry,
} from "./ledger.js";

export type SubagentRunStatus =
  "pending" | "running" | "waiting_input" | "done" | "failed" | "cancelled";

export interface SubagentRuntimeConfig {
  maxTurns?: number;
  allowedTools?: readonly string[];
  permissionMode?: PermissionMode;
  skills?: readonly string[];
  isolation?: "worktree";
}

export interface SubagentRun {
  readonly runId: string;
  readonly sessionId: string;
  readonly parentSessionId: string;
  readonly realmId: RealmId;
  readonly agentType: string;
  readonly agent: ModelServiceState;
  parentContext?: AgentRunContext;
  readonly maxDelegationDepth?: number;
  readonly config?: SubagentRuntimeConfig;
  readonly parentAbortController: AbortController;
  abortController: AbortController;
  readonly createdAt: number;
  updatedAt: number;
  status: SubagentRunStatus;
  pendingMessages: string[];
  teamRunId?: string;
  result?: { success: boolean; response: string; error?: string };
}

const runs = new Map<string, SubagentRun>();

/** Settled runs stay readable for TaskOutput and steering lookups. */
export const MAX_SETTLED_SUBAGENT_RUNS = 50;

function isSettled(status: SubagentRunStatus): boolean {
  return status === "done" || status === "failed" || status === "cancelled";
}

/**
 * Drops the oldest settled runs once more than the cap is held, so a long
 * session that delegates repeatedly does not keep every finished child's
 * result and parent context alive.
 */
function pruneSettledRuns(): void {
  const settled = [...runs.values()].filter((run) => isSettled(run.status));
  if (settled.length <= MAX_SETTLED_SUBAGENT_RUNS) return;
  settled.sort((left, right) => left.updatedAt - right.updatedAt);
  const excess = settled.length - MAX_SETTLED_SUBAGENT_RUNS;
  for (const run of settled.slice(0, excess)) {
    runs.delete(run.runId);
  }
}

let sequence = 0;

export function createSubagentRun(input: {
  sessionId: string;
  parentSessionId: string;
  realmId: RealmId;
  agent: ModelServiceState;
  parentContext?: AgentRunContext;
  maxDelegationDepth?: number;
  config?: SubagentRuntimeConfig;
  abortController?: AbortController;
  parentAbortController?: AbortController;
  teamRunId?: string;
}): SubagentRun {
  sequence += 1;
  const now = Date.now();
  const run: SubagentRun = {
    runId: `run-${sequence}-${input.sessionId}`,
    sessionId: input.sessionId,
    parentSessionId: input.parentSessionId,
    realmId: input.realmId,
    agentType: input.agent.model?.name ?? "agent",
    agent: input.agent,
    parentContext: input.parentContext,
    maxDelegationDepth: input.maxDelegationDepth,
    config: input.config,
    parentAbortController: input.parentAbortController ?? new AbortController(),
    abortController: input.abortController ?? new AbortController(),
    createdAt: now,
    updatedAt: now,
    status: "pending",
    pendingMessages: [],
    teamRunId: input.teamRunId,
  };
  runs.set(run.runId, run);
  upsertSubagentLedgerEntry({
    runId: run.runId,
    sessionId: run.sessionId,
    parentSessionId: run.parentSessionId,
    realmId: run.realmId,
    agentType: run.agentType,
    createdAt: run.createdAt,
    updatedAt: run.updatedAt,
    status: run.status,
    pendingMessages: [],
    ...(run.teamRunId ? { teamRunId: run.teamRunId } : {}),
  });
  pruneSubagentLedger();
  pruneSettledRuns();
  return run;
}

export function getSubagentRun(runId: string): SubagentRun | undefined {
  return runs.get(runId);
}

export function findSubagentRunBySessionId(
  sessionId: string,
): SubagentRun | undefined {
  return [...runs.values()].find((run) => run.sessionId === sessionId);
}

export function listSubagentRuns(parentSessionId?: string): SubagentRun[] {
  return [...runs.values()].filter(
    (run) =>
      parentSessionId === undefined || run.parentSessionId === parentSessionId,
  );
}

export function updateSubagentRun(
  runId: string,
  updates: Partial<
    Pick<
      SubagentRun,
      | "status"
      | "pendingMessages"
      | "teamRunId"
      | "result"
      | "updatedAt"
      | "abortController"
    >
  >,
): SubagentRun | undefined {
  const run = runs.get(runId);
  if (!run) return undefined;
  Object.assign(run, updates, { updatedAt: Date.now() });
  updateSubagentLedgerEntry(run.runId, {
    status: run.status,
    pendingMessages: run.pendingMessages,
    ...(run.teamRunId ? { teamRunId: run.teamRunId } : {}),
    ...(run.result ? { result: run.result } : {}),
  });
  if (isSettled(run.status)) {
    // A settled run keeps its parent context and queued messages until
    // pruneSettledRuns drops it: a message queued as the child settles is
    // still delivered on the next resume, and the parent context keeps the
    // delegation depth bound for a resumed run.
    pruneSettledRuns();
  }
  return run;
}

export function clearSubagentRuns(): void {
  runs.clear();
  sequence = 0;
}
