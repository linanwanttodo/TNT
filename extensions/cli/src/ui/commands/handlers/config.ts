import {
  executeConfigCommand,
  type ConfigCommandPorts,
} from "core/settings/configCommand.js";

import {
  loadSettingsWithSources,
  writeSettingValue,
} from "../../../config/settings.js";
import { getLocale } from "../../../i18n/index.js";
import type { SlashCommandResult } from "../types.js";

export function configCommandPorts(): ConfigCommandPorts {
  return {
    load: () => loadSettingsWithSources(),
    write: (key, value, layer) => writeSettingValue(key, value, layer),
  };
}

/**
 * `/config` with no args opens the TUI panel; list/get/set run inline.
 * Both go through core's executeConfigCommand.
 */
export function handleConfig(
  args: string[],
  ports: ConfigCommandPorts = configCommandPorts(),
): SlashCommandResult {
  const result = executeConfigCommand(args, ports, getLocale() === "zh-CN");
  if (result.openPanel) return { openConfigSelector: true };
  return { output: result.output, localOnly: true };
}
