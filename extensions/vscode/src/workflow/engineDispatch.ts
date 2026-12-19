import { randomUUID } from "node:crypto";

import type { ModelDescription, Session } from "core";

import {
  startVsCodeEngineTurn,
  VSCODE_ENGINE_TOOLS,
} from "../engine/VsCodeEngineHost";
import type { RunSubagentTurn, SubagentTurnResult } from "./dispatch";

/**
 * Engine-backed subagent turn for workflow dispatch.
 *
 * Limitations, by construction (the GUI confirm card and the dispatch
 * prompt both state them): the IDE engine host exposes 11 tools, of
 * which only the read-only five are offered here. Write/Bash tools are
 * withheld because their permission requests would need a GUI approval
 * route keyed to the subagent's ephemeral session, which does not exist
 * — an "ask" would hang the run instead of prompting. Read-only tools
 * are "allow" under the default policy, so a turn never blocks on
 * approval; any permission request that still arrives is rejected
 * rather than left pending.
 */
export const WORKFLOW_READONLY_TOOL_NAMES = [
  "Read",
  "Glob",
  "Search",
  "List",
  "Fetch",
] as const;

export interface EngineDispatchDeps {
  /** The selected chat model, resolved per dispatch. */
  model: () => Promise<ModelDescription>;
  workspaceRoot: () => string | undefined;
}

export function createEngineSubagentTurn(
  deps: EngineDispatchDeps,
): RunSubagentTurn {
  return async (prompt, signal): Promise<SubagentTurnResult> => {
    const model = await deps.model();
    const workspaceRoot = deps.workspaceRoot();
    const session: Session = {
      sessionId: `workflow-${randomUUID()}`,
      title: "Workflow subagent",
      workspaceDirectory: workspaceRoot ?? "",
      history: [
        { message: { role: "user", content: prompt }, contextItems: [] },
      ],
    } as Session;

    let usage: SubagentTurnResult["usage"];
    let turn: ReturnType<typeof startVsCodeEngineTurn> | undefined;
    turn = startVsCodeEngineTurn({
      session,
      model,
      mode: "default",
      agentMode: "agent",
      tools: VSCODE_ENGINE_TOOLS.filter((tool) =>
        (WORKFLOW_READONLY_TOOL_NAMES as readonly string[]).includes(tool.name),
      ),
      workspaceRoot,
      emit: (event) => {
        if (event.type === "permission.requested") {
          // No approval route for an ephemeral subagent session; reject
          // instead of hanging the workflow (see module note).
          turn?.permissionManager.rejectRequest(event.requestId);
        } else if (
          event.type === "turn.completed" ||
          event.type === "turn.interrupted"
        ) {
          if (event.turnTotals) {
            usage = {
              promptTokens: event.turnTotals.inputTokens,
              completionTokens: event.turnTotals.outputTokens,
              costUsd: event.turnTotals.cost,
            };
          } else if (event.usage) {
            usage = {
              promptTokens: event.usage.promptTokens,
              completionTokens: event.usage.completionTokens,
            };
          }
        }
      },
    });

    const onAbort = () => turn?.controller.interrupt();
    if (signal.aborted) {
      onAbort();
    } else {
      signal.addEventListener("abort", onAbort, { once: true });
    }
    try {
      const text = await turn.controller.done;
      return { text, sessionId: session.sessionId, usage };
    } finally {
      signal.removeEventListener("abort", onAbort);
    }
  };
}
