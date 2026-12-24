import fs from "fs";
import os from "os";
import path from "path";

import { appendUsageRecord } from "core/usage/usageLedger.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { handleUsage } from "./usage.js";

let dir: string;
let previous: string | undefined;

beforeEach(() => {
  previous = process.env.TNT_USAGE_DIR;
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-usage-handler-"));
  process.env.TNT_USAGE_DIR = dir;
});

afterEach(() => {
  if (previous === undefined) {
    delete process.env.TNT_USAGE_DIR;
  } else {
    process.env.TNT_USAGE_DIR = previous;
  }
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("handleUsage", () => {
  it("reports the local ledger with heatmap and session spend", () => {
    appendUsageRecord(
      {
        timestamp: Date.now(),
        sessionId: "session-one-12345",
        model: "claude-sonnet",
        inputTokens: 1200,
        outputTokens: 300,
        cacheReadTokens: 0,
        cacheWriteTokens: 0,
        cost: 0.5,
      },
      { dir },
    );

    const result = handleUsage();
    const output = typeof result.output === "string" ? result.output : "";

    expect(output).toContain("Usage");
    expect(output).toContain("session-...");
    expect(output).toContain("claude-sonnet");
    expect(output).toContain("Daily activity");
    expect(output).toContain(dir);
  });

  it("shows an empty state before any usage exists", () => {
    const result = handleUsage();
    const output = typeof result.output === "string" ? result.output : "";
    expect(output).toContain("No usage recorded yet");
  });
});
