// 全屏 diff 的可见窗口与 hunk 跳转运算。
//
// Where the full-screen diff is looking, as arithmetic rather than state.
//
// The viewer scrolls a window over the diff's displayable rows and can jump
// between hunks; both are index math with clamps, and a clamp that is off by one
// either hides the last row for good or scrolls into blank space. Keeping it out
// of the component is what makes that testable without a terminal.
//
// 来源：extensions/cli/src/ui/diffViewport.ts
package ui

import "math"

// DiffWindow 是可见窗口：offset 为第一行可见行，end 为最后一行的下一行。
type DiffWindow struct {
	// Offset 始终位于 0 .. max(0, total-height)。
	Offset int
	// End 最多为 total。
	End int
}

// DiffViewportLine 是 diff 行在视口运算里需要的最小形状。
type DiffViewportLine struct {
	Type string
}

// DiffWindowFor 计算给定总行数、偏移与高度下的可见窗口。
func DiffWindowFor(total, offset, height int) DiffWindow {
	safeHeight := int(math.Max(1, math.Floor(float64(height))))
	lastStart := int(math.Max(0, float64(total-safeHeight)))
	start := int(math.Min(math.Max(0, math.Floor(float64(offset))), float64(lastStart)))
	return DiffWindow{Offset: start, End: int(math.Min(float64(total), float64(start+safeHeight)))}
}

// HunkRows 返回每个 hunk 头的原始行索引（按顺序）。
func HunkRows(lines []DiffViewportLine) []int {
	rows := make([]int, 0)
	for index, line := range lines {
		if line.Type == "hunk" {
			rows = append(rows, index)
		}
	}
	return rows
}

// HunkDisplayRows 返回按视口滚动坐标（可显示行）计的 hunk 行：
// hunk 与元数据行不渲染，所以 hunk 的位置是它之前的可显示行数。
func HunkDisplayRows(lines []DiffViewportLine) []int {
	rows := make([]int, 0)
	displayable := 0
	for _, line := range lines {
		if line.Type == "hunk" {
			rows = append(rows, displayable)
		} else if line.Type != "other" {
			displayable++
		}
	}
	return rows
}

// NextHunk 返回 direction 方向上严格越过 offset 的下一个 hunk 行；
// 到头时 ok 为 false，视口据此无需重绘。
func NextHunk(rows []int, offset int, direction int) (int, bool) {
	if direction == 1 {
		for _, row := range rows {
			if row > offset {
				return row, true
			}
		}
		return 0, false
	}
	candidate := 0
	found := false
	for _, row := range rows {
		if row < offset {
			candidate = row
			found = true
		}
	}
	return candidate, found
}
