// 超大工具输出的确定性摘录：保留开头、中间关键行与结尾，并说明省略了多少。
// 同一输入两次摘录结果逐字节一致，且对摘录再摘录是 no-op，避免破坏提示缓存前缀。
//
// 来源：core/util/toolOutputExcerpt.ts
package util

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// ToolOutputExcerptMarkerPattern 匹配本模块生成的摘录标记。
var ToolOutputExcerptMarkerPattern = regexp.MustCompile(`\[\.\.\. omitted \d+ chars / \d+ lines from the middle of this tool result; showing head, key lines, and tail \.\.\.\]`)

var keyLinePattern = regexp.MustCompile(`(?i)\b(error|errors|failed|failure|fail|exception|traceback|panic|fatal|warn|warning|denied|refused|timeout|timed out|assert|assertion|not found|no such|cannot|unable|invalid|unexpected|segfault|killed|exit code [1-9]|✗|✘|×)\b`)

const (
	maxKeyLineChars     = 240
	legacyExcerptMarker = "[... middle of tool result omitted ...]"
	excerptMarkerSlack  = 320
)

// ToolOutputExcerpt 是摘录结果。
type ToolOutputExcerpt struct {
	Text string
	// Excerpted 为 true 表示确实省略了内容。
	Excerpted    bool
	OmittedChars int
	OmittedLines int
	KeyLinesKept int
}

func takeCharsRunes(value []rune, budget int) string {
	if budget <= 0 {
		return ""
	}
	if len(value) <= budget {
		return string(value)
	}
	return string(value[:budget])
}

func takeTailCharsRunes(value []rune, budget int) string {
	if budget <= 0 {
		return ""
	}
	if len(value) <= budget {
		return string(value)
	}
	return string(value[len(value)-budget:])
}

// IsToolOutputExcerpt 判断文本是否已经是预算内的摘录。
func IsToolOutputExcerpt(content string, budgetChars int) bool {
	if !ToolOutputExcerptMarkerPattern.MatchString(content) && !strings.Contains(content, legacyExcerptMarker) {
		return false
	}
	return len([]rune(content)) <= budgetChars+excerptMarkerSlack
}

// ExcerptToolOutput 把内容摘录到约 budgetChars 个字符；已足够短或已是摘录时原样返回。
func ExcerptToolOutput(content string, budgetChars int) ToolOutputExcerpt {
	runes := []rune(content)
	totalChars := len(runes)
	if totalChars <= budgetChars || IsToolOutputExcerpt(content, budgetChars) {
		return ToolOutputExcerpt{
			Text:         content,
			Excerpted:    false,
			OmittedChars: 0,
			OmittedLines: 0,
			KeyLinesKept: 0,
		}
	}

	headBudget := int(math.Floor(float64(budgetChars) * 0.45))
	tailBudget := int(math.Floor(float64(budgetChars) * 0.25))
	keyBudget := max(0, budgetChars-headBudget-tailBudget)

	head := takeCharsRunes(runes, headBudget)
	tail := takeTailCharsRunes(runes, tailBudget)
	headRunes := len([]rune(head))
	tailRunes := len([]rune(tail))
	middleRunes := runes[headRunes : totalChars-tailRunes]
	middle := string(middleRunes)

	// 关键行保留原始行号，方便在完整输出被转存到文件时定位。
	headLineCount := strings.Count(head, "\n")
	middleLines := strings.Split(middle, "\n")
	keyLines := make([]string, 0)
	keyCharsUsed := 0
	lastKept := ""
	for index, line := range middleLines {
		if keyCharsUsed >= keyBudget {
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == lastKept || !keyLinePattern.MatchString(line) {
			continue
		}
		rendered := fmt.Sprintf("L%d: %s", headLineCount+index+1, takeCharsRunes([]rune(trimmed), maxKeyLineChars))
		if keyCharsUsed+len([]rune(rendered))+1 > keyBudget && len(keyLines) > 0 {
			continue
		}
		keyLines = append(keyLines, rendered)
		keyCharsUsed += len([]rune(rendered)) + 1
		lastKept = trimmed
	}

	omittedChars := len(middleRunes)
	omittedLines := max(0, len(middleLines)-1)
	marker := fmt.Sprintf("[... omitted %d chars / %d lines from the middle of this tool result; showing head, key lines, and tail ...]", omittedChars, omittedLines)
	parts := []string{head, marker}
	if len(keyLines) > 0 {
		parts = append(parts, strings.Join(keyLines, "\n"))
	}
	parts = append(parts, tail)

	return ToolOutputExcerpt{
		Text:         strings.Join(parts, "\n"),
		Excerpted:    true,
		OmittedChars: omittedChars,
		OmittedLines: omittedLines,
		KeyLinesKept: len(keyLines),
	}
}
