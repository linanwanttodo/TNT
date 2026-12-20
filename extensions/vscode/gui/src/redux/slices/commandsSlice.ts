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
};

export const INITIAL_COMMANDS_STATE: CommandsState = {
  descriptors: [],
  loaded: false,
  loading: false,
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
  },
});

export const { setSystemCommands, setSystemCommandsLoading } =
  commandsSlice.actions;

export default commandsSlice.reducer;
