import type { TranslationKey } from "core/i18n/index.js";

/**
 * The keyboard shortcuts this interface actually answers to, in one place.
 *
 * `/help` printed a hand-written list while the key handlers lived in three other
 * files, so the two drifted: question mark? Reasoning fold? Background? The list
 * here is the one `/help` renders and the one the documentation table is checked
 * against, which is what keeps a shortcut from existing nowhere but the key
 * handler.
 *
 * The *dispatch* stays where each key is answered - this file does not bind
 * anything. It is the contract between the handlers and what a reader is told.
 */
export interface KeyBinding {
  /** As a reader types it; `/` separates alternates of one action. */
  keys: string;
  descriptionKey: TranslationKey;
  /**
   * Set when the binding only answers with a feature on. A conditional row
   * stays out of the documentation table (which describes the default
   * composer) and out of `/help` until that feature is enabled.
   */
  when?: "vim";
}

export const KEY_BINDINGS: readonly KeyBinding[] = [
  { keys: "Enter", descriptionKey: "help.navigationSubmit" },
  { keys: "Shift+Enter", descriptionKey: "help.navigationNewLine" },
  { keys: "Tab", descriptionKey: "help.navigationComplete" },
  { keys: "Up/Down", descriptionKey: "help.navigationMove" },
  { keys: "Shift+Tab", descriptionKey: "help.controlsModes" },
  { keys: "Esc", descriptionKey: "help.controlsCancel" },
  { keys: "Ctrl+F", descriptionKey: "help.controlsHistory" },
  { keys: "Ctrl+P", descriptionKey: "help.controlsPalette" },
  { keys: "Ctrl+O", descriptionKey: "help.controlsReasoning" },
  { keys: "Ctrl+B", descriptionKey: "help.controlsBackground" },
  { keys: "Ctrl+X/Ctrl+R", descriptionKey: "help.controlsQueueRemove" },
  { keys: "Ctrl+V", descriptionKey: "help.controlsPaste" },
  { keys: "Ctrl+Q", descriptionKey: "help.controlsVoice" },
  { keys: "PageUp/PageDown", descriptionKey: "help.controlsScrollPage" },
  { keys: "Ctrl+T", descriptionKey: "help.controlsMouse" },
  { keys: "Shift+Up/Shift+Down", descriptionKey: "help.controlsSelectRows" },
  {
    keys: "Shift+Left/Shift+Right",
    descriptionKey: "help.controlsSelectCells",
  },
  { keys: "Shift+Home/Shift+End", descriptionKey: "help.controlsSelectLine" },
  { keys: "Ctrl+Shift+A", descriptionKey: "help.controlsSelectAll" },
  { keys: "Ctrl+Shift+C", descriptionKey: "help.controlsCopy" },
  { keys: "Home/End", descriptionKey: "help.controlsTranscriptHome" },
  { keys: "Ctrl+End", descriptionKey: "help.controlsTranscriptTail" },
  { keys: "Ctrl+L", descriptionKey: "help.controlsClearScreen" },
  { keys: "Ctrl+C", descriptionKey: "help.controlsClearInput" },
  { keys: "Ctrl+D", descriptionKey: "help.controlsExit" },
  { keys: "Esc", descriptionKey: "help.vimNormal", when: "vim" },
  { keys: "i a I A o O", descriptionKey: "help.vimInsert", when: "vim" },
  {
    keys: "h j k l w b e 0 ^ $ gg G",
    descriptionKey: "help.vimMotions",
    when: "vim",
  },
  {
    keys: "d c y x p r ~ J > < u .",
    descriptionKey: "help.vimEdits",
    when: "vim",
  },
];

/** The rows a documentation table should carry, without the prose around them. */
export function documentedKeys(): string[] {
  return KEY_BINDINGS.filter((binding) => !binding.when).flatMap((binding) =>
    binding.keys.split("/"),
  );
}

/** The bindings in effect right now, for `/help`. */
export function activeKeyBindings(
  isEnabled: (feature: NonNullable<KeyBinding["when"]>) => boolean,
): readonly KeyBinding[] {
  return KEY_BINDINGS.filter(
    (binding) => !binding.when || isEnabled(binding.when),
  );
}
