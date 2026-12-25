import { engineServices } from "../engine/context.js";
import { loadSessionById, updateSubagentSession } from "../session/index.js";

import type { SubAgentResult } from "./executor.js";
import type { SubagentRun } from "./runtime/spawner.js";

/**
 * A background child finishes on its own turn, long after the parent turn that
 * dispatched it returned. The UI notice alone leaves the parent model with no
 * way to notice the result unless it remembers to poll TaskOutput, so the same
 * completion is also delivered as a user message in the parent session. The
 * marker lets both the model and the durable history check tell an injected
 * completion apart from something the reader typed.
 */
export const SUBAGENT_COMPLETION_MARKER = "[subagent-completion]";

export const COMPLETION_SUMMARY_LIMIT = 1000;

const MAX_INJECTED_RUN_IDS = 200;
const injectedRuns = new Set<string>();

function rememberInjected(runId: string): void {
  injectedRuns.add(runId);
  if (injectedRuns.size > MAX_INJECTED_RUN_IDS) {
    const oldest = injectedRuns.values().next().value;
    if (oldest !== undefined) {
      injectedRuns.delete(oldest);
    }
  }
}

/** Test seam: forget every completion already delivered in this process. */
export function clearInjectedSubagentCompletions(): void {
  injectedRuns.clear();
}

function summaryOf(result: SubAgentResult): { text: string; clipped: boolean } {
  const raw = (result.success ? result.response : (result.error ?? "")).trim();
  if (raw.length === 0) {
    return {
      text: result.success ? "(no report text)" : "Subagent failed.",
      clipped: false,
    };
  }
  if (raw.length <= COMPLETION_SUMMARY_LIMIT) {
    return { text: raw, clipped: false };
  }
  return {
    text: raw.slice(0, COMPLETION_SUMMARY_LIMIT).trimEnd(),
    clipped: true,
  };
}

/**
 * The user message injected into the parent session. Self-contained on
 * purpose: the run ids identify the child, the summary is enough to decide
 * the next step, and TaskOutput is named for the full report.
 */
export function formatSubagentCompletion(
  run: Pick<SubagentRun, "runId" | "sessionId" | "agentType">,
  result: SubAgentResult,
): string {
  const summary = summaryOf(result);
  const status = result.success ? "finished" : "failed";
  const lines = [
    SUBAGENT_COMPLETION_MARKER,
    `Background subagent "${run.agentType}" ${status}.`,
    `run_id: ${run.runId}`,
    `session_id: ${run.sessionId}`,
    "result:",
    summary.text,
  ];
  if (summary.clipped) {
    lines.push(`[summary truncated to ${COMPLETION_SUMMARY_LIMIT} characters]`);
  }
  lines.push(
    "",
    `Use TaskOutput with run_id ${run.runId} for the full report.`,
  );
  return lines.join("\n");
}

function historyHasCompletion(parentSessionId: string, runId: string): boolean {
  const history = loadSessionById(parentSessionId)?.history ?? [];
  return history.some((item) => {
    const content = item.message?.content;
    if (content === null || content === undefined) return false;
    const text =
      typeof content === "string"
        ? content
        : content
            .filter((part) => part?.type === "text")
            .map((part) => part.text ?? "")
            .join("\n");
    return (
      text.includes(SUBAGENT_COMPLETION_MARKER) &&
      text.includes(`run_id: ${runId}`)
    );
  });
}

/**
 * Delivers a finished background run to the parent session as a user message
 * and wakes the turn runner. Returns false when the run was stopped, was
 * already delivered in this process, or its completion is already in the
 * parent history (so a repeated wake-up or reconnect cannot inject it twice).
 */
export function injectSubagentCompletion(
  run: SubagentRun,
  result: SubAgentResult,
): boolean {
  if (run.status === "cancelled") return false;
  if (injectedRuns.has(run.runId)) return false;
  if (historyHasCompletion(run.parentSessionId, run.runId)) {
    rememberInjected(run.runId);
    return false;
  }
  const message = formatSubagentCompletion(run, result);
  const services = engineServices();
  const activeSessionId = services.sessionId?.();
  const sameSession =
    !activeSessionId || activeSessionId === run.parentSessionId;
  if (!services.queueMessage || !sameSession) {
    // Another session is active: queueing would deliver the completion into
    // that conversation. Persist it into the parent session's history so it
    // is there when the user returns.
    if (!appendToParentHistory(run.parentSessionId, message)) return false;
    rememberInjected(run.runId);
    return true;
  }
  rememberInjected(run.runId);
  void services.queueMessage(message);
  return true;
}

function appendToParentHistory(
  parentSessionId: string,
  message: string,
): boolean {
  const session = loadSessionById(parentSessionId);
  if (!session) return false;
  try {
    return (
      updateSubagentSession({
        sessionId: parentSessionId,
        history: [
          ...session.history,
          {
            message: { role: "user", content: message },
            contextItems: [],
          } as (typeof session.history)[number],
        ],
      }) !== null
    );
  } catch {
    return false;
  }
}
