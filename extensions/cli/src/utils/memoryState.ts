import {
  readSettingsSection,
  writeSettingsSection,
} from "../config/settingsState.js";

/**
 * The operator's "use workspace memory" choice, stored as memory.enabled in
 * unified settings (S4; memory-state.json retired). The memory file stays
 * on disk when the switch is off.
 */
export function isMemoryEnabled(): boolean {
  return (
    readSettingsSection<{ enabled?: unknown }>("memory")?.enabled !== false
  );
}

export function setMemoryEnabled(enabled: boolean): void {
  writeSettingsSection("memory", { enabled });
}
