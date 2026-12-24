import { readSettingsString } from "core/settings/settingsFiles.js";

/**
 * Whether narration turns `$...$` math into Unicode.
 *
 * Native and on by default: math in the transcript renders wherever it
 * appears, with no command to run first. The saved setting exists only for a
 * reader who wants the raw LaTeX source, set as `"latexMath": "off"` in a
 * settings file.
 *
 * A tiny external store, like `editorMode.ts`: the transcript reads it without
 * threading a prop through the component tree.
 */
const SETTINGS_KEY = "latexMath";

let enabled: boolean | null = null;

/** Parses a persisted setting, or undefined when the value is unknown. */
export function parseLatexMode(value: string): boolean | undefined {
  const normalized = value.trim().toLowerCase();
  if (
    normalized === "on" ||
    normalized === "true" ||
    normalized === "enabled"
  ) {
    return true;
  }
  if (
    normalized === "off" ||
    normalized === "false" ||
    normalized === "disabled"
  ) {
    return false;
  }
  return undefined;
}

/**
 * The mode in effect. Reads the saved setting on first use, so a choice made in
 * one session survives the next one without every entry point remembering it.
 */
export function isLatexMathEnabled(): boolean {
  if (enabled === null) {
    const persisted = readSettingsString(SETTINGS_KEY);
    enabled =
      (persisted === undefined ? undefined : parseLatexMode(persisted)) ?? true;
  }
  return enabled;
}

export function setLatexMathEnabled(next: boolean): void {
  enabled = next;
}

/** Test seam: forget the live value so the next read goes back to settings. */
export function resetLatexMathForTests(): void {
  enabled = null;
}
