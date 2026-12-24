import path from "node:path";

import {
  readSettingsSection,
  writeSettingsSection,
} from "core/config/settingsState.js";

/**
 * Which markdown prompt commands the operator turned off, stored as
 * commands.disabled in unified settings (S4; commands-state.json retired).
 */
const MAX_ENTRIES = 1000;

function readDisabled(): string[] {
  const disabled = readSettingsSection<{ disabled?: unknown }>(
    "commands",
  )?.disabled;
  return Array.isArray(disabled)
    ? disabled.filter((entry): entry is string => typeof entry === "string")
    : [];
}

export function isCommandEnabled(absoluteCommandFile: string): boolean {
  return !readDisabled().includes(path.resolve(absoluteCommandFile));
}

export function setCommandEnabled(
  absoluteCommandFile: string,
  enabled: boolean,
): void {
  const key = path.resolve(absoluteCommandFile);
  const next = new Set(readDisabled());
  if (enabled) {
    next.delete(key);
  } else {
    next.add(key);
  }
  writeSettingsSection("commands", {
    disabled: [...next].slice(-MAX_ENTRIES),
  });
}
