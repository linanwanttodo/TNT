// selection/cells 的单元测试，逐条对应 TS 的 cells.test.ts。
//
// 来源：extensions/cli/src/ui/selection/cells.test.ts
package selection

import "testing"

var testBounds = CellBounds{Rows: 10, Columns: 20}

func TestSelectionCells(t *testing.T) {
	t.Run("orders two cells the way the text reads", func(t *testing.T) {
		if got := CompareCells(Cell{Row: 1, Col: 5}, Cell{Row: 2, Col: 0}); got != -1 {
			t.Fatalf("compare row: got %d", got)
		}
		if got := CompareCells(Cell{Row: 2, Col: 0}, Cell{Row: 1, Col: 5}); got != 1 {
			t.Fatalf("compare row reverse: got %d", got)
		}
		if got := CompareCells(Cell{Row: 3, Col: 4}, Cell{Row: 3, Col: 4}); got != 0 {
			t.Fatalf("compare equal: got %d", got)
		}
		start, end := OrderCells(Cell{Row: 4, Col: 2}, Cell{Row: 1, Col: 9})
		if start != (Cell{Row: 1, Col: 9}) || end != (Cell{Row: 4, Col: 2}) {
			t.Fatalf("order: got %+v %+v", start, end)
		}
	})

	t.Run("tells a click apart from a range", func(t *testing.T) {
		if !IsCollapsed(Cell{Row: 0, Col: 0}, Cell{Row: 0, Col: 0}) {
			t.Fatal("same cell should be collapsed")
		}
		if IsCollapsed(Cell{Row: 0, Col: 0}, Cell{Row: 0, Col: 1}) {
			t.Fatal("different col should not be collapsed")
		}
		if IsCollapsed(Cell{Row: 0, Col: 9}, Cell{Row: 1, Col: 0}) {
			t.Fatal("different row should not be collapsed")
		}
	})

	t.Run("clamps a cell into the transcript", func(t *testing.T) {
		cases := []struct {
			in   Cell
			want Cell
		}{
			{Cell{Row: -3, Col: -1}, Cell{Row: 0, Col: 0}},
			{Cell{Row: 99, Col: 99}, Cell{Row: 9, Col: 19}},
			{Cell{Row: 2.4, Col: 7.6}, Cell{Row: 2, Col: 8}},
		}
		for _, tc := range cases {
			if got := ClampCell(tc.in, testBounds); got != tc.want {
				t.Fatalf("clamp %+v: got %+v want %+v", tc.in, got, tc.want)
			}
		}
	})

	t.Run("moves one cell at a time without wrapping rows", func(t *testing.T) {
		cases := []struct {
			in   Cell
			move CellMove
			want Cell
		}{
			{Cell{Row: 3, Col: 0}, MoveLeft, Cell{Row: 3, Col: 0}},
			{Cell{Row: 3, Col: 19}, MoveRight, Cell{Row: 3, Col: 19}},
			{Cell{Row: 0, Col: 4}, MoveUp, Cell{Row: 0, Col: 4}},
			{Cell{Row: 9, Col: 4}, MoveDown, Cell{Row: 9, Col: 4}},
			{Cell{Row: 5, Col: 7}, MoveUp, Cell{Row: 4, Col: 7}},
			{Cell{Row: 5, Col: 7}, MoveRight, Cell{Row: 5, Col: 8}},
			{Cell{Row: 5, Col: 7}, MoveLineStart, Cell{Row: 5, Col: 0}},
			{Cell{Row: 5, Col: 7}, MoveLineEnd, Cell{Row: 5, Col: 19}},
		}
		for _, tc := range cases {
			if got := MoveCell(tc.in, tc.move, testBounds); got != tc.want {
				t.Fatalf("move %+v %s: got %+v want %+v", tc.in, tc.move, got, tc.want)
			}
		}
	})

	t.Run("reports the rows a range covers", func(t *testing.T) {
		if start, end := SpanRows(Cell{Row: 2, Col: 5}, Cell{Row: 7, Col: 1}); start != 2 || end != 7 {
			t.Fatalf("forward span: got %v..%v", start, end)
		}
		if start, end := SpanRows(Cell{Row: 7, Col: 1}, Cell{Row: 2, Col: 5}); start != 2 || end != 7 {
			t.Fatalf("reverse span: got %v..%v", start, end)
		}
	})
}
