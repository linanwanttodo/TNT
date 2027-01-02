// Markdown 渲染器：终端安全净化、LaTeX 数学转 Unicode、围栏代码高亮、管道表格、
// 链接（OSC 8）、位置强调、思考标签、流式分块渲染。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.tsx
package ui

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
)

var mdClosedThinkBlockPattern = regexp.MustCompile(`(?is)<(?:think|thinking)>(.*?)</(?:think|thinking)>`)

// MarkdownSyntaxTheme 复用 SyntaxHighlighter 的主题结构（对应 TS SyntaxHighlighterTheme）。
type MarkdownSyntaxTheme = SyntaxHighlighterTheme

// MarkdownDefaultTheme 是默认代码高亮主题。
var MarkdownDefaultTheme = DefaultSyntaxTheme

// MarkdownSegment 是渲染输出的一段（等价 TS 返回的 ReactNode 数组元素）。
type MarkdownSegment struct {
	Text          string
	Bold          bool
	Italic        bool
	Underline     bool
	Strikethrough bool
	Dim           bool
	Color         string
	// Kind 供测试区分代码块/表格/文本等结构。
	Kind string
}

// ===== LaTeX 数学模式（latexMode.ts / latexText.ts 的最小内联副本） =====

var mdLatexMathEnabled = true

func mdIsLatexMathEnabled() bool    { return mdLatexMathEnabled }
func mdSetLatexMathEnabled(on bool) { mdLatexMathEnabled = on }
func mdResetLatexMathForTests()     { mdLatexMathEnabled = true }

// ===== 表格 =====

type mdTableBlock struct {
	index  int
	length int
	header []string
	rows   [][]string
}

var mdBareURLRe = regexp.MustCompile(`https?://[^\s)\]]+`)
var mdCodeBlockRe = regexp.MustCompile("```(?:([A-Za-z0-9_]+)\\n)?([\\s\\S]*?)```")
var mdFenceCloseRe = regexp.MustCompile("^\\s*```\\s*$")
var mdFenceOpenRe = regexp.MustCompile("^\\s*```")

var mdTableLineRe = regexp.MustCompile(`^\s*\|.*\|\s*$`)
var mdTableDelimiterRe = regexp.MustCompile(`^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$`)

func mdSplitRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	out := make([]string, 0, len(parts))
	for _, cell := range parts {
		cell = strings.TrimSpace(cell)
		cell = strings.ReplaceAll(cell, "\n", " ")
		out = append(out, cell)
	}
	return out
}

func mdFindTableBlocks(text string) []mdTableBlock {
	lines := strings.Split(text, "\n")
	tables := make([]mdTableBlock, 0)
	offset := 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		next := ""
		if i+1 < len(lines) {
			next = lines[i+1]
		}
		isTable := mdTableLineRe.MatchString(line) && mdTableDelimiterRe.MatchString(next)
		if !isTable {
			offset += len(line) + 1
			continue
		}
		header := mdSplitRow(line)
		rows := make([][]string, 0)
		consumed := len(line) + 1 + len(next) + 1
		j := i + 2
		for j < len(lines) && mdTableLineRe.MatchString(lines[j]) {
			rows = append(rows, mdSplitRow(lines[j]))
			consumed += len(lines[j]) + 1
			j++
		}
		tables = append(tables, mdTableBlock{index: offset, length: consumed, header: header, rows: rows})
		for k := i; k < j; k++ {
			offset += len(lines[k]) + 1
		}
		i = j - 1
	}
	return tables
}

func mdDisplayWidth(value string) int {
	return uiutils.GetCachedStringWidth(value)
}

func mdTruncate(value string, width int) string {
	if mdDisplayWidth(value) <= width {
		return value
	}
	var out strings.Builder
	used := 0
	for _, r := range value {
		rw := mdDisplayWidth(string(r))
		if used+rw > width-1 {
			break
		}
		out.WriteRune(r)
		used += rw
	}
	return out.String() + "\u2026"
}

func mdPad(value string, width int) string {
	truncated := mdTruncate(value, width)
	padding := width - mdDisplayWidth(truncated)
	if padding < 0 {
		padding = 0
	}
	return truncated + strings.Repeat(" ", padding)
}

// mdWrapCell 把单元格按显示宽度折成多行，CJK 占两列。
func mdWrapCell(value string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	lines := make([]string, 0, 1)
	var line strings.Builder
	used := 0
	for _, r := range value {
		rw := mdDisplayWidth(string(r))
		if rw > width {
			continue
		}
		if used+rw > width && used > 0 {
			lines = append(lines, line.String())
			line.Reset()
			used = 0
		}
		line.WriteRune(r)
		used += rw
	}
	lines = append(lines, line.String())
	return lines
}

func mdTerminalWidth() int {
	// TS 读 process.stdout.columns ?? 80；无 TTY 时按 80。
	if columns := os.Getenv("COLUMNS"); columns != "" {
		var n int
		if _, err := fmt.Sscanf(columns, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 80
}

func mdRenderTable(block mdTableBlock, theme uiThemeTokens) string {
	columns := len(block.header)
	for _, row := range block.rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	if columns == 0 {
		return ""
	}
	cell := func(row []string, index int) string {
		if index < len(row) {
			return row[index]
		}
		return ""
	}
	// 边框与单元格内边距占用的列宽：每列两侧各一格外加分隔线。
	available := mdTerminalWidth() - 4
	if available < 12 {
		available = 12
	}
	maxContent := available - (3*columns + 1)
	if maxContent < 2*columns {
		maxContent = 2 * columns
	}
	widths := make([]int, columns)
	for index := 0; index < columns; index++ {
		widest := mdDisplayWidth(cell(block.header, index))
		for _, row := range block.rows {
			if w := mdDisplayWidth(cell(row, index)); w > widest {
				widest = w
			}
		}
		if widest < 2 {
			widest = 2
		}
		widths[index] = widest
	}
	for total := 0; ; {
		total = 0
		for _, width := range widths {
			total += width
		}
		if total <= maxContent {
			break
		}
		widest := -1
		for index, width := range widths {
			if width > 2 && (widest < 0 || width > widths[widest]) {
				widest = index
			}
		}
		if widest < 0 {
			break
		}
		widths[widest]--
	}
	rule := func(left, mid, right string) string {
		parts := make([]string, 0, columns)
		for _, width := range widths {
			parts = append(parts, strings.Repeat("─", width+2))
		}
		return left + strings.Join(parts, mid) + right
	}
	renderRow := func(row []string) []string {
		wrapped := make([][]string, columns)
		height := 1
		for index := 0; index < columns; index++ {
			wrapped[index] = mdWrapCell(cell(row, index), widths[index])
			if len(wrapped[index]) > height {
				height = len(wrapped[index])
			}
		}
		out := make([]string, 0, height)
		for lineIndex := 0; lineIndex < height; lineIndex++ {
			cells := make([]string, 0, columns)
			for index := 0; index < columns; index++ {
				text := ""
				if lineIndex < len(wrapped[index]) {
					text = wrapped[index][lineIndex]
				}
				cells = append(cells, " "+text+strings.Repeat(" ", widths[index]-mdDisplayWidth(text))+" ")
			}
			out = append(out, "│"+strings.Join(cells, "│")+"│")
		}
		return out
	}
	lines := make([]string, 0, len(block.rows)+4)
	lines = append(lines, rule("┌", "┬", "┐"))
	lines = append(lines, renderRow(block.header)...)
	lines = append(lines, rule("├", "┼", "┤"))
	for index, row := range block.rows {
		lines = append(lines, renderRow(row)...)
		if index < len(block.rows)-1 {
			lines = append(lines, rule("├", "┼", "┤"))
		}
	}
	lines = append(lines, rule("└", "┴", "┘"))
	_ = theme
	return strings.Join(lines, "\n")
}

// ===== 链接 =====

// ===== 模式匹配 =====

type mdPattern struct {
	re        *regexp.Regexp
	contentOf func(match []string) string
	render    func(content string, theme uiThemeTokens) MarkdownSegment
}

type mdPendingMatch struct {
	index  int
	length int
	kind   string // "table" | "code" | "other"
	part   MarkdownSegment
	table  *mdTableBlock
}

func mdIsWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

func mdBareURLMatches(text string) [][]int {
	raw := mdBareURLRe.FindAllStringIndex(text, -1)
	out := make([][]int, 0, len(raw))
	for _, loc := range raw {
		if loc[0] > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:loc[0]])
			if prev == '(' || mdIsWordRune(prev) {
				continue
			}
		}
		out = append(out, loc)
	}
	return out
}

var mdCompiledPatterns = []mdPattern{
	{
		re: mdClosedThinkBlockPattern,
		render: func(content string, theme uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: strings.TrimSpace(content), Italic: true, Color: theme.TextSecondary, Kind: "thinking"}
		},
	},
	{
		re: regexp.MustCompile(`(?m)^(#{1,6})\s+(.+)$`),
		contentOf: func(match []string) string {
			if len(match) > 2 {
				return match[2]
			}
			return match[1]
		},
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Bold: true, Kind: "heading"}
		},
	},
	{
		re: regexp.MustCompile(`(?m)^([ \t]*)[-*+]\s+\[( |x|X)\]\s+`),
		contentOf: func(match []string) string {
			box := "\u2610"
			if strings.EqualFold(match[2], "x") {
				box = "\u2611"
			}
			return match[1] + box + " "
		},
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Kind: "text"}
		},
	},
	{
		re: regexp.MustCompile(`(?m)^([ \t]*)[-*+]\s+`),
		contentOf: func(match []string) string {
			return match[1] + "\u2022 "
		},
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Kind: "text"}
		},
	},
	{
		re: regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`),
		contentOf: func(match []string) string {
			return Hyperlink(match[1], match[2])
		},
		render: func(content string, theme uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Underline: true, Color: theme.Accent, Kind: "link"}
		},
	},
	{
		re:        regexp.MustCompile(`\*\*(.+?)\*\*`),
		contentOf: func(match []string) string { return match[1] },
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Bold: true, Kind: "bold"}
		},
	},
	{
		re:        regexp.MustCompile(`\*([^\s*][^*]*[^\s*]|[^\s*])\*`),
		contentOf: func(match []string) string { return match[1] },
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Italic: true, Kind: "italic"}
		},
	},
	{
		re:        regexp.MustCompile(`_([^_]+)_`),
		contentOf: func(match []string) string { return match[1] },
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Italic: true, Kind: "italic"}
		},
	},
	{
		re:        regexp.MustCompile(`~~([^~]+)~~`),
		contentOf: func(match []string) string { return match[1] },
		render: func(content string, _ uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Strikethrough: true, Kind: "strike"}
		},
	},
	{
		re:        regexp.MustCompile("`([^`\\n]+)`"),
		contentOf: func(match []string) string { return match[1] },
		render: func(content string, theme uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Color: theme.Accent, Kind: "code"}
		},
	},
}

func mdDetectLanguage(code string) string {
	type langPattern struct {
		re   *regexp.Regexp
		lang string
	}
	patterns := []langPattern{
		{regexp.MustCompile(`^\s*import\s+.*from\s+['"]`), "javascript"},
		{regexp.MustCompile(`^\s*const\s+\w+\s*=\s*require\s*\(`), "javascript"},
		{regexp.MustCompile(`^\s*function\s+\w+\s*\(`), "javascript"},
		{regexp.MustCompile(`^\s*interface\s+\w+`), "typescript"},
		{regexp.MustCompile(`^\s*type\s+\w+\s*=`), "typescript"},
		{regexp.MustCompile(`^\s*def\s+\w+.*:`), "python"},
		{regexp.MustCompile(`^\s*class\s+\w+.*:`), "python"},
		{regexp.MustCompile(`^\s*public\s+class\s+\w+`), "java"},
		{regexp.MustCompile(`^\s*#include\s*<`), "c"},
		{regexp.MustCompile(`^\s*using\s+namespace\s+`), "cpp"},
		{regexp.MustCompile(`^\s*using\s+System\s*;`), "csharp"},
		{regexp.MustCompile(`^\s*package\s+main`), "go"},
		{regexp.MustCompile(`^\s*fn\s+\w+\s*\(`), "rust"},
		{regexp.MustCompile(`^\s*<\?php`), "php"},
		{regexp.MustCompile(`(?i)^\s*SELECT\s+.*FROM\s+`), "sql"},
		{regexp.MustCompile(`^\s*\{\s*$`), "json"},
		{regexp.MustCompile(`^\s*---\s*$`), "yaml"},
		{regexp.MustCompile(`^\s*#!`), "bash"},
		{regexp.MustCompile(`(?i)^\s*<(!DOCTYPE html|html)`), "html"},
		{regexp.MustCompile(`^\s*@media\s+`), "css"},
		{regexp.MustCompile(`^\s*#\s+`), "markdown"},
	}
	for _, line := range strings.Split(code, "\n") {
		for _, pattern := range patterns {
			if pattern.re.MatchString(line) {
				return pattern.lang
			}
		}
	}
	return "javascript"
}

// ParseMarkdownSegments 把 Markdown 内容解析成有序样式片段，等价 TS 组件返回的 ReactNode 数组。
func ParseMarkdownSegments(untrusted *string, syntax *MarkdownSyntaxTheme) []MarkdownSegment {
	if untrusted == nil {
		return []MarkdownSegment{}
	}
	theme := uiDefaultTheme
	sanitized := uiutils.SanitizeTerminalText(*untrusted)
	content := sanitized
	if mdIsLatexMathEnabled() {
		content = RenderLatexInText(sanitized)
	}
	if content == "" {
		return []MarkdownSegment{}
	}
	highlightTheme := MarkdownDefaultTheme
	if syntax != nil {
		highlightTheme = *syntax
	}

	// 先找表格与围栏代码块。
	tables := mdFindTableBlocks(content)
	codeBlocks := make([]mdPendingMatch, 0)
	for _, loc := range mdCodeBlockRe.FindAllStringSubmatchIndex(content, -1) {
		fullStart, fullEnd := loc[0], loc[1]
		language := ""
		if loc[2] >= 0 && loc[3] >= loc[2] {
			language = content[loc[2]:loc[3]]
		}
		code := ""
		if loc[4] >= 0 && loc[5] >= loc[4] {
			code = content[loc[4]:loc[5]]
		}
		if language == "" {
			language = mdDetectLanguage(code)
		}
		codeBlocks = append(codeBlocks, mdPendingMatch{
			index:  fullStart,
			length: fullEnd - fullStart,
			kind:   "code",
			part: MarkdownSegment{
				Text: mdCodeBlockText(strings.TrimSpace(code), language, highlightTheme),
				Kind: "codeblock",
			},
		})
	}

	patterns := mdCompiledPatterns
	allMatches := make([]mdPendingMatch, 0)
	for _, pattern := range patterns {
		for _, loc := range pattern.re.FindAllStringSubmatchIndex(content, -1) {
			start, end := loc[0], loc[1]
			isInCode := false
			for _, block := range codeBlocks {
				if start >= block.index && start < block.index+block.length {
					isInCode = true
					break
				}
			}
			isInTable := false
			for _, table := range tables {
				if start >= table.index && start < table.index+table.length {
					isInTable = true
					break
				}
			}
			if isInCode || isInTable {
				continue
			}
			groups := make([]string, 0, len(loc)/2)
			for i := 0; i < len(loc); i += 2 {
				if loc[i] < 0 {
					groups = append(groups, "")
				} else {
					groups = append(groups, content[loc[i]:loc[i+1]])
				}
			}
			text := ""
			if pattern.contentOf != nil {
				text = pattern.contentOf(groups)
			} else if len(groups) > 2 && groups[2] != "" {
				text = groups[2]
			} else if len(groups) > 1 {
				text = groups[1]
			} else {
				text = groups[0]
			}
			allMatches = append(allMatches, mdPendingMatch{
				index:  start,
				length: end - start,
				kind:   "other",
				part:   pattern.render(text, theme),
			})
		}
	}

	// 裸 URL 链接（负向后行断言用前置过滤模拟）。
	bareURLPattern := mdPattern{
		re: mdBareURLRe,
		contentOf: func(match []string) string {
			return Hyperlink(match[0], match[0])
		},
		render: func(content string, theme uiThemeTokens) MarkdownSegment {
			return MarkdownSegment{Text: content, Underline: true, Color: theme.Accent, Kind: "link"}
		},
	}
	for _, loc := range mdBareURLMatches(content) {
		start, end := loc[0], loc[1]
		isInCode := false
		for _, block := range codeBlocks {
			if start >= block.index && start < block.index+block.length {
				isInCode = true
				break
			}
		}
		isInTable := false
		for _, table := range tables {
			if start >= table.index && start < table.index+table.length {
				isInTable = true
				break
			}
		}
		if isInCode || isInTable {
			continue
		}
		urlText := content[start:end]
		allMatches = append(allMatches, mdPendingMatch{
			index:  start,
			length: end - start,
			kind:   "other",
			part:   bareURLPattern.render(bareURLPattern.contentOf([]string{urlText}), theme),
		})
	}

	combined := make([]mdPendingMatch, 0, len(tables)+len(codeBlocks)+len(allMatches))
	for i := range tables {
		table := tables[i]
		combined = append(combined, mdPendingMatch{
			index:  table.index,
			length: table.length,
			kind:   "table",
			table:  &table,
			part: MarkdownSegment{
				Text: mdRenderTable(table, theme),
				Kind: "table",
			},
		})
	}
	combined = append(combined, codeBlocks...)
	combined = append(combined, allMatches...)
	sort.SliceStable(combined, func(i, j int) bool {
		return combined[i].index < combined[j].index
	})

	processed := make([]mdPendingMatch, 0, len(combined))
	for _, match := range combined {
		overlaps := false
		for _, previous := range processed {
			if (match.index >= previous.index && match.index < previous.index+previous.length) ||
				(previous.index >= match.index && previous.index < match.index+match.length) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			processed = append(processed, match)
		}
	}

	parts := make([]MarkdownSegment, 0)
	currentIndex := 0
	for _, match := range processed {
		if match.index > currentIndex {
			parts = append(parts, MarkdownSegment{Text: content[currentIndex:match.index], Kind: "text"})
		}
		switch match.kind {
		case "table":
			if match.index > currentIndex && (currentIndex == 0 || content[currentIndex-1] != '\n') {
				parts = append(parts, MarkdownSegment{Text: "\n", Kind: "text"})
			}
			parts = append(parts, match.part)
			parts = append(parts, MarkdownSegment{Text: "\n", Kind: "text"})
		default:
			parts = append(parts, match.part)
		}
		currentIndex = match.index + match.length
	}
	if currentIndex < len(content) {
		parts = append(parts, MarkdownSegment{Text: content[currentIndex:], Kind: "text"})
	}
	return parts
}

// mdCodeBlockText 用主题语法色渲染围栏代码块。
func mdCodeBlockText(code, language string, theme SyntaxHighlighterTheme) string {
	spans := HighlightCode(code, language, theme, nil)
	var out strings.Builder
	for _, span := range spans {
		out.WriteString(uiStyle(span.Text, span.Color, span.BackgroundColor, false, false, false, false, span.DimColor))
	}
	return out.String()
}

// RenderMarkdownString 把内容渲染成可直接输出的字符串。
func RenderMarkdownString(content string, syntax *MarkdownSyntaxTheme) string {
	if content == "" {
		return ""
	}
	parts := ParseMarkdownSegments(&content, syntax)
	var out strings.Builder
	for _, part := range parts {
		out.WriteString(uiStyle(part.Text, part.Color, "", part.Bold, part.Italic, part.Underline, part.Strikethrough, part.Dim))
	}
	return out.String()
}

// SplitMarkdownBlocks 把 Markdown 切成独立顶层块（段落与围栏代码块），供流式渲染复用缓存。
func SplitMarkdownBlocks(content string) []string {
	if content == "" {
		return []string{}
	}
	lines := strings.Split(content, "\n")
	blocks := make([]string, 0)
	current := make([]string, 0)
	inFence := false
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
	}
	for _, line := range lines {
		if inFence {
			current = append(current, line)
			if mdFenceCloseRe.MatchString(line) {
				inFence = false
				flush()
			}
			continue
		}
		if mdFenceOpenRe.MatchString(line) {
			flush()
			current = append(current, line)
			inFence = true
			continue
		}
		if strings.TrimSpace(line) == "" {
			current = append(current, line)
			continue
		}
		hasContent := false
		hasBlank := false
		for _, entry := range current {
			if strings.TrimSpace(entry) != "" {
				hasContent = true
			} else {
				hasBlank = true
			}
		}
		if hasContent && hasBlank {
			flush()
		}
		current = append(current, line)
	}
	flush()
	return blocks
}

var markdownBlockCache = struct {
	mu      sync.Mutex
	entries map[SyntaxHighlighterTheme]map[string]string
}{entries: map[SyntaxHighlighterTheme]map[string]string{}}

const markdownBlockCacheLimit = 64

func renderMarkdownBlockCached(block string, syntax *MarkdownSyntaxTheme) string {
	theme := MarkdownDefaultTheme
	if syntax != nil {
		theme = *syntax
	}
	markdownBlockCache.mu.Lock()
	byTheme := markdownBlockCache.entries[theme]
	if byTheme != nil {
		if cached, ok := byTheme[block]; ok {
			markdownBlockCache.mu.Unlock()
			return cached
		}
	}
	markdownBlockCache.mu.Unlock()
	rendered := RenderMarkdownString(block, syntax)
	markdownBlockCache.mu.Lock()
	byTheme = markdownBlockCache.entries[theme]
	if byTheme == nil {
		byTheme = map[string]string{}
		markdownBlockCache.entries[theme] = byTheme
	}
	if len(byTheme) >= markdownBlockCacheLimit {
		byTheme = map[string]string{}
		markdownBlockCache.entries[theme] = byTheme
	}
	byTheme[block] = rendered
	markdownBlockCache.mu.Unlock()
	return rendered
}

// RenderStreamingMarkdown 是流式版本：按顶层块渲染并复用缓存，
// 未变化的块直接命中缓存，只重解析尾部增长块；输出与单次渲染一致。
func RenderStreamingMarkdown(content string, syntax *MarkdownSyntaxTheme, cursorColor string) string {
	blocks := SplitMarkdownBlocks(content)
	renderedParts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		renderedParts = append(renderedParts, renderMarkdownBlockCached(block, syntax))
	}
	rendered := strings.Join(renderedParts, "\n")
	if cursorColor != "" {
		rendered += uiStyle("▋", cursorColor, "", false, false, false, false, true)
	}
	return rendered
}
