import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  listSubagentLedger,
  pruneSubagentLedger,
  resetSubagentLedgerForTests,
  subagentLedgerPath,
  upsertSubagentLedgerEntry,
  updateSubagentLedgerEntry,
} from "core/subagent/runtime/ledger.js";

let previousGlobalDir: string | undefined;
let testRoot: string;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ledger-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  resetSubagentLedgerForTests();
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  resetSubagentLedgerForTests();
});

function entry(
  runId: string,
  status: "pending" | "running" | "done" = "running",
) {
  return {
    runId,
    sessionId: `child-${runId}`,
    parentSessionId: "parent",
    realmId: 1,
    agentType: "agent",
    createdAt: Date.now(),
    updatedAt: Date.now(),
    status,
    pendingMessages: [] as string[],
  };
}

describe("subagent run ledger", () => {
  it("persists a run and settles it when the process is gone", () => {
    upsertSubagentLedgerEntry(entry("run-1", "running"));
    expect(fs.existsSync(subagentLedgerPath())).toBe(true);

    // A new process opens the same state directory: no executor is left.
    resetSubagentLedgerForTests();
    const [settled] = listSubagentLedger("parent");

    expect(settled).toMatchObject({
      runId: "run-1",
      status: "failed",
    });
    expect(settled?.result?.success).toBe(false);
    expect(settled?.result?.error).toContain("process exited");
  });

  it("updates a finished run without settling it again", () => {
    upsertSubagentLedgerEntry(entry("run-2", "running"));
    updateSubagentLedgerEntry("run-2", {
      status: "done",
      result: { success: true, response: "finished" },
    });

    resetSubagentLedgerForTests();
    expect(listSubagentLedger("parent")[0]).toMatchObject({
      runId: "run-2",
      status: "done",
      result: { success: true, response: "finished" },
    });
  });

  it("filters by parent and keeps the newest entries", () => {
    for (let index = 0; index < 5; index += 1) {
      const item = entry(`run-${index}`, "done");
      item.updatedAt = Date.now() + index;
      upsertSubagentLedgerEntry(item);
    }

    expect(listSubagentLedger("parent")).toHaveLength(5);
    expect(listSubagentLedger("other")).toHaveLength(0);

    pruneSubagentLedger(2);
    const kept = listSubagentLedger();
    expect(kept).toHaveLength(2);
    expect(kept.map((item) => item.runId)).toEqual(["run-4", "run-3"]);
  });
});
