import { t } from "core/i18n/index.js";
import type {
  MeetingMember,
  MemberRunResult,
  MemberRunner,
} from "core/meeting/index.js";
import type { ModelServiceState } from "core/services/types.js";
import { getSessionUsage } from "core/session/index.js";
import { BUILT_IN_AGENTS } from "core/subagent/builtInAgents.js";
import {
  executeSubAgent,
  type SubAgentResult,
} from "core/subagent/executor.js";
import { resolveAgentState } from "core/tools/subagent.js";

import { services } from "../services/index.js";

/**
 * The CLI host adapter for the meeting room: a member is a native subagent
 * dispatch, nothing more exotic. The room's prompt (board + synced bodies)
 * is the brief; the subagent's final message is the conclusion body that
 * syncs back; everything streamed along the way (tool results included) is
 * process, returned as `processLog` so the room can file it against the
 * member without ever putting it in another member's context.
 *
 * Each round is a fresh child session. The room rebuilds the full synced
 * context per round, so resuming the member's transcript would re-send the
 * same transcript inside a history that already contains it; the cost of
 * that choice is that a member's process is spread over one child session
 * per round, with `sessionId` naming the latest.
 */

/** Process detail is for inspection, not for keeping forever. */
const MAX_PROCESS_LOG_CHARS = 32 * 1024;

export interface NativeMemberRunnerDeps {
  /** Resolve a role name to a runnable agent state, or null if unknown. */
  resolveAgent: (role: string) => ModelServiceState | null;
  execute: typeof executeSubAgent;
  parentSessionId: () => string;
  /**
   * Usage booked against one child session, from the session ledger's
   * per-agent rows. Undefined when the provider reported nothing.
   */
  usageForChild: (
    childSessionId: string,
  ) => { tokens?: number; usd?: number } | undefined;
  /**
   * Isolated checkout for this member, when the meeting runs isolated.
   * The executor scopes the member's tools to it.
   */
  workspaceRootFor?: (member: MeetingMember) => string | undefined;
}

function capProcessLog(log: string): string | undefined {
  if (!log.trim()) return undefined;
  if (log.length <= MAX_PROCESS_LOG_CHARS) return log;
  return `[process log truncated to the last ${MAX_PROCESS_LOG_CHARS} chars]\n${log.slice(-MAX_PROCESS_LOG_CHARS)}`;
}

export function createNativeMemberRunner(
  deps: NativeMemberRunnerDeps,
): MemberRunner {
  return async (
    member: MeetingMember,
    prompt: string,
    signal: AbortSignal,
  ): Promise<MemberRunResult> => {
    if (signal.aborted) {
      throw new Error(
        t("meeting.memberStoppedBeforeStart", { name: member.name }),
      );
    }
    const agent = deps.resolveAgent(member.role);
    if (!agent) {
      throw new Error(t("meeting.memberUnknownRole", { role: member.role }));
    }
    const parentSessionId = deps.parentSessionId();
    if (!parentSessionId) {
      throw new Error(t("meeting.noActiveSession"));
    }

    // The room aborts its own signal; the executor wants a controller.
    // Bridge them so /meeting stop reaches the member's model/tool loop.
    const abortController = new AbortController();
    const onAbort = () => abortController.abort();
    signal.addEventListener("abort", onAbort, { once: true });

    let streamed = "";
    const execution: Promise<SubAgentResult> = deps.execute({
      agent,
      prompt,
      parentSessionId,
      abortController,
      workspaceRoot: deps.workspaceRootFor?.(member) ?? member.worktreePath,
      onOutputUpdate: (output) => {
        streamed = output;
      },
    });
    // The room's contract is prompt rejection on abort. The executor is
    // aborted through the bridge above and winds down on its own, but a
    // provider that ignores its signal must not hold the room open.
    const aborted = new Promise<never>((_resolve, reject) => {
      signal.addEventListener(
        "abort",
        () => reject(new Error(`meeting member ${member.name} stopped`)),
        { once: true },
      );
    });
    // Whichever side loses the race still settles; keep it handled.
    execution.catch(() => {});

    try {
      const result = await Promise.race([execution, aborted]);
      if (!result.success) {
        throw new Error(
          result.error ?? t("meeting.memberFailed", { name: member.name }),
        );
      }
      return {
        body: result.response,
        sessionId: result.childSessionId,
        usage: result.childSessionId
          ? deps.usageForChild(result.childSessionId)
          : undefined,
        processLog: capProcessLog(streamed),
      };
    } finally {
      signal.removeEventListener("abort", onAbort);
    }
  };
}

/** Role names the default panel and error messages can offer. */
export function builtInRoleNames(): string[] {
  return BUILT_IN_AGENTS.map((agent) => agent.name);
}

export function defaultNativeMemberRunnerDeps(): NativeMemberRunnerDeps {
  return {
    resolveAgent: (role) => {
      const modelState = services.model?.getState();
      if (!modelState?.model) return null;
      return resolveAgentState(role, modelState);
    },
    execute: executeSubAgent,
    parentSessionId: () => services.chatHistory?.getSessionId() ?? "",
    usageForChild: (childSessionId) => {
      const row = getSessionUsage().agentRows?.find(
        (candidate) => candidate.sessionId === childSessionId,
      );
      if (!row) return undefined;
      const tokens = row.promptTokens + row.completionTokens;
      return {
        ...(tokens > 0 ? { tokens } : {}),
        ...(row.cost > 0 ? { usd: row.cost } : {}),
      };
    },
  };
}

export function createDefaultMemberRunner(): MemberRunner {
  return createNativeMemberRunner(defaultNativeMemberRunnerDeps());
}

/** True when a role resolves to something dispatchable right now. */
export function roleIsDispatchable(role: string): boolean {
  return defaultNativeMemberRunnerDeps().resolveAgent(role) !== null;
}
