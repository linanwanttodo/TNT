import { readSettingsString } from "core/settings/settingsFiles.js";

/**
 * Whether the composer answers vim keys, as a per-session choice with a
 * persisted default.
 *
 * Off by default and off unless the reader asks: PRODUCT.md makes input
 * handling a compatibility surface (IME, slash commands, paste), and a normal
 * mode that swallows typing is exactly the surprise that rule exists to keep
 * out of the default experience.
 *
 * A tiny external store, like `reasoningOverride.ts`: the `/vim` handler is a
 * sibling of the composer, not its parent, so they do not share a prop tree.
 */
export type EditorMode = "default" | "vim";

const SETTINGS_KEY = "editorMode";

let mode: EditorMode | null = null;
const listeners = new Set<() => void>();

/** Parses a `/vim` argument or a persisted setting, or undefined if unknown. */
export function parseEditorMode(value: string): EditorMode | undefined {
  const normalized = value.trim().toLowerCase();
  if (normalized === "vim") return "vim";
  if (normalized === "default" || normalized === "off") return "default";
  return undefined;
}

function emit(): void {
  for (const listener of listeners) {
    listener();
  }
}

export function subscribeEditorMode(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * The mode in effect. Reads the saved setting on first use so `/vim` survives a
 * restart without every entry point remembering to restore it.
 */
export function getEditorMode(): EditorMode {
  if (mode === null) {
    const persisted = readSettingsString(SETTINGS_KEY);
    mode = (persisted ? parseEditorMode(persisted) : undefined) ?? "default";
  }
  return mode;
}

export function isVimEnabled(): boolean {
  return getEditorMode() === "vim";
}

export function setEditorMode(next: EditorMode): void {
  mode = next;
  emit();
}

/** Test seam: forget the live value so the next read goes back to settings. */
export function resetEditorModeForTests(): void {
  mode = null;
  emit();
}
