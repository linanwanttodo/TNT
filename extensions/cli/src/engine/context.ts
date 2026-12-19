import { AsyncLocalStorage } from "node:async_hooks";

import type { ChatHistoryItem } from "core/index.js";

import type { ToolPermissionManager } from "../permissions/permissionManager.js";
import type { AgentEvent } from "../protocol/events.js";
import type { ChatHistoryService } from "../services/ChatHistoryService.js";
import { services } from "../services/index.js";
import { getCurrentSessionId } from "../session/index.js";
import type { ModelService } from "../services/ModelService.js";
import type { QuizAnswer, QuizQuestion } from "../services/QuizService.js";
import type { SystemMessageService } from "../services/SystemMessageService.js";
import type { ToolPermissionService } from "../services/ToolPermissionService.js";

/**
 * Where AskQuestion sends its questions. The CLI fallback is the process-wide
 * `quizService` (the TUI answers it); another host supplies its own port -
 * the VS Code host backs it with a per-turn `QuizService` instance plus a
 * webview round-trip - so a question never lands on a surface that cannot
 * answer it.
 */
export interface QuizPort {
  askQuestions(
    questions: QuizQuestion[],
    context?: { toolCallId?: string },
  ): Promise<QuizAnswer>;
}

/**
 * The history Todo replays its state from. Unset, Todo reads the
 * `chatHistory` port, which is the same history in every current host; the
 * separate port exists for a host whose todo state should replay from a
 * different branch than the one the engine is appending to.
 */
export interface TodoHistoryPort {
  getHistory(): ChatHistoryItem[];
}

/**
 * The slice of the service registry the turn engine reads. A host other than
 * the CLI supplies its own object through `runWithEngineServices`, so the
 * engine never has to read process-wide singletons it did not receive.
 *
 * Boundary: this is the whole adapter surface today. Everything not listed
 * here is still a process-wide singleton when the engine reaches it, which
 * is why some CLI tools are not offered by other hosts yet:
 *
 * - Hooks: `hooks/fireHook.ts` reads `services.hooks` / `services.toolPermissions`
 *   directly. In a non-CLI host the hook service is never initialized, so
 *   `isReady()` is false and hooks silently no-op. Needs a `hooks` port
 *   (fireEvent + isReady) backed by a per-host `HookService` initialized
 *   with the host's workspace root, plus the settings-trust gate the CLI
 *   runs before loading project hook config.
 * - Skills: the `Skills` tool is an async factory (`tools/skills.ts`) and
 *   `loadMarkdownSkills` resolves against `process.cwd()`, not the
 *   workspace scope. Needs the loader to read `workspaceRoot()` and the
 *   host to resolve async tool factories before a turn starts (the VS Code
 *   host's turn start is synchronous today).
 * - Subagents: `tools/subagent.ts` and the `subagent/` executor read the
 *   chat-history, model and session/team singletons and spawn nested turns.
 *   Needs ports for model resolution, session/team state and a nested-turn
 *   runner that re-enters `runWithEngineServices` with the host's services,
 *   so a child turn cannot leak into the CLI's registry.
 * - MCP, background jobs, file index, config: likewise singleton-backed;
 *   each needs its own port before its tools can join another host's table.
 */
export interface EngineServices {
  chatHistory: Pick<
    ChatHistoryService,
    | "isReady"
    | "getHistory"
    | "getHistoryForLLM"
    | "addUserMessage"
    | "addAssistantMessage"
    | "addToolResult"
    | "addHistoryItem"
    | "setHistory"
    | "updateToolStatus"
  >;
  toolPermissions: Pick<
    ToolPermissionService,
    "isHeadless" | "getState" | "getCurrentMode"
  >;
  systemMessage: Pick<
    SystemMessageService,
    "getSystemMessage" | "getSystemMessageSections"
  >;
  model: Pick<ModelService, "getState">;
  /** A host sink for the turn's events. Unset keeps the process-wide bus. */
  emit?: (event: AgentEvent) => void;
  /** A host prompter for approvals. Unset keeps the CLI's interactive one. */
  permissionManager?: ToolPermissionManager;
  /** Where AskQuestion asks. Unset keeps the CLI's `quizService` singleton. */
  quiz?: QuizPort;
  /** The history Todo replays from. Unset reads the `chatHistory` port. */
  todoHistory?: TodoHistoryPort;
  /** The tools this host offers. Unset keeps the CLI's registry. */
  tools?: { name: string }[];
  /** The conversation the turn belongs to. Unset keeps the CLI's session. */
  session?: {
    /**
     * The conversation's id. Required so ownership checks (background
     * jobs) can tell sessions sharing one host process apart instead of
     * falling back to the CLI's process-wide current session.
     */
    sessionId: string;
    promptCacheKey(): string;
    current(): { history: ChatHistoryItem[] };
    historyGeneration(): number;
    replaceHistoryIfGeneration(
      generation: number,
      history: ChatHistoryItem[],
    ): boolean;
    trackUsage?(
      cost: number,
      usage: unknown,
      requestKind: unknown,
      unpriced: boolean,
      meta: unknown,
    ): void;
  };
}

const storage = new AsyncLocalStorage<EngineServices>();

/**
 * Run one turn against an explicit service set. The fallback keeps the CLI's
 * existing behaviour for every caller that does not supply one.
 */
export function runWithEngineServices<T>(
  engineServices: EngineServices,
  run: () => T,
): T {
  return storage.run(engineServices, run);
}

export function engineServices(): EngineServices {
  return storage.getStore() ?? (services as EngineServices);
}

/**
 * The session the current turn belongs to: the host's session port when
 * one is supplied (the IDE runs many sessions in one extension host, so
 * the process-wide current session would name the wrong conversation),
 * otherwise the CLI's current session (TUI/headless/ACP worker, where
 * the process serves one session at a time).
 */
export function currentEngineSessionId(): string {
  const hosted = storage.getStore()?.session?.sessionId;
  if (hosted) {
    return hosted;
  }
  return getCurrentSessionId();
}
