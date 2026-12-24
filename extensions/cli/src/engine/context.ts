/**
 * CLI host binding of the engine service scope. The scope itself lives in
 * core/engine/context.ts; this module registers the CLI's process-wide
 * services as the default provider for callers outside an explicit scope.
 */
import {
  registerDefaultEngineServices,
  type EngineServices,
} from "core/engine/context.js";

import { currentPromptCacheKey } from "../cache/promptCacheKey.js";
import { services } from "../services/index.js";
import {
  getCurrentSession,
  getCurrentSessionId,
  getSessionHistoryGeneration,
  replaceSessionHistoryIfGeneration,
  trackSessionUsage,
} from "../session/index.js";

export * from "core/engine/context.js";

const defaultEngineServices: EngineServices = {
  ...(services as unknown as EngineServices),
  session: {
    get sessionId() {
      return getCurrentSessionId();
    },
    promptCacheKey: () => currentPromptCacheKey() ?? getCurrentSessionId(),
    current: () => ({ history: getCurrentSession().history }),
    historyGeneration: () => getSessionHistoryGeneration(),
    replaceHistoryIfGeneration: (generation, history) =>
      replaceSessionHistoryIfGeneration(generation, history),
    trackUsage: (cost, usage, requestKind, unpriced, meta) =>
      trackSessionUsage(
        cost,
        usage as never,
        requestKind as "turn" | "compaction",
        unpriced,
        meta as Parameters<typeof trackSessionUsage>[4],
      ),
  },
};

registerDefaultEngineServices(() => defaultEngineServices);
