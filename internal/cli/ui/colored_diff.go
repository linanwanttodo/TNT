// 着色差异渲染：解析 unified diff（行号与 hunk）、按视窗截取，并对连续的删除/新增行做词级高亮。
//
// 来源：extensions/cli/src/ui/ColoredDiff.tsx
package ui

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// ===== 本批次共享的轻量主题与渲染辅助 =====
// 主题模块（theme/tokens.go，子批次 18.6）与 symbols/styles（18.5）尚未落盘；
// 为了让 18.1 的文件能独立编译并通过测试，这里保留一份默认深色主题的最小投影，
// 字段与 TS 的 Theme 语义一致。主题文件落盘后可直接替换这些常量来源。

type uiThemeTokens struct {
	TextPrimary   string
	TextSecondary string
	TextSubtle    string
	StatusSuccess string
	StatusError   string
	StatusWarning string
	BorderDefault string
	BorderFocus   string
	Accent        string
	ClaudeShimmer string

	DiffAddBg     string
	DiffAddText   string
	DiffDelBg     string
	DiffDelText   string
	DiffContext   string
	DiffGutter    string
	DiffHunkBg    string
	DiffHunkText  string
	SyntaxDefault string
}

var uiDefaultTheme = uiThemeTokens{
	TextPrimary:   "white",
	TextSecondary: "gray",
	TextSubtle:    "gray",
	StatusSuccess: "green",
	StatusError:   "red",
	StatusWarning: "gray",
	BorderDefault: "gray",
	BorderFocus:   "#5ac8fa",
	Accent:        "#5ac8fa",
	ClaudeShimmer: "#8ad9fb",
	DiffAddBg:     "#163b24",
	DiffAddText:   "greenBright",
	DiffDelBg:     "#3b1a1e",
	DiffDelText:   "redBright",
	DiffContext:   "white",
	DiffGutter:    "gray",
	DiffHunkBg:    "#1f242c",
	DiffHunkText:  "cyan",
	SyntaxDefault: "white",
}

// uiStyle 把 Ink 的 Text 属性映射到 lipgloss 样式。
func uiStyle(text, fg, bg string, bold, italic, underline, strikethrough, dim bool) string {
	if text == "" {
		return ""
	}
	if fg == "" && bg == "" && !bold && !italic && !underline && !strikethrough && !dim {
		return text
	}
	style := lipgloss.NewStyle()
	if fg != "" {
		style = style.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		style = style.Background(lipgloss.Color(bg))
	}
	if bold {
		style = style.Bold(true)
	}
	if italic {
		style = style.Italic(true)
	}
	if underline {
		style = style.Underline(true)
	}
	if strikethrough {
		style = style.Strikethrough(true)
	}
	if dim {
		style = style.Faint(true)
	}
	return style.Render(text)
}

// uiPadRight 等价 JS padEnd（按 rune 计数；行号/ASCII 足够）。
func uiPadRight(text string, width int) string {
	runes := []rune(text)
	if len(runes) >= width {
		return text
	}
	return text + strings.Repeat(" ", width-len(runes))
}

// uiKey 是 Ink 的 Key 对象在本包里的投影，供各交互组件共用。
type uiKey struct {
	input     string
	escape    bool
	returnKey bool
	up        bool
	down      bool
	left      bool
	right     bool
	backspace bool
	del       bool
	pageUp    bool
	pageDown  bool
	home      bool
	end       bool
	ctrl      bool
	shift     bool
	meta      bool
	paste     bool
}

// uiKeyFromMsg 把 Bubble Tea 按键归一化成与 TS 一致的字段。
func uiKeyFromMsg(msg tea.KeyMsg) uiKey {
	key := uiKey{paste: msg.Paste, meta: msg.Alt}
	switch msg.Type {
	case tea.KeyEsc:
		key.escape = true
	case tea.KeyEnter:
		key.returnKey = true
	case tea.KeyUp:
		key.up = true
	case tea.KeyDown:
		key.down = true
	case tea.KeyLeft:
		key.left = true
	case tea.KeyRight:
		key.right = true
	case tea.KeyBackspace:
		key.backspace = true
	case tea.KeyDelete:
		key.del = true
	case tea.KeyPgUp:
		key.pageUp = true
	case tea.KeyPgDown:
		key.pageDown = true
	case tea.KeyHome:
		key.home = true
	case tea.KeyEnd:
		key.end = true
	case tea.KeyRunes:
		key.input = string(msg.Runes)
	case tea.KeySpace:
		key.input = " "
	case tea.KeyCtrlC:
		key.ctrl = true
		key.input = "c"
	case tea.KeyCtrlD:
		key.ctrl = true
		key.input = "d"
	case tea.KeyCtrlR:
		key.ctrl = true
		key.input = "r"
	case tea.KeyCtrlU:
		key.ctrl = true
		key.input = "u"
	}
	if key.input == "" && msg.String() == "ctrl+c" {
		key.ctrl = true
		key.input = "c"
	}
	return key
}

// uiSymbolSelected 返回列表选中行前缀（对应 symbols().selected 的默认值）。
func uiSymbolSelected(preset string) string {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "ascii":
		return ">"
	case "nerd":
		return "\uF054"
	default:
		return "\u276F"
	}
}

func uiSelected() string {
	return uiSymbolSelected(uiEnv("TNT_SYMBOLS"))
}

func uiEnv(name string) string {
	return os.Getenv(name)
}

// uiContainerService 从全局服务容器读取已就绪的服务值（供未注入服务实例时回退）。
func uiContainerService[T any](name string) (T, bool) {
	var zero T
	result := coreservices.ServiceContainerInstance.GetSync(name)
	if result.State != coreservices.ServiceStateReady {
		return zero, false
	}
	value, ok := result.Value.(T)
	if !ok {
		return zero, false
	}
	return value, true
}

// ===== ColoredDiff =====

// DiffLineType 是 diff 行的类别。
type DiffLineType string

const (
	DiffLineAdd     DiffLineType = "add"
	DiffLineDel     DiffLineType = "del"
	DiffLineContext DiffLineType = "context"
	DiffLineHunk    DiffLineType = "hunk"
	DiffLineOther   DiffLineType = "other"
)

// DiffLine 是一行带行号的差异内容。
type DiffLine struct {
	Type    DiffLineType
	OldLine *int
	NewLine *int
	Content string
}

var uiDiffHunkHeaderRe = regexp.MustCompile(`^@@ -(\d+),?\d* \+(\d+),?\d* @@`)

// ParseDiffWithLineNumbers 解析 unified diff，为增删改上下文行附带旧/新行号。
func ParseDiffWithLineNumbers(diffContent string) []DiffLine {
	lines := strings.Split(diffContent, "\n")
	result := make([]DiffLine, 0)
	currentOld := 0
	currentNew := 0
	inHunk := false
	for _, line := range lines {
		if match := uiDiffHunkHeaderRe.FindStringSubmatch(line); match != nil {
			currentOld, _ = strconv.Atoi(match[1])
			currentNew, _ = strconv.Atoi(match[2])
			inHunk = true
			result = append(result, DiffLine{Type: DiffLineHunk, Content: line})
			currentOld--
			currentNew--
			continue
		}
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			currentNew++
			n := currentNew
			result = append(result, DiffLine{Type: DiffLineAdd, NewLine: &n, Content: line[1:]})
		case strings.HasPrefix(line, "-"):
			currentOld++
			o := currentOld
			result = append(result, DiffLine{Type: DiffLineDel, OldLine: &o, Content: line[1:]})
		case strings.HasPrefix(line, " "):
			currentOld++
			currentNew++
			o, n := currentOld, currentNew
			result = append(result, DiffLine{Type: DiffLineContext, OldLine: &o, NewLine: &n, Content: line[1:]})
		case strings.HasPrefix(line, "\\"):
			result = append(result, DiffLine{Type: DiffLineOther, Content: line})
		}
	}
	return result
}

// ColoredDiffOptions 控制渲染视窗；零值使用 TS 默认（16 行、offset 0、显示页脚）。
type ColoredDiffOptions struct {
	MaxLines int
	Offset   int
	NoFooter bool
}

// uiWordChange 是词级 diff 的一段。
type uiWordChange struct {
	value   string
	added   bool
	removed bool
}

var uiWordTokenRe = regexp.MustCompile(`\s+|\w+|[^\w\s]`)

func uiWordTokens(text string) []string {
	return uiWordTokenRe.FindAllString(text, -1)
}

// uiDiffWordsWithSpace 近似 `diffWordsWithSpace`：按词/空白/标点分段并求 LCS。
func uiDiffWordsWithSpace(oldContent, newContent string) []uiWordChange {
	a := uiWordTokens(oldContent)
	b := uiWordTokens(newContent)
	rows, cols := len(a), len(b)
	lcs := make([][]int, rows+1)
	for i := range lcs {
		lcs[i] = make([]int, cols+1)
	}
	for i := rows - 1; i >= 0; i-- {
		for j := cols - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	result := make([]uiWordChange, 0, rows+cols)
	i, j := 0, 0
	for i < rows && j < cols {
		switch {
		case a[i] == b[j]:
			result = append(result, uiWordChange{value: a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			result = append(result, uiWordChange{value: a[i], removed: true})
			i++
		default:
			result = append(result, uiWordChange{value: b[j], added: true})
			j++
		}
	}
	for ; i < rows; i++ {
		result = append(result, uiWordChange{value: a[i], removed: true})
	}
	for ; j < cols; j++ {
		result = append(result, uiWordChange{value: b[j], added: true})
	}
	return result
}

func uiRenderWordLevelContent(changes []uiWordChange, showType string, theme uiThemeTokens) string {
	var out strings.Builder
	for _, change := range changes {
		if showType == "removed" {
			if change.removed {
				out.WriteString(uiStyle(change.value, theme.DiffDelText, theme.DiffDelBg, true, false, false, false, false))
			} else if !change.added {
				out.WriteString(change.value)
			}
		} else {
			if change.added {
				out.WriteString(uiStyle(change.value, theme.DiffAddText, theme.DiffAddBg, true, false, false, false, false))
			} else if !change.removed {
				out.WriteString(change.value)
			}
		}
	}
	return out.String()
}

type uiDiffGroup struct {
	isWord bool
	lines  []DiffLine
}

func uiProcessDiffGroup(group []DiffLine) []uiDiffGroup {
	if len(group) <= 1 {
		return []uiDiffGroup{{isWord: false, lines: group}}
	}
	dels, adds := 0, 0
	for _, line := range group {
		if line.Type == DiffLineDel {
			dels++
		} else if line.Type == DiffLineAdd {
			adds++
		}
	}
	if dels > 0 && adds > 0 {
		return []uiDiffGroup{{isWord: true, lines: group}}
	}
	singles := make([]uiDiffGroup, 0, len(group))
	for _, line := range group {
		singles = append(singles, uiDiffGroup{isWord: false, lines: []DiffLine{line}})
	}
	return singles
}

func uiLineNumber(line *int) string {
	if line == nil {
		return ""
	}
	return strconv.Itoa(*line)
}

// RenderColoredDiff 渲染差异内容；与 TS 的 ColoredDiff 组件等价的纯文本输出。
func RenderColoredDiff(untrustedDiffContent string, opts *ColoredDiffOptions) string {
	theme := uiDefaultTheme
	maxLines := 16
	offset := 0
	showFooter := true
	if opts != nil {
		if opts.MaxLines > 0 {
			maxLines = opts.MaxLines
		}
		offset = opts.Offset
		showFooter = !opts.NoFooter
	}

	diffContent := uiSanitizeTerminalText(untrustedDiffContent)
	parsedLines := ParseDiffWithLineNumbers(diffContent)
	if len(parsedLines) == 0 {
		return uiStyle(i18n.T("diff.noChangesDetected", nil), theme.TextSecondary, "", false, false, false, false, false)
	}

	displayableLines := make([]DiffLine, 0, len(parsedLines))
	for _, line := range parsedLines {
		if line.Type != DiffLineHunk && line.Type != DiffLineOther {
			displayableLines = append(displayableLines, line)
		}
	}
	windowStart := offset
	if windowStart < 0 {
		windowStart = 0
	}
	lastStart := len(displayableLines) - 1
	if lastStart < 0 {
		lastStart = 0
	}
	if windowStart > lastStart {
		windowStart = lastStart
	}
	if maxLines < 1 {
		maxLines = 1
	}
	end := windowStart + maxLines
	if end > len(displayableLines) {
		end = len(displayableLines)
	}
	truncatedLines := displayableLines[windowStart:end]
	hiddenAbove := windowStart
	hiddenBelow := len(displayableLines) - (windowStart + len(truncatedLines))

	language := ""
	if filePath := uiDiffFilePath(diffContent); filePath != "" {
		language = uiLanguageFromFileName(filePath)
	}

	grouped := make([]uiDiffGroup, 0)
	currentGroup := make([]DiffLine, 0)
	for i, line := range truncatedLines {
		var next *DiffLine
		if i+1 < len(truncatedLines) {
			next = &truncatedLines[i+1]
		}
		if line.Type == DiffLineAdd || line.Type == DiffLineDel {
			currentGroup = append(currentGroup, line)
			if next == nil || (next.Type != DiffLineAdd && next.Type != DiffLineDel) {
				grouped = append(grouped, uiProcessDiffGroup(currentGroup)...)
				currentGroup = nil
			}
		} else {
			grouped = append(grouped, uiDiffGroup{isWord: false, lines: []DiffLine{line}})
		}
	}

	rows := make([]string, 0, len(grouped)+1)
	for _, group := range grouped {
		if group.isWord {
			delLines := make([]DiffLine, 0)
			addLines := make([]DiffLine, 0)
			for _, line := range group.lines {
				if line.Type == DiffLineDel {
					delLines = append(delLines, line)
				} else if line.Type == DiffLineAdd {
					addLines = append(addLines, line)
				}
			}
			oldParts := make([]string, 0, len(delLines))
			for _, line := range delLines {
				oldParts = append(oldParts, line.Content)
			}
			newParts := make([]string, 0, len(addLines))
			for _, line := range addLines {
				newParts = append(newParts, line.Content)
			}
			changes := uiDiffWordsWithSpace(strings.Join(oldParts, "\n"), strings.Join(newParts, "\n"))
			oldNum := ""
			if len(delLines) > 0 {
				oldNum = uiLineNumber(delLines[0].OldLine)
			}
			newNum := ""
			if len(addLines) > 0 {
				newNum = uiLineNumber(addLines[0].NewLine)
			}
			delRow := uiStyle(uiPadRight(oldNum, 4)+" ", theme.DiffGutter, "", false, false, false, false, false) +
				uiStyle("- ", theme.DiffDelText, theme.DiffDelBg, false, false, false, false, false) +
				uiRenderWordLevelContent(changes, "removed", theme)
			addRow := uiStyle(uiPadRight(newNum, 4)+" ", theme.DiffGutter, "", false, false, false, false, false) +
				uiStyle("+ ", theme.DiffAddText, theme.DiffAddBg, false, false, false, false, false) +
				uiRenderWordLevelContent(changes, "added", theme)
			rows = append(rows, delRow, addRow)
			continue
		}
		line := group.lines[0]
		gutterNum := ""
		prefix := " "
		dim := false
		bg := ""
		fg := theme.DiffContext
		switch line.Type {
		case DiffLineAdd:
			gutterNum = uiLineNumber(line.NewLine)
			bg = theme.DiffAddBg
			fg = theme.DiffAddText
			prefix = "+"
		case DiffLineDel:
			gutterNum = uiLineNumber(line.OldLine)
			bg = theme.DiffDelBg
			fg = theme.DiffDelText
			prefix = "-"
		case DiffLineContext:
			gutterNum = uiLineNumber(line.NewLine)
			dim = true
			prefix = " "
			fg = theme.DiffContext
		default:
			continue
		}
		content := line.Content
		if language != "" && line.Type == DiffLineContext {
			content = uiHighlightCode(content, language, theme)
		}
		row := uiStyle(uiPadRight(gutterNum, 4)+" ", theme.DiffGutter, "", false, false, false, false, false) +
			uiStyle(prefix+" ", fg, bg, false, false, false, false, dim) +
			uiStyle(content, fg, bg, false, false, false, false, dim)
		rows = append(rows, row)
	}

	if showFooter && (hiddenAbove > 0 || hiddenBelow > 0) {
		footer := ""
		if hiddenAbove > 0 {
			lineWord := i18n.T("diff.lines", nil)
			if hiddenAbove == 1 {
				lineWord = i18n.T("diff.line", nil)
			}
			footer += i18n.T("diff.earlierLines", map[string]any{"count": hiddenAbove, "line": lineWord})
		}
		if hiddenAbove > 0 && hiddenBelow > 0 {
			footer += " "
		}
		if hiddenBelow > 0 {
			footer += fmt.Sprintf("... (%d more lines)", hiddenBelow)
		}
		rows = append(rows, uiStyle(footer, theme.TextSecondary, "", false, false, false, false, true))
	}
	return strings.Join(rows, "\n")
}

// ===== 终端文本净化（terminalTextSafety.ts 的最小内联副本） =====
// 该模块（batch 19）尚未落盘；本文件内联一份行为等价的实现，待其落盘后可切换。

const (
	uiCodeEscape = 0x1b
	uiCodeBell   = 0x07
	uiCodeNew    = 0x0a
	uiCodeTab    = 0x09
	uiCodeDelete = 0x7f
)

func uiIsCSIParam(r rune) bool        { return r >= 0x30 && r <= 0x3f }
func uiIsCSIIntermediate(r rune) bool { return r >= 0x20 && r <= 0x2f }

func uiConsumeEscape(text []rune, start int, emit func(string)) int {
	length := len(text)
	if start+1 >= length {
		return length
	}
	kind := text[start+1]
	if kind == '[' {
		index := start + 2
		for index < length && uiIsCSIParam(text[index]) {
			index++
		}
		for index < length && uiIsCSIIntermediate(text[index]) {
			index++
		}
		if index >= length {
			return length
		}
		if text[index] == 'm' {
			emit(string(text[start : index+1]))
		}
		return index + 1
	}
	switch kind {
	case ']', 'P', '_', '^', 'X':
		index := start + 2
		for index < length {
			if text[index] == uiCodeBell {
				return index + 1
			}
			if text[index] == uiCodeEscape {
				if index+1 < length && text[index+1] == '\\' {
					return index + 2
				}
				return length
			}
			index++
		}
		return length
	case '(', ')', '#', '%':
		end := start + 3
		if end > length {
			end = length
		}
		return end
	}
	end := start + 2
	if end > length {
		end = length
	}
	return end
}

// uiSanitizeTerminalText 去掉会命令终端的控制序列，仅保留 SGR 颜色与换行/制表符。
func uiSanitizeTerminalText(text string) string {
	runes := []rune(text)
	var out strings.Builder
	index := 0
	for index < len(runes) {
		code := runes[index]
		if code == uiCodeEscape {
			index = uiConsumeEscape(runes, index, func(kept string) { out.WriteString(kept) })
			continue
		}
		if code == uiCodeNew || code == uiCodeTab {
			out.WriteRune(code)
			index++
			continue
		}
		if code < 0x20 || code == uiCodeDelete {
			index++
			continue
		}
		out.WriteRune(code)
		index++
	}
	return out.String()
}

// ===== 语法高亮的最小映射（SyntaxHighlighter.ts 的最小内联版本） =====
// shortcut: 上下文行高亮暂不拆分 token，按默认语法色整行着色；SyntaxHighlighter（18.2）落盘后改为调用真实实现。

var uiExtensionLanguage = map[string]string{
	"ts": "typescript", "tsx": "typescript", "mts": "typescript", "cts": "typescript",
	"js": "javascript", "jsx": "javascript", "mjs": "javascript", "cjs": "javascript",
	"py": "python", "rs": "rust", "go": "go", "java": "java",
	"c": "c", "h": "c", "cpp": "cpp", "cc": "cpp", "hpp": "cpp", "cs": "csharp",
	"php": "php", "rb": "ruby", "sh": "bash", "bash": "bash", "zsh": "bash",
	"json": "json", "yaml": "yaml", "yml": "yaml", "md": "markdown", "markdown": "markdown",
	"html": "xml", "htm": "xml", "xml": "xml", "css": "css", "scss": "scss", "less": "less",
	"sql": "sql", "swift": "swift", "kt": "kotlin", "lua": "lua", "toml": "ini", "ini": "ini",
}

func uiLanguageFromFileName(path string) string {
	base := path
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	if strings.EqualFold(base, "dockerfile") {
		return "bash"
	}
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		ext := strings.ToLower(base[dot+1:])
		if lang, ok := uiExtensionLanguage[ext]; ok {
			return lang
		}
	}
	return ""
}

var uiPlusHeaderRe = regexp.MustCompile(`^\+\+\+ (?:b/)?(.+?)(?:\t.*)?$`)
var uiMinusHeaderRe = regexp.MustCompile(`^--- (?:a/)?(.+?)(?:\t.*)?$`)

func uiDiffFilePath(diffText string) string {
	for _, line := range strings.Split(diffText, "\n") {
		if m := uiPlusHeaderRe.FindStringSubmatch(line); m != nil && m[1] != "/dev/null" {
			return m[1]
		}
		if m := uiMinusHeaderRe.FindStringSubmatch(line); m != nil && m[1] != "/dev/null" {
			return m[1]
		}
	}
	return ""
}

func uiHighlightCode(code, language string, theme uiThemeTokens) string {
	if code == "" {
		return ""
	}
	return uiStyle(code, theme.SyntaxDefault, "", false, false, false, false, false)
}
