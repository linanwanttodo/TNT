// grep 搜索结果格式化：规整缩进为 2 空格、去掉空结果、可按字符数截断。
//
// 来源：core/util/grepSearch.ts
package util

import "strings"

// GrepSearchResult 是格式化后的结果与统计。
type GrepSearchResult struct {
	Formatted  string
	NumResults int
	Truncated  bool
}

// FormatGrepSearchResults 处理 ripgrep（--heading -C 2）输出；maxChars<=0 表示不截断。
func FormatGrepSearchResults(results string, maxChars int) GrepSearchResult {
	numResults := 0
	var keepLines []string

	processResult := func(lines []string) {
		if len(lines) == 0 {
			return
		}
		// 只有文件路径、没有内容片段的结果直接跳过。
		resultPath := lines[0]
		resultContent := lines[1:]
		if len(resultContent) == 0 {
			return
		}
		keepLines = append(keepLines, resultPath)

		minIndent := -1
		for _, line := range resultContent {
			indent := countLeadingSpaces(line)
			if minIndent == -1 || indent < minIndent {
				minIndent = indent
			}
		}

		// 统一缩进到 2 空格。
		changeIndentBy := 2 - minIndent
		switch {
		case changeIndentBy == 0:
			keepLines = append(keepLines, resultContent...)
		case changeIndentBy < 0:
			cut := -changeIndentBy
			for _, line := range resultContent {
				keepLines = append(keepLines, cutIndent(line, cut))
			}
		default:
			padding := strings.Repeat(" ", changeIndentBy)
			for _, line := range resultContent {
				keepLines = append(keepLines, padding+line)
			}
		}
	}

	var resultLines []string
	for _, line := range strings.Split(results, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "./") || line == "--" {
			processResult(resultLines)
			resultLines = []string{line}
			numResults++
			continue
		}
		// 跳过紧跟文件路径的空行/单字符行。
		if len(resultLines) == 1 && len(strings.TrimSpace(line)) <= 1 {
			continue
		}
		resultLines = append(resultLines, line)
	}
	processResult(resultLines)

	formatted := strings.Join(keepLines, "\n")
	if maxChars > 0 && len([]rune(formatted)) > maxChars {
		return GrepSearchResult{
			Formatted:  string([]rune(formatted)[:maxChars]),
			NumResults: numResults,
			Truncated:  true,
		}
	}
	return GrepSearchResult{Formatted: formatted, NumResults: numResults, Truncated: false}
}

func countLeadingSpaces(line string) int {
	count := 0
	for count < len(line) && line[count] == ' ' {
		count++
	}
	return count
}

// cutIndent 对应 JS 的 line.substring(cut)，按字符而不是字节切。
func cutIndent(line string, cut int) string {
	runes := []rune(line)
	if cut >= len(runes) {
		return ""
	}
	return string(runes[cut:])
}
