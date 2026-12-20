import { describe, expect, it } from "vitest";

import { SessionWorkGate } from "./sessionWorkGate";

describe("SessionWorkGate", () => {
  it("refuses compaction while a turn is only registered, before it starts", async () => {
    // The TOCTOU this guards: runTurn registers, then awaits config
    // loading before the turn exists. A /compact arriving in that
    // window must still see the turn.
    const gate = new SessionWorkGate();
    const releaseTurn = gate.tryAcquireTurn("s1");
    expect(releaseTurn).toBeDefined();

    let compactedDuringWindow = false;
    const duringWindow = (async () => {
      // Stand-in for the config/model awaits before the turn starts.
      await Promise.resolve();
      compactedDuringWindow = gate.tryAcquireCompaction("s1") !== undefined;
    })();
    await duringWindow;

    expect(compactedDuringWindow).toBe(false);
    expect(gate.isTurnRunning("s1")).toBe(true);

    releaseTurn?.();
    expect(gate.isTurnRunning("s1")).toBe(false);
    expect(gate.tryAcquireCompaction("s1")).toBeDefined();
  });

  it("refuses a turn while compaction is in flight, until it releases", () => {
    const gate = new SessionWorkGate();
    const releaseCompaction = gate.tryAcquireCompaction("s1");
    expect(releaseCompaction).toBeDefined();
    expect(gate.isCompacting("s1")).toBe(true);
    expect(gate.tryAcquireTurn("s1")).toBeUndefined();
    // A second compaction is refused too, other sessions are unaffected.
    expect(gate.tryAcquireCompaction("s1")).toBeUndefined();
    expect(gate.tryAcquireTurn("s2")).toBeDefined();
    expect(gate.tryAcquireCompaction("s2")).toBeUndefined();

    releaseCompaction?.();
    expect(gate.isCompacting("s1")).toBe(false);
    expect(gate.tryAcquireTurn("s1")).toBeDefined();
  });

  it("counts overlapping turns so one finishing keeps the gate closed", () => {
    const gate = new SessionWorkGate();
    const releaseFirst = gate.tryAcquireTurn("s1");
    const releaseSecond = gate.tryAcquireTurn("s1");
    releaseFirst?.();
    expect(gate.isTurnRunning("s1")).toBe(true);
    expect(gate.tryAcquireCompaction("s1")).toBeUndefined();
    releaseSecond?.();
    expect(gate.tryAcquireCompaction("s1")).toBeDefined();
  });

  it("release is idempotent and cannot open another holder's gate", () => {
    const gate = new SessionWorkGate();
    const releaseTurn = gate.tryAcquireTurn("s1");
    releaseTurn?.();
    const releaseCompaction = gate.tryAcquireCompaction("s1");
    // A stale double-release must not clear the compaction.
    releaseTurn?.();
    expect(gate.isCompacting("s1")).toBe(true);
    releaseCompaction?.();
    releaseCompaction?.();
    expect(gate.isCompacting("s1")).toBe(false);
  });
});
