// 共享全屏外壳：每个屏幕都套同一套圆角框、标题行、页签行、内容区与底部提示，
// 颜色统一走主题 token（标题/选中/数值强调，说明 dim，成功/警告/错误各有语义色）。
package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ScreenTab 是外壳页签栏的一项。
type ScreenTab struct {
	Label  string
	Active bool
}

// ScreenShellProps 是共享外壳的内容。
type ScreenShellProps struct {
	Title   string
	Tabs    []ScreenTab
	Body    []string
	Footer  string
	Columns int
}

// ScreenTitle 渲染外壳标题（强调色 + 粗体）。
func ScreenTitle(text string) string {
	return tuiStyle(text, tuiBaseTheme().Accent, true, false, false)
}

// ScreenHint 渲染底部键位提示（次要色 + dim）。
func ScreenHint(text string) string {
	return tuiStyle(text, tuiBaseTheme().Text.Secondary, false, false, true)
}

// ScreenDim 渲染次要说明。
func ScreenDim(text string) string {
	return tuiStyle(text, tuiBaseTheme().Text.Secondary, false, false, false)
}

// ScreenSubtle 渲染更弱的辅助文本。
func ScreenSubtle(text string) string {
	return tuiStyle(text, tuiBaseTheme().Text.Subtle, false, false, true)
}

// ScreenValue 渲染关键数值（强调色 + 粗体）。
func ScreenValue(text string) string {
	return tuiStyle(text, tuiBaseTheme().Accent, true, false, false)
}

// ScreenSuccess / ScreenWarning / ScreenError 是语义色文本。
func ScreenSuccess(text string) string {
	return tuiStyle(text, tuiBaseTheme().Status.Success, false, false, false)
}

func ScreenWarning(text string) string {
	return tuiStyle(text, tuiBaseTheme().Status.Warning, false, false, false)
}

func ScreenError(text string) string {
	return tuiStyle(text, tuiBaseTheme().Status.Error, false, false, false)
}

// ScreenDivider 渲染主题色分隔线。
func ScreenDivider(width int) string {
	if width < 1 {
		width = 1
	}
	return tuiStyle(strings.Repeat("─", width), tuiBaseTheme().Text.Subtle, false, false, true)
}

// ScreenBlock 把一行渲染成强调色底、反白字的选中块，宽度铺满外壳内容区。
func ScreenBlock(text string, columns int) string {
	inner := frameInnerWidth(columns)
	th := tuiBaseTheme()
	return uiStyle(padRightDisplay(text, inner), th.Text.Inverse, th.Accent, true, false, false, false, false)
}

// ScreenTabLine 渲染页签栏：当前页签是强调色底反白的方块，其余为次要色文字。
func ScreenTabLine(tabs []ScreenTab) string {
	parts := make([]string, 0, len(tabs))
	th := tuiBaseTheme()
	for _, tab := range tabs {
		if tab.Active {
			parts = append(parts, uiStyle(" "+tab.Label+" ", th.Text.Inverse, th.Accent, true, false, false, false, false))
		} else {
			parts = append(parts, tuiStyle(" "+tab.Label+" ", th.Text.Secondary, false, false, false))
		}
	}
	return strings.Join(parts, " ")
}

// renderScreenShellRows 渲染外壳并返回每行对应的正文序号（标题/页签/边框/提示为 -1）。
func renderScreenShellRows(props ScreenShellProps) ([]string, []int) {
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	frameWidth := columns - 2
	if frameWidth < 20 {
		frameWidth = 20
	}
	inner := maxInt(0, frameWidth-4)
	pad := maxInt(0, (columns-frameWidth)/2)
	lead := strings.Repeat(" ", pad)
	th := tuiBaseTheme()
	side := tuiStyle("│", th.Border.Default, false, false, false)
	border := strings.Repeat("─", frameWidth-2)
	lines := make([]string, 0, len(props.Body)+8)
	meta := make([]int, 0, len(props.Body)+8)
	lines = append(lines, lead+tuiStyle("╭"+border+"╮", th.Border.Default, false, false, false))
	meta = append(meta, -1)
	addBody := func(index int, text string) {
		parts := []string{text}
		if inner > 0 && ansi.StringWidth(text) > inner {
			wrapped := strings.Split(ansi.Wrap(text, inner, " "), "\n")
			parts = parts[:0]
			for _, part := range wrapped {
				if ansi.StringWidth(part) > inner {
					parts = append(parts, strings.Split(ansi.Hardwrap(part, inner, true), "\n")...)
				} else {
					parts = append(parts, part)
				}
			}
		}
		for _, part := range parts {
			lines = append(lines, lead+side+" "+padRightDisplay(part, inner)+" "+side)
			meta = append(meta, index)
		}
	}
	addRaw := func(text string) {
		lines = append(lines, lead+side+" "+padRightDisplay(text, inner)+" "+side)
		meta = append(meta, -1)
	}
	if props.Title != "" {
		addRaw(ScreenTitle(props.Title))
	}
	if len(props.Tabs) > 0 {
		addRaw(ScreenTabLine(props.Tabs))
		addRaw(tuiStyle(strings.Repeat("─", maxInt(inner, 1)), th.Border.Focus, false, false, false))
	}
	if props.Title != "" || len(props.Tabs) > 0 {
		addRaw("")
	}
	for index, line := range props.Body {
		addBody(index, line)
	}
	if props.Footer != "" {
		addRaw("")
		addRaw(ScreenHint(props.Footer))
	}
	lines = append(lines, lead+tuiStyle("╰"+border+"╯", th.Border.Default, false, false, false))
	meta = append(meta, -1)
	return lines, meta
}

// RenderScreenShell 渲染共享外壳。
func RenderScreenShell(props ScreenShellProps) []string {
	lines, _ := renderScreenShellRows(props)
	return lines
}
