import { afterEach, describe, expect, it } from "vitest";

import {
  acquireGlobalSlotForDispatch,
  runInDispatchScope,
} from "core/subagent/dispatchScope.js";
import {
  acquireSubagentSlot,
  acquireTeamMemberSlot,
  DEFAULT_SUBAGENT_CONCURRENCY,
  getActiveSubagentCount,
  getActiveTeamMemberCount,
  getQueuedSubagentCount,
  getSubagentConcurrencyLimit,
  releaseSubagentSlot,
  releaseTeamMemberSlot,
  resetSubagentLimiter,
  resetTeamMemberLimiter,
  resolveSubagentConcurrencyLimit,
  withSubagentSlot,
  withTeamMemberSlot,
} from "core/subagent/memberLimiter.js";
import type { AgentRunContext } from "core/subagent/runContext.js";

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

afterEach(() => {
  resetTeamMemberLimiter();
  resetSubagentLimiter(DEFAULT_SUBAGENT_CONCURRENCY);
  delete process.env.TNT_SUBAGENT_CONCURRENCY;
});

describe("team member concurrency", () => {
  it("runs no more than the configured number of members at once", async () => {
    resetTeamMemberLimiter(2);
    let running = 0;
    let peak = 0;
    const gates = Array.from({ length: 5 }, () => deferred());

    const tasks = gates.map((gate) =>
      withTeamMemberSlot(async () => {
        running += 1;
        peak = Math.max(peak, running);
        await gate.promise;
        running -= 1;
      }),
    );

    // Let the first wave start.
    await Promise.resolve();
    await Promise.resolve();
    expect(running).toBe(2);

    for (const gate of gates) {
      gate.resolve();
    }
    await Promise.all(tasks);

    expect(peak).toBe(2);
    expect(getActiveTeamMemberCount()).toBe(0);
  });

  it("queues rather than drops work, and runs it in arrival order", async () => {
    resetTeamMemberLimiter(1);
    const order: string[] = [];
    const first = deferred();

    const a = withTeamMemberSlot(async () => {
      order.push("a-start");
      await first.promise;
      order.push("a-end");
    });
    const b = withTeamMemberSlot(async () => {
      order.push("b-start");
    });
    const c = withTeamMemberSlot(async () => {
      order.push("c-start");
    });

    await Promise.resolve();
    expect(order).toEqual(["a-start"]);

    first.resolve();
    await Promise.all([a, b, c]);

    expect(order).toEqual(["a-start", "a-end", "b-start", "c-start"]);
  });

  it("releases the slot when a member fails", async () => {
    resetTeamMemberLimiter(1);

    await expect(
      withTeamMemberSlot(async () => {
        throw new Error("member failed");
      }),
    ).rejects.toThrow("member failed");

    const ran = await withTeamMemberSlot(async () => "next");
    expect(ran).toBe("next");
    expect(getActiveTeamMemberCount()).toBe(0);
  });
});

describe("queued dispatch cancellation", () => {
  afterEach(() => {
    resetTeamMemberLimiter(2);
  });

  it("rejects an already-aborted dispatch without taking a slot", async () => {
    resetTeamMemberLimiter(2);
    const controller = new AbortController();
    controller.abort();
    await expect(acquireTeamMemberSlot(controller.signal)).rejects.toThrow(
      /cancelled by the user/,
    );
    expect(getActiveTeamMemberCount()).toBe(0);
  });

  it("cancels a queued dispatch when its signal fires, leaving the FIFO clean", async () => {
    resetTeamMemberLimiter(1);
    await acquireTeamMemberSlot();

    const controller = new AbortController();
    const queued = acquireTeamMemberSlot(controller.signal);
    await Promise.resolve();
    controller.abort();

    await expect(queued).rejects.toThrow(/cancelled by the user/);

    // The waiter left the FIFO, so a release frees the held slot outright
    // instead of transferring it to a ghost.
    releaseTeamMemberSlot();
    expect(getActiveTeamMemberCount()).toBe(0);
  });

  it("resolves a queued dispatch released before its abort fires", async () => {
    resetTeamMemberLimiter(1);
    await acquireTeamMemberSlot();

    const controller = new AbortController();
    const queued = acquireTeamMemberSlot(controller.signal);
    await Promise.resolve();
    releaseTeamMemberSlot();
    controller.abort();

    await expect(queued).resolves.toBeUndefined();
    // The slot transferred to the waiter; releasing it again frees the count.
    releaseTeamMemberSlot();
    expect(getActiveTeamMemberCount()).toBe(0);
  });
});

describe("global subagent concurrency", () => {
  it("runs no more than the configured number of outermost dispatches", async () => {
    resetSubagentLimiter(2);
    let running = 0;
    let peak = 0;
    const gates = Array.from({ length: 5 }, () => deferred());

    const tasks = gates.map((gate) =>
      withSubagentSlot(async () => {
        running += 1;
        peak = Math.max(peak, running);
        await gate.promise;
        running -= 1;
      }),
    );

    await Promise.resolve();
    await Promise.resolve();
    expect(running).toBe(2);
    expect(getActiveSubagentCount()).toBe(2);
    expect(getQueuedSubagentCount()).toBe(3);

    for (const gate of gates) {
      gate.resolve();
    }
    await Promise.all(tasks);

    expect(peak).toBe(2);
    expect(getActiveSubagentCount()).toBe(0);
    expect(getQueuedSubagentCount()).toBe(0);
  });

  it("cancels a queued outermost dispatch when its signal fires", async () => {
    resetSubagentLimiter(1);
    await acquireSubagentSlot();

    const controller = new AbortController();
    const queued = acquireSubagentSlot(controller.signal);
    await Promise.resolve();
    expect(getQueuedSubagentCount()).toBe(1);
    controller.abort();

    await expect(queued).rejects.toThrow(
      /cancelled by the user while waiting for a subagent slot/,
    );
    releaseSubagentSlot();
    expect(getActiveSubagentCount()).toBe(0);
    expect(getQueuedSubagentCount()).toBe(0);
  });

  it("resolves the limit from the environment, falling back on bad values", () => {
    expect(resolveSubagentConcurrencyLimit(undefined)).toBe(
      DEFAULT_SUBAGENT_CONCURRENCY,
    );
    expect(resolveSubagentConcurrencyLimit("")).toBe(
      DEFAULT_SUBAGENT_CONCURRENCY,
    );
    expect(resolveSubagentConcurrencyLimit("3")).toBe(3);
    expect(resolveSubagentConcurrencyLimit(" 16 ")).toBe(16);
    for (const bad of ["0", "-2", "2.5", "many", "NaN"]) {
      expect(resolveSubagentConcurrencyLimit(bad)).toBe(
        DEFAULT_SUBAGENT_CONCURRENCY,
      );
    }

    process.env.TNT_SUBAGENT_CONCURRENCY = "5";
    resetSubagentLimiter();
    expect(getSubagentConcurrencyLimit()).toBe(5);

    process.env.TNT_SUBAGENT_CONCURRENCY = "bogus";
    resetSubagentLimiter();
    expect(getSubagentConcurrencyLimit()).toBe(DEFAULT_SUBAGENT_CONCURRENCY);
  });
});

describe("nested dispatch slot exemption", () => {
  const nestedContext = {
    delegationDepth: 1,
  } as unknown as AgentRunContext;

  it("lets a nested dispatch run while every global slot is held", async () => {
    resetSubagentLimiter(1);
    // The lead holds the only global slot for its whole run.
    await acquireSubagentSlot();

    // A member dispatched from inside the lead's run takes no global slot,
    // so it runs instead of deadlocking behind the lead.
    const held = await runInDispatchScope(
      { context: nestedContext, maxDelegationDepth: 2 },
      () => acquireGlobalSlotForDispatch(undefined),
    );
    expect(held).toBe(false);
    expect(getActiveSubagentCount()).toBe(1);
    expect(getQueuedSubagentCount()).toBe(0);

    // The same holds when the parent context is handed over explicitly, as
    // the asynchronous executor does for a background member.
    await expect(acquireGlobalSlotForDispatch(nestedContext)).resolves.toBe(
      false,
    );

    releaseSubagentSlot();
    expect(getActiveSubagentCount()).toBe(0);
  });

  it("queues an outermost dispatch behind a full ceiling", async () => {
    resetSubagentLimiter(1);
    await acquireSubagentSlot();

    let acquired = false;
    const queued = acquireGlobalSlotForDispatch(undefined).then((held) => {
      acquired = held;
    });
    await Promise.resolve();
    await Promise.resolve();
    expect(acquired).toBe(false);
    expect(getQueuedSubagentCount()).toBe(1);

    releaseSubagentSlot();
    await queued;
    expect(acquired).toBe(true);
    releaseSubagentSlot();
    expect(getActiveSubagentCount()).toBe(0);
  });
});
