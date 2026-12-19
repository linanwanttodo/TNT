import { createSlice, PayloadAction } from "@reduxjs/toolkit";
import type { CommandDescriptor } from "core/commands/registry/types";

/**
 * System slash command descriptors fetched from the host (`commands/list`)
 * and cached for the webview's lifetime. The host's set only changes with
 * the extension, so one fetch per session is enough; config prompt
 * commands keep arriving through config updates as before.
 */
export type CommandsState = {
  descriptors: CommandDescriptor[];
  loaded: boolean;
  loading: boolean;
  /**
   * Session with a /compact in flight, if any. While set, the send path
   * refuses to start a turn for that session (the host refuses too):
   * compact and turn both rewrite the stored history.
   */
  compactingSessionId: string | undefined;
};

export const INITIAL_COMMANDS_STATE: CommandsState = {
  descriptors: [],
  loaded: false,
  loading: false,
  compactingSessionId: undefined,
};

export const commandsSlice = createSlice({
  name: "commands",
  initialState: INITIAL_COMMANDS_STATE,
  reducers: {
    setSystemCommandsLoading: (state, action: PayloadAction<boolean>) => {
      state.loading = action.payload;
    },
    setSystemCommands: (state, action: PayloadAction<CommandDescriptor[]>) => {
      state.descriptors = action.payload;
      state.loaded = true;
      state.loading = false;
    },
    setCompactingSessionId: (
      state,
      action: PayloadAction<string | undefined>,
    ) => {
      state.compactingSessionId = action.payload;
    },
  },
});

export const {
  setSystemCommands,
  setSystemCommandsLoading,
  setCompactingSessionId,
} = commandsSlice.actions;

export default commandsSlice.reducer;
