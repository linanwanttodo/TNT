import { summarizeUsage, type UsageRecord } from "core/usage/usageSummary.js";
import { describe, expect, it } from "vitest";

import { buildUsageExport } from "./usageExport.js";

function at(day: string, hour = 12): number {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date, hour).getTime();
}

function rec(overrides: Partial<UsageRecord> = {}): UsageRecord {
  return {
    timestamp: at("2026-12-24"),
    sessionId: "session-a",
    model: "claude-sonnet",
    inputTokens: 1000,
    outputTokens: 500,
    cacheReadTokens: 100,
    cacheWriteTokens: 50,
    cost: 0.42,
    currency: "USD",
    ...overrides,
  };
}

describe("buildUsageExport", () => {
  it("maps the summary into the documented schema", () => {
    const summary = summarizeUsage(
      [
        rec(),
        rec({
          timestamp: at("2026-12-23"),
          sessionId: "session-b",
          estimated: true,
          cost: 0,
        }),
      ],
      { now: at("2026-12-24"), windowDays: 30 },
    );
    const exported = buildUsageExport(summary);

    expect(exported.schemaVersion).toBe(1);
    expect(exported.currency).toBe("USD");
    expect(exported.windowDays).toBe(30);
    expect(exported.days).toHaveLength(30);
    expect(exported.days[29]).toMatchObject({
      date: "2026-12-24",
      requests: 1,
      inputTokens: 1000,
      outputTokens: 500,
      cacheReadTokens: 100,
      cacheWriteTokens: 50,
      totalTokens: 1500,
      costUsd: 0.42,
      unpricedRequests: 0,
      estimatedRequests: 0,
    });
    expect(exported.days[28].estimatedRequests).toBe(1);
    expect(exported.totals).toMatchObject({
      requests: 2,
      totalTokens: 3000,
      estimatedRequests: 1,
    });
    expect(exported.sessions).toHaveLength(2);
    expect(exported.sessions[0]).toMatchObject({
      sessionId: "session-a",
      firstUsedAt: new Date(at("2026-12-24")).toISOString(),
      lastUsedAt: new Date(at("2026-12-24")).toISOString(),
      models: [
        expect.objectContaining({ model: "claude-sonnet", requests: 1 }),
      ],
    });
    expect(exported.models[0]).toMatchObject({
      model: "claude-sonnet",
      requests: 2,
    });
  });

  it("serializes an empty ledger without inventing sessions", () => {
    const exported = buildUsageExport(
      summarizeUsage([], { now: at("2026-12-24"), windowDays: 7 }),
    );
    expect(exported.days).toHaveLength(7);
    expect(exported.totals.requests).toBe(0);
    expect(exported.sessions).toEqual([]);
    expect(exported.models).toEqual([]);
  });
});
