import type {
  WorkflowAgentOutcome,
  WorkflowAgentRequest,
  WorkflowDispatch,
  WorkflowProgressReporter,
  WorkflowToolCallInfo,
} from "../../../../core/workflow/index";

/**
 * IDE dispatch policy for workflow `agent()` calls.
 *
 * The IDE host has exactly one subagent executor: a turn on the shared
 * engine (VsCodeEngineHost) with the selected chat model and the
 * read-only subset of its 11 tools (see engineDispatch.ts). It has no
 * agent/team roster, no per-agent model selection, and no worktree
 * isolation, so a script asking for those gets an explicit error rather
 * than a silently different agent. `agentType: "general-purpose"` is
 * the one name that means exactly what the IDE runs, so it is accepted.
 */
export interface SubagentTurnResult {
  text: string;
  sessionId?: string;
  /** Resolved model the turn ran on, when known. */
  model?: string;
  /** Tool calls the turn made, in start order. */
  toolCalls?: WorkflowToolCallInfo[];
  usage?: WorkflowAgentOutcome["usage"];
}

export type RunSubagentTurn = (
  prompt: string,
  signal: AbortSignal,
  report: WorkflowProgressReporter,
) => Promise<SubagentTurnResult>;

/**
 * Pairs engine tool.started / tool.finished events into stable tool-call
 * records. Engine events may omit toolCallId; those get a synthesized id
 * (prefixed per turn so retries never merge two attempts' calls) and a
 * finish matches the oldest still-open call of the same name.
 */
export function createToolCallTracker(prefix: string): {
  started: (name: string, toolCallId?: string) => WorkflowToolCallInfo;
  finished: (
    name: string,
    toolCallId: string | undefined,
    failed: boolean,
  ) => WorkflowToolCallInfo;
  list: () => WorkflowToolCallInfo[];
} {
  const calls: WorkflowToolCallInfo[] = [];
  let sequence = 0;
  const upsert = (call: WorkflowToolCallInfo): WorkflowToolCallInfo => {
    const existing = calls.find((entry) => entry.id === call.id);
    if (existing) {
      existing.name = call.name;
      existing.status = call.status;
      return { ...existing };
    }
    calls.push({ ...call });
    return { ...call };
  };
  return {
    started: (name, toolCallId) =>
      upsert({
        id: toolCallId ?? `${prefix}-tool-${++sequence}`,
        name,
        status: "running",
      }),
    finished: (name, toolCallId, failed) => {
      const open =
        toolCallId !== undefined
          ? calls.find((entry) => entry.id === toolCallId)
          : calls.find(
              (entry) => entry.name === name && entry.status === "running",
            );
      return upsert({
        id: open?.id ?? toolCallId ?? `${prefix}-tool-${++sequence}`,
        name,
        status: failed ? "failed" : "completed",
      });
    },
    list: () => calls.map((call) => ({ ...call })),
  };
}

export function composeWorkflowSubagentPrompt(
  req: WorkflowAgentRequest,
): string {
  const lines = [
    "You are a subagent dispatched by a workflow script. Complete the task below and return the result as your final message; only that text goes back to the script.",
    "Your tools are read-only (Read, Glob, Search, List, Fetch): you cannot edit files or run commands. If the task requires changes, report exactly what should change instead of claiming you changed it.",
  ];
  if (req.schema !== undefined) {
    lines.push(
      `Respond with JSON only (no prose, no code fences) matching this JSON Schema:\n${JSON.stringify(req.schema)}`,
    );
  }
  lines.push("", "Task:", req.prompt);
  return lines.join("\n");
}

export function createVsCodeWorkflowDispatch(
  runTurn: RunSubagentTurn,
): WorkflowDispatch {
  return async (req, signal, report = () => {}) => {
    if (req.agentType && req.agentType !== "general-purpose") {
      throw new Error(
        `IDE workflow dispatch does not support agentType "${req.agentType}": the IDE host has no agent/team roster and runs every workflow agent as general-purpose on the selected chat model. Use the CLI for roster agents.`,
      );
    }
    if (req.model) {
      throw new Error(
        `IDE workflow dispatch does not support a per-agent model ("${req.model}"): workflow agents run on the selected chat model.`,
      );
    }
    if (req.isolation !== undefined) {
      throw new Error(
        `IDE workflow dispatch does not support isolation "${req.isolation}": workflow agents share the workspace read-only.`,
      );
    }
    if (signal.aborted) {
      throw new Error("workflow run cancelled");
    }
    const result = await runTurn(
      composeWorkflowSubagentPrompt(req),
      signal,
      report,
    );
    if (signal.aborted) {
      throw new Error("workflow run cancelled");
    }
    return {
      text: result.text,
      sessionId: result.sessionId,
      // The engine turn's session is ephemeral (never persisted), so it
      // is reported for identification only, never as openable.
      model: result.model,
      toolCalls: result.toolCalls,
      usage: result.usage,
    };
  };
}
