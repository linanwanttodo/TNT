import type { PowerState } from "core/util/powerState.js";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  acquireGlobalSlotForDispatch,
  applyPowerPolicyBeforeDispatch,
  configurePowerPolicyRuntime,
  ensurePowerPolicyApplied,
  getCachedPowerPolicy,
  POWER_POLICY_CACHE_TTL_MS,
  resetPowerPolicyRuntime,
  runInDispatchScope,
} from "core/subagent/dispatchScope.js";
import {
  acquireSubagentSlot,
  acquireTeamMemberSlot,
  DEFAULT_SUBAGENT_CONCURRENCY,
  getActiveSubagentCount,
  getActiveTeamMemberCount,
  getQueuedSubagentCount,
  getSubagentBaseConcurrencyLimit,
  getSubagentConcurrencyLimit,
  getTeamMemberBaseConcurrencyLimit,
  getTeamMemberConcurrencyLimit,
  MAX_CONCURRENT_TEAM_MEMBERS,
  releaseSubagentSlot,
  releaseTeamMemberSlot,
  resetSubagentLimiter,
  resetTeamMemberLimiter,
  setSubagentConcurrencyCap,
  setTeamMemberConcurrencyCap,
  withTeamMemberSlot,
} from "core/subagent/memberLimiter.js";
import type { AgentRunContext } from "core/subagent/runContext.js";

const LOW_BATTERY: PowerState = {
  percent: 20,
  charging: false,
  plugged: false,
  source: "battery",
};

const CRITICAL_BATTERY: PowerState = {
  percent: 10,
  charging: false,
  plugged: false,
  source: "battery",
};

const AC_POWER: PowerState = {
  percent: 80,
  charging: true,
  plugged: true,
  source: "ac",
};

const UNKNOWN_POWER: PowerState = {
  percent: null,
  charging: null,
  plugged: null,
  source: "unknown",
};

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

function flush() {
  return new Promise<void>((resolve) => setTimeout(resolve, 0));
}

afterEach(() => {
  vi.restoreAllMocks();
  resetTeamMemberLimiter();
  resetSubagentLimiter(DEFAULT_SUBAGENT_CONCURRENCY);
  resetPowerPolicyRuntime();
});

describe("power policy sampling and dynamic caps", () => {
  it("caches the sampled state for the cache window", async () => {
    let now = 10_000;
    const getPowerState = vi.fn(async () => LOW_BATTERY);
    const warn = vi.fn();
    configurePowerPolicyRuntime({
      getPowerState,
      now: () => now,
      warn,
    });

    await ensurePowerPolicyApplied();
    expect(getPowerState).toHaveBeenCalledTimes(1);
    expect(getCachedPowerPolicy().level).toBe("low");
    expect(getSubagentConcurrencyLimit()).toBe(2);
    expect(getTeamMemberConcurrencyLimit()).toBe(2);
    expect(getSubagentBaseConcurrencyLimit()).toBe(
      DEFAULT_SUBAGENT_CONCURRENCY,
    );
    expect(getTeamMemberBaseConcurrencyLimit()).toBe(
      MAX_CONCURRENT_TEAM_MEMBERS,
    );
    expect(warn).toHaveBeenCalledTimes(1);

    now += POWER_POLICY_CACHE_TTL_MS - 1;
    await ensurePowerPolicyApplied();
    expect(getPowerState).toHaveBeenCalledTimes(1);
    expect(warn).toHaveBeenCalledTimes(1);

    now += 1;
    await ensurePowerPolicyApplied();
    expect(getPowerState).toHaveBeenCalledTimes(2);
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it("samples on outermost dispatches and skips nested ones", async () => {
    const getPowerState = vi.fn(async () => LOW_BATTERY);
    configurePowerPolicyRuntime({
      getPowerState,
      now: () => 0,
      warn: vi.fn(),
    });

    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getPowerState).toHaveBeenCalledTimes(1);
    expect(getSubagentConcurrencyLimit()).toBe(2);

    const nestedContext = {
      delegationDepth: 1,
    } as unknown as AgentRunContext;
    await runInDispatchScope(
      { context: nestedContext, maxDelegationDepth: 2 },
      async () => {
        await applyPowerPolicyBeforeDispatch(undefined);
        await expect(acquireGlobalSlotForDispatch(undefined)).resolves.toBe(
          false,
        );
      },
    );
    expect(getPowerState).toHaveBeenCalledTimes(1);
    expect(getActiveSubagentCount()).toBe(0);
    expect(getQueuedSubagentCount()).toBe(0);
  });

  it("caps global subagent slots at 2 while low and restores after normal power", async () => {
    let state: PowerState = LOW_BATTERY;
    let now = 0;
    configurePowerPolicyRuntime({
      getPowerState: async () => state,
      now: () => now,
      warn: vi.fn(),
    });

    resetSubagentLimiter(4);
    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getSubagentConcurrencyLimit()).toBe(2);

    await acquireGlobalSlotForDispatch(undefined);
    await acquireSubagentSlot();
    expect(getActiveSubagentCount()).toBe(2);
    expect(getQueuedSubagentCount()).toBe(0);

    const queued = acquireGlobalSlotForDispatch(undefined);
    await flush();
    expect(getQueuedSubagentCount()).toBe(1);

    state = AC_POWER;
    now = POWER_POLICY_CACHE_TTL_MS;
    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getSubagentConcurrencyLimit()).toBe(4);

    await queued;
    // The raised cap admitted the queued waiter while the active two kept
    // running, so all three now hold slots.
    expect(getActiveSubagentCount()).toBe(3);
    releaseSubagentSlot();
    releaseSubagentSlot();
    releaseSubagentSlot();
    expect(getActiveSubagentCount()).toBe(0);
  });

  it("caps team member slots at 2 while low and restores after normal power", async () => {
    let state: PowerState = LOW_BATTERY;
    let now = 0;
    const warn = vi.fn();
    configurePowerPolicyRuntime({
      getPowerState: async () => state,
      now: () => now,
      warn,
    });

    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getTeamMemberConcurrencyLimit()).toBe(2);

    let running = 0;
    let peak = 0;
    let started = 0;
    const gates = [deferred(), deferred(), deferred()];
    const tasks = gates.map((gate) =>
      withTeamMemberSlot(async () => {
        started += 1;
        running += 1;
        peak = Math.max(peak, running);
        await gate.promise;
        running -= 1;
      }),
    );
    await flush();
    expect(started).toBe(2);
    expect(getActiveTeamMemberCount()).toBe(2);

    state = AC_POWER;
    now = POWER_POLICY_CACHE_TTL_MS;
    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getTeamMemberConcurrencyLimit()).toBe(MAX_CONCURRENT_TEAM_MEMBERS);

    await flush();
    // Restoring normal limits admits the queued member without interrupting
    // the two already running.
    expect(started).toBe(3);
    expect(peak).toBe(3);
    expect(warn).toHaveBeenCalledTimes(1);

    for (const gate of gates) {
      gate.resolve();
    }
    await Promise.all(tasks);
    expect(getActiveTeamMemberCount()).toBe(0);
  });

  it("lets active slots finish when the cap drops below them", async () => {
    resetTeamMemberLimiter(6);
    let state: PowerState = AC_POWER;
    const now = 0;
    configurePowerPolicyRuntime({
      getPowerState: async () => state,
      now: () => now,
      warn: vi.fn(),
    });

    let running = 0;
    let started = 0;
    const gates = Array.from({ length: 4 }, () => deferred());
    const tasks = gates.map((gate) =>
      withTeamMemberSlot(async () => {
        started += 1;
        running += 1;
        await gate.promise;
        running -= 1;
      }),
    );
    await flush();
    expect(started).toBe(4);
    expect(running).toBe(4);

    state = LOW_BATTERY;
    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getTeamMemberConcurrencyLimit()).toBe(2);
    expect(running).toBe(4);

    let fifthStarted = false;
    const fifthGate = deferred();
    const fifth = withTeamMemberSlot(async () => {
      fifthStarted = true;
      running += 1;
      await fifthGate.promise;
      running -= 1;
    });
    await flush();
    expect(fifthStarted).toBe(false);

    // Still above the cap after one release: no new admission.
    gates[0].resolve();
    await flush();
    expect(running).toBe(3);
    expect(fifthStarted).toBe(false);

    // At the cap after the second release: still no headroom.
    gates[1].resolve();
    await flush();
    expect(running).toBe(2);
    expect(fifthStarted).toBe(false);

    // Below the cap after the third: the queued fifth enters.
    gates[2].resolve();
    await flush();
    expect(running).toBe(2);
    expect(fifthStarted).toBe(true);

    gates[3].resolve();
    fifthGate.resolve();
    await Promise.all([...tasks, fifth]);
    expect(getActiveTeamMemberCount()).toBe(0);
  });

  it("keeps abort cancellation for waiters queued under a power cap", async () => {
    configurePowerPolicyRuntime({
      getPowerState: async () => LOW_BATTERY,
      now: () => 0,
      warn: vi.fn(),
    });
    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getTeamMemberConcurrencyLimit()).toBe(2);

    await acquireTeamMemberSlot();
    await acquireTeamMemberSlot();
    const controller = new AbortController();
    const queued = acquireTeamMemberSlot(controller.signal);
    await flush();
    controller.abort();

    await expect(queued).rejects.toThrow(
      /cancelled by the user while waiting for a member slot/,
    );
    releaseTeamMemberSlot();
    releaseTeamMemberSlot();
    expect(getActiveTeamMemberCount()).toBe(0);

    const next = await withTeamMemberSlot(async () => "ok");
    expect(next).toBe("ok");
  });

  it("restores base limits when a dynamic cap is cleared", () => {
    resetTeamMemberLimiter(5);
    resetSubagentLimiter(7);
    setTeamMemberConcurrencyCap(2);
    setSubagentConcurrencyCap(2);
    expect(getTeamMemberConcurrencyLimit()).toBe(2);
    expect(getSubagentConcurrencyLimit()).toBe(2);

    setTeamMemberConcurrencyCap(null);
    setSubagentConcurrencyCap(null);
    expect(getTeamMemberConcurrencyLimit()).toBe(5);
    expect(getSubagentConcurrencyLimit()).toBe(7);
    expect(getTeamMemberBaseConcurrencyLimit()).toBe(5);
    expect(getSubagentBaseConcurrencyLimit()).toBe(7);
  });

  it("emits one console.warn reminder per low crossing by default", async () => {
    const warnSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
    let state: PowerState = LOW_BATTERY;
    let now = 0;
    configurePowerPolicyRuntime({
      getPowerState: async () => state,
      now: () => now,
    });

    await ensurePowerPolicyApplied();
    await ensurePowerPolicyApplied();
    expect(warnSpy).toHaveBeenCalledTimes(1);
    expect(warnSpy.mock.calls[0][0]).toMatch(/20%/);
    expect(warnSpy.mock.calls[0][0]).toMatch(/plug in/i);

    now += POWER_POLICY_CACHE_TTL_MS;
    await ensurePowerPolicyApplied();
    expect(warnSpy).toHaveBeenCalledTimes(1);

    state = AC_POWER;
    now += POWER_POLICY_CACHE_TTL_MS;
    await ensurePowerPolicyApplied();
    expect(warnSpy).toHaveBeenCalledTimes(1);

    state = CRITICAL_BATTERY;
    now += POWER_POLICY_CACHE_TTL_MS;
    await ensurePowerPolicyApplied();
    expect(warnSpy).toHaveBeenCalledTimes(2);
    expect(warnSpy.mock.calls[1][0]).toMatch(/critical/i);
    expect(warnSpy.mock.calls[1][0]).toMatch(/plug in/i);
  });

  it("does nothing for unknown or desktop power states", async () => {
    const warn = vi.fn();
    const getPowerState = vi.fn(async () => UNKNOWN_POWER);
    configurePowerPolicyRuntime({ getPowerState, warn, now: () => 0 });

    await applyPowerPolicyBeforeDispatch(undefined);
    expect(getCachedPowerPolicy().level).toBe("unknown");
    expect(getSubagentConcurrencyLimit()).toBe(DEFAULT_SUBAGENT_CONCURRENCY);
    expect(getTeamMemberConcurrencyLimit()).toBe(MAX_CONCURRENT_TEAM_MEMBERS);
    expect(warn).not.toHaveBeenCalled();
  });

  it("treats a probe failure as non-degraded", async () => {
    const warn = vi.fn();
    configurePowerPolicyRuntime({
      getPowerState: async () => {
        throw new Error("probe failed");
      },
      warn,
      now: () => 0,
    });

    await expect(ensurePowerPolicyApplied()).resolves.toMatchObject({
      level: "unknown",
      pauseHeavyTasks: false,
      pauseAutonomousGoals: false,
    });
    expect(getSubagentConcurrencyLimit()).toBe(DEFAULT_SUBAGENT_CONCURRENCY);
    expect(getTeamMemberConcurrencyLimit()).toBe(MAX_CONCURRENT_TEAM_MEMBERS);
    expect(warn).not.toHaveBeenCalled();
  });
});
