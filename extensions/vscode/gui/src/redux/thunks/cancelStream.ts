import { ChatHistoryItem } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { createAsyncThunk } from "@reduxjs/toolkit";
import {
  abortStream,
  clearDanglingMessages,
  setEngineTurnActive,
  setEngineTurnStopping,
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

export interface CancelStreamOptions {
  /**
   * Settle the UI locally right away instead of waiting for the engine.
   * Only for cleanup paths where the turn is already known to be over
   * (load-time reset, an error the wrapper is handling) - never for the
   * user's stop button, which must not pretend the engine has stopped.
   */
  forceSettle?: boolean;
}

/**
 * Stops the current turn.
 *
 * The interrupt always goes to the host when a session exists: the turn may
 * still be pending there (config loading, engine starting) even when the
 * webview's own flags have not caught up, and the host records the intent
 * against the pending turn. Repeat presses re-send it.
 *
 * The UI does not fake completion. While an engine turn is active it enters
 * the stopping state and stays streaming until the engine's terminal event
 * or the runTurn request settling lands it; dangling-message cleanup runs
 * then, against the persisted history, not against a transcript the engine
 * is still writing.
 */
export const cancelStream = createAsyncThunk<
  void,
  CancelStreamOptions | undefined,
  ThunkApiType
>("chat/cancelStream", async (options, { dispatch, extra, getState }) => {
  const state = getState();
  const running = runningTerminalToolCallIds(state.session.history);
  const turnActive = state.session.engineTurnActive;

  if (state.session.id) {
    void extra.ideMessenger
      .request("agent/interruptTurn", { sessionId: state.session.id })
      .catch(() => undefined);
  }

  if (turnActive && !options?.forceSettle) {
    dispatch(setEngineTurnStopping(true));
  } else {
    dispatch(setEngineTurnActive(false));
    dispatch(setInactive());
    dispatch(abortStream());
    // Clear any dangling incomplete tool calls, thinking messages, etc.
    dispatch(clearDanglingMessages());
  }

  await Promise.all(
    running.map((toolCallId) =>
      extra.ideMessenger.request("process/killTerminalProcess", {
        toolCallId,
      }),
    ),
  );
});
