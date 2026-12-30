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
	"unicode/utf8"

	"github.com/mattn/go-runewidth"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

var mdClosedThinkBlockPattern = regexp.MustCompile(`(?is)<(?:think|thinking)>(.*?)</(?:think|thinking)>`)

// MarkdownSyntaxTheme 是代码高亮颜色（对应 TS SyntaxHighlighterTheme）。
type MarkdownSyntaxTheme struct {
	Keyword     string
	String      string
	Comment     string
	Number      string
	Operator    string
	Punctuation string
	Function    string
	Variable    string
	Property    string
	Class       string
	Constant    string
	Regex       string
	Default     string
}

// MarkdownDefaultTheme 是默认代码高亮主题（与 SyntaxHighlighter.defaultTheme 一致）。
var MarkdownDefaultTheme = MarkdownSyntaxTheme{
	Keyword: "magenta", String: "green", Comment: "gray", Number: "cyan",
	Operator: "white", Punctuation: "white", Function: "yellow", Variable: "white",
	Property: "blue", Class: "yellow", Constant: "cyan", Regex: "red", Default: "white",
}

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

func mdSkipFencedCode(text string, start int) int {
	run := 0
	for start+run < len(text) && text[start+run] == '`' {
		run++
	}
	if run < 3 {
		return start + 1
	}
	// 仅当反引号位于行首（最多 3 个空格缩进）时才是围栏。
	lineStart := start
	indent := 0
	for lineStart > 0 && text[lineStart-1] == ' ' && indent < 4 {
		lineStart--
		indent++
	}
	if indent > 3 || (lineStart != 0 && text[lineStart-1] != '\n') {
		return start + 1
	}
	openingEnd := strings.Index(text[start:], "\n")
	if openingEnd < 0 {
		return len(text)
	}
	position := start + openingEnd + 1
	for position < len(text) {
		line := position
		for line < len(text) && text[line] == ' ' {
			line++
		}
		if line < len(text) && text[line] == '`' {
			closingRun := 0
			for line+closingRun < len(text) && text[line+closingRun] == '`' {
				closingRun++
			}
			if closingRun >= run {
				lineEnd := strings.Index(text[position:], "\n")
				restEnd := len(text)
				if lineEnd >= 0 {
					restEnd = position + lineEnd
				}
				rest := text[line+closingRun : restEnd]
				if strings.TrimSpace(rest) == "" {
					if lineEnd < 0 {
						return len(text)
					}
					return position + lineEnd + 1
				}
			}
		}
		lineEnd := strings.Index(text[position:], "\n")
		if lineEnd < 0 {
			return len(text)
		}
		position += lineEnd + 1
	}
	return len(text)
}

func mdSkipInlineCode(text string, start int) int {
	run := 0
	for start+run < len(text) && text[start+run] == '`' {
		run++
	}
	position := start + run
	for position < len(text) {
		ch := text[position]
		if ch == '\n' {
			return start + run
		}
		if ch == '`' {
			closing := 0
			for position+closing < len(text) && text[position+closing] == '`' {
				closing++
			}
			if closing == run {
				return position + closing
			}
			position += closing
			continue
		}
		position++
	}
	return start + run
}

var mdInlineMathCandidateRe = regexp.MustCompile(`[\\^_{}=+\-*/<>|()\[\]]`)
var mdPlainNumberMathRe = regexp.MustCompile(`^[\d\s.,+\-*/=<>|()]+$`)

func mdIsInlineMathCandidate(content string) bool {
	if strings.Contains(content, "`") {
		return false
	}
	if !mdInlineMathCandidateRe.MatchString(content) {
		return false
	}
	if mdPlainNumberMathRe.MatchString(content) {
		return false
	}
	return true
}

var mdSuperscripts = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '=': '⁼', '(': '⁽', ')': '⁾', 'n': 'ⁿ', 'i': 'ⁱ',
}

var mdSubscripts = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '=': '₌', '(': '₍', ')': '₎',
}

var mdLatexCommands = map[string]string{
	"cdot": "·", "times": "×", "div": "÷", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥",
	"neq": "≠", "ne": "≠", "approx": "≈", "pm": "±", "infty": "∞",
	"pi": "π", "alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ",
	"theta": "θ", "lambda": "λ", "mu": "μ", "sigma": "σ", "omega": "ω",
	"sum": "∑", "prod": "∏", "int": "∫", "sqrt": "√",
}

var mdLatexCmdRe = regexp.MustCompile(`\\([A-Za-z]+)`)
var mdLatexSupBracedRe = regexp.MustCompile(`\^\{([^{}]*)\}`)
var mdLatexSubBracedRe = regexp.MustCompile(`_\{([^{}]*)\}`)
var mdLatexCaretRe = regexp.MustCompile(`\^(.)`)
var mdLatexUnderscoreRe = regexp.MustCompile(`_(.)`)

func mdReplaceScript(script string, table map[rune]rune) string {
	var out strings.Builder
	for _, r := range strings.TrimSuffix(script, "}") {
		if mapped, ok := table[r]; ok {
			out.WriteRune(mapped)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func mdRenderLatex(content string) (string, bool) {
	text := strings.TrimSpace(content)
	if text == "" {
		return "", false
	}
	text = strings.ReplaceAll(text, `\,`, " ")
	text = strings.ReplaceAll(text, `\!`, "")
	text = strings.ReplaceAll(text, `\;`, " ")
	// \frac{a}{b}
	for {
		index := strings.Index(text, `\frac{`)
		if index < 0 {
			break
		}
		rest := text[index+len(`\frac{`):]
		closeA := strings.Index(rest, "}{")
		if closeA < 0 {
			break
		}
		a := rest[:closeA]
		rest = rest[closeA+2:]
		closeB := strings.Index(rest, "}")
		if closeB < 0 {
			break
		}
		b := rest[:closeB]
		text = text[:index] + "(" + a + ")/(" + b + ")" + rest[closeB+1:]
	}
	text = mdLatexCmdRe.ReplaceAllStringFunc(text, func(match string) string {
		name := match[1:]
		if value, ok := mdLatexCommands[name]; ok {
			return value
		}
		return match
	})
	text = mdLatexSupBracedRe.ReplaceAllStringFunc(text, func(match string) string {
		out := mdReplaceScript(strings.TrimSuffix(match[2:], "}"), mdSuperscripts)
		return out
	})
	text = mdLatexSubBracedRe.ReplaceAllStringFunc(text, func(match string) string {
		out := mdReplaceScript(strings.TrimSuffix(match[2:], "}"), mdSubscripts)
		return out
	})
	text = mdLatexCaretRe.ReplaceAllStringFunc(text, func(match string) string {
		inner := match[1:]
		var out strings.Builder
		for _, r := range inner {
			if mapped, ok := mdSuperscripts[r]; ok {
				out.WriteRune(mapped)
			} else {
				out.WriteRune(r)
			}
		}
		return out.String()
	})
	text = mdLatexUnderscoreRe.ReplaceAllStringFunc(text, func(match string) string {
		inner := match[1:]
		var out strings.Builder
		for _, r := range inner {
			if mapped, ok := mdSubscripts[r]; ok {
				out.WriteRune(mapped)
			} else {
				out.WriteRune(r)
			}
		}
		return out.String()
	})
	text = strings.ReplaceAll(text, "{", "")
	text = strings.ReplaceAll(text, "}", "")
	return text, true
}

// mdRenderLatexInText 把散文里的 $...$ / $$...$$ 转成 Unicode，跳过代码区与货币。
func mdRenderLatexInText(text string) string {
	if !strings.Contains(text, "$") {
		return text
	}
	var out strings.Builder
	index := 0
	for index < len(text) {
		ch := text[index]
		if ch == '\\' && index+1 < len(text) && text[index+1] == '$' {
			out.WriteString("\\$")
			index += 2
			continue
		}
		if ch == '`' {
			run := 0
			for index+run < len(text) && text[index+run] == '`' {
				run++
			}
			if run >= 3 {
				end := mdSkipFencedCode(text, index)
				out.WriteString(text[index:end])
				index = end
				continue
			}
			end := mdSkipInlineCode(text, index)
			out.WriteString(text[index:end])
			index = end
			continue
		}
		if ch != '$' {
			r, size := utf8.DecodeRuneInString(text[index:])
			out.WriteRune(r)
			index += size
			continue
		}
		display := index+1 < len(text) && text[index+1] == '$'
		openLength := 1
		if display {
			openLength = 2
		}
		contentStart := index + openLength
		if contentStart >= len(text) {
			out.WriteByte('$')
			index++
			continue
		}
		if !display && (text[contentStart] == '$' || text[contentStart] == ' ' || text[contentStart] == '\t' || text[contentStart] == '\n') {
			out.WriteByte('$')
			index++
			continue
		}
		end := -1
		if display {
			if closing := strings.Index(text[contentStart:], "$$"); closing >= 0 {
				end = contentStart + closing
			}
		} else {
			position := contentStart
			for position < len(text) && text[position] != '$' && text[position] != '\n' {
				position++
			}
			if position < len(text) && text[position] == '$' {
				end = position
			}
		}
		if end <= contentStart {
			out.WriteByte('$')
			index++
			continue
		}
		if !display && (text[end-1] == ' ' || text[end-1] == '\t') {
			out.WriteByte('$')
			index++
			continue
		}
		content := text[contentStart:end]
		if !display && !mdIsInlineMathCandidate(content) {
			out.WriteByte('$')
			index++
			continue
		}
		value, ok := mdRenderLatex(content)
		if !ok {
			out.WriteByte('$')
			index++
			continue
		}
		out.WriteString(value)
		index = end + openLength
	}
	return out.String()
}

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

func mdTruncate(value string, width int) string {
	if runewidth.StringWidth(value) <= width {
		return value
	}
	var out strings.Builder
	used := 0
	for _, r := range value {
		rw := runewidth.RuneWidth(r)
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
	padding := width - runewidth.StringWidth(truncated)
	if padding < 0 {
		padding = 0
	}
	return truncated + strings.Repeat(" ", padding)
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
	overhead := 2*columns + columns + 1
	available := mdTerminalWidth() - 4
	if available < 12 {
		available = 12
	}
	budget := (available - overhead) / columns
	if budget < 2 {
		budget = 2
	}
	widths := make([]int, columns)
	for index := 0; index < columns; index++ {
		widest := runewidth.StringWidth(cell(block.header, index))
		for _, row := range block.rows {
			if w := runewidth.StringWidth(cell(row, index)); w > widest {
				widest = w
			}
		}
		if widest < 2 {
			widest = 2
		}
		if widest > budget {
			widest = budget
		}
		widths[index] = widest
	}
	rule := func(left, mid, right string) string {
		parts := make([]string, 0, columns)
		for _, width := range widths {
			parts = append(parts, strings.Repeat("─", width+2))
		}
		return left + strings.Join(parts, mid) + right
	}
	line := func(row []string) string {
		cells := make([]string, 0, columns)
		for index := 0; index < columns; index++ {
			cells = append(cells, " "+mdPad(cell(row, index), widths[index])+" ")
		}
		return "│" + strings.Join(cells, "│") + "│"
	}
	lines := make([]string, 0, len(block.rows)+4)
	lines = append(lines, rule("┌", "┬", "┐"))
	lines = append(lines, line(block.header))
	lines = append(lines, rule("├", "┼", "┤"))
	for _, row := range block.rows {
		lines = append(lines, line(row))
	}
	lines = append(lines, rule("└", "┴", "┘"))
	_ = theme
	return strings.Join(lines, "\n")
}

// ===== 链接（hyperlink.ts 的最小内联副本） =====

func mdHyperlinksEnabled() bool {
	return envOr("TNT_HYPERLINKS", "") != "0"
}

func envOr(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return fallback
}

func mdHyperlink(label, url string) string {
	href, ok := util.SafeLinkHref(url)
	if !ok || !mdHyperlinksEnabled() {
		return label
	}
	return "\u001b]8;;" + href + "\u001b\\" + label + "\u001b]8;;\u001b\\"
}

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
			return mdHyperlink(match[1], match[2])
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
	sanitized := uiSanitizeTerminalText(*untrusted)
	content := sanitized
	if mdIsLatexMathEnabled() {
		content = mdRenderLatexInText(sanitized)
	}
	if content == "" {
		return []MarkdownSegment{}
	}
	_ = syntax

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
				Text:  uiHighlightCode(strings.TrimSpace(code), language, theme),
				Color: MarkdownDefaultTheme.Default,
				Kind:  "codeblock",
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
			return mdHyperlink(match[0], match[0])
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

// RenderStreamingMarkdown 是流式版本：内容与单次渲染一致，可在尾部附带光标。
func RenderStreamingMarkdown(content string, syntax *MarkdownSyntaxTheme, cursorColor string) string {
	rendered := RenderMarkdownString(content, syntax)
	if cursorColor != "" {
		rendered += uiStyle("▋", cursorColor, "", false, false, false, false, true)
	}
	return rendered
}
