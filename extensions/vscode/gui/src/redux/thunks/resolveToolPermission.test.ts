import { ToolCallState } from "core";
import { FromWebviewProtocol } from "core/protocol";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { RootState } from "../../redux/store";
import { createMockStore, getEmptyRootState } from "../../util/test/mockStore";
import { approveToolCall, denyToolCall } from "./resolveToolPermission";

function stateWithPermissionRequest(requestId = "req-1") {
  const state = getEmptyRootState();
  state.session.id = "session-1";
  state.session.history = [
    {
      message: { role: "assistant", content: "", id: "m1" },
      contextItems: [],
      toolCallStates: [
        {
          toolCallId: "tool-1",
          toolCall: {
            id: "tool-1",
            type: "function",
            function: { name: "run_terminal_command", arguments: "{}" },
          },
          status: "generated",
          policy: "allowedWithPermission",
          permissionRequestId: requestId,
        } as ToolCallState,
      ],
    },
  ];
  return state;
}

describe("engine tool permission resolution", () => {
  beforeEach(() => vi.clearAllMocks());

  it("approves the waiting engine request", async () => {
    const store = createMockStore(stateWithPermissionRequest());
    let received:
      FromWebviewProtocol["agent/permissionResponse"][0] | undefined;
    store.mockIdeMessenger.responseHandlers["agent/permissionResponse"] =
      async (payload) => {
        received = payload;
      };

    await (store.dispatch as any)(
      approveToolCall({ toolCallId: "tool-1", always: true }),
    );

    expect(received).toEqual({
      sessionId: "session-1",
      requestId: "req-1",
      approved: true,
      remember: true,
      decision: "always",
    });
    const toolCall = (store.getState() as RootState).session.history[0]
      .toolCallStates?.[0];
    expect(toolCall?.status).toBe("calling");
    expect(toolCall?.permissionRequestId).toBeUndefined();
  });

  it("denies the waiting engine request and marks the call canceled", async () => {
    const store = createMockStore(stateWithPermissionRequest());
    let received:
      FromWebviewProtocol["agent/permissionResponse"][0] | undefined;
    store.mockIdeMessenger.responseHandlers["agent/permissionResponse"] =
      async (payload) => {
        received = payload;
      };

    await (store.dispatch as any)(denyToolCall({ toolCallId: "tool-1" }));

    expect(received).toEqual({
      sessionId: "session-1",
      requestId: "req-1",
      approved: false,
      decision: "deny",
    });
    const toolCall = (store.getState() as RootState).session.history[0]
      .toolCallStates?.[0];
    expect(toolCall?.status).toBe("canceled");
    expect(toolCall?.output?.[0].content).toContain("denied");
  });

  it("does nothing for a tool call that is not waiting on the engine", async () => {
    const store = createMockStore(getEmptyRootState());
    const handle = vi.fn();
    store.mockIdeMessenger.responseHandlers["agent/permissionResponse"] =
      handle;

    await (store.dispatch as any)(approveToolCall({ toolCallId: "missing" }));

    expect(handle).not.toHaveBeenCalled();
  });
});
