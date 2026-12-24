/**
 * CLI host binding of the engine service scope. The scope itself lives in
 * core/engine/context.ts; this module registers the CLI's process-wide
 * services as the default provider for callers outside an explicit scope.
 */
import {
  registerDefaultEngineServices,
  type EngineServices,
} from "core/engine/context.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import {
  SERVICE_NAMES,
  type MCPServiceState,
  type ModelServiceState,
} from "core/services/types.js";
import * as sessionModule from "core/session/index.js";

import { services } from "../services/index.js";
import { enqueueAndDrain } from "../services/queuePort.js";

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
    queueMessage: enqueueAndDrain,
  };
}

registerDefaultEngineServices(() => {
  defaultEngineServices ??= buildDefaultEngineServices();
  return defaultEngineServices;
});
