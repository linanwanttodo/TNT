// 渲染记忆相关的两块上下文：索引块（每条记忆一行）与召回块（每条命中的记忆一块）。
// 两者都有长度上限，避免旧笔记把新笔记挤出指令预算。
//
// 来源：core/memory/render.ts
package memory

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxIndexChars            = 1500
	MaxRecallChars           = 6000
	MaxRecallBodyChars       = 1500
	MaxRecalled              = 5
	MaxIndexDescriptionChars = 110
)

// RecallTextEntry 是渲染召回块所需的输入。
type RecallTextEntry struct {
	Header  MemoryHeader
	Body    string
	AgeDays int
}

// RecallTextEntryOf 把完整记忆转成渲染条目。
func RecallTextEntryOf(entry MemoryEntry, ageDays int) RecallTextEntry {
	return RecallTextEntry{Header: entry.MemoryHeader, Body: entry.Body, AgeDays: ageDays}
}

func truncateChars(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit])
}

// RenderMemoryIndex 渲染系统消息里的记忆索引块；没有记忆时返回空串。
func RenderMemoryIndex(headers []MemoryHeader, today string) string {
	if len(headers) == 0 {
		return ""
	}
	head := "<context name=\"memory-index\">\n" +
		"Memories saved across sessions. Each line says what the memory is for; read\n" +
		"the file when you need the exact rule, and check it against the current code\n" +
		"before asserting anything it does not state.\n" +
		"slug | type | updated | description"

	lines := make([]string, 0, len(headers))
	chars := utf8.RuneCountInString(head)
	shown := 0
	for _, header := range headers {
		description := truncateChars(whitespaceRe.ReplaceAllString(header.Description, " "), MaxIndexDescriptionChars)
		line := header.Slug + " | " + string(header.Type) + " | " +
			FormatMemoryAge(header.Updated, today) + " | " + description
		lineLen := utf8.RuneCountInString(line)
		// 预留尾部计数提示的空间，满索引也要说明省略了多少条。
		if chars+lineLen+1 > MaxIndexChars-80 {
			break
		}
		lines = append(lines, line)
		chars += lineLen + 1
		shown++
	}

	omitted := len(headers) - shown
	if omitted > 0 {
		lines = append(lines, fmt.Sprintf("[%d more memories are not listed here; /memory list shows them all]", omitted))
	}

	return head + "\n" + strings.Join(lines, "\n") + "\n</context>"
}

// RenderMemoryRecallEntry 渲染单条被召回记忆的上下文块。
func RenderMemoryRecallEntry(entry RecallTextEntry, today string) string {
	header := entry.Header
	parts := []string{
		fmt.Sprintf("<context name=\"memory-recall\" source=\"%s\">", header.Slug),
		fmt.Sprintf("## %s (updated %s)", header.Slug, FormatMemoryAge(header.Updated, today)),
		header.Description,
	}
	if len(header.Tags) > 0 {
		parts = append(parts, "tags: "+strings.Join(header.Tags, ", "))
	}
	if IsSnapshot(header.Updated, today) {
		parts = append(parts, "This is a snapshot from when the memory was written; check it against the current code before relying on it.")
	}

	bodyRunes := utf8.RuneCountInString(entry.Body)
	dropped := bodyRunes - MaxRecallBodyChars
	if dropped < 0 {
		dropped = 0
	}
	parts = append(parts, truncateChars(entry.Body, MaxRecallBodyChars))
	if dropped > 0 {
		parts = append(parts, fmt.Sprintf("[Body truncated: %s characters are not shown. Read %s for the rest.]", formatIntCommas(dropped), header.FilePath))
	}
	parts = append(parts, "file: "+header.FilePath)
	parts = append(parts, "</context>")

	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			filtered = append(filtered, part)
		}
	}
	return strings.Join(filtered, "\n")
}

// formatIntCommas 等价于 JS 的 toLocaleString（千分位）。
func formatIntCommas(value int) string {
	digits := fmt.Sprintf("%d", value)
	negative := strings.HasPrefix(digits, "-")
	if negative {
		digits = digits[1:]
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	for i, ch := range []rune(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}
