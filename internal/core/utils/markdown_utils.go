// Markdown 文件与代码围栏判定工具。
//
// 来源：core/utils/markdownUtils.ts
package utils

import (
	"iter"
	"sort"
	"strings"
)

// HeaderIsMarkdown 判断代码块围栏头是否声明 markdown 内容。
func HeaderIsMarkdown(header string) bool {
	if header == "md" || header == "markdown" || header == "gfm" || header == "github-markdown" {
		return true
	}
	if strings.Contains(header, " md") ||
		strings.Contains(header, " markdown") ||
		strings.Contains(header, " gfm") ||
		strings.Contains(header, " github-markdown") {
		return true
	}
	first := strings.Split(header, " ")[0]
	parts := strings.Split(first, ".")
	ext := parts[len(parts)-1]
	return ext == "md" || ext == "markdown" || ext == "gfm"
}

// IsMarkdownFile 按扩展名判断是否为 markdown 文件。
func IsMarkdownFile(filepath string) bool {
	if filepath == "" {
		return false
	}
	parts := strings.Split(filepath, ".")
	ext := strings.ToLower(parts[len(parts)-1])
	return ext == "md" || ext == "markdown" || ext == "gfm"
}

// MarkdownBlockStateTracker 维护 markdown 块分析状态，跨调用避免重复计算。
type MarkdownBlockStateTracker struct {
	trimmedLines          []string
	bareBacktickPositions []int
	markdownNestCount     int
	lastProcessedIndex    int
}

// NewMarkdownBlockStateTracker 预处理所有行并记录裸反引号行位置。
func NewMarkdownBlockStateTracker(allLines []string) *MarkdownBlockStateTracker {
	trimmed := make([]string, len(allLines))
	for i, line := range allLines {
		trimmed[i] = strings.TrimSpace(line)
	}
	positions := make([]int, 0)
	for i, line := range trimmed {
		if isBareBacktickLine(line) {
			positions = append(positions, i)
		}
	}
	return &MarkdownBlockStateTracker{
		trimmedLines:          trimmed,
		bareBacktickPositions: positions,
		lastProcessedIndex:    -1,
	}
}

func isBareBacktickLine(line string) bool {
	if line == "" {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '`' {
			return false
		}
	}
	return true
}

// ShouldStopAtPosition 判断是否应在该位置的 markdown 块结束处停下。
func (t *MarkdownBlockStateTracker) ShouldStopAtPosition(currentIndex int) bool {
	if currentIndex < 0 || currentIndex >= len(t.trimmedLines) || t.trimmedLines[currentIndex] != "```" {
		return false
	}
	for j := t.lastProcessedIndex + 1; j <= currentIndex; j++ {
		currentLine := t.trimmedLines[j]
		if t.markdownNestCount > 0 {
			if isBareBacktickLine(currentLine) {
				if j == currentIndex && t.GetRemainingBareBackticksAfter(j) == 0 {
					t.markdownNestCount = 0
					t.lastProcessedIndex = j
					return true
				}
			} else if strings.HasPrefix(currentLine, "```") {
				// 进入嵌套代码块。
				t.markdownNestCount++
			}
		} else if strings.HasPrefix(currentLine, "```") {
			header := strings.ReplaceAll(currentLine, "`", "")
			if HeaderIsMarkdown(header) {
				t.markdownNestCount = 1
			}
		}
	}
	t.lastProcessedIndex = currentIndex
	return false
}

// GetRemainingBareBackticksAfter 返回当前索引之后还有多少裸反引号行。
// 位置表已排序，用二分查找保持 O(log n)（原实现是每次线性过滤）。
func (t *MarkdownBlockStateTracker) GetRemainingBareBackticksAfter(currentIndex int) int {
	idx := sort.SearchInts(t.bareBacktickPositions, currentIndex+1)
	return len(t.bareBacktickPositions) - idx
}

// IsBareBacktickLine 判断指定索引行是否为裸反引号行。
func (t *MarkdownBlockStateTracker) IsBareBacktickLine(index int) bool {
	idx := sort.SearchInts(t.bareBacktickPositions, index)
	return idx < len(t.bareBacktickPositions) && t.bareBacktickPositions[idx] == index
}

// GetTrimmedLines 返回裁剪后的行数组。
func (t *MarkdownBlockStateTracker) GetTrimmedLines() []string {
	return t.trimmedLines
}

// CollectAllLines 收集 LineStream 产出的所有行。
func CollectAllLines[T any](seq iter.Seq[T]) []T {
	all := make([]T, 0)
	for item := range seq {
		all = append(all, item)
	}
	return all
}
