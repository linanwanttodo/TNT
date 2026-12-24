import { readSettingsString } from "core/settings/settingsFiles.js";

/**
 * Whether narration turns `$...$` math into Unicode.
 *
 * On by default: the transcript is where a model writes math, and the
 * conversion only touches spans that carry a LaTeX construct, so prices and
 * shell variables keep their dollars. It stays switchable because a reader who
 * wants the source form should not have to argue with a renderer; `/latex off`
 * saves the choice for later sessions.
 *
 * A tiny external store, like `editorMode.ts`: the `/latex` handler is a
 * sibling of the transcript, not its parent, so they share no prop tree.
 */
const SETTINGS_KEY = "latexMath";

let enabled: boolean | null = null;

/** Parses a `/latex` argument or the persisted setting, or undefined if unknown. */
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
