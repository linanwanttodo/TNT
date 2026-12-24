/**
 * One recorded model request. The ledger writes these as JSON lines under the
 * local TNT home so every surface (CLI and VS Code settings) reads the same
 * history.
 */
export interface UsageRecord {
  timestamp: number;
  sessionId: string;
  model: string;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  cost: number;
  /** ISO 4217 currency of `cost`; model prices are USD. */
  currency?: string;
  /** True when the cost is an estimate (no provider usage, or no model price). */
  estimated?: boolean;
  unpriced?: boolean;
}

export interface UsageTotals {
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  totalTokens: number;
  cost: number;
  requests: number;
  unpricedRequests: number;
  estimatedRequests: number;
}

export interface UsageDaily extends UsageTotals {
  /** Local calendar day, YYYY-MM-DD. */
  day: string;
}

export interface UsageByModel extends UsageTotals {
  model: string;
}

export interface UsageBySession extends UsageTotals {
  sessionId: string;
  firstUsedAt: number;
  lastUsedAt: number;
  models: UsageByModel[];
}

export interface UsageSummary {
  generatedAt: number;
  currency: string;
  today: string;
  firstDay: string;
  /** Contiguous window oldest to newest, zero-filled for days without usage. */
  daily: UsageDaily[];
  sessions: UsageBySession[];
  models: UsageByModel[];
  totals: UsageTotals;
  activeDays: number;
  currentStreak: number;
  longestStreak: number;
}

/** 53 weeks: one GitHub-style heatmap column per week, plus the current day. */
export const USAGE_WINDOW_DAYS = 371;

const UNKNOWN_MODEL = "unknown";

export function emptyUsageTotals(): UsageTotals {
  return {
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    totalTokens: 0,
    cost: 0,
    requests: 0,
    unpricedRequests: 0,
    estimatedRequests: 0,
  };
}

function finiteNonNegative(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? value
    : 0;
}

/** Local calendar day key; timestamps in one timezone split at local midnight. */
export function localDayKey(timestamp: number): string {
  const date = new Date(timestamp);
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

/** Calendar arithmetic on a YYYY-MM-DD key, staying in local time. */
export function shiftDay(day: string, delta: number): string {
  const [year, month, date] = day.split("-").map(Number);
  return localDayKey(new Date(year, month - 1, date + delta).getTime());
}

/** Contiguous local day keys ending at the day of `now`, oldest first. */
export function usageDayRange(now: number, days: number): string[] {
  const count = Math.max(1, Math.floor(days));
  const today = localDayKey(now);
  const range: string[] = [];
  for (let offset = count - 1; offset >= 0; offset -= 1) {
    range.push(shiftDay(today, -offset));
  }
  return range;
}

function addRecord(bucket: UsageTotals, record: UsageRecord): void {
  const input = finiteNonNegative(record.inputTokens);
  const output = finiteNonNegative(record.outputTokens);
  bucket.inputTokens += input;
  bucket.outputTokens += output;
  bucket.cacheReadTokens += finiteNonNegative(record.cacheReadTokens);
  bucket.cacheWriteTokens += finiteNonNegative(record.cacheWriteTokens);
  bucket.totalTokens += input + output;
  bucket.cost += finiteNonNegative(record.cost);
  bucket.requests += 1;
  if (record.unpriced) {
    bucket.unpricedRequests += 1;
  }
  if (record.estimated) {
    bucket.estimatedRequests += 1;
  }
}

export function sumUsageTotals(items: readonly UsageTotals[]): UsageTotals {
  const total = emptyUsageTotals();
  for (const item of items) {
    total.inputTokens += finiteNonNegative(item.inputTokens);
    total.outputTokens += finiteNonNegative(item.outputTokens);
    total.cacheReadTokens += finiteNonNegative(item.cacheReadTokens);
    total.cacheWriteTokens += finiteNonNegative(item.cacheWriteTokens);
    total.totalTokens += finiteNonNegative(item.totalTokens);
    total.cost += finiteNonNegative(item.cost);
    total.requests += finiteNonNegative(item.requests);
    total.unpricedRequests += finiteNonNegative(item.unpricedRequests);
    total.estimatedRequests += finiteNonNegative(item.estimatedRequests);
  }
  return total;
}

function compareUsage(
  a: { cost: number; totalTokens: number },
  b: { cost: number; totalTokens: number },
): number {
  if (b.cost !== a.cost) {
    return b.cost - a.cost;
  }
  return b.totalTokens - a.totalTokens;
}

function streakLengths(active: readonly boolean[]): {
  current: number;
  longest: number;
} {
  let longest = 0;
  let run = 0;
  for (const day of active) {
    run = day ? run + 1 : 0;
    if (run > longest) {
      longest = run;
    }
  }
  let current = 0;
  for (let index = active.length - 1; index >= 0; index -= 1) {
    if (!active[index]) break;
    current += 1;
  }
  return { current, longest };
}

export function summarizeUsage(
  records: readonly UsageRecord[],
  options: { now: number; windowDays?: number },
): UsageSummary {
  const windowDays = Math.max(
    1,
    Math.floor(options.windowDays ?? USAGE_WINDOW_DAYS),
  );
  const days = usageDayRange(options.now, windowDays);
  const firstDay = days[0];
  const today = days[days.length - 1];

  const dailyMap = new Map<string, UsageDaily>();
  for (const day of days) {
    dailyMap.set(day, { day, ...emptyUsageTotals() });
  }

  const modelMap = new Map<string, UsageByModel>();
  const sessionMap = new Map<
    string,
    UsageBySession & { modelMap: Map<string, UsageByModel> }
  >();
  const totals = emptyUsageTotals();

  for (const record of records) {
    if (!record || !Number.isFinite(record.timestamp)) continue;
    const day = localDayKey(record.timestamp);
    const bucket = dailyMap.get(day);
    if (!bucket || day < firstDay || day > today) continue;

    addRecord(bucket, record);
    addRecord(totals, record);

    const model = record.model || UNKNOWN_MODEL;
    let modelUsage = modelMap.get(model);
    if (!modelUsage) {
      modelUsage = { model, ...emptyUsageTotals() };
      modelMap.set(model, modelUsage);
    }
    addRecord(modelUsage, record);

    const sessionId = record.sessionId || "";
    let session = sessionMap.get(sessionId);
    if (!session) {
      session = {
        sessionId,
        ...emptyUsageTotals(),
        firstUsedAt: record.timestamp,
        lastUsedAt: record.timestamp,
        models: [],
        modelMap: new Map(),
      };
      sessionMap.set(sessionId, session);
    }
    addRecord(session, record);
    session.firstUsedAt = Math.min(session.firstUsedAt, record.timestamp);
    session.lastUsedAt = Math.max(session.lastUsedAt, record.timestamp);
    let sessionModel = session.modelMap.get(model);
    if (!sessionModel) {
      sessionModel = { model, ...emptyUsageTotals() };
      session.modelMap.set(model, sessionModel);
    }
    addRecord(sessionModel, record);
  }

  const sessions = [...sessionMap.values()]
    .map(({ modelMap: perSessionModels, ...session }) => ({
      ...session,
      models: [...perSessionModels.values()].sort(
        (a, b) => compareUsage(a, b) || a.model.localeCompare(b.model),
      ),
    }))
    .sort(
      (a, b) => compareUsage(a, b) || a.sessionId.localeCompare(b.sessionId),
    );

  const models = [...modelMap.values()].sort(
    (a, b) => compareUsage(a, b) || a.model.localeCompare(b.model),
  );
  const daily = days.map((day) => dailyMap.get(day)!);
  const streaks = streakLengths(daily.map((point) => point.requests > 0));

  return {
    generatedAt: options.now,
    currency: "USD",
    today,
    firstDay,
    daily,
    sessions,
    models,
    totals,
    activeDays: daily.filter((point) => point.requests > 0).length,
    currentStreak: streaks.current,
    longestStreak: streaks.longest,
  };
}
