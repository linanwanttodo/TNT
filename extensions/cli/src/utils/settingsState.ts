import fs from "node:fs";
import path from "node:path";

import { migrateUnifiedSettings } from "core/settings/migration.js";
import { writeFileAtomically } from "core/util/atomicWrite.js";

import { globalDir } from "../config/globalDir.js";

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

function readUserSettings(): Record<string, unknown> {
  ensureMigrated();
  try {
    const parsed: unknown = JSON.parse(
      fs.readFileSync(settingsFile(), "utf-8"),
    );
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : {};
  } catch {
    return {};
  }
}

export function readSettingsSection<T>(key: string): T | undefined {
  return readUserSettings()[key] as T | undefined;
}

export function writeSettingsSection(key: string, value: unknown): void {
  const settings = readUserSettings();
  settings[key] = value;
  const file = settingsFile();
  try {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(file, `${JSON.stringify(settings, null, 2)}\n`);
  } catch {
    // Toggles are best-effort; a read-only home keeps defaults.
  }
}
