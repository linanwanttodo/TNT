import { createAsyncThunk } from "@reduxjs/toolkit";
import { ApplyState } from "core";
import { EDIT_MODE_STREAM_ID } from "core/edit/constants";
import { updateEditStateApplyState } from "../slices/editState";
import { ThunkApiType } from "../store";
import { findToolCallById, logToolUsage } from "../util";
import { exitEdit } from "./edit";

export const handleApplyStateUpdate = createAsyncThunk<
  void,
  ApplyState,
  ThunkApiType
>(
  "apply/handleStateUpdate",
  async (applyState, { dispatch, getState, extra }) => {
    if (applyState.streamId !== EDIT_MODE_STREAM_ID) {
      return;
    }

    dispatch(updateEditStateApplyState(applyState));

    if (applyState.status !== "closed") {
      return;
    }

    const toolCallState = applyState.toolCallId
      ? findToolCallById(getState().session.history, applyState.toolCallId)
      : undefined;
    if (toolCallState) {
      logToolUsage(toolCallState, true, true, extra.ideMessenger);
    }
    void dispatch(exitEdit({}));
  },
);
