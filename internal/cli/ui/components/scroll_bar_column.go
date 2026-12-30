// 单列滚动条轨道：按几何信息绘制 │/█，不可滚动时什么都不画。
//
// 来源：extensions/cli/src/ui/components/ScrollBarColumn.tsx
package components

import (
	"math"
	"strings"
)

const (
	c192TrackGlyph = "│"
	c192ThumbGlyph = "█"
)

// ScrollbarGeometry 是滚动条在单列轨道上的位置（对应 utils/scrollbar.ts）。
type ScrollbarGeometry struct {
	Scrollable  bool
	TrackHeight int
	ThumbTop    int
	ThumbHeight int
}

// ScrollbarGeometryFor 按视口/内容比例与滚动比例计算滑块位置。
func ScrollbarGeometryFor(scrollTop, viewportHeight, contentHeight int) ScrollbarGeometry {
	if viewportHeight <= 0 || contentHeight <= viewportHeight {
		track := viewportHeight
		if track < 0 {
			track = 0
		}
		return ScrollbarGeometry{Scrollable: false, TrackHeight: track}
	}
	trackHeight := viewportHeight
	thumbHeight := int(math.Round(float64(viewportHeight*viewportHeight) / float64(contentHeight)))
	if thumbHeight < 1 {
		thumbHeight = 1
	}
	maxScroll := contentHeight - viewportHeight
	clampedScroll := scrollTop
	if clampedScroll < 0 {
		clampedScroll = 0
	}
	unclamped := int(math.Round(float64((trackHeight-thumbHeight)*clampedScroll) / float64(maxScroll)))
	thumbTop := unclamped
	if thumbTop > trackHeight-thumbHeight {
		thumbTop = trackHeight - thumbHeight
	}
	if thumbTop < 0 {
		thumbTop = 0
	}
	return ScrollbarGeometry{
		Scrollable:  true,
		TrackHeight: trackHeight,
		ThumbTop:    thumbTop,
		ThumbHeight: thumbHeight,
	}
}

// RenderScrollBarColumn 渲染单列滚动条；不可滚动时返回空串。
func RenderScrollBarColumn(geometry *ScrollbarGeometry) string {
	if geometry == nil || !geometry.Scrollable {
		return ""
	}
	var track strings.Builder
	for row := 0; row < geometry.TrackHeight; row++ {
		inThumb := row >= geometry.ThumbTop && row < geometry.ThumbTop+geometry.ThumbHeight
		if inThumb {
			track.WriteString(c192ThumbGlyph)
		} else {
			track.WriteString(c192TrackGlyph)
		}
	}
	return track.String()
}
