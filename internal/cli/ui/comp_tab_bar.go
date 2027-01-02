// 共享页签栏：所有带页签的屏幕（/usage、/plugins、/model）用同一套渲染与命中区间，
// 当前页签是主题强调色底反白的色块、其余是次要色文字；点击与左右方向键都按同一顺序切换。
package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// TabSpan 是页签栏某一项在正文内的横向显示区间（相对正文左边界，含两侧空格）。
type TabSpan struct {
	Start int
	End   int
	Index int
}

// RenderTabBar 渲染页签栏文本，并返回各项的显示列区间用于鼠标命中测试。
func RenderTabBar(labels []string, active int) (string, []TabSpan) {
	th := tuiBaseTheme()
	parts := make([]string, 0, len(labels))
	spans := make([]TabSpan, 0, len(labels))
	column := 0
	for index, label := range labels {
		text := " " + label + " "
		var styled string
		if index == active {
			styled = uiStyle(text, th.Text.Inverse, th.Accent, true, false, false, false, false)
		} else {
			styled = tuiStyle(text, th.Text.Secondary, false, false, false)
		}
		width := ansi.StringWidth(text)
		spans = append(spans, TabSpan{Start: column, End: column + width, Index: index})
		parts = append(parts, styled)
		column += width + 1
	}
	return strings.Join(parts, " "), spans
}

// TabSpanAt 返回正文内相对列 rel 命中的页签序号；未命中返回 -1。
func TabSpanAt(spans []TabSpan, rel int) int {
	for _, span := range spans {
		if rel >= span.Start && rel < span.End {
			return span.Index
		}
	}
	return -1
}

// screenTabBarRow 返回共享外壳里页签栏所在的终端行号（有标题时在标题下方）。
func screenTabBarRow(hasTitle bool) int {
	if hasTitle {
		return 2
	}
	return 1
}
