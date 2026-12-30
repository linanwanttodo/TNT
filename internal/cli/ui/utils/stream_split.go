// 流式回答可交给“已完成”一侧的拆分点：切在围栏代码块之前，否则切在最后一个空行。
// 来源：extensions/cli/src/ui/utils/streamSplit.ts
package utils

import (
	"strings"
	"unicode"
)

// fenceRange 是一段围栏代码块在内容中的字节范围；open 表示围栏未闭合。
type fenceRange struct {
	start int
	end   int
	open  bool
}

// fenceRanges 扫描每一行，配对 ``` 围栏并记录范围。
func fenceRanges(content string) []fenceRange {
	var ranges []fenceRange
	openStart := -1
	offset := 0
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "```") {
			if openStart == -1 {
				openStart = offset
			} else {
				ranges = append(ranges, fenceRange{
					start: openStart,
					end:   offset + len(line),
					open:  false,
				})
				openStart = -1
			}
		}
		offset += len(line) + 1
	}
	if openStart != -1 {
		ranges = append(ranges, fenceRange{start: openStart, end: len(content), open: true})
	}
	return ranges
}

// insideFence 报告 index 是否落在某段围栏内（左开右闭，与 TS 一致）。
func insideFence(ranges []fenceRange, index int) bool {
	for _, r := range ranges {
		if index > r.start && index <= r.end {
			return true
		}
	}
	return false
}

// FindLastSafeStreamSplitPoint 返回流式回答的安全拆分点（字节偏移）。
// 未闭合的围栏整体留在 live 尾部；否则切在围栏外的最后一个空行之后。
func FindLastSafeStreamSplitPoint(content string) int {
	ranges := fenceRanges(content)
	for _, r := range ranges {
		if r.open {
			return r.start
		}
	}

	search := len(content)
	for search >= 0 {
		index := lastIndexDoubleNewlineFrom(content, search)
		if index == -1 {
			break
		}
		point := index + 2
		if !insideFence(ranges, point) {
			return point
		}
		search = index - 1
	}
	return len(content)
}
