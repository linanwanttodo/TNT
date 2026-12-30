// 流式差异：把旧行数组和逐行到来的新内容合并成 Myers 风格的 DiffLine 流。
//
// 来源：core/diff/streamDiff.ts
package diff

import (
	"iter"

	"github.com/linanwanttodo/TNT/internal/core"
)

// StreamDiff 按 Myers 不变量输出差异：
//   - new + same = 新行数；old + same = 旧行数
//   - 旧行与新行各自保持顺序；同一 hunk 里旧行总在新行之前
//
// 无法匹配的新行会产出一条 new；匹配到旧行但非完美匹配时先产 old 再产 new。
func StreamDiff(oldLines []string, newLines LineStream) iter.Seq[core.DiffLine] {
	return func(yield func(core.DiffLine) bool) {
		oldLinesCopy := append([]string(nil), oldLines...)

		newList := make([]string, 0)
		for line := range newLines {
			newList = append(newList, line)
		}
		newIdx := 0
		hasNew := newIdx < len(newList)

		// 一次缩进错误后通常还会有其他错误，因此放宽后续匹配
		seenIndentationMistake := false

		shiftOld := func() string {
			line := oldLinesCopy[0]
			oldLinesCopy = oldLinesCopy[1:]
			return line
		}

		for len(oldLinesCopy) > 0 && hasNew {
			currentNew := newList[newIdx]
			result := MatchLine(currentNew, oldLinesCopy, seenIndentationMistake)

			if !seenIndentationMistake && currentNew != result.NewLine {
				seenIndentationMistake = true
			}

			isNewLine := result.MatchIndex == -1
			if isNewLine {
				if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: result.NewLine}) {
					return
				}
			} else {
				// 匹配点之前的旧行全部是删除
				for i := 0; i < result.MatchIndex; i++ {
					if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: shiftOld()}) {
						return
					}
				}
				if result.IsPerfectMatch {
					if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "same"}, Line: shiftOld()}) {
						return
					}
				} else {
					if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: shiftOld()}) {
						return
					}
					if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: result.NewLine}) {
						return
					}
				}
			}

			newIdx++
			hasNew = newIdx < len(newList)
		}

		// 任一侧到达末尾时只剩一种选择
		if !hasNew && len(oldLinesCopy) > 0 {
			for _, oldLine := range oldLinesCopy {
				if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: oldLine}) {
					return
				}
			}
		}

		if hasNew && len(oldLinesCopy) == 0 {
			for i := newIdx; i < len(newList); i++ {
				if !yield(core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: newList[i]}) {
					return
				}
			}
		}
	}
}
