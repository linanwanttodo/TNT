import path from "node:path";

import {
  readSettingsSection,
  writeSettingsSection,
} from "../config/settingsState.js";

/**
 * Which markdown skills the operator turned off, stored as skills.disabled
 * in unified settings (S4; skills-state.json retired).
 */
const MAX_ENTRIES = 1000;

function readDisabled(): string[] {
  const disabled = readSettingsSection<{ disabled?: unknown }>(
    "skills",
  )?.disabled;
  return Array.isArray(disabled)
    ? disabled.filter((entry): entry is string => typeof entry === "string")
    : [];
}

export function isSkillEnabled(absoluteSkillFile: string): boolean {
  return !readDisabled().includes(path.resolve(absoluteSkillFile));
}

export function setSkillEnabled(
  absoluteSkillFile: string,
  enabled: boolean,
): void {
  const key = path.resolve(absoluteSkillFile);
  const next = new Set(readDisabled());
  if (enabled) {
    next.delete(key);
  } else {
    next.add(key);
  }
  writeSettingsSection("skills", { disabled: [...next].slice(-MAX_ENTRIES) });
}
