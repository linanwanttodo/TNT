import { createAsyncThunk } from "@reduxjs/toolkit";
import type { PermissionDecision } from "core/permissions/types";
import { findToolCallById } from "../util";
import { resolveEnginePermission } from "../slices/sessionSlice";
import { ThunkApiType } from "../store";

export const approveToolCall = createAsyncThunk<
  void,
  { toolCallId: string; always?: boolean; decision?: PermissionDecision },
  ThunkApiType
>(
  "chat/approveToolCall",
  async ({ toolCallId, always, decision }, { dispatch, extra, getState }) => {
    const toolCallState = findToolCallById(
      getState().session.history,
      toolCallId,
    );
    const requestId = toolCallState?.permissionRequestId;
    if (!requestId) {
      return;
    }

    await extra.ideMessenger.request("agent/permissionResponse", {
      sessionId: getState().session.id,
      requestId,
      approved: true,
      remember: always,
      decision: decision ?? (always ? "always" : "once"),
    });
    dispatch(resolveEnginePermission({ toolCallId, approved: true }));
  },
);

export const denyToolCall = createAsyncThunk<
  void,
  { toolCallId: string; stopStream?: boolean },
  ThunkApiType
>(
  "chat/denyToolCall",
  async ({ toolCallId, stopStream }, { dispatch, extra, getState }) => {
    const toolCallState = findToolCallById(
      getState().session.history,
      toolCallId,
    );
    const requestId = toolCallState?.permissionRequestId;
    if (!requestId) {
      return;
    }

    await extra.ideMessenger.request("agent/permissionResponse", {
      sessionId: getState().session.id,
      requestId,
      approved: false,
      decision: stopStream ? "denyStop" : "deny",
    });
    dispatch(resolveEnginePermission({ toolCallId, approved: false }));
  },
);
