/**
 * Native meeting member on the shared engine: one engine turn per round
 * in the member's worktree. Tool events become the member's process log;
 * the turn's final text is the conclusion body synced to the room.
 * Tool permission questions are forwarded to the meeting host surface,
 * exactly like external members' questions.
 */

import type { ModelDescription, Session } from "core";
import type { AdvisorSettings } from "core/advisor/advisorSelection";
import type { MemberRunner } from "core/meeting/types";
import { createHistoryItem } from "core/util/messageConversion";

import { startVsCodeEngineTurn } from "../engine/VsCodeEngineHost";

export interface NativeRunnerDeps {
  /** Currently selected chat model, or undefined when none is configured. */
  getModel: () => Promise<ModelDescription | undefined>;
  /** Configured models with their roles, for role-scoped tools. */
  configuredModels?: () => Promise<ModelDescription[]>;
  /** The advisor section of unified settings for this workspace. */
  advisorSettings?: () => AdvisorSettings | undefined;
  workspaceRoot: () => string | undefined;
}

let sessionSequence = 0;

export function createNativeMeetingRunner(
  deps: NativeRunnerDeps,
): MemberRunner {
  return async (member, prompt, signal, context) => {
    if (signal.aborted) {
      throw new Error(`meeting member ${member.name} stopped before starting`);
    }
    const model = await deps.getModel();
    if (!model) {
      throw new Error(
        `Native member ${member.name} cannot run: no chat model is selected. Select a model or use an external kernel member.`,
      );
    }
    const sessionId = `meeting-${member.id}-${++sessionSequence}`;
    const session: Session = {
      sessionId,
      title: `Meeting member ${member.name}`,
      workspaceDirectory: member.worktreePath ?? deps.workspaceRoot() ?? "",
      history: [
        createHistoryItem({
          role: "user",
          content: prompt,
        } as Parameters<typeof createHistoryItem>[0]),
      ],
    };
    const processParts: string[] = [];
    let finalContent = "";
    let usageTokens: number | undefined;
    let failure: string | undefined;

    const configuredModels = await deps.configuredModels?.();
    const turn = await startVsCodeEngineTurn({
      session,
      model,
      configuredModels,
      advisorSettings: deps.advisorSettings,
      mode: "default",
      agentMode: "agent",
      workspaceRoot: member.worktreePath ?? deps.workspaceRoot(),
      emit: (event) => {
        switch (event.type) {
          case "tool.started":
            processParts.push(`[tool] ${event.toolName} started`);
            break;
          case "tool.finished":
            processParts.push(
              `[tool] ${event.toolName} ${event.status}` +
                (event.result ? `: ${event.result.slice(0, 500)}` : ""),
            );
            break;
          case "permission.requested": {
            const requestId = event.requestId;
            void (async () => {
              const chosen = context
                ? await context.requestPermission({
                    title: `Native member ${member.name} asks permission`,
                    detail: event.toolName,
                    options: [
                      { id: "allow", label: "Allow", kind: "allow_once" },
                      { id: "reject", label: "Reject", kind: "reject_once" },
                    ],
                  })
                : null;
              if (chosen === "allow") {
                turn.permissionManager.approveRequest(requestId);
              } else {
                turn.permissionManager.rejectRequest(requestId);
              }
            })();
            break;
          }
          case "turn.completed":
            finalContent = event.content ?? finalContent;
            if (event.turnTotals) {
              usageTokens =
                event.turnTotals.inputTokens + event.turnTotals.outputTokens;
            }
            break;
          case "turn.failed":
            failure = event.message;
            break;
          default:
            break;
        }
      },
    });

    const onAbort = () => turn.controller.interrupt();
    signal.addEventListener("abort", onAbort, { once: true });
    try {
      const text = await turn.controller.done;
      if (signal.aborted) {
        throw new Error(`meeting member ${member.name} stopped`);
      }
      if (failure) throw new Error(failure);
      const body = (finalContent || text || "").trim();
      if (!body) {
        throw new Error(
          `Native member ${member.name} returned no conclusion body. Nothing was synced to the room.`,
        );
      }
      return {
        body,
        sessionId,
        usage: usageTokens ? { tokens: usageTokens } : undefined,
        processLog: processParts.join("\n") || undefined,
      };
    } finally {
      signal.removeEventListener("abort", onAbort);
    }
  };
}
