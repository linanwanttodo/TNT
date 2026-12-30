// 全屏面板外壳：随终端尺寸重排的圆角边框，底部固定显示键位提示。
// 同时提供终端尺寸读取（对应 TS 的 useTerminalSize hook）与组件包内共用的
// 终端安全清洗、显示宽度、主题与符号等最小工具（见各函数注释）。
//
// 来源：extensions/cli/src/ui/components/ScreenFrame.tsx
package components

import (
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	c192DefaultColumns = 80
	c192DefaultRows    = 24
)

// TerminalSize 对应 useTerminalSize 返回的列/行数。
type TerminalSize struct {
	Columns int
	Rows    int
}

// TerminalSizeOrDefault 用默认值补齐缺失的终端尺寸（stdout?.columns ?? 80）。
func TerminalSizeOrDefault(columns, rows int) TerminalSize {
	if columns <= 0 {
		columns = c192DefaultColumns
	}
	if rows <= 0 {
		rows = c192DefaultRows
	}
	return TerminalSize{Columns: columns, Rows: rows}
}

// CurrentTerminalSize 返回当前终端尺寸；Go 侧读取 COLUMNS/LINES，缺省 80x24。
func CurrentTerminalSize() TerminalSize {
	columns, _ := strconv.Atoi(os.Getenv("COLUMNS"))
	rows, _ := strconv.Atoi(os.Getenv("LINES"))
	return TerminalSizeOrDefault(columns, rows)
}

// RenderScreenFrame 渲染圆角边框外壳。children/footer 是已渲染好的文本行。
func RenderScreenFrame(children []string, footer []string, columns int) []string {
	if columns <= 0 {
		columns = c192DefaultColumns
	}
	frameWidth := columns - 2
	if frameWidth < 20 {
		frameWidth = 20
	}
	inner := frameWidth - 4
	if inner < 0 {
		inner = 0
	}
	pad := (columns - frameWidth) / 2
	if pad < 0 {
		pad = 0
	}
	lead := strings.Repeat(" ", pad)
	border := strings.Repeat("─", frameWidth-2)
	lines := make([]string, 0, len(children)+len(footer)+3)
	lines = append(lines, lead+"╭"+border+"╮")
	for _, child := range children {
		lines = append(lines, lead+"│ "+padRightDisplay(child, inner)+" │")
	}
	if len(footer) > 0 {
		lines = append(lines, lead+"│ "+strings.Repeat(" ", inner)+" │")
		for _, line := range footer {
			lines = append(lines, lead+"│ "+padRightDisplay(line, inner)+" │")
		}
	}
	lines = append(lines, lead+"╰"+border+"╯")
	return lines
}

func padRightDisplay(text string, width int) string {
	if width <= 0 {
		return ""
	}
	clipped := truncateToWidth(text, width)
	remaining := width - displayWidth(clipped)
	if remaining <= 0 {
		return clipped
	}
	return clipped + strings.Repeat(" ", remaining)
}

// ---- 终端安全清洗（terminalTextSafety.ts 的最小等价实现） ----

// shortcut: internal/cli/ui/utils（batch 19）尚未落盘；落盘后改为调用 utils.SanitizeTerminalText。
const (
	c192CodeEscape = 0x1b
	c192CodeBell   = 0x07
)

func isCSIParameter(code byte) bool    { return code >= 0x30 && code <= 0x3f }
func isCSIIntermediate(code byte) bool { return code >= 0x20 && code <= 0x2f }

func consumeEscape(text string, start int, emit func(string)) int {
	length := len(text)
	if start+1 >= length {
		return length
	}
	kind := text[start+1]
	if kind == '[' {
		index := start + 2
		for index < length && isCSIParameter(text[index]) {
			index++
		}
		for index < length && isCSIIntermediate(text[index]) {
			index++
		}
		if index >= length {
			return length
		}
		if text[index] == 'm' {
			emit(text[start : index+1])
		}
		return index + 1
	}
	if kind == ']' || kind == 'P' || kind == '_' || kind == '^' || kind == 'X' {
		index := start + 2
		for index < length {
			if text[index] == c192CodeBell {
				return index + 1
			}
			if text[index] == c192CodeEscape {
				if index+1 < length && text[index+1] == '\\' {
					return index + 2
				}
				return length
			}
			index++
		}
		return length
	}
	if kind == '(' || kind == ')' || kind == '#' || kind == '%' {
		end := start + 3
		if end > length {
			end = length
		}
		return end
	}
	return start + 2
}

// c192SanitizeTerminalText 去掉会命令终端的控制序列，保留 SGR 颜色与换行/制表符。
func c192SanitizeTerminalText(text string) string {
	var out strings.Builder
	index := 0
	for index < len(text) {
		code := text[index]
		if code == c192CodeEscape {
			index = consumeEscape(text, index, func(kept string) { out.WriteString(kept) })
			continue
		}
		if code == '\n' || code == '\t' {
			out.WriteByte(code)
			index++
			continue
		}
		if code < 0x20 || code == 0x7f {
			index++
			continue
		}
		out.WriteByte(code)
		index++
	}
	return out.String()
}

// ---- 显示宽度（subagentTree.ts 的 displayWidth/truncateToWidth 最小等价实现） ----

var c192WideRanges = [][2]rune{
	{0x1100, 0x115f},
	{0x2e80, 0xa4cf},
	{0xac00, 0xd7a3},
	{0xf900, 0xfaff},
	{0xfe30, 0xfe6f},
	{0xff00, 0xff60},
	{0xffe0, 0xffe6},
	{0x1f300, 0x1faff},
	{0x20000, 0x3fffd},
}

func c192IsWide(r rune) bool {
	for _, rng := range c192WideRanges {
		if r >= rng[0] && r <= rng[1] {
			return true
		}
	}
	return false
}

func c192RuneWidth(r rune) int {
	if c192IsWide(r) {
		return 2
	}
	return 1
}

// displayWidth 返回字符串在终端占用的列数（CJK/emoji 记两列）。
func displayWidth(text string) int {
	width := 0
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		width += c192RuneWidth(r)
	}
	return width
}

// truncateToWidth 按列宽裁剪文本，不输出半个双宽字符。
func truncateToWidth(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if displayWidth(text) <= maxWidth {
		return text
	}
	var out strings.Builder
	width := 0
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		runewidth := c192RuneWidth(r)
		if width+runewidth > maxWidth {
			break
		}
		out.WriteRune(r)
		width += runewidth
	}
	return out.String()
}
