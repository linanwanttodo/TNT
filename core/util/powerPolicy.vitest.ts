import { describe, expect, it } from "vitest";

import {
  DEFAULT_CRITICAL_BATTERY_CONCURRENCY,
  DEFAULT_CRITICAL_BATTERY_THRESHOLD,
  DEFAULT_LOW_BATTERY_CONCURRENCY,
  DEFAULT_LOW_BATTERY_THRESHOLD,
  resolvePowerPolicy,
  type PowerPolicyOptions,
} from "./powerPolicy";
import type { PowerState } from "./powerState";

function battery(percent: number, overrides: Partial<PowerState> = {}) {
  return {
    percent,
    charging: false,
    plugged: false,
    source: "battery" as const,
    ...overrides,
  };
}

describe("resolvePowerPolicy", () => {
  it("exports the documented defaults", () => {
    expect(DEFAULT_LOW_BATTERY_THRESHOLD).toBe(30);
    expect(DEFAULT_CRITICAL_BATTERY_THRESHOLD).toBe(15);
    expect(DEFAULT_LOW_BATTERY_CONCURRENCY).toBe(2);
    expect(DEFAULT_CRITICAL_BATTERY_CONCURRENCY).toBe(2);
  });

  it("leaves missing, desktop and unknown states non-degraded", () => {
    const states: Array<PowerState | null | undefined> = [
      null,
      undefined,
      { percent: null, charging: null, plugged: null, source: "unknown" },
      { percent: 10, charging: null, plugged: null, source: "unknown" },
      { percent: 100, charging: null, plugged: null, source: "unknown" },
      // Battery signal without a usable percentage cannot be judged.
      { percent: null, charging: false, plugged: false, source: "battery" },
    ];

    for (const state of states) {
      const policy = resolvePowerPolicy(state);
      expect(policy.level).toBe("unknown");
      expect(policy.effectiveConcurrency(8)).toBe(8);
      expect(policy.effectiveConcurrency(1)).toBe(1);
      expect(policy.pauseHeavyTasks).toBe(false);
      expect(policy.pauseAutonomousGoals).toBe(false);
      expect(policy.warning).toBeUndefined();
    }
  });

  it("caps low battery concurrency to 2 and pauses heavy tasks", () => {
    for (const percent of [30, 24, 16]) {
      const policy = resolvePowerPolicy(battery(percent));
      expect(policy.level).toBe("low");
      expect(policy.effectiveConcurrency(8)).toBe(2);
      expect(policy.effectiveConcurrency(2)).toBe(2);
      expect(policy.effectiveConcurrency(1)).toBe(1);
      expect(policy.pauseHeavyTasks).toBe(true);
      expect(policy.pauseAutonomousGoals).toBe(false);
      expect(policy.warning).toMatch(/plug in/i);
      expect(policy.warning).toContain(`${percent}%`);
    }
  });

  it("also pauses autonomous goals at critical battery", () => {
    for (const percent of [15, 10, 0]) {
      const policy = resolvePowerPolicy(battery(percent));
      expect(policy.level).toBe("critical");
      expect(policy.effectiveConcurrency(8)).toBe(2);
      expect(policy.pauseHeavyTasks).toBe(true);
      expect(policy.pauseAutonomousGoals).toBe(true);
      expect(policy.warning).toMatch(/plug in/i);
      expect(policy.warning).toMatch(/critical/i);
      expect(policy.warning).toContain(`${percent}%`);
    }
  });

  it("keeps charge above the low threshold normal even on battery", () => {
    const policy = resolvePowerPolicy(battery(31));
    expect(policy.level).toBe("normal");
    expect(policy.effectiveConcurrency(8)).toBe(8);
    expect(policy.pauseHeavyTasks).toBe(false);
    expect(policy.pauseAutonomousGoals).toBe(false);
    expect(policy.warning).toBeUndefined();
  });

  it("treats any single battery signal as battery operation", () => {
    expect(
      resolvePowerPolicy({
        percent: 20,
        charging: false,
        plugged: null,
        source: "unknown",
      }).level,
    ).toBe("low");
    expect(
      resolvePowerPolicy({
        percent: 20,
        charging: null,
        plugged: false,
        source: "unknown",
      }).level,
    ).toBe("low");
    expect(
      resolvePowerPolicy({
        percent: 20,
        charging: null,
        plugged: null,
        source: "battery",
      }).level,
    ).toBe("low");
  });

  it("returns normal when charging or plugged in, even at a low percentage", () => {
    const states: PowerState[] = [
      battery(5, { charging: true, plugged: true, source: "ac" }),
      battery(5, { charging: true, plugged: false, source: "unknown" }),
      battery(5, { charging: null, plugged: true, source: "unknown" }),
      battery(5, { charging: null, plugged: null, source: "ac" }),
    ];
    for (const state of states) {
      const policy = resolvePowerPolicy(state);
      expect(policy.level).toBe("normal");
      expect(policy.effectiveConcurrency(8)).toBe(8);
      expect(policy.pauseHeavyTasks).toBe(false);
      expect(policy.pauseAutonomousGoals).toBe(false);
      expect(policy.warning).toBeUndefined();
    }
  });

  it("honors custom thresholds and concurrency caps", () => {
    const options: PowerPolicyOptions = {
      lowThreshold: 50,
      criticalThreshold: 20,
      lowConcurrency: 3,
      criticalConcurrency: 1,
    };
    expect(resolvePowerPolicy(battery(51), options).level).toBe("normal");
    expect(resolvePowerPolicy(battery(50), options)).toMatchObject({
      level: "low",
      pauseHeavyTasks: true,
      pauseAutonomousGoals: false,
    });
    expect(
      resolvePowerPolicy(battery(50), options).effectiveConcurrency(8),
    ).toBe(3);
    expect(resolvePowerPolicy(battery(20), options).level).toBe("critical");
    expect(
      resolvePowerPolicy(battery(20), options).effectiveConcurrency(8),
    ).toBe(1);
  });

  it("treats a battery reading without a valid percentage as unknown", () => {
    for (const percent of [-1, 101, Number.NaN]) {
      const policy = resolvePowerPolicy(battery(percent));
      expect(policy.level).toBe("unknown");
      expect(policy.effectiveConcurrency(8)).toBe(8);
      expect(policy.warning).toBeUndefined();
    }
  });
});
