import { describe, expect, it } from "vitest";

import {
  TIME_REMINDER_INTERVAL_MS,
  TurnTimeInjector,
  buildTurnTimeReminderText,
  formatLocalTimestamp,
  formatTurnRuntime,
} from "./timeContext";

describe("time reminder formatting", () => {
  it("formats local timestamps in the requested time zone", () => {
    const date = new Date("2026-12-20T10:37:00Z");
    expect(formatLocalTimestamp(date, "Asia/Shanghai")).toBe(
      "2026-12-20 18:37",
    );
    expect(formatLocalTimestamp(date, "UTC")).toBe("2026-12-20 10:37");
  });

  it("formats runtime durations", () => {
    expect(formatTurnRuntime(30_000)).toBe("under 1 minute");
    expect(formatTurnRuntime(62 * 60_000)).toBe("1 hour 2 minutes");
    expect(formatTurnRuntime(2 * 60 * 60_000)).toBe("2 hours");
  });

  it("builds the reminder text with time, zone, and runtime", () => {
    const text = buildTurnTimeReminderText(
      new Date("2026-12-20T10:37:00Z"),
      62 * 60_000,
      "Asia/Shanghai",
    );
    expect(text).toContain("2026-12-20 18:37 Asia/Shanghai");
    expect(text).toContain("1 hour 2 minutes");
  });
});

describe("TurnTimeInjector", () => {
  it("emits at turn start and once per full hour", () => {
    let monotonic = 1_000;
    let wall = Date.parse("2026-12-20T10:00:00Z");
    const injector = new TurnTimeInjector({
      monotonic: () => monotonic,
      now: () => wall,
      timeZone: "UTC",
    });

    expect(injector.due()).toBeNull();
    injector.startTurn();
    expect(injector.due()?.text).toContain("2026-12-20 10:00 UTC");
    expect(injector.due()).toBeNull();

    monotonic += TIME_REMINDER_INTERVAL_MS - 1;
    expect(injector.due()).toBeNull();

    monotonic += 1;
    wall += TIME_REMINDER_INTERVAL_MS;
    const second = injector.due();
    expect(second?.text).toContain("2026-12-20 11:00 UTC");
    expect(second?.elapsedMs).toBe(TIME_REMINDER_INTERVAL_MS);
    expect(injector.due()).toBeNull();

    injector.endTurn();
    expect(injector.due()).toBeNull();
  });

  it("uses monotonic time for runtime even when the wall clock moves back", () => {
    let monotonic = 0;
    let wall = Date.parse("2026-12-20T10:00:00Z");
    const injector = new TurnTimeInjector({
      monotonic: () => monotonic,
      now: () => wall,
      timeZone: "UTC",
      intervalMs: 60_000,
    });
    injector.startTurn();
    injector.due();
    monotonic = 65_000;
    wall -= 2 * 60_000; // clock stepped backwards
    const reminder = injector.due();
    expect(reminder?.elapsedMs).toBe(65_000);
    expect(reminder?.text).toContain("1 minute");
  });
});
