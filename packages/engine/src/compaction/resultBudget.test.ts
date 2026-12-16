import { describe, expect, it } from "vitest";

import {
  classifyResult,
  resultBudget,
  resultBudgetForTool,
  resultBudgetRatio,
} from "./resultBudget.js";

describe("tool result budgets", () => {
  it("classifies the built-in tools into the five result kinds", () => {
    expect(classifyResult("Read")).toBe("read");
    expect(classifyResult("Bash")).toBe("command");
    expect(classifyResult("Search")).toBe("search");
    expect(classifyResult("ViewDiff")).toBe("image");
    expect(classifyResult("Todo")).toBe("other");
  });

  it("gives each class a share of the window", () => {
    const window = 100_000;
    expect(resultBudget("read", window)).toBe(20_000);
    expect(resultBudget("command", window)).toBe(12_000);
    expect(resultBudget("search", window)).toBe(10_000);
    expect(resultBudget("image", window)).toBe(5_000);
    expect(resultBudget("other", window)).toBe(8_000);
  });

  it("accepts per-class overrides and clamps them", () => {
    expect(
      resultBudgetRatio("read", { TNT_RESULT_BUDGET_READ: "0.3" } as never),
    ).toBe(0.3);
    expect(
      resultBudgetRatio("read", { TNT_RESULT_BUDGET_READ: "9" } as never),
    ).toBe(0.5);
    expect(
      resultBudgetRatio("read", { TNT_RESULT_BUDGET_READ: "0" } as never),
    ).toBe(0.01);
    expect(
      resultBudgetRatio("read", { TNT_RESULT_BUDGET_READ: "nope" } as never),
    ).toBe(0.2);
  });

  it("returns a safe number for a missing or absurd window", () => {
    expect(resultBudget("read", 0)).toBe(0);
    expect(resultBudget("read", Number.NaN)).toBe(0);
    expect(resultBudgetForTool("Bash", 10)).toBeGreaterThanOrEqual(1);
  });
});
