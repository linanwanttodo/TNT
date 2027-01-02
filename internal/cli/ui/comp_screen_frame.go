// 全屏面板外壳：随终端尺寸重排的圆角边框，底部固定显示键位提示。
// 同时提供终端尺寸读取（对应 TS 的 useTerminalSize hook）与组件包内共用的
// 终端安全清洗、显示宽度、主题与符号等最小工具（见各函数注释）。
//
// 来源：extensions/cli/src/ui/components/ScreenFrame.tsx
package ui

import (
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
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

// CurrentTerminalSize 返回当前终端尺寸：优先向 TTY 查询真实大小，
// 不是 TTY（测试/重定向）时回退 COLUMNS/LINES，缺省 80x24。
func CurrentTerminalSize() TerminalSize {
	for _, fd := range []int{int(os.Stdout.Fd()), int(os.Stdin.Fd())} {
		if columns, rows, err := term.GetSize(fd); err == nil && columns > 0 && rows > 0 {
			return TerminalSize{Columns: columns, Rows: rows}
		}
	}
	columns, _ := strconv.Atoi(os.Getenv("COLUMNS"))
	rows, _ := strconv.Atoi(os.Getenv("LINES"))
	return TerminalSizeOrDefault(columns, rows)
}

// RenderScreenFrame 渲染圆角边框外壳。children/footer 是已渲染好的文本行。
func RenderScreenFrame(children []string, footer []string, columns int) []string {
	lines, _ := renderScreenFrameRows(children, footer, columns)
	return lines
}

// renderScreenFrameRows 同 RenderScreenFrame，并给出每一行对应的 children 序号
// （边框与空行是 -1），供面板把鼠标坐标映射回条目。
func renderScreenFrameRows(children []string, footer []string, columns int) ([]string, []int) {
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
	accent := tuiTheme().Accent
	side := tuiStyle("│", accent, false, false, false)
	lines := make([]string, 0, len(children)+len(footer)+3)
	meta := make([]int, 0, len(children)+len(footer)+3)
	lines = append(lines, lead+tuiStyle("╭"+border+"╮", accent, false, false, false))
	meta = append(meta, -1)
	body := make([]string, 0, len(children))
	bodyMeta := make([]int, 0, len(children))
	for index, child := range children {
		parts := []string{child}
		if inner > 0 && ansi.StringWidth(child) > inner {
			parts = strings.Split(ansi.Wrap(child, inner, ""), "\n")
		}
		for _, part := range parts {
			body = append(body, lead+side+" "+padRightDisplay(part, inner)+" "+side)
			bodyMeta = append(bodyMeta, index)
		}
	}
	footerLines := make([]string, 0, len(footer)+1)
	if len(footer) > 0 {
		footerLines = append(footerLines, lead+side+" "+strings.Repeat(" ", inner)+" "+side)
		for _, line := range footer {
			footerLines = append(footerLines, lead+side+" "+padRightDisplay(line, inner)+" "+side)
		}
	}
	rows := CurrentTerminalSize().Rows
	bodyBudget := rows - 1 - len(footerLines) - 1
	if rows > 0 && bodyBudget >= 0 && len(body) > bodyBudget {
		body = body[:bodyBudget]
		bodyMeta = bodyMeta[:bodyBudget]
	}
	lines = append(lines, body...)
	meta = append(meta, bodyMeta...)
	if rows > 0 {
		for len(lines)+len(footerLines) < rows-1 {
			lines = append(lines, lead+side+" "+strings.Repeat(" ", inner)+" "+side)
			meta = append(meta, -1)
		}
	}
	lines = append(lines, footerLines...)
	meta = append(meta, make([]int, len(footerLines))...)
	lines = append(lines, lead+tuiStyle("╰"+border+"╯", accent, false, false, false))
	meta = append(meta, -1)
	return lines, meta
}

func padRightDisplay(text string, width int) string {
	if width <= 0 {
		return ""
	}
	clipped := ansi.Truncate(text, width, "")
	remaining := width - ansi.StringWidth(clipped)
	if remaining <= 0 {
		return clipped
	}
	return clipped + strings.Repeat(" ", remaining)
}

// frameContentLeft 返回面板正文第一列在终端里的 0 起列号，供鼠标横坐标换算。
func frameContentLeft(columns int) int {
	if columns <= 0 {
		columns = c192DefaultColumns
	}
	frameWidth := columns - 2
	if frameWidth < 20 {
		frameWidth = 20
	}
	pad := (columns - frameWidth) / 2
	if pad < 0 {
		pad = 0
	}
	return pad + 2
}

// frameInnerWidth 返回面板正文可用的显示宽度。
func frameInnerWidth(columns int) int {
	if columns <= 0 {
		columns = c192DefaultColumns
	}
	frameWidth := columns - 2
	if frameWidth < 20 {
		frameWidth = 20
	}
	return maxInt(0, frameWidth-4)
}
