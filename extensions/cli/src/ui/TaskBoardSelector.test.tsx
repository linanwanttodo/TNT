import { render } from "ink-testing-library";
import React from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("../services/taskBoard.js", () => ({
  buildTaskBoard: vi.fn(() => [
    {
      id: "bg-1",
      source: "job",
      title: "npm test",
      status: "active",
      cancelable: true,
    },
    {
      id: "todo-1",
      source: "todo",
      title: "write the parser",
      status: "pending",
      cancelable: false,
    },
    {
      id: "team-1",
      source: "team",
      title: "review the parser",
      status: "active",
      cancelable: false,
    },
    {
      id: "subagent-run-1",
      source: "subagent",
      title: "reviewer",
      status: "active",
      cancelable: false,
    },
  ]),
}));

vi.mock("core/session/index.js", () => ({
  getCurrentSession: vi.fn(() => ({ history: [] })),
  getCurrentSessionId: vi.fn(() => "test-session"),
}));

vi.mock("core/services/BackgroundJobService.js", () => ({
  backgroundJobService: { cancelJob: vi.fn(() => true) },
}));

import { backgroundJobService } from "core/services/BackgroundJobService.js";

import { TaskBoardSelector } from "./TaskBoardSelector.js";

const settle = () => new Promise((resolve) => setTimeout(resolve, 20));

describe("TaskBoardSelector", () => {
  it("renders todos, jobs and team tasks in one list", () => {
    const view = render(<TaskBoardSelector onCancel={vi.fn()} />);
    const frame = view.lastFrame() ?? "";
    expect(frame).toContain("Task Board (4)");
    expect(frame).toContain("write the parser");
    expect(frame).toContain("npm test");
    expect(frame).toContain("review the parser");
    expect(frame).toContain("subagent");
    expect(frame).toContain("reviewer");
    view.unmount();
  });

  it("cancels a job for the session that owns it", async () => {
    const view = render(<TaskBoardSelector onCancel={vi.fn()} />);
    await settle();

    view.stdin.write("x");
    await settle();

    expect(backgroundJobService.cancelJob).toHaveBeenCalledWith(
      "bg-1",
      "test-session",
    );
    view.unmount();
  });
});
