// 文本缓冲 vim 行动作测试：join/indent/dedent 与撤销。
// 来源：extensions/cli/src/ui/components/text-buffer.vim.test.ts
package components

import (
	"reflect"
	"testing"
)

func vimTestState(lines []string, cursorRow, cursorCol int) TextBufferState {
	visualLines := append([]string(nil), lines...)
	logicalToVisual := make([][][2]int, len(lines))
	visualToLogical := make([][2]int, len(lines))
	transformedToLogical := make([][]int, len(lines))
	visualToTransformed := make([]int, len(lines))
	for index, line := range lines {
		logicalToVisual[index] = [][2]int{{index, 0}}
		visualToLogical[index] = [2]int{index, 0}
		transformedToLogical[index] = make([]int, len([]rune(line)))
		for i := range transformedToLogical[index] {
			transformedToLogical[index][i] = i
		}
		visualToTransformed[index] = 0
	}
	return TextBufferState{
		Lines:                 lines,
		CursorRow:             cursorRow,
		CursorCol:             cursorCol,
		TransformationsByLine: CalculateTransformations(lines),
		PreferredCol:          nil,
		UndoStack:             nil,
		RedoStack:             nil,
		Clipboard:             nil,
		SelectionAnchor:       nil,
		ViewportWidth:         80,
		ViewportHeight:        10,
		VisualLayout: VisualLayout{
			VisualLines:              visualLines,
			LogicalToVisualMap:       logicalToVisual,
			VisualToLogicalMap:       visualToLogical,
			TransformedToLogicalMaps: transformedToLogical,
			VisualToTransformedMap:   visualToTransformed,
		},
		PastedContent: map[string]string{},
		ExpandedPaste: nil,
		YankRegister:  nil,
	}
}

func countAction(actionType string, count int) TextBufferAction {
	return TextBufferAction{Type: actionType, Count: count}
}

func TestVimJoinLines(t *testing.T) {
	next := TextBufferReducer(vimTestState([]string{"foo", "  bar"}, 0, 1), countAction("vim_join_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"foo bar"}) {
		t.Fatalf("lines = %v", next.Lines)
	}
	if next.CursorRow != 0 || next.CursorCol != 3 {
		t.Fatalf("cursor = (%d,%d), want (0,3)", next.CursorRow, next.CursorCol)
	}

	next = TextBufferReducer(vimTestState([]string{"foo", ""}, 0, 0), countAction("vim_join_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"foo"}) {
		t.Fatalf("lines = %v", next.Lines)
	}
	next = TextBufferReducer(vimTestState([]string{"", "bar"}, 0, 0), countAction("vim_join_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"bar"}) {
		t.Fatalf("lines = %v", next.Lines)
	}

	next = TextBufferReducer(vimTestState([]string{"a", "  b", "c", "d"}, 0, 0), countAction("vim_join_lines", 2))
	if !reflect.DeepEqual(next.Lines, []string{"a b c", "d"}) {
		t.Fatalf("lines = %v", next.Lines)
	}

	state := vimTestState([]string{"only"}, 0, 0)
	next = TextBufferReducer(state, countAction("vim_join_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"only"}) || len(next.UndoStack) != 0 {
		t.Fatalf("last line join changed: lines=%v undo=%d", next.Lines, len(next.UndoStack))
	}

	joined := TextBufferReducer(vimTestState([]string{"foo", "bar"}, 0, 0), countAction("vim_join_lines", 1))
	if !reflect.DeepEqual(joined.Lines, []string{"foo bar"}) {
		t.Fatalf("joined = %v", joined.Lines)
	}
	undone := TextBufferReducer(joined, TextBufferAction{Type: "undo"})
	if !reflect.DeepEqual(undone.Lines, []string{"foo", "bar"}) {
		t.Fatalf("undone = %v", undone.Lines)
	}
}

func TestVimIndentDedentLines(t *testing.T) {
	next := TextBufferReducer(vimTestState([]string{"foo", "bar"}, 0, 2), countAction("vim_indent_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"  foo", "bar"}) {
		t.Fatalf("lines = %v", next.Lines)
	}
	if next.CursorCol != 4 {
		t.Fatalf("cursorCol = %d, want 4", next.CursorCol)
	}

	next = TextBufferReducer(vimTestState([]string{"foo", "", "bar", "baz"}, 0, 0), countAction("vim_indent_lines", 3))
	if !reflect.DeepEqual(next.Lines, []string{"  foo", "", "  bar", "baz"}) {
		t.Fatalf("lines = %v", next.Lines)
	}

	next = TextBufferReducer(vimTestState([]string{"    foo", " bar"}, 0, 0), countAction("vim_dedent_lines", 2))
	if !reflect.DeepEqual(next.Lines, []string{"  foo", "bar"}) {
		t.Fatalf("lines = %v", next.Lines)
	}

	next = TextBufferReducer(vimTestState([]string{"    foo"}, 0, 5), countAction("vim_dedent_lines", 1))
	if next.CursorCol != 3 {
		t.Fatalf("cursorCol = %d, want 3", next.CursorCol)
	}

	next = TextBufferReducer(vimTestState([]string{"foo"}, 0, 1), countAction("vim_dedent_lines", 1))
	if !reflect.DeepEqual(next.Lines, []string{"foo"}) || next.CursorCol != 1 {
		t.Fatalf("unindented changed: lines=%v col=%d", next.Lines, next.CursorCol)
	}
}
