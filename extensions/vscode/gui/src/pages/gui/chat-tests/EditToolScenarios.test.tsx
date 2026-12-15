import { act } from "@testing-library/react";
import type { AgentEvent } from "core/protocol/agentEvents";
import { BuiltInToolNames } from "core/tools/builtIn";
import { renderWithProviders } from "../../../util/test/render";
import { getElementByText } from "../../../util/test/utils";
import { Chat } from "../Chat";

const EDIT_FILEPATH = "test.txt";
const EDIT_CHANGES = "New content";
const EDIT_TOOL_CALL_ID = "known-id";

type EventPayload<E extends AgentEvent["type"]> = E extends AgentEvent["type"]
  ? Omit<
      Extract<AgentEvent, { type: E }>,
      "sessionId" | "turnId" | "seq" | "timestamp"
    >
  : never;

test(
  "a completed engine edit tool call renders without a webview apply request",
  { timeout: 15000 },
  async () => {
    const { ideMessenger, store } = await renderWithProviders(<Chat />);
    const sessionId = store.getState().session.id;
    const requestSpy = vi.spyOn(ideMessenger, "request");

    const emit = <E extends AgentEvent["type"]>(
      event: EventPayload<E>,
      seq: number,
    ) => {
      act(() => {
        ideMessenger.mockMessageToWebview("agent/event", {
          sessionId,
          turnId: "turn-1",
          seq,
          timestamp: Date.now(),
          ...event,
        } as AgentEvent);
      });
    };

    emit(
      {
        type: "tool.started",
        toolCallId: EDIT_TOOL_CALL_ID,
        toolName: BuiltInToolNames.EditExistingFile,
        args: { filepath: EDIT_FILEPATH, changes: EDIT_CHANGES },
      },
      1,
    );
    emit(
      {
        type: "tool.finished",
        toolCallId: EDIT_TOOL_CALL_ID,
        toolName: BuiltInToolNames.EditExistingFile,
        status: "done",
        result: "Edit applied",
      },
      2,
    );

    const toolCallState = store
      .getState()
      .session.history.find((item) => item.toolCallStates?.length)
      ?.toolCallStates?.[0];
    expect(toolCallState?.toolCallId).toBe(EDIT_TOOL_CALL_ID);
    expect(toolCallState?.status).toBe("done");
    expect(toolCallState?.parsedArgs).toEqual({
      filepath: EDIT_FILEPATH,
      changes: EDIT_CHANGES,
    });

    await getElementByText(EDIT_FILEPATH);

    const requestedApply = requestSpy.mock.calls.some(
      ([messageType]) => messageType === "applyToFile",
    );
    expect(requestedApply).toBe(false);
  },
);
