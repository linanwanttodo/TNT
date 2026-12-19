// Minimal 5-field cron parser + next-run computation with IANA timezones.
// Supports: * , - / and month/weekday names. No external dependency.

const MONTHS: Record<string, number> = {
  jan: 1,
  feb: 2,
  mar: 3,
  apr: 4,
  may: 5,
  jun: 6,
  jul: 7,
  aug: 8,
  sep: 9,
  oct: 10,
  nov: 11,
  dec: 12,
};
const DAYS: Record<string, number> = {
  sun: 0,
  mon: 1,
  tue: 2,
  wed: 3,
  thu: 4,
  fri: 5,
  sat: 6,
};

export interface CronSpec {
  minute: Set<number>;
  hour: Set<number>;
  dayOfMonth: Set<number>;
  month: Set<number>;
  dayOfWeek: Set<number>;
  domRestricted: boolean;
  dowRestricted: boolean;
  source: string;
}

function parseField(
  field: string,
  min: number,
  max: number,
  names?: Record<string, number>,
): Set<number> {
  const out = new Set<number>();
  for (const part of field.split(",")) {
    if (!part) throw new Error(`invalid cron field: ${field}`);
    const [rangePart, stepPart] = part.split("/");
    const step = stepPart === undefined ? 1 : Number(stepPart);
    if (!Number.isInteger(step) || step < 1) {
      throw new Error(`invalid cron step: ${part}`);
    }
    const value = (raw: string): number => {
      const named = names?.[raw.toLowerCase()];
      const n = named ?? Number(raw);
      if (!Number.isInteger(n) || n < min || n > max) {
        throw new Error(`cron value out of range [${min}-${max}]: ${raw}`);
      }
      return n;
    };
    let lo: number, hi: number;
    if (rangePart === "*") {
      lo = min;
      hi = max;
    } else if (rangePart.includes("-")) {
      const [a, b] = rangePart.split("-");
      lo = value(a);
      hi = value(b);
      if (hi < lo) throw new Error(`invalid cron range: ${part}`);
    } else {
      lo = hi = value(rangePart);
      if (stepPart !== undefined) hi = max; // "2/5" means 2-max step 5
    }
    for (let v = lo; v <= hi; v += step) out.add(v);
  }
  if (out.size === 0) throw new Error(`empty cron field: ${field}`);
  return out;
}

export function parseCron(expr: string): CronSpec {
  const fields = expr.trim().split(/\s+/);
  if (fields.length !== 5) {
    throw new Error(
      `cron expression must have 5 fields (minute hour day-of-month month day-of-week): ${expr}`,
    );
  }
  const [minute, hour, dom, month, dow] = fields;
  const dayOfWeek = parseField(dow, 0, 7, DAYS);
  if (dayOfWeek.has(7)) {
    dayOfWeek.delete(7);
    dayOfWeek.add(0);
  }
  return {
    minute: parseField(minute, 0, 59),
    hour: parseField(hour, 0, 23),
    dayOfMonth: parseField(dom, 1, 31),
    month: parseField(month, 1, 12, MONTHS),
    dayOfWeek,
    domRestricted: dom !== "*",
    dowRestricted: dow !== "*",
    source: expr.trim(),
  };
}

interface WallClock {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  weekday: number;
}

function wallClock(date: Date, timeZone: string): WallClock {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "numeric",
    minute: "numeric",
    hourCycle: "h23",
    weekday: "short",
  }).formatToParts(date);
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? "";
  return {
    year: Number(get("year")),
    month: Number(get("month")),
    day: Number(get("day")),
    hour: Number(get("hour")) % 24,
    minute: Number(get("minute")),
    weekday: DAYS[get("weekday").toLowerCase().slice(0, 3)] ?? 0,
  };
}

function matches(spec: CronSpec, w: WallClock): boolean {
  if (
    !spec.minute.has(w.minute) ||
    !spec.hour.has(w.hour) ||
    !spec.month.has(w.month)
  ) {
    return false;
  }
  const domOk = spec.dayOfMonth.has(w.day);
  const dowOk = spec.dayOfWeek.has(w.weekday);
  // Standard cron: when both dom and dow are restricted, either may match.
  if (spec.domRestricted && spec.dowRestricted) return domOk || dowOk;
  return domOk && dowOk;
}

/** Next fire time strictly after `from`, evaluated in `timeZone`. */
export function nextCronRun(
  spec: CronSpec,
  from: Date,
  timeZone: string,
): Date {
  // Start at the next whole minute; scan forward minute by minute.
  // Worst case ~1 year of minutes for Feb-29 schedules; bounded and fast
  // enough for a scheduler tick (only computed on save / after a run).
  const start = new Date(from.getTime());
  start.setSeconds(0, 0);
  start.setMinutes(start.getMinutes() + 1);
  const limit = 366 * 24 * 60;
  for (let i = 0; i < limit; i++) {
    const candidate = new Date(start.getTime() + i * 60_000);
    if (matches(spec, wallClock(candidate, timeZone))) return candidate;
  }
  throw new Error(`cron expression has no run within a year: ${spec.source}`);
}

export function isValidTimeZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: tz });
    return true;
  } catch {
    return false;
  }
}
