import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

import {
  createJsonlLedger,
  parseWorkflowMeta,
  readWorkflowLedger,
  runWorkflow,
  type WorkflowDispatch,
  type WorkflowEvent,
  type WorkflowLimits,
  type WorkflowMeta,
  type WorkflowRunResult,
  type WorkflowRunStatus,
} from "core/workflow/index.js";

import { maybePruneSubagentSessions } from "./maintenance.js";
import { workflowRunsDir } from "./saved.js";

/**
 * In-memory registry of workflow runs in this process, plus the on-disk
 * ledger history. The Workflow tool awaits its run; `/workflow <name>`
 * starts one in the background so `/workflows` can watch it and
 * `/workflow stop <runId>` can cancel it. Finished runs stay listed (the
 * most recent {@link MAX_REMEMBERED_RUNS}) until the process exits; the
 * JSONL ledger under `<globalDir>/workflows/runs/` is the durable record.
 */
export interface WorkflowAgentRecord {
  id: string;
  label?: string;
  phase?: string;
  agentType?: string;
  /** Resolved model once reported; the script's ask before that. */
  model?: string;
  status: "running" | "completed" | "failed";
  startedAt: number;
  finishedAt?: number;
  /** Newest agent event time; idle is derived from this. */
  lastActivityAt: number;
  /** Tool calls reported by the host, by id (count = size). */
  toolCalls: Map<string, { name: string; status: string }>;
  /** Prompt + completion tokens, once usage settles. */
  tokens?: number;
  costUsd?: number;
  error?: string;
}

export interface WorkflowRunRecord {
  runId: string;
  name: string;
  status: "running" | WorkflowRunStatus;
  startedAt: number;
  finishedAt?: number;
  phases: string[];
  /** The phase the script is in now; `phases` keeps first-visit order. */
  currentPhase?: string;
  agentsStarted: number;
  /** Settled agents, finished and failed alike. */
  agentsFinished: number;
  agentsFailed: number;
  /** Prompt + completion tokens reported by settled agents so far. */
  tokensUsed: number;
  /** Per-agent detail in start order, from the event stream. */
  agents: WorkflowAgentRecord[];
  lastEvent?: string;
  result?: WorkflowRunResult;
  abortController: AbortController;
  promise: Promise<WorkflowRunResult>;
}

export interface StartWorkflowRunOptions {
  script: string;
  args?: unknown;
  /** Display name; overrides meta.name. */
  name?: string;
  limits?: WorkflowLimits;
  /** Caller cancellation (the tool call's signal), bridged into the run. */
  signal?: AbortSignal;
  /** The host port; surfaces inject `hostWorkflowDispatch(...)`. */
  dispatch: WorkflowDispatch;
  /** Ledger directory; defaults to `<globalDir>/workflows/runs`. */
  runsDir?: string;
  /** Test seam: skip the retention sweep after the run. */
  skipPrune?: boolean;
}

const MAX_REMEMBERED_RUNS = 20;

const records = new Map<string, WorkflowRunRecord>();

/**
 * Change notification for live surfaces (the composer's progress bar).
 * Every run event bumps the version and wakes subscribers, so a view can
 * `useSyncExternalStore(subscribeWorkflowRuns, getWorkflowRunsVersion)`
 * and then read {@link listWorkflowRuns} — no polling, no ledger reads.
 * Only workflow runs notify: an ordinary subagent dispatch never touches
 * this registry, so it can never light the workflow progress bar.
 */
const listeners = new Set<() => void>();
let runsVersion = 0;

function notifyWorkflowRunsChanged(): void {
  runsVersion += 1;
  for (const listener of listeners) {
    try {
      listener();
    } catch {
      // A broken subscriber must not break the run reporting to it.
    }
  }
}

export function subscribeWorkflowRuns(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getWorkflowRunsVersion(): number {
  return runsVersion;
}

function describeEvent(event: WorkflowEvent): string {
  switch (event.type) {
    case "phase":
      return `phase: ${event.title}`;
    case "log":
      return `log: ${event.message}`;
    case "agent_started":
      return `agent started: ${event.label ?? event.agentType ?? event.id}`;
    case "agent_progress":
      return event.toolCall
        ? `agent tool: ${event.toolCall.name} ${event.toolCall.status}`
        : "agent progress";
    case "agent_finished":
      return `agent finished: ${event.id}`;
    case "agent_failed":
      return `agent failed: ${event.error}`;
    case "run_started":
      return "run started";
    case "run_finished":
      return `run ${event.status}`;
    default:
      // The switch covers the whole union; keep the fallback readable if a
      // host emits a newer event type than this build knows.
      return (event as { type: string }).type;
  }
}

export function startWorkflowRun(
  options: StartWorkflowRunOptions,
): WorkflowRunRecord {
  const runId = `wf-${randomUUID().slice(0, 8)}`;
  const meta: WorkflowMeta | undefined = parseWorkflowMeta(options.script);
  const name = options.name ?? meta?.name ?? "workflow";
  const abortController = new AbortController();
  if (options.signal) {
    if (options.signal.aborted) {
      abortController.abort();
    } else {
      options.signal.addEventListener("abort", () => abortController.abort(), {
        once: true,
      });
    }
  }

  const record: WorkflowRunRecord = {
    runId,
    name,
    status: "running",
    startedAt: Date.now(),
    phases: [],
    agentsStarted: 0,
    agentsFinished: 0,
    agentsFailed: 0,
    tokensUsed: 0,
    agents: [],
    abortController,
    // Replaced below, once the record exists for onEvent to close over.
    promise: Promise.resolve(undefined as never),
  };

  const runsDir = options.runsDir ?? workflowRunsDir();
  const ledger = createJsonlLedger(path.join(runsDir, `${runId}.jsonl`));

  record.promise = runWorkflow({
    script: options.script,
    args: options.args,
    meta: meta ? { ...meta, name } : { name },
    limits: options.limits,
    signal: abortController.signal,
    dispatch: options.dispatch,
    ledger,
    runId,
    onEvent: (event: WorkflowEvent) => {
      record.lastEvent = describeEvent(event);
      if (event.type === "phase") {
        record.currentPhase = event.title;
        if (!record.phases.includes(event.title)) {
          record.phases.push(event.title);
        }
      }
      if (event.type === "agent_started") {
        record.agentsStarted += 1;
        record.agents.push({
          id: event.id,
          label: event.label,
          phase: event.phase ?? record.currentPhase,
          agentType: event.agentType,
          model: event.model,
          status: "running",
          startedAt: event.timestamp,
          lastActivityAt: event.timestamp,
          toolCalls: new Map(),
        });
      }
      if (event.type === "agent_progress") {
        const agent = record.agents.find((entry) => entry.id === event.id);
        if (agent && agent.status === "running") {
          agent.lastActivityAt = Math.max(
            agent.lastActivityAt,
            event.timestamp,
          );
          if (event.model) agent.model = event.model;
          if (event.toolCall) {
            agent.toolCalls.set(event.toolCall.id, {
              name: event.toolCall.name,
              status: event.toolCall.status,
            });
          }
        }
      }
      if (event.type === "agent_finished" || event.type === "agent_failed") {
        record.agentsFinished += 1;
        if (event.type === "agent_failed") record.agentsFailed += 1;
        // Failed agents spent tokens too; book both alike.
        const tokens =
          (event.usage?.promptTokens ?? 0) +
          (event.usage?.completionTokens ?? 0);
        record.tokensUsed += tokens;
        const agent = record.agents.find((entry) => entry.id === event.id);
        if (agent) {
          agent.status =
            event.type === "agent_finished" ? "completed" : "failed";
          agent.finishedAt = event.timestamp;
          agent.lastActivityAt = Math.max(
            agent.lastActivityAt,
            event.timestamp,
          );
          if (event.model) agent.model = event.model;
          for (const call of event.toolCalls ?? []) {
            agent.toolCalls.set(call.id, {
              name: call.name,
              status: call.status,
            });
          }
          if (event.usage) {
            agent.tokens = tokens;
            agent.costUsd = event.usage.costUsd;
          }
          if (event.type === "agent_failed") agent.error = event.error;
        }
      }
      notifyWorkflowRunsChanged();
    },
  }).then(
    (result: WorkflowRunResult) => {
      record.status = result.status;
      record.finishedAt = Date.now();
      record.result = result;
      notifyWorkflowRunsChanged();
      if (!options.skipPrune) {
        maybePruneSubagentSessions();
      }
      return result;
    },
    (error: unknown) => {
      // runWorkflow reports script failures in its result; a rejection here
      // is a host bug, still recorded so /workflows can show it.
      record.status = "failed";
      record.finishedAt = Date.now();
      notifyWorkflowRunsChanged();
      throw error;
    },
  );
  // Background runs (slash command) may have no awaiter; keep an unhandled
  // rejection from taking the process down. Awaiters still see it.
  record.promise.catch(() => {});

  records.set(runId, record);
  const finished = [...records.values()].filter(
    (candidate) => candidate.status !== "running",
  );
  for (const stale of finished.slice(
    0,
    Math.max(0, finished.length - MAX_REMEMBERED_RUNS),
  )) {
    records.delete(stale.runId);
  }
  // run_started may already have fired (and notified) before the record
  // entered the registry; this wake is the one subscribers can act on.
  notifyWorkflowRunsChanged();
  return record;
}

export function listWorkflowRuns(): WorkflowRunRecord[] {
  return [...records.values()].sort((a, b) => b.startedAt - a.startedAt);
}

export function getWorkflowRun(runId: string): WorkflowRunRecord | undefined {
  return records.get(runId);
}

/** Cancel a running workflow. Returns false when unknown or settled. */
export function stopWorkflowRun(runId: string): boolean {
  const record = records.get(runId);
  if (!record || record.status !== "running") {
    return false;
  }
  record.abortController.abort();
  return true;
}

/** Test seam: forget every remembered run. */
export function clearWorkflowRunsForTest(): void {
  records.clear();
  notifyWorkflowRunsChanged();
}

export interface WorkflowHistoryEntry {
  runId: string;
  name?: string;
  status: string;
  agentsStarted: number;
  /** Settled agents (finished + failed) from the ledger. */
  agentsFinished: number;
  /** Prompt + completion tokens booked in the ledger, failures included. */
  tokens: number;
  costUsd: number;
  startedAt?: number;
  finishedAt?: number;
}

/** Recent runs from the ledger directory, newest first. */
export function readWorkflowHistory(
  runsDir: string = workflowRunsDir(),
  limit = 10,
): WorkflowHistoryEntry[] {
  let files: string[];
  try {
    files = fs
      .readdirSync(runsDir)
      .filter((entry) => entry.endsWith(".jsonl"))
      .map((entry) => path.join(runsDir, entry))
      .sort((a, b) => fs.statSync(b).mtimeMs - fs.statSync(a).mtimeMs)
      .slice(0, limit);
  } catch {
    return [];
  }
  return files.map((file) => {
    const events = readWorkflowLedger(file);
    const started = events.find(
      (event: WorkflowEvent & { runId?: string }) =>
        event.type === "run_started",
    );
    const finished = [...events]
      .reverse()
      .find((event) => event.type === "run_finished");
    let costUsd = 0;
    let tokens = 0;
    let agentsFinished = 0;
    for (const event of events) {
      if (event.type === "agent_finished" || event.type === "agent_failed") {
        agentsFinished += 1;
        costUsd += event.usage?.costUsd ?? 0;
        tokens +=
          (event.usage?.promptTokens ?? 0) +
          (event.usage?.completionTokens ?? 0);
      }
    }
    return {
      runId: started?.runId ?? path.basename(file, ".jsonl"),
      name: started?.type === "run_started" ? started.meta?.name : undefined,
      status:
        finished?.type === "run_finished" ? finished.status : "interrupted",
      agentsStarted: events.filter(
        (event: WorkflowEvent) => event.type === "agent_started",
      ).length,
      agentsFinished,
      tokens,
      costUsd,
      startedAt: started?.timestamp,
      finishedAt: finished?.timestamp,
    };
  });
}
