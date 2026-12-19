import { createAsyncThunk } from "@reduxjs/toolkit";
import { selectSelectedChatModel } from "../slices/configSlice";
import {
  setActive,
  setEngineTurnActive,
  setInactive,
  setInlineErrorMessage,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { loadSession, refreshSessionMetadata } from "./session";

/**
 * Runs one turn on the shared engine. The engine owns the completion, its tool
 * rounds and any compaction; the webview only streams events and reads back the
 * session the host persists when the turn settles.
 */
export const streamNormalInput = createAsyncThunk<void, void, ThunkApiType>(
  "chat/streamNormalInput",
  async (_, { dispatch, extra, getState }) => {
    const state = getState();
    const selectedChatModel = selectSelectedChatModel(state);
    if (!selectedChatModel) {
      throw new Error("No chat model selected");
    }

    dispatch(setActive());
    dispatch(setInlineErrorMessage(undefined));

    const lastIndex = state.session.history.length - 1;
    const historyForEngine = state.session.history.filter(
      (item, index) =>
        index !== lastIndex ||
        item.message.role !== "assistant" ||
        item.message.content !== "" ||
        (item.toolCallStates?.length ?? 0) > 0,
    );
    const sessionId = state.session.id;

    dispatch(setEngineTurnActive(true));
    let result;
    try {
      result = await extra.ideMessenger.request("agent/runTurn", {
        sessionId,
        history: historyForEngine,
        mode: state.session.permissionMode ?? "default",
        agentMode:
          state.session.mode === "plan"
            ? "plan"
            : state.session.mode === "chat"
              ? "chat"
              : "agent",
        modelTitle: selectedChatModel.title,
        toolPolicies: state.ui.toolSettings,
        toolGroups: state.ui.toolGroupSettings,
      });
    } catch (error) {
      if (getState().session.id === sessionId) {
        dispatch(setEngineTurnActive(false));
      }
      throw error;
    }

    if (result.status === "error") {
      if (getState().session.id === sessionId) {
        dispatch(setEngineTurnActive(false));
      }
      throw new Error(result.error);
    }

    // The user may have switched sessions while this turn ran (parallel
    // turns are real in the host). Only pull the finished session back
    // into view if it is still the visible one; otherwise just refresh
    // the rail metadata and leave the visible session alone.
    if (getState().session.id === sessionId) {
      dispatch(setEngineTurnActive(false));
      try {
        await dispatch(loadSession({ sessionId, saveCurrentSession: false }));
      } finally {
        dispatch(setInactive());
      }
    } else {
      void dispatch(refreshSessionMetadata({}));
    }
  },
);
