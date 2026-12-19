import { describe, expect, it, vi } from "vitest";

import { EngineTurnRegistry } from "./engineTurnRegistry";

describe("EngineTurnRegistry", () => {
  it("records a stop that lands while the turn is still pending", () => {
    const registry = new EngineTurnRegistry<string>();
    const claim = registry.begin("s1");
    expect(claim).toBeDefined();

    // The stop arrives before config load finishes and any handle exists.
    expect(registry.interrupt("s1")).toBe(true);
    expect(claim?.interruptRequested).toBe(true);

    const interrupt = vi.fn();
    claim?.attach("turn-1", interrupt);
    expect(interrupt).toHaveBeenCalledTimes(1);
    expect(registry.operationFor("s1")).toBe("turn-1");
  });

  it("refuses a concurrent turn instead of overwriting the running one", () => {
    const registry = new EngineTurnRegistry<string>();
    const first = registry.begin("s1");
    const interrupt = vi.fn();
    first?.attach("turn-1", interrupt);

    expect(registry.begin("s1")).toBeUndefined();
    expect(registry.operationFor("s1")).toBe("turn-1");

    // The first turn is still reachable by a stop.
    expect(registry.interrupt("s1")).toBe(true);
    expect(interrupt).toHaveBeenCalledTimes(1);
  });

  it("keeps firing on repeat stops until the operation settles", () => {
    const registry = new EngineTurnRegistry<string>();
    const claim = registry.begin("s1");
    const interrupt = vi.fn();
    claim?.attach("turn-1", interrupt);

    registry.interrupt("s1");
    registry.interrupt("s1");
    expect(interrupt).toHaveBeenCalledTimes(2);
  });

  it("drops a stop for an unknown session instead of poisoning the next turn", () => {
    const registry = new EngineTurnRegistry<string>();
    expect(registry.interrupt("s1")).toBe(false);

    const claim = registry.begin("s1");
    expect(claim?.interruptRequested).toBe(false);
    const interrupt = vi.fn();
    claim?.attach("turn-1", interrupt);
    expect(interrupt).not.toHaveBeenCalled();
  });

  it("releases the session on finish and ignores a stale claim", () => {
    const registry = new EngineTurnRegistry<string>();
    const first = registry.begin("s1");
    first?.attach("turn-1", vi.fn());
    registry.finish(first!);
    expect(registry.has("s1")).toBe(false);

    const second = registry.begin("s1");
    expect(second).toBeDefined();
    // A late settle from the first claim must not evict the second.
    registry.finish(first!);
    expect(registry.has("s1")).toBe(true);
    registry.finish(second!);
    expect(registry.has("s1")).toBe(false);
  });

  it("keeps sessions independent", () => {
    const registry = new EngineTurnRegistry<string>();
    expect(registry.begin("s1")).toBeDefined();
    expect(registry.begin("s2")).toBeDefined();
    expect(registry.interrupt("s2")).toBe(true);
  });
});
