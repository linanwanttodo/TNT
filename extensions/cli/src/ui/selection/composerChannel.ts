import type { MouseEvent } from "../utils/mouse.js";

/**
 * The composer owns its text buffer and its own selection. The global mouse
 * hook talks to it through this small channel so the viewport does not need the
 * buffer's internals.
 */
export interface ComposerSelectionChannel {
  hitTest: (row: number, col: number) => boolean;
  /** A left press, drag or release inside the composer. */
  handleMouse: (event: MouseEvent) => boolean;
  hasSelection: () => boolean;
  hasText: () => boolean;
  copySelection: () => void;
  selectAll: () => void;
  pasteClipboard: () => void;
  clearSelection: () => void;
}

let active: ComposerSelectionChannel | null = null;

export function setComposerSelectionChannel(
  channel: ComposerSelectionChannel,
): () => void {
  active = channel;
  return () => {
    if (active === channel) active = null;
  };
}

export function getComposerSelectionChannel(): ComposerSelectionChannel | null {
  return active;
}
