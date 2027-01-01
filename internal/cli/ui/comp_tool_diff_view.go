// 工具执行输出的专用 diff 渲染：行号 gutter、+/- 标记、可折叠尾部预览，
// 行内容按变更文件的语言高亮；同时提供 diff 检测/解析/统计工具函数。
//
// 来源：extensions/cli/src/ui/components/ToolDiffView.tsx
package ui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ParsedDiffLine 是解析后的统一 diff 行。
type ParsedDiffLine struct {
	Type          string // add | del | context | hunk | meta
	OldLineNumber *int
	NewLineNumber *int
	Content       string
}

var c192HunkRegex = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// IsDiffContent 判断文本是否为统一 diff / patch。
func IsDiffContent(text string) bool {
	if text == "" {
		return false
	}
	return c192HunkRegex.MatchString(text) ||
		strings.Contains(text, "\n@@ -") ||
		strings.HasPrefix(text, "diff --git ") ||
		strings.Contains(text, "\ndiff --git ") ||
		(strings.Contains(text, "\n--- ") && strings.Contains(text, "\n+++ ")) ||
		(strings.HasPrefix(text, "--- ") && strings.Contains(text, "\n+++ "))
}

// SeparateDiffAndNotes 把说明文字与 diff 正文分开。
func SeparateDiffAndNotes(raw string) (notes string, diff string) {
	if raw == "" {
		return "", ""
	}
	lines := strings.Split(raw, "\n")
	diffStartIndex := -1
	for index, line := range lines {
		if strings.HasPrefix(line, "diff --git ") ||
			strings.HasPrefix(line, "--- ") ||
			c192HunkRegex.MatchString(line) ||
			strings.HasPrefix(line, "Index: ") {
			diffStartIndex = index
			break
		}
	}
	if diffStartIndex <= 0 {
		return "", raw
	}
	notes = strings.TrimSpace(strings.Join(lines[:diffStartIndex], "\n"))
	diff = strings.TrimSpace(strings.Join(lines[diffStartIndex:], "\n"))
	return notes, diff
}

// ParseDiffLines 把统一 diff 解析成带行号的结构化行。
func ParseDiffLines(diffText string) []ParsedDiffLine {
	lines := strings.Split(diffText, "\n")
	result := make([]ParsedDiffLine, 0, len(lines))
	currentOld := 0
	currentNew := 0
	inHunk := false
	intPtr := func(v int) *int { return &v }
	for _, rawLine := range lines {
		if match := c192HunkRegex.FindStringSubmatch(rawLine); match != nil {
			currentOld, _ = strconv.Atoi(match[1])
			currentNew, _ = strconv.Atoi(match[3])
			inHunk = true
			result = append(result, ParsedDiffLine{Type: "hunk", Content: rawLine})
			continue
		}
		if !inHunk {
			if strings.HasPrefix(rawLine, "--- ") ||
				strings.HasPrefix(rawLine, "+++ ") ||
				strings.HasPrefix(rawLine, "diff --git") ||
				strings.HasPrefix(rawLine, "index ") ||
				strings.HasPrefix(rawLine, "new file mode") ||
				strings.HasPrefix(rawLine, "deleted file mode") {
				result = append(result, ParsedDiffLine{Type: "meta", Content: rawLine})
				continue
			}
		}
		switch {
		case strings.HasPrefix(rawLine, "+"):
			result = append(result, ParsedDiffLine{Type: "add", NewLineNumber: intPtr(currentNew), Content: rawLine[1:]})
			currentNew++
		case strings.HasPrefix(rawLine, "-"):
			result = append(result, ParsedDiffLine{Type: "del", OldLineNumber: intPtr(currentOld), Content: rawLine[1:]})
			currentOld++
		case strings.HasPrefix(rawLine, " "):
			result = append(result, ParsedDiffLine{
				Type:          "context",
				OldLineNumber: intPtr(currentOld),
				NewLineNumber: intPtr(currentNew),
				Content:       rawLine[1:],
			})
			currentOld++
			currentNew++
		case strings.HasPrefix(rawLine, "\\"):
			result = append(result, ParsedDiffLine{Type: "meta", Content: rawLine})
		case inHunk && strings.TrimSpace(rawLine) == "":
			result = append(result, ParsedDiffLine{
				Type:          "context",
				OldLineNumber: intPtr(currentOld),
				NewLineNumber: intPtr(currentNew),
				Content:       "",
			})
			currentOld++
			currentNew++
		}
	}
	return result
}

// GetDiffSummary 统计新增与删除行数。
func GetDiffSummary(lines []ParsedDiffLine) (additions, deletions int) {
	for _, line := range lines {
		if line.Type == "add" {
			additions++
		}
		if line.Type == "del" {
			deletions++
		}
	}
	return additions, deletions
}

// ToolDiffViewProps 是 diff 视图的输入。
type ToolDiffViewProps struct {
	DiffContent      string
	Expanded         bool
	MaxExpandedLines int
	CollapsedLines   int
	CustomTheme      *Theme
}

func c192LineNumberValue(line ParsedDiffLine) string {
	if line.NewLineNumber != nil {
		return strconv.Itoa(*line.NewLineNumber)
	}
	if line.OldLineNumber != nil {
		return strconv.Itoa(*line.OldLineNumber)
	}
	return ""
}

// RenderToolDiffView 渲染 diff 文本行。
func RenderToolDiffView(props ToolDiffViewProps) []string {
	theme := DarkTheme
	if props.CustomTheme != nil {
		theme = *props.CustomTheme
	}
	maxExpandedLines := props.MaxExpandedLines
	if maxExpandedLines <= 0 {
		maxExpandedLines = 60
	}
	collapsedLines := props.CollapsedLines
	if collapsedLines <= 0 {
		collapsedLines = 3
	}
	diffContent := uiutils.SanitizeTerminalText(props.DiffContent)
	parsedLines := ParseDiffLines(diffContent)
	displayRows := make([]ParsedDiffLine, 0, len(parsedLines))
	for _, line := range parsedLines {
		if line.Type != "meta" {
			displayRows = append(displayRows, line)
		}
	}
	total := len(displayRows)
	var visibleRows []ParsedDiffLine
	if total > 0 {
		if props.Expanded {
			end := maxExpandedLines
			if end > total {
				end = total
			}
			visibleRows = displayRows[:end]
		} else if total <= collapsedLines {
			visibleRows = displayRows
		} else {
			visibleRows = displayRows[total-collapsedLines:]
		}
	}
	hiddenAbove := 0
	if !props.Expanded && total-collapsedLines > 0 {
		hiddenAbove = total - collapsedLines
	}
	hiddenBelow := 0
	if props.Expanded && total-maxExpandedLines > 0 {
		hiddenBelow = total - maxExpandedLines
	}
	lineWord := func(count int) string {
		if count == 1 {
			return i18n.T("diff.line", nil)
		}
		return i18n.T("diff.lines", nil)
	}
	toggleHint := ""
	if hiddenAbove > 0 {
		toggleHint = i18n.T("diff.earlierLines", map[string]any{"count": hiddenAbove, "line": lineWord(hiddenAbove)})
	} else if props.Expanded {
		toggleHint = i18n.T("diff.clickToCollapse", nil)
	}
	if total == 0 {
		return []string{uiStyle(i18n.T("diff.noVisibleChanges", nil), theme.Tool.Hint, "", false, false, false, false, false)}
	}
	language := ""
	if filePath := DiffFilePath(diffContent); filePath != "" {
		language = LanguageFromFileName(filePath)
	}
	lines := make([]string, 0, len(visibleRows)+3)
	hint := func(text string) string {
		return uiStyle(text, theme.Tool.Hint, "", false, false, false, false, false)
	}
	if hiddenAbove > 0 {
		lines = append(lines, hint(toggleHint))
	}
	for _, line := range visibleRows {
		gutter := ""
		marker := " "
		bg := ""
		textColor := theme.Diff.ContextText
		switch line.Type {
		case "add":
			gutter = c192LineNumberValue(line)
			marker = "+"
			bg = theme.Diff.AddBackground
			textColor = theme.Diff.AddText
		case "del":
			gutter = c192LineNumberValue(line)
			marker = "-"
			bg = theme.Diff.DelBackground
			textColor = theme.Diff.DelText
		case "hunk":
			gutter = "@@"
			bg = theme.Diff.HunkBackground
			textColor = theme.Diff.HunkText
		default:
			gutter = c192LineNumberValue(line)
		}
		row := uiStyle(fmt.Sprintf("%4s ", gutter), theme.Diff.GutterText, bg, false, false, false, false, false) +
			uiStyle(marker+" ", textColor, bg, line.Type != "context", false, false, false, false)
		if language != "" && line.Type != "hunk" {
			var builder strings.Builder
			for _, span := range HighlightCode(line.Content, language, SyntaxHighlighterTheme(theme.Syntax), nil) {
				builder.WriteString(uiStyle(span.Text, span.Color, bg, false, false, false, false, span.DimColor))
			}
			row += builder.String()
		} else {
			row += uiStyle(line.Content, textColor, bg, false, false, false, false, false)
		}
		lines = append(lines, row)
	}
	if hiddenBelow > 0 {
		lines = append(lines, hint(i18n.T("diff.moreLines", map[string]any{"count": hiddenBelow})))
	}
	if hiddenAbove == 0 && props.Expanded {
		lines = append(lines, hint(toggleHint))
	}
	return lines
}
