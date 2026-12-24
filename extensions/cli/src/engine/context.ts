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
import * as sessionModule from "../session/index.js";

export * from "core/engine/context.js";

let defaultEngineServices: EngineServices | undefined;

function buildDefaultEngineServices(): EngineServices {
  return {
    ...(services as unknown as EngineServices),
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
  };
}

registerDefaultEngineServices(() => {
  defaultEngineServices ??= buildDefaultEngineServices();
  return defaultEngineServices;
});
