/**
 * The composer's vim key state machine: one key in, the buffer calls it means
 * out. Pure by construction - no React, no ink, no text buffer - so every rule
 * below is testable as a table of (state, key) -> (state, commands).
 *
 * Insert mode answers nothing but Escape, which is what keeps typing byte for
 * byte identical to a composer without vim (PRODUCT.md: input handling
 * preserves IME and slash-command behaviour).
 */
import {
  IDLE_COMMAND,
  type VimCommand,
  type VimCommandState,
  type VimFindKind,
  type VimKey,
  type VimOperator,
  type VimPersistentState,
  type VimState,
} from "./types.js";

export interface VimTransitionResult {
  state: VimState;
  persistent: VimPersistentState;
  /** Buffer work, in order. */
  commands: VimCommand[];
  /** Whether the composer must treat the key as consumed. */
  handled: boolean;
}

const NORMAL_IDLE: VimState = { mode: "normal", command: IDLE_COMMAND };
const INSERT_MODE: VimState = { mode: "insert", command: IDLE_COMMAND };

function normal(command: VimCommandState): VimState {
  return { mode: "normal", command };
}

function result(
  state: VimState,
  persistent: VimPersistentState,
  commands: VimCommand[],
  handled = true,
): VimTransitionResult {
  return { state, persistent, commands, handled };
}

/** Normal-mode idle that produced buffer work. */
function emit(
  commands: VimCommand[],
  persistent: VimPersistentState,
): VimTransitionResult {
  return result(NORMAL_IDLE, persistent, commands);
}

/**
 * A normal-mode command that changes the buffer, so `.` can replay it. Yanking
 * is not a change and stays out (vim's `.` does not repeat a yank either).
 *
 * A change that leaves the composer in insert mode drops the recorded change
 * instead of keeping it: `.` cannot retype what was typed, and repeating the
 * deletion alone would eat text the reader expected to see inserted.
 */
function change(
  commands: VimCommand[],
  persistent: VimPersistentState,
  mode: VimState["mode"] = "normal",
): VimTransitionResult {
  return {
    state: mode === "insert" ? INSERT_MODE : NORMAL_IDLE,
    persistent: {
      ...persistent,
      lastChange: mode === "insert" ? null : commands,
    },
    commands,
    handled: true,
  };
}

function pendingWith(
  command: VimCommandState,
  persistent: VimPersistentState,
): VimTransitionResult {
  return result(normal(command), persistent, [], true);
}

/** A key vim claims and ignores, the way an unknown normal command behaves. */
function ignore(persistent: VimPersistentState): VimTransitionResult {
  return result(NORMAL_IDLE, persistent, [], true);
}

function isDigit(ch: string): boolean {
  return ch >= "0" && ch <= "9";
}

function isFindKey(ch: string): ch is VimFindKind {
  return ch === "f" || ch === "F" || ch === "t" || ch === "T";
}

/**
 * The one key in a press, when it is a single printable ASCII code point. A
 * composed sequence, a paste burst or a dictated character is never a command.
 */
function commandChar(key: VimKey): string | null {
  if (key.name === "paste") return null;
  if (!key.insertable || key.ctrl || key.alt) return null;
  const codePoints = [...key.sequence];
  if (codePoints.length !== 1) return null;
  const code = codePoints[0].codePointAt(0) ?? 0;
  return code >= 0x20 && code <= 0x7e ? codePoints[0] : null;
}

function reverseFind(find: VimFindKind): VimFindKind {
  switch (find) {
    case "f":
      return "F";
    case "F":
      return "f";
    case "t":
      return "T";
    default:
      return "t";
  }
}

function findCommand(
  find: VimFindKind,
  char: string,
  count: number,
): VimCommand {
  return {
    type: "findChar",
    direction: find === "f" || find === "t" ? "forward" : "backward",
    char,
    count,
    till: find === "t" || find === "T",
  };
}

function operatorMotion(
  op: VimOperator,
  ch: string,
  count: number,
): VimCommand | null {
  if (op === "d") {
    switch (ch) {
      case "w":
        return { type: "deleteWordForward", count };
      case "W":
        return { type: "deleteBigWordForward", count };
      case "b":
        return { type: "deleteWordBackward", count };
      case "B":
        return { type: "deleteBigWordBackward", count };
      case "e":
        return { type: "deleteWordEnd", count };
      case "E":
        return { type: "deleteBigWordEnd", count };
      case "$":
        return { type: "deleteToEndOfLine", count };
      case "0":
        return { type: "deleteToStartOfLine" };
      case "^":
        return { type: "deleteToFirstNonWhitespace" };
      default:
        return null;
    }
  }
  if (op === "c") {
    switch (ch) {
      case "w":
        return { type: "changeWordForward", count };
      case "W":
        return { type: "changeBigWordForward", count };
      case "b":
        return { type: "changeWordBackward", count };
      case "B":
        return { type: "changeBigWordBackward", count };
      case "e":
        return { type: "changeWordEnd", count };
      case "E":
        return { type: "changeBigWordEnd", count };
      case "$":
        return { type: "changeToEndOfLine", count };
      case "0":
        return { type: "changeToStartOfLine" };
      case "^":
        return { type: "changeToFirstNonWhitespace" };
      case "h":
      case "j":
      case "k":
      case "l":
        return { type: "changeMovement", movement: ch, count };
      default:
        return null;
    }
  }
  switch (ch) {
    case "w":
      return { type: "yankWordForward", count };
    case "W":
      return { type: "yankBigWordForward", count };
    case "e":
      return { type: "yankWordEnd", count };
    case "E":
      return { type: "yankBigWordEnd", count };
    case "$":
      return { type: "yankToEndOfLine", count };
    default:
      return null;
  }
}

/**
 * Motions and jumps. Each returns null when the key is something else, so the
 * group functions below can be tried in turn.
 */
function motionCommand(
  count: number,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult | null {
  switch (ch) {
    case "h":
      return emit([{ type: "moveLeft", count }], persistent);
    case "l":
      return emit([{ type: "moveRight", count }], persistent);
    case "j":
      return emit([{ type: "moveDown", count }], persistent);
    case "k":
      return emit([{ type: "moveUp", count }], persistent);
    case "w":
      return emit([{ type: "moveWordForward", count }], persistent);
    case "b":
      return emit([{ type: "moveWordBackward", count }], persistent);
    case "e":
      return emit([{ type: "moveWordEnd", count }], persistent);
    case "W":
      return emit([{ type: "moveBigWordForward", count }], persistent);
    case "B":
      return emit([{ type: "moveBigWordBackward", count }], persistent);
    case "E":
      return emit([{ type: "moveBigWordEnd", count }], persistent);
    case "0":
      return emit([{ type: "moveToLineStart" }], persistent);
    case "^":
      return emit([{ type: "moveToFirstNonWhitespace" }], persistent);
    case "$":
      return emit([{ type: "moveToLineEnd" }], persistent);
    case "G":
      return emit(
        [
          count > 1
            ? { type: "moveToLine", line: count }
            : { type: "moveToLastLine" },
        ],
        persistent,
      );
    case "g":
      return pendingWith({ type: "g", count }, persistent);
    default:
      return null;
  }
}

/** The six ways into insert mode. */
function insertCommand(
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult | null {
  switch (ch) {
    case "i":
      return result(INSERT_MODE, persistent, [{ type: "insertAtCursor" }]);
    case "a":
      return result(INSERT_MODE, persistent, [{ type: "appendAtCursor" }]);
    case "A":
      return result(INSERT_MODE, persistent, [{ type: "appendAtLineEnd" }]);
    case "I":
      return result(INSERT_MODE, persistent, [{ type: "insertAtLineStart" }]);
    case "o":
      return result(INSERT_MODE, persistent, [{ type: "openLineBelow" }]);
    case "O":
      return result(INSERT_MODE, persistent, [{ type: "openLineAbove" }]);
    default:
      return null;
  }
}

/** Edits that complete on the key itself, plus the two history-free undos. */
function editCommand(
  count: number,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult | null {
  switch (ch) {
    case "x":
      return change([{ type: "deleteChar", count }], persistent);
    case "X":
      return change([{ type: "deleteCharBefore", count }], persistent);
    case "~":
      return change([{ type: "toggleCase", count }], persistent);
    case "p":
      return change([{ type: "pasteAfter", count }], persistent);
    case "P":
      return change([{ type: "pasteBefore", count }], persistent);
    case "J":
      return change([{ type: "joinLines", count }], persistent);
    case ">":
      return change([{ type: "indentLines", count }], persistent);
    case "<":
      return change([{ type: "dedentLines", count }], persistent);
    case "u":
      return emit([{ type: "undo" }], persistent);
    default:
      return null;
  }
}

/** Keys that need one more keystroke, and the two history repeats. */
function pendingCommand(
  count: number,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult | null {
  switch (ch) {
    case "r":
      return pendingWith({ type: "replace", count }, persistent);
    case "d":
    case "c":
    case "y":
      return pendingWith({ type: "operator", op: ch, count }, persistent);
    case ".":
      return persistent.lastChange
        ? emit([...persistent.lastChange], persistent)
        : ignore(persistent);
    case ";":
    case ",": {
      const last = persistent.lastFind;
      if (!last) return ignore(persistent);
      const find = ch === ";" ? last.find : reverseFind(last.find);
      return emit([findCommand(find, last.char, count)], persistent);
    }
    default:
      if (isFindKey(ch)) {
        return pendingWith({ type: "find", find: ch, count }, persistent);
      }
      return null;
  }
}

/**
 * A complete normal-mode command with no pending operator. Returns the emitted
 * commands and, for the keys that need it, the persistent state to carry on.
 */
function startCommand(
  count: number,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  return (
    motionCommand(count, ch, persistent) ??
    insertCommand(ch, persistent) ??
    editCommand(count, ch, persistent) ??
    pendingCommand(count, ch, persistent) ??
    // An unbound normal key is swallowed rather than typed: `/` in normal mode
    // must not write a slash into the prompt and open the palette.
    ignore(persistent)
  );
}

function operatorKey(
  op: VimOperator,
  count: number,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  if (ch === op) {
    if (op === "d") return change([{ type: "deleteLine", count }], persistent);
    if (op === "c") {
      return change([{ type: "changeLine", count }], persistent, "insert");
    }
    return emit([{ type: "yankLine", count }], persistent);
  }

  if (isFindKey(ch)) {
    return pendingWith(
      { type: "operatorFind", op, count, find: ch },
      persistent,
    );
  }

  if (ch === "g") {
    return pendingWith({ type: "operatorG", op, count }, persistent);
  }

  // `dG` / `cG` / `yG`: only the delete side is implemented in the buffer.
  if (ch === "G" && op === "d") {
    return change(
      [{ type: "deleteToLastLine", count: count > 1 ? count : 0 }],
      persistent,
    );
  }

  const motion = operatorMotion(op, ch, count);
  if (!motion) return ignore(persistent);
  if (op === "y") return emit([motion], persistent);
  return change([motion], persistent, op === "c" ? "insert" : "normal");
}

/** `{count}` then a key, with no operator pending. */
function countOrIdleKey(
  command: Extract<VimCommandState, { type: "idle" | "count" }>,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  const digits = command.type === "count" ? command.digits : "";
  if (isDigit(ch) && (ch !== "0" || digits !== "")) {
    return pendingWith({ type: "count", digits: digits + ch }, persistent);
  }
  return startCommand(digits ? parseInt(digits, 10) : 1, ch, persistent);
}

/** A pending operator waiting for its motion, and its own count. */
function operatorCountKey(
  command: Extract<VimCommandState, { type: "operator" | "operatorCount" }>,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  const digits = command.type === "operatorCount" ? command.digits : "";
  if (isDigit(ch) && (ch !== "0" || digits !== "")) {
    return pendingWith(
      {
        type: "operatorCount",
        op: command.op,
        count: command.count,
        digits: digits + ch,
      },
      persistent,
    );
  }
  const count = command.count * (digits ? parseInt(digits, 10) : 1);
  return operatorKey(command.op, count, ch, persistent);
}

/** The character after `df`, `dt`, `dF` or `dT`. */
function operatorFindKey(
  command: Extract<VimCommandState, { type: "operatorFind" }>,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  const direction =
    command.find === "f" || command.find === "t" ? "forward" : "backward";
  const till = command.find === "t" || command.find === "T";
  const next: VimPersistentState = {
    ...persistent,
    lastFind: { find: command.find, char: ch },
  };
  // Nothing yanks to a character in the buffer's register model.
  if (command.op === "y") return ignore(next);
  return change(
    [
      {
        type: "deleteToChar",
        direction,
        char: ch,
        count: command.count,
        till,
      },
    ],
    next,
    command.op === "c" ? "insert" : "normal",
  );
}

/** A count, the character an operator, `f` or `r` is waiting for. */
function pendingCharKey(
  command: Extract<VimCommandState, { type: "find" | "replace" }>,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  if (command.type === "replace") {
    return change(
      [{ type: "replaceChar", char: ch, count: command.count }],
      persistent,
    );
  }
  return emit([findCommand(command.find, ch, command.count)], {
    ...persistent,
    lastFind: { find: command.find, char: ch },
  });
}

/** The second key of `gg`, `dgg`, `2gg`. */
function ggKey(
  command: Extract<VimCommandState, { type: "g" | "operatorG" }>,
  ch: string,
  persistent: VimPersistentState,
): VimTransitionResult {
  if (ch !== "g") return ignore(persistent);
  if (command.type === "g") {
    return emit(
      [
        command.count > 1
          ? { type: "moveToLine", line: command.count }
          : { type: "moveToFirstLine" },
      ],
      persistent,
    );
  }
  if (command.op !== "d") return ignore(persistent);
  return change(
    [
      {
        type: "deleteToFirstLine",
        count: command.count > 1 ? command.count : 0,
      },
    ],
    persistent,
  );
}

function transitionNormal(
  state: VimState,
  persistent: VimPersistentState,
  key: VimKey,
): VimTransitionResult {
  if (key.name === "escape") {
    // Escape in normal mode is a no-op: it drops a half-typed command and
    // never reaches the composer's own escape handling.
    return ignore(persistent);
  }

  const ch = commandChar(key);
  if (ch === null) {
    // Arrows, Enter, Tab, Home and the like keep the keys they already had.
    // Text the terminal delivers whole (an IME commit, a bracket paste) is
    // inserted instead of being read as commands, which is also how a CJK
    // character typed in normal mode survives.
    if (key.insertable && !key.ctrl && !key.alt) {
      return result(INSERT_MODE, persistent, [], false);
    }
    return result(state, persistent, [], false);
  }

  const command = state.command;
  switch (command.type) {
    case "idle":
    case "count":
      return countOrIdleKey(command, ch, persistent);
    case "operator":
    case "operatorCount":
      return operatorCountKey(command, ch, persistent);
    case "operatorFind":
      return operatorFindKey(command, ch, persistent);
    case "operatorG":
    case "g":
      return ggKey(command, ch, persistent);
    case "find":
    case "replace":
      return pendingCharKey(command, ch, persistent);
  }
}

/**
 * Reads one keypress against the vim state. Insert mode answers only Escape;
 * everything else returns `handled: false` untouched, so the composer's own
 * key path keeps the key it had before vim was switched on.
 */
export function transitionVim(
  state: VimState,
  persistent: VimPersistentState,
  key: VimKey,
): VimTransitionResult {
  if (key.ctrl || key.alt) {
    return result(state, persistent, [], false);
  }

  if (state.mode === "insert") {
    if (key.name !== "escape") {
      return result(state, persistent, [], false);
    }
    return result(
      NORMAL_IDLE,
      persistent,
      [{ type: "escapeInsertMode" }],
      true,
    );
  }

  return transitionNormal(state, persistent, key);
}
