/**
 * CLI host binding of the engine service scope. The scope itself lives in
 * core/engine/context.ts; this module registers the CLI's process-wide
 * services as the default provider for callers outside an explicit scope.
 */
import {
  registerDefaultEngineServices,
  type EngineServices,
} from "core/engine/context.js";

import { services } from "../services/index.js";
import { serviceContainer } from "../services/ServiceContainer.js";
import {
  SERVICE_NAMES,
  type MCPServiceState,
  type ModelServiceState,
} from "../services/types.js";
import * as sessionModule from "../session/index.js";

export * from "core/engine/context.js";

let defaultEngineServices: EngineServices | undefined;

function buildDefaultEngineServices(): EngineServices {
  return {
    ...(services as unknown as EngineServices),
    model: {
      getState: () => {
        if (serviceContainer?.has?.(SERVICE_NAMES.MODEL)) {
          const state = serviceContainer.getSync<ModelServiceState>(
            SERVICE_NAMES.MODEL,
          ).value;
          if (state) return state;
        }
        return services.model.getState();
      },
    },
    mcp: {
      runTool: (name, args, serverName, signal) =>
        signal
          ? services.mcp.runTool(name, args, serverName, signal)
          : services.mcp.runTool(name, args, serverName),
      getState: () => {
        if (serviceContainer?.has?.(SERVICE_NAMES.MCP)) {
          const state = serviceContainer.getSync<MCPServiceState>(
            SERVICE_NAMES.MCP,
          ).value;
          if (state) return state;
        }
        return services.mcp.getState();
      },
    },
    sessionId: () => {
      try {
        return (
          services.chatHistory?.getSessionId?.() ||
          sessionModule.getCurrentSessionId?.() ||
          ""
        );
      } catch {
        return "";
      }
    },
    queueMessage: async (message: string) => {
      const [{ messageQueue }, { turnRunnerService }] = await Promise.all([
        import("../stream/messageQueue.js"),
        import("../services/TurnRunnerService.js"),
      ]);
      const queued = await messageQueue.enqueueMessage(message);
      turnRunnerService.startDraining();
      return queued;
    },
  };
}

registerDefaultEngineServices(() => {
  defaultEngineServices ??= buildDefaultEngineServices();
  return defaultEngineServices;
});
