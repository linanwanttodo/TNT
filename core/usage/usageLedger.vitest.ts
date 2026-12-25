import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  appendUsageRecord,
  readUsageRecords,
  readUsageSummary,
  USAGE_MAX_DAILY_BYTES,
  USAGE_RETENTION_DAYS,
} from "./usageLedger.js";
import { localDayKey, type UsageRecord } from "./usageSummary.js";

const dirs: string[] = [];

function tempDir(): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-usage-ledger-"));
  dirs.push(dir);
  return dir;
}

function noon(day: string): number {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date, 12).getTime();
}

function rec(
  timestamp: number,
  overrides: Partial<UsageRecord> = {},
): UsageRecord {
  return {
    timestamp,
    sessionId: "s1",
    model: "m1",
    inputTokens: 10,
    outputTokens: 5,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    cost: 0.1,
    ...overrides,
  };
}

afterEach(() => {
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("usage ledger", () => {
  it("appends per-day JSONL files and reads them back", () => {
    const dir = tempDir();
    const day = "2026-12-24";
    expect(appendUsageRecord(rec(noon(day)), { dir })).toBe(true);
    expect(
      appendUsageRecord(rec(noon(day), { cost: 0.2, unpriced: true }), { dir }),
    ).toBe(true);
    expect(appendUsageRecord(rec(noon("2026-12-23")), { dir })).toBe(true);

    const files = fs.readdirSync(dir).sort();
    expect(files).toEqual(["usage-2026-12-23.jsonl", "usage-2026-12-24.jsonl"]);
    const lines = fs
      .readFileSync(path.join(dir, `usage-${day}.jsonl`), "utf8")
      .trim()
      .split("\n");
    expect(lines).toHaveLength(2);
    expect(JSON.parse(lines[0]).sessionId).toBe("s1");

    const records = readUsageRecords({ dir });
    expect(records).toHaveLength(3);
    expect(
      records.filter((r) => localDayKey(r.timestamp) === day),
    ).toHaveLength(2);
    expect(readUsageRecords({ dir, sinceDay: day })).toHaveLength(2);
  });

  it("clamps invalid numbers and skips malformed lines", () => {
    const dir = tempDir();
    fs.writeFileSync(
      path.join(dir, "usage-2026-12-24.jsonl"),
      [
        JSON.stringify(
          rec(noon("2026-12-24"), {
            inputTokens: -5,
            outputTokens: NaN,
            cost: -1,
          }),
        ),
        "not json",
        JSON.stringify({ timestamp: 0 }),
        "",
      ].join("\n"),
    );
    const records = readUsageRecords({ dir });
    expect(records).toHaveLength(1);
    expect(records[0]).toMatchObject({
      inputTokens: 0,
      outputTokens: 0,
      cost: 0,
    });
  });

  it("stops appending once a day file reaches its size cap", () => {
    const dir = tempDir();
    const day = "2026-12-24";
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(
      path.join(dir, `usage-${day}.jsonl`),
      "x".repeat(USAGE_MAX_DAILY_BYTES),
    );
    expect(appendUsageRecord(rec(noon(day)), { dir })).toBe(false);
    expect(
      fs.readFileSync(path.join(dir, `usage-${day}.jsonl`), "utf8"),
    ).toHaveLength(USAGE_MAX_DAILY_BYTES);
  });

  it("prunes files past the retention window", () => {
    const dir = tempDir();
    const now = noon("2026-12-24");
    const old = rec(now - (USAGE_RETENTION_DAYS + 5) * 86400000);
    const recent = rec(now - 2 * 86400000);
    appendUsageRecord(old, { dir, now });
    appendUsageRecord(recent, { dir, now });
    const oldFile = `usage-${localDayKey(old.timestamp)}.jsonl`;
    expect(fs.existsSync(path.join(dir, oldFile))).toBe(false);
    expect(fs.readdirSync(dir)).toHaveLength(1);
  });

  it("does not prune recent days when the clock moved backwards", () => {
    const dir = tempDir();
    const later = noon("2026-12-24");
    const rolledBack = noon("2026-11-01");
    appendUsageRecord(rec(later), { dir, now: later });
    const futureFile = `usage-${localDayKey(later)}.jsonl`;
    fs.writeFileSync(
      path.join(dir, `usage-2026-12-01.jsonl`),
      `${JSON.stringify(rec(noon("2026-12-01")))}\n`,
    );

    appendUsageRecord(rec(rolledBack), { dir, now: rolledBack });

    expect(fs.existsSync(path.join(dir, futureFile))).toBe(true);
    expect(fs.existsSync(path.join(dir, "usage-2026-12-01.jsonl"))).toBe(true);
  });

  it("summarizes the ledger from disk", () => {
    const dir = tempDir();
    const now = noon("2026-12-24");
    appendUsageRecord(rec(now, { cost: 1.5 }), { dir, now });
    appendUsageRecord(rec(now - 86400000, { cost: 0.5, sessionId: "s2" }), {
      dir,
      now,
    });
    const summary = readUsageSummary({ dir, now, windowDays: 7 });
    expect(summary.totals.requests).toBe(2);
    expect(summary.totals.cost).toBe(2);
    expect(summary.sessions).toHaveLength(2);
  });

  it("returns an empty summary when the directory does not exist", () => {
    const dir = path.join(tempDir(), "missing");
    const summary = readUsageSummary({ dir, now: noon("2026-12-24") });
    expect(summary.totals.requests).toBe(0);
    expect(summary.daily).toHaveLength(371);
  });
});
