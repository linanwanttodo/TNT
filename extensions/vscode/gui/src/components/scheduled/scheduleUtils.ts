export type ScheduleKind =
  "hourly" | "daily" | "weekly" | "custom" | "interval";

export interface ScheduleForm {
  kind: ScheduleKind;
  hourlyMinute: string;
  dailyTime: string;
  weeklyDays: number[];
  weeklyTime: string;
  cron: string;
  intervalMinutes: string;
}

export interface ScheduleTrigger {
  cron?: string;
  intervalMinutes?: number;
}

const WEEKDAY_SHORT = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];

export function localTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

export function emptyScheduleForm(): ScheduleForm {
  return {
    kind: "daily",
    hourlyMinute: "0",
    dailyTime: "09:00",
    weeklyDays: [1],
    weeklyTime: "09:00",
    cron: "0 9 * * *",
    intervalMinutes: "60",
  };
}

function parseClock(value: string): { hour: number; minute: number } | null {
  const match = /^(\d{1,2}):(\d{2})$/.exec(value.trim());
  if (!match) return null;
  const hour = Number(match[1]);
  const minute = Number(match[2]);
  if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null;
  return { hour, minute };
}

function parseMinute(value: string): number | null {
  if (!/^\d{1,2}$/.test(value.trim())) return null;
  const minute = Number(value);
  return minute >= 0 && minute <= 59 ? minute : null;
}

function parseWeekdays(value: string): number[] | null {
  const out = new Set<number>();
  for (const raw of value.split(",")) {
    const token = raw.trim().toLowerCase();
    if (!token) return null;
    let day: number;
    if (/^\d+$/.test(token)) {
      day = Number(token);
      if (day === 7) day = 0;
    } else {
      day = WEEKDAY_SHORT.indexOf(token.slice(0, 3));
    }
    if (day < 0 || day > 6) return null;
    out.add(day);
  }
  return out.size > 0 ? [...out].sort((a, b) => a - b) : null;
}

/** Translate the visual schedule builder into the core trigger shape. */
export function buildScheduleTrigger(form: ScheduleForm): {
  trigger?: ScheduleTrigger;
  error?:
    | "invalidTime"
    | "invalidCron"
    | "invalidMinute"
    | "invalidInterval"
    | "invalidWeekday";
} {
  switch (form.kind) {
    case "hourly": {
      const minute = parseMinute(form.hourlyMinute);
      if (minute === null) return { error: "invalidMinute" };
      return { trigger: { cron: `${minute} * * * *` } };
    }
    case "daily": {
      const clock = parseClock(form.dailyTime);
      if (!clock) return { error: "invalidTime" };
      return {
        trigger: { cron: `${clock.minute} ${clock.hour} * * *` },
      };
    }
    case "weekly": {
      const clock = parseClock(form.weeklyTime);
      if (!clock) return { error: "invalidTime" };
      if (form.weeklyDays.length === 0) return { error: "invalidWeekday" };
      const days = [...new Set(form.weeklyDays)]
        .sort((a, b) => a - b)
        .join(",");
      return {
        trigger: { cron: `${clock.minute} ${clock.hour} * * ${days}` },
      };
    }
    case "interval": {
      const minutes = Number(form.intervalMinutes);
      if (!Number.isInteger(minutes) || minutes < 1) {
        return { error: "invalidInterval" };
      }
      return { trigger: { intervalMinutes: minutes } };
    }
    case "custom": {
      const cron = form.cron.trim();
      if (!cron) return { error: "invalidCron" };
      return { trigger: { cron } };
    }
  }
}

function pad2(value: number): string {
  return String(value).padStart(2, "0");
}

/** Recognize the presets this builder creates; anything else stays custom. */
export function parseScheduleForm(task: {
  cron?: string;
  intervalMinutes?: number;
}): ScheduleForm {
  const form = emptyScheduleForm();
  if (task.intervalMinutes !== undefined) {
    form.kind = "interval";
    form.intervalMinutes = String(task.intervalMinutes);
    return form;
  }
  const cron = task.cron?.trim() ?? "";
  const fields = cron.split(/\s+/);
  if (fields.length === 5) {
    const [minute, hour, dom, month, dow] = fields;
    if (/^\d{1,2}$/.test(minute)) {
      if (hour === "*" && dom === "*" && month === "*" && dow === "*") {
        form.kind = "hourly";
        form.hourlyMinute = minute;
        return form;
      }
      if (
        /^\d{1,2}$/.test(hour) &&
        dom === "*" &&
        month === "*" &&
        dow === "*"
      ) {
        const time = `${pad2(Number(hour))}:${pad2(Number(minute))}`;
        form.kind = "daily";
        form.dailyTime = time;
        form.hourlyMinute = minute;
        return form;
      }
      const days = parseWeekdays(dow);
      if (
        /^\d{1,2}$/.test(hour) &&
        dom === "*" &&
        month === "*" &&
        days &&
        dow !== "*"
      ) {
        const time = `${pad2(Number(hour))}:${pad2(Number(minute))}`;
        form.kind = "weekly";
        form.weeklyTime = time;
        form.weeklyDays = days;
        return form;
      }
    }
  }
  form.kind = "custom";
  form.cron = cron;
  return form;
}

export function formatRunDuration(
  startedAt: string,
  finishedAt?: string,
): string | undefined {
  if (!finishedAt) return undefined;
  const ms = Date.parse(finishedAt) - Date.parse(startedAt);
  if (!Number.isFinite(ms) || ms < 0) return undefined;
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return rest === 0 ? `${minutes}m` : `${minutes}m ${rest}s`;
}

export function formatLocalDateTime(
  iso: string | undefined,
  language: "zh" | "en",
): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString(language === "zh" ? "zh-CN" : "en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}
