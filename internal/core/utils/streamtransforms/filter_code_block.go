// 代码块行过滤：去掉包裹标记行，并在可选的 markdown 嵌套场景下正确识别结束围栏。
// 来源：core/utils/streamTransforms/filterCodeBlock.ts
package streamtransforms

import (
	"iter"
	"strings"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// FilterCodeBlockLines 过滤代码块行流：删除起始标记行，按是否有嵌套 markdown
// 选择简化处理或原逻辑，最终只产出真正的代码块内容。
// filepath 可为空，等价于 TS 未传 filepath。
func FilterCodeBlockLines(rawLines iter.Seq[string], filepath string) iter.Seq[string] {
	return func(yield func(string) bool) {
		allLines := coreutils.CollectAllLines(rawLines)

		firstLine := ""
		if len(allLines) > 0 {
			firstLine = allLines[0]
		}
		hasNestedMarkdown := HasNestedMarkdownBlocks(firstLine, filepath)

		// 混合内容（markdown 标题 + 代码块，且无嵌套 markdown）：跳过首行包裹标记，其余原样产出。
		hasMarkdownHeaders := false
		hasCodeBlocks := false
		for _, line := range allLines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "```") {
				hasMarkdownHeaders = true
			}
			if strings.HasPrefix(trimmed, "```") && len(trimmed) >= 3 {
				hasCodeBlocks = true
			}
		}
		isMixedContent := hasMarkdownHeaders && hasCodeBlocks && !hasNestedMarkdown

		if isMixedContent {
			for i, line := range allLines {
				if i == 0 && shouldRemoveLineBeforeStart(line) {
					continue
				}
				if !yield(line) {
					return
				}
			}
			return
		}

		seenFirstFence := false
		nestCount := 0

		var markdownStateTracker *coreutils.MarkdownBlockStateTracker
		if hasNestedMarkdown {
			markdownStateTracker = coreutils.NewMarkdownBlockStateTracker(allLines)
		}

		for i, line := range allLines {
			newSeenFirstFence, shouldSkip := coreutils.ProcessBlockNesting(
				line,
				seenFirstFence,
				shouldRemoveLineBeforeStart,
			)
			if shouldSkip {
				continue
			}
			if !seenFirstFence && newSeenFirstFence {
				seenFirstFence = true
				nestCount = 1
			}
			if nestCount <= 0 {
				continue
			}

			if _, ok := ShouldChangeLineAndStop(line); ok {
				// markdown 文件里的嵌套块：由状态跟踪器判断这是内层围栏还是真正结束。
				if hasNestedMarkdown && strings.TrimSpace(line) == "```" && markdownStateTracker != nil {
					if coreutils.ShouldStopAtMarkdownBlock(markdownStateTracker, i) {
						return
					}
					if !yield(line) {
						return
					}
					continue
				}

				nestCount--
				if nestCount == 0 {
					// 外层包裹闭合：不产出结束围栏，直接结束。
					return
				}
				if !yield(line) {
					return
				}
			} else if strings.HasPrefix(line, "```") {
				nestCount++
				if !yield(line) {
					return
				}
			} else {
				if !yield(line) {
					return
				}
			}
		}
	}
}

func shouldRemoveLineBeforeStart(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimLeftSpace(line), "```") ||
		trimmed == "[CODE]" ||
		trimmed == "<COMPLETION>" ||
		trimmed == "<START EDITING HERE>" ||
		trimmed == "{{FILL_HERE}}"
}
