import {
  clearInjectedSubagentCompletions,
  COMPLETION_SUMMARY_LIMIT,
  formatSubagentCompletion,
  injectSubagentCompletion,
  SUBAGENT_COMPLETION_MARKER,
} from "core/subagent/completionInjection.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const enqueueMessage = vi.hoisted(() =>
  vi.fn(async (_message: string) => true),
);
const startDraining = vi.hoisted(() => vi.fn());
const parentSession = vi.hoisted(() => ({
  sessionId: "parent-1",
  history: [] as Array<{ message: { role: string; content: string } }>,
}));
const loadSessionById = vi.hoisted(() => vi.fn(() => parentSession));
const updateSubagentSession = vi.hoisted(() =>
  vi.fn((options: { sessionId: string; history: unknown[] }) => options),
);
const activeSessionId = vi.hoisted(() => ({ current: "" }));

vi.mock("../stream/messageQueue.js", () => ({
  messageQueue: { enqueueMessage },
}));
vi.mock("../services/TurnRunnerService.js", () => ({
  turnRunnerService: { startDraining },
}));
vi.mock("core/session/index.js", () => ({
  loadSessionById,
  updateSubagentSession,
}));
vi.mock("core/engine/context.js", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("core/engine/context.js")>();
  return {
    ...actual,
    engineServices: () => ({
      ...actual.engineServices(),
      sessionId: () => activeSessionId.current,
    }),
  };
});

const run = (overrides: Record<string, unknown> = {}) =>
  ({
    runId: "run-1-child-1",
    sessionId: "child-1",
    agentType: "explore",
    parentSessionId: "parent-1",
    status: "done",
    ...overrides,
  }) as any;

const result = (overrides: Record<string, unknown> = {}) =>
  ({ success: true, response: "the report", ...overrides }) as any;

beforeEach(() => {
  clearInjectedSubagentCompletions();
  enqueueMessage.mockClear();
  startDraining.mockClear();
  loadSessionById.mockClear();
  updateSubagentSession.mockClear();
  activeSessionId.current = "";
  parentSession.history = [];
});

describe("subagent completion injection", () => {
  it("renders a self-contained completion message", () => {
    const message = formatSubagentCompletion(run(), result());

    expect(message).toBe(
      [
        SUBAGENT_COMPLETION_MARKER,
        'Background subagent "explore" finished.',
        "run_id: run-1-child-1",
        "session_id: child-1",
        "result:",
        "the report",
        "",
        "Use TaskOutput with run_id run-1-child-1 for the full report.",
      ].join("\n"),
    );
  });

  it("names the failure reason when the run failed", () => {
    const message = formatSubagentCompletion(
      run({ status: "failed" }),
      result({ success: false, response: "", error: "boom" }),
    );

    expect(message).toContain('Background subagent "explore" failed.');
    expect(message).toContain("boom");
  });

  it("clips a long summary and points at TaskOutput for the full text", () => {
    const message = formatSubagentCompletion(
      run(),
      result({ response: "x".repeat(COMPLETION_SUMMARY_LIMIT + 500) }),
    );

    expect(message).toContain(
      `[summary truncated to ${COMPLETION_SUMMARY_LIMIT} characters]`,
    );
    expect(message).toContain("Use TaskOutput with run_id run-1-child-1");
    expect(message.length).toBeLessThan(COMPLETION_SUMMARY_LIMIT + 300);
  });

  it("injects a finished background run exactly once", () => {
    expect(injectSubagentCompletion(run(), result())).toBe(true);
    expect(injectSubagentCompletion(run(), result())).toBe(false);

    expect(enqueueMessage).toHaveBeenCalledTimes(1);
    expect(enqueueMessage.mock.calls[0][0]).toContain(
      SUBAGENT_COMPLETION_MARKER,
    );
    expect(startDraining).toHaveBeenCalledTimes(1);
  });

  it("persists the completion in the parent history when another session is active", () => {
    activeSessionId.current = "another-session";

    expect(injectSubagentCompletion(run(), result())).toBe(true);
    expect(enqueueMessage).not.toHaveBeenCalled();
    expect(updateSubagentSession).toHaveBeenCalledWith(
      expect.objectContaining({
        sessionId: "parent-1",
        history: [
          expect.objectContaining({
            message: expect.objectContaining({
              content: expect.stringContaining(SUBAGENT_COMPLETION_MARKER),
            }),
          }),
        ],
      }),
    );
  });

  it("does not inject a stopped or cancelled run", () => {
    expect(
      injectSubagentCompletion(run({ status: "cancelled" }), {
        success: false,
        response: "",
        error: "Subagent cancelled by user.",
      }),
    ).toBe(false);

    expect(enqueueMessage).not.toHaveBeenCalled();
    expect(startDraining).not.toHaveBeenCalled();
  });

  it("skips a completion already present in the parent history", () => {
    parentSession.history = [
      {
        message: {
          role: "user",
          content: `${SUBAGENT_COMPLETION_MARKER}\nrun_id: run-1-child-1`,
        },
      },
    ];

    expect(injectSubagentCompletion(run(), result())).toBe(false);
    expect(enqueueMessage).not.toHaveBeenCalled();
  });

  it("keeps completion order stable across concurrent runs", () => {
    const first = run({ runId: "run-1", sessionId: "child-1" });
    const second = run({ runId: "run-2", sessionId: "child-2" });

    injectSubagentCompletion(first, result({ response: "first" }));
    injectSubagentCompletion(second, result({ response: "second" }));

    expect(enqueueMessage.mock.calls.map((call) => call[0])).toEqual([
      expect.stringContaining("run_id: run-1"),
      expect.stringContaining("run_id: run-2"),
    ]);
    expect(enqueueMessage.mock.calls[0][0]).toContain("first");
    expect(enqueueMessage.mock.calls[1][0]).toContain("second");
  });
});
