import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { MockIdeMessenger } from "../../context/MockIdeMessenger";
import { setLanguage } from "../../i18n";
import { renderWithProviders } from "../../util/test/render";
import ScheduledPage from "./index";

function renderPage(messenger: MockIdeMessenger) {
  return renderWithProviders(<ScheduledPage />, {
    mockIdeMessenger: messenger,
  });
}

interface MockTask {
  id: string;
  name: string;
  prompt: string;
  workspace: string;
  model?: string;
  kernelId?: string;
  permissionMode: string;
  enabled: boolean;
  cron?: string;
  intervalMinutes?: number;
  timeZone: string;
  missedPolicy: string;
  createdAt: string;
  updatedAt: string;
  lastRunAt?: string;
  nextRunAt?: string;
}

interface MockRun {
  taskId: string;
  taskName: string;
  startedAt: string;
  finishedAt?: string;
  status: string;
  trigger: string;
  error?: string;
  outputTail?: string;
}

function baseTask(overrides: Partial<MockTask> = {}): MockTask {
  return {
    id: "task-1",
    name: "Daily review",
    prompt: "Review yesterday's commits",
    workspace: "/home/user/project",
    permissionMode: "auto",
    enabled: true,
    cron: "0 9 * * *",
    timeZone: "Asia/Shanghai",
    missedPolicy: "skip",
    createdAt: "2026-12-19T00:00:00.000Z",
    updatedAt: "2026-12-19T00:00:00.000Z",
    nextRunAt: "2026-12-21T01:00:00.000Z",
    ...overrides,
  };
}

function setup(tasks: MockTask[], history: MockRun[] = []) {
  const messenger = new MockIdeMessenger();
  const original = messenger.request.bind(messenger);
  const request = vi.spyOn(messenger, "request").mockImplementation((async (
    type: string,
    data: any,
  ) => {
    if (type === "scheduled/list") {
      return { status: "success", content: tasks };
    }
    if (type === "scheduled/history") {
      return { status: "success", content: history };
    }
    if (type === "scheduled/preview") {
      if (data?.cron === "bad") {
        return {
          status: "error",
          error:
            "cron expression must have 5 fields (minute hour day-of-month month day-of-week): bad",
        };
      }
      return {
        status: "success",
        content: [
          "2026-12-21T01:00:00.000Z",
          "2026-12-22T01:00:00.000Z",
          "2026-12-23T01:00:00.000Z",
        ],
      };
    }
    if (type === "scheduled/upsert") {
      return {
        status: "success",
        content: baseTask({
          id: data.id ?? "task-new",
          name: data.name,
          prompt: data.prompt,
          workspace: data.workspace,
          model: data.model,
          permissionMode: data.permissionMode,
          cron: data.cron,
          intervalMinutes: data.intervalMinutes,
          enabled: data.enabled ?? true,
        }),
      };
    }
    if (type === "scheduled/runNow") {
      return {
        status: "success",
        content: {
          taskId: data.id,
          taskName: "Daily review",
          startedAt: "2026-12-20T01:00:00.000Z",
          finishedAt: "2026-12-20T01:00:02.000Z",
          status: "succeeded",
          trigger: "manual",
        },
      };
    }
    if (type === "scheduled/delete") {
      return { status: "success", content: undefined };
    }
    return original(type as never, data as never);
  }) as never);
  return { messenger, request };
}

describe("ScheduledPage", () => {
  beforeEach(() => {
    localStorage.clear();
    setLanguage("en");
  });

  it("lists tasks with schedule, next run and last run result", async () => {
    const { messenger, request } = setup(
      [baseTask()],
      [
        {
          taskId: "task-1",
          taskName: "Daily review",
          startedAt: "2026-12-19T01:00:00.000Z",
          finishedAt: "2026-12-19T01:00:05.000Z",
          status: "succeeded",
          trigger: "schedule",
        },
      ],
    );
    await renderPage(messenger);

    expect((await screen.findAllByText("Daily review")).length).toBeGreaterThan(
      0,
    );
    expect(screen.getByText("0 9 * * *")).toBeInTheDocument();
    expect(screen.getByText(/Next run/)).toBeInTheDocument();
    expect(screen.getByText(/Succeeded · 5s/)).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith("scheduled/list", undefined);
  });

  it("runs, toggles and deletes a task through the core bridge", async () => {
    const { messenger, request } = setup([baseTask()]);
    const { user } = await renderPage(messenger);
    await screen.findAllByText("Daily review");

    await user.click(screen.getByRole("button", { name: "Run now" }));
    expect(request).toHaveBeenCalledWith("scheduled/runNow", { id: "task-1" });

    await user.click(screen.getByRole("switch", { name: "Pause" }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "scheduled/upsert",
        expect.objectContaining({ id: "task-1", enabled: false }),
      ),
    );

    await user.click(screen.getByRole("button", { name: "Delete" }));
    await user.click(screen.getByRole("button", { name: "Delete task" }));
    expect(request).toHaveBeenCalledWith("scheduled/delete", { id: "task-1" });
  });

  it("creates a weekly task with a live 3-run preview", async () => {
    const { messenger, request } = setup([]);
    const { user } = await renderPage(messenger);
    await screen.findByText("No scheduled tasks yet.");

    await user.click(screen.getByRole("button", { name: "New task" }));
    await user.type(screen.getByLabelText("Name"), "Weekly audit");
    await user.type(screen.getByLabelText("Workspace"), "/home/user/project");
    await user.type(screen.getByLabelText("Prompt"), "Audit dependencies");

    fireEvent.change(screen.getByLabelText("Schedule type"), {
      target: { value: "weekly" },
    });
    await user.click(screen.getByRole("button", { name: "Tuesday" }));
    await user.click(screen.getByRole("button", { name: "Wednesday" }));
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "08:30" },
    });

    await waitFor(() => {
      const preview = screen.getByTestId("scheduled-preview");
      expect(within(preview).getAllByRole("listitem")).toHaveLength(3);
    });
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "scheduled/preview",
        expect.objectContaining({ cron: "30 8 * * 1,2,3", count: 3 }),
      ),
    );

    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "scheduled/upsert",
        expect.objectContaining({
          name: "Weekly audit",
          prompt: "Audit dependencies",
          workspace: "/home/user/project",
          cron: "30 8 * * 1,2,3",
          permissionMode: "auto",
          enabled: true,
        }),
      ),
    );
  });

  it("blocks saving an invalid custom cron and shows the error", async () => {
    const { messenger, request } = setup([]);
    const { user } = await renderPage(messenger);
    await screen.findByText("No scheduled tasks yet.");

    await user.click(screen.getByRole("button", { name: "New task" }));
    await user.type(screen.getByLabelText("Name"), "Broken");
    await user.type(screen.getByLabelText("Workspace"), "/tmp");
    await user.type(screen.getByLabelText("Prompt"), "Do it");
    fireEvent.change(screen.getByLabelText("Schedule type"), {
      target: { value: "custom" },
    });
    fireEvent.change(screen.getByLabelText("Cron expression"), {
      target: { value: "bad" },
    });

    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(
      await screen.findByText(/cron expression must have 5 fields/),
    ).toBeInTheDocument();
    expect(request).not.toHaveBeenCalledWith(
      "scheduled/upsert",
      expect.anything(),
    );
  });

  it("expands a run row to show its captured log", async () => {
    const { messenger } = setup(
      [baseTask()],
      [
        {
          taskId: "task-1",
          taskName: "Daily review",
          startedAt: "2026-12-19T01:00:00.000Z",
          finishedAt: "2026-12-19T01:00:05.000Z",
          status: "failed",
          trigger: "schedule",
          error: "exit code 1",
          outputTail: "line one\nline two details",
        },
      ],
    );
    const { user } = await renderPage(messenger);
    await screen.findAllByText("Daily review");
    const row = screen
      .getAllByRole("button")
      .find((button) => button.getAttribute("aria-expanded") === "false");
    expect(row).toBeDefined();
    await user.click(row!);
    const log = await screen.findByLabelText("Run log");
    expect(log.textContent).toContain("line two details");
  });

  it("renders Chinese copy when the language is zh", async () => {
    setLanguage("zh");
    const { messenger } = setup([baseTask()]);
    await renderPage(messenger);
    expect(await screen.findByText("定时任务")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "新建任务" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "立即运行" }),
    ).toBeInTheDocument();
  });
});
