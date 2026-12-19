import { createSelector } from "@reduxjs/toolkit";
import { ComboBoxItem } from "../../components/mainInput/types";
import { translate } from "../../i18n";
import { mergeSlashCommandItems } from "../../util/systemCommands";
import { RootState } from "../store";

/**
 * Slash dropdown items: system commands from the host (`commands/list`,
 * cached in the commands slice) merged ahead of config prompt commands,
 * de-duplicated by name with the system command winning.
 */
export const selectSlashCommandComboBoxInputs = createSelector(
  [
    (state: RootState) => state.config.config.slashCommands,
    (state: RootState) => state.commands.descriptors,
  ],
  (slashCommands, systemCommands): ComboBoxItem[] =>
    mergeSlashCommandItems(systemCommands, slashCommands, (key) =>
      translate(key),
    ),
);

export const selectSlashCommands = createSelector(
  [(state: RootState) => state.config.config.slashCommands],
  (slashCommands) => {
    return slashCommands || [];
  },
);

export const selectSubmenuContextProviders = createSelector(
  [(state: RootState) => state.config.config.contextProviders],
  (providers) => {
    return providers?.filter((desc) => desc.type === "submenu") || [];
  },
);

export const selectDefaultContextProviders = createSelector(
  [(state: RootState) => state.config.config.experimental?.defaultContext],
  (defaultProviders) => {
    return defaultProviders ?? [];
  },
);

export const selectUseActiveFile = createSelector(
  [(state: RootState) => state.config.config.experimental?.defaultContext],
  (defaultContext) => defaultContext?.includes("activeFile" as any),
);
