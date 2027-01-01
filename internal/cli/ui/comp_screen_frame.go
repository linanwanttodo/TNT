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
		parts := []string{child}
		if inner > 0 && ansi.StringWidth(child) > inner {
			parts = strings.Split(ansi.Wrap(child, inner, ""), "\n")
		}
		for _, part := range parts {
			lines = append(lines, lead+"│ "+padRightDisplay(part, inner)+" │")
		}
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
	clipped := ansi.Truncate(text, width, "")
	remaining := width - ansi.StringWidth(clipped)
	if remaining <= 0 {
		return clipped
	}
	return clipped + strings.Repeat(" ", remaining)
}
