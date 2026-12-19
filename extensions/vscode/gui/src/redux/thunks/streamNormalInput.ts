import { createAsyncThunk } from "@reduxjs/toolkit";
import { selectSelectedChatModel } from "../slices/configSlice";
import { NATIVE_KERNEL_ID } from "../../components/modelSelection/acpTypes";
import {
  lockKernel,
  setActive,
  setEngineTurnActive,
  setInactive,
  setInlineErrorMessage,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { loadSession } from "./session";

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
    // External ACP kernels own their model choice; only the native kernel
    // needs a configured chat model. The host routes by sessionId.
    if (!selectedChatModel && state.session.kernelId === NATIVE_KERNEL_ID) {
      throw new Error("No chat model selected");
    }

    // First send pins the kernel for this session.
    dispatch(lockKernel());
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
        modelTitle: selectedChatModel?.title ?? "",
        toolPolicies: state.ui.toolSettings,
        toolGroups: state.ui.toolGroupSettings,
      });
    } catch (error) {
      dispatch(setEngineTurnActive(false));
      throw error;
    }

    if (result.status === "error") {
      dispatch(setEngineTurnActive(false));
      throw new Error(result.error);
    }

    dispatch(setEngineTurnActive(false));
    try {
      await dispatch(loadSession({ sessionId, saveCurrentSession: false }));
    } finally {
      dispatch(setInactive());
    }
  },
);
