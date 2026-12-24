import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/session/index.js", () => ({
  trackSessionUsage: vi.fn(),
  getCurrentSessionId: vi.fn(() => "process-session"),
}));

vi.mock("core/telemetry/telemetryService.js", () => ({
  telemetryService: {
    recordTokenUsage: vi.fn(),
    recordCost: vi.fn(),
    recordResponseTime: vi.fn(),
    logApiRequest: vi.fn(),
  },
}));

vi.mock("core/util/log.js", () => ({
  logger: { debug: vi.fn(), info: vi.fn(), warn: vi.fn(), error: vi.fn() },
}));

import { runWithEngineServices } from "../engine/context.js";

import {
  beginTurnUsage,
  endTurnUsage,
  peekTurnUsage,
  recordRoundAccounting,
} from "core/stream/usageTelemetry.js";

const usage = {
  prompt_tokens: 4_000,
  completion_tokens: 5,
  prompt_tokens_details: { cached_tokens: 3_900 },
};

function recordRound(): void {
  recordRoundAccounting({
    requestStartTime: Date.now(),
    responseEndTime: Date.now(),
    inputTokens: 4_000,
    outputTokens: 5,
    model: { model: "test-model" } as never,
    fullUsage: usage as never,
    promptCacheKey: undefined,
    cachePrefixComparison: undefined,
    systemPromptRewritten: false,
  });
}

function deferred(): { promise: Promise<void>; resolve: () => void } {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

describe("turn usage ledger session isolation", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("keeps two concurrent sessions' round ledgers apart", async () => {
    const aReady = deferred();
    const bReady = deferred();
    const servicesA = { session: { sessionId: "A" } } as never;
    const servicesB = { session: { sessionId: "B" } } as never;

    let aPeek: number | undefined;
    let bPeek: number | undefined;

    const runA = runWithEngineServices(servicesA, async () => {
      beginTurnUsage();
      aReady.resolve();
      await bReady.promise;
      recordRound();
      aPeek = peekTurnUsage()?.rounds;
      expect(endTurnUsage()?.rounds).toBe(1);
      expect(peekTurnUsage()).toBeNull();
    });
    const runB = runWithEngineServices(servicesB, async () => {
      beginTurnUsage();
      bReady.resolve();
      await aReady.promise;
      recordRound();
      recordRound();
      bPeek = peekTurnUsage()?.rounds;
      expect(endTurnUsage()?.rounds).toBe(2);
      expect(peekTurnUsage()).toBeNull();
    });

    await Promise.all([runA, runB]);
    expect(aPeek).toBe(1);
    expect(bPeek).toBe(2);
  });
});
