import { afterEach, describe, expect, it } from "vitest";

import {
  BudgetExceededError,
  createBudgetTracker,
  getSessionSubagentBudget,
  recordSessionSubagentUsage,
  resetSessionSubagentBudgets,
} from "core/subagent/budget.js";

afterEach(() => {
  resetSessionSubagentBudgets();
});

describe("budget tracker", () => {
  it("accumulates usage and reports what remains", () => {
    const tracker = createBudgetTracker({ budgetUsd: 1, budgetTokens: 1000 });

    const status = tracker.record({
      promptTokens: 400,
      completionTokens: 100,
      costUsd: 0.25,
    });

    expect(status.exceeded).toBe(false);
    expect(status.tokens).toBe(500);
    expect(status.remainingUsd).toBeCloseTo(0.75);
    expect(status.remainingTokens).toBe(500);
    expect(() => tracker.assertWithinBudget()).not.toThrow();
  });

  it("flags a crossed dollar ceiling without throwing on record", () => {
    const tracker = createBudgetTracker({ budgetUsd: 0.5 });
    tracker.record({ promptTokens: 10, completionTokens: 5, costUsd: 0.4 });

    const status = tracker.record({
      promptTokens: 10,
      completionTokens: 5,
      costUsd: 0.2,
    });

    expect(status.exceeded).toBe(true);
    expect(status.reason).toBe("budget_usd");
    expect(status.remainingUsd).toBe(0);
    // The spend stays in the totals; the host gates the next dispatch.
    expect(status.costUsd).toBeCloseTo(0.6);
    expect(() => tracker.assertWithinBudget()).toThrow(BudgetExceededError);
  });

  it("flags a crossed token ceiling", () => {
    const tracker = createBudgetTracker({ budgetTokens: 100 });

    const status = tracker.record({
      promptTokens: 90,
      completionTokens: 20,
      costUsd: 0,
    });

    expect(status.exceeded).toBe(true);
    expect(status.reason).toBe("budget_tokens");
    expect(() => tracker.assertWithinBudget()).toThrow(/token budget/);
  });

  it("treats landing exactly on a ceiling as within budget", () => {
    const tracker = createBudgetTracker({ budgetUsd: 0.5, budgetTokens: 100 });

    const status = tracker.record({
      promptTokens: 60,
      completionTokens: 40,
      costUsd: 0.5,
    });

    expect(status.exceeded).toBe(false);
  });

  it("counts a resumed child's cumulative report once, by difference", () => {
    const tracker = createBudgetTracker({ budgetUsd: 10 });

    tracker.record({
      promptTokens: 100,
      completionTokens: 10,
      costUsd: 0.5,
      sessionId: "child-1",
    });
    // The resume reports the child's new cumulative total, not the delta.
    const status = tracker.record({
      promptTokens: 250,
      completionTokens: 30,
      costUsd: 1.25,
      sessionId: "child-1",
    });

    expect(status.promptTokens).toBe(250);
    expect(status.completionTokens).toBe(30);
    expect(status.costUsd).toBeCloseTo(1.25);
  });

  it("rejects a non-positive ceiling as a programming error", () => {
    expect(() => createBudgetTracker({ budgetUsd: 0 })).toThrow(RangeError);
    expect(() => createBudgetTracker({ budgetTokens: -5 })).toThrow(RangeError);
    expect(() => createBudgetTracker({ budgetUsd: NaN })).toThrow(RangeError);
  });

  it("ignores negative or non-finite usage figures", () => {
    const tracker = createBudgetTracker();

    const status = tracker.record({
      promptTokens: -10,
      completionTokens: NaN,
      costUsd: -1,
    });

    expect(status.tokens).toBe(0);
    expect(status.costUsd).toBe(0);
    expect(status.exceeded).toBe(false);
  });
});

describe("session subagent budget ledger", () => {
  it("accumulates per spawning session", () => {
    recordSessionSubagentUsage("root-a", {
      promptTokens: 100,
      completionTokens: 10,
      costUsd: 0.5,
      sessionId: "child-1",
    });
    recordSessionSubagentUsage("root-a", {
      promptTokens: 50,
      completionTokens: 5,
      costUsd: 0.25,
      sessionId: "child-2",
    });
    recordSessionSubagentUsage("root-b", {
      promptTokens: 7,
      completionTokens: 1,
      costUsd: 0.01,
      sessionId: "child-3",
    });

    expect(getSessionSubagentBudget("root-a")?.costUsd).toBeCloseTo(0.75);
    expect(getSessionSubagentBudget("root-a")?.tokens).toBe(165);
    expect(getSessionSubagentBudget("root-b")?.tokens).toBe(8);
    expect(getSessionSubagentBudget("root-c")).toBeUndefined();
  });
});
