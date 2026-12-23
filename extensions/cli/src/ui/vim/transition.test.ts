import { describe, expect, it } from "vitest";

import { transitionVim } from "./transition.js";
import {
  INITIAL_VIM_PERSISTENT_STATE,
  INITIAL_VIM_STATE,
  type VimKey,
  type VimPersistentState,
  type VimState,
} from "./types.js";

/** A printable key as the composer's parser delivers it. */
function charKey(char: string): VimKey {
  return {
    name: char,
    sequence: char,
    ctrl: false,
    alt: false,
    shift: false,
    insertable: true,
  };
}

const ESC: VimKey = {
  name: "escape",
  sequence: "\u001b",
  ctrl: false,
  alt: false,
  shift: false,
  insertable: false,
};

const ARROW_UP: VimKey = {
  name: "up",
  sequence: "\u001b[A",
  ctrl: false,
  alt: false,
  shift: false,
  insertable: false,
};

function keyOf(token: string): VimKey {
  if (token === "<Esc>") return ESC;
  return charKey(token);
}

const NORMAL: VimState = { mode: "normal", command: { type: "idle" } };

interface Run {
  state: VimState;
  persistent: VimPersistentState;
  commands: unknown[];
  /** Whether the last key was consumed. */
  handled: boolean;
}

function press(
  tokens: string[],
  from: VimState = NORMAL,
  persistent: VimPersistentState = INITIAL_VIM_PERSISTENT_STATE,
): Run {
  let state = from;
  let carried = persistent;
  const commands: unknown[] = [];
  let handled = false;
  for (const token of tokens) {
    const outcome = transitionVim(state, carried, keyOf(token));
    state = outcome.state;
    carried = outcome.persistent;
    commands.push(...outcome.commands);
    handled = outcome.handled;
  }
  return { state, persistent: carried, commands, handled };
}

const commandsOf = (tokens: string[], from?: VimState): unknown[] =>
  press(tokens, from).commands;

describe("vim mode transitions", () => {
  describe("insert mode", () => {
    it("answers nothing but Escape, so typing stays byte for byte", () => {
      for (const key of ["d", "j", "0", "/", ":", "1", "~"]) {
        expect(
          transitionVim(
            INITIAL_VIM_STATE,
            INITIAL_VIM_PERSISTENT_STATE,
            charKey(key),
          ).handled,
          key,
        ).toBe(false);
      }
    });

    it("leaves on Escape with the cursor step vim takes", () => {
      const outcome = transitionVim(
        INITIAL_VIM_STATE,
        INITIAL_VIM_PERSISTENT_STATE,
        ESC,
      );
      expect(outcome.handled).toBe(true);
      expect(outcome.state.mode).toBe("normal");
      expect(outcome.commands).toEqual([{ type: "escapeInsertMode" }]);
    });

    it("carries the last find into normal mode", () => {
      const persistent = {
        ...INITIAL_VIM_PERSISTENT_STATE,
        lastFind: { find: "f" as const, char: "x" },
      };
      const outcome = transitionVim(INITIAL_VIM_STATE, persistent, ESC);
      expect(outcome.persistent.lastFind).toEqual({ find: "f", char: "x" });
    });
  });

  describe("counts", () => {
    it("defaults to one and prefixes any motion or edit", () => {
      expect(commandsOf(["h"])).toEqual([{ type: "moveLeft", count: 1 }]);
      expect(commandsOf(["5", "h"])).toEqual([{ type: "moveLeft", count: 5 }]);
      expect(commandsOf(["1", "0", "j"])).toEqual([
        { type: "moveDown", count: 10 },
      ]);
      expect(commandsOf(["3", "x"])).toEqual([
        { type: "deleteChar", count: 3 },
      ]);
    });

    it("multiplies an operator count by a motion count like vim", () => {
      expect(commandsOf(["2", "d", "3", "w"])).toEqual([
        { type: "deleteWordForward", count: 6 },
      ]);
      expect(commandsOf(["2", "3", "d", "d"])).toEqual([
        { type: "deleteLine", count: 23 },
      ]);
    });

    it("keeps a leading zero as the line-start motion", () => {
      expect(commandsOf(["0"])).toEqual([{ type: "moveToLineStart" }]);
      expect(commandsOf(["1", "0", "l"])).toEqual([
        { type: "moveRight", count: 10 },
      ]);
    });
  });

  describe("motions", () => {
    it("moves by character, word and line", () => {
      expect(commandsOf(["l"])).toEqual([{ type: "moveRight", count: 1 }]);
      expect(commandsOf(["k"])).toEqual([{ type: "moveUp", count: 1 }]);
      expect(commandsOf(["w"])).toEqual([
        { type: "moveWordForward", count: 1 },
      ]);
      expect(commandsOf(["b"])).toEqual([
        { type: "moveWordBackward", count: 1 },
      ]);
      expect(commandsOf(["e"])).toEqual([{ type: "moveWordEnd", count: 1 }]);
      expect(commandsOf(["W"])).toEqual([
        { type: "moveBigWordForward", count: 1 },
      ]);
      expect(commandsOf(["B"])).toEqual([
        { type: "moveBigWordBackward", count: 1 },
      ]);
      expect(commandsOf(["E"])).toEqual([{ type: "moveBigWordEnd", count: 1 }]);
      expect(commandsOf(["^"])).toEqual([{ type: "moveToFirstNonWhitespace" }]);
      expect(commandsOf(["$"])).toEqual([{ type: "moveToLineEnd" }]);
      expect(commandsOf(["g", "g"])).toEqual([{ type: "moveToFirstLine" }]);
      expect(commandsOf(["G"])).toEqual([{ type: "moveToLastLine" }]);
      expect(commandsOf(["7", "G"])).toEqual([{ type: "moveToLine", line: 7 }]);
      expect(commandsOf(["5", "g", "g"])).toEqual([
        { type: "moveToLine", line: 5 },
      ]);
    });

    it("finds a character forward and back, and repeats with ; and ,", () => {
      const found = press(["f", "x"]);
      expect(found.commands).toEqual([
        {
          type: "findChar",
          direction: "forward",
          char: "x",
          count: 1,
          till: false,
        },
      ]);
      expect(found.persistent.lastFind).toEqual({ find: "f", char: "x" });

      const till = press(["2", "t", ";"], found.state, found.persistent);
      expect(till.commands).toEqual([
        {
          type: "findChar",
          direction: "forward",
          char: ";",
          count: 2,
          till: true,
        },
      ]);

      const repeat = press([";"], found.state, found.persistent);
      expect(repeat.commands).toEqual([
        {
          type: "findChar",
          direction: "forward",
          char: "x",
          count: 1,
          till: false,
        },
      ]);

      const reverse = press([","], found.state, found.persistent);
      expect(reverse.commands).toEqual([
        {
          type: "findChar",
          direction: "backward",
          char: "x",
          count: 1,
          till: false,
        },
      ]);
    });

    it("does nothing on ; with no previous find", () => {
      expect(press([";"]).commands).toEqual([]);
    });
  });

  describe("single-key edits", () => {
    it("deletes, backs up, replaces and toggles case", () => {
      expect(commandsOf(["x"])).toEqual([{ type: "deleteChar", count: 1 }]);
      expect(commandsOf(["X"])).toEqual([
        { type: "deleteCharBefore", count: 1 },
      ]);
      expect(commandsOf(["~"])).toEqual([{ type: "toggleCase", count: 1 }]);
      expect(commandsOf(["r", "z"])).toEqual([
        { type: "replaceChar", char: "z", count: 1 },
      ]);
      expect(commandsOf(["4", "r", "-"])).toEqual([
        { type: "replaceChar", char: "-", count: 4 },
      ]);
    });

    it("joins, indents and dedents the newly added actions", () => {
      expect(commandsOf(["J"])).toEqual([{ type: "joinLines", count: 1 }]);
      expect(commandsOf(["3", "J"])).toEqual([{ type: "joinLines", count: 3 }]);
      expect(commandsOf([">"])).toEqual([{ type: "indentLines", count: 1 }]);
      expect(commandsOf([">", ">"])).toEqual([
        { type: "indentLines", count: 1 },
        { type: "indentLines", count: 1 },
      ]);
      expect(commandsOf(["<"])).toEqual([{ type: "dedentLines", count: 1 }]);
      expect(commandsOf(["4", ">"])).toBeDefined();
    });

    it("pastes on both sides of the caret", () => {
      expect(commandsOf(["p"])).toEqual([{ type: "pasteAfter", count: 1 }]);
      expect(commandsOf(["3", "P"])).toEqual([
        { type: "pasteBefore", count: 3 },
      ]);
    });

    it("undoes with u and never claims Ctrl+R", () => {
      expect(commandsOf(["u"])).toEqual([{ type: "undo" }]);
      const redo = transitionVim(NORMAL, INITIAL_VIM_PERSISTENT_STATE, {
        ...charKey("r"),
        ctrl: true,
        insertable: false,
      });
      expect(redo.handled).toBe(false);
    });
  });

  describe("operators", () => {
    it("applies d, c and y to word motions", () => {
      expect(commandsOf(["d", "w"])).toEqual([
        { type: "deleteWordForward", count: 1 },
      ]);
      expect(commandsOf(["d", "W"])).toEqual([
        { type: "deleteBigWordForward", count: 1 },
      ]);
      expect(commandsOf(["d", "b"])).toEqual([
        { type: "deleteWordBackward", count: 1 },
      ]);
      expect(commandsOf(["d", "B"])).toEqual([
        { type: "deleteBigWordBackward", count: 1 },
      ]);
      expect(commandsOf(["d", "e"])).toEqual([
        { type: "deleteWordEnd", count: 1 },
      ]);
      expect(commandsOf(["d", "E"])).toEqual([
        { type: "deleteBigWordEnd", count: 1 },
      ]);
      expect(commandsOf(["y", "w"])).toEqual([
        { type: "yankWordForward", count: 1 },
      ]);
      expect(commandsOf(["y", "W"])).toEqual([
        { type: "yankBigWordForward", count: 1 },
      ]);
      expect(commandsOf(["y", "e"])).toEqual([
        { type: "yankWordEnd", count: 1 },
      ]);
      expect(commandsOf(["y", "E"])).toEqual([
        { type: "yankBigWordEnd", count: 1 },
      ]);
      expect(commandsOf(["y", "$"])).toEqual([
        { type: "yankToEndOfLine", count: 1 },
      ]);
    });

    it("applies the doubled form to whole lines", () => {
      expect(commandsOf(["d", "d"])).toEqual([
        { type: "deleteLine", count: 1 },
      ]);
      expect(commandsOf(["3", "d", "d"])).toEqual([
        { type: "deleteLine", count: 3 },
      ]);
      expect(commandsOf(["2", "y", "y"])).toEqual([
        { type: "yankLine", count: 2 },
      ]);
    });

    it("changes what it deletes and leaves the composer in insert mode", () => {
      const change = press(["c", "w"]);
      expect(change.commands).toEqual([
        { type: "changeWordForward", count: 1 },
      ]);
      expect(change.state.mode).toBe("insert");

      expect(commandsOf(["c", "c"])).toEqual([
        { type: "changeLine", count: 1 },
      ]);
      expect(commandsOf(["c", "$"])).toEqual([
        { type: "changeToEndOfLine", count: 1 },
      ]);
      expect(commandsOf(["c", "0"])).toEqual([{ type: "changeToStartOfLine" }]);
      expect(commandsOf(["c", "^"])).toEqual([
        { type: "changeToFirstNonWhitespace" },
      ]);
      expect(commandsOf(["c", "j"])).toEqual([
        { type: "changeMovement", movement: "j", count: 1 },
      ]);
    });

    it("reaches the start or end of the buffer", () => {
      expect(commandsOf(["d", "g", "g"])).toEqual([
        { type: "deleteToFirstLine", count: 0 },
      ]);
      expect(commandsOf(["3", "d", "g", "g"])).toEqual([
        { type: "deleteToFirstLine", count: 3 },
      ]);
      expect(commandsOf(["d", "G"])).toEqual([
        { type: "deleteToLastLine", count: 0 },
      ]);
      expect(commandsOf(["d", "$"])).toEqual([
        { type: "deleteToEndOfLine", count: 1 },
      ]);
      expect(commandsOf(["d", "0"])).toEqual([{ type: "deleteToStartOfLine" }]);
      expect(commandsOf(["d", "^"])).toEqual([
        { type: "deleteToFirstNonWhitespace" },
      ]);
    });

    it("deletes up to a character, forward and backward", () => {
      expect(commandsOf(["d", "f", "x"])).toEqual([
        {
          type: "deleteToChar",
          direction: "forward",
          char: "x",
          count: 1,
          till: false,
        },
      ]);
      expect(commandsOf(["d", "t", "x"])).toEqual([
        {
          type: "deleteToChar",
          direction: "forward",
          char: "x",
          count: 1,
          till: true,
        },
      ]);
      expect(commandsOf(["2", "d", "F", "y"])).toEqual([
        {
          type: "deleteToChar",
          direction: "backward",
          char: "y",
          count: 2,
          till: false,
        },
      ]);
    });

    it("aborts a motion the buffer has no action for", () => {
      expect(press(["y", "b"]).commands).toEqual([]);
      expect(press(["y", "b"]).state.command).toEqual({ type: "idle" });
      expect(press(["d", "h"]).commands).toEqual([]);
    });

    it("cancels a half-typed operator on Escape", () => {
      const cancelled = press(["d", "<Esc>"]);
      expect(cancelled.commands).toEqual([]);
      expect(cancelled.state).toEqual(NORMAL);
    });
  });

  describe("insert entries", () => {
    it("enters insert mode from every entry key", () => {
      const entries: Array<[string, string]> = [
        ["i", "insertAtCursor"],
        ["a", "appendAtCursor"],
        ["A", "appendAtLineEnd"],
        ["I", "insertAtLineStart"],
        ["o", "openLineBelow"],
        ["O", "openLineAbove"],
      ];
      for (const [token, command] of entries) {
        const run = press([token]);
        expect(run.commands, token).toEqual([{ type: command }]);
        expect(run.state.mode, token).toBe("insert");
      }
    });
  });

  describe("dot repeat", () => {
    it("replays the last change and its count", () => {
      const deleted = press(["3", "d", "w"]);
      const repeated = press(["."], deleted.state, deleted.persistent);
      expect(repeated.commands).toEqual([
        { type: "deleteWordForward", count: 3 },
      ]);

      const replaced = press(["r", "-"]);
      expect(
        press(["."], replaced.state, replaced.persistent).commands,
      ).toEqual([{ type: "replaceChar", char: "-", count: 1 }]);
    });

    it("does nothing before the first change", () => {
      expect(press(["."]).commands).toEqual([]);
    });

    it("drops a change that ended in insert mode instead of re-deleting", () => {
      const changed = press(["c", "w"]);
      expect(changed.state.mode).toBe("insert");
      const after = press(["<Esc>", "."], changed.state, changed.persistent);
      expect(after.commands).toEqual([{ type: "escapeInsertMode" }]);
    });

    it("does not repeat a yank", () => {
      const yanked = press(["y", "y"]);
      expect(yanked.persistent.lastChange).toBeNull();
    });
  });

  describe("keys vim does not own", () => {
    it("swallows unbound normal keys so they never reach the prompt", () => {
      for (const key of ["/", ":", "q", "?", "!", "n"]) {
        const outcome = transitionVim(
          NORMAL,
          INITIAL_VIM_PERSISTENT_STATE,
          charKey(key),
        );
        expect(outcome.handled, key).toBe(true);
        expect(outcome.commands, key).toEqual([]);
        expect(outcome.state.mode, key).toBe("normal");
      }
    });

    it("hands arrows and Enter back to the composer", () => {
      expect(
        transitionVim(NORMAL, INITIAL_VIM_PERSISTENT_STATE, ARROW_UP).handled,
      ).toBe(false);
      expect(
        transitionVim(NORMAL, INITIAL_VIM_PERSISTENT_STATE, {
          ...charKey("\r"),
          name: "return",
          insertable: false,
        }).handled,
      ).toBe(false);
    });

    it("inserts a character the terminal delivers whole and switches to insert", () => {
      const ime: VimKey = {
        name: "",
        sequence: "中",
        ctrl: false,
        alt: false,
        shift: false,
        insertable: true,
      };
      const outcome = transitionVim(NORMAL, INITIAL_VIM_PERSISTENT_STATE, ime);
      expect(outcome.handled).toBe(false);
      expect(outcome.state.mode).toBe("insert");
    });

    it("treats a bracket paste as text, not as commands", () => {
      const paste: VimKey = {
        name: "paste",
        sequence: "dd",
        ctrl: false,
        alt: false,
        shift: false,
        insertable: true,
      };
      const outcome = transitionVim(
        NORMAL,
        INITIAL_VIM_PERSISTENT_STATE,
        paste,
      );
      expect(outcome.handled).toBe(false);
      expect(outcome.state.mode).toBe("insert");
      expect(outcome.commands).toEqual([]);
    });

    it("leaves modified keys to the global handlers", () => {
      const ctrlC: VimKey = { ...ESC, ctrl: true, name: "c" };
      expect(
        transitionVim(NORMAL, INITIAL_VIM_PERSISTENT_STATE, ctrlC).handled,
      ).toBe(false);
    });
  });
});
