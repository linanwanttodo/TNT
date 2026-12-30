// Package selection 提供 TUI 文本选择的坐标与操作运算。
//
// Selection coordinates for the transcript:
// A cell names a terminal cell inside the conversation *content*: `row` counts
// rows from the top of the transcript, not from the top of the screen, so the
// range a drag built stays on the text it was drawn over when the view
// scrolls, and a drag that starts on one page and ends on another is one
// continuous range instead of two screenfuls. `col` is a 0-based cell column,
// with a wide character counting for the two cells it occupies.
//
// 来源：extensions/cli/src/ui/selection/cells.ts
package selection

import "math"

// Cell 是终端内容里的一个单元格坐标。
type Cell struct {
	Row float64
	Col float64
}

// CellBounds 是范围允许触及的内容边界。
type CellBounds struct {
	// Rows 是范围可触及的内容行数。
	Rows float64
	// Columns 是 transcript 的宽度（单元格计）。
	Columns float64
}

// CellMove 是键盘扩展的一步移动方向。
type CellMove string

const (
	MoveLeft      CellMove = "left"
	MoveRight     CellMove = "right"
	MoveUp        CellMove = "up"
	MoveDown      CellMove = "down"
	MoveLineStart CellMove = "lineStart"
	MoveLineEnd   CellMove = "lineEnd"
)

// CompareCells 按阅读顺序（先上下再左右）比较两个单元格。
func CompareCells(a, b Cell) int {
	if a.Row != b.Row {
		if a.Row < b.Row {
			return -1
		}
		return 1
	}
	if a.Col != b.Col {
		if a.Col < b.Col {
			return -1
		}
		return 1
	}
	return 0
}

// OrderCells 返回同一对单元格，较早的在前。
func OrderCells(a, b Cell) (start, end Cell) {
	if CompareCells(a, b) <= 0 {
		return a, b
	}
	return b, a
}

// IsCollapsed 报告两个单元格是否相同（点击而非拖选）。
func IsCollapsed(a, b Cell) bool {
	return CompareCells(a, b) == 0
}

// MovedBeyondClickThreshold 报告指针是否已离开按下时的单元格；没有移动就仍是点击。
func MovedBeyondClickThreshold(a, b Cell) bool {
	return a.Row != b.Row || a.Col != b.Col
}

// ClampCell 把单元格夹进内容边界内。
func ClampCell(cell Cell, bounds CellBounds) Cell {
	maxRow := math.Max(0, bounds.Rows-1)
	maxCol := math.Max(0, bounds.Columns-1)
	// TS 的 Math.round 对 .5 向正无穷取整，这里保持同样的取整方向。
	round := func(v float64) float64 { return math.Floor(v + 0.5) }
	return Cell{
		Row: math.Min(maxRow, math.Max(0, round(cell.Row))),
		Col: math.Min(maxCol, math.Max(0, round(cell.Col))),
	}
}

// MoveCell 执行键盘扩展的一步移动。垂直移动保持列，以便选区沿文本直下；
// 水平移动在边缘饱和而不是折到下一行：折行不是换行，换行等于选中读者没经过的文字。
func MoveCell(cell Cell, move CellMove, bounds CellBounds) Cell {
	maxRow := math.Max(0, bounds.Rows-1)
	maxCol := math.Max(0, bounds.Columns-1)
	row := math.Min(maxRow, math.Max(0, cell.Row))
	col := math.Min(maxCol, math.Max(0, cell.Col))

	switch move {
	case MoveUp:
		return Cell{Row: math.Max(0, row-1), Col: col}
	case MoveDown:
		return Cell{Row: math.Min(maxRow, row+1), Col: col}
	case MoveLeft:
		return Cell{Row: row, Col: math.Max(0, col-1)}
	case MoveRight:
		return Cell{Row: row, Col: math.Min(maxCol, col+1)}
	case MoveLineStart:
		return Cell{Row: row, Col: 0}
	case MoveLineEnd:
		return Cell{Row: row, Col: maxCol}
	}
	return Cell{Row: row, Col: col}
}

// SpanRows 返回范围覆盖的内容行（含两端）。
func SpanRows(a, b Cell) (start, end float64) {
	first, last := OrderCells(a, b)
	return first.Row, last.Row
}
