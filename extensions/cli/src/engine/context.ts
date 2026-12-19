import { AsyncLocalStorage } from "node:async_hooks";

import type { ChatHistoryItem } from "core/index.js";

import type { PermissionEngine } from "core/permissions/engine.js";

import type { ToolPermissionManager } from "../permissions/permissionManager.js";
import type { AgentEvent } from "../protocol/events.js";
import type { ChatHistoryService } from "../services/ChatHistoryService.js";
import { services } from "../services/index.js";
import type { ModelService } from "../services/ModelService.js";
import type { SystemMessageService } from "../services/SystemMessageService.js";
import type { ToolPermissionService } from "../services/ToolPermissionService.js";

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
  > & {
    /**
     * Mirror the engine's current policy table into host state after
     * an "always" grant re-resolves it. Hosts that read the engine
     * state directly (VS Code) need no mirror and omit this.
     */
    refreshFromEngine?: () => void;
  };
  systemMessage: Pick<
    SystemMessageService,
    "getSystemMessage" | "getSystemMessageSections"
  >;
  model: Pick<ModelService, "getState">;
  /** A host sink for the turn's events. Unset keeps the process-wide bus. */
  emit?: (event: AgentEvent) => void;
  /** A host prompter for approvals. Unset keeps the CLI's interactive one. */
  permissionManager?: ToolPermissionManager;
  /**
   * The session's permission engine (mode, rules, approvals, denial
   * tracker, prompt manager as one instance). Hosts with per-session
   * state supply it; unset keeps the CLI service's engine.
   */
  permissionEngine?: PermissionEngine;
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
