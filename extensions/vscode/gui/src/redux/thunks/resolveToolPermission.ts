import { createAsyncThunk } from "@reduxjs/toolkit";
import { findToolCallById } from "../util";
import { resolveEnginePermission } from "../slices/sessionSlice";
import { ThunkApiType } from "../store";

export const approveToolCall = createAsyncThunk<
  void,
  { toolCallId: string; always?: boolean },
  ThunkApiType
>(
  "chat/approveToolCall",
  async ({ toolCallId, always }, { dispatch, extra, getState }) => {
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
    });
    dispatch(resolveEnginePermission({ toolCallId, approved: true }));
  },
);

export const denyToolCall = createAsyncThunk<
  void,
  { toolCallId: string },
  ThunkApiType
>(
  "chat/denyToolCall",
  async ({ toolCallId }, { dispatch, extra, getState }) => {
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
    });
    dispatch(resolveEnginePermission({ toolCallId, approved: false }));
  },
);
