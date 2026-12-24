import fs from "node:fs";
import path from "node:path";

import { t } from "core/i18n/index.js";
import { migrateUnifiedSettings } from "core/settings/migration.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";
import { globalDir } from "core/util/globalDir.js";

/**
 * S4: the scattered *-state.json files are retired. Their toggles live in
 * the user layer of unified settings (<globalDir>/settings.json) under
 * memory/commands/skills/subagents; S2 migration fills them from the old
 * files before first read here.
 */

let migrationAttempted = false;

function ensureMigrated(): void {
  if (migrationAttempted) return;
  migrationAttempted = true;
  if (process.env.TNT_DISABLE_SETTINGS_MIGRATION === "1") return;
  try {
    migrateUnifiedSettings({ globalDir: globalDir(), cwd: process.cwd() });
  } catch {
    // A failed migration must not break toggles; defaults apply.
  }
}

function settingsFile(): string {
  return path.join(globalDir(), "settings.json");
}

/**
 * Read the user settings file. Missing file -> {}. A malformed file
 * (invalid JSON or a non-object root) returns null: readers fall back to
 * defaults, but writers must refuse rather than overwrite the user's
 * (repairable) file with a single toggle (audit #20).
 */
function readUserSettings(): Record<string, unknown> | null {
  ensureMigrated();
  let raw: string;
  try {
    raw = fs.readFileSync(settingsFile(), "utf-8");
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return {};
    return null;
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

export function readSettingsSection<T>(key: string): T | undefined {
  return readUserSettings()?.[key] as T | undefined;
}

export function writeSettingsSection(key: string, value: unknown): void {
  const settings = readUserSettings();
  if (settings === null) {
    // Malformed settings.json: preserve it for manual repair instead of
    // clobbering every other setting with this one toggle.
    console.error(t("settings.malformedFileRefuse", { path: settingsFile() }));
    return;
  }
  settings[key] = value;
  const file = settingsFile();
  try {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(file, `${JSON.stringify(settings, null, 2)}\n`);
  } catch {
    // Toggles are best-effort; a read-only home keeps defaults.
  }
}
