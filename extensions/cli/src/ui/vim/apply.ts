/**
 * Runs the buffer calls a vim key sequence produced, in order.
 *
 * The transition layer names the work; this is the only place that knows which
 * `TextBuffer` method carries it. Every method here already existed on the
 * buffer (ported from gemini-cli) except the three added for `J`, `>` and `<`.
 *
 * A table rather than a switch: one line per command, and the compiler still
 * refuses a command member with no applier.
 */
import type { TextBuffer } from "../components/text-buffer.js";

import type { VimCommand } from "./types.js";

type Applier<C extends VimCommand> = (buffer: TextBuffer, command: C) => void;

type ApplierTable = {
  [K in VimCommand["type"]]: Applier<Extract<VimCommand, { type: K }>>;
};

const APPLIERS: ApplierTable = {
  moveLeft: (buffer, command) => buffer.vimMoveLeft(command.count),
  moveRight: (buffer, command) => buffer.vimMoveRight(command.count),
  moveUp: (buffer, command) => buffer.vimMoveUp(command.count),
  moveDown: (buffer, command) => buffer.vimMoveDown(command.count),
  moveWordForward: (buffer, command) =>
    buffer.vimMoveWordForward(command.count),
  moveWordBackward: (buffer, command) =>
    buffer.vimMoveWordBackward(command.count),
  moveWordEnd: (buffer, command) => buffer.vimMoveWordEnd(command.count),
  moveBigWordForward: (buffer, command) =>
    buffer.vimMoveBigWordForward(command.count),
  moveBigWordBackward: (buffer, command) =>
    buffer.vimMoveBigWordBackward(command.count),
  moveBigWordEnd: (buffer, command) => buffer.vimMoveBigWordEnd(command.count),
  moveToLineStart: (buffer) => buffer.vimMoveToLineStart(),
  moveToFirstNonWhitespace: (buffer) => buffer.vimMoveToFirstNonWhitespace(),
  moveToLineEnd: (buffer) => buffer.vimMoveToLineEnd(),
  moveToFirstLine: (buffer) => buffer.vimMoveToFirstLine(),
  moveToLastLine: (buffer) => buffer.vimMoveToLastLine(),
  moveToLine: (buffer, command) => buffer.vimMoveToLine(command.line),
  findChar: (buffer, command) =>
    command.direction === "forward"
      ? buffer.vimFindCharForward(command.char, command.count, command.till)
      : buffer.vimFindCharBackward(command.char, command.count, command.till),
  deleteChar: (buffer, command) => buffer.vimDeleteChar(command.count),
  deleteCharBefore: (buffer, command) =>
    buffer.vimDeleteCharBefore(command.count),
  toggleCase: (buffer, command) => buffer.vimToggleCase(command.count),
  replaceChar: (buffer, command) =>
    buffer.vimReplaceChar(command.char, command.count),
  joinLines: (buffer, command) => buffer.vimJoinLines(command.count),
  indentLines: (buffer, command) => buffer.vimIndentLines(command.count),
  dedentLines: (buffer, command) => buffer.vimDedentLines(command.count),
  deleteWordForward: (buffer, command) =>
    buffer.vimDeleteWordForward(command.count),
  deleteWordBackward: (buffer, command) =>
    buffer.vimDeleteWordBackward(command.count),
  deleteWordEnd: (buffer, command) => buffer.vimDeleteWordEnd(command.count),
  deleteBigWordForward: (buffer, command) =>
    buffer.vimDeleteBigWordForward(command.count),
  deleteBigWordBackward: (buffer, command) =>
    buffer.vimDeleteBigWordBackward(command.count),
  deleteBigWordEnd: (buffer, command) =>
    buffer.vimDeleteBigWordEnd(command.count),
  deleteLine: (buffer, command) => buffer.vimDeleteLine(command.count),
  deleteToEndOfLine: (buffer, command) =>
    buffer.vimDeleteToEndOfLine(command.count),
  deleteToStartOfLine: (buffer) => buffer.vimDeleteToStartOfLine(),
  deleteToFirstNonWhitespace: (buffer) =>
    buffer.vimDeleteToFirstNonWhitespace(),
  deleteToFirstLine: (buffer, command) =>
    buffer.vimDeleteToFirstLine(command.count),
  deleteToLastLine: (buffer, command) =>
    buffer.vimDeleteToLastLine(command.count),
  deleteToChar: (buffer, command) =>
    command.direction === "forward"
      ? buffer.vimDeleteToCharForward(command.char, command.count, command.till)
      : buffer.vimDeleteToCharBackward(
          command.char,
          command.count,
          command.till,
        ),
  changeWordForward: (buffer, command) =>
    buffer.vimChangeWordForward(command.count),
  changeWordBackward: (buffer, command) =>
    buffer.vimChangeWordBackward(command.count),
  changeWordEnd: (buffer, command) => buffer.vimChangeWordEnd(command.count),
  changeBigWordForward: (buffer, command) =>
    buffer.vimChangeBigWordForward(command.count),
  changeBigWordBackward: (buffer, command) =>
    buffer.vimChangeBigWordBackward(command.count),
  changeBigWordEnd: (buffer, command) =>
    buffer.vimChangeBigWordEnd(command.count),
  changeLine: (buffer, command) => buffer.vimChangeLine(command.count),
  changeToEndOfLine: (buffer, command) =>
    buffer.vimChangeToEndOfLine(command.count),
  changeToStartOfLine: (buffer) => buffer.vimChangeToStartOfLine(),
  changeToFirstNonWhitespace: (buffer) =>
    buffer.vimChangeToFirstNonWhitespace(),
  changeMovement: (buffer, command) =>
    buffer.vimChangeMovement(command.movement, command.count),
  yankLine: (buffer, command) => buffer.vimYankLine(command.count),
  yankWordForward: (buffer, command) =>
    buffer.vimYankWordForward(command.count),
  yankBigWordForward: (buffer, command) =>
    buffer.vimYankBigWordForward(command.count),
  yankWordEnd: (buffer, command) => buffer.vimYankWordEnd(command.count),
  yankBigWordEnd: (buffer, command) => buffer.vimYankBigWordEnd(command.count),
  yankToEndOfLine: (buffer, command) =>
    buffer.vimYankToEndOfLine(command.count),
  pasteAfter: (buffer, command) => buffer.vimPasteAfter(command.count),
  pasteBefore: (buffer, command) => buffer.vimPasteBefore(command.count),
  insertAtCursor: (buffer) => buffer.vimInsertAtCursor(),
  appendAtCursor: (buffer) => buffer.vimAppendAtCursor(),
  appendAtLineEnd: (buffer) => buffer.vimAppendAtLineEnd(),
  insertAtLineStart: (buffer) => buffer.vimInsertAtLineStart(),
  openLineBelow: (buffer) => buffer.vimOpenLineBelow(),
  openLineAbove: (buffer) => buffer.vimOpenLineAbove(),
  escapeInsertMode: (buffer) => buffer.vimEscapeInsertMode(),
  undo: (buffer) => buffer.undo(),
};

export function applyVimCommand(buffer: TextBuffer, command: VimCommand): void {
  // The table is keyed by the discriminant, so the cast only narrows the
  // command to the member the lookup already selected.
  const applier = APPLIERS[command.type] as Applier<VimCommand>;
  applier(buffer, command);
}

export function applyVimCommands(
  buffer: TextBuffer,
  commands: readonly VimCommand[],
): void {
  for (const command of commands) {
    applyVimCommand(buffer, command);
  }
}
