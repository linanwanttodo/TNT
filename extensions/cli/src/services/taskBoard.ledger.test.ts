import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("core/session/index.js", () => ({
  currentSessionId: vi.fn(() => "board-session"),
  getCurrentSessionId: vi.fn(() => "board-session"),
  getCurrentTeamRunId: vi.fn(() => undefined),
  listTeamTasks: vi.fn(() => []),
}));

vi.mock("core/services/BackgroundJobService.js", () => ({
  backgroundJobService: { getJobsForSession: vi.fn(() => []) },
}));

import {
  resetSubagentLedgerForTests,
  upsertSubagentLedgerEntry,
} from "core/subagent/runtime/ledger.js";

import { buildTaskBoard } from "./taskBoard.js";

let previousGlobalDir: string | undefined;
let testRoot: string;

beforeEach(() => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-board-ledger-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  resetSubagentLedgerForTests();
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  resetSubagentLedgerForTests();
});

describe("task board ledger source", () => {
  it("projects the current session's delegated runs from the ledger", () => {
    const now = Date.now();
    upsertSubagentLedgerEntry({
      runId: "run-board-1",
      sessionId: "child-board-1",
      parentSessionId: "board-session",
      realmId: 1,
      agentType: "reviewer",
      createdAt: now,
      updatedAt: now,
      status: "running",
      pendingMessages: [],
    });
    upsertSubagentLedgerEntry({
      runId: "run-other-1",
      sessionId: "child-other-1",
      parentSessionId: "other-session",
      realmId: 1,
      agentType: "outsider",
      createdAt: now,
      updatedAt: now,
      status: "running",
      pendingMessages: [],
    });

    const items = buildTaskBoard();

    expect(items).toEqual([
      {
        id: "subagent-run-board-1",
        source: "subagent",
        title: "reviewer",
        status: "active",
        cancelable: false,
      },
    ]);
  });
});
