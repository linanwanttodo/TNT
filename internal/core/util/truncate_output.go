// 工具输出截断：按行/按字符从开头或结尾截断，以及随上下文窗口缩放字符上限。
//
// 来源：core/util/truncateOutput.ts
package util

import (
	"fmt"
	"strconv"
	"strings"
)

// TruncationLineSnapThreshold 是按字符截断时向行边界对齐的阈值。
const TruncationLineSnapThreshold = 1000

// ReferenceContextWindow 是固定字符上限调优时参考的上下文窗口大小。
const ReferenceContextWindow = 200_000

// ParseEnvNumber 把环境变量解析为正整数；未设置、空、非法、0 或负数返回默认值。
func ParseEnvNumber(envVar string, defaultValue int) int {
	s := strings.TrimSpace(envVar)
	if s == "" {
		return defaultValue
	}
	sign := 1
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return defaultValue
	}
	parsed, err := strconv.Atoi(s[:end])
	if err != nil {
		return defaultValue
	}
	parsed *= sign
	if parsed <= 0 {
		return defaultValue
	}
	return parsed
}

// ScaledOutputChars 按上下文窗口线性缩放字符上限，并限制在 [floor, 4×默认] 之间。
// contextWindow 为 nil（未设置/无效）时返回调优后的默认值。
func ScaledOutputChars(defaultChars int, contextWindow *int) int {
	if contextWindow == nil || *contextWindow <= 0 {
		return defaultChars
	}
	scaled := int((int64(defaultChars) * int64(*contextWindow)) / ReferenceContextWindow)
	floor := min(2_000, defaultChars)
	ceiling := defaultChars * 4
	return min(ceiling, max(floor, scaled))
}

// EnvOrScaledOutputChars 显式环境变量覆盖优先（不缩放），否则随窗口缩放默认值。
func EnvOrScaledOutputChars(envVar string, defaultChars int, contextWindow *int) int {
	return ParseEnvNumber(envVar, ScaledOutputChars(defaultChars, contextWindow))
}

// TruncationResult 是截断结果。
type TruncationResult struct {
	Output       string
	WasTruncated bool
}

// TruncationLimits 是字符与行数上限。
type TruncationLimits struct {
	MaxChars int
	MaxLines int
}

// TruncateOutputFromStart 从开头截断、保留末尾（命令输出最相关的通常是最后部分）。
func TruncateOutputFromStart(output string, limits TruncationLimits) TruncationResult {
	if output == "" {
		return TruncationResult{Output: output, WasTruncated: false}
	}

	lines := strings.Split(output, "\n")
	if len(lines) > limits.MaxLines {
		linesTruncated := len(lines) - limits.MaxLines
		preserved := lines[len(lines)-limits.MaxLines:]
		afterLine := strings.Join(preserved, "\n")
		if runeLen(afterLine) > limits.MaxChars {
			return truncateCharactersFromStart(afterLine, linesTruncated, limits.MaxChars)
		}
		return TruncationResult{
			Output:       fmt.Sprintf("(previous %d lines truncated)\n\n%s", linesTruncated, afterLine),
			WasTruncated: true,
		}
	}

	if runeLen(output) > limits.MaxChars {
		return truncateCharactersFromStart(output, 0, limits.MaxChars)
	}
	return TruncationResult{Output: output, WasTruncated: false}
}

// TruncateOutputFromEnd 保留开头、从结尾截断，并尽量落在完整行边界。
func TruncateOutputFromEnd(output string, maxChars int, context string) TruncationResult {
	if output == "" || runeLen(output) <= maxChars {
		return TruncationResult{Output: output, WasTruncated: false}
	}

	runes := []rune(output)
	truncated := runes[:maxChars]
	lastNewline := -1
	for i := len(truncated) - 1; i >= 0; i-- {
		if truncated[i] == '\n' {
			lastNewline = i
			break
		}
	}
	clean := truncated
	if lastNewline != -1 && len(truncated)-lastNewline < TruncationLineSnapThreshold {
		clean = truncated[:lastNewline]
	}
	actualCharsRemoved := len(runes) - len(clean)
	contextStr := ""
	if context != "" {
		contextStr = " of " + context
	}
	suffix := fmt.Sprintf("\n\n(%d characters%s truncated)", actualCharsRemoved, contextStr)
	return TruncationResult{Output: string(clean) + suffix, WasTruncated: true}
}

// TruncateLinesByCount 按行数保留开头、截断结尾。
func TruncateLinesByCount(output string, maxLines int, context string) TruncationResult {
	if output == "" {
		return TruncationResult{Output: output, WasTruncated: false}
	}
	lines := strings.Split(output, "\n")
	if len(lines) <= maxLines {
		return TruncationResult{Output: output, WasTruncated: false}
	}
	preserved := lines[:maxLines]
	linesTruncated := len(lines) - maxLines
	contextStr := ""
	if context != "" {
		contextStr = " of " + context
	}
	return TruncationResult{
		Output:       strings.Join(preserved, "\n") + fmt.Sprintf("\n\n(%d lines%s truncated)", linesTruncated, contextStr),
		WasTruncated: true,
	}
}

// TruncateByLinesAndChars 先按行再按字符截断，保留开头。
func TruncateByLinesAndChars(output string, maxLines, maxChars int, context string) TruncationResult {
	if output == "" {
		return TruncationResult{Output: output, WasTruncated: false}
	}
	lineResult := TruncateLinesByCount(output, maxLines, context)
	if runeLen(lineResult.Output) > maxChars {
		charResult := TruncateOutputFromEnd(lineResult.Output, maxChars, context)
		return TruncationResult{Output: charResult.Output, WasTruncated: true}
	}
	return lineResult
}

func runeLen(s string) int {
	// 截断上限按字符（code point）计数，避免破坏 UTF-8 序列。
	return len([]rune(s))
}

func truncateCharactersFromStart(text string, linesTruncated, maxCharacters int) TruncationResult {
	runes := []rune(text)
	truncationPoint := len(runes) - maxCharacters
	if truncationPoint < 0 {
		truncationPoint = 0
	}
	textToKeep := runes[truncationPoint:]

	firstNewline := -1
	for i, r := range textToKeep {
		if r == '\n' {
			firstNewline = i
			break
		}
	}
	cleanText := textToKeep
	if firstNewline != -1 && firstNewline < TruncationLineSnapThreshold {
		cleanText = textToKeep[firstNewline+1:]
	}
	charsRemoved := len(runes) - len(cleanText)

	var prefix string
	if linesTruncated > 0 {
		prefix = fmt.Sprintf("(previous output truncated: %d lines and %d characters removed)\n\n", linesTruncated, charsRemoved)
	} else {
		prefix = fmt.Sprintf("(previous %d characters truncated)\n\n", charsRemoved)
	}
	return TruncationResult{Output: prefix + string(cleanText), WasTruncated: true}
}
