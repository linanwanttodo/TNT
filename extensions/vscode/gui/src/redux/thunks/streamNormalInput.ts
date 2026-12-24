import { createAsyncThunk } from "@reduxjs/toolkit";
import { isPermissionMode } from "core/permissions/types";
import { selectSelectedChatModel } from "../slices/configSlice";
import { NATIVE_KERNEL_ID } from "../../components/modelSelection/acpTypes";
import {
  clearDanglingMessages,
  lockKernel,
  setActive,
  setContextPercentage,
  setContextUsage,
  setEngineTurnActive,
  setInactive,
  setInlineErrorMessage,
  setPermissionMode,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { computeContextPercentage } from "../util/contextPercentage";
import { getSettingsMirror } from "../../util/settingsMirror";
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
    // External ACP kernels own their model choice; only the native kernel
    // needs a configured chat model. The host routes by sessionId.
    if (!selectedChatModel && state.session.kernelId === NATIVE_KERNEL_ID) {
      dispatch(setEngineTurnActive(false));
      dispatch(setInactive());
      throw new Error("No chat model selected");
    }

    // A stop pressed while the editor content was still resolving lands
    // here: the turn never starts, and the UI settles instead of sending a
    // request the user already cancelled.
    if (state.session.engineTurnStopping) {
      dispatch(setEngineTurnActive(false));
      dispatch(setInactive());
      dispatch(clearDanglingMessages());
      return;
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
    const contextLength = (selectedChatModel as { contextLength?: number })
      .contextLength;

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
            : state.session.mode === "debug"
              ? "debug"
              : state.session.mode === "chat"
                ? "chat"
                : "agent",
        modelTitle: selectedChatModel?.title ?? "",
        toolPolicies: state.ui.toolSettings,
        toolGroups: state.ui.toolGroupSettings,
        codeMode:
          getSettingsMirror().settings.codeMode === true ||
          state.config.config.experimental?.codeMode === true,
      });
    } catch (error) {
      if (getState().session.id === sessionId) {
        dispatch(setEngineTurnActive(false));
        dispatch(setInactive());
      }
      throw error;
    }

    if (result.status === "error") {
      if (getState().session.id === sessionId) {
        dispatch(setEngineTurnActive(false));
        dispatch(setInactive());
      }
      throw new Error(result.error);
    }

    // Tool-driven switches (EnterPlanMode/ExitPlanMode) live in the host
    // engine; mirror its authoritative mode back into the visible session
    // so the next turn does not send a stale mode.
    if (
      getState().session.id === sessionId &&
      isPermissionMode(result.content.mode)
    ) {
      dispatch(setPermissionMode(result.content.mode));
    }

    // The user may have switched sessions while this turn ran (parallel
    // turns are real in the host). Only pull the finished session back
    // into view if it is still the visible one; otherwise just refresh
    // the rail metadata and leave the visible session alone.
    if (getState().session.id === sessionId) {
      // The runTurn request settling is what lands the stopping state: the
      // host persisted the final history before answering. Read the stopping
      // flag before clearing it - an interrupted turn's persisted history can
      // still carry dangling tool calls to clean up.
      const wasStopping = getState().session.engineTurnStopping;
      dispatch(setEngineTurnActive(false));
      try {
        await dispatch(loadSession({ sessionId, saveCurrentSession: false }));
        if (wasStopping) {
          dispatch(clearDanglingMessages());
        }
        // Meter from the history the host persisted, whose latest usage is
        // the provider's own count for the turn that just ran. The host's
        // request snapshot carries the per-part breakdown from the same core
        // calculation CLI /context reads.
        const contextUsage = result.content.contextUsage;
        dispatch(setContextUsage(contextUsage));
        dispatch(
          setContextPercentage(
            contextUsage && contextUsage.contextWindow > 0
              ? contextUsage.usedPercent / 100
              : computeContextPercentage(
                  getState().session.history,
                  contextLength,
                ),
          ),
        );
      } finally {
        dispatch(setInactive());
      }
    } else {
      void dispatch(refreshSessionMetadata({}));
    }
  },
);
