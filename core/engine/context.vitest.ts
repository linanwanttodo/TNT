import { describe, expect, it, vi } from "vitest";

import {
  currentEngineSessionId,
  engineServices,
  hasEngineServices,
  registerDefaultEngineServices,
  runWithEngineServices,
} from "./context.js";

describe("engine service context", () => {
  it("exposes the host-provided services inside the run", () => {
    const host = { chatHistory: { name: "host" } } as never;
    const seen = runWithEngineServices(host, () => engineServices());
    expect(seen).toBe(host);
    expect(hasEngineServices()).toBe(false);
  });

  it("throws outside a run when no default provider is registered", async () => {
    vi.resetModules();
    const fresh = await import("./context.js");
    expect(() => fresh.engineServices()).toThrow(/default provider/);
  });

  it("uses the registered default provider outside a run", async () => {
    vi.resetModules();
    const fresh = await import("./context.js");
    const defaults = { chatHistory: { name: "default" } } as never;
    fresh.registerDefaultEngineServices(() => defaults);
    expect(fresh.engineServices()).toBe(defaults);
    const scoped = { chatHistory: { name: "scoped" } } as never;
    expect(
      fresh.runWithEngineServices(scoped, () => fresh.engineServices()),
    ).toBe(scoped);
    expect(fresh.engineServices()).toBe(defaults);
  });

  it("keeps two concurrent sessions apart", async () => {
    const aReady = deferred();
    const bReady = deferred();
    const a = servicesWith({ sessionId: "A", history: [] });
    const b = servicesWith({ sessionId: "B", history: [] });
    const runA = runWithEngineServices(a.services as never, async () => {
      expect(currentEngineSessionId()).toBe("A");
      aReady.resolve();
      await bReady.promise;
      expect(engineServices()).toBe(a.services as never);
      expect(currentEngineSessionId()).toBe("A");
      a.state.history.push("from A");
    });
    const runB = runWithEngineServices(b.services as never, async () => {
      expect(currentEngineSessionId()).toBe("B");
      bReady.resolve();
      await aReady.promise;
      expect(engineServices()).toBe(b.services as never);
      expect(currentEngineSessionId()).toBe("B");
      expect(b.state.history).toEqual([]);
    });
    await Promise.all([runA, runB]);
    expect(a.state.history).toEqual(["from A"]);
    expect(b.state.history).toEqual([]);
  });

  it("prefers the supplied session id over the history port", () => {
    const services = servicesWith({ sessionId: "hosted", history: [] });
    expect(
      runWithEngineServices(services.services as never, () =>
        currentEngineSessionId(),
      ),
    ).toBe("hosted");
  });
});

function deferred(): { promise: Promise<void>; resolve: () => void } {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

function servicesWith(options: { sessionId: string; history: string[] }) {
  const state = { history: options.history };
  const services = {
    chatHistory: { getSessionId: () => "stale-process-session" },
    session: {
      sessionId: options.sessionId,
      promptCacheKey: () => options.sessionId,
      current: () => ({ history: [] }),
      historyGeneration: () => 0,
      replaceHistoryIfGeneration: () => false,
    },
  } as never;
  return { services, state };
}
