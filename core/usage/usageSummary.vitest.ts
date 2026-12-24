import { describe, expect, it } from "vitest";

import {
  localDayKey,
  shiftDay,
  summarizeUsage,
  sumUsageTotals,
  usageDayRange,
  type UsageRecord,
} from "./usageSummary.js";

function at(day: string, hour = 12): number {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date, hour).getTime();
}

function record(overrides: Partial<UsageRecord> = {}): UsageRecord {
  return {
    timestamp: at("2026-12-20"),
    sessionId: "session-a",
    model: "model-a",
    inputTokens: 100,
    outputTokens: 50,
    cacheReadTokens: 10,
    cacheWriteTokens: 5,
    cost: 0.25,
    ...overrides,
  };
}

describe("usage day helpers", () => {
  it("buckets by local calendar day and shifts without UTC drift", () => {
    expect(localDayKey(at("2026-01-05", 0))).toBe("2026-01-05");
    expect(localDayKey(at("2026-01-05", 23))).toBe("2026-01-05");
    expect(shiftDay("2026-03-01", -1)).toBe("2026-02-28");
    expect(shiftDay("2024-03-01", -1)).toBe("2024-02-29");
    expect(shiftDay("2026-12-31", 1)).toBe("2027-01-01");
  });

  it("builds a contiguous window ending today", () => {
    const range = usageDayRange(at("2026-12-24"), 3);
    expect(range).toEqual(["2026-12-22", "2026-12-23", "2026-12-24"]);
    expect(usageDayRange(at("2026-12-24"), 1)).toEqual(["2026-12-24"]);
  });
});

describe("summarizeUsage", () => {
  it("aggregates by day, model and session inside the window", () => {
    const now = at("2026-12-24");
    const summary = summarizeUsage(
      [
        record(),
        record({
          timestamp: at("2026-12-24"),
          model: "model-b",
          sessionId: "session-b",
          inputTokens: 300,
          outputTokens: 100,
          cost: 1.5,
          cacheReadTokens: 0,
          cacheWriteTokens: 0,
        }),
        record({
          timestamp: at("2026-12-24"),
          inputTokens: 20,
          outputTokens: 10,
          cost: 0.05,
          cacheReadTokens: 0,
          cacheWriteTokens: 0,
          unpriced: true,
        }),
        // Outside the window: never counted.
        record({ timestamp: at("2026-12-01"), cost: 99 }),
      ],
      { now, windowDays: 7 },
    );

    expect(summary.today).toBe("2026-12-24");
    expect(summary.firstDay).toBe("2026-12-18");
    expect(summary.daily.map((point) => point.day)).toEqual([
      "2026-12-18",
      "2026-12-19",
      "2026-12-20",
      "2026-12-21",
      "2026-12-22",
      "2026-12-23",
      "2026-12-24",
    ]);
    expect(summary.daily[2]).toMatchObject({
      day: "2026-12-20",
      requests: 1,
      totalTokens: 150,
      cost: 0.25,
    });
    expect(summary.daily[6]).toMatchObject({
      day: "2026-12-24",
      requests: 2,
      inputTokens: 320,
      outputTokens: 110,
      totalTokens: 430,
      cost: 1.55,
      unpricedRequests: 1,
    });
    expect(summary.totals).toMatchObject({
      requests: 3,
      totalTokens: 580,
      cost: 1.8,
      unpricedRequests: 1,
    });
    expect(summary.models.map((model) => model.model)).toEqual([
      "model-b",
      "model-a",
    ]);
    expect(summary.models[1]).toMatchObject({
      requests: 2,
      totalTokens: 180,
      cost: 0.3,
    });
    expect(summary.sessions.map((session) => session.sessionId)).toEqual([
      "session-b",
      "session-a",
    ]);
    expect(summary.sessions[1]).toMatchObject({
      requests: 2,
      cost: 0.3,
      firstUsedAt: at("2026-12-20"),
      lastUsedAt: at("2026-12-24"),
    });
    expect(summary.sessions[1].models).toEqual([
      expect.objectContaining({ model: "model-a", requests: 2 }),
    ]);
  });

  it("counts active days and streaks over the window", () => {
    const now = at("2026-12-24");
    const summary = summarizeUsage(
      [
        record({ timestamp: at("2026-12-20") }),
        record({ timestamp: at("2026-12-21") }),
        record({ timestamp: at("2026-12-22") }),
        record({ timestamp: at("2026-12-24") }),
      ],
      { now, windowDays: 7 },
    );
    expect(summary.activeDays).toBe(4);
    expect(summary.longestStreak).toBe(3);
    expect(summary.currentStreak).toBe(1);
  });

  it("returns an empty, zero-filled summary when nothing was recorded", () => {
    const summary = summarizeUsage([], {
      now: at("2026-12-24"),
      windowDays: 7,
    });
    expect(summary.totals.requests).toBe(0);
    expect(summary.totals.cost).toBe(0);
    expect(summary.daily).toHaveLength(7);
    expect(summary.daily.every((point) => point.requests === 0)).toBe(true);
    expect(summary.sessions).toEqual([]);
    expect(summary.models).toEqual([]);
    expect(summary.currentStreak).toBe(0);
    expect(summary.longestStreak).toBe(0);
  });

  it("groups missing session ids and model names under stable keys", () => {
    const summary = summarizeUsage([record({ sessionId: "", model: "" })], {
      now: at("2026-12-20"),
      windowDays: 1,
    });
    expect(summary.sessions[0].sessionId).toBe("");
    expect(summary.models[0].model).toBe("unknown");
  });

  it("sums a range of daily buckets", () => {
    const summary = summarizeUsage(
      [
        record({ timestamp: at("2026-12-23"), cost: 0.5 }),
        record({ timestamp: at("2026-12-24"), cost: 0.25 }),
      ],
      { now: at("2026-12-24"), windowDays: 30 },
    );
    expect(sumUsageTotals(summary.daily.slice(-1)).cost).toBe(0.25);
    expect(sumUsageTotals(summary.daily.slice(-2)).requests).toBe(2);
  });
});
