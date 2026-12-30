// 按行裁剪的滚动窗口：内容整体上移 scrollTop 行，可选在右侧附加一列滚动条。
//
// 来源：extensions/cli/src/ui/components/ScrollView.tsx
package components

// ScrollViewOptions 是滚动窗口的输入。
type ScrollViewOptions struct {
	ScrollTop      int
	ShowScrollbar  bool
	ViewportHeight int
	Columns        int
}

// RenderScrollView 把 children 裁剪到视口高度并应用行偏移，返回可见行与度量。
func RenderScrollView(children []string, opts ScrollViewOptions) ([]string, ScrollViewMetrics) {
	contentHeight := len(children)
	viewportHeight := opts.ViewportHeight
	if viewportHeight <= 0 {
		viewportHeight = contentHeight
	}
	scrollTop := opts.ScrollTop
	if scrollTop < 0 {
		scrollTop = 0
	}
	if scrollTop > contentHeight {
		scrollTop = contentHeight
	}
	end := scrollTop + viewportHeight
	if end > contentHeight {
		end = contentHeight
	}
	visible := append([]string(nil), children[scrollTop:end]...)
	metrics := ScrollViewMetrics{ContentHeight: contentHeight, ViewportHeight: viewportHeight}

	if opts.ShowScrollbar {
		geometry := ScrollbarGeometryFor(opts.ScrollTop, metrics.ViewportHeight, metrics.ContentHeight)
		bar := RenderScrollBarColumn(&geometry)
		barLines := splitLines(bar)
		for i := range visible {
			glyph := " "
			if i < len(barLines) {
				glyph = barLines[i]
			}
			visible[i] = visible[i] + glyph
		}
	}
	return visible, metrics
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := make([]string, 0, len(text))
	for _, r := range text {
		lines = append(lines, string(r))
	}
	return lines
}
