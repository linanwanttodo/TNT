import { act } from "@testing-library/react";
import type { AgentEvent } from "core/protocol/agentEvents";
import { BuiltInToolNames } from "core/tools/builtIn";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { setEngineTurnActive } from "../../../redux/slices/sessionSlice";
import { renderWithProviders } from "../../../util/test/render";
import { getElementByText } from "../../../util/test/utils";
import { Chat } from "../Chat";

let seq = 0;

type EventPayload<E extends AgentEvent["type"]> = E extends AgentEvent["type"]
  ? Omit<
      Extract<AgentEvent, { type: E }>,
      "sessionId" | "turnId" | "seq" | "timestamp"
    >
  : never;

function emit<E extends AgentEvent["type"]>(
  ideMessenger: MockIdeMessenger,
  sessionId: string,
  event: EventPayload<E>,
): void {
  act(() => {
    ideMessenger.mockMessageToWebview("agent/event", {
      sessionId,
      turnId: "turn-1",
      seq: ++seq,
      timestamp: Date.now(),
      ...event,
    } as AgentEvent);
  });
}

describe("engine turn events", () => {
  test("content deltas form one assistant message in the transcript", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;

    emit(ideMessenger, sessionId, {
      type: "content.delta",
      delta: "Hello from ",
    });
    emit(ideMessenger, sessionId, {
      type: "content.delta",
      delta: "the engine.",
    });

    const assistantItems = store
      .getState()
      .session.history.filter((item) => item.message.role === "assistant");
    expect(assistantItems).toHaveLength(1);
    expect(assistantItems[0].message.content).toBe("Hello from the engine.");
    await getElementByText("Hello from the engine.");
  });

  test("tool events update the same assistant message and finish independently", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;

    emit(ideMessenger, sessionId, {
      type: "tool.started",
      toolCallId: "tool-call-1",
      toolName: BuiltInToolNames.ReadFile,
      args: { filepath: "test.js" },
    });
    emit(ideMessenger, sessionId, {
      type: "tool.started",
      toolCallId: "tool-call-2",
      toolName: BuiltInToolNames.CreateNewFile,
      args: { filepath: "output.js" },
    });
    emit(ideMessenger, sessionId, {
      type: "tool.finished",
      toolCallId: "tool-call-1",
      toolName: BuiltInToolNames.ReadFile,
      status: "done",
      result: "file contents",
    });

    const assistantItems = store
      .getState()
      .session.history.filter((item) => item.message.role === "assistant");
    expect(assistantItems).toHaveLength(1);
    const states = assistantItems[0].toolCallStates ?? [];
    expect(states.map((state) => state.toolCallId)).toEqual([
      "tool-call-1",
      "tool-call-2",
    ]);
    expect(states[0].status).toBe("done");
    expect(states[0].output?.[0]?.content).toBe("file contents");
    expect(states[1].status).toBe("generating");
  });

  test("a permission request leaves the call waiting for the user", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;

    emit(ideMessenger, sessionId, {
      type: "permission.requested",
      requestId: "req-1",
      toolCallId: "tool-call-1",
      toolName: BuiltInToolNames.RunTerminalCommand,
      toolArgs: { command: "rm -rf build" },
    });

    const state = store
      .getState()
      .session.history.find((item) => item.toolCallStates?.length)
      ?.toolCallStates?.[0];
    expect(state?.status).toBe("generated");
    expect(state?.policy).toBe("allowedWithPermission");
    expect(state?.permissionRequestId).toBe("req-1");
  });

  test("turn completion clears the active turn flags", async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    act(() => {
      store.dispatch(setEngineTurnActive(true));
    });

    emit(ideMessenger, sessionId, { type: "turn.completed" });

    expect(store.getState().session.engineTurnActive).toBe(false);
    expect(store.getState().session.isStreaming).toBe(false);
  });
});
