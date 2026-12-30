// Composer 选区运算：在文本缓冲的视觉网格上比较、夹取、提取选区与词边界。
// `row` 是绝对视觉行，`col` 是该行的码点索引。
//
// 来源：extensions/cli/src/ui/selection/composerSelection.ts
package selection

import (
	"unicode"

	"github.com/mattn/go-runewidth"
)

// VisualPoint 是视觉网格上的一个点。
type VisualPoint struct {
	Row int
	Col int
}

// ComposerSelectionRange 是锚点到焦点的选区。
type ComposerSelectionRange struct {
	Anchor VisualPoint
	Focus  VisualPoint
}

// VisualLineSelection 是一行内被选中的码点区间。
type VisualLineSelection struct {
	Start int
	End   int
}

// CompareVisualPoints 按先上下再左右比较两个视觉点。
func CompareVisualPoints(a, b VisualPoint) int {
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

// OrderVisualPoints 返回同一对点，较早的在前。
func OrderVisualPoints(a, b VisualPoint) (start, end VisualPoint) {
	if CompareVisualPoints(a, b) <= 0 {
		return a, b
	}
	return b, a
}

// IsCollapsedSelection 报告选区是否为空（锚点与焦点相同）。
func IsCollapsedSelection(selection ComposerSelectionRange) bool {
	return CompareVisualPoints(selection.Anchor, selection.Focus) == 0
}

func codePointLen(s string) int {
	return len([]rune(s))
}

func codePointSlice(s string, start, end int) string {
	runes := []rune(s)
	if start < 0 {
		start = 0
	}
	if end > len(runes) {
		end = len(runes)
	}
	if start >= end {
		return ""
	}
	return string(runes[start:end])
}

// charWidth 返回单个码点的终端宽度；控制字符按 1 计（与 TS 的 Math.max(1, …) 对齐）。
func charWidth(r rune) int {
	w := runewidth.RuneWidth(r)
	if w < 1 {
		return 1
	}
	return w
}

// ClampVisualPoint 把视觉点夹到实际存在的文本上。
func ClampVisualPoint(point VisualPoint, visualLines []string) VisualPoint {
	if len(visualLines) == 0 {
		return VisualPoint{Row: 0, Col: 0}
	}
	row := point.Row
	if row > len(visualLines)-1 {
		row = len(visualLines) - 1
	}
	if row < 0 {
		row = 0
	}
	line := visualLines[row]
	col := point.Col
	if col < 0 {
		col = 0
	}
	if length := codePointLen(line); col > length {
		col = length
	}
	return VisualPoint{Row: row, Col: col}
}

// VisualColFromX 把视觉行内的单元格列换算成码点索引。
func VisualColFromX(line string, x int) int {
	if x <= 0 {
		return 0
	}
	chars := []rune(line)
	cell := 0
	for index, ch := range chars {
		width := charWidth(ch)
		if x < cell+width {
			if width > 1 && x >= cell+width/2 {
				return index + 1
			}
			return index
		}
		cell += width
	}
	return len(chars)
}

// SelectionOnVisualLine 返回一行内被选中的切片；该行未被选中时为 nil。
func SelectionOnVisualLine(selection *ComposerSelectionRange, row int, line string) *VisualLineSelection {
	if selection == nil || IsCollapsedSelection(*selection) {
		return nil
	}
	start, end := OrderVisualPoints(selection.Anchor, selection.Focus)
	if row < start.Row || row > end.Row {
		return nil
	}
	length := codePointLen(line)
	from := 0
	if row == start.Row {
		from = minInt(start.Col, length)
	}
	to := length
	if row == end.Row {
		to = minInt(end.Col, length)
	}
	if to <= from {
		return nil
	}
	return &VisualLineSelection{Start: from, End: to}
}

// SelectedVisualText 返回两个视觉点之间的文本。折行属于同一逻辑行，
// 拼接时不加换行；不同逻辑行保留换行。
func SelectedVisualText(selection *ComposerSelectionRange, visualLines []string, visualToLogicalMap [][2]int) string {
	if selection == nil || IsCollapsedSelection(*selection) {
		return ""
	}
	start, end := OrderVisualPoints(selection.Anchor, selection.Focus)
	var text string
	for row := start.Row; row <= end.Row; row++ {
		line := ""
		if row >= 0 && row < len(visualLines) {
			line = visualLines[row]
		}
		length := codePointLen(line)
		// 严格位于两端之间的行整行取出；边界行只贡献锚点列到行尾（或行首到焦点列），
		// 即使这段为空也要按边界处理。
		from := 0
		if row == start.Row {
			from = minInt(start.Col, length)
		}
		to := length
		if row == end.Row {
			to = minInt(end.Col, length)
		}
		if row > start.Row {
			// 映射表缺失的行视为独立逻辑行，与 TS 的 `?.[0] !== undefined` 语义一致。
			sameLogical := false
			if row >= 0 && row < len(visualToLogicalMap) && row-1 >= 0 && row-1 < len(visualToLogicalMap) {
				sameLogical = visualToLogicalMap[row][0] == visualToLogicalMap[row-1][0]
			}
			if !sameLogical {
				text += "\n"
			}
		}
		if to > from {
			text += codePointSlice(line, from, to)
		}
	}
	return text
}

// WordRangeInLine 是双击取词的边界：连续的词字符或连续的非空白字符。
func WordRangeInLine(line string, col int) VisualLineSelection {
	chars := []rune(line)
	if len(chars) == 0 {
		return VisualLineSelection{Start: 0, End: 0}
	}
	at := col
	if at > len(chars)-1 {
		at = len(chars) - 1
	}
	if at < 0 {
		at = 0
	}
	kind := func(ch rune) int {
		if unicode.IsSpace(ch) {
			return 0
		}
		if unicode.IsLetter(ch) || unicode.IsNumber(ch) || ch == '_' {
			return 1
		}
		return 2
	}
	target := kind(chars[at])
	start := at
	end := at + 1
	for start > 0 && kind(chars[start-1]) == target {
		start--
	}
	for end < len(chars) && kind(chars[end]) == target {
		end++
	}
	return VisualLineSelection{Start: start, End: end}
}

// VisualMovedBeyondClickThreshold 报告指针是否离开按下点；任何位移都算拖动而非点击。
// 与 cells.go 的 MovedBeyondClickThreshold 同义，但作用于视觉点，避免同名重载冲突。
func VisualMovedBeyondClickThreshold(press, pointer VisualPoint) bool {
	cellMoved := press.Row != pointer.Row || press.Col != pointer.Col
	return cellMoved
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
