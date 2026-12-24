import type { ChatHistoryItem } from "core/index.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  resetSubagentLedgerForTests,
  upsertSubagentLedgerEntry,
} from "core/subagent/runtime/ledger.js";

import { backgroundJobService } from "core/services/BackgroundJobService.js";
import { buildTaskBoard } from "./taskBoard.js";

const SESSION_A = "board-session-a";
const SESSION_B = "board-session-b";

/**
 * A history carrying one todo, the way a Todo tool result leaves it: the
 * list lives in the tool result, so the replay finds it again.
 */
function historyWithTodo(text: string): ChatHistoryItem[] {
  return [
    {
      message: { role: "assistant", content: "" },
      contextItems: [],
      toolCallStates: [
        {
          toolCall: { function: { name: "Todo" } },
          output: [
            {
              content: `tnt-todo:${JSON.stringify({
                action: "add",
                todos: [{ id: 1, text, done: false }],
                nextId: 2,
              })}`,
            },
          ],
        },
      ],
    },
  ] as unknown as ChatHistoryItem[];
}

function ledgerEntry(
  runId: string,
  parentSessionId: string,
  agentType: string,
): void {
  const now = Date.now();
  upsertSubagentLedgerEntry({
    runId,
    sessionId: `child-${runId}`,
    parentSessionId,
    realmId: 1,
    agentType,
    createdAt: now,
    updatedAt: now,
    status: "running",
    pendingMessages: [],
  });
}

describe("a session's task board", () => {
  beforeEach(() => {
    resetSubagentLedgerForTests();
  });

  afterEach(() => {
    resetSubagentLedgerForTests();
    backgroundJobService.killAllJobs();
  });

  it("lists the work of its own session only", () => {
    const jobA = backgroundJobService.createJob("npm test", "shell", SESSION_A);
    const jobB = backgroundJobService.createJob(
      "rm -rf build",
      "shell",
      SESSION_B,
    );
    ledgerEntry("run-a", SESSION_A, "reviewer");
    ledgerEntry("run-b", SESSION_B, "outsider");

    const boardA = buildTaskBoard(
      historyWithTodo("write the parser"),
      SESSION_A,
    );
    const boardB = buildTaskBoard(
      historyWithTodo("ship the release"),
      SESSION_B,
    );

    expect(boardA.map((item) => item.id)).toEqual([
      "todo-1",
      jobA!.id,
      "subagent-run-a",
    ]);
    expect(boardB.map((item) => item.id)).toEqual([
      "todo-1",
      jobB!.id,
      "subagent-run-b",
    ]);

    const titlesA = boardA.map((item) => item.title);
    expect(titlesA).toContain("write the parser");
    expect(titlesA).not.toContain("ship the release");
    expect(titlesA).not.toContain("rm -rf build");
    expect(titlesA).not.toContain("outsider");
  });

  it("stops a job only for the session that owns it", () => {
    const jobA = backgroundJobService.createJob("npm test", "shell", SESSION_A);
    const jobB = backgroundJobService.createJob(
      "rm -rf build",
      "shell",
      SESSION_B,
    );

    expect(backgroundJobService.cancelJob(jobB!.id, SESSION_A)).toBe(false);
    expect(
      backgroundJobService.getJobForSession(jobB!.id, SESSION_B)?.status,
    ).toBe("pending");

    expect(backgroundJobService.cancelJob(jobA!.id, SESSION_A)).toBe(true);
    expect(
      backgroundJobService.getJobForSession(jobA!.id, SESSION_A)?.status,
    ).toBe("cancelled");
  });
});
