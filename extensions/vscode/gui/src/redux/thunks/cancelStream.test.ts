import { ChatHistoryItem } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { describe, expect, it, vi } from "vitest";
import { getEmptyRootState, createMockStore } from "../../util/test/mockStore";
import type { RootState } from "../store";
import { cancelStream, runningTerminalToolCallIds } from "./cancelStream";

function itemWith(
  toolCallId: string,
  name: string,
  status: string,
): ChatHistoryItem {
  return {
    message: { role: "assistant", content: "" },
    toolCallStates: [
      {
        toolCallId,
        toolCall: { id: toolCallId, type: "function", function: { name } },
        status,
      },
    ],
  } as unknown as ChatHistoryItem;
}

describe("runningTerminalToolCallIds", () => {
  it("returns terminal commands that are still running", () => {
    const history = [
      itemWith("t1", BuiltInToolNames.RunTerminalCommand, "calling"),
      itemWith("t2", BuiltInToolNames.RunTerminalCommand, "done"),
      itemWith("t3", BuiltInToolNames.ReadFile, "calling"),
    ];

    expect(runningTerminalToolCallIds(history)).toEqual(["t1"]);
  });

  it("ignores history without tool calls", () => {
    expect(
      runningTerminalToolCallIds([
        { message: { role: "user", content: "hi" } } as ChatHistoryItem,
      ]),
    ).toEqual([]);
  });
});

describe("cancelStream", () => {
  function storeWithTurn(active: boolean) {
    const state = getEmptyRootState();
    state.session.id = "session-1";
    state.session.isStreaming = true;
    state.session.engineTurnActive = active;
    state.session.history = [
      {
        message: { role: "user", content: "go", id: "u1" },
        contextItems: [],
      },
      {
        message: { role: "assistant", content: "", id: "a1" },
        contextItems: [],
      },
    ] as RootState["session"]["history"];
    return createMockStore(state);
  }

  it("always interrupts the host and waits in stopping state while active", async () => {
    const store = storeWithTurn(true);
    const requestSpy = vi.spyOn(store.mockIdeMessenger, "request");

    await (store.dispatch as any)(cancelStream());

    expect(requestSpy).toHaveBeenCalledWith("agent/interruptTurn", {
      sessionId: "session-1",
    });
    const session = (store.getState() as RootState).session;
    // Not a fake stop: still streaming/active until the engine settles.
    expect(session.engineTurnStopping).toBe(true);
    expect(session.engineTurnActive).toBe(true);
    expect(session.isStreaming).toBe(true);
    expect(session.history).toHaveLength(2);
  });

  it("re-sends the interrupt on a second stop", async () => {
    const store = storeWithTurn(true);
    const requestSpy = vi.spyOn(store.mockIdeMessenger, "request");

    await (store.dispatch as any)(cancelStream());
    await (store.dispatch as any)(cancelStream());

    const interrupts = requestSpy.mock.calls.filter(
      ([type]) => type === "agent/interruptTurn",
    );
    expect(interrupts).toHaveLength(2);
    expect((store.getState() as RootState).session.engineTurnStopping).toBe(
      true,
    );
  });

  it("interrupts even when the webview flag has not caught up, then settles locally", async () => {
    const store = storeWithTurn(false);
    const requestSpy = vi.spyOn(store.mockIdeMessenger, "request");

    await (store.dispatch as any)(cancelStream());

    expect(requestSpy).toHaveBeenCalledWith("agent/interruptTurn", {
      sessionId: "session-1",
    });
    const session = (store.getState() as RootState).session;
    expect(session.isStreaming).toBe(false);
    expect(session.engineTurnStopping).toBe(false);
  });

  it("forceSettle settles locally for cleanup paths", async () => {
    const store = storeWithTurn(true);

    await (store.dispatch as any)(cancelStream({ forceSettle: true }));

    const session = (store.getState() as RootState).session;
    expect(session.engineTurnActive).toBe(false);
    expect(session.engineTurnStopping).toBe(false);
    expect(session.isStreaming).toBe(false);
  });
});
