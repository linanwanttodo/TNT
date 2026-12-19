/**
 * Pure composer interaction state decisions, kept separate from the
 * toolbar component so the dual-state button and ghost-text rules are
 * unit-testable without a DOM editor.
 */

export type ComposerButtonMode = "send" | "voice" | "stop-recording";

/**
 * The round bottom-right button has two faces: with draft content it is
 * the send arrow; empty it is the white voice button. While recording
 * it becomes the stop button regardless of content.
 */
export function composerButtonMode(options: {
  editorEmpty: boolean;
  recording: boolean;
  isMainInput: boolean;
}): ComposerButtonMode {
  if (options.recording) {
    return "stop-recording";
  }
  if (options.isMainInput && options.editorEmpty) {
    return "voice";
  }
  return "send";
}

export interface GhostSuggestionState {
  suggestion: string | undefined;
  /** History length the suggestion was generated for. */
  forHistoryLength: number;
}

export function shouldShowGhost(options: {
  suggestion: string | undefined;
  editorEmpty: boolean;
  isStreaming: boolean;
  enabled: boolean;
}): boolean {
  return Boolean(
    options.enabled &&
    options.suggestion &&
    options.editorEmpty &&
    !options.isStreaming,
  );
}

/** Tab accepts, Escape dismisses; anything else is ordinary typing. */
export function ghostKeyAction(
  key: string,
  showing: boolean,
): "accept" | "dismiss" | "none" {
  if (!showing) {
    return "none";
  }
  if (key === "Tab") {
    return "accept";
  }
  if (key === "Escape") {
    return "dismiss";
  }
  return "none";
}
