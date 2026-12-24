import { describe, expect, it } from "vitest";
import {
  buildScheduleTrigger,
  emptyScheduleForm,
  formatRunDuration,
  parseScheduleForm,
} from "./scheduleUtils";

describe("schedule form <-> trigger", () => {
  it("builds cron expressions for hourly, daily and weekly presets", () => {
    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "hourly",
        hourlyMinute: "15",
      }).trigger,
    ).toEqual({ cron: "15 * * * *" });

    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "daily",
        dailyTime: "07:05",
      }).trigger,
    ).toEqual({ cron: "5 7 * * *" });

    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "weekly",
        weeklyTime: "09:30",
        weeklyDays: [5, 1, 3],
      }).trigger,
    ).toEqual({ cron: "30 9 * * 1,3,5" });
  });

  it("keeps custom cron and intervals, and reports invalid input", () => {
    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "custom",
        cron: "*/15 9-17 * * mon-fri",
      }).trigger,
    ).toEqual({ cron: "*/15 9-17 * * mon-fri" });

    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "interval",
        intervalMinutes: "45",
      }).trigger,
    ).toEqual({ intervalMinutes: 45 });

    expect(
      buildScheduleTrigger({ ...emptyScheduleForm(), kind: "custom", cron: "" })
        .error,
    ).toBe("invalidCron");
    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "weekly",
        weeklyDays: [],
      }).error,
    ).toBe("invalidWeekday");
    expect(
      buildScheduleTrigger({
        ...emptyScheduleForm(),
        kind: "interval",
        intervalMinutes: "0",
      }).error,
    ).toBe("invalidInterval");
  });

  it("recognizes presets back from stored tasks", () => {
    expect(parseScheduleForm({ cron: "0 * * * *" })).toMatchObject({
      kind: "hourly",
      hourlyMinute: "0",
    });
    expect(parseScheduleForm({ cron: "5 9 * * *" })).toMatchObject({
      kind: "daily",
      dailyTime: "09:05",
    });
    expect(parseScheduleForm({ cron: "0 9 * * 1,5" })).toMatchObject({
      kind: "weekly",
      weeklyTime: "09:00",
      weeklyDays: [1, 5],
    });
    expect(parseScheduleForm({ cron: "*/5 * * * *" })).toMatchObject({
      kind: "custom",
      cron: "*/5 * * * *",
    });
    expect(parseScheduleForm({ intervalMinutes: 90 })).toMatchObject({
      kind: "interval",
      intervalMinutes: "90",
    });
  });

  it("formats run durations", () => {
    expect(
      formatRunDuration("2026-12-19T01:00:00.000Z", "2026-12-19T01:00:08.000Z"),
    ).toBe("8s");
    expect(
      formatRunDuration("2026-12-19T01:00:00.000Z", "2026-12-19T01:02:05.000Z"),
    ).toBe("2m 5s");
    expect(formatRunDuration("2026-12-19T01:00:00.000Z")).toBeUndefined();
  });
});
