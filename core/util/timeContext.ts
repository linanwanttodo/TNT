/**
 * Current-time and turn-runtime reminders for the agent loop.
 *
 * The agent should know what time it is and how long the current turn has been
 * running so it can pace long work. The loop emits one reminder at turn start
 * and then one for every completed hour of the turn; the wall clock supplies
 * the displayed time while elapsed runtime comes from a monotonic clock so a
 * system clock change cannot make the runtime jump or go backwards.
 */

export const TIME_REMINDER_INTERVAL_MS = 60 * 60 * 1000;

export interface TurnTimeInjectorOptions {
  /** Wall-clock source in milliseconds since the epoch (displayed time). */
  now?: () => number;
  /** Monotonic clock source in milliseconds (elapsed runtime). */
  monotonic?: () => number;
  /** How much runtime must pass between reminders; defaults to one hour. */
  intervalMs?: number;
  /** IANA time zone for the displayed clock; defaults to the system zone. */
  timeZone?: string;
}

export interface TurnTimeReminder {
  /** Reminder text to append to the request tail. */
  text: string;
  /** Runtime elapsed when the reminder was produced, in milliseconds. */
  elapsedMs: number;
}

/** Returns the system's IANA time zone, falling back to UTC. */
export function resolveLocalTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

function effectiveTimeZone(requested?: string): string {
  const zone = requested || resolveLocalTimeZone();
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone });
    return zone;
  } catch {
    return "UTC";
  }
}

/** Formats a local timestamp as YYYY-MM-DD HH:mm in the given time zone. */
export function formatLocalTimestamp(date: Date, timeZone?: string): string {
  const zone = effectiveTimeZone(timeZone);
  const parts = new Intl.DateTimeFormat("en-GB", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).formatToParts(date);
  const value = (type: Intl.DateTimeFormatPartTypes) =>
    parts.find((part) => part.type === type)?.value ?? "";
  // Some ICU builds render midnight as 24:xx with hourCycle h23; normalize.
  const hour = value("hour") === "24" ? "00" : value("hour");
  return `${value("year")}-${value("month")}-${value("day")} ${hour}:${value("minute")}`;
}

/** Formats elapsed milliseconds as a short minute/hour duration. */
export function formatTurnRuntime(elapsedMs: number): string {
  const totalMinutes = Math.max(0, Math.floor(Math.max(0, elapsedMs) / 60_000));
  if (totalMinutes < 1) return "under 1 minute";
  if (totalMinutes < 60) {
    return `${totalMinutes} ${totalMinutes === 1 ? "minute" : "minutes"}`;
  }
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  const hourPart = `${hours} ${hours === 1 ? "hour" : "hours"}`;
  return minutes === 0
    ? hourPart
    : `${hourPart} ${minutes} ${minutes === 1 ? "minute" : "minutes"}`;
}

/** Builds the reminder text injected into the request tail. */
export function buildTurnTimeReminderText(
  date: Date,
  elapsedMs: number,
  timeZone?: string,
): string {
  const zone = effectiveTimeZone(timeZone);
  return `Current time: ${formatLocalTimestamp(date, zone)} ${zone}. This turn has been running for ${formatTurnRuntime(elapsedMs)}.`;
}

/**
 * Emits a reminder at turn start and then once for every full interval of
 * turn runtime. Calling `due()` returns null between reminder points; it never
 * rewrites earlier messages, so the cached prefix stays intact.
 */
export class TurnTimeInjector {
  private readonly now: () => number;
  private readonly monotonic: () => number;
  private readonly intervalMs: number;
  private readonly timeZone?: string;
  private turnStartedAt: number | null = null;
  private nextDueElapsed = 0;

  constructor(options: TurnTimeInjectorOptions = {}) {
    this.now = options.now ?? (() => Date.now());
    this.monotonic =
      options.monotonic ??
      (() =>
        typeof performance !== "undefined" &&
        typeof performance.now === "function"
          ? performance.now()
          : Date.now());
    this.intervalMs = Math.max(
      1,
      options.intervalMs ?? TIME_REMINDER_INTERVAL_MS,
    );
    this.timeZone = options.timeZone;
  }

  /** Begins a new turn: the next `due()` call emits the turn-start reminder. */
  startTurn(): void {
    this.turnStartedAt = this.monotonic();
    this.nextDueElapsed = 0;
  }

  /** Current runtime of the active turn, or null before one started. */
  elapsedMs(): number | null {
    if (this.turnStartedAt === null) return null;
    return Math.max(0, this.monotonic() - this.turnStartedAt);
  }

  /** Returns the next due reminder, or null if none is due yet. */
  due(): TurnTimeReminder | null {
    if (this.turnStartedAt === null) return null;
    const elapsedMs = Math.max(0, this.monotonic() - this.turnStartedAt);
    if (elapsedMs < this.nextDueElapsed) return null;
    this.nextDueElapsed =
      (Math.floor(elapsedMs / this.intervalMs) + 1) * this.intervalMs;
    return {
      text: buildTurnTimeReminderText(
        new Date(this.now()),
        elapsedMs,
        this.timeZone,
      ),
      elapsedMs,
    };
  }

  /** Ends the turn; subsequent `due()` calls return null until restarted. */
  endTurn(): void {
    this.turnStartedAt = null;
    this.nextDueElapsed = 0;
  }
}
