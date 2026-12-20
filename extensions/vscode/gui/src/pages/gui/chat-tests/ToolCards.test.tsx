import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import type { AgentEvent } from "core/protocol/agentEvents";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { renderWithProviders } from "../../../util/test/render";
import { Chat } from "../Chat";

let seq = 0;

function emit(
  ideMessenger: MockIdeMessenger,
  sessionId: string,
  event: Record<string, unknown>,
  timestamp = Date.now(),
): void {
  act(() => {
    ideMessenger.mockMessageToWebview("agent/event", {
      sessionId,
      turnId: "turn-1",
      seq: ++seq,
      timestamp,
      ...event,
    } as AgentEvent);
  });
}

describe("Todo / AskQuestion / Subagent tool cards", () => {
  test("a question.requested event docks an answerable card and the answer returns to the host", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    const requests: Array<{ type: string; data: any }> = [];
    const originalRequest = ideMessenger.request.bind(ideMessenger);
    ideMessenger.request = (async (type: string, data: any) => {
      requests.push({ type, data });
      return originalRequest(type as never, data as never);
    }) as typeof ideMessenger.request;

    emit(ideMessenger, sessionId, {
      type: "question.requested",
      requestId: "quiz-1",
      question: "用哪个方案？",
      options: ["方案 A", "方案 B"],
      // Host extension for a question set, alongside the legacy fields.
      questions: [
        { question: "用哪个方案？", options: ["方案 A", "方案 B"] },
        {
          question: "包含哪些？",
          options: ["测试", "文档"],
          multiSelect: true,
        },
      ],
    });

    expect(await screen.findByTestId("ask-question-card")).toBeTruthy();
    expect(store.getState().session.pendingQuestion?.requestId).toBe("quiz-1");

    fireEvent.click(screen.getByRole("button", { name: /方案 B/ }));
    fireEvent.click(screen.getByRole("button", { name: /测试/ }));
    fireEvent.click(screen.getByRole("button", { name: /submit/i }));

    await waitFor(() =>
      expect(store.getState().session.pendingQuestion).toBeUndefined(),
    );
    const answer = requests.find(
      (request) => request.type === "agent/questionResponse",
    );
    expect(answer?.data).toEqual({
      sessionId,
      requestId: "quiz-1",
      answer: "Q: 用哪个方案？\nA: 方案 B\n\nQ: 包含哪些？\nA: 测试",
      isCustomAnswer: false,
      answers: [
        { question: "用哪个方案？", answer: "方案 B", isCustomAnswer: false },
        {
          question: "包含哪些？",
          answer: "测试",
          isCustomAnswer: false,
          selected: ["测试"],
        },
      ],
    });
    expect(screen.queryByTestId("ask-question-card")).toBeNull();
  });

  test("skipping sends a cancelled answer and clears the dock", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    const requests: Array<{ type: string; data: any }> = [];
    const originalRequest = ideMessenger.request.bind(ideMessenger);
    ideMessenger.request = (async (type: string, data: any) => {
      requests.push({ type, data });
      return originalRequest(type as never, data as never);
    }) as typeof ideMessenger.request;

    emit(ideMessenger, sessionId, {
      type: "question.requested",
      requestId: "quiz-2",
      question: "继续吗？",
      options: ["继续", "停下"],
    });
    expect(await screen.findByTestId("ask-question-card")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /skip/i }));

    await waitFor(() =>
      expect(store.getState().session.pendingQuestion).toBeUndefined(),
    );
    expect(
      requests.find((request) => request.type === "agent/questionResponse")
        ?.data,
    ).toMatchObject({ requestId: "quiz-2", cancelled: true });
  });

  test("Todo renders as a visible checklist outside the collapsed tool group", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    const payload = JSON.stringify({
      action: "add",
      todos: [
        { id: 1, text: "读代码", done: true },
        { id: 2, text: "写卡片", done: false },
      ],
      nextId: 3,
    });

    emit(ideMessenger, sessionId, {
      type: "tool.started",
      toolCallId: "todo-1",
      toolName: "Todo",
      args: { action: "add", text: "写卡片" },
    });
    emit(ideMessenger, sessionId, {
      type: "tool.finished",
      toolCallId: "todo-1",
      toolName: "Todo",
      status: "done",
      result: `Added todo #2: 写卡片\n\ntnt-todo:${payload}`,
    });
    emit(ideMessenger, sessionId, {
      type: "tool.started",
      toolCallId: "bash-1",
      toolName: "Bash",
      args: { command: "ls" },
    });
    emit(ideMessenger, sessionId, {
      type: "tool.finished",
      toolCallId: "bash-1",
      toolName: "Bash",
      status: "done",
      result: "ok",
    });

    const card = await screen.findByTestId("todo-card");
    expect(card.textContent).toContain("1/2");
    expect(card.textContent).toContain("写卡片");
    expect(card.textContent).not.toContain("tnt-todo");
    // Not buried inside the collapsed group body.
    expect(card.closest(".agent-tool-group")).toBeNull();
  });

  test("Subagent renders a status row with elapsed time from engine stamps", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    const startedAt = Date.now() - 65_000;

    emit(
      ideMessenger,
      sessionId,
      {
        type: "tool.started",
        toolCallId: "sub-1",
        toolName: "Subagent",
        args: {
          subagent_name: "implementer",
          description: "实现 GUI 卡片",
          prompt: "…",
        },
      },
      startedAt,
    );
    emit(
      ideMessenger,
      sessionId,
      {
        type: "tool.finished",
        toolCallId: "sub-1",
        toolName: "Subagent",
        status: "done",
        result: "完成",
      },
      startedAt + 65_000,
    );

    const row = await screen.findByTestId("subagent-row");
    expect(row.textContent).toContain("implementer");
    expect(row.textContent).toContain("实现 GUI 卡片");
    expect(row.textContent).toContain("1m 5s");
  });
});
