import { describe, expect, it } from "vitest";

import type { BackgroundJob } from "core/services/BackgroundJobService.js";

import {
  formatTaskBoard,
  projectTaskBoard,
  type BoardItem,
} from "./taskBoard.js";

function job(overrides: Partial<BackgroundJob>): BackgroundJob {
  return {
    id: "bg-1",
    status: "running",
    kind: "shell",
    command: "npm test",
    output: "",
    exitCode: null,
    startTime: new Date(),
    endTime: null,
    ...overrides,
  } as BackgroundJob;
}

describe("task board", () => {
  it("normalizes todos, jobs and team tasks into one list", () => {
    const items = projectTaskBoard({
      todos: [{ id: 1, text: "write the parser", done: false }],
      jobs: [job({})],
      tasks: [
        {
          taskId: "t1",
          subject: "review the parser",
          status: "in_progress",
          owner: "reviewer",
          blocked: false,
        } as never,
      ],
    });

    expect(items).toEqual([
      {
        id: "todo-1",
        source: "todo",
        title: "write the parser",
        status: "pending",
        cancelable: false,
      },
      {
        id: "bg-1",
        source: "job",
        title: "npm test",
        status: "active",
        cancelable: true,
      },
      {
        id: "task-t1",
        source: "team",
        title: "review the parser",
        status: "active",
        cancelable: false,
      },
    ]);
  });

  it("maps terminal job states and completed todos", () => {
    const items = projectTaskBoard({
      todos: [{ id: 2, text: "done", done: true }],
      jobs: [
        job({ id: "bg-2", status: "completed" }),
        job({ id: "bg-3", status: "failed" }),
        job({ id: "bg-4", status: "cancelled" }),
      ],
    });

    expect(items.map((item) => item.status)).toEqual([
      "done",
      "done",
      "failed",
      "failed",
    ]);
    expect(items.filter((item) => item.cancelable)).toHaveLength(0);
  });

  it("formats an empty board and a populated one", () => {
    expect(formatTaskBoard([])).toBe("No tasks or jobs.");
    const items: BoardItem[] = [
      {
        id: "todo-1",
        source: "todo",
        title: "write",
        status: "pending",
        cancelable: false,
      },
    ];
    expect(formatTaskBoard(items)).toContain("todo");
    expect(formatTaskBoard(items)).toContain("write");
  });

  it("maps delegated runs alongside todos, jobs and team tasks", () => {
    const items = projectTaskBoard({
      subagents: [
        { runId: "run-1", agentType: "reviewer", status: "running" },
        { runId: "run-2", agentType: "tester", status: "waiting_input" },
        { runId: "run-3", agentType: "fixer", status: "done" },
        { runId: "run-4", agentType: "explorer", status: "failed" },
      ],
    });

    expect(items).toEqual([
      {
        id: "subagent-run-1",
        source: "subagent",
        title: "reviewer",
        status: "active",
        cancelable: false,
      },
      {
        id: "subagent-run-2",
        source: "subagent",
        title: "tester",
        status: "pending",
        cancelable: false,
      },
      {
        id: "subagent-run-3",
        source: "subagent",
        title: "fixer",
        status: "done",
        cancelable: false,
      },
      {
        id: "subagent-run-4",
        source: "subagent",
        title: "explorer",
        status: "failed",
        cancelable: false,
      },
    ]);
    expect(formatTaskBoard(items)).toContain("subagent");
    expect(formatTaskBoard(items)).toContain("reviewer");
  });
});
