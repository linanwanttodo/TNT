import { describe, expect, it } from "vitest";

import {
  runWithEngineServices,
  type EngineServices,
} from "../engine/context.js";

import { currentPromptCacheKey } from "core/cache/promptCacheKey.js";

/**
 * A host that serves two conversations in one process: each turn names the
 * conversation it belongs to.
 */
function hostedServices(sessionId: string): EngineServices {
  return {
    session: {
      sessionId,
      promptCacheKey: () => sessionId,
      current: () => ({ history: [] }),
      historyGeneration: () => 0,
      replaceHistoryIfGeneration: () => false,
    },
  } as unknown as EngineServices;
}

describe("the prompt cache key of one session", () => {
  it("names the conversation the turn belongs to", () => {
    const keyA = runWithEngineServices(hostedServices("cache-session-a"), () =>
      currentPromptCacheKey(),
    );
    const keyB = runWithEngineServices(hostedServices("cache-session-b"), () =>
      currentPromptCacheKey(),
    );

    expect(keyA).toBe("cache-session-a");
    expect(keyB).toBe("cache-session-b");
  });
});
