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
  // The section carries recall settings too; replacing it wholesale would drop
  // them, so the flip rewrites only its own key.
  const current = readSettingsSection<Record<string, unknown>>("memory") ?? {};
  writeSettingsSection("memory", { ...current, enabled });
}

/** Recall is the second switch: the index alone is the cheaper session. */
export function isMemoryRecallEnabled(): boolean {
  return readSettingsSection<{ recall?: unknown }>("memory")?.recall !== false;
}

/**
 * How many memories a session may inject. The value is clamped rather than
 * trusted: the prompt budget is what bounds a session's cost, and a typo in a
 * settings file must not turn it into fifty bodies.
 */
export const MAX_RECALL_SETTING = 10;

export function setMemoryRecallEnabled(enabled: boolean): void {
  const current = readSettingsSection<Record<string, unknown>>("memory") ?? {};
  writeSettingsSection("memory", { ...current, recall: enabled });
}

export function setMemoryMaxRecall(maxRecall: number): void {
  const current = readSettingsSection<Record<string, unknown>>("memory") ?? {};
  writeSettingsSection("memory", { ...current, maxRecall });
}

export function memoryMaxRecall(): number {
  const raw = readSettingsSection<{ maxRecall?: unknown }>("memory")?.maxRecall;
  const parsed =
    typeof raw === "number" ? raw : Number.parseInt(String(raw), 10);
  if (!Number.isFinite(parsed)) return 5;
  return Math.min(Math.max(Math.floor(parsed), 0), MAX_RECALL_SETTING);
}
