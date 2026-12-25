import fs from "fs";
import path from "path";

import { logger } from "../util/log.js";
import { getTntGlobalPath } from "../util/paths.js";

import {
  localDayKey,
  shiftDay,
  summarizeUsage,
  USAGE_WINDOW_DAYS,
  type UsageRecord,
  type UsageSummary,
} from "./usageSummary.js";

/** Daily files older than the heatmap window are removed on the next append. */
export const USAGE_RETENTION_DAYS = USAGE_WINDOW_DAYS;
/** One day's ledger stops growing at this size; older lines stay readable. */
export const USAGE_MAX_DAILY_BYTES = 512 * 1024;

const USAGE_FILE_PATTERN = /^usage-(\d{4}-\d{2}-\d{2})\.jsonl$/;
const lastPruneDayByDir = new Map<string, string>();

/** `$TNT_HOME/usage` unless `TNT_USAGE_DIR` points somewhere else (tests). */
export function usageLedgerDir(): string {
  const override = process.env.TNT_USAGE_DIR;
  if (override) {
    return override;
  }
  return path.join(getTntGlobalPath(), "usage");
}

function finiteNonNegative(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? value
    : 0;
}

function normalizeRecord(record: UsageRecord): UsageRecord {
  return {
    timestamp: Math.round(record.timestamp),
    sessionId: record.sessionId ?? "",
    model: record.model ?? "",
    inputTokens: Math.round(finiteNonNegative(record.inputTokens)),
    outputTokens: Math.round(finiteNonNegative(record.outputTokens)),
    cacheReadTokens: Math.round(finiteNonNegative(record.cacheReadTokens)),
    cacheWriteTokens: Math.round(finiteNonNegative(record.cacheWriteTokens)),
    cost: finiteNonNegative(record.cost),
    currency: record.currency || "USD",
    ...(record.estimated ? { estimated: true } : {}),
    ...(record.unpriced ? { unpriced: true } : {}),
  };
}

function parseRecord(raw: unknown): UsageRecord | undefined {
  if (!raw || typeof raw !== "object") {
    return undefined;
  }
  const value = raw as Record<string, unknown>;
  const timestamp = Number(value.timestamp);
  if (!Number.isFinite(timestamp) || timestamp <= 0) {
    return undefined;
  }
  return {
    timestamp,
    sessionId: typeof value.sessionId === "string" ? value.sessionId : "",
    model: typeof value.model === "string" ? value.model : "",
    inputTokens: finiteNonNegative(value.inputTokens),
    outputTokens: finiteNonNegative(value.outputTokens),
    cacheReadTokens: finiteNonNegative(value.cacheReadTokens),
    cacheWriteTokens: finiteNonNegative(value.cacheWriteTokens),
    cost: finiteNonNegative(value.cost),
    currency: typeof value.currency === "string" ? value.currency : "USD",
    ...(value.estimated === true ? { estimated: true } : {}),
    ...(value.unpriced === true ? { unpriced: true } : {}),
  };
}

function pruneOldFiles(dir: string, now: number): void {
  const today = localDayKey(now);
  if (lastPruneDayByDir.get(dir) === today) {
    return;
  }
  lastPruneDayByDir.set(dir, today);
  const cutoff = shiftDay(today, -USAGE_RETENTION_DAYS);
  const names = fs.readdirSync(dir);
  // A ledger file dated after today means the clock moved back (NTP or a
  // manual change); pruning against the rolled-back cutoff would delete
  // recent days, so skip this run and try again once the clock catches up.
  const ahead = names.some((name) => {
    const match = USAGE_FILE_PATTERN.exec(name);
    return match !== null && match[1] > today;
  });
  if (ahead) {
    return;
  }
  for (const name of names) {
    const match = USAGE_FILE_PATTERN.exec(name);
    if (!match || match[1] >= cutoff) {
      continue;
    }
    try {
      fs.unlinkSync(path.join(dir, name));
    } catch {
      // A file another process already removed or locked is not worth failing.
    }
  }
}

/**
 * Appends one request to its local day's JSONL file. Synchronous on purpose:
 * a CLI print-mode process may exit right after the round, and a small append
 * without fsync is cheap enough to happen inline.
 */
export function appendUsageRecord(
  record: UsageRecord,
  options: { dir?: string; now?: number } = {},
): boolean {
  try {
    const dir = options.dir ?? usageLedgerDir();
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, `usage-${localDayKey(record.timestamp)}.jsonl`);
    let size = 0;
    try {
      size = fs.statSync(file).size;
    } catch {
      size = 0;
    }
    if (size >= USAGE_MAX_DAILY_BYTES) {
      return false;
    }
    fs.appendFileSync(
      file,
      `${JSON.stringify(normalizeRecord(record))}\n`,
      "utf8",
    );
    pruneOldFiles(dir, options.now ?? record.timestamp);
    return true;
  } catch (error) {
    logger.debug("Failed to append usage ledger record", {
      error: String(error),
    });
    return false;
  }
}

/** Reads every readable record, optionally only from `sinceDay` onward. */
export function readUsageRecords(
  options: { dir?: string; sinceDay?: string } = {},
): UsageRecord[] {
  const dir = options.dir ?? usageLedgerDir();
  let names: string[];
  try {
    names = fs.readdirSync(dir);
  } catch {
    return [];
  }
  const files = names
    .map((name) => ({ name, match: USAGE_FILE_PATTERN.exec(name) }))
    .filter(
      (entry): entry is { name: string; match: RegExpExecArray } =>
        entry.match !== null &&
        (options.sinceDay === undefined || entry.match[1] >= options.sinceDay),
    )
    .sort((a, b) => a.match[1].localeCompare(b.match[1]));

  const records: UsageRecord[] = [];
  for (const file of files) {
    let content: string;
    try {
      content = fs.readFileSync(path.join(dir, file.name), "utf8");
    } catch {
      continue;
    }
    for (const line of content.split("\n")) {
      if (!line.trim()) continue;
      try {
        const record = parseRecord(JSON.parse(line));
        if (record) {
          records.push(record);
        }
      } catch {
        // A torn last line from a crash is skipped, not fatal for the rest.
      }
    }
  }
  return records;
}

/** The summary every surface renders, assembled from the local ledger. */
export function readUsageSummary(
  options: { now?: number; windowDays?: number; dir?: string } = {},
): UsageSummary {
  const now = options.now ?? Date.now();
  const windowDays = options.windowDays ?? USAGE_WINDOW_DAYS;
  const today = localDayKey(now);
  const sinceDay = shiftDay(today, -(Math.max(1, Math.floor(windowDays)) - 1));
  const records = readUsageRecords({
    ...(options.dir === undefined ? {} : { dir: options.dir }),
    sinceDay,
  });
  return summarizeUsage(records, { now, windowDays });
}
