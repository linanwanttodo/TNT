// Markdown 流式代码块工具：判断嵌套 markdown 代码块的结束位置。
// 来源：core/utils/streamMarkdownUtils.ts
package utils

import (
	"iter"
	"regexp"
	"strings"
)

// nestedMarkdownFenceRe 对应 TS 的 /```(\w*|.*)(md|markdown|gfm|github-markdown)/；
// 分支 \w*|.* 等价于 .*，因此精简为下面这个等价表达式。
var nestedMarkdownFenceRe = regexp.MustCompile("```.*(md|markdown|gfm|github-markdown)")

// ShouldStopAtMarkdownBlock 判断当前索引处是否是应停止的 markdown 代码块边界。
// 通过状态跟踪器避免重复计算嵌套层级。
func ShouldStopAtMarkdownBlock(stateTracker *MarkdownBlockStateTracker, currentIndex int) bool {
	return stateTracker.ShouldStopAtPosition(currentIndex)
}

// ProcessBlockNesting 处理块嵌套逻辑并返回更新后的状态：
// 第一个围栏前的可删除行（如 ```、[CODE]）会被跳过。
func ProcessBlockNesting(
	line string,
	seenFirstFence bool,
	shouldRemoveLineBeforeStart func(string) bool,
) (newSeenFirstFence bool, shouldSkip bool) {
	if !seenFirstFence && shouldRemoveLineBeforeStart(line) {
		return false, true
	}
	if !seenFirstFence {
		return true, false
	}
	return seenFirstFence, false
}

// StopAtLinesWithMarkdownSupport 返回一个在遇到 markdown 代码块结束时停止的行流。
// markdown 文件里存在嵌套 markdown 代码块时，用状态跟踪器判断真正的结束围栏。
func StopAtLinesWithMarkdownSupport(lines iter.Seq[string], filename string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !IsMarkdownFile(filename) {
			for line := range lines {
				if strings.TrimSpace(line) == "```" {
					return
				}
				if !yield(line) {
					return
				}
			}
			return
		}

		var allLines []string
		for line := range lines {
			allLines = append(allLines, line)
		}

		source := strings.Join(allLines, "\n")
		if !nestedMarkdownFenceRe.MatchString(source) {
			// 没有嵌套 markdown 块：遇到第一个独立 ``` 行即停止。
			for i, line := range allLines {
				if strings.TrimSpace(line) == "```" {
					for j := 0; j < i; j++ {
						if !yield(allLines[j]) {
							return
						}
					}
					return
				}
			}
			for _, line := range allLines {
				if !yield(line) {
					return
				}
			}
			return
		}

		stateTracker := NewMarkdownBlockStateTracker(allLines)
		for i := range allLines {
			if stateTracker.ShouldStopAtPosition(i) {
				for j := 0; j < i; j++ {
					if !yield(allLines[j]) {
						return
					}
				}
				return
			}
		}

		for _, line := range allLines {
			if !yield(line) {
				return
			}
		}
	}
}
