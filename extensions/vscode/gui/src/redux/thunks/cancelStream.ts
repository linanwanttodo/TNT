import { ChatHistoryItem } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { createAsyncThunk } from "@reduxjs/toolkit";
import {
  abortStream,
  clearDanglingMessages,
  setInactive,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";

/**
 * A terminal command keeps running in the extension host after the model
 * stream stops. Stopping the turn has to reach those processes too, or the
 * user's cancel leaves work behind.
 */
export function runningTerminalToolCallIds(
  history: ChatHistoryItem[],
): string[] {
  return history
    .flatMap((item) => item.toolCallStates ?? [])
    .filter(
      (state) =>
        state.toolCall.function.name === BuiltInToolNames.RunTerminalCommand &&
        state.status === "calling",
    )
    .map((state) => state.toolCallId);
}

export const cancelStream = createAsyncThunk<void, undefined, ThunkApiType>(
  "chat/cancelStream",
  async (_messages, { dispatch, extra, getState }) => {
    const state = getState();
    const running = runningTerminalToolCallIds(state.session.history);

    // A shared-engine turn keeps running in the extension host until its own
    // controller is interrupted; the webview's abort signal cannot reach it.
    if (state.session.engineTurnActive) {
      void extra.ideMessenger
        .request("agent/interruptTurn", { sessionId: state.session.id })
        .catch(() => undefined);
    }

    dispatch(setInactive());
    dispatch(abortStream());

    // Clear any dangling incomplete tool calls, thinking messages, etc.
    dispatch(clearDanglingMessages());

    await Promise.all(
      running.map((toolCallId) =>
        extra.ideMessenger.request("process/killTerminalProcess", {
          toolCallId,
        }),
      ),
    );
  },
);
