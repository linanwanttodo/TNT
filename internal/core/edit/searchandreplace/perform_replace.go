// 执行查找替换：按策略匹配后替换（含缩进校正与多编辑顺序执行）。
//
// 来源：core/edit/searchAndReplace/performReplace.ts
package searchandreplace

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// leadingWhitespace 返回行首空白（对应 /^(\s*)/）。
func leadingWhitespace(line string) string {
	idx := strings.IndexFunc(line, func(r rune) bool { return !unicode.IsSpace(r) })
	if idx == -1 {
		return line
	}
	return line[:idx]
}

// getLeadingIndent 返回文本中首个非空行的行首缩进。
func getLeadingIndent(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			return leadingWhitespace(line)
		}
	}
	return ""
}

// getLineIndentAtPosition 返回包含 UTF-16 位置 position 的文件行的缩进。
func getLineIndentAtPosition(fileContent string, position int) string {
	units := toUTF16(fileContent)
	// lastIndexOf("\n", position-1)
	searchFrom := position - 2
	if searchFrom > len(units)-1 {
		searchFrom = len(units) - 1
	}
	lineStart := 0
	for i := searchFrom; i >= 0; i-- {
		if units[i] == '\n' {
			lineStart = i + 1
			break
		}
	}
	lineEnd := len(units)
	for i := lineStart; i < len(units); i++ {
		if units[i] == '\n' {
			lineEnd = i
			break
		}
	}
	line := fromUTF16(units[lineStart:lineEnd])
	return leadingWhitespace(line)
}

// EditOperation 是单条编辑操作（对应 TS 的 definitions/multiEdit.ts 的 EditOperation）。
type EditOperation struct {
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll *bool  `json:"replace_all,omitempty"`
}

// utf16IndexToByte 把 UTF-16 码元偏移换算成字节偏移。
func utf16IndexToByte(s string, unitIndex int) int {
	units := 0
	for byteIdx, r := range s {
		if units >= unitIndex {
			return byteIdx
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return len(s)
}

// replaceUTF16Range 按 UTF-16 区间（半开）替换文本。
func replaceUTF16Range(text string, start, end int, replacement string) string {
	startByte := utf16IndexToByte(text, start)
	endByte := utf16IndexToByte(text, end)
	return text[:startByte] + replacement + text[endByte:]
}

// adjustReplacementIndentation 让模糊匹配的替换文本贴合文件实际缩进。
func adjustReplacementIndentation(fileContent string, match SearchMatchResult, oldString, newString string) string {
	if match.StrategyName == "exactMatch" || match.StrategyName == "emptySearch" {
		return newString
	}
	matchedIndent := getLineIndentAtPosition(fileContent, match.StartIndex)
	oldIndent := getLeadingIndent(oldString)
	if matchedIndent == oldIndent {
		return newString
	}
	lines := strings.Split(newString, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if i == 0 {
			// 首行前的文件内容已提供缩进，只需剥掉旧缩进。
			if oldIndent != "" && strings.HasPrefix(line, oldIndent) {
				lines[i] = line[len(oldIndent):]
			}
			continue
		}
		if strings.HasPrefix(line, oldIndent) {
			lines[i] = matchedIndent + line[len(oldIndent):]
		}
	}
	return strings.Join(lines, "\n")
}

// ExecuteFindAndReplace 执行单次查找替换；editIndex 用于错误定位。
func ExecuteFindAndReplace(fileContent string, oldString string, newString string, replaceAll bool, editIndex int) (string, error) {
	matches := FindSearchMatches(fileContent, oldString)
	if len(matches) == 0 {
		return "", util.NewTntError(
			util.TntErrorReasonFindAndReplaceOldStringNotFound,
			fmt.Sprintf("Edit at index %d: the text to replace was not found in the file.\n%s", editIndex, DescribeSearchFailure(fileContent, oldString)),
		)
	}

	if replaceAll {
		// 逆序替换以保持前面的位置不变。
		result := fileContent
		for i := len(matches) - 1; i >= 0; i-- {
			match := matches[i]
			adjustedNew := adjustReplacementIndentation(result, match, oldString, newString)
			result = replaceUTF16Range(result, match.StartIndex, match.EndIndex, adjustedNew)
		}
		return result, nil
	}

	if len(matches) > 1 {
		return "", util.NewTntError(
			util.TntErrorReasonFindAndReplaceMultipleOccurrences,
			fmt.Sprintf(`Edit at index %d: String "%s" appears %d times in the file. %s`, editIndex, oldString, len(matches), FoundMultipleFindStringsError),
		)
	}

	match := matches[0]
	adjustedNew := adjustReplacementIndentation(fileContent, match, oldString, newString)
	return replaceUTF16Range(fileContent, match.StartIndex, match.EndIndex, adjustedNew), nil
}

// EarlyEditCauseLine 说明后一个编辑失败是因为更早的编辑改掉了要找的文本。
const EarlyEditCauseLine = "An earlier edit in this call changed the text this edit looks for. It is still in the file as you read it, but not after the edits before it - search for the text the earlier edit produced, or move this one ahead of it."

// ExecuteMultiFindAndReplace 按顺序执行多条编辑。
func ExecuteMultiFindAndReplace(fileContent string, edits []EditOperation) (string, error) {
	result := fileContent
	for editIndex, edit := range edits {
		replaceAll := edit.ReplaceAll != nil && *edit.ReplaceAll
		next, err := ExecuteFindAndReplace(result, edit.OldString, edit.NewString, replaceAll, editIndex)
		if err != nil {
			var tntErr *util.TntError
			if errors.As(err, &tntErr) &&
				tntErr.Reason == util.TntErrorReasonFindAndReplaceOldStringNotFound &&
				editIndex > 0 &&
				result != fileContent &&
				len(FindSearchMatches(fileContent, edit.OldString)) > 0 {
				return "", util.NewTntError(tntErr.Reason, tntErr.Message+"\n"+EarlyEditCauseLine)
			}
			return "", err
		}
		result = next
	}
	return result, nil
}
