// 流式 Markdown 的安全拆分点：在不破坏围栏代码块、段落结构的前提下把超长内容切块。
// 来源：extensions/cli/src/ui/utils/messageSplitting.ts
package utils

import "strings"

// isIndexInsideCodeBlock 报告 content 的 indexToTest 位置是否落在围栏代码块（```）内部。
// 直接数 indexToTest 之前出现过的 ``` 次数，奇数次即“在块内”。
func isIndexInsideCodeBlock(content string, indexToTest int) bool {
	fenceCount := 0
	searchPos := 0
	for searchPos < len(content) {
		rel := strings.Index(content[searchPos:], "```")
		if rel == -1 {
			break
		}
		nextFence := searchPos + rel
		if nextFence >= indexToTest {
			break
		}
		fenceCount++
		searchPos = nextFence + 3
	}
	return fenceCount%2 == 1
}

// findEnclosingCodeBlockStart 返回包住 index 的代码块起始位置；不在块内返回 -1。
func findEnclosingCodeBlockStart(content string, index int) int {
	if !isIndexInsideCodeBlock(content, index) {
		return -1
	}
	currentSearchPos := 0
	for currentSearchPos < index {
		rel := strings.Index(content[currentSearchPos:], "```")
		if rel == -1 {
			break
		}
		blockStartIndex := currentSearchPos + rel
		if blockStartIndex >= index {
			break
		}
		blockEndIndex := -1
		if relEnd := strings.Index(content[blockStartIndex+3:], "```"); relEnd != -1 {
			blockEndIndex = blockStartIndex + 3 + relEnd
		}
		if blockStartIndex < index {
			if blockEndIndex == -1 || index < blockEndIndex+3 {
				return blockStartIndex
			}
		}
		if blockEndIndex == -1 {
			break
		}
		currentSearchPos = blockEndIndex + 3
	}
	return -1
}

// lastIndexDoubleNewlineFrom 等价于 JS 的 content.lastIndexOf("\n\n", from)：
// 返回起点不超过 from 的最后一个 "\n\n" 的位置，偏移为字节下标。
func lastIndexDoubleNewlineFrom(content string, from int) int {
	if from < 0 {
		return -1
	}
	limit := from + 2
	if limit > len(content) {
		limit = len(content)
	}
	return strings.LastIndex(content[:limit], "\n\n")
}

// FindLastSafeSplitPoint 返回内容最后一个安全拆分点（字节偏移）；
// 没有安全点时返回 len(content)，让整段留在同一块。
//
// 规则：末尾落在代码块内则在块前切；否则向前找不在代码块内的最后一个 \n\n。
func FindLastSafeSplitPoint(content string) int {
	enclosingBlockStart := findEnclosingCodeBlockStart(content, len(content))
	if enclosingBlockStart != -1 {
		// 内容末尾落在代码块里：切在块前，避免把半个代码块交给下一段。
		return enclosingBlockStart
	}

	searchStartIndex := len(content)
	for searchStartIndex >= 0 {
		dnlIndex := lastIndexDoubleNewlineFrom(content, searchStartIndex)
		if dnlIndex == -1 {
			break
		}

		potentialSplitPoint := dnlIndex + 2
		if !isIndexInsideCodeBlock(content, potentialSplitPoint) {
			return potentialSplitPoint
		}

		// 该 \n\n 在代码块内：下一轮从它之前开始找，保证向前推进。
		searchStartIndex = dnlIndex - 1
	}

	return len(content)
}
