// vim 模式转移表的测试，逐条对应 TS 的 transition.test.ts。
//
// 来源：extensions/cli/src/ui/vim/transition.test.ts
package vim

import (
	"reflect"
	"testing"
)

// charKey 是 composer 解析器交过来的可打印键。
func charKey(char string) VimKey {
	return VimKey{Name: char, Sequence: char, Insertable: true}
}

var escKey = VimKey{Name: "escape", Sequence: "\u001b"}

var arrowUpKey = VimKey{Name: "up", Sequence: "\u001b[A"}

func keyOf(token string) VimKey {
	if token == "<Esc>" {
		return escKey
	}
	return charKey(token)
}

var normalIdle = VimState{Mode: VimModeNormal, Command: VimCommandState{Type: "idle"}}

type run struct {
	state      VimState
	persistent VimPersistentState
	commands   []VimCommand
	handled    bool
}

func press(tokens []string, from VimState, persistent VimPersistentState) run {
	state := from
	carried := persistent
	commands := []VimCommand{}
	handled := false
	for _, token := range tokens {
		outcome := TransitionVim(state, carried, keyOf(token))
		state = outcome.State
		carried = outcome.Persistent
		commands = append(commands, outcome.Commands...)
		handled = outcome.Handled
	}
	return run{state: state, persistent: carried, commands: commands, handled: handled}
}

func pressFromNormal(tokens []string) run {
	return press(tokens, normalIdle, InitialVimPersistentState)
}

func commandsOf(tokens []string) []VimCommand {
	return pressFromNormal(tokens).commands
}

func wantCommands(t *testing.T, got, want []VimCommand) {
	t.Helper()
	if got == nil {
		got = []VimCommand{}
	}
	if want == nil {
		want = []VimCommand{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands = %#v, want %#v", got, want)
	}
}

func TestVimModeTransitions(t *testing.T) {
	t.Run("insert mode", func(t *testing.T) {
		t.Run("answers nothing but Escape, so typing stays byte for byte", func(t *testing.T) {
			for _, key := range []string{"d", "j", "0", "/", ":", "1", "~"} {
				outcome := TransitionVim(InitialVimState, InitialVimPersistentState, charKey(key))
				if outcome.Handled {
					t.Fatalf("key %q was handled", key)
				}
			}
		})

		t.Run("leaves on Escape with the cursor step vim takes", func(t *testing.T) {
			outcome := TransitionVim(InitialVimState, InitialVimPersistentState, escKey)
			if !outcome.Handled {
				t.Fatal("Escape was not handled")
			}
			if outcome.State.Mode != VimModeNormal {
				t.Fatalf("mode = %q, want normal", outcome.State.Mode)
			}
			wantCommands(t, outcome.Commands, []VimCommand{{Type: "escapeInsertMode"}})
		})

		t.Run("carries the last find into normal mode", func(t *testing.T) {
			persistent := VimPersistentState{LastFind: &VimLastFind{Find: VimFindForward, Char: "x"}}
			outcome := TransitionVim(InitialVimState, persistent, escKey)
			if outcome.Persistent.LastFind == nil || *outcome.Persistent.LastFind != (VimLastFind{Find: VimFindForward, Char: "x"}) {
				t.Fatalf("lastFind = %#v", outcome.Persistent.LastFind)
			}
		})
	})

	t.Run("counts", func(t *testing.T) {
		t.Run("defaults to one and prefixes any motion or edit", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"h"}), []VimCommand{{Type: "moveLeft", Count: 1}})
			wantCommands(t, commandsOf([]string{"5", "h"}), []VimCommand{{Type: "moveLeft", Count: 5}})
			wantCommands(t, commandsOf([]string{"1", "0", "j"}), []VimCommand{{Type: "moveDown", Count: 10}})
			wantCommands(t, commandsOf([]string{"3", "x"}), []VimCommand{{Type: "deleteChar", Count: 3}})
		})

		t.Run("multiplies an operator count by a motion count like vim", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"2", "d", "3", "w"}), []VimCommand{{Type: "deleteWordForward", Count: 6}})
			wantCommands(t, commandsOf([]string{"2", "3", "d", "d"}), []VimCommand{{Type: "deleteLine", Count: 23}})
		})

		t.Run("keeps a leading zero as the line-start motion", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"0"}), []VimCommand{{Type: "moveToLineStart"}})
			wantCommands(t, commandsOf([]string{"1", "0", "l"}), []VimCommand{{Type: "moveRight", Count: 10}})
		})
	})

	t.Run("motions", func(t *testing.T) {
		t.Run("moves by character, word and line", func(t *testing.T) {
			cases := []struct {
				tokens []string
				want   []VimCommand
			}{
				{[]string{"l"}, []VimCommand{{Type: "moveRight", Count: 1}}},
				{[]string{"k"}, []VimCommand{{Type: "moveUp", Count: 1}}},
				{[]string{"w"}, []VimCommand{{Type: "moveWordForward", Count: 1}}},
				{[]string{"b"}, []VimCommand{{Type: "moveWordBackward", Count: 1}}},
				{[]string{"e"}, []VimCommand{{Type: "moveWordEnd", Count: 1}}},
				{[]string{"W"}, []VimCommand{{Type: "moveBigWordForward", Count: 1}}},
				{[]string{"B"}, []VimCommand{{Type: "moveBigWordBackward", Count: 1}}},
				{[]string{"E"}, []VimCommand{{Type: "moveBigWordEnd", Count: 1}}},
				{[]string{"^"}, []VimCommand{{Type: "moveToFirstNonWhitespace"}}},
				{[]string{"$"}, []VimCommand{{Type: "moveToLineEnd"}}},
				{[]string{"g", "g"}, []VimCommand{{Type: "moveToFirstLine"}}},
				{[]string{"G"}, []VimCommand{{Type: "moveToLastLine"}}},
				{[]string{"7", "G"}, []VimCommand{{Type: "moveToLine", Line: 7}}},
				{[]string{"5", "g", "g"}, []VimCommand{{Type: "moveToLine", Line: 5}}},
			}
			for _, tc := range cases {
				wantCommands(t, commandsOf(tc.tokens), tc.want)
			}
		})

		t.Run("finds a character forward and back, and repeats with ; and ,", func(t *testing.T) {
			found := pressFromNormal([]string{"f", "x"})
			wantCommands(t, found.commands, []VimCommand{{Type: "findChar", Direction: "forward", Char: "x", Count: 1, Till: false}})
			if found.persistent.LastFind == nil || *found.persistent.LastFind != (VimLastFind{Find: VimFindForward, Char: "x"}) {
				t.Fatalf("lastFind = %#v", found.persistent.LastFind)
			}

			till := press([]string{"2", "t", ";"}, found.state, found.persistent)
			wantCommands(t, till.commands, []VimCommand{{Type: "findChar", Direction: "forward", Char: ";", Count: 2, Till: true}})

			repeat := press([]string{";"}, found.state, found.persistent)
			wantCommands(t, repeat.commands, []VimCommand{{Type: "findChar", Direction: "forward", Char: "x", Count: 1, Till: false}})

			reverse := press([]string{","}, found.state, found.persistent)
			wantCommands(t, reverse.commands, []VimCommand{{Type: "findChar", Direction: "backward", Char: "x", Count: 1, Till: false}})
		})

		t.Run("does nothing on ; with no previous find", func(t *testing.T) {
			wantCommands(t, pressFromNormal([]string{";"}).commands, nil)
		})
	})

	t.Run("single-key edits", func(t *testing.T) {
		t.Run("deletes, backs up, replaces and toggles case", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"x"}), []VimCommand{{Type: "deleteChar", Count: 1}})
			wantCommands(t, commandsOf([]string{"X"}), []VimCommand{{Type: "deleteCharBefore", Count: 1}})
			wantCommands(t, commandsOf([]string{"~"}), []VimCommand{{Type: "toggleCase", Count: 1}})
			wantCommands(t, commandsOf([]string{"r", "z"}), []VimCommand{{Type: "replaceChar", Char: "z", Count: 1}})
			wantCommands(t, commandsOf([]string{"4", "r", "-"}), []VimCommand{{Type: "replaceChar", Char: "-", Count: 4}})
		})

		t.Run("joins, indents and dedents the newly added actions", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"J"}), []VimCommand{{Type: "joinLines", Count: 1}})
			wantCommands(t, commandsOf([]string{"3", "J"}), []VimCommand{{Type: "joinLines", Count: 3}})
			wantCommands(t, commandsOf([]string{">"}), []VimCommand{{Type: "indentLines", Count: 1}})
			wantCommands(t, commandsOf([]string{">", ">"}), []VimCommand{{Type: "indentLines", Count: 1}, {Type: "indentLines", Count: 1}})
			wantCommands(t, commandsOf([]string{"<"}), []VimCommand{{Type: "dedentLines", Count: 1}})
			// TS 断言 4> 有定义即可。
			if commandsOf([]string{"4", ">"}) == nil {
				t.Fatal("4> produced no commands")
			}
		})

		t.Run("pastes on both sides of the caret", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"p"}), []VimCommand{{Type: "pasteAfter", Count: 1}})
			wantCommands(t, commandsOf([]string{"3", "P"}), []VimCommand{{Type: "pasteBefore", Count: 3}})
		})

		t.Run("undoes with u and never claims Ctrl+R", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"u"}), []VimCommand{{Type: "undo"}})
			redoKey := charKey("r")
			redoKey.Ctrl = true
			redoKey.Insertable = false
			redo := TransitionVim(normalIdle, InitialVimPersistentState, redoKey)
			if redo.Handled {
				t.Fatal("Ctrl+R was handled")
			}
		})
	})

	t.Run("operators", func(t *testing.T) {
		t.Run("applies d, c and y to word motions", func(t *testing.T) {
			cases := []struct {
				tokens []string
				want   []VimCommand
			}{
				{[]string{"d", "w"}, []VimCommand{{Type: "deleteWordForward", Count: 1}}},
				{[]string{"d", "W"}, []VimCommand{{Type: "deleteBigWordForward", Count: 1}}},
				{[]string{"d", "b"}, []VimCommand{{Type: "deleteWordBackward", Count: 1}}},
				{[]string{"d", "B"}, []VimCommand{{Type: "deleteBigWordBackward", Count: 1}}},
				{[]string{"d", "e"}, []VimCommand{{Type: "deleteWordEnd", Count: 1}}},
				{[]string{"d", "E"}, []VimCommand{{Type: "deleteBigWordEnd", Count: 1}}},
				{[]string{"y", "w"}, []VimCommand{{Type: "yankWordForward", Count: 1}}},
				{[]string{"y", "W"}, []VimCommand{{Type: "yankBigWordForward", Count: 1}}},
				{[]string{"y", "e"}, []VimCommand{{Type: "yankWordEnd", Count: 1}}},
				{[]string{"y", "E"}, []VimCommand{{Type: "yankBigWordEnd", Count: 1}}},
				{[]string{"y", "$"}, []VimCommand{{Type: "yankToEndOfLine", Count: 1}}},
			}
			for _, tc := range cases {
				wantCommands(t, commandsOf(tc.tokens), tc.want)
			}
		})

		t.Run("applies the doubled form to whole lines", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"d", "d"}), []VimCommand{{Type: "deleteLine", Count: 1}})
			wantCommands(t, commandsOf([]string{"3", "d", "d"}), []VimCommand{{Type: "deleteLine", Count: 3}})
			wantCommands(t, commandsOf([]string{"2", "y", "y"}), []VimCommand{{Type: "yankLine", Count: 2}})
		})

		t.Run("changes what it deletes and leaves the composer in insert mode", func(t *testing.T) {
			changed := pressFromNormal([]string{"c", "w"})
			wantCommands(t, changed.commands, []VimCommand{{Type: "changeWordForward", Count: 1}})
			if changed.state.Mode != VimModeInsert {
				t.Fatalf("mode = %q, want insert", changed.state.Mode)
			}

			wantCommands(t, commandsOf([]string{"c", "c"}), []VimCommand{{Type: "changeLine", Count: 1}})
			wantCommands(t, commandsOf([]string{"c", "$"}), []VimCommand{{Type: "changeToEndOfLine", Count: 1}})
			wantCommands(t, commandsOf([]string{"c", "0"}), []VimCommand{{Type: "changeToStartOfLine"}})
			wantCommands(t, commandsOf([]string{"c", "^"}), []VimCommand{{Type: "changeToFirstNonWhitespace"}})
			wantCommands(t, commandsOf([]string{"c", "j"}), []VimCommand{{Type: "changeMovement", Movement: "j", Count: 1}})
		})

		t.Run("reaches the start or end of the buffer", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"d", "g", "g"}), []VimCommand{{Type: "deleteToFirstLine", Count: 0}})
			wantCommands(t, commandsOf([]string{"3", "d", "g", "g"}), []VimCommand{{Type: "deleteToFirstLine", Count: 3}})
			wantCommands(t, commandsOf([]string{"d", "G"}), []VimCommand{{Type: "deleteToLastLine", Count: 0}})
			wantCommands(t, commandsOf([]string{"d", "$"}), []VimCommand{{Type: "deleteToEndOfLine", Count: 1}})
			wantCommands(t, commandsOf([]string{"d", "0"}), []VimCommand{{Type: "deleteToStartOfLine"}})
			wantCommands(t, commandsOf([]string{"d", "^"}), []VimCommand{{Type: "deleteToFirstNonWhitespace"}})
		})

		t.Run("deletes up to a character, forward and backward", func(t *testing.T) {
			wantCommands(t, commandsOf([]string{"d", "f", "x"}), []VimCommand{{Type: "deleteToChar", Direction: "forward", Char: "x", Count: 1, Till: false}})
			wantCommands(t, commandsOf([]string{"d", "t", "x"}), []VimCommand{{Type: "deleteToChar", Direction: "forward", Char: "x", Count: 1, Till: true}})
			wantCommands(t, commandsOf([]string{"2", "d", "F", "y"}), []VimCommand{{Type: "deleteToChar", Direction: "backward", Char: "y", Count: 2, Till: false}})
		})

		t.Run("aborts a motion the buffer has no action for", func(t *testing.T) {
			wantCommands(t, pressFromNormal([]string{"y", "b"}).commands, nil)
			state := pressFromNormal([]string{"y", "b"}).state
			if state.Command != (VimCommandState{Type: "idle"}) {
				t.Fatalf("command = %#v, want idle", state.Command)
			}
			wantCommands(t, pressFromNormal([]string{"d", "h"}).commands, nil)
		})

		t.Run("cancels a half-typed operator on Escape", func(t *testing.T) {
			cancelled := pressFromNormal([]string{"d", "<Esc>"})
			wantCommands(t, cancelled.commands, nil)
			if !reflect.DeepEqual(cancelled.state, normalIdle) {
				t.Fatalf("state = %#v, want normal idle", cancelled.state)
			}
		})
	})

	t.Run("insert entries", func(t *testing.T) {
		t.Run("enters insert mode from every entry key", func(t *testing.T) {
			entries := [][2]string{
				{"i", "insertAtCursor"},
				{"a", "appendAtCursor"},
				{"A", "appendAtLineEnd"},
				{"I", "insertAtLineStart"},
				{"o", "openLineBelow"},
				{"O", "openLineAbove"},
			}
			for _, entry := range entries {
				ran := pressFromNormal([]string{entry[0]})
				wantCommands(t, ran.commands, []VimCommand{{Type: entry[1]}})
				if ran.state.Mode != VimModeInsert {
					t.Fatalf("token %q left mode %q", entry[0], ran.state.Mode)
				}
			}
		})
	})

	t.Run("dot repeat", func(t *testing.T) {
		t.Run("replays the last change and its count", func(t *testing.T) {
			deleted := pressFromNormal([]string{"3", "d", "w"})
			repeated := press([]string{"."}, deleted.state, deleted.persistent)
			wantCommands(t, repeated.commands, []VimCommand{{Type: "deleteWordForward", Count: 3}})

			replaced := pressFromNormal([]string{"r", "-"})
			again := press([]string{"."}, replaced.state, replaced.persistent)
			wantCommands(t, again.commands, []VimCommand{{Type: "replaceChar", Char: "-", Count: 1}})
		})

		t.Run("does nothing before the first change", func(t *testing.T) {
			wantCommands(t, pressFromNormal([]string{"."}).commands, nil)
		})

		t.Run("drops a change that ended in insert mode instead of re-deleting", func(t *testing.T) {
			changed := pressFromNormal([]string{"c", "w"})
			if changed.state.Mode != VimModeInsert {
				t.Fatalf("mode = %q, want insert", changed.state.Mode)
			}
			after := press([]string{"<Esc>", "."}, changed.state, changed.persistent)
			wantCommands(t, after.commands, []VimCommand{{Type: "escapeInsertMode"}})
		})

		t.Run("does not repeat a yank", func(t *testing.T) {
			yanked := pressFromNormal([]string{"y", "y"})
			if len(yanked.persistent.LastChange) != 0 {
				t.Fatalf("lastChange = %#v, want null", yanked.persistent.LastChange)
			}
		})
	})

	t.Run("keys vim does not own", func(t *testing.T) {
		t.Run("swallows unbound normal keys so they never reach the prompt", func(t *testing.T) {
			for _, key := range []string{"/", ":", "q", "?", "!", "n"} {
				outcome := TransitionVim(normalIdle, InitialVimPersistentState, charKey(key))
				if !outcome.Handled {
					t.Fatalf("key %q not handled", key)
				}
				wantCommands(t, outcome.Commands, nil)
				if outcome.State.Mode != VimModeNormal {
					t.Fatalf("key %q left mode %q", key, outcome.State.Mode)
				}
			}
		})

		t.Run("hands arrows and Enter back to the composer", func(t *testing.T) {
			if TransitionVim(normalIdle, InitialVimPersistentState, arrowUpKey).Handled {
				t.Fatal("arrow up was handled")
			}
			enter := charKey("\r")
			enter.Name = "return"
			enter.Insertable = false
			if TransitionVim(normalIdle, InitialVimPersistentState, enter).Handled {
				t.Fatal("Enter was handled")
			}
		})

		t.Run("inserts a character the terminal delivers whole and switches to insert", func(t *testing.T) {
			ime := VimKey{Name: "", Sequence: "中", Insertable: true}
			outcome := TransitionVim(normalIdle, InitialVimPersistentState, ime)
			if outcome.Handled {
				t.Fatal("IME commit was handled")
			}
			if outcome.State.Mode != VimModeInsert {
				t.Fatalf("mode = %q, want insert", outcome.State.Mode)
			}
		})

		t.Run("treats a bracket paste as text, not as commands", func(t *testing.T) {
			paste := VimKey{Name: "paste", Sequence: "dd", Insertable: true}
			outcome := TransitionVim(normalIdle, InitialVimPersistentState, paste)
			if outcome.Handled {
				t.Fatal("paste was handled")
			}
			if outcome.State.Mode != VimModeInsert {
				t.Fatalf("mode = %q, want insert", outcome.State.Mode)
			}
			wantCommands(t, outcome.Commands, nil)
		})

		t.Run("leaves modified keys to the global handlers", func(t *testing.T) {
			ctrlC := escKey
			ctrlC.Ctrl = true
			ctrlC.Name = "c"
			if TransitionVim(normalIdle, InitialVimPersistentState, ctrlC).Handled {
				t.Fatal("Ctrl+C was handled")
			}
		})
	})
}
