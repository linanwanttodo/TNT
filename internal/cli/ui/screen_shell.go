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
	// Scroll 是正文窗口的第一行（按换行后的显示行计），越界时自动夹紧。
	Scroll int
	// Rows 是终端行数；0 时用当前终端尺寸。
	Rows int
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

// ScreenBlock 渲染列表里的选中行：强调色加粗文字，不再铺底色（只有页签栏用色块）。
func ScreenBlock(text string, columns int) string {
	th := tuiBaseTheme()
	return tuiStyle(text, th.Accent, true, false, false)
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

// shellChromeLines 返回外壳除正文外的固定行数（边框、标题、页签、底部提示）。
func shellChromeLines(hasTitle bool, hasTabs bool, hasFooter bool) int {
	count := 2 // 上下边框
	if hasTitle {
		count++
	}
	if hasTabs {
		count += 2 // 页签行 + 分隔线
	}
	if hasTitle || hasTabs {
		count++
	}
	if hasFooter {
		count += 2 // 空行 + 提示行
	}
	return count
}

// shellBodyCapacity 返回外壳能容纳的正文显示行数。
func shellBodyCapacity(rows int, hasTitle bool, hasTabs bool, hasFooter bool) int {
	if rows <= 0 {
		return maxInt(1, c192DefaultRows-shellChromeLines(hasTitle, hasTabs, hasFooter))
	}
	return maxInt(1, rows-shellChromeLines(hasTitle, hasTabs, hasFooter))
}

// renderScreenShellRows 渲染外壳并返回每行对应的正文序号（标题/页签/边框/提示为 -1）。
func renderScreenShellRows(props ScreenShellProps) ([]string, []int) {
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	rows := props.Rows
	if rows <= 0 {
		rows = CurrentTerminalSize().Rows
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
	header := make([]string, 0, 6)
	headerMeta := make([]int, 0, 6)
	header = append(header, lead+tuiStyle("╭"+border+"╮", th.Border.Default, false, false, false))
	headerMeta = append(headerMeta, -1)
	addRaw := func(text string) {
		header = append(header, lead+side+" "+padRightDisplay(text, inner)+" "+side)
		headerMeta = append(headerMeta, -1)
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
	footer := make([]string, 0, 2)
	if props.Footer != "" {
		footer = append(footer,
			lead+side+" "+strings.Repeat(" ", inner)+" "+side,
			lead+side+" "+padRightDisplay(ScreenHint(props.Footer), inner)+" "+side)
	}
	bottom := lead + tuiStyle("╰"+border+"╯", th.Border.Default, false, false, false)

	// 先把正文按内容宽度换行，再按终端高度切片，保证内容放不下时在框内滚动。
	bodyLines := make([]string, 0, len(props.Body)+4)
	bodyMeta := make([]int, 0, len(props.Body)+4)
	for index, text := range props.Body {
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
			bodyLines = append(bodyLines, part)
			bodyMeta = append(bodyMeta, index)
		}
	}
	capacity := shellBodyCapacity(rows, props.Title != "", len(props.Tabs) > 0, props.Footer != "")
	scroll := props.Scroll
	if scroll < 0 {
		scroll = 0
	}
	if maxScroll := len(bodyLines) - capacity; maxScroll > 0 {
		if scroll > maxScroll {
			scroll = maxScroll
		}
	} else {
		scroll = 0
	}
	end := minInt(len(bodyLines), scroll+capacity)
	visible := bodyLines[scroll:end]
	visibleMeta := bodyMeta[scroll:end]

	lines := make([]string, 0, len(header)+len(visible)+len(footer)+2)
	meta := make([]int, 0, cap(lines))
	lines = append(lines, header...)
	meta = append(meta, headerMeta...)
	for index, part := range visible {
		lines = append(lines, lead+side+" "+padRightDisplay(part, inner)+" "+side)
		meta = append(meta, visibleMeta[index])
	}
	for len(visible) < capacity {
		lines = append(lines, lead+side+" "+strings.Repeat(" ", inner)+" "+side)
		meta = append(meta, -1)
		visible = append(visible, "")
	}
	lines = append(lines, footer...)
	meta = append(meta, make([]int, len(footer))...)
	lines = append(lines, bottom)
	meta = append(meta, -1)
	return lines, meta
}

// RenderScreenShell 渲染共享外壳。
func RenderScreenShell(props ScreenShellProps) []string {
	lines, _ := renderScreenShellRows(props)
	return lines
}
