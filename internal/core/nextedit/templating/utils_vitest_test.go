// 文件用途：模板辅助函数（光标 token 与可编辑区 token 插入）的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/templating/utils.vitest.ts
package templating

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

func TestInsertCursorToken(t *testing.T) {
	base := func() []string { return []string{"line one", "line two", "line three"} }

	cases := []struct {
		name      string
		cursorPos core.Position
		token     string
		want      []string
	}{
		{
			name:      "should insert cursor token at the specified position",
			cursorPos: core.Position{Line: 1, Character: 5},
			token:     "|CURSOR|",
			want:      []string{"line one", "line |CURSOR|two", "line three"},
		},
		{
			name:      "should handle cursor at the beginning of a line",
			cursorPos: core.Position{Line: 1, Character: 0},
			token:     "|CURSOR|",
			want:      []string{"line one", "|CURSOR|line two", "line three"},
		},
		{
			name:      "should handle cursor at the end of a line",
			cursorPos: core.Position{Line: 1, Character: 8},
			token:     "|CURSOR|",
			want:      []string{"line one", "line two|CURSOR|", "line three"},
		},
		{
			name:      "should not modify lines if cursor position is out of bounds (negative line)",
			cursorPos: core.Position{Line: -1, Character: 5},
			token:     "|CURSOR|",
			want:      base(),
		},
		{
			name:      "should not modify lines if cursor position is out of bounds (line too large)",
			cursorPos: core.Position{Line: 3, Character: 5},
			token:     "|CURSOR|",
			want:      base(),
		},
		{
			name:      "should cap the character position to the line length if it exceeds it",
			cursorPos: core.Position{Line: 1, Character: 100},
			token:     "|CURSOR|",
			want:      []string{"line one", "line two|CURSOR|", "line three"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := InsertCursorToken(base(), tc.cursorPos, tc.token)
			if !reflect.DeepEqual(result, tc.want) {
				t.Fatalf("got %v, want %v", result, tc.want)
			}
		})
	}
}

func TestInsertEditableRegionTokensWithStaticRange(t *testing.T) {
	t.Run("should insert editable region tokens with default margins", func(t *testing.T) {
		lines := []string{"line 0", "line 1", "line 2", "line 3", "line 4"}
		cursorPos := core.Position{Line: 2, Character: 3}

		result := InsertEditableRegionTokensWithStaticRange(lines, cursorPos, nil, nil)

		expectedStart := 2 - nextedit.NextEditEditableRegionTopMargin
		if expectedStart < 0 {
			expectedStart = 0
		}
		expectedEnd := 2 + nextedit.NextEditEditableRegionBottomMargin
		if expectedEnd > len(lines)-1 {
			expectedEnd = len(lines) - 1
		}
		expected := append([]string{}, lines[:expectedStart]...)
		expected = append(expected, nextedit.InstinctEditableRegionStartToken)
		expected = append(expected, lines[expectedStart:expectedEnd+1]...)
		expected = append(expected, nextedit.InstinctEditableRegionEndToken)
		expected = append(expected, lines[expectedEnd+1:]...)

		if !reflect.DeepEqual(result, expected) {
			t.Fatalf("got %v, want %v", result, expected)
		}
	})

	t.Run("should insert editable region tokens with explicit range", func(t *testing.T) {
		lines := []string{"line 0", "line 1", "line 2", "line 3", "line 4"}
		cursorPos := core.Position{Line: 2, Character: 3}
		start, end := 1, 3

		result := InsertEditableRegionTokensWithStaticRange(lines, cursorPos, &start, &end)

		expected := []string{
			"line 0",
			nextedit.InstinctEditableRegionStartToken,
			"line 1",
			"line 2",
			"line 3",
			nextedit.InstinctEditableRegionEndToken,
			"line 4",
		}
		if !reflect.DeepEqual(result, expected) {
			t.Fatalf("got %v, want %v", result, expected)
		}
	})

	t.Run("should not modify lines if cursor position is out of bounds", func(t *testing.T) {
		lines := []string{"line 0", "line 1", "line 2"}
		cursorPos := core.Position{Line: 5, Character: 3}

		result := InsertEditableRegionTokensWithStaticRange(lines, cursorPos, nil, nil)
		if !reflect.DeepEqual(result, lines) {
			t.Fatalf("got %v, want %v", result, lines)
		}
	})
}
