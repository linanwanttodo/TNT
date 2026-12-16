import type { ChatHistoryItem } from "core/index.js";
import type { MessageContent } from "core/index.js";
import { createHistoryItem } from "core/util/messageConversion.js";

import type { ToolPermissionManager } from "../permissions/permissionManager.js";
import type { AgentEvent } from "../protocol/events.js";
import type { ChatHistoryService } from "../services/ChatHistoryService.js";
import { currentServices } from "./serviceScope.js";
import type { ModelService } from "../services/ModelService.js";
import type { SystemMessageService } from "../services/SystemMessageService.js";
import type { ToolPermissionService } from "../services/ToolPermissionService.js";

import { currentScope, runWithScope } from "./runtimeContext.js";

/**
 * The slice of the service registry the turn engine reads. A host other than
 * the CLI supplies its own object through `runWithEngineServices`, so the
 * engine never has to read process-wide singletons it did not receive.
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
  /** The tools this host offers. Unset keeps the CLI's registry. */
  tools?: { name: string }[];
  /** The conversation the turn belongs to. Unset keeps the CLI's session. */
  session?: {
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

/**
 * Run one turn against an explicit service set. The fallback keeps the CLI's
 * existing behaviour for every caller that does not supply one.
 */
export function runWithEngineServices<T>(
  engineServices: EngineServices,
  run: () => T,
): T {
  return runWithScope({ engine: engineServices }, run);
}

export function engineServices(): EngineServices {
  return (
    (currentScope()?.engine as EngineServices | undefined) ??
    (currentServices() as unknown as EngineServices)
  );
}

/**
 * A chat history owned by one runtime. It implements the slice the turn loop
 * reads without touching the process-wide ChatHistoryService or the session
 * file on disk, so two runtimes in one process never share messages.
 */
export function createIsolatedChatHistory(
  initial: ChatHistoryItem[] = [],
): EngineServices["chatHistory"] {
  let history = [...initial];
  let generation = 0;
  const compactionIndex = (): number | null => {
    for (let i = history.length - 1; i >= 0; i--) {
      if (history[i].conversationSummary) return i;
    }
    return null;
  };

  return {
    isReady: () => true,
    getHistory: () => [...history],
    getHistoryForLLM: () => {
      const index = compactionIndex();
      if (index === null) return [...history];
      const systemMessage =
        history[0]?.message?.role === "system" ? history[0] : null;
      const tail = history.slice(index);
      return systemMessage && index > 0 ? [systemMessage, ...tail] : tail;
    },
    addUserMessage: (content: MessageContent, contextItems: unknown[] = []) => {
      const item = createHistoryItem(
        { role: "user", content },
        contextItems as never,
      );
      history = [...history, item];
      generation += 1;
      return item;
    },
    addAssistantMessage: (
      content: string,
      toolCalls?: unknown[],
      usage?: unknown,
      reasoning?: string,
    ) => {
      const message: Record<string, unknown> = { role: "assistant", content };
      if (toolCalls && toolCalls.length > 0) message.toolCalls = toolCalls;
      if (usage) message.usage = usage;
      if (reasoning) message.reasoning = reasoning;
      const item = createHistoryItem(message as never);
      history = [...history, item];
      generation += 1;
      return item;
    },
    addToolResult: (toolCallId: string, result: string, status = "done") => {
      const item = createHistoryItem({
        role: "tool",
        tool_call_id: toolCallId,
        content: result,
      } as never);
      if (status !== "done") {
        (item as unknown as { status?: string }).status = status;
      }
      history = [...history, item];
      generation += 1;
    },
    addHistoryItem: (item: ChatHistoryItem) => {
      history = [...history, item];
      generation += 1;
      return item;
    },
    setHistory: (next: ChatHistoryItem[]) => {
      history = [...next];
      generation += 1;
    },
    updateToolStatus: () => {},
  };
}

export { runWithScope, currentScope };
