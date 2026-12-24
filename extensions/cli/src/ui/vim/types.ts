/**
 * The vocabulary of the composer's vim layer: two modes, the pending key
 * sequence, and the buffer calls a completed sequence maps to.
 *
 * Nothing here imports React, ink or the text buffer. The buffer already
 * carries the actions (`vim-buffer-actions.ts`); this module names them one
 * level up so the key state machine can be exercised without a terminal.
 */

export type VimMode = "insert" | "normal";

/** The operator half of `d{cursor}`, `c{cursor}`, `y{cursor}`. */
export type VimOperator = "d" | "c" | "y";

/** `f`/`t` forward, `F`/`T` backward; `t`/`T` stop one short of the char. */
export type VimFindKind = "f" | "t" | "F" | "T";

/**
 * Keys typed after an operator that need one more keystroke: the character of
 * `df<space>`, the second `g` of `dgg`.
 */
export type VimCommandState =
  | { type: "idle" }
  | { type: "count"; digits: string }
  | { type: "operator"; op: VimOperator; count: number }
  | { type: "operatorCount"; op: VimOperator; count: number; digits: string }
  | { type: "operatorFind"; op: VimOperator; count: number; find: VimFindKind }
  | { type: "operatorG"; op: VimOperator; count: number }
  | { type: "find"; find: VimFindKind; count: number }
  | { type: "g"; count: number }
  | { type: "replace"; count: number };

export interface VimState {
  mode: VimMode;
  /** Only meaningful in normal mode; insert clears it to idle. */
  command: VimCommandState;
}

/** What the last `f`/`t` was, for `;` and `,`. */
export interface VimLastFind {
  find: VimFindKind;
  char: string;
}

/**
 * State that outlives a single command: the unnamed buffer register already
 * lives in the text buffer, so only `.` and `;`/`,` need anything carried over.
 */
export interface VimPersistentState {
  /** The buffer calls of the last change, replayed by `.`. */
  lastChange: VimCommand[] | null;
  lastFind: VimLastFind | null;
}

/**
 * One buffer call. Each member maps to exactly one `TextBuffer` method, so
 * `applyVimCommands` is a switch and the transition function can be tested by
 * comparing these values instead of a rendered buffer.
 */
export type VimCommand =
  // Motions
  | { type: "moveLeft"; count: number }
  | { type: "moveRight"; count: number }
  | { type: "moveUp"; count: number }
  | { type: "moveDown"; count: number }
  | { type: "moveWordForward"; count: number }
  | { type: "moveWordBackward"; count: number }
  | { type: "moveWordEnd"; count: number }
  | { type: "moveBigWordForward"; count: number }
  | { type: "moveBigWordBackward"; count: number }
  | { type: "moveBigWordEnd"; count: number }
  | { type: "moveToLineStart" }
  | { type: "moveToFirstNonWhitespace" }
  | { type: "moveToLineEnd" }
  | { type: "moveToFirstLine" }
  | { type: "moveToLastLine" }
  | { type: "moveToLine"; line: number }
  | {
      type: "findChar";
      direction: "forward" | "backward";
      char: string;
      count: number;
      till: boolean;
    }
  // Single-key edits
  | { type: "deleteChar"; count: number }
  | { type: "deleteCharBefore"; count: number }
  | { type: "toggleCase"; count: number }
  | { type: "replaceChar"; char: string; count: number }
  | { type: "joinLines"; count: number }
  | { type: "indentLines"; count: number }
  | { type: "dedentLines"; count: number }
  // Operators
  | { type: "deleteWordForward"; count: number }
  | { type: "deleteWordBackward"; count: number }
  | { type: "deleteWordEnd"; count: number }
  | { type: "deleteBigWordForward"; count: number }
  | { type: "deleteBigWordBackward"; count: number }
  | { type: "deleteBigWordEnd"; count: number }
  | { type: "deleteLine"; count: number }
  | { type: "deleteToEndOfLine"; count: number }
  | { type: "deleteToStartOfLine" }
  | { type: "deleteToFirstNonWhitespace" }
  | { type: "deleteToFirstLine"; count: number }
  | { type: "deleteToLastLine"; count: number }
  | {
      type: "deleteToChar";
      direction: "forward" | "backward";
      char: string;
      count: number;
      till: boolean;
    }
  | { type: "changeWordForward"; count: number }
  | { type: "changeWordBackward"; count: number }
  | { type: "changeWordEnd"; count: number }
  | { type: "changeBigWordForward"; count: number }
  | { type: "changeBigWordBackward"; count: number }
  | { type: "changeBigWordEnd"; count: number }
  | { type: "changeLine"; count: number }
  | { type: "changeToEndOfLine"; count: number }
  | { type: "changeToStartOfLine" }
  | { type: "changeToFirstNonWhitespace" }
  | { type: "changeMovement"; movement: "h" | "j" | "k" | "l"; count: number }
  | { type: "yankLine"; count: number }
  | { type: "yankWordForward"; count: number }
  | { type: "yankBigWordForward"; count: number }
  | { type: "yankWordEnd"; count: number }
  | { type: "yankBigWordEnd"; count: number }
  | { type: "yankToEndOfLine"; count: number }
  | { type: "pasteAfter"; count: number }
  | { type: "pasteBefore"; count: number }
  // Mode and history
  | { type: "insertAtCursor" }
  | { type: "appendAtCursor" }
  | { type: "appendAtLineEnd" }
  | { type: "insertAtLineStart" }
  | { type: "openLineBelow" }
  | { type: "openLineAbove" }
  | { type: "escapeInsertMode" }
  | { type: "undo" };

/**
 * The keys the vim layer can answer, in the shape the composer's parser hands
 * them over. Declared here rather than imported so the module stays free of
 * React: `Key` from `KeypressContext` is structurally assignable.
 */
export interface VimKey {
  name: string;
  sequence: string;
  ctrl: boolean;
  alt: boolean;
  shift: boolean;
  insertable: boolean;
}

export const IDLE_COMMAND: VimCommandState = { type: "idle" };

export const INITIAL_VIM_STATE: VimState = {
  mode: "insert",
  command: IDLE_COMMAND,
};

export const INITIAL_VIM_PERSISTENT_STATE: VimPersistentState = {
  lastChange: null,
  lastFind: null,
};
