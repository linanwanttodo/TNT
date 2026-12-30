// 文件用途：next-edit 模板辅助：把光标 token 与可编辑区起止 token 插入到文件行里。
// 来源：core/nextEdit/templating/utils.ts
package templating

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

// InsertCursorToken 在光标所在行的指定字符偏移处插入 cursorToken；越界时原样返回。
// 与 TS 一致，会就地改写传入的 lines。
func InsertCursorToken(lines []string, cursorPos core.Position, cursorToken string) []string {
	if cursorPos.Line < 0 || cursorPos.Line >= len(lines) {
		return lines
	}

	line := lines[cursorPos.Line]
	runes := []rune(line)
	charPos := cursorPos.Character
	if charPos < 0 {
		charPos = 0
	}
	if charPos > len(runes) {
		charPos = len(runes)
	}
	lines[cursorPos.Line] = string(runes[:charPos]) + cursorToken + string(runes[charPos:])
	return lines
}

// InsertEditableRegionTokensWithStaticRange 用可编辑区起止 token 包住指定行区间；
// start/end 为 nil 时按默认上下边距从光标行推导。
func InsertEditableRegionTokensWithStaticRange(
	lines []string,
	cursorPos core.Position,
	editableRegionStart *int,
	editableRegionEnd *int,
) []string {
	if cursorPos.Line < 0 || cursorPos.Line >= len(lines) {
		return lines
	}

	start := 0
	if editableRegionStart != nil {
		start = *editableRegionStart
	} else {
		start = cursorPos.Line - nextedit.NextEditEditableRegionTopMargin
		if start < 0 {
			start = 0
		}
	}
	end := 0
	if editableRegionEnd != nil {
		end = *editableRegionEnd
	} else {
		end = cursorPos.Line + nextedit.NextEditEditableRegionBottomMargin
		if end > len(lines)-1 {
			end = len(lines) - 1
		}
	}

	start = clampIndex(start, len(lines))
	end = clampIndex(end, len(lines))

	instrumented := make([]string, 0, len(lines)+2)
	instrumented = append(instrumented, lines[:start]...)
	instrumented = append(instrumented, nextedit.InstinctEditableRegionStartToken)
	if start <= end {
		instrumented = append(instrumented, lines[start:end+1]...)
	}
	instrumented = append(instrumented, nextedit.InstinctEditableRegionEndToken)
	instrumented = append(instrumented, lines[end+1:]...)
	return instrumented
}

// clampIndex 把切片下标限制在 [0, length]，对应 JS slice 对越界下标的截断行为。
func clampIndex(index, length int) int {
	if index < 0 {
		return 0
	}
	if index > length {
		return length
	}
	return index
}

// joinLines 用换行拼接行切片。
func joinLines(lines []string) string {
	return strings.Join(lines, "\n")
}
