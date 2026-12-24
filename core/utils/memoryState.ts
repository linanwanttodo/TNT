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

/**
 * Background consolidation of a finished session into memory files. On by
 * default: it only writes what the user asked to remember in so many words,
 * and the rule pass costs no model call. `model` is the separate opt-in for
 * the small-model pass, off until a model for the `summarize` role is
 * configured.
 */
export function isMemoryAutoEnabled(): boolean {
  return readSettingsSection<{ auto?: unknown }>("memory")?.auto !== false;
}

export function setMemoryAutoEnabled(auto: boolean): void {
  const current = readSettingsSection<Record<string, unknown>>("memory") ?? {};
  writeSettingsSection("memory", { ...current, auto });
}

export function isMemoryModelEnabled(): boolean {
  return readSettingsSection<{ model?: unknown }>("memory")?.model === true;
}

export function setMemoryModelEnabled(model: boolean): void {
  const current = readSettingsSection<Record<string, unknown>>("memory") ?? {};
  writeSettingsSection("memory", { ...current, model });
}

export const MAX_MODEL_CALLS_SETTING = 50;
export const DEFAULT_MODEL_CALLS_PER_DAY = 4;

export function memoryModelDailyLimit(): number {
  const raw = readSettingsSection<{ modelDailyLimit?: unknown }>(
    "memory",
  )?.modelDailyLimit;
  const parsed =
    typeof raw === "number" ? raw : Number.parseInt(String(raw), 10);
  if (!Number.isFinite(parsed)) return DEFAULT_MODEL_CALLS_PER_DAY;
  return Math.min(Math.max(Math.floor(parsed), 0), MAX_MODEL_CALLS_SETTING);
}
