import { setLocale } from "core/i18n/index.js";
import { summarizeUsage, type UsageRecord } from "core/usage/usageSummary.js";
import { afterEach, describe, expect, it } from "vitest";

import {
  buildHeatmapGrid,
  formatUsageTokens,
  heatmapLevel,
  renderUsageReport,
} from "./usageReport.js";

function at(day: string, hour = 12): number {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date, hour).getTime();
}

function rec(overrides: Partial<UsageRecord> = {}): UsageRecord {
  return {
    timestamp: at("2026-12-24"),
    sessionId: "abcdef1234567890",
    model: "claude-sonnet",
    inputTokens: 1000,
    outputTokens: 500,
    cacheReadTokens: 100,
    cacheWriteTokens: 0,
    cost: 0.42,
    ...overrides,
  };
}

const originalLocale = "en";
afterEach(() => {
  setLocale(originalLocale as never);
});

describe("usage formatting helpers", () => {
  it("humanizes token counts", () => {
    expect(formatUsageTokens(0)).toBe("0");
    expect(formatUsageTokens(999)).toBe("999");
    expect(formatUsageTokens(1500)).toBe("1.5k");
    expect(formatUsageTokens(150000)).toBe("150k");
    expect(formatUsageTokens(150845370)).toBe("150.8m");
    expect(formatUsageTokens(1200000000)).toBe("1.2b");
  });

  it("maps heat values to four intensity levels", () => {
    expect(heatmapLevel(0, 100)).toBe(0);
    expect(heatmapLevel(10, 0)).toBe(0);
    expect(heatmapLevel(10, 100)).toBe(1);
    expect(heatmapLevel(25, 100)).toBe(2);
    expect(heatmapLevel(50, 100)).toBe(3);
    expect(heatmapLevel(75, 100)).toBe(4);
  });

  it("aligns the heatmap grid to Monday-start weeks ending today", () => {
    const summary = summarizeUsage([rec()], {
      now: at("2026-12-24"),
      windowDays: 30,
    });
    const grid = buildHeatmapGrid(summary.daily, "2026-12-24", 4);
    expect(grid.columns).toHaveLength(4);
    expect(grid.columns[0]).toHaveLength(7);
    expect(grid.startDay).toBe("2026-11-30");
    // 2026-12-24 is a Thursday: row 3 of the last column.
    expect(grid.columns[3][3]?.day).toBe("2026-12-24");
    expect(grid.columns[3][4]).toBeNull();
    expect(grid.columns[3][6]).toBeNull();
    const inRange = grid.columns
      .flat()
      .filter((cell): cell is NonNullable<typeof cell> => cell !== null);
    expect(inRange.every((cell) => cell.day >= grid.startDay)).toBe(true);
  });
});

describe("renderUsageReport", () => {
  const now = at("2026-12-24");
  const summary = summarizeUsage(
    [
      rec({ sessionId: "abcdef1234567890", cost: 0.42 }),
      rec({
        timestamp: at("2026-12-23"),
        sessionId: "short",
        model: "gpt-5",
        cost: 1.25,
        inputTokens: 2000,
        outputTokens: 1000,
      }),
      rec({
        timestamp: at("2026-12-20"),
        sessionId: "abcdef1234567890",
        unpriced: true,
        cost: 0,
        model: "local-model",
      }),
    ],
    { now, windowDays: 371 },
  );

  it("renders windows, heatmap, sessions and models", () => {
    const lines = renderUsageReport(summary, { width: 80 });
    const text = lines.join("\n");

    expect(lines[0]).toBe("Usage");
    expect(text).toContain("Last 7 days: 6k tokens, $1.67, 3 requests");
    expect(text).toContain(
      "Daily activity (last 40 weeks: 2026-03-23 to 2026-12-24)",
    );
    expect(text).toContain("By session (top 2 of 2, sorted by cost)");
    expect(text).toContain("abcdef12...");
    expect(text).toContain("gpt-5");
    expect(text).toContain("By model");
    expect(text).toContain("unpriced");
    // Sessions are ordered by cost, the expensive one first.
    const sessionOrder = lines.findIndex((line) => line.startsWith("short"));
    const secondOrder = lines.findIndex((line) =>
      line.startsWith("abcdef12..."),
    );
    expect(sessionOrder).toBeGreaterThan(-1);
    expect(secondOrder).toBeGreaterThan(sessionOrder);
  });

  it("adapts the heatmap width to the terminal", () => {
    const narrow = renderUsageReport(summary, { width: 40 });
    const wide = renderUsageReport(summary, { width: 120 });
    const narrowTitle = narrow.find((line) =>
      line.startsWith("Daily activity"),
    );
    const wideTitle = wide.find((line) => line.startsWith("Daily activity"));
    expect(narrowTitle).toContain("last 20 weeks");
    expect(wideTitle).toContain("last 53 weeks");
  });

  it("uses only ASCII glyphs in the heatmap rows", () => {
    const lines = renderUsageReport(summary, { width: 60 });
    const titleIndex = lines.findIndex((line) =>
      line.startsWith("Daily activity"),
    );
    const rows = lines.slice(titleIndex + 1, titleIndex + 8);
    expect(rows).toHaveLength(7);
    for (const row of rows) {
      expect(row).toMatch(/^[ .:+#]*$/);
    }
  });

  it("renders an empty state when nothing was recorded", () => {
    const empty = summarizeUsage([], { now, windowDays: 371 });
    const output = renderUsageReport(empty, { width: 80 }).join("\n");
    expect(output).toContain("No usage recorded yet");
    expect(output).not.toContain("Daily activity");
  });

  it("uses the active locale for copy", () => {
    setLocale("zh-CN");
    const output = renderUsageReport(summary, { width: 60 }).join("\n");
    expect(output).toContain("用量统计");
    expect(output).toContain("最近 7 天");
    expect(output).toContain("按模型");
  });
});
