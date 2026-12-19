import { AsyncLocalStorage } from "node:async_hooks";

import type { ChatHistoryItem } from "core/index.js";

import type { ToolPermissionManager } from "../permissions/permissionManager.js";
import type { AgentEvent, AgentEventInput } from "../protocol/events.js";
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
  /**
   * Stamps and publishes an event on the running turn's stream. The
   * controller installs it for the duration of a turn so a composite tool
   * can report the calls it makes (and ask approval for them) on the same
   * ordered stream the surface already renders.
   */
  publishEvent?: (event: AgentEventInput) => void;
  /**
   * The surface renders permission prompts for calls a composite tool makes
   * mid-run and answers them through `permissionManager`. Unset (the CLI)
   * keeps the fail-closed behaviour: an "ask" inside a script is denied
   * rather than opening a prompt nobody is watching for.
   */
  interactivePermissions?: boolean;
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
